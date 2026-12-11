// Panneaux Inventaire et Coffre. Le client n'applique aucune règle : il
// envoie des demandes (« objet ») et affiche ce que le serveur renvoie.

const NOMS_EMPLACEMENTS = {
  tete: "Tête", cou: "Cou", torse: "Torse", mains: "Mains", jambes: "Jambes",
  pieds: "Pieds", main_droite: "Main droite", main_gauche: "Main gauche", anneau: "Anneau",
};

// Caractéristiques : noms affichés ; la vitesse est un multiplicateur
// (affichée en %).
export const NOMS_CARACTERISTIQUES = {
  vie_max: "Vie max", vitesse: "Vitesse", force: "Force", defense: "Défense", recolte: "Récolte", magie: "Magie",
};

export function nomCarac(k) {
  return NOMS_CARACTERISTIQUES[k] ?? k.replaceAll("_", " ");
}

// « +50 % vitesse », « +2 défense ».
export function texteBonus(bonus) {
  return Object.entries(bonus ?? {}).map(([k, v]) => {
    const signe = v >= 0 ? "+" : "−";
    const val = k === "vitesse" ? `${Math.round(Math.abs(v) * 100)} %` : `${Math.abs(v)}`;
    return `${signe}${val} ${nomCarac(k).toLowerCase()}`;
  }).join(", ");
}

export function duree(minutes) {
  if (minutes < 60) return `${minutes} min`;
  const h = Math.floor(minutes / 60), m = minutes % 60;
  return m ? `${h} h ${String(m).padStart(2, "0")}` : `${h} h`;
}

// Ce que fait un effet : bonus et vie par heure.
export function texteEffet(e) {
  const parts = [];
  if (e.bonus) parts.push(texteBonus(e.bonus));
  const vie = e.par_heure?.vie;
  if (vie) parts.push(`${vie > 0 ? "+" : "−"}${Math.abs(vie)} vie par heure`);
  return parts.join(", ");
}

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

  definirCatalogue(liste, effets = [], sorts = []) {
    this.catalogue = new Map(liste.map((d) => [d.id, d]));
    this.effets = new Map(effets.map((e) => [e.id, e]));
    this.sorts = new Map(sorts.map((s) => [s.id, s]));
  }

  sort(id) {
    return this.sorts?.get(id) ?? { id, nom: id, icone: "✨", mana: 0, recharge_s: 1 };
  }

  // Ce que fait un sort, en une ligne.
  texteSort(s) {
    const parts = [`${s.mana} mana`];
    if (s.degats) parts.push(`${s.degats} dégâts (+ magie), portée ${s.portee}`);
    if (s.soin) parts.push(`soigne ${s.soin}`);
    if (s.effet) {
      const e = this.effet(s.effet);
      parts.push(`${e.icone ?? ""} ${e.nom} (${duree(e.duree_minutes)})`);
    }
    if (s.guerit?.length) parts.push(`guérit : ${s.guerit.join(", ")}`);
    parts.push(`recharge ${s.recharge_s} s`);
    return parts.join(" · ");
  }

  effet(id) {
    return this.effets?.get(id) ?? { id, nom: id, icone: "✨", duree_minutes: 0 };
  }

  // Lignes décrivant ce que fait l'objet (porté, utilisé).
  proprietesObjet(d) {
    const lignes = [];
    if (d.bonus && Object.keys(d.bonus).length) lignes.push(`Porté : ${texteBonus(d.bonus)}`);
    if (d.apprend) {
      const s = this.sort(d.apprend);
      lignes.push(`Apprend le sort ${s.icone} ${s.nom} — ${this.texteSort(s)}`);
    }
    if (d.mana > 0) lignes.push(`Rend ${d.mana} mana`);
    if (d.soin > 0) lignes.push(`Soigne ${d.soin} points de vie`);
    if (d.soin < 0) lignes.push(`Fait perdre ${-d.soin} points de vie`);
    if (d.effet) {
      const e = this.effet(d.effet);
      const quoi = texteEffet(e);
      lignes.push(`Effet : ${e.icone ?? ""} ${e.nom} (${duree(e.duree_minutes)})${quoi ? " — " + quoi : ""}`);
    }
    if (d.guerit?.length) lignes.push(`Guérit : ${d.guerit.join(", ")}`);
    if (d.recharge_minutes) lignes.push(`Recharge : ${duree(d.recharge_minutes)}`);
    return lignes;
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
      if (pile?.objet) {
        const d = this.def(pile.objet);
        const bonus = texteBonus(d.bonus);
        lib.textContent = bonus ? `${d.nom} (${bonus})` : d.nom;
      } else {
        lib.textContent = "—";
      }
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
    const effets = document.createElement("ul");
    effets.className = "effets-objet";
    for (const l of this.proprietesObjet(d)) {
      const li = document.createElement("li");
      li.textContent = l;
      effets.append(li);
    }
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
      const lire = d.tags?.includes("document") || d.tags?.includes("parchemin");
      bouton(lire ? "Lire" : "Utiliser", () => this.envoyer({ type: "objet", operation: "utiliser", case: i }));
    }
    if (d.emplacement) bouton("Équiper", () => this.envoyer({ type: "objet", operation: "equiper", case: i }));
    if (d.posable) bouton(verbePose(d), () => this.surPoser?.(i, d));
    bouton("Déplacer", () => {
      this.deplacement = true;
      this.remplirInventaire(c);
    });
    bouton("Jeter au sol", () => {
      if (confirm(`Poser ${d.nom}${pile.quantite > 1 ? ` × ${pile.quantite}` : ""} au sol ? N'importe qui pourra le ramasser ; il disparaîtra au bout d'un moment.`)) {
        this.envoyer({ type: "objet", operation: "jeter", case: i });
        this.selection = null;
      }
    });
    box.append(titre, desc, effets, tags, boutons);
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
    h1.textContent = this.coffre.banque ? "Au coffre" : "Coffre";
    if (this.coffre.banque) {
      aide.textContent = this.coffre.retrait
        ? "Cliquer un objet pour le retirer ou le déposer. Le compte est le même à toutes les banques."
        : "Vous pouvez déposer ; seuls le chef et les officiers retirent du coffre de guilde.";
    }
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
    c.append(aide);
    if (this.coffre.banque) c.append(this.blocArgent());
    c.append(h1, g1, h2, g2);
  }

  // Argent du compte ou du coffre de guilde : déposer, retirer.
  blocArgent() {
    const bloc = document.createElement("form");
    bloc.className = "banque-argent";
    bloc.innerHTML = `<span>💰 <b>${this.coffre.argent ?? 0}</b> pièces au coffre — vous en avez ${this.solde}</span>
      <input type="number" min="1" step="1" placeholder="montant" required>
      <button type="submit" data-op="deposer_argent">Déposer</button>
      ${this.coffre.retrait ? '<button type="submit" data-op="retirer_argent">Retirer</button>' : ""}`;
    bloc.addEventListener("submit", (ev) => {
      ev.preventDefault();
      const n = Math.floor(Number(bloc.querySelector("input").value));
      if (n > 0) this.envoyer({ type: "objet", operation: ev.submitter?.dataset.op ?? "deposer_argent", quantite: n });
    });
    return bloc;
  }
}
