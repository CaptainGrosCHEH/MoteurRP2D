// Panneau Artisanat : recettes connues, ce qu'il manque, bouton Fabriquer.
// Le serveur calcule tout (« recettes ») ; le client ne fait qu'afficher et
// envoyer « fabriquer ».

export class Artisanat {
  constructor(envoyer, inventaire) {
    this.envoyer = envoyer;
    this.inventaire = inventaire; // pour les noms et icônes des objets
    this.recettes = [];
    this.filtre = "toutes"; // ou "possibles"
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

    const liste = this.recettes.filter((r) => this.filtre === "toutes" || r.possible);
    if (liste.length === 0) {
      const p = document.createElement("p");
      p.textContent = "Rien de réalisable pour l'instant : récoltez des matériaux ou approchez-vous d'un établi.";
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
