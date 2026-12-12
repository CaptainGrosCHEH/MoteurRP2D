// Package sqlitestore sauvegarde le monde dans SQLite (mode WAL), avec le
// pilote pur Go modernc.org/sqlite (pas de CGO).
package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"hash/maphash"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/accounts"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"
	"github.com/CaptainGrosCHEH/MoteurRP2D/internal/persistence"

	_ "modernc.org/sqlite"
)

// migrations[i] fait passer le schéma de la version i à la version i+1.
// La version courante est stockée dans PRAGMA user_version.
// Ne jamais modifier une migration publiée : en ajouter une nouvelle.
var migrations = []string{
	`CREATE TABLE meta (
		cle    TEXT PRIMARY KEY,
		valeur TEXT NOT NULL
	);
	CREATE TABLE entites (
		id INTEGER PRIMARY KEY
	);
	CREATE TABLE composants (
		entite_id INTEGER NOT NULL REFERENCES entites(id) ON DELETE CASCADE,
		type      TEXT    NOT NULL,
		donnees   TEXT    NOT NULL,
		PRIMARY KEY (entite_id, type)
	);`,
	// 1 → 2 : comptes des joueurs (étape 3).
	`CREATE TABLE comptes (
		cle        TEXT PRIMARY KEY,
		nom        TEXT    NOT NULL,
		hash       BLOB    NOT NULL,
		sel        BLOB    NOT NULL,
		iterations INTEGER NOT NULL,
		cree_le    TEXT    NOT NULL
	);`,
	// 2 → 3 : journal de la monnaie (étape 5c). Jamais modifié ni vidé.
	`CREATE TABLE transactions (
		id        INTEGER PRIMARY KEY,
		tick      INTEGER NOT NULL,
		temps_jeu INTEGER NOT NULL,
		le        TEXT    NOT NULL,
		de        TEXT    NOT NULL,
		vers      TEXT    NOT NULL,
		de_nom    TEXT    NOT NULL,
		vers_nom  TEXT    NOT NULL,
		montant   INTEGER NOT NULL CHECK (montant > 0),
		motif     TEXT    NOT NULL
	);
	CREATE INDEX transactions_de ON transactions (de);
	CREATE INDEX transactions_vers ON transactions (vers);`,
	// 3 → 4 : rôles et bannissements (étape 8a).
	`ALTER TABLE comptes ADD COLUMN role TEXT NOT NULL DEFAULT 'joueur';
	ALTER TABLE comptes ADD COLUMN banni_jusqua TEXT NOT NULL DEFAULT '';
	ALTER TABLE comptes ADD COLUMN motif_ban TEXT NOT NULL DEFAULT '';`,
}

// Clés de la table meta.
const (
	keyTick     = "tick"
	keyGameTime = "temps_jeu_ms"
	keyNextID   = "prochain_id"
	keySavedAt  = "sauvegarde_le"
	keyNextTx   = "prochaine_transaction"
)

// Store est une base SQLite.
type Store struct {
	db       *sql.DB
	readOnly bool

	// Sauvegarde incrémentale : empreinte de chaque composant tel qu'il est
	// en base (connue après Load ou une première sauvegarde complète).
	mu     sync.Mutex
	synced bool
	seed   maphash.Seed
	saved  map[ecs.EntityID]map[string]uint64
	stats  persistence.SaveStats
}

var (
	_ persistence.Store          = (*Store)(nil)
	_ persistence.SaveReporter   = (*Store)(nil)
	_ accounts.Store             = (*Store)(nil)
	_ persistence.TransactionLog = (*Store)(nil)
	_ accounts.AdminStore        = (*Store)(nil)
)

// Open ouvre (ou crée) la base, active le mode WAL et applique les
// migrations nécessaires.
func Open(path string) (*Store, error) {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("création du dossier de la base : %w", err)
		}
	}
	dsn := "file:" + path +
		"?_pragma=journal_mode(WAL)" +
		"&_pragma=synchronous(NORMAL)" +
		"&_pragma=foreign_keys(1)" +
		"&_pragma=busy_timeout(5000)" +
		"&_txlock=immediate"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	// Un seul écrivain : le serveur. Une seule connexion évite toute
	// contention interne.
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// OpenReadOnly ouvre une base existante en lecture seule, sans la modifier.
// Utilisable pendant que le serveur tourne (le mode WAL le permet).
func OpenReadOnly(path string) (*Store, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+path+"?mode=ro&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, readOnly: true}
	v, err := s.SchemaVersion(context.Background())
	if err != nil {
		db.Close()
		return nil, err
	}
	if v != len(migrations) {
		db.Close()
		return nil, fmt.Errorf("schéma en version %d, attendu %d", v, len(migrations))
	}
	return s, nil
}

// JournalMode renvoie le mode de journal effectif (« wal » attendu).
func (s *Store) JournalMode(ctx context.Context) (string, error) {
	var mode string
	err := s.db.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode)
	return mode, err
}

// SchemaVersion renvoie la version du schéma.
func (s *Store) SchemaVersion(ctx context.Context) (int, error) {
	var v int
	err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v)
	return v, err
}

func (s *Store) migrate(ctx context.Context) error {
	v, err := s.SchemaVersion(ctx)
	if err != nil {
		return fmt.Errorf("lecture de la version du schéma : %w", err)
	}
	if v > len(migrations) {
		return fmt.Errorf("la base est en version %d, ce serveur ne connaît que la version %d : mettez le serveur à jour", v, len(migrations))
	}
	for ; v < len(migrations); v++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[v]); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %d → %d : %w", v, v+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", v+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// Load implémente persistence.Store.
func (s *Store) Load(ctx context.Context) (*persistence.State, error) {
	meta := map[string]string{}
	rows, err := s.db.QueryContext(ctx, "SELECT cle, valeur FROM meta")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			rows.Close()
			return nil, err
		}
		meta[k] = v
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, ok := meta[keyTick]; !ok {
		return nil, nil // base vide : aucun monde sauvegardé
	}

	st := &persistence.State{}
	if st.Clock.Tick, err = strconv.ParseUint(meta[keyTick], 10, 64); err != nil {
		return nil, fmt.Errorf("meta %s : %w", keyTick, err)
	}
	if st.Clock.GameTimeMs, err = strconv.ParseInt(meta[keyGameTime], 10, 64); err != nil {
		return nil, fmt.Errorf("meta %s : %w", keyGameTime, err)
	}
	next, err := strconv.ParseUint(meta[keyNextID], 10, 64)
	if err != nil {
		return nil, fmt.Errorf("meta %s : %w", keyNextID, err)
	}
	st.World.NextID = ecs.EntityID(next)
	if t, err := time.Parse(time.RFC3339Nano, meta[keySavedAt]); err == nil {
		st.SavedAt = t
	}
	st.NextTransaction = 1
	if v, ok := meta[keyNextTx]; ok {
		if st.NextTransaction, err = strconv.ParseUint(v, 10, 64); err != nil {
			return nil, fmt.Errorf("meta %s : %w", keyNextTx, err)
		}
	}

	// Entités, puis composants, dans l'ordre des identifiants.
	idx := map[ecs.EntityID]int{}
	rows, err = s.db.QueryContext(ctx, "SELECT id FROM entites ORDER BY id")
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		idx[ecs.EntityID(id)] = len(st.World.Entities)
		st.World.Entities = append(st.World.Entities, ecs.EntitySnapshot{
			ID: ecs.EntityID(id), Components: map[string]json.RawMessage{},
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, "SELECT entite_id, type, donnees FROM composants")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var typ, data string
		if err := rows.Scan(&id, &typ, &data); err != nil {
			return nil, err
		}
		i, ok := idx[ecs.EntityID(id)]
		if !ok {
			return nil, fmt.Errorf("composant %q rattaché à une entité %d absente", typ, id)
		}
		st.World.Entities[i].Components[typ] = json.RawMessage(data)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.remember(st)
	return st, nil
}

// remember note l'empreinte de ce qui est en base (après Load ou Save).
func (s *Store) remember(st *persistence.State) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = s.fingerprints(st)
	s.synced = true
}

func (s *Store) fingerprints(st *persistence.State) map[ecs.EntityID]map[string]uint64 {
	if s.seed == (maphash.Seed{}) {
		s.seed = maphash.MakeSeed()
	}
	out := make(map[ecs.EntityID]map[string]uint64, len(st.World.Entities))
	for _, e := range st.World.Entities {
		m := make(map[string]uint64, len(e.Components))
		for typ, data := range e.Components {
			m[typ] = maphash.Bytes(s.seed, data)
		}
		out[e.ID] = m
	}
	return out
}

// LastSaveStats implémente persistence.SaveReporter.
func (s *Store) LastSaveStats() persistence.SaveStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}

// Save implémente persistence.Store. Tout est écrit dans une seule
// transaction : en cas de coupure, la base garde l'état précédent complet.
func (s *Store) Save(ctx context.Context, st *persistence.State) (err error) {
	if st == nil {
		return errors.New("état nil")
	}
	if s.readOnly {
		return errors.New("base ouverte en lecture seule")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tx.Rollback()
		}
	}()

	// Sauvegarde incrémentale : seuls les entités et composants ajoutés,
	// modifiés ou supprimés depuis la dernière sauvegarde (ou le chargement)
	// sont écrits. Sans référence (première sauvegarde d'une base qui n'a pas
	// été chargée), on remplace tout.
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.fingerprints(st)
	stats := persistence.SaveStats{Full: !s.synced}
	if !s.synced {
		if _, err = tx.ExecContext(ctx, "DELETE FROM composants"); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM entites"); err != nil {
			return err
		}
	}
	prev := s.saved
	if !s.synced {
		prev = nil
	}
	insE, err := tx.PrepareContext(ctx, "INSERT OR IGNORE INTO entites (id) VALUES (?)")
	if err != nil {
		return err
	}
	defer insE.Close()
	insC, err := tx.PrepareContext(ctx, `INSERT INTO composants (entite_id, type, donnees) VALUES (?, ?, ?)
		ON CONFLICT(entite_id, type) DO UPDATE SET donnees = excluded.donnees`)
	if err != nil {
		return err
	}
	defer insC.Close()
	delC, err := tx.PrepareContext(ctx, "DELETE FROM composants WHERE entite_id = ? AND type = ?")
	if err != nil {
		return err
	}
	defer delC.Close()
	for _, e := range st.World.Entities {
		old, known := prev[e.ID]
		if !known {
			if _, err = insE.ExecContext(ctx, int64(e.ID)); err != nil {
				return fmt.Errorf("entité %d : %w", e.ID, err)
			}
			stats.Written++
		}
		for typ, data := range e.Components {
			if h, ok := old[typ]; ok && h == next[e.ID][typ] {
				continue
			}
			if _, err = insC.ExecContext(ctx, int64(e.ID), typ, string(data)); err != nil {
				return fmt.Errorf("composant %q de l'entité %d : %w", typ, e.ID, err)
			}
			stats.Written++
		}
		for typ := range old {
			if _, still := e.Components[typ]; !still {
				if _, err = delC.ExecContext(ctx, int64(e.ID), typ); err != nil {
					return fmt.Errorf("composant %q de l'entité %d : %w", typ, e.ID, err)
				}
				stats.Deleted++
			}
		}
	}
	for id := range prev {
		if _, still := next[id]; still {
			continue
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM composants WHERE entite_id = ?", int64(id)); err != nil {
			return fmt.Errorf("entité %d : %w", id, err)
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM entites WHERE id = ?", int64(id)); err != nil {
			return fmt.Errorf("entité %d : %w", id, err)
		}
		stats.Deleted++
	}

	// Journal de la monnaie : ajout seulement ; une ligne déjà écrite (même
	// numéro) est ignorée, ce qui rend la sauvegarde rejouable sans doublon.
	if len(st.Journal) > 0 {
		insT, err := tx.PrepareContext(ctx, `INSERT OR IGNORE INTO transactions
			(id, tick, temps_jeu, le, de, vers, de_nom, vers_nom, montant, motif) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer insT.Close()
		for _, t := range st.Journal {
			if _, err = insT.ExecContext(ctx, int64(t.ID), int64(t.Tick), t.TempsJeu, t.Le.UTC().Format(time.RFC3339Nano),
				t.De, t.Vers, t.DeNom, t.VersNom, t.Montant, t.Motif); err != nil {
				return fmt.Errorf("transaction %d : %w", t.ID, err)
			}
		}
	}

	savedAt := st.SavedAt
	if savedAt.IsZero() {
		savedAt = time.Now()
	}
	meta := map[string]string{
		keyTick:     strconv.FormatUint(st.Clock.Tick, 10),
		keyGameTime: strconv.FormatInt(st.Clock.GameTimeMs, 10),
		keyNextID:   strconv.FormatUint(uint64(st.World.NextID), 10),
		keySavedAt:  savedAt.UTC().Format(time.RFC3339Nano),
		keyNextTx:   strconv.FormatUint(max(st.NextTransaction, 1), 10),
	}
	for k, v := range meta {
		if _, err = tx.ExecContext(ctx,
			"INSERT INTO meta (cle, valeur) VALUES (?, ?) ON CONFLICT(cle) DO UPDATE SET valeur = excluded.valeur",
			k, v); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	s.saved, s.synced, s.stats = next, true, stats
	return nil
}

// Close ferme la base (et fusionne le journal WAL dans le fichier principal).
func (s *Store) Close() error {
	if !s.readOnly {
		_, _ = s.db.Exec("PRAGMA wal_checkpoint(TRUNCATE)")
	}
	return s.db.Close()
}

// GetAccount implémente accounts.Store.
func (s *Store) GetAccount(ctx context.Context, key string) (*accounts.Credentials, error) {
	var c accounts.Credentials
	var created, banned string
	err := s.db.QueryRowContext(ctx,
		"SELECT nom, hash, sel, iterations, cree_le, role, banni_jusqua, motif_ban FROM comptes WHERE cle = ?", key).
		Scan(&c.Name, &c.Hash, &c.Salt, &c.Iterations, &created, &c.Role, &banned, &c.BanReason)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	c.BannedUntil, _ = time.Parse(time.RFC3339, banned)
	return &c, nil
}

// SetRole implémente accounts.AdminStore.
func (s *Store) SetRole(ctx context.Context, key, role string) error {
	return s.updateAccount(ctx, "UPDATE comptes SET role = ? WHERE cle = ?", role, key)
}

// SetBan implémente accounts.AdminStore (until nul : levée du bannissement).
func (s *Store) SetBan(ctx context.Context, key string, until time.Time, reason string) error {
	v := ""
	if !until.IsZero() {
		v = until.UTC().Format(time.RFC3339)
	}
	return s.updateAccount(ctx, "UPDATE comptes SET banni_jusqua = ?, motif_ban = ? WHERE cle = ?", v, reason, key)
}

func (s *Store) updateAccount(ctx context.Context, query string, args ...any) error {
	if s.readOnly {
		return errors.New("base ouverte en lecture seule")
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return accounts.ErrUnknown
	}
	return nil
}

// ListAccounts implémente accounts.AdminStore : comptes dont le nom contient
// query (tous si vide), par ordre alphabétique.
func (s *Store) ListAccounts(ctx context.Context, query string, limit int) ([]accounts.Credentials, error) {
	rows, err := s.db.QueryContext(ctx,
		"SELECT nom, cree_le, role, banni_jusqua, motif_ban FROM comptes WHERE cle LIKE ? ORDER BY cle LIMIT ?",
		"%"+strings.ToLower(query)+"%", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []accounts.Credentials
	for rows.Next() {
		var c accounts.Credentials
		var created, banned string
		if err := rows.Scan(&c.Name, &created, &c.Role, &banned, &c.BanReason); err != nil {
			return nil, err
		}
		c.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		c.BannedUntil, _ = time.Parse(time.RFC3339, banned)
		list = append(list, c)
	}
	return list, rows.Err()
}

// CreateAccount implémente accounts.Store.
func (s *Store) CreateAccount(ctx context.Context, key string, c accounts.Credentials) error {
	if s.readOnly {
		return errors.New("base ouverte en lecture seule")
	}
	res, err := s.db.ExecContext(ctx,
		"INSERT INTO comptes (cle, nom, hash, sel, iterations, cree_le) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT(cle) DO NOTHING",
		key, c.Name, c.Hash, c.Salt, c.Iterations, c.CreatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return accounts.ErrNameTaken
	}
	return nil
}

// RecentTransactions renvoie les dernières transactions, de la plus récente
// à la plus ancienne.
func (s *Store) RecentTransactions(ctx context.Context, limit int) ([]persistence.Transaction, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, tick, temps_jeu, le, de, vers, de_nom, vers_nom, montant, motif
		FROM transactions ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []persistence.Transaction
	for rows.Next() {
		var t persistence.Transaction
		var id, tick int64
		var le string
		if err := rows.Scan(&id, &tick, &t.TempsJeu, &le, &t.De, &t.Vers, &t.DeNom, &t.VersNom, &t.Montant, &t.Motif); err != nil {
			return nil, err
		}
		t.ID, t.Tick = uint64(id), uint64(tick)
		t.Le, _ = time.Parse(time.RFC3339Nano, le)
		out = append(out, t)
	}
	return out, rows.Err()
}
