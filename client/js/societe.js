// Discussion (journal + saisie), panneau Société (groupe, guilde, joueurs
// en ligne) et invitations. Le serveur décide de tout.

const el = (tag, props = {}, ...enfants) => {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...enfants);
  return e;
};

const CANAUX = {
  local: "Local", monde: "Monde", groupe: "Groupe", guilde: "Guilde", prive: "Privé", systeme: "",
};

export class Societe {
  constructor(envoyer, $) {
    this.envoyer = envoyer;
    this.$ = $;
    this.groupe = { chef: 0, membres: [] };
    this.guilde = { nom: "", membres: [], cout: 0 };
    this.enLigne = [];
    this.moi = 0;
    this.nomGuilde = "";
    this.surBulle = null; // (id, texte) : bulle au-dessus d'un personnage
    this.surChange = null; // panneau à rafraîchir

    const form = $("discussion-form");
    form.addEventListener("submit", (ev) => {
      ev.preventDefault();
      this.envoyerSaisie();
    });
    $("discussion-saisie").addEventListener("keydown", (ev) => {
      if (ev.key === "Escape") $("discussion-saisie").blur();
      ev.stopPropagation(); // les touches du jeu ne s'appliquent pas pendant la saisie
    });
  }

  // « /m Nom texte », « /g texte », « /gu texte », « /c texte », « /l texte ».
  envoyerSaisie() {
    const champ = this.$("discussion-saisie");
    let texte = champ.value.trim();
    if (!texte) {
      champ.blur();
      return;
    }
    let canal = this.$("discussion-canal").value;
    let a = "";
    const m = texte.match(/^\/(\w+)\s+(.*)$/s);
    if (m) {
      const c = { m: "prive", p: "prive", g: "groupe", gu: "guilde", c: "monde", l: "local" }[m[1].toLowerCase()];
      if (c) {
        canal = c;
        texte = m[2];
      }
    }
    if (canal === "prive") {
      const mm = texte.match(/^(\S+)\s+(.*)$/s);
      if (!mm) {
        this.ajouter({ canal: "systeme", texte: "Privé : « /m Nom message »." });
        return;
      }
      [a, texte] = [mm[1], mm[2]];
    }
    this.envoyer({ type: "dire", canal, texte, a });
    champ.value = canal === "prive" ? `/m ${a} ` : "";
  }

  // Prépare un message privé à quelqu'un.
  ecrireA(nom) {
    const champ = this.$("discussion-saisie");
    this.$("discussion").classList.add("ouverte");
    champ.value = `/m ${nom} `;
    champ.focus();
  }

  ajouter(msg) {
    const journal = this.$("discussion-journal");
    const ligne = el("div", { className: `ligne canal-${msg.canal}` });
    if (msg.canal === "systeme") {
      ligne.textContent = msg.texte;
    } else {
      let qui = msg.de;
      if (msg.canal === "prive") qui = msg.de_id === this.moi ? `À ${msg.a}` : `De ${msg.de}`;
      const etiquette = CANAUX[msg.canal] && msg.canal !== "local" ? `[${CANAUX[msg.canal]}] ` : "";
      ligne.append(el("span", { className: "qui", textContent: `${etiquette}${qui} : ` }), msg.texte);
      if (msg.canal === "prive" && msg.de_id !== this.moi) {
        ligne.title = "Cliquer pour répondre";
        ligne.addEventListener("click", () => this.ecrireA(msg.de));
      }
    }
    const enBas = journal.scrollHeight - journal.scrollTop - journal.clientHeight < 30;
    journal.append(ligne);
    while (journal.children.length > 100) journal.firstChild.remove();
    if (enBas) journal.scrollTop = journal.scrollHeight;
    if (msg.canal === "local" && msg.de_id) this.surBulle?.(msg.de_id, msg.texte);
    // Sur smartphone, un point signale un message non lu.
    if (!this.$("discussion").classList.contains("ouverte") && msg.canal !== "systeme") this.$("bouton-discussion").classList.add("non-lu");
  }

  // Invitation reçue : bandeau Accepter / Refuser (une par genre).
  inviter(msg) {
    const box = this.$("invitation");
    box.querySelector(`[data-genre="${msg.genre}"]`)?.remove();
    const quoi = msg.genre === "guilde" ? `à rejoindre la guilde « ${msg.guilde} »` : "à rejoindre son groupe";
    const oui = el("button", { type: "button", className: "fabriquer", textContent: "Accepter" });
    const non = el("button", { type: "button", className: "secondaire", textContent: "Refuser" });
    const bloc = el("div", { className: "une-invitation" }, el("p", { textContent: `${msg.de} vous invite ${quoi}.` }), el("div", { className: "boutons" }, oui, non));
    bloc.dataset.genre = msg.genre;
    const retirer = () => {
      bloc.remove();
      box.hidden = box.children.length === 0;
    };
    const repondre = (operation) => {
      this.envoyer({ type: msg.genre, operation });
      retirer();
    };
    oui.addEventListener("click", () => repondre("accepter"));
    non.addEventListener("click", () => repondre("refuser"));
    box.append(bloc);
    box.hidden = false;
    setTimeout(retirer, 60000);
  }

  // --- Panneau Société ---
  remplir(c) {
    c.replaceChildren();
    const bouton = (texte, fn, classe = "secondaire") => {
      const b = el("button", { type: "button", className: classe, textContent: texte });
      b.addEventListener("click", fn);
      return b;
    };
    const cible = (id) => `entite:${id}`;

    // Groupe.
    c.append(el("h3", { textContent: "Groupe" }));
    const g = this.groupe;
    if (!g.membres.length) {
      c.append(el("p", { className: "note", textContent: "Vous n'êtes dans aucun groupe. Invitez un joueur depuis la liste ci-dessous, ou en vous approchant de lui." }));
    } else {
      const chef = g.chef === this.moi;
      for (const m of g.membres) {
        const ligne = el("div", { className: "article" });
        ligne.append(el("span", { className: "nom", textContent: `${m.id === g.chef ? "★ " : ""}${m.nom} — ❤️ ${m.vie}/${m.vie_max}${m.carte ? ` · ${m.carte}` : ""}` }));
        if (chef && m.id !== this.moi) {
          ligne.append(bouton("Chef", () => this.envoyer({ type: "groupe", operation: "chef", cible: cible(m.id) })),
            bouton("Exclure", () => this.envoyer({ type: "groupe", operation: "exclure", cible: cible(m.id) })));
        }
        c.append(ligne);
      }
      c.append(el("div", { className: "boutons" }, bouton("Quitter le groupe", () => this.envoyer({ type: "groupe", operation: "quitter" }))));
    }

    // Guilde.
    c.append(el("h3", { textContent: "Guilde" }));
    const gu = this.guilde;
    const rangs = { chef: "Chef", officier: "Officier", membre: "Membre" };
    if (!gu.nom) {
      const nom = el("input", { type: "text", maxLength: 30, placeholder: "Nom de la guilde" });
      c.append(el("p", { className: "note", textContent: `Vous n'êtes dans aucune guilde. En fonder une coûte ${gu.cout} pièces.` }),
        el("div", { className: "champs" }, nom, bouton("Fonder", () => this.envoyer({ type: "guilde", operation: "fonder", nom: nom.value }), "fabriquer")));
    } else {
      c.append(el("p", { textContent: `‹${gu.nom}› — vous êtes ${rangs[gu.rang]?.toLowerCase()}, fondée le jour ${gu.jour}.` }));
      for (const m of gu.membres) {
        const ligne = el("div", { className: "article" });
        ligne.append(el("span", { className: "nom", textContent: `${m.en_ligne ? "🟢" : "⚪"} ${m.nom} — ${rangs[m.rang]}` }));
        if (m.id !== this.moi && gu.rang === "chef") {
          if (m.rang !== "chef") ligne.append(bouton(m.rang === "officier" ? "Céder la direction" : "Promouvoir", () => this.envoyer({ type: "guilde", operation: "promouvoir", cible: cible(m.id) })));
          if (m.rang === "officier") ligne.append(bouton("Rétrograder", () => this.envoyer({ type: "guilde", operation: "retrograder", cible: cible(m.id) })));
        }
        if (m.id !== this.moi && ((gu.rang === "chef" && m.rang !== "chef") || (gu.rang === "officier" && m.rang === "membre"))) {
          ligne.append(bouton("Exclure", () => this.envoyer({ type: "guilde", operation: "exclure", cible: cible(m.id) })));
        }
        c.append(ligne);
      }
      c.append(el("div", { className: "boutons" }, bouton("Quitter la guilde", () => this.envoyer({ type: "guilde", operation: "quitter" }))));
    }

    // Joueurs en ligne.
    c.append(el("h3", { textContent: `En ligne (${this.enLigne.length})` }));
    const dansGroupe = new Set(g.membres.map((m) => m.id));
    const dansGuilde = new Set(gu.membres.map((m) => m.id));
    for (const j of this.enLigne) {
      const ligne = el("div", { className: "article" });
      ligne.append(el("span", { className: "nom", textContent: j.nom + (j.id === this.moi ? " (vous)" : "") }));
      if (j.id !== this.moi) {
        ligne.append(bouton("Écrire", () => this.ecrireA(j.nom)));
        if (!dansGroupe.has(j.id) && (!g.membres.length || g.chef === this.moi)) {
          ligne.append(bouton("Groupe +", () => this.envoyer({ type: "groupe", operation: "inviter", cible: cible(j.id) })));
        }
        if (gu.nom && (gu.rang === "chef" || gu.rang === "officier") && !dansGuilde.has(j.id)) {
          ligne.append(bouton("Guilde +", () => this.envoyer({ type: "guilde", operation: "inviter", cible: cible(j.id) })));
        }
      }
      c.append(ligne);
    }
  }
}
