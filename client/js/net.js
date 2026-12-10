// Connexion au serveur de jeu (WebSocket, messages JSON).
// Le protocole est décrit dans docs/PROTOCOLE.md.

export class Connexion {
  constructor() {
    this.ws = null;
    this.handlers = new Map();
  }

  // Ouvre la connexion et envoie le message « connexion ».
  open(compte, motDePasse) {
    const proto = location.protocol === "https:" ? "wss" : "ws";
    this.ws = new WebSocket(`${proto}://${location.host}/ws`);
    this.ws.addEventListener("open", () => {
      this.send({ type: "connexion", compte, mot_de_passe: motDePasse });
    });
    this.ws.addEventListener("message", (ev) => {
      let msg;
      try {
        msg = JSON.parse(ev.data);
      } catch {
        return;
      }
      for (const fn of this.handlers.get(msg.type) ?? []) fn(msg);
    });
    this.ws.addEventListener("close", (ev) => {
      for (const fn of this.handlers.get("fermeture") ?? []) fn(ev);
    });
  }

  // Abonne fn aux messages d'un type (ou « fermeture »).
  on(type, fn) {
    if (!this.handlers.has(type)) this.handlers.set(type, []);
    this.handlers.get(type).push(fn);
  }

  send(msg) {
    if (this.ws?.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(msg));
  }

  close() {
    this.ws?.close();
  }
}
