// Panneaux Inventaire et Coffre. Le client n'applique aucune règle : il
// envoie des demandes (« objet ») et affiche ce que le serveur renvoie.

const NOMS_EMPLACEMENTS = {
  tete: "Tête", cou: "Cou", torse: "Torse", mains: "Mains", jambes: "Jambes",
  pieds: "Pieds", main_droite: "Main droite", main_gauche: "Main gauche", anneau: "Anneau",
};

// Verbe du bouton « Poser » selon l'objet (graine, animal…).
export function verbePose(d) {
  if (d.tags?.includes("graine")) return "Semer";
  if (d.tags?.includes("elevage")) return "Installer";
  return "Poser";
}

export class Inventaire {
  constructor(envoyer) {
    this.envoyer = envoyer; // fonction(message)
    this.catalogue = new Map();
    this.sac = [];
    this.equipement = {};
    this.emplacements = [];
    this.coffre = null; // { cible, nom, cases }
    this.solde = 0;
    this.proprietes = [];
    this.surPoser = null; // fonction(case, def) : passe en mode « poser »
    this.selection = null; // numéro de case du sac
    this.deplacement = false; // en attente de la case de destination
  }

  definirCatalogue(liste) {
    this.catalogue = new Map(liste.map((d) => [d.id, d]));
  }

  definir(msg) {
    this.sac = msg.sac;
    this.equipement = msg.equipement;
    this.emplacements = msg.emplacements;
    this.solde = msg.solde ?? 0;
    this.proprietes = msg.proprietes ?? [];
    if (this.selection !== null && !this.sac[this.selection]?.objet) this.selection = null;
  }

  def(id) {
    return this.catalogue.get(id) ?? { id, nom: `Objet inconnu (${id})`, icone: "❓", pile_max: 1 };
  }

  // Une case affichée : icône, quantité, info-bulle.
  caseHTML(pile, i, classes = "") {
    const b = document.createElement("button");
    b.type = "button";
    b.className = `case ${classes}`;
    b.dataset.case = i;
    if (pile?.objet) {
      const d = this.def(pile.objet);
      b.title = `${d.nom}${pile.ref ? ` n° ${pile.ref}` : ""}${d.description ? " — " + d.description : ""}`;
      b.innerHTML = `<span class="icone"></span>${pile.quantite > 1 ? `<span class="qte">${pile.quantite}</span>` : ""}`;
      b.querySelector(".icone").textContent = d.icone || "▪";
    } else {
      b.classList.add("vide");
    }
    return b;
  }

  // --- Panneau Inventaire ---
  remplirInventaire(c) {
    c.replaceChildren();
    const titre = document.createElement("h3");
    titre.textContent = this.deplacement ? "Choisir la case de destination" : "Sac";
    const grille = document.createElement("div");
    grille.className = "grille-inventaire";
    this.sac.forEach((pile, i) => {
      const b = this.caseHTML(pile, i, i === this.selection ? "choisie" : "");
      b.addEventListener("click", () => this.clicSac(i, c));
      grille.append(b);
    });
    c.append(titre, grille);

    if (this.selection !== null) c.append(this.detail(this.selection, c));

    const h = document.createElement("h3");
    h.textContent = "Équipement";
    const eq = document.createElement("div");
    eq.className = "equipement";
    for (const slot of this.emplacements) {
      const ligne = document.createElement("div");
      ligne.className = "ligne-equipement";
      const nom = document.createElement("span");
      nom.textContent = NOMS_EMPLACEMENTS[slot] ?? slot;
      const pile = this.equipement[slot];
      const b = this.caseHTML(pile, slot);
      if (pile?.objet) {
        b.title += " — cliquer pour retirer";
        b.addEventListener("click", () => this.envoyer({ type: "objet", operation: "desequiper", emplacement: slot }));
      }
      const lib = document.createElement("span");
      lib.className = "nom-objet";
      lib.textContent = pile?.objet ? this.def(pile.objet).nom : "—";
      ligne.append(b, nom, lib);
      eq.append(ligne);
    }
    c.append(h, eq);
  }

  clicSac(i, c) {
    if (this.deplacement && this.selection !== null) {
      if (i !== this.selection) this.envoyer({ type: "objet", operation: "ranger", case: this.selection, vers: i });
      this.deplacement = false;
      this.selection = null;
    } else {
      this.selection = this.sac[i]?.objet && this.selection !== i ? i : null;
    }
    this.remplirInventaire(c);
  }

  detail(i, c) {
    const pile = this.sac[i];
    const d = this.def(pile.objet);
    const box = document.createElement("div");
    box.className = "detail-objet";
    const titre = document.createElement("strong");
    titre.textContent = `${d.icone ?? ""} ${d.nom}${pile.ref ? ` n° ${pile.ref}` : ""}${pile.quantite > 1 ? ` × ${pile.quantite}` : ""}`;
    const desc = document.createElement("p");
    desc.textContent = d.description ?? "";
    const tags = document.createElement("p");
    tags.className = "note";
    tags.textContent = d.tags?.length ? d.tags.join(" · ") : "";
    const boutons = document.createElement("div");
    boutons.className = "boutons";
    const bouton = (texte, fn) => {
      const b = document.createElement("button");
      b.className = "secondaire";
      b.textContent = texte;
      b.addEventListener("click", fn);
      boutons.append(b);
    };
    if (d.utilisable) {
      const lire = d.tags?.includes("document");
      bouton(lire ? "Lire" : "Utiliser", () => this.envoyer({ type: "objet", operation: "utiliser", case: i }));
    }
    if (d.emplacement) bouton("Équiper", () => this.envoyer({ type: "objet", operation: "equiper", case: i }));
    if (d.posable) bouton(verbePose(d), () => this.surPoser?.(i, d));
    bouton("Déplacer", () => {
      this.deplacement = true;
      this.remplirInventaire(c);
    });
    bouton("Jeter", () => {
      if (confirm(`Jeter ${d.nom}${pile.quantite > 1 ? ` × ${pile.quantite}` : ""} ? Il sera perdu.`)) {
        this.envoyer({ type: "objet", operation: "jeter", case: i });
        this.selection = null;
      }
    });
    box.append(titre, desc, tags, boutons);
    return box;
  }

  // --- Panneau Coffre ---
  remplirCoffre(c) {
    c.replaceChildren();
    if (!this.coffre) return;
    const aide = document.createElement("p");
    aide.className = "note";
    aide.textContent = "Cliquer un objet pour le prendre ou le déposer.";
    const h1 = document.createElement("h3");
    h1.textContent = "Coffre";
    const g1 = document.createElement("div");
    g1.className = "grille-inventaire";
    this.coffre.cases.forEach((pile, i) => {
      const b = this.caseHTML(pile, i);
      if (pile?.objet) b.addEventListener("click", () => this.envoyer({ type: "objet", operation: "prendre", case: i }));
      g1.append(b);
    });
    const h2 = document.createElement("h3");
    h2.textContent = "Votre sac";
    const g2 = document.createElement("div");
    g2.className = "grille-inventaire";
    this.sac.forEach((pile, i) => {
      const b = this.caseHTML(pile, i);
      if (pile?.objet) b.addEventListener("click", () => this.envoyer({ type: "objet", operation: "deposer", case: i }));
      g2.append(b);
    });
    c.append(aide, h1, g1, h2, g2);
  }
}
