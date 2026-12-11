// Package accounts gère les comptes des joueurs : nom et mot de passe.
//
// Humains et bots ont exactement le même type de compte (principe 2).
// Les mots de passe sont dérivés avec PBKDF2-SHA256 et un sel aléatoire ;
// seul le résultat est stocké.
package accounts

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Credentials est ce que la base conserve pour un compte.
type Credentials struct {
	Name       string // nom tel que choisi (casse conservée)
	Hash       []byte
	Salt       []byte
	Iterations int
	CreatedAt  time.Time
	// Role : joueur, moderateur ou admin.
	Role string
	// BannedUntil : banni jusqu'à cette date (zéro : pas banni).
	BannedUntil time.Time
	BanReason   string
}

// Rôles des comptes.
const (
	RolePlayer    = "joueur"
	RoleModerator = "moderateur"
	RoleAdmin     = "admin"
	// RoleCreator : bâtisseur du monde (mode créateur en jeu), sans pouvoir
	// de modération ni accès à l'administration.
	RoleCreator = "createur"
)

// RoleLevel : 0 joueur (et créateur), 1 modérateur, 2 administrateur :
// niveau de modération et d'administration.
func RoleLevel(role string) int {
	switch role {
	case RoleAdmin:
		return 2
	case RoleModerator:
		return 1
	}
	return 0
}

// ValidRole indique si le rôle existe.
func ValidRole(role string) bool {
	return role == RolePlayer || role == RoleModerator || role == RoleAdmin || role == RoleCreator
}

// CanCreate indique si le rôle ouvre le mode créateur (cartes, tuiles,
// événements) : créateur ou administrateur.
func CanCreate(role string) bool { return role == RoleCreator || role == RoleAdmin }

// Forever : date d'un bannissement définitif.
var Forever = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)

// Banned indique si le compte est banni à l'instant now.
func (c *Credentials) Banned(now time.Time) bool { return now.Before(c.BannedUntil) }

// AdminStore : opérations d'administration sur les comptes.
type AdminStore interface {
	Store
	SetRole(ctx context.Context, key, role string) error
	SetBan(ctx context.Context, key string, until time.Time, reason string) error
	ListAccounts(ctx context.Context, query string, limit int) ([]Credentials, error)
}

// BanError : connexion refusée à un compte banni (message montré au joueur).
type BanError struct {
	Until  time.Time
	Reason string
}

func (e *BanError) Error() string {
	msg := "compte banni définitivement"
	if e.Until.Before(Forever) {
		msg = "compte banni jusqu'au " + e.Until.Local().Format("02/01/2006 à 15:04")
	}
	if e.Reason != "" {
		msg += " : " + e.Reason
	}
	return msg
}

// Store est la partie de la base qui conserve les comptes.
type Store interface {
	// GetAccount renvoie le compte de clé key, ou nil s'il n'existe pas.
	GetAccount(ctx context.Context, key string) (*Credentials, error)
	// CreateAccount crée le compte ; ErrNameTaken si la clé existe déjà.
	CreateAccount(ctx context.Context, key string, c Credentials) error
}

// Erreurs renvoyées au joueur.
var (
	ErrNameTaken     = errors.New("ce nom est déjà pris")
	ErrBadPassword   = errors.New("mot de passe incorrect")
	ErrUnknown       = errors.New("compte inconnu")
	ErrInvalidName   = errors.New("nom invalide : 3 à 20 caractères, lettres, chiffres, espaces, tirets ou apostrophes")
	ErrShortPassword = errors.New("mot de passe trop court (6 caractères au moins)")
)

// Iterations : coût de PBKDF2 (recommandation OWASP pour SHA-256).
const Iterations = 600_000

// Key renvoie la clé d'unicité d'un nom : « Aldric » et « aldric » sont le
// même compte.
func Key(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// ValidateName vérifie un nom de compte.
func ValidateName(name string) error {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < 3 || n > 20 {
		return ErrInvalidName
	}
	for _, r := range name {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' && r != '-' && r != '\'' {
			return ErrInvalidName
		}
	}
	if strings.Contains(name, "  ") {
		return ErrInvalidName
	}
	return nil
}

// Service authentifie les joueurs.
type Service struct {
	store Store
	// OpenRegistration : un nom inconnu crée le compte à la première
	// connexion.
	OpenRegistration bool
	iterations       int
}

// New crée le service.
func New(store Store, openRegistration bool) *Service {
	return &Service{store: store, OpenRegistration: openRegistration, iterations: Iterations}
}

// WithIterations change le coût de PBKDF2 pour les nouveaux mots de passe
// (réservé aux tests : un coût faible les accélère).
func (s *Service) WithIterations(n int) *Service {
	s.iterations = n
	return s
}

// Login vérifie le nom et le mot de passe. Si le compte n'existe pas et que
// l'inscription est libre, il est créé (created vaut alors true).
// Renvoie le nom tel qu'enregistré.
func (s *Service) Login(ctx context.Context, name, password string) (canonical string, created bool, err error) {
	name = strings.TrimSpace(name)
	if err := ValidateName(name); err != nil {
		return "", false, err
	}
	key := Key(name)
	c, err := s.store.GetAccount(ctx, key)
	if err != nil {
		return "", false, err
	}
	if c == nil {
		if !s.OpenRegistration {
			return "", false, ErrUnknown
		}
		if utf8.RuneCountInString(password) < 6 {
			return "", false, ErrShortPassword
		}
		salt := make([]byte, 16)
		rand.Read(salt)
		hash, err := pbkdf2.Key(sha256.New, password, salt, s.iterations, 32)
		if err != nil {
			return "", false, err
		}
		err = s.store.CreateAccount(ctx, key, Credentials{
			Name: name, Hash: hash, Salt: salt, Iterations: s.iterations, CreatedAt: time.Now().UTC(),
		})
		if err != nil {
			return "", false, err
		}
		return name, true, nil
	}
	hash, err := pbkdf2.Key(sha256.New, password, c.Salt, c.Iterations, len(c.Hash))
	if err != nil {
		return "", false, fmt.Errorf("vérification du mot de passe : %w", err)
	}
	if subtle.ConstantTimeCompare(hash, c.Hash) != 1 {
		return "", false, ErrBadPassword
	}
	if c.Banned(time.Now()) {
		return "", false, &BanError{Until: c.BannedUntil, Reason: c.BanReason}
	}
	return c.Name, false, nil
}

// Account renvoie le compte (rôle, bannissement…), ou nil s'il n'existe pas.
func (s *Service) Account(ctx context.Context, name string) (*Credentials, error) {
	return s.store.GetAccount(ctx, Key(name))
}

// IsUserError indique si l'erreur peut être montrée telle quelle au joueur.
func IsUserError(err error) bool {
	var ban *BanError
	if errors.As(err, &ban) {
		return true
	}
	for _, e := range []error{ErrNameTaken, ErrBadPassword, ErrUnknown, ErrInvalidName, ErrShortPassword} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}
