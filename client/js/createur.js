// Mode créateur (administrateurs) : poser, déplacer, modifier et supprimer
// les objets de la carte dans le monde vivant. Le serveur vérifie tout,
// réécrit la carte Tiled et la recharge chez tous les joueurs.

const el = (tag, props = {}, ...enfants) => {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...enfants.filter((x) => x !== null && x !== undefined));
  return e;
};

const ICONES = {
  coffre: "📦", ressource: "🌳", evenement: "✨", apparition_pnj: "🧑", poste: "🛠️", point: "📍",
  zone: "▭", obstacle: "⛔", zone_monstres: "🐺", porte: "🚪", propriete: "🏠",
};
const NOMS = {
  coffre: "Coffre", ressource: "Ressource", evenement: "Événement", apparition_pnj: "PNJ nommé", poste: "Poste de travail",
  point: "Point nommé", zone: "Zone", obstacle: "Obstacle", zone_monstres: "Zone de monstres", porte: "Porte", propriete: "Propriété",
};
// Taille par défaut d'un nouvel objet (cases).
const TAILLES = { zone: [3, 3], zone_monstres: [4, 3] };

export class Createur {
  constructor(scene, envoyer, $, message) {
    this.scene = scene;
    this.envoyer = envoyer;
    this.$ = $;
    this.message = message;
    this.actif = false;
    this.etat = null; // dernier message « createur »
    this.classes = [];
    this.suggestions = {};
    this.selection = 0;
    this.brouillon = null; // objet en cours de création ou de modification
    this.mode = "choisir"; // choisir, poser, deplacer, marcher
    this.classePose = "coffre";
    this.filtre = "";
    const panneau = $("createur");
    // Les touches du jeu ne s'appliquent pas pendant la saisie.
    panneau.addEventListener("keydown", (ev) => {
      if (ev.target.matches("input, select, textarea") && ev.key !== "Escape") ev.stopPropagation();
    });
    $("createur-fermer").addEventListener("click", () => this.basculer());
    scene.surCarteAffichee = () => this.dessiner();
  }

  basculer() {
    this.envoyer({ type: "createur", createur: { op: this.actif ? "fermer" : "ouvrir" } });
  }

  // Message « createur ».
  recevoir(msg) {
    if (msg.classes) this.classes = msg.classes;
    if (msg.suggestions) this.suggestions = msg.suggestions;
    if (!msg.actif) {
      this.actif = false;
      this.etat = null;
      this.brouillon = null;
      this.$("createur").hidden = true;
      this.scene.surClicCase = null;
      this.scene.dessinerCreateur(null);
      this.scene.suivreMoi();
      this.surChange?.();
      return;
    }
    const nouvelleCarte = this.etat?.carte !== msg.carte;
    this.actif = true;
    this.etat = msg;
    this.$("createur").hidden = false;
    if (msg.erreur) {
      this.message(msg.erreur, "erreur");
    } else {
      if (msg.message) this.message(msg.message, "info");
      if (msg.selection) this.choisir(msg.selection, false);
      else if (nouvelleCarte || !this.objet(this.selection)) { this.selection = 0; this.brouillon = null; }
      else if (this.brouillon && !this.brouillon.nouveau) this.choisir(this.selection, false); // valeurs du serveur
      if (!msg.selection && this.mode === "deplacer") this.mode = "choisir";
    }
    this.appliquerMode();
    this.remplir();
    this.dessiner();
    this.surChange?.();
  }

  objet(id) {
    return this.etat?.objets.find((o) => o.id === id);
  }

  classe(nom) {
    return this.classes.find((c) => c.nom === nom);
  }

  choisir(id, centrer = true) {
    const o = this.objet(id);
    if (!o) return;
    this.selection = id;
    this.brouillon = { ...o, proprietes: { ...o.proprietes }, nouveau: false };
    if (this.mode === "poser") this.mode = "choisir";
    if (centrer) this.scene.regarder(o.x, o.y);
    this.appliquerMode();
    this.remplir();
    this.dessiner();
  }

  // Clic sur une case de la carte.
  clic(x, y) {
    if (this.mode === "poser") {
      const c = this.classe(this.classePose);
      const [w, h] = c.point ? [1, 1] : TAILLES[c.nom] ?? [1, 1];
      const proprietes = {};
      for (const m of c.membres) proprietes[m.nom] = m.defaut;
      this.selection = 0;
      this.brouillon = { nouveau: true, classe: c.nom, nom: "", x, y, w, h, forme: c.point ? "point" : "rectangle", proprietes, modifiable: true };
      this.mode = "choisir";
    } else if (this.mode === "deplacer" && this.brouillon) {
      this.brouillon.x = x;
      this.brouillon.y = y;
      this.mode = "choisir";
      if (!this.brouillon.nouveau) this.enregistrer(true);
    } else {
      // L'objet le plus petit qui couvre la case.
      const sous = (this.etat?.objets ?? []).filter((o) => x >= o.x && x < o.x + o.w && y >= o.y && y < o.y + o.h)
        .sort((a, b) => a.w * a.h - b.w * b.h);
      if (sous.length) {
        // Clics répétés sur la même case : objet suivant.
        const i = sous.findIndex((o) => o.id === this.selection);
        this.choisir(sous[(i + 1) % sous.length].id, false);
        return;
      }
      this.selection = 0;
      this.brouillon = null;
    }
    this.appliquerMode();
    this.remplir();
    this.dessiner();
  }

  appliquerMode() {
    this.scene.surClicCase = this.actif && this.mode !== "marcher" ? (x, y) => this.clic(x, y) : null;
  }

  dessiner() {
    if (!this.actif || !this.etat || this.scene.carte?.nom !== this.etat.carte) {
      this.scene.dessinerCreateur(null);
      return;
    }
    const couleurs = Object.fromEntries(this.classes.map((c) => [c.nom, c.couleur]));
    couleurs.porte ??= "#ffd080";
    couleurs.propriete ??= "#ffd700";
    const b = this.brouillon;
    const objets = b && !b.nouveau ? this.etat.objets.map((o) => (o.id === b.id ? { ...o, x: b.x, y: b.y, w: b.w, h: b.h, nom: b.nom } : o)) : this.etat.objets;
    this.scene.dessinerCreateur(objets, this.selection, b?.nouveau ? b : null, couleurs, ICONES);
  }

  enregistrer(deplacer = false) {
    const b = this.brouillon;
    if (!b) return;
    const op = {
      op: b.nouveau ? "ajouter" : "modifier", objet: b.id, classe: b.classe, nom: b.nom,
      x: b.x, y: b.y, w: b.w, h: b.h, deplacer: b.nouveau || deplacer || this.aBouge(b), proprietes: b.proprietes,
    };
    this.envoyer({ type: "createur", createur: op });
  }

  aBouge(b) {
    const o = this.objet(b.id);
    return o && (o.x !== b.x || o.y !== b.y || o.w !== b.w || o.h !== b.h);
  }

  // --- Panneau ---

  remplir() {
    const zone = this.$("createur-contenu");
    if (!this.etat) return;
    zone.replaceChildren();
    this.$("createur-titre").textContent = `Créateur — ${this.etat.carte}`;

    // Modes.
    const modes = el("div", { className: "createur-modes" });
    const bouton = (id, texte, titre) => {
      const b = el("button", { textContent: texte, title: titre, className: this.mode === id ? "actif" : "" });
      b.onclick = () => {
        this.mode = this.mode === id && id !== "choisir" ? "choisir" : id;
        this.appliquerMode();
        this.remplir();
      };
      modes.append(b);
    };
    bouton("choisir", "👆 Choisir", "Toucher un objet pour le modifier");
    bouton("marcher", "🚶 Marcher", "Toucher la carte déplace le personnage");
    const choix = el("select", { title: "Objet à poser" });
    for (const c of this.classes) choix.append(el("option", { value: c.nom, textContent: `${ICONES[c.nom] ?? ""} ${NOMS[c.nom] ?? c.nom}`, selected: c.nom === this.classePose }));
    choix.onchange = () => { this.classePose = choix.value; this.mode = "poser"; this.appliquerMode(); this.remplir(); };
    const poser = el("button", { textContent: "＋ Poser", className: this.mode === "poser" ? "actif" : "", title: "Puis toucher une case" });
    poser.onclick = () => { this.mode = this.mode === "poser" ? "choisir" : "poser"; this.appliquerMode(); this.remplir(); };
    modes.append(el("span", { className: "createur-poser" }, choix, poser));
    zone.append(modes);
    if (this.mode === "poser") zone.append(el("p", { className: "createur-aide", textContent: `Touchez la case où poser : ${NOMS[this.classePose] ?? this.classePose}.` }));
    if (this.mode === "deplacer") zone.append(el("p", { className: "createur-aide", textContent: "Touchez la nouvelle case (coin haut-gauche)." }));

    if (this.brouillon) zone.append(this.formulaire(this.brouillon));
    else zone.append(this.liste());
  }

  liste() {
    const bloc = el("div");
    const recherche = el("input", { type: "search", placeholder: "Chercher un objet…", value: this.filtre });
    recherche.oninput = () => { this.filtre = recherche.value; this.remplirListe(ul); };
    const ul = el("ul", { className: "createur-liste" });
    bloc.append(el("p", { className: "createur-aide", textContent: "Touchez un objet sur la carte ou dans la liste." }), recherche, ul);
    this.remplirListe(ul);
    return bloc;
  }

  remplirListe(ul) {
    const f = this.filtre.toLowerCase();
    ul.replaceChildren(...this.etat.objets
      .filter((o) => !f || `${o.nom} ${o.classe} ${NOMS[o.classe] ?? ""}`.toLowerCase().includes(f))
      .map((o) => {
        const li = el("li", {}, el("button", { textContent: `${ICONES[o.classe] ?? "▪"} ${o.nom || "(sans nom)"}`, onclick: () => this.choisir(o.id) }),
          el("span", { className: "createur-discret", textContent: ` ${NOMS[o.classe] ?? o.classe} (${o.x} ; ${o.y})` }));
        return li;
      }));
  }

  formulaire(b) {
    const c = this.classe(b.classe);
    const form = el("form", { className: "createur-form" });
    form.onsubmit = (ev) => { ev.preventDefault(); this.enregistrer(); };
    form.append(el("h3", { textContent: `${ICONES[b.classe] ?? ""} ${b.nouveau ? "Nouveau : " : ""}${NOMS[b.classe] ?? b.classe}${b.nouveau ? "" : ` #${b.id}`}` }));
    if (c?.aide) form.append(el("p", { className: "createur-aide", textContent: c.aide }));
    if (!b.modifiable || !c) {
      form.append(el("p", { className: "createur-aide", textContent: "Cet objet se modifie dans Tiled (portes et propriétés sont liées à d'autres cartes et aux actes)." }));
      for (const [k, v] of Object.entries(b.proprietes)) form.append(el("div", { className: "createur-discret", textContent: `${k} : ${v}` }));
      form.append(this.boutons([["Retour", () => this.annuler(), "secondaire"]]));
      return form;
    }
    const ligne = (libelle, champ, aide) => {
      const l = el("label", {}, el("span", { textContent: libelle }), champ);
      if (aide) l.append(el("small", { textContent: aide }));
      form.append(l);
    };
    const nom = el("input", { value: b.nom ?? "", required: !!c.nom_obligatoire, maxLength: 60 });
    nom.oninput = () => { b.nom = nom.value; this.dessiner(); };
    ligne(c.nom_obligatoire ? "Nom *" : "Nom", nom, c.nom_obligatoire ? "unique sur la carte pour ce type d'objet" : "");

    // Position et taille (cases).
    const pos = el("div", { className: "createur-pos" });
    const nombre = (cle, min) => {
      const i = el("input", { type: "number", value: b[cle], min, step: 1 });
      i.oninput = () => { b[cle] = Math.max(min, Math.floor(Number(i.value) || 0)); this.dessiner(); };
      pos.append(el("label", {}, el("span", { textContent: cle.toUpperCase() }), i));
    };
    nombre("x", 0); nombre("y", 0);
    if (b.forme === "rectangle") { nombre("w", 1); nombre("h", 1); }
    const deplacer = el("button", { type: "button", textContent: "📍 Toucher la carte", className: "secondaire" });
    deplacer.onclick = () => { this.mode = "deplacer"; this.appliquerMode(); this.remplir(); };
    pos.append(deplacer);
    form.append(pos);
    if (b.forme === "ellipse" || b.forme === "polygone") form.append(el("p", { className: "createur-aide", textContent: `Forme ${b.forme} : on peut la déplacer, sa forme se modifie dans Tiled.` }));

    // Propriétés de la classe.
    for (const m of c.membres) {
      let champ;
      const v = b.proprietes[m.nom] ?? m.defaut;
      if (m.type === "bool") {
        champ = el("input", { type: "checkbox", checked: !!v });
        champ.onchange = () => { b.proprietes[m.nom] = champ.checked; };
      } else if (m.valeurs?.length) {
        champ = el("select");
        for (const x of m.valeurs) champ.append(el("option", { value: x, textContent: x, selected: x === v }));
        champ.onchange = () => { b.proprietes[m.nom] = champ.value; };
      } else if (m.type === "int" || m.type === "float") {
        champ = el("input", { type: "number", value: v, step: m.type === "int" ? 1 : "any" });
        champ.oninput = () => { b.proprietes[m.nom] = Number(champ.value) || 0; };
      } else {
        champ = el("input", { value: v ?? "", required: !!m.obligatoire });
        if (m.suggestions && this.suggestions[m.suggestions]?.length) {
          const id = `createur-sugg-${m.suggestions}`;
          champ.setAttribute("list", id);
          if (!document.getElementById(id)) {
            document.body.append(el("datalist", { id }, ...this.suggestions[m.suggestions].map((s) => el("option", { value: s }))));
          }
        }
        champ.oninput = () => { b.proprietes[m.nom] = champ.value; };
      }
      ligne(m.nom.replaceAll("_", " ") + (m.obligatoire ? " *" : ""), champ, m.aide);
    }

    const actions = [[b.nouveau ? "Créer" : "Enregistrer", null, "principal"]];
    if (!b.nouveau) {
      actions.push(["Dupliquer", () => this.dupliquer(), "secondaire"]);
      actions.push(["Supprimer", () => this.supprimer(), "danger"]);
    }
    actions.push([b.nouveau ? "Annuler" : "Fermer", () => this.annuler(), "secondaire"]);
    form.append(this.boutons(actions));
    return form;
  }

  boutons(liste) {
    const d = el("div", { className: "createur-actions" });
    for (const [texte, fn, classe] of liste) {
      const b = el("button", { textContent: texte, className: classe, type: fn ? "button" : "submit" });
      if (fn) b.onclick = fn;
      d.append(b);
    }
    return d;
  }

  annuler() {
    this.brouillon = null;
    this.selection = 0;
    this.mode = "choisir";
    this.appliquerMode();
    this.remplir();
    this.dessiner();
  }

  dupliquer() {
    const b = this.brouillon;
    this.selection = 0;
    this.brouillon = { ...b, nouveau: true, id: 0, nom: b.nom ? `${b.nom} 2` : "", x: b.x + b.w, proprietes: { ...b.proprietes } };
    this.remplir();
    this.dessiner();
  }

  supprimer() {
    const b = this.brouillon;
    if (!confirm(`Supprimer ${NOMS[b.classe] ?? b.classe} « ${b.nom || "#" + b.id} » ?`)) return;
    this.brouillon = null;
    this.envoyer({ type: "createur", createur: { op: "supprimer", objet: b.id } });
  }
}
