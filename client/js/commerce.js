// Panneaux Échange (entre deux joueurs) et Étal (boutique d'un joueur).
// Le serveur décide de tout ; le client affiche et envoie les demandes.

const el = (tag, props = {}, ...enfants) => {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...enfants);
  return e;
};

export class Commerce {
  constructor(envoyer, inventaire) {
    this.envoyer = envoyer;
    this.inventaire = inventaire;
    this.echange = null; // dernier message « echange » (ouvert, demande, attente)
    this.boutique = null; // dernier message « boutique »
    this.quantite = ""; // quantité choisie pour offrir / mettre en vente (vide : tout)
    this.prix = 5;
  }

  // Une ligne « icône nom × n ».
  ligneObjet(p) {
    const d = this.inventaire.def(p.objet);
    return `${d.icone || "▪"} ${d.nom}${p.ref ? ` n° ${p.ref}` : ""}${p.quantite > 1 ? ` × ${p.quantite}` : ""}`;
  }

  champQuantite() {
    const q = el("input", { type: "number", min: 1, placeholder: "tout", value: this.quantite, className: "petit" });
    q.addEventListener("change", () => { this.quantite = q.value; });
    return el("label", { className: "champ" }, "Quantité ", q);
  }

  grilleSac(surClic) {
    const g = el("div", { className: "grille-inventaire" });
    this.inventaire.sac.forEach((pile, i) => {
      const b = this.inventaire.caseHTML(pile, i);
      if (pile?.objet) b.addEventListener("click", () => surClic(i));
      g.append(b);
    });
    return g;
  }

  // --- Échange ---
  remplirEchange(c) {
    c.replaceChildren();
    const x = this.echange;
    if (!x) return;
    const op = (operation, extra = {}) => this.envoyer({ type: "echange", operation, ...extra });
    const bouton = (texte, fn, classe = "secondaire") => {
      const b = el("button", { type: "button", className: classe, textContent: texte });
      b.addEventListener("click", fn);
      return b;
    };
    if (x.etat === "demande") {
      c.append(el("p", { textContent: `${x.autre.nom} vous propose un échange.` }),
        el("div", { className: "boutons" }, bouton("Accepter", () => op("accepter"), "fabriquer"), bouton("Refuser", () => op("refuser"))));
      return;
    }
    if (x.etat === "attente") {
      c.append(el("p", { textContent: `En attente de la réponse de ${x.autre.nom}…` }),
        el("div", { className: "boutons" }, bouton("Annuler", () => op("annuler"))));
      return;
    }
    const colonne = (titre, o, moi) => {
      const box = el("div", { className: `offre${o.valide ? " valide" : ""}` });
      box.append(el("h3", { textContent: `${titre}${o.valide ? " ✔" : ""}` }));
      const ul = el("ul");
      if (o.objets.length === 0) ul.append(el("li", { className: "note", textContent: "Aucun objet." }));
      o.objets.forEach((p, i) => {
        const li = el("li", { textContent: this.ligneObjet(p) });
        if (moi) {
          li.title = "Cliquer pour retirer de l'offre";
          li.className = "retirable";
          li.addEventListener("click", () => op("retirer", { article: i }));
        }
        ul.append(li);
      });
      box.append(ul);
      if (moi) {
        const a = el("input", { type: "number", min: 0, value: o.argent, className: "petit" });
        a.addEventListener("change", () => op("argent", { montant: Math.max(0, Number(a.value) || 0) }));
        box.append(el("label", { className: "champ" }, "💰 Pièces ", a));
      } else {
        box.append(el("p", { textContent: `💰 ${o.argent} pièces` }));
      }
      return box;
    };
    c.append(el("div", { className: "offres" }, colonne("Vous donnez", x.mien, true), colonne(`${x.autre.nom} donne`, x.sien, false)));
    c.append(el("p", { className: "note", textContent: "Toute modification annule les validations. L'échange se fait quand les deux ont validé." }));
    c.append(el("div", { className: "boutons" },
      bouton(x.mien.valide ? "Validé ✔" : "Valider", () => op("valider"), "fabriquer"), bouton("Annuler l'échange", () => op("annuler"))));
    c.append(el("h3", { textContent: "Votre sac — cliquer pour offrir" }), this.champQuantite(),
      this.grilleSac((i) => op("offrir", { case: i, quantite: Number(this.quantite) || 0 })));
  }

  // --- Étal ---
  remplirBoutique(c) {
    c.replaceChildren();
    const b = this.boutique;
    if (!b) return;
    const op = (operation, extra = {}) => this.envoyer({ type: "boutique", operation, ...extra });
    c.append(el("p", { className: "note", textContent: b.gerant ? "Votre étal : les acheteurs paient directement dans votre bourse, même si vous êtes absent." : `Prix à l'unité ; ${b.vendeur} est payé directement.` }));
    const liste = el("div", { className: "articles" });
    if (b.articles.length === 0) liste.append(el("p", { textContent: b.gerant ? "Rien en vente pour l'instant." : "L'étal est vide." }));
    b.articles.forEach((a, i) => {
      const ligne = el("div", { className: "article" });
      ligne.append(el("span", { className: "nom", textContent: this.ligneObjet(a) }));
      if (b.gerant) {
        const prix = el("input", { type: "number", min: 1, value: a.prix, className: "petit", title: "Prix à l'unité" });
        prix.addEventListener("change", () => op("prix", { article: i, prix: Math.max(1, Number(prix.value) || 1) }));
        const retirer = el("button", { type: "button", className: "secondaire", textContent: "Retirer" });
        retirer.addEventListener("click", () => op("retirer", { article: i }));
        ligne.append(el("label", { className: "champ" }, "💰 ", prix), retirer);
      } else {
        const q = el("input", { type: "number", min: 1, max: a.quantite, value: 1, className: "petit" });
        const acheter = el("button", { type: "button", className: "fabriquer", textContent: `Acheter (${a.prix} p.)` });
        q.addEventListener("input", () => { acheter.textContent = `Acheter (${a.prix * (Number(q.value) || 1)} p.)`; });
        acheter.addEventListener("click", () => op("acheter", { article: i, quantite: Number(q.value) || 1 }));
        if (a.quantite > 1) ligne.append(q);
        ligne.append(acheter);
      }
      liste.append(ligne);
    });
    c.append(liste);
    if (b.gerant) {
      const prix = el("input", { type: "number", min: 1, value: this.prix, className: "petit" });
      prix.addEventListener("change", () => { this.prix = Math.max(1, Number(prix.value) || 1); });
      c.append(el("h3", { textContent: "Mettre en vente — cliquer un objet du sac" }),
        el("div", { className: "champs" }, el("label", { className: "champ" }, "Prix à l'unité ", prix), this.champQuantite()),
        this.grilleSac((i) => op("ajouter", { case: i, quantite: Number(this.quantite) || 0, prix: this.prix })));
    }
  }
}
