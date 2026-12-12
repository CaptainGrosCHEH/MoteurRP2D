// Page d'administration : appels à l'API JSON (en-tête X-Admin exigé).
import { Editeur } from "./editeur.js";

const $ = (id) => document.getElementById(id);
const el = (tag, props = {}, ...enfants) => {
  const e = document.createElement(tag);
  Object.assign(e, props);
  e.append(...enfants.filter((x) => x !== null && x !== undefined));
  return e;
};

let moi = null;
let onglet = "tableau";
let minuterie = null;

async function api(methode, chemin, corps) {
  const r = await fetch(chemin, {
    method: methode,
    headers: { "X-Admin": "1", "Content-Type": "application/json" },
    body: corps === undefined ? undefined : JSON.stringify(corps),
    credentials: "same-origin",
  });
  const json = await r.json().catch(() => ({}));
  if (r.status === 401) {
    montrerConnexion();
    throw new Error(json.erreur ?? "connexion requise");
  }
  if (!r.ok) throw new Error(json.erreur ?? `erreur ${r.status}`);
  return json;
}

function message(texte, erreur = false) {
  const m = $("message");
  m.textContent = texte;
  m.className = erreur ? "erreur" : "";
  m.hidden = false;
  clearTimeout(message.t);
  message.t = setTimeout(() => { m.hidden = true; }, 6000);
}

async function agir(methode, chemin, corps, ok) {
  try {
    const r = await api(methode, chemin, corps);
    message(r.message ?? ok ?? "Fait.");
    rafraichir();
  } catch (e) {
    message(e.message, true);
  }
}

// Boîte de saisie : champs [{nom, libelle, type, valeur, options}] → valeurs.
function demander(titre, champs) {
  return new Promise((resolve) => {
    $("boite-titre").textContent = titre;
    const zone = $("boite-champs");
    zone.replaceChildren();
    const entrees = {};
    for (const c of champs) {
      let input;
      if (c.options) {
        input = el("select");
        for (const o of c.options) input.append(el("option", { value: o, textContent: o, selected: o === c.valeur }));
      } else {
        input = el("input", { type: c.type ?? "text", value: c.valeur ?? "" });
      }
      entrees[c.nom] = input;
      zone.append(el("label", {}, c.libelle, input));
    }
    const boite = $("boite");
    boite.onclose = () => {
      if (boite.returnValue !== "ok") return resolve(null);
      const v = {};
      for (const c of champs) v[c.nom] = c.type === "number" ? Number(entrees[c.nom].value) || 0 : entrees[c.nom].value;
      resolve(v);
    };
    boite.returnValue = "";
    boite.showModal();
  });
}

const date = (d) => (d ? new Date(d).toLocaleString("fr-FR") : "");

// --- Onglets ---

const ONGLETS = {
  async tableau(zone) {
    const e = await api("GET", "/api/etat");
    const carte = (valeur, libelle) => el("div", { className: "carte" }, el("div", { className: "valeur", textContent: valeur }), el("div", { className: "libelle", textContent: libelle }));
    zone.replaceChildren(
      el("div", { className: "cartes" },
        carte(e.joueurs, "personnages en jeu"),
        carte(e.connexions, "connexions"),
        carte(`Jour ${e.jour} — ${e.heure}`, "heure du monde"),
        carte(e.masse, "pièces en circulation"),
        carte(e.entites, "entités"),
        carte(e.tick, "ticks"),
      ),
      el("p", { className: "note", textContent: `Version ${e.version}, démarré le ${date(e.demarre_le)}. Modules : ${e.modules.join(", ")}.` }),
      ...(e.avertissements ?? []).map((a) => el("p", { className: "erreur", textContent: "⚠ " + a })),
    );
    if (moi.role === "admin") {
      const b = el("button", { className: "secondaire", textContent: "Sauvegarder maintenant" });
      b.onclick = () => agir("POST", "/api/sauvegarder", {}, "Sauvegarde demandée.");
      zone.append(b);
    }
  },

  async joueurs(zone) {
    const liste = await api("GET", "/api/joueurs");
    const t = el("table", {}, el("tr", {}, ...["Personnage", "Compte", "Carte", "Vie", "Pièces", "Guilde", ""].map((h) => el("th", { textContent: h }))));
    for (const j of liste) {
      const actions = el("div", { className: "actions" });
      const bouton = (texte, fn, classe = "petit secondaire") => {
        const b = el("button", { className: classe, textContent: texte });
        b.onclick = fn;
        actions.append(b);
      };
      bouton("Expulser", async () => {
        const v = await demander(`Expulser ${j.nom}`, [{ nom: "motif", libelle: "Motif (montré au joueur)" }]);
        if (v) agir("POST", `/api/joueurs/${j.entite}/expulser`, v, `${j.nom} est expulsé.`);
      }, "petit danger");
      bouton(j.muet_jusqua ? "Rendre la parole" : "Rendre muet", async () => {
        if (j.muet_jusqua) return agir("POST", `/api/joueurs/${j.entite}/muet`, { minutes: 0 }, `${j.nom} peut parler.`);
        const v = await demander(`Rendre ${j.nom} muet`, [{ nom: "minutes", libelle: "Minutes", type: "number", valeur: 10 }, { nom: "motif", libelle: "Motif" }]);
        if (v) agir("POST", `/api/joueurs/${j.entite}/muet`, v, `${j.nom} est muet.`);
      });
      if (moi.role === "admin") {
        bouton("Donner", async () => {
          const v = await demander(`Donner à ${j.nom}`, [
            { nom: "objet", libelle: "Objet (identifiant, par exemple base.pomme ; vide : aucun)" },
            { nom: "quantite", libelle: "Quantité (négative : retirer)", type: "number", valeur: 1 },
            { nom: "argent", libelle: "Pièces (négatif : retirer)", type: "number", valeur: 0 },
          ]);
          if (v) agir("POST", `/api/joueurs/${j.entite}/donner`, v);
        });
        bouton("Téléporter", async () => {
          const v = await demander(`Téléporter ${j.nom}`, [
            { nom: "carte", libelle: "Carte", valeur: j.carte },
            { nom: "point", libelle: "Point nommé (ou vide pour une case)", valeur: "depart" },
            { nom: "x", libelle: "x (si pas de point)", type: "number", valeur: Math.floor(j.x) },
            { nom: "y", libelle: "y (si pas de point)", type: "number", valeur: Math.floor(j.y) },
          ]);
          if (v) agir("POST", `/api/joueurs/${j.entite}/teleporter`, v);
        });
      }
      const nom = el("td", {}, j.nom, j.muet_jusqua ? el("span", { className: "banni", textContent: " (muet)" }) : null);
      t.append(el("tr", {},
        nom,
        el("td", { className: `role-${j.role}`, textContent: `${j.compte} (${j.role})` }),
        el("td", { textContent: `${j.carte} (${Math.floor(j.x)} ; ${Math.floor(j.y)})` }),
        el("td", { textContent: `${j.vie}/${j.vie_max}` }),
        el("td", { textContent: j.solde }),
        el("td", { textContent: j.guilde ?? "" }),
        el("td", {}, actions)));
    }
    zone.replaceChildren(liste.length ? t : el("p", { className: "note", textContent: "Personne en jeu." }));
  },

  async comptes() {
    const liste = await api("GET", `/api/comptes?q=${encodeURIComponent($("q").value)}`);
    const t = el("table", {}, el("tr", {}, ...["Compte", "Rôle", "Créé le", "État", ""].map((h) => el("th", { textContent: h }))));
    for (const c of liste) {
      const actions = el("div", { className: "actions" });
      const bouton = (texte, fn, classe = "petit secondaire") => {
        const b = el("button", { className: classe, textContent: texte });
        b.onclick = fn;
        actions.append(b);
      };
      if (c.nom.toLowerCase() !== moi.compte.toLowerCase()) {
        if (c.banni_jusqua) {
          bouton("Lever le bannissement", () => agir("POST", `/api/comptes/${encodeURIComponent(c.nom)}/debannir`, {}));
        } else {
          bouton("Bannir", async () => {
            const v = await demander(`Bannir ${c.nom}`, [{ nom: "jours", libelle: "Jours (0 : définitif)", type: "number", valeur: 1 }, { nom: "motif", libelle: "Motif" }]);
            if (v) agir("POST", `/api/comptes/${encodeURIComponent(c.nom)}/bannir`, v, `${c.nom} est banni.`);
          }, "petit danger");
        }
        if (moi.role === "admin") {
          bouton("Rôle", async () => {
            const v = await demander(`Rôle de ${c.nom}`, [{ nom: "role", libelle: "Rôle", options: ["joueur", "createur", "moderateur", "admin"], valeur: c.role }]);
            if (v) agir("POST", `/api/comptes/${encodeURIComponent(c.nom)}/role`, v);
          });
        }
      }
      const etat = c.banni_jusqua
        ? el("span", { className: "banni", textContent: `banni jusqu'au ${new Date(c.banni_jusqua).getFullYear() > 9000 ? "… (définitif)" : date(c.banni_jusqua)}${c.motif ? " : " + c.motif : ""}` })
        : c.connecte ? "🟢 connecté" : "";
      t.append(el("tr", {}, el("td", { textContent: c.nom }), el("td", { className: `role-${c.role}`, textContent: c.role }),
        el("td", { textContent: date(c.cree_le) }), el("td", {}, etat), el("td", {}, actions)));
    }
    $("liste-comptes").replaceChildren(liste.length ? t : el("p", { className: "note", textContent: "Aucun compte." }));
  },

  async discussion() {
    const lignes = await api("GET", "/api/discussion");
    const t = el("table");
    for (const l of lignes) {
      t.append(el("tr", {},
        el("td", { className: "canal", textContent: new Date(l.le).toLocaleTimeString("fr-FR") }),
        el("td", { className: "canal", textContent: l.canal }),
        el("td", { textContent: l.a ? `${l.de} → ${l.a}` : l.de }),
        el("td", { textContent: l.texte })));
    }
    $("liste-discussion").replaceChildren(lignes.length ? t : el("p", { className: "note", textContent: "Aucun message depuis le démarrage." }));
  },

  async economie(zone) {
    const liste = await api("GET", "/api/transactions?n=100");
    const t = el("table", {}, el("tr", {}, ...["N°", "Date", "De", "Vers", "Montant", "Motif"].map((h) => el("th", { textContent: h }))));
    for (const x of liste) {
      t.append(el("tr", {}, el("td", { textContent: x.id }), el("td", { textContent: date(x.le) }), el("td", { textContent: x.de_nom }),
        el("td", { textContent: x.vers_nom }), el("td", { textContent: x.montant }), el("td", { textContent: x.motif })));
    }
    zone.replaceChildren(el("h3", { textContent: "Dernières transactions" }), t);
  },

  async modules(zone) {
    if (zone.dataset.edition === "1") return; // ne pas effacer une modification en cours
    const { modules, fichier } = await api("GET", "/api/modules");
    zone.replaceChildren(el("p", { className: "note", textContent: `Enregistré dans ${fichier || "(aucun fichier)"} puis rechargé à chaud. Un module exigé par un autre doit rester actif.` }));
    const cases = {}, reglages = {};
    for (const m of modules) {
      const c = el("input", { type: "checkbox", checked: m.actif });
      cases[m.id] = c;
      const bloc = el("div", { className: "module" },
        el("label", { className: "titre" }, c, `${m.nom} (${m.id} ${m.version})`),
        el("div", { className: "note", textContent: m.description + (m.exige?.length ? ` — exige : ${m.exige.join(", ")}` : "") }));
      for (const [k, r] of Object.entries(m.reglages ?? {})) {
        let input;
        if (r.type === "booleen") input = el("input", { type: "checkbox", checked: !!m.valeurs[k] });
        else input = el("input", { type: r.type === "nombre" ? "number" : "text", value: m.valeurs[k] ?? "" });
        (reglages[m.id] ??= {})[k] = { input, type: r.type };
        bloc.append(el("label", { className: "reglage" }, `${k} `, input, el("span", { className: "note", textContent: r.description })));
      }
      zone.append(bloc);
    }
    zone.addEventListener("input", () => { zone.dataset.edition = "1"; }, { once: true });
    const b = el("button", { textContent: "Enregistrer et recharger" });
    b.onclick = async () => {
      const actifs = Object.keys(cases).filter((id) => cases[id].checked);
      const valeurs = {};
      for (const [id, rs] of Object.entries(reglages)) {
        for (const [k, { input, type }] of Object.entries(rs)) {
          (valeurs[id] ??= {})[k] = type === "booleen" ? input.checked : type === "nombre" ? Number(input.value) : input.value;
        }
      }
      zone.dataset.edition = "";
      await agir("POST", "/api/modules", { actifs, reglages: valeurs });
    };
    const r = el("button", { className: "secondaire", textContent: "Recharger sans rien changer" });
    r.onclick = () => agir("POST", "/api/recharger", {}, "Rechargement demandé.");
    zone.append(b, " ", r);
  },

  async donnees() {
    await editeur.ouvrir($("donnees-menu"), $("donnees-zone"));
  },

  async pnj() {
    const [{ vivants, definitions, heure, minute }, joueurs, { modules }] = await Promise.all([
      api("GET", "/api/pnj"), api("GET", "/api/joueurs"), api("GET", "/api/modules")]);
    const t = el("table", {}, el("tr", {}, ...["PNJ", "Définition", "Position", "Activité", "Besoins", ""].map((h) => el("th", { textContent: h }))));
    for (const p of vivants) {
      const actions = el("div", { className: "actions" });
      const bouton = (texte, fn) => {
        const b = el("button", { className: "petit secondaire", textContent: texte });
        b.onclick = fn;
        actions.append(b);
      };
      bouton("Faire parler", async () => {
        const v = await demander(`Faire parler ${p.nom}`, [{ nom: "texte", libelle: "Réplique (entendue par les joueurs proches)" }]);
        if (v) agir("POST", `/api/pnj/${p.entite}/dire`, v, `${p.nom} a parlé.`);
      });
      bouton("Ramener", () => agir("POST", `/api/pnj/${p.entite}/reinitialiser`, {}, `${p.nom} est revenu à son lieu d'apparition.`));
      t.append(el("tr", { className: p.activite === "dormir" ? "dort" : "" },
        el("td", { textContent: p.nom }),
        el("td", { textContent: p.connu ? p.def : `${p.def} (module inactif)` }),
        el("td", { textContent: `${p.carte} (${Math.floor(p.x)} ; ${Math.floor(p.y)})` }),
        el("td", { textContent: (p.besoin ? `⚠ ${p.besoin} : ` : "") + (p.lieu ? `${p.activite} — ${p.lieu}` : p.activite) }),
        el("td", { textContent: Object.entries(p.besoins || {}).map(([k, v]) => `${k} ${v}`).join(" · ") || "—" }),
        el("td", {}, actions)));
    }
    const sansCarte = definitions.filter((d) => !vivants.some((v) => v.def === d.id));
    $("pnj-liste").replaceChildren(
      el("p", { className: "note", textContent: `Il est ${heure} h ${String(minute).padStart(2, "0")}. Les PNJ se déclarent dans pnj.json (onglet Données) et se placent sur une carte par un objet « apparition_pnj » (pnj = « module.id »).` }),
      vivants.length ? t : el("p", { className: "note", textContent: "Aucun PNJ nommé dans le monde." }),
      ...sansCarte.map((d) => el("p", { className: "erreur", textContent: `⚠ ${d.id} (${d.nom}) n'est placé sur aucune carte.` })),
    );
    // Listes de la console (sans perdre le choix en cours).
    const remplir = (select, valeurs) => {
      const avant = select.value;
      select.replaceChildren(...valeurs.map(([v, txt]) => el("option", { value: v, textContent: txt })));
      if (valeurs.some(([v]) => v === avant)) select.value = avant;
    };
    remplir($("lua-module"), [["console", "bac à sable"], ...modules.filter((m) => m.actif).map((m) => [m.id, `module ${m.id}`])]);
    remplir($("lua-moi"), [["0", "personne (0)"], ...joueurs.map((j) => [String(j.entite), `${j.nom} (${j.entite})`])]);
  },

  async journal() {
    const lignes = await api("GET", "/api/journal?n=300");
    const pre = $("lignes-journal");
    const enBas = pre.scrollHeight - pre.scrollTop - pre.clientHeight < 40;
    pre.textContent = lignes.join("\n");
    if (enBas) pre.scrollTop = pre.scrollHeight;
  },
};

async function rafraichir() {
  try {
    await ONGLETS[onglet]($(onglet));
  } catch (e) {
    if (moi) message(e.message, true);
  }
}

function choisir(nom) {
  onglet = nom;
  for (const b of document.querySelectorAll("#onglets button")) b.classList.toggle("actif", b.dataset.onglet === nom);
  for (const s of document.querySelectorAll(".onglet")) s.classList.toggle("actif", s.id === nom);
  rafraichir();
  clearInterval(minuterie);
  if (["tableau", "joueurs", "discussion", "journal", "pnj"].includes(nom)) minuterie = setInterval(rafraichir, 5000);
}

function montrerConnexion() {
  moi = null;
  clearInterval(minuterie);
  $("appli").hidden = true;
  $("ecran-connexion").hidden = false;
}

function demarrer(m) {
  moi = m;
  $("qui").textContent = `${m.compte} (${m.role})`;
  for (const b of document.querySelectorAll("#onglets .admin")) b.hidden = m.role !== "admin";
  $("ecran-connexion").hidden = true;
  $("appli").hidden = false;
  choisir("tableau");
}

$("connexion").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  $("erreur-connexion").textContent = "";
  try {
    const r = await fetch("/api/connexion", {
      method: "POST", headers: { "X-Admin": "1", "Content-Type": "application/json" },
      body: JSON.stringify({ compte: $("compte").value, mot_de_passe: $("mdp").value }),
    });
    const j = await r.json();
    if (!r.ok) throw new Error(j.erreur);
    $("mdp").value = "";
    demarrer(j);
  } catch (e) {
    $("erreur-connexion").textContent = e.message;
  }
});
$("deconnexion").addEventListener("click", async () => {
  await fetch("/api/deconnexion", { method: "POST", headers: { "X-Admin": "1" } });
  montrerConnexion();
});
for (const b of document.querySelectorAll("#onglets button")) b.addEventListener("click", () => choisir(b.dataset.onglet));
$("recherche-comptes").addEventListener("submit", (ev) => { ev.preventDefault(); rafraichir(); });
$("annonce").addEventListener("submit", async (ev) => {
  ev.preventDefault();
  const texte = $("texte-annonce").value.trim();
  if (!texte) return;
  await agir("POST", "/api/annonce", { texte }, "Annonce envoyée.");
  $("texte-annonce").value = "";
});

async function executerLua() {
  const sortie = $("lua-sortie");
  try {
    const r = await api("POST", "/api/lua", { module: $("lua-module").value, code: $("lua-code").value, entite: Number($("lua-moi").value) });
    const bloc = el("div", {}, el("div", { className: "note", textContent: `› ${$("lua-module").value} — ${r.duree}` }));
    for (const l of r.sortie ?? []) bloc.append(el("div", { textContent: l }));
    if (r.erreur) bloc.append(el("div", { className: "erreur", textContent: r.erreur }));
    else if (r.resultat) bloc.append(el("div", { className: "resultat", textContent: "= " + r.resultat }));
    sortie.append(bloc);
    sortie.scrollTop = sortie.scrollHeight;
  } catch (e) {
    message(e.message, true);
  }
}
$("console-lua").addEventListener("submit", (ev) => { ev.preventDefault(); executerLua(); });
$("lua-code").addEventListener("keydown", (ev) => {
  if (ev.key === "Enter" && (ev.ctrlKey || ev.metaKey)) { ev.preventDefault(); executerLua(); }
});

const editeur = new Editeur(api, message, demander);
window.addEventListener("beforeunload", (ev) => { if (editeur.modifie) ev.preventDefault(); });

api("GET", "/api/moi").then(demarrer).catch(montrerConnexion);
