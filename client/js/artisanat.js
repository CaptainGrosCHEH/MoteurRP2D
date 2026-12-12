// Panneau Artisanat : recettes connues, ce qu'il manque, bouton Fabriquer.
// Le serveur calcule tout (« recettes ») ; le client ne fait qu'afficher et
// envoyer « fabriquer ».

export class Artisanat {
  constructor(envoyer, inventaire) {
    this.envoyer = envoyer;
    this.inventaire = inventaire; // pour les noms et icônes des objets
    this.recettes = [];
    this.filtre = "toutes"; // ou "possibles"
    this.poste = null; // tag du poste choisi (« poste:etabli »), ou null : à la main
  }

  // Postes à portée (d'après les recettes), plus le poste choisi.
  postesProches() {
    const tags = new Set(this.recettes.filter((r) => r.poste && r.poste_ok).map((r) => r.poste));
    if (this.poste) tags.add(this.poste);
    return [...tags];
  }

  // À l'ouverture par la touche : garder le poste choisi s'il est encore à
  // portée, sinon revenir aux recettes à la main.
  verifierPoste() {
    if (this.poste && !this.recettes.some((r) => r.poste === this.poste && r.poste_ok)) this.poste = null;
  }

  definir(liste) {
    this.recettes = liste ?? [];
  }

  // Nom lisible d'un tag : le premier objet qui le porte (« Hache »).
  nomTag(tag) {
    for (const d of this.inventaire.catalogue.values()) {
      if (d.tags?.includes(tag)) return { icone: d.icone || "▪", nom: d.nom };
    }
    return { icone: "▪", nom: tag };
  }

  besoin(texte, ok) {
    const li = document.createElement("li");
    li.className = ok ? "ok" : "manque";
    li.textContent = `${ok ? "✔" : "✘"} ${texte}`;
    return li;
  }

  remplir(c) {
    c.replaceChildren();
    if (this.recettes.length === 0) {
      c.innerHTML = "<p>Aucune recette connue : aucun module d'artisanat n'est actif.</p>";
      return;
    }
    // Onglets : à la main, puis chaque poste à portée.
    const onglets = document.createElement("div");
    onglets.className = "boutons filtres onglets";
    for (const tag of [null, ...this.postesProches()]) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "secondaire";
      b.textContent = tag ? `${this.nomTag(tag).icone} ${this.nomTag(tag).nom}` : "✋ À la main";
      b.classList.toggle("actif", this.poste === tag);
      b.addEventListener("click", () => { this.poste = tag; this.remplir(c); });
      onglets.append(b);
    }
    c.append(onglets);

    const filtres = document.createElement("div");
    filtres.className = "boutons filtres";
    for (const [id, libelle] of [["toutes", "Toutes"], ["possibles", "Réalisables"]]) {
      const b = document.createElement("button");
      b.type = "button";
      b.className = "secondaire";
      b.textContent = libelle;
      b.classList.toggle("actif", this.filtre === id);
      b.addEventListener("click", () => { this.filtre = id; this.remplir(c); });
      filtres.append(b);
    }
    c.append(filtres);

    const liste = this.recettes.filter((r) => (r.poste || null) === this.poste && (this.filtre === "toutes" || r.possible));
    if (liste.length === 0) {
      const p = document.createElement("p");
      p.textContent = this.filtre === "toutes" ? "Aucune recette ici."
        : "Rien de réalisable pour l'instant : il vous manque des matériaux.";
      c.append(p);
    }
    if (!this.poste) {
      const p = document.createElement("p");
      p.className = "note";
      p.textContent = "D'autres recettes se font à un établi ou un alambic : approchez-vous-en et choisissez « Travailler ».";
      c.append(p);
    }
    for (const r of liste) {
      const d = this.inventaire.def(r.resultat);
      const bloc = document.createElement("div");
      bloc.className = `recette${r.possible ? " possible" : ""}`;
      const titre = document.createElement("div");
      titre.className = "recette-titre";
      titre.innerHTML = `<span class="icone"></span><span class="nom"></span>`;
      titre.querySelector(".icone").textContent = d.icone || "▪";
      titre.querySelector(".nom").textContent = `${r.nom}${r.quantite > 1 ? ` (× ${r.quantite})` : ""}`;
      titre.title = d.description ?? "";
      bloc.append(titre);

      const besoins = document.createElement("ul");
      for (const i of r.ingredients) {
        const n = i.objet ? this.inventaire.def(i.objet) : this.nomTag(i.tag);
        const nom = i.objet ? n.nom : `${n.nom} ou équivalent`;
        besoins.append(this.besoin(`${i.quantite} × ${n.icone || ""} ${nom} (${i.possede})`, i.possede >= i.quantite));
      }
      for (const o of r.outils) {
        const n = this.nomTag(o.tag);
        besoins.append(this.besoin(`Outil : ${n.icone} ${n.nom}`, o.ok));
      }
      if (r.poste) {
        const n = this.nomTag(r.poste);
        besoins.append(this.besoin(`À côté d'un poste : ${n.icone} ${n.nom}`, r.poste_ok));
      }
      if (r.permis) besoins.append(this.besoin(`Permis : 📃 ${r.permis}`, !!r.permis_ok));
      bloc.append(besoins);

      const b = document.createElement("button");
      b.type = "button";
      b.className = "fabriquer";
      b.textContent = "Fabriquer";
      b.disabled = !r.possible;
      b.addEventListener("click", () => this.envoyer({ type: "fabriquer", recette: r.id }));
      bloc.append(b);
      c.append(bloc);
    }
  }
}
