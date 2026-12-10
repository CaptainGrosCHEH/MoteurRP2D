// Point d'entrée du client : écran de connexion, HUD et jeu Phaser.

import { Connexion } from "./net.js";
import { SceneMonde } from "./monde.js";

const scene = new SceneMonde();
new Phaser.Game({
  type: Phaser.AUTO,
  parent: "jeu",
  backgroundColor: "#000000",
  pixelArt: true,
  scale: { mode: Phaser.Scale.RESIZE, width: "100%", height: "100%" },
  scene: [scene],
});

const formulaire = document.getElementById("connexion");
const champNom = document.getElementById("nom");
const champMdp = document.getElementById("mdp");
const bouton = formulaire.querySelector("button");
const erreur = document.getElementById("erreur");
const hud = document.getElementById("hud");
const hudHeure = document.getElementById("hud-heure");
const hudJoueur = document.getElementById("hud-joueur");
const message = document.getElementById("message");

let connexion = null;
let derniereErreurFatale = "";
let minuterieMessage = 0;

function afficherMessage(texte) {
  message.textContent = texte;
  message.hidden = false;
  clearTimeout(minuterieMessage);
  minuterieMessage = setTimeout(() => (message.hidden = true), 4000);
}

function deux(n) {
  return String(n).padStart(2, "0");
}

formulaire.addEventListener("submit", (ev) => {
  ev.preventDefault();
  erreur.textContent = "";
  bouton.disabled = true;
  derniereErreurFatale = "";

  connexion = new Connexion();
  const c = connexion;
  c.on("bienvenue", (msg) => {
    formulaire.hidden = true;
    hud.hidden = false;
    hudJoueur.textContent = msg.nouveau ? `Bienvenue, ${msg.nom} !` : msg.nom;
    scene.setConnexion(c);
    scene.setMoi(msg.entite);
    champNom.blur();
    champMdp.blur();
  });
  c.on("carte", (msg) => {
    scene.chargerCarte(msg.nom, msg.url).catch((e) => afficherMessage(`Carte indisponible : ${e.message}`));
  });
  c.on("etat", (msg) => {
    const h = msg.heure;
    hudHeure.textContent = `Jour ${h.jour} — ${deux(h.heure)}:${deux(h.minute)} (${h.periode})`;
    scene.appliquerEtat(msg);
  });
  c.on("erreur", (msg) => {
    if (msg.fatale) derniereErreurFatale = msg.message;
    else afficherMessage(msg.message);
  });
  c.on("fermeture", () => {
    if (connexion !== c) return;
    connexion = null;
    scene.vider();
    hud.hidden = true;
    formulaire.hidden = false;
    bouton.disabled = false;
    erreur.textContent = derniereErreurFatale || "Connexion au serveur perdue.";
  });
  c.open(champNom.value.trim(), champMdp.value);
});
