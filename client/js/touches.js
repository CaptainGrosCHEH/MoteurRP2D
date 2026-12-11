// Touches du jeu : actions, touches par défaut, réglage par le joueur
// (mémorisé dans le navigateur).
//
// Une touche est identifiée par event.key en minuscules ("z", "arrowup",
// "escape"…) : c'est la lettre réellement imprimée sur le clavier, que l'on
// soit en AZERTY ou en QWERTY.

export const ACTIONS = [
  { id: "interagir", libelle: "Interagir / suite du dialogue" },
  { id: "haut", libelle: "Aller en haut" },
  { id: "bas", libelle: "Aller en bas" },
  { id: "gauche", libelle: "Aller à gauche" },
  { id: "droite", libelle: "Aller à droite" },
  { id: "personnage", libelle: "Personnage" },
  { id: "inventaire", libelle: "Inventaire" },
  { id: "artisanat", libelle: "Artisanat" },
  { id: "societe", libelle: "Société" },
  { id: "discussion", libelle: "Parler" },
  { id: "sort1", libelle: "Sort 1" },
  { id: "sort2", libelle: "Sort 2" },
  { id: "sort3", libelle: "Sort 3" },
  { id: "sort4", libelle: "Sort 4" },
  { id: "sort5", libelle: "Sort 5" },
  { id: "cible", libelle: "Cible suivante (monstre proche)" },
  { id: "carte", libelle: "Mini-carte" },
  { id: "createur", libelle: "Mode créateur (administrateurs)" },
  { id: "options", libelle: "Options" },
  { id: "aide", libelle: "Aide" },
  { id: "zoom_plus", libelle: "Zoom avant" },
  { id: "zoom_moins", libelle: "Zoom arrière" },
];

// Deux touches par action ; "" = aucune.
const COMMUNES = {
  interagir: ["e", " "],
  personnage: ["c", ""],
  inventaire: ["i", ""],
  artisanat: ["f", ""],
  societe: ["g", ""],
  discussion: ["enter", ""],
  sort1: ["1", ""], sort2: ["2", ""], sort3: ["3", ""], sort4: ["4", ""], sort5: ["5", ""],
  carte: ["m", ""],
  cible: ["tab", ""],
  createur: ["k", ""],
  options: ["o", ""],
  aide: ["h", "f1"],
  zoom_plus: ["+", "="],
  zoom_moins: ["-", ""],
};

export const DISPOSITIONS = {
  azerty: {
    haut: ["z", "arrowup"], bas: ["s", "arrowdown"],
    gauche: ["q", "arrowleft"], droite: ["d", "arrowright"], ...COMMUNES,
  },
  qwerty: {
    haut: ["w", "arrowup"], bas: ["s", "arrowdown"],
    gauche: ["a", "arrowleft"], droite: ["d", "arrowright"], ...COMMUNES,
  },
};

const CLE_STOCKAGE = "moteurrp2d.touches";

// Échap ferme toujours le panneau ouvert (ou ouvre les options) : non réglable.
export const TOUCHE_ECHAP = "escape";

export class Touches {
  constructor() {
    this.correspondances = structuredClone(DISPOSITIONS.azerty);
    try {
      const enr = JSON.parse(localStorage.getItem(CLE_STOCKAGE) ?? "null");
      if (enr) {
        for (const { id } of ACTIONS) {
          if (Array.isArray(enr[id]) && enr[id].length === 2) this.correspondances[id] = enr[id];
        }
      }
    } catch {
      // stockage indisponible ou illisible : touches par défaut
    }
  }

  enregistrer() {
    try {
      localStorage.setItem(CLE_STOCKAGE, JSON.stringify(this.correspondances));
    } catch {
      // tant pis : le réglage vaudra pour cette session seulement
    }
  }

  // Action déclenchée par une touche, ou null.
  action(touche) {
    for (const { id } of ACTIONS) {
      if (this.correspondances[id].includes(touche)) return id;
    }
    return null;
  }

  // Affecte une touche à une action (emplacement 0 ou 1) ; la touche est
  // retirée des autres actions pour éviter les doublons.
  affecter(id, emplacement, touche) {
    for (const a of ACTIONS) {
      this.correspondances[a.id] = this.correspondances[a.id].map((t) => (t === touche ? "" : t));
    }
    this.correspondances[id][emplacement] = touche;
    this.enregistrer();
  }

  appliquerDisposition(nom) {
    this.correspondances = structuredClone(DISPOSITIONS[nom]);
    this.enregistrer();
  }

  // Texte court de la première touche d'une action (pour les boutons).
  raccourci(id) {
    return nomTouche(this.correspondances[id].find((t) => t) ?? "");
  }
}

export function nomTouche(t) {
  const noms = {
    arrowup: "↑", arrowdown: "↓", arrowleft: "←", arrowright: "→",
    escape: "Échap", " ": "Espace", enter: "Entrée", tab: "Tab",
  };
  if (!t) return "—";
  return noms[t] ?? (t.length === 1 ? t.toUpperCase() : t.toUpperCase());
}
