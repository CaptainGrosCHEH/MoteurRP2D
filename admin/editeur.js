// Éditeur de données : formulaires pour les fichiers JSON des modules,
// éditeur JSON avec aperçu pour les événements.

const el = (tag, props = {}, ...enfants) => {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...enfants.filter((x) => x !== null && x !== undefined));
  return e;
};

// Champs : t = text, long, num, bool, liste (séparée par des virgules),
// json, choix (valeurs fixes), objet / effet / sort (catalogue).
const EMPLACEMENTS = ["", "tete", "cou", "torse", "mains", "jambes", "pieds", "main_droite", "main_gauche", "anneau"];
const SCHEMAS = {
  objets: { cle: "objets", champs: [
    ["id", "text", "identifiant court (minuscules), le module est ajouté devant"], ["nom", "text"], ["icone", "text", "un emoji"],
    ["description", "long"], ["tags", "liste", "ex. outil:hache, nourriture, meuble"], ["pile_max", "num", "1 par défaut"],
    ["emplacement", "choix", "pour un objet qui s'équipe", EMPLACEMENTS], ["utilisable", "bool"], ["consommable", "bool", "disparaît à l'usage"],
    ["posable", "bool", "peut être posé sur une propriété"], ["bonus", "json", 'porté : {"defense": 2, "vitesse": 0.2}'],
    ["soin", "num", "à l'usage (négatif : dégâts)"], ["effet", "effet"], ["guerit", "liste", "tags d'effets retirés"],
    ["recharge_minutes", "num"], ["mana", "num", "mana rendu à l'usage"], ["apprend", "sort", "sort appris à l'usage"],
  ] },
  recettes: { cle: "recettes", champs: [
    ["id", "text"], ["nom", "text"], ["resultat", "objet"], ["quantite", "num", "1 par défaut"],
    ["ingredients", "json", '[{"objet": "artisanat.bois", "quantite": 2}, {"tag": "materiau:bois", "quantite": 1}]'],
    ["outils", "liste", "tags d'outils (non consommés)"], ["poste", "text", "tag de poste, ex. poste:etabli"],
  ] },
  effets: { cle: "effets", champs: [
    ["id", "text"], ["nom", "text"], ["icone", "text"], ["description", "long"], ["duree_minutes", "num", "minutes de jeu"],
    ["bonus", "json", '{"vitesse": 0.5}'], ["par_heure", "json", '{"vie": -8}'], ["tags", "liste", "ex. poison"],
  ] },
  sorts: { cle: "sorts", champs: [
    ["id", "text"], ["nom", "text"], ["icone", "text"], ["description", "long"], ["mana", "num"], ["recharge_s", "num", "secondes réelles"],
    ["cible", "choix", "", ["soi", "monstre"]], ["portee", "num", "cases (5 par défaut)"], ["degats", "num", "sur un monstre"],
    ["soin", "num", "sur soi"], ["effet", "effet", "sur soi"], ["guerit", "liste", "tags d'effets retirés"],
  ] },
  monstres: { cle: "monstres", champs: [
    ["id", "text"], ["nom", "text"], ["icone", "text"], ["vie", "num"], ["attaque", "num", "0 : ne se défend pas"], ["defense", "num"],
    ["vitesse", "num", "cases/s (2 par défaut)"], ["aggro", "num", "rayon d'attaque spontanée (0 : jamais)"], ["recharge", "num", "s entre deux coups"],
    ["argent", "num"], ["butin", "json", '[{"objet": "bestiaire.viande", "min": 1, "max": 2, "chance": 100}]'],
  ] },
  cultures: { cle: "cultures", champs: [
    ["id", "text"], ["nom", "text"], ["graine", "objet"], ["produit", "objet"], ["quantite", "num"], ["graines_rendues", "num"],
    ["croissance_heures", "num"], ["etapes", "liste", "icônes de la pousse à la maturité"], ["arrosage", "bool"],
  ] },
  animaux: { cle: "animaux", champs: [
    ["id", "text"], ["nom", "text"], ["objet", "objet"], ["icone", "text"], ["nourriture", "text", "tag de ce qu'il mange"],
    ["produit", "objet"], ["quantite", "num"], ["production_heures", "num"], ["stock_max", "num"],
  ] },
  pnj: { cle: "pnj", champs: [
    ["id", "text"], ["nom", "text"], ["apparence", "text", "villageois, notaire, ou un emoji (💂, 🐈…)"], ["variante", "num", "teinte d'un villageois"],
    ["dialogue", "text", "événement lancé quand on lui parle (vide : muet)"], ["vitesse", "num", "cases/s (2,5 par défaut)"],
    ["repliques", "json", '["Bonjour !", "Belle journée."] — dites quand un joueur passe à 3 cases'],
    ["emploi_du_temps", "json", '[{"de": 7, "a": 12, "activite": "rester", "lieu": "devant_forge", "replique": "Au travail !"}, {"de": 22, "a": 7, "activite": "dormir"}] — activités : rester, flaner, patrouiller (lieux: [...]), dormir ; lieu = point ou zone de la carte'],
  ] },
  module: { champs: [
    ["nom", "text"], ["version", "text"], ["description", "long"], ["requires", "liste", "modules exigés (à éviter)"],
    ["optional", "liste", "modules utilisés s'ils sont présents"], ["reglages", "json", '{"cle": {"type": "nombre", "defaut": 1, "description": "…"}}'],
  ] },
};

export class Editeur {
  constructor(api, message, demander) {
    this.api = api;
    this.message = message;
    this.demander = demander;
    this.index = null;
    this.catalogue = { objets: [], effets: [], sorts: [] };
    this.module = null;
    this.fichier = null; // objets, recettes… ou nom d'événement (module = "evenements")
    this.contenu = null;
    this.sel = { cle: null, i: -1 };
    this.modifie = false;
  }

  async ouvrir(menu, zone) {
    this.menuZone = menu;
    this.zone = zone;
    [this.index, this.catalogue] = await Promise.all([this.api("GET", "/api/donnees"), this.api("GET", "/api/donnees/catalogue")]);
    this.module ??= this.index.modules[0]?.id;
    this.menu();
  }

  menu() {
    const m = this.menuZone;
    m.replaceChildren();
    const choix = el("select");
    for (const mod of this.index.modules) choix.append(el("option", { value: mod.id, textContent: `${mod.id}${mod.actif ? "" : " (inactif)"}`, selected: mod.id === this.module }));
    choix.onchange = () => { this.module = choix.value; this.menu(); };
    m.append(el("h4", { textContent: "Module" }), choix);
    const mod = this.index.modules.find((x) => x.id === this.module);
    if (mod) {
      m.append(el("h4", { textContent: "Fichiers" }));
      for (const f of ["module", ...this.index.types]) {
        const existe = mod.fichiers.includes(f);
        const b = el("button", { className: `lien${this.fichier === f && this.module === mod.id ? " actif" : ""}`, textContent: `${f}.json${existe ? "" : " (+ créer)"}` });
        b.onclick = () => this.charger(mod.id, f);
        m.append(b);
      }
    }
    const nouveau = el("button", { className: "secondaire petit", textContent: "+ Nouveau module" });
    nouveau.onclick = async () => {
      const v = await this.demander("Nouveau module", [{ nom: "id", libelle: "Identifiant (minuscules)" }, { nom: "nom", libelle: "Nom" }, { nom: "description", libelle: "Description" }]);
      if (!v) return;
      try {
        const r = await this.api("POST", "/api/donnees/modules", v);
        this.message(r.message);
        this.module = v.id;
        await this.ouvrir(this.menuZone, this.zone);
      } catch (e) { this.message(e.message, true); }
    };
    m.append(el("p", {}, nouveau));
    m.append(el("h4", { textContent: "Événements et dialogues" }));
    for (const ev of this.index.evenements) {
      const b = el("button", { className: `lien${this.module === "evenements" && this.fichier === ev ? " actif" : ""}`, textContent: ev });
      b.onclick = () => this.charger("evenements", ev);
      m.append(b);
    }
    const nouvelEv = el("button", { className: "secondaire petit", textContent: "+ Nouvel événement" });
    nouvelEv.onclick = async () => {
      const v = await this.demander("Nouvel événement", [{ nom: "nom", libelle: "Nom du fichier (minuscules, - et _) : à indiquer dans la propriété « script » de l'objet Tiled" }]);
      if (v?.nom) this.charger("evenements", v.nom, { commandes: [{ message: "Bonjour !" }] });
    };
    m.append(el("p", {}, nouvelEv));
  }

  async charger(module, fichier, modele) {
    if (this.modifie && !confirm("Abandonner les modifications non enregistrées ?")) return;
    try {
      const r = await this.api("GET", `/api/donnees/${encodeURIComponent(module)}/${encodeURIComponent(fichier)}`);
      if (module !== "evenements") this.module = module;
      this.moduleCourant = module;
      this.fichier = fichier;
      this.contenu = r.contenu ?? modele ?? this.vide(fichier);
      this.sel = { cle: null, i: -1 };
      this.modifie = !r.existe;
      this.menu();
      this.afficher();
    } catch (e) { this.message(e.message, true); }
  }

  vide(fichier) {
    if (fichier === "ferme") return { cultures: [], animaux: [] };
    const s = SCHEMAS[fichier];
    return s?.cle ? { [s.cle]: [] } : {};
  }

  async enregistrer() {
    try {
      const r = await this.api("PUT", `/api/donnees/${encodeURIComponent(this.moduleCourant)}/${encodeURIComponent(this.fichier)}`, { contenu: this.contenu });
      this.modifie = false;
      const av = r.avertissements?.length ? ` Avertissements : ${r.avertissements.join(" · ")}` : "";
      this.message(r.message + av, !!av);
      this.index = await this.api("GET", "/api/donnees");
      this.catalogue = await this.api("GET", "/api/donnees/catalogue");
      this.menu();
      this.afficher();
    } catch (e) { this.message(e.message, true); }
  }

  barre(...extra) {
    const titre = el("strong", { className: this.modifie ? "modifie" : "", textContent: this.moduleCourant === "evenements" ? `Événement ${this.fichier}` : `${this.moduleCourant}/${this.fichier}.json` });
    const sauver = el("button", { textContent: "Enregistrer" });
    sauver.onclick = () => this.enregistrer();
    return el("div", { className: "barre" }, titre, sauver, ...extra);
  }

  afficher() {
    this.zone.replaceChildren();
    if (this.moduleCourant === "evenements") return this.afficherEvenement();
    if (this.fichier === "module") {
      this.zone.append(this.barre(), this.formulaire(SCHEMAS.module, this.contenu, true));
      return;
    }
    const cles = this.fichier === "ferme" ? ["cultures", "animaux"] : [SCHEMAS[this.fichier].cle];
    this.zone.append(this.barre(el("span", { className: "note", textContent: "Les modifications enregistrées s'appliquent aussitôt (rechargement à chaud) ; la version précédente est gardée dans l'historique." })));
    for (const cle of cles) {
      const liste = (this.contenu[cle] ??= []);
      const schema = SCHEMAS[cle] ?? SCHEMAS[this.fichier];
      const entrees = el("div", { className: "entrees" });
      liste.forEach((x, i) => {
        const b = el("button", { className: this.sel.cle === cle && this.sel.i === i ? "actif" : "", textContent: `${x.icone ?? ""} ${x.id ?? "?"}${x.nom ? " — " + x.nom : ""}` });
        b.onclick = () => { this.sel = { cle, i }; this.afficher(); };
        entrees.append(b);
      });
      const ajouter = el("button", { className: "secondaire", textContent: "+ Ajouter" });
      ajouter.onclick = () => { liste.push({ id: "nouveau", nom: "Nouveau" }); this.sel = { cle, i: liste.length - 1 }; this.modifie = true; this.afficher(); };
      entrees.append(ajouter);
      if (cles.length > 1) this.zone.append(el("h3", { textContent: cle }));
      this.zone.append(entrees);
      if (this.sel.cle === cle && liste[this.sel.i]) {
        const x = liste[this.sel.i];
        const dupliquer = el("button", { className: "secondaire petit", textContent: "Dupliquer" });
        dupliquer.onclick = () => { liste.push({ ...structuredClone(x), id: `${x.id}_copie` }); this.sel.i = liste.length - 1; this.modifie = true; this.afficher(); };
        const supprimer = el("button", { className: "danger petit", textContent: "Supprimer" });
        supprimer.onclick = () => {
          if (!confirm(`Supprimer « ${x.id} » ? (pensez aux objets qui l'utilisent)`)) return;
          liste.splice(this.sel.i, 1); this.sel = { cle: null, i: -1 }; this.modifie = true; this.afficher();
        };
        this.zone.append(el("div", { className: "barre" }, dupliquer, supprimer), this.formulaire(schema, x));
      }
    }
  }

  // Formulaire d'une entrée : les champs inconnus du schéma sont gardés.
  formulaire(schema, x, module = false) {
    const f = el("div", { className: "formulaire" });
    const changer = (k, v) => {
      const vide = v === "" || v === false || v === null || v === undefined || (Array.isArray(v) && !v.length) || (typeof v === "object" && v && !Array.isArray(v) && !Object.keys(v).length);
      if (vide && k !== "id" && !(module && ["requires", "optional", "reglages"].includes(k))) delete x[k];
      else x[k] = v;
      if (!this.modifie) {
        this.modifie = true;
        this.zone.querySelector(".barre strong")?.classList.add("modifie");
      }
    };
    for (const [k, type, aide, valeurs] of schema.champs) {
      let input;
      const v = x[k];
      switch (type) {
        case "long":
          input = el("textarea", { value: v ?? "" });
          input.oninput = () => changer(k, input.value);
          break;
        case "num":
          input = el("input", { type: "number", step: "any", value: v ?? "" });
          input.oninput = () => changer(k, input.value === "" ? "" : Number(input.value));
          break;
        case "bool":
          input = el("input", { type: "checkbox", checked: !!v });
          input.onchange = () => changer(k, input.checked);
          break;
        case "liste":
          input = el("input", { type: "text", value: (v ?? []).join(", ") });
          input.oninput = () => changer(k, input.value.split(",").map((s) => s.trim()).filter(Boolean));
          break;
        case "json":
          input = el("textarea", { value: v === undefined ? "" : JSON.stringify(v, null, 1) });
          input.oninput = () => {
            if (input.value.trim() === "") return changer(k, undefined);
            try { changer(k, JSON.parse(input.value)); input.setCustomValidity(""); } catch { input.setCustomValidity("JSON invalide"); input.reportValidity(); }
          };
          break;
        case "choix":
        case "objet":
        case "effet":
        case "sort": {
          input = el("select");
          const options = type === "choix" ? valeurs.map((o) => [o, o || "—"]) :
            [["", "—"], ...this.catalogue[{ objet: "objets", effet: "effets", sort: "sorts" }[type]].map((o) => [o.id, `${o.icone ?? ""} ${o.id} — ${o.nom}`])];
          if (v && !options.some(([o]) => o === v)) options.push([v, `${v} (inconnu)`]);
          for (const [o, l] of options) input.append(el("option", { value: o, textContent: l, selected: (v ?? "") === o }));
          input.onchange = () => changer(k, input.value);
          break;
        }
        default:
          input = el("input", { type: "text", value: v ?? "" });
          input.oninput = () => changer(k, input.value);
      }
      f.append(el("label", { textContent: k }), input);
      if (aide) f.append(el("div", { className: "aide", textContent: aide }));
    }
    return f;
  }

  // Événement : JSON + aperçu lisible.
  afficherEvenement() {
    const ta = el("textarea", { className: "json", value: JSON.stringify(this.contenu, null, 2) });
    const apercu = el("div", { className: "apercu" });
    const majApercu = () => {
      try {
        this.contenu = JSON.parse(ta.value);
        apercu.replaceChildren(el("strong", { textContent: "Aperçu" }), this.arbre(this.contenu.commandes ?? []));
        ta.setCustomValidity("");
      } catch (e) {
        apercu.replaceChildren(el("span", { className: "erreur", textContent: "JSON invalide : " + e.message }));
      }
    };
    ta.oninput = () => {
      if (!this.modifie) {
        this.modifie = true;
        this.zone.querySelector(".barre strong")?.classList.add("modifie");
      }
      majApercu();
    };
    const supprimer = el("button", { className: "danger petit", textContent: "Supprimer l'événement" });
    supprimer.onclick = async () => {
      if (!confirm(`Supprimer l'événement « ${this.fichier} » ?`)) return;
      try {
        const r = await this.api("DELETE", `/api/donnees/evenements/${encodeURIComponent(this.fichier)}`);
        this.message(r.message);
        this.modifie = false;
        this.fichier = null;
        this.index = await this.api("GET", "/api/donnees");
        this.menu();
        this.zone.replaceChildren();
      } catch (e) { this.message(e.message, true); }
    };
    this.zone.append(this.barre(supprimer, el("span", { className: "note", textContent: "Syntaxe des commandes : docs/EVENEMENTS.md" })), ta, apercu);
    majApercu();
  }

  // Arbre lisible des commandes d'un événement.
  arbre(cmds) {
    const ul = el("ul");
    for (const c of cmds) {
      const li = el("li");
      const qui = c.nom ? `${c.nom} : ` : "";
      if (c.message) li.append(`💬 ${qui}${c.message}`);
      else if (c.choix) {
        li.append(`❓ ${qui}${c.choix}`);
        const sous = el("ul");
        for (const o of c.options ?? []) sous.append(el("li", {}, `➜ ${o.texte}`, this.arbre(o.commandes ?? [])));
        li.append(sous);
      } else if (c.si) {
        li.append(`🔀 si ${JSON.stringify(c.si)}`, el("div", {}, "alors :", this.arbre(c.alors ?? [])));
        if (c.sinon) li.append(el("div", {}, "sinon :", this.arbre(c.sinon)));
      } else if (c.saisie) li.append(`⌨️ ${c.saisie.texte} → ${c.saisie.variable}`);
      else li.append(`⚙️ ${Object.entries(c).map(([k, v]) => `${k} ${typeof v === "object" ? JSON.stringify(v) : v}`).join(" · ")}`);
      ul.append(li);
    }
    return ul;
  }
}
