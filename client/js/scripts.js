// Éditeur d'événements du mode créateur : les commandes (message, choix,
// si/alors/sinon, interrupteurs, variables, argent, objets, téléportation,
// saisie, Lua) en blocs imbriqués, avec essai en jeu et enregistrement.

const el = (tag, props = {}, ...enfants) => {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...enfants.filter((x) => x !== null && x !== undefined && x !== false));
  return e;
};

// Nature d'une commande : la première clé « principale » présente.
const NATURES = ["message", "choix", "si", "interrupteur", "variable", "teleporter", "donner", "retirer", "payer", "recevoir", "saisie", "lua"];
const nature = (c) => NATURES.find((k) => c[k] !== undefined && c[k] !== null) ?? "message";

const TYPES = {
  message: { icone: "💬", libelle: "Message", neuf: () => ({ message: "", nom: "" }) },
  choix: { icone: "❓", libelle: "Choix", neuf: () => ({ choix: "", options: [{ texte: "Oui", commandes: [] }, { texte: "Non", commandes: [] }] }) },
  si: { icone: "🔀", libelle: "Si… alors… sinon", neuf: () => ({ si: { interrupteur: "" }, alors: [], sinon: [] }) },
  interrupteur: { icone: "🔘", libelle: "Interrupteur", neuf: () => ({ interrupteur: "", valeur: true }) },
  variable: { icone: "🔢", libelle: "Variable", neuf: () => ({ variable: "", ajouter: 1 }) },
  teleporter: { icone: "🌀", libelle: "Téléporter", neuf: () => ({ teleporter: { carte: "", point: "" } }) },
  donner: { icone: "🎁", libelle: "Donner un objet", neuf: () => ({ donner: { objet: "", quantite: 1 } }) },
  retirer: { icone: "📤", libelle: "Retirer un objet", neuf: () => ({ retirer: { objet: "", quantite: 1 } }) },
  payer: { icone: "💸", libelle: "Faire payer", neuf: () => ({ payer: { montant: 10, motif: "" } }) },
  recevoir: { icone: "💰", libelle: "Donner de l'argent", neuf: () => ({ recevoir: { montant: 10, motif: "" } }) },
  saisie: { icone: "⌨️", libelle: "Saisie d'un nombre", neuf: () => ({ saisie: { texte: "", variable: "", min: 0, max: 100 } }) },
  lua: { icone: "🧩", libelle: "Commande Lua", neuf: () => ({ lua: "" }) },
};

const CRITERES = {
  interrupteur: "interrupteur", variable: "variable", periode: "période", objet: "objet dans le sac",
  tag: "objet portant un tag", argent: "argent", lua: "condition Lua",
};

export class EditeurScript {
  constructor(envoyer, suggestions, message) {
    this.envoyer = envoyer;
    this.suggestions = suggestions; // () => suggestions du créateur
    this.message = message;
    this.nom = "";
    this.doc = null;
    this.modeJSON = false;
    this.boite = el("div", { id: "script-editeur", hidden: true });
    this.boite.addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") { ev.stopPropagation(); this.fermer(); return; }
      ev.stopPropagation(); // les touches du jeu ne s'appliquent pas ici
    });
    document.body.append(this.boite);
  }

  get ouvert() { return !this.boite.hidden; }

  // Ouvre un événement (existant ou nouveau).
  ouvrir(nom) {
    this.nom = nom.trim();
    if (!this.nom) return;
    this.doc = null;
    this.boite.hidden = false;
    this.boite.replaceChildren(el("div", { className: "sc-fenetre" }, el("p", { textContent: `Chargement de « ${this.nom} »…` })));
    this.envoyer({ type: "createur", createur: { op: "script_lire", script: this.nom } });
  }

  fermer() {
    this.enEssai = false;
    this.boite.hidden = true;
    this.doc = null;
  }

  essaiTermine() {
    if (!this.enEssai) return;
    this.enEssai = false;
    if (this.doc) this.boite.hidden = false;
  }

  // Message « script ».
  recevoir(msg) {
    if ((!this.ouvert && !this.enEssai) || msg.nom !== this.nom) return;
    if (this.enEssai && msg.erreur) this.essaiTermine();
    if (this.doc === null) {
      if (msg.erreur && !msg.contenu) {
        this.message(msg.erreur, "erreur");
        this.fermer();
        return;
      }
      this.doc = msg.contenu ?? { commandes: [TYPES.message.neuf()] };
      if (!msg.existe) this.doc.commandes[0].message = "…";
    }
    this.existe = msg.existe;
    this.utilisations = msg.utilisations ?? [];
    this.avertissements = msg.avertissements ?? [];
    this.erreur = msg.erreur ?? "";
    if (msg.message) this.message(msg.message, "info");
    if (msg.erreur && this.doc) this.message("L'événement a des erreurs (voir en bas).", "erreur");
    this.dessiner();
  }

  dessiner() {
    const f = el("div", { className: "sc-fenetre" });
    const tete = el("header", {},
      el("h2", { textContent: `📜 ${this.nom}${this.existe ? "" : " (nouveau)"}` }),
      el("button", { textContent: this.modeJSON ? "Blocs" : "JSON", className: "secondaire", title: "Basculer entre les blocs et le texte JSON", onclick: () => this.basculerJSON() }),
      el("button", { textContent: "✕", className: "fermer", title: "Fermer", onclick: () => this.fermer() }));
    f.append(tete);
    const corps = el("div", { className: "sc-corps" });
    if (this.modeJSON) {
      this.zoneJSON = el("textarea", { className: "sc-json", spellcheck: false, value: JSON.stringify(nettoyer(this.doc), null, 2) });
      corps.append(this.zoneJSON);
    } else {
      corps.append(el("p", { className: "sc-aide", textContent: "Dans les textes : {joueur} = nom du personnage, {pnj} = nom du PNJ qui parle." }));
      corps.append(this.liste(this.doc.commandes));
    }
    f.append(corps);
    const pied = el("footer");
    if (this.utilisations.length) pied.append(el("p", { className: "sc-aide", textContent: `Utilisé par : ${this.utilisations.join(" ; ")}` }));
    else pied.append(el("p", { className: "sc-aide", textContent: "Pas encore utilisé : posez un objet « Événement » avec ce script, ou donnez-le en dialogue à un PNJ." }));
    for (const a of this.avertissements) pied.append(el("p", { className: "sc-avert", textContent: `⚠ ${a}` }));
    if (this.erreur) pied.append(el("pre", { className: "sc-erreur", textContent: this.erreur }));
    pied.append(el("div", { className: "sc-actions" },
      el("button", { textContent: "▶ Essayer", className: "secondaire", title: "Lance l'événement sur votre personnage, pour de vrai", onclick: () => this.envoyerDoc("script_tester") }),
      el("button", { textContent: "💾 Enregistrer", className: "principal", onclick: () => this.envoyerDoc("script_ecrire") })));
    f.append(pied);
    this.boite.replaceChildren(f);
  }

  basculerJSON() {
    if (this.modeJSON && !this.lireJSON()) return;
    this.modeJSON = !this.modeJSON;
    this.dessiner();
  }

  lireJSON() {
    try {
      this.doc = JSON.parse(this.zoneJSON.value);
      if (!Array.isArray(this.doc.commandes)) throw new Error("il faut un tableau « commandes »");
      return true;
    } catch (e) {
      this.message(`JSON invalide : ${e.message}`, "erreur");
      return false;
    }
  }

  envoyerDoc(op) {
    if (this.modeJSON && !this.lireJSON()) return;
    if (op === "script_tester") {
      // L'éditeur se cache pendant l'essai et revient à la fin du dialogue.
      this.enEssai = true;
      this.boite.hidden = true;
    }
    this.envoyer({ type: "createur", createur: { op, script: this.nom, contenu: nettoyer(this.doc) } });
  }

  // --- Blocs ---

  // Une liste de commandes, avec ajout en bas.
  liste(cmds) {
    const bloc = el("div", { className: "sc-liste" });
    cmds.forEach((c, i) => bloc.append(this.commande(cmds, i)));
    const choix = el("select", { title: "Ajouter une commande" },
      el("option", { value: "", textContent: "＋ Ajouter…" }),
      ...Object.entries(TYPES).map(([k, t]) => el("option", { value: k, textContent: `${t.icone} ${t.libelle}` })));
    choix.onchange = () => {
      if (!choix.value) return;
      cmds.push(TYPES[choix.value].neuf());
      this.dessiner();
    };
    bloc.append(el("div", { className: "sc-ajout" }, choix));
    return bloc;
  }

  commande(cmds, i) {
    const c = cmds[i];
    const k = nature(c);
    const t = TYPES[k];
    const outils = el("span", { className: "sc-outils" });
    const outil = (texte, titre, fn, inactif) => outils.append(el("button", { textContent: texte, title: titre, disabled: !!inactif, onclick: () => { fn(); this.dessiner(); } }));
    outil("↑", "Monter", () => cmds.splice(i - 1, 0, cmds.splice(i, 1)[0]), i === 0);
    outil("↓", "Descendre", () => cmds.splice(i + 1, 0, cmds.splice(i, 1)[0]), i === cmds.length - 1);
    outil("⧉", "Dupliquer", () => cmds.splice(i + 1, 0, structuredClone(c)));
    outil("✕", "Supprimer", () => cmds.splice(i, 1));
    const bloc = el("div", { className: `sc-cmd sc-${k}` }, el("div", { className: "sc-titre" }, el("b", { textContent: `${t.icone} ${t.libelle}` }), outils));
    const champs = el("div", { className: "sc-champs" });
    bloc.append(champs);
    const texte = (obj, cle, libelle, opts = {}) => champs.append(this.champ(obj, cle, libelle, opts));

    switch (k) {
      case "message":
        texte(c, "message", "Texte", { long: true });
        texte(c, "nom", "Qui parle", { aide: "facultatif : {pnj}, un nom…" });
        break;
      case "choix":
        texte(c, "choix", "Question");
        c.options ??= [];
        c.options.forEach((o, j) => {
          const opt = el("div", { className: "sc-branche" });
          const ligne = el("div", { className: "sc-option" });
          ligne.append(this.champ(o, "texte", `Option ${j + 1}`));
          ligne.append(el("button", { textContent: "✕", title: "Retirer l'option", disabled: c.options.length <= 1, onclick: () => { c.options.splice(j, 1); this.dessiner(); } }));
          o.commandes ??= [];
          opt.append(ligne, this.liste(o.commandes));
          bloc.append(opt);
        });
        if (c.options.length < 9) bloc.append(el("button", { className: "sc-petit", textContent: "＋ Option", onclick: () => { c.options.push({ texte: "", commandes: [] }); this.dessiner(); } }));
        break;
      case "si":
        champs.append(this.condition(c));
        c.alors ??= [];
        c.sinon ??= [];
        bloc.append(el("div", { className: "sc-branche" }, el("div", { className: "sc-etiquette", textContent: "alors" }), this.liste(c.alors)));
        bloc.append(el("div", { className: "sc-branche" }, el("div", { className: "sc-etiquette", textContent: "sinon" }), this.liste(c.sinon)));
        break;
      case "interrupteur":
        texte(c, "interrupteur", "Nom");
        texte(c, "valeur", "Allumer", { bool: true, defaut: true });
        texte(c, "portee", "Portée", { valeurs: ["", "personnage", "monde"], aide: "vide : personnage" });
        break;
      case "variable": {
        texte(c, "variable", "Nom");
        const mode = c.fixer !== undefined ? "fixer" : "ajouter";
        const sel = el("select", {}, el("option", { value: "ajouter", textContent: "ajouter", selected: mode === "ajouter" }), el("option", { value: "fixer", textContent: "fixer à", selected: mode === "fixer" }));
        sel.onchange = () => { const v = c[mode] ?? 0; delete c.fixer; delete c.ajouter; c[sel.value] = v; };
        const n = el("input", { type: "number", value: c[mode] ?? 0, step: 1 });
        n.oninput = () => { c[c.fixer !== undefined ? "fixer" : "ajouter"] = Math.trunc(Number(n.value) || 0); };
        champs.append(el("label", {}, el("span", { textContent: "Opération" }), el("span", { className: "sc-duo" }, sel, n)));
        texte(c, "portee", "Portée", { valeurs: ["", "personnage", "monde"], aide: "vide : personnage" });
        break;
      }
      case "teleporter": {
        const d = c.teleporter;
        texte(d, "carte", "Carte", { valeurs: ["", ...(this.suggestions().cartes ?? [])], change: () => this.dessiner() });
        texte(d, "point", "Point", { liste: `points/${d.carte}` });
        break;
      }
      case "donner": case "retirer": {
        const q = c[k];
        texte(q, "objet", "Objet", { liste: "objets" });
        texte(q, "quantite", "Quantité", { nombre: true, min: 1 });
        break;
      }
      case "payer": case "recevoir": {
        const a = c[k];
        texte(a, "montant", "Montant", { nombre: true, min: 1 });
        texte(a, "motif", "Motif", { aide: "écrit dans le journal des transactions" });
        break;
      }
      case "saisie": {
        const s = c.saisie;
        texte(s, "texte", "Question");
        texte(s, "variable", "Variable");
        texte(s, "min", "Minimum", { nombre: true });
        texte(s, "max", "Maximum", { nombre: true });
        break;
      }
      case "lua":
        texte(c, "lua", "Commande", { liste: "commandes_lua", aide: "module.nom" });
        champs.append(this.args(c));
        break;
    }
    return bloc;
  }

  // Condition d'un « si » : un critère.
  condition(c) {
    const s = c.si;
    const actuel = Object.keys(CRITERES).find((k) => s[k] !== undefined) ?? "interrupteur";
    const div = el("div", { className: "sc-condition" });
    const sel = el("select", {}, ...Object.entries(CRITERES).map(([k, l]) => el("option", { value: k, textContent: l, selected: k === actuel })));
    sel.onchange = () => {
      c.si = { interrupteur: { interrupteur: "" }, variable: { variable: "", min: 1 }, periode: { periode: "nuit" }, objet: { objet: "" },
        tag: { tag: "" }, argent: { argent: 10 }, lua: { lua: "" } }[sel.value];
      this.dessiner();
    };
    div.append(el("label", {}, el("span", { textContent: "Si" }), sel));
    const champ = (cle, libelle, opts) => div.append(this.champ(s, cle, libelle, opts));
    switch (actuel) {
      case "interrupteur":
        champ("interrupteur", "Interrupteur");
        champ("vaut", "Est allumé", { bool: true, defaut: true });
        champ("portee", "Portée", { valeurs: ["", "personnage", "monde"] });
        break;
      case "variable":
        champ("variable", "Variable");
        champ("egal", "Égale à", { nombre: true, vide: true });
        champ("min", "Au moins", { nombre: true, vide: true });
        champ("max", "Au plus", { nombre: true, vide: true });
        champ("portee", "Portée", { valeurs: ["", "personnage", "monde"] });
        break;
      case "periode":
        champ("periode", "Période", { valeurs: ["nuit", "aube", "jour", "crépuscule"] });
        break;
      case "objet":
        champ("objet", "Objet", { liste: "objets" });
        champ("min", "Au moins", { nombre: true, vide: true });
        break;
      case "tag":
        champ("tag", "Tag", { aide: "par exemple outil:hache, cle:maison" });
        break;
      case "argent":
        champ("argent", "Au moins", { nombre: true });
        break;
      case "lua":
        champ("lua", "Condition", { liste: "conditions_lua" });
        div.append(this.args(s));
        break;
    }
    return div;
  }

  // Arguments d'une commande ou condition Lua (JSON).
  args(obj) {
    const t = el("input", { value: obj.args ? JSON.stringify(obj.args) : "", placeholder: '{"cle": "valeur"}' });
    t.onchange = () => {
      if (!t.value.trim()) { delete obj.args; t.classList.remove("invalide"); return; }
      try { obj.args = JSON.parse(t.value); t.classList.remove("invalide"); } catch { t.classList.add("invalide"); }
    };
    return el("label", {}, el("span", { textContent: "Arguments" }), t);
  }

  // Un champ lié à obj[cle].
  champ(obj, cle, libelle, o = {}) {
    let input;
    if (o.bool) {
      input = el("input", { type: "checkbox", checked: obj[cle] ?? o.defaut ?? false });
      input.onchange = () => { obj[cle] = input.checked; };
    } else if (o.valeurs) {
      input = el("select", {}, ...o.valeurs.map((v) => el("option", { value: v, textContent: v || "—", selected: (obj[cle] ?? "") === v })));
      input.onchange = () => { obj[cle] = input.value; o.change?.(); };
    } else if (o.nombre) {
      input = el("input", { type: "number", step: 1, value: obj[cle] ?? "", min: o.min ?? "" });
      input.oninput = () => {
        if (input.value === "" && o.vide) delete obj[cle];
        else obj[cle] = Math.trunc(Number(input.value) || 0);
      };
    } else if (o.long) {
      input = el("textarea", { value: obj[cle] ?? "", rows: 2 });
      input.oninput = () => { obj[cle] = input.value; };
    } else {
      input = el("input", { value: obj[cle] ?? "" });
      input.oninput = () => { obj[cle] = input.value; };
      const valeurs = o.liste && this.suggestions()[o.liste];
      if (valeurs?.length) {
        const id = `sc-${o.liste.replace(/[^a-z0-9]/gi, "_")}`;
        input.setAttribute("list", id);
        document.getElementById(id)?.remove();
        document.body.append(el("datalist", { id }, ...valeurs.map((v) => el("option", { value: v }))));
      }
    }
    const l = el("label", {}, el("span", { textContent: libelle }), input);
    if (o.aide) l.append(el("small", { textContent: o.aide }));
    return l;
  }
}

// Retire les champs facultatifs vides avant l'envoi.
function nettoyer(doc) {
  const propre = (v) => {
    if (Array.isArray(v)) return v.map(propre);
    if (v && typeof v === "object") {
      const o = {};
      for (const [k, x] of Object.entries(v)) {
        if (x === "" && ["nom", "portee", "motif"].includes(k)) continue;
        if (Array.isArray(x) && x.length === 0 && (k === "alors" || k === "sinon" || (k === "commandes" && "texte" in v))) continue;
        if (k === "valeur" && x === true) continue;
        if (k === "vaut" && x === true) continue;
        o[k] = propre(x);
      }
      return o;
    }
    return v;
  };
  const d = propre(doc);
  d.commandes ??= [];
  return d;
}
