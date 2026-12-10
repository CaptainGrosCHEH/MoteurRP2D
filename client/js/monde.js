// Scène Phaser : affiche la carte et les entités envoyées par le serveur.
// Le client ne décide de rien : il affiche l'état reçu et transmet les
// intentions du joueur (aller à une case, marcher dans une direction).

const NUIT_MAX = 0.6; // opacité du voile de nuit quand la lumière vaut 0
const LISSAGE = 12; // vitesse de rattrapage de la position affichée (par seconde)

// Couleurs des personnages provisoires (en attendant les sprites LPC).
const TEINTES_VILLAGEOIS = [0xe08a3c, 0xd4b13a, 0xb86fd0, 0x4fb3a9, 0xd0607a, 0x8a9a3a];

export class SceneMonde extends Phaser.Scene {
  constructor() {
    super("monde");
    this.connexion = null;
    this.moi = 0; // identifiant de mon personnage
    this.carte = null; // { nom, tilemap, couches, tw, th }
    this.carteEnCours = null; // nom de la carte en chargement
    this.entites = new Map(); // id → { conteneur, cibleX, cibleY }
    this.dernierEtat = null;
    this.direction = { dx: 0, dy: 0 };
  }

  create() {
    this.creerTextures();
    // Voile de nuit : fixe à l'écran, assez grand pour couvrir l'écran à
    // tous les niveaux de zoom (le zoom s'applique autour du centre).
    this.voile = this.add.rectangle(0, 0, 1, 1, 0x0a0a30, 1)
      .setScrollFactor(0).setDepth(1e6).setAlpha(0);
    const placerVoile = (l, h) => this.voile.setPosition(l / 2, h / 2).setSize(l * 4, h * 4);
    placerVoile(this.scale.width, this.scale.height);
    this.scale.on("resize", (taille) => placerVoile(taille.width, taille.height));
    this.cameras.main.setZoom(1.5);

    this.input.on("pointerdown", (pointeur) => {
      if (!this.carte || !this.connexion) return;
      const p = this.cameras.main.getWorldPoint(pointeur.x, pointeur.y);
      const x = Math.floor(p.x / this.carte.tw);
      const y = Math.floor(p.y / this.carte.th);
      this.connexion.send({ type: "deplacer", x, y });
      this.marqueur(x, y);
    });
    this.input.on("wheel", (_p, _o, _dx, dy) => {
      const cam = this.cameras.main;
      cam.setZoom(Phaser.Math.Clamp(cam.zoom * (dy > 0 ? 0.9 : 1.1), 0.5, 4));
    });
    this.touches = this.input.keyboard.addKeys({
      haut: "UP", bas: "DOWN", gauche: "LEFT", droite: "RIGHT",
      z: "Z", q: "Q", s: "S", d: "D", w: "W", a: "A",
    });
  }

  // Textures dessinées à la volée : personnages et arbres provisoires.
  creerTextures() {
    const g = this.make.graphics({ x: 0, y: 0 }, false);
    const rond = (cle, couleur) => {
      g.clear();
      g.fillStyle(0x000000, 0.35).fillEllipse(14, 26, 22, 8); // ombre
      g.fillStyle(couleur).fillCircle(14, 13, 11);
      g.lineStyle(2, 0xffffff, 0.9).strokeCircle(14, 13, 11);
      g.generateTexture(cle, 28, 30);
    };
    rond("moi", 0x3d7be0);
    rond("joueur", 0x3fbf5f);
    rond("inconnu", 0x888888);
    TEINTES_VILLAGEOIS.forEach((c, i) => rond(`villageois${i}`, c));
    g.clear();
    g.fillStyle(0x000000, 0.3).fillEllipse(16, 40, 26, 8);
    g.fillStyle(0x6b4a2b).fillRect(13, 24, 6, 16);
    g.fillStyle(0x2f7d32).fillCircle(16, 16, 14);
    g.fillStyle(0x3f9d42).fillCircle(11, 12, 7);
    g.generateTexture("arbre", 32, 44);
    g.destroy();
  }

  setConnexion(connexion) {
    this.connexion = connexion;
  }

  setMoi(id) {
    this.moi = id;
  }

  // Oublie tout (déconnexion).
  vider() {
    for (const e of this.entites.values()) e.conteneur.destroy();
    this.entites.clear();
    if (this.carte) this.carte.tilemap.destroy();
    this.carte = null;
    this.carteEnCours = null;
    this.moi = 0;
    this.connexion = null;
    this.voile.setAlpha(0);
  }

  // Charge et affiche une carte (message « carte »).
  async chargerCarte(nom, url) {
    this.carteEnCours = nom;
    const cle = `carte:${nom}`;
    if (!this.cache.tilemap.exists(cle)) {
      const rep = await fetch(url);
      if (!rep.ok) throw new Error(`carte ${nom} : ${rep.status}`);
      const donnees = await rep.json();
      this.cache.tilemap.add(cle, { format: Phaser.Tilemaps.Formats.TILED_JSON, data: donnees });
      for (const ts of donnees.tilesets) {
        if (!this.textures.exists(ts.image)) this.load.image(ts.image, ts.image);
      }
      await new Promise((ok) => {
        this.load.once("complete", ok);
        this.load.start();
      });
    }
    if (this.carteEnCours !== nom) return; // une autre carte a été demandée entre-temps
    this.afficherCarte(nom, cle);
  }

  afficherCarte(nom, cle) {
    // Les images des tilesets ont été chargées sous la clé = leur URL.
    const images = new Map(this.cache.tilemap.get(cle).data.tilesets.map((ts) => [ts.name, ts.image]));
    for (const e of this.entites.values()) e.conteneur.destroy();
    this.entites.clear();
    if (this.carte) this.carte.tilemap.destroy();

    const tilemap = this.make.tilemap({ key: cle });
    const jeux = tilemap.tilesets.map((ts) => tilemap.addTilesetImage(ts.name, images.get(ts.name)));
    tilemap.layers.forEach((donnees, i) => {
      const couche = tilemap.createLayer(donnees.name, jeux);
      if (!couche) return;
      couche.setDepth(-1000 + i);
      if (!donnees.visible || donnees.name.toLowerCase() === "collisions") couche.setVisible(false);
    });
    this.carte = { nom, tilemap, tw: tilemap.tileWidth, th: tilemap.tileHeight };
    const cam = this.cameras.main;
    cam.setBounds(0, 0, tilemap.widthInPixels, tilemap.heightInPixels);
    if (this.dernierEtat) this.appliquerEtat(this.dernierEtat);
  }

  // Met à jour les entités (message « etat »).
  appliquerEtat(etat) {
    this.dernierEtat = etat;
    const l = etat.heure.lumiere;
    this.voile.setAlpha((1 - l) * NUIT_MAX);
    if (!this.carte) return;

    const vus = new Set();
    for (const e of etat.entites) {
      vus.add(e.id);
      const cibleX = e.x * this.carte.tw;
      const cibleY = e.y * this.carte.th;
      let ent = this.entites.get(e.id);
      if (!ent) {
        ent = this.creerEntite(e, cibleX, cibleY);
        this.entites.set(e.id, ent);
      }
      ent.cibleX = cibleX;
      ent.cibleY = cibleY;
      if (e.sprite === "arbre" && ent.variante !== e.variante) {
        ent.variante = e.variante;
        ent.image.setScale(0.6 + 0.12 * (e.variante ?? 0));
      }
    }
    for (const [id, ent] of this.entites) {
      if (!vus.has(id)) {
        ent.conteneur.destroy();
        this.entites.delete(id);
      }
    }
  }

  creerEntite(e, x, y) {
    let texture = "inconnu";
    let origineY = 0.85;
    if (e.id === this.moi) texture = "moi";
    else if (e.sprite === "joueur") texture = "joueur";
    else if (e.sprite === "villageois") texture = `villageois${(e.variante ?? 0) % TEINTES_VILLAGEOIS.length}`;
    else if (e.sprite === "arbre") { texture = "arbre"; origineY = 0.9; }

    const image = this.add.image(0, 0, texture).setOrigin(0.5, origineY);
    const enfants = [image];
    if (e.nom && e.sprite !== "arbre") {
      const etiquette = this.add.text(0, -28, e.nom, {
        fontFamily: "system-ui, sans-serif", fontSize: "11px", color: "#ffffff",
        stroke: "#000000", strokeThickness: 3,
      }).setOrigin(0.5, 1).setResolution(2);
      enfants.push(etiquette);
    }
    const conteneur = this.add.container(x, y, enfants);
    const ent = { conteneur, image, cibleX: x, cibleY: y, variante: -1 };
    if (e.id === this.moi) {
      this.cameras.main.startFollow(conteneur, true, 0.15, 0.15);
    }
    return ent;
  }

  marqueur(x, y) {
    const tw = this.carte.tw, th = this.carte.th;
    const r = this.add.rectangle(x * tw + tw / 2, y * th + th / 2, tw - 4, th - 4)
      .setStrokeStyle(2, 0xffffff, 0.9).setDepth(1e5);
    this.tweens.add({ targets: r, alpha: 0, duration: 500, onComplete: () => r.destroy() });
  }

  update(_temps, delta) {
    // Position affichée : rattrape en douceur la position reçue du serveur.
    const k = Math.min(1, (delta / 1000) * LISSAGE);
    for (const ent of this.entites.values()) {
      const c = ent.conteneur;
      const dx = ent.cibleX - c.x, dy = ent.cibleY - c.y;
      if (Math.abs(dx) > 64 || Math.abs(dy) > 64) c.setPosition(ent.cibleX, ent.cibleY); // téléportation
      else c.setPosition(c.x + dx * k, c.y + dy * k);
      c.setDepth(c.y);
    }

    // Clavier : on n'envoie qu'un changement de direction.
    if (!this.connexion || !this.touches) return;
    if (document.activeElement && document.activeElement.tagName === "INPUT") return;
    const t = this.touches;
    const dx = (t.droite.isDown || t.d.isDown ? 1 : 0) - (t.gauche.isDown || t.q.isDown || t.a.isDown ? 1 : 0);
    const dy = (t.bas.isDown || t.s.isDown ? 1 : 0) - (t.haut.isDown || t.z.isDown || t.w.isDown ? 1 : 0);
    if (dx !== this.direction.dx || dy !== this.direction.dy) {
      this.direction = { dx, dy };
      this.connexion.send({ type: "marcher", dx, dy });
    }
  }
}
