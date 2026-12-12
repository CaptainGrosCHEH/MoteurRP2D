package core

import "github.com/CaptainGrosCHEH/MoteurRP2D/internal/ecs"

// Papiers du registre : pièce d'identité et permis. Le registre fait foi :
// avoir un permis, c'est avoir au registre un permis en vigueur à son nom,
// que l'on porte ou non sa copie papier.

// IdentityOf renvoie le numéro de la pièce d'identité en vigueur d'un
// personnage (0 s'il n'en a pas).
func IdentityOf(w *ecs.World, holder ecs.EntityID) ecs.EntityID {
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, d *Document) {
		if found == 0 && d.Type == DocIdentity && d.Titulaire == holder && d.Statut == DocInForce {
			found = id
		}
	})
	return found
}

// PermitOf renvoie le permis en vigueur (ce jour-là) d'un personnage pour
// un type de permis (0 s'il n'en a pas). permit vaut « identite » pour la
// pièce d'identité.
func PermitOf(w *ecs.World, holder ecs.EntityID, permit string, day int64) ecs.EntityID {
	if permit == DocIdentity {
		return IdentityOf(w, holder)
	}
	var found ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, d *Document) {
		if found == 0 && d.Type == DocPermit && d.Titulaire == holder && d.Permis == permit && d.ValidOn(day) {
			found = id
		}
	})
	return found
}

// HasPermit indique si un personnage a ce permis en vigueur.
func HasPermit(w *ecs.World, holder ecs.EntityID, permit string, day int64) bool {
	return PermitOf(w, holder, permit, day) != 0
}

// PapersOf renvoie les papiers (identité, permis) d'un personnage encore
// au registre en vigueur, expirés compris.
func PapersOf(w *ecs.World, holder ecs.EntityID) []ecs.EntityID {
	var list []ecs.EntityID
	ecs.Each(w, func(id ecs.EntityID, d *Document) {
		if (d.Type == DocIdentity || d.Type == DocPermit) && d.Titulaire == holder && d.Statut == DocInForce {
			list = append(list, id)
		}
	})
	return list
}

// IssuePaper inscrit un papier (pièce d'identité ou permis) au registre.
// Il remplace le papier du même genre que le titulaire avait déjà. Renvoie
// son numéro.
func IssuePaper(w *ecs.World, d Document, day int64) ecs.EntityID {
	ecs.Each(w, func(_ ecs.EntityID, old *Document) {
		if old.Type == d.Type && old.Titulaire == d.Titulaire && old.Permis == d.Permis && old.Statut == DocInForce {
			old.Statut, old.FinJour, old.Motif = DocReplaced, day, "renouvelé"
		}
	})
	d.Statut = DocInForce
	if d.Jour == 0 {
		d.Jour = day
	}
	id := w.NewEntity()
	ecs.Add(w, id, d)
	return id
}

// RevokePermit retire les permis en vigueur d'un personnage pour un type
// de permis ; renvoie le nombre de permis retirés.
func RevokePermit(w *ecs.World, holder ecs.EntityID, permit, reason string, day int64) int {
	n := 0
	ecs.Each(w, func(_ ecs.EntityID, d *Document) {
		if d.Type == DocPermit && d.Titulaire == holder && d.Permis == permit && d.Statut == DocInForce {
			d.Statut, d.FinJour, d.Motif = DocCancelled, day, reason
			n++
		}
	})
	return n
}
