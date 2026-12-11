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
    this.miniCarte = null; // caméra de la mini-carte, ou null si masquée
    this.miniCarteVoulue = false;
    this.surZoom = null; // rappel quand le zoom change
    this.iconeObjet = (id) => "▪"; // icône d'un objet (fournie par l'inventaire)
    this.surClicCase = null; // si défini, un clic sur la carte l'appelle au lieu de « deplacer »
  }

  create() {
    this.creerTextures();
    // Voile de nuit : fixe à l'écran, assez grand pour couvrir l'écran à
    // tous les niveaux de zoom (le zoom s'applique autour du centre).
    this.voile = this.add.rectangle(0, 0, 1, 1, 0x0a0a30, 1)
      .setScrollFactor(0).setDepth(1e6).setAlpha(0);
    const placerVoile = (l, h) => this.voile.setPosition(l / 2, h / 2).setSize(l * 4, h * 4);
    placerVoile(this.scale.width, this.scale.height);
    this.scale.on("resize", (taille) => {
      placerVoile(taille.width, taille.height);
      this.cleCiel = null;
    });
    this.cameras.main.setZoom(1.5);

    const caseSous = (pointeur) => {
      const p = this.cameras.main.getWorldPoint(pointeur.x, pointeur.y);
      return [Math.floor(p.x / this.carte.tw), Math.floor(p.y / this.carte.th)];
    };
    // Peinture (mode créateur) : appui, glissé, relâché.
    this.input.on("pointermove", (pointeur) => {
      if (!this.carte || !this.surGlisserCase || !pointeur.isDown) return;
      this.surGlisserCase.glisser(...caseSous(pointeur));
    });
    this.input.on("pointerup", () => this.surGlisserCase?.fin());
    this.input.on("pointerdown", (pointeur) => {
      if (!this.carte || !this.connexion) return;
      const [x, y] = caseSous(pointeur);
      if (this.surGlisserCase) {
        this.surGlisserCase.debut(x, y);
        return;
      }
      // Toucher un monstre ou un joueur le prend pour cible (sans s'y déplacer).
      if (!this.surClicCase) {
        const p = this.cameras.main.getWorldPoint(pointeur.x, pointeur.y);
        const id = this.monstreSous(p.x, p.y);
        if (id) {
          this.surCibleEntite?.(id);
          return;
        }
      }
      this.marqueur(x, y);
      if (this.surClicCase) {
        this.surClicCase(x, y);
        return;
      }
      this.connexion.send({ type: "deplacer", x, y });
    });
    this.input.on("wheel", (_p, _o, _dx, dy) => this.zoomer(dy > 0 ? 0.9 : 1.1));
    this.scale.on("resize", () => {
      this.placerMiniCarte();
      this.decalerCamera();
    });
  }

  // Zoom de la vue principale (facteur multiplicatif).
  zoomer(facteur) {
    this.definirZoom(this.cameras.main.zoom * facteur);
  }

  definirZoom(z) {
    const cam = this.cameras.main;
    cam.setZoom(Phaser.Math.Clamp(z, 0.5, 4));
    this.decalerCamera();
    this.surZoom?.(cam.zoom);
  }

  // Mini-carte : seconde caméra qui montre toute la carte, en haut à gauche.
  basculerMiniCarte() {
    this.miniCarteVoulue = !this.miniCarteVoulue;
    this.placerMiniCarte();
    return this.miniCarteVoulue;
  }

  placerMiniCarte() {
    if (this.miniCarte) {
      this.cameras.remove(this.miniCarte);
      this.miniCarte = null;
    }
    if (!this.miniCarteVoulue || !this.carte) return;
    const tm = this.carte.tilemap;
    const petit = this.scale.width < 700;
    const cote = petit ? 130 : 200;
    const zoom = Math.min(cote / tm.widthInPixels, cote / tm.heightInPixels);
    const l = Math.round(tm.widthInPixels * zoom), h = Math.round(tm.heightInPixels * zoom);
    // En haut à gauche, sous l'heure (les panneaux s'ouvrent à droite ou en bas).
    const x = 10;
    const y = petit ? 66 : 76;
    const cam = this.cameras.add(x, y, l, h).setZoom(zoom).setBackgroundColor(0x000000);
    cam.centerOn(tm.widthInPixels / 2, tm.heightInPixels / 2);
    cam.ignore(this.voile);
    for (const e of this.entites.values()) if (e.etiquette) cam.ignore(e.etiquette);
    this.miniCarte = cam;
  }

  // Textures dessinées à la volée : personnages et arbres provisoires.
  creerTextures() {
    // Pluie et neige.
    const p = this.make.graphics({ x: 0, y: 0 }, false);
    p.fillStyle(0xaac8ff, 1).fillRect(0, 0, 2, 12);
    p.generateTexture("goutte", 2, 12);
    p.clear().fillStyle(0xffffff, 1).fillCircle(3, 3, 3);
    p.generateTexture("flocon", 6, 6);
    p.destroy();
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
    rond("notaire", 0x6a2c8c);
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
    this.dernierEtat = null;
    this.voile.setAlpha(0);
    this.placerMiniCarte();
  }

  // Charge et affiche une carte (message « carte »).
  async chargerCarte(nom, url) {
    this.carteEnCours = nom;
    this.urlCarte = url;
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

    for (const t of this.etiquettesProprietes ?? []) t.destroy();
    this.etiquettesProprietes = [];
    const tilemap = this.make.tilemap({ key: cle });
    const jeux = tilemap.tilesets.map((ts) => tilemap.addTilesetImage(ts.name, images.get(ts.name)));
    const couches = [];
    tilemap.layers.forEach((donnees, i) => {
      const couche = tilemap.createLayer(donnees.name, jeux);
      if (!couche) return;
      couches.push(couche);
      couche.setDepth(-1000 + i);
      if (!donnees.visible || donnees.name.toLowerCase() === "collisions") couche.setVisible(false);
    });
    this.carte = { nom, tilemap, couches, tw: tilemap.tileWidth, th: tilemap.tileHeight, donnees: this.cache.tilemap.get(cle).data };
    this.ressources = new Map();
    this.dessinerProprietes(cle);
    if (this.dernieresRessources) this.appliquerRessources(this.dernieresRessources);
    const cam = this.cameras.main;
    cam.setBounds(0, 0, tilemap.widthInPixels, tilemap.heightInPixels);
    this.placerMiniCarte();
    this.cleCiel = null; // météo recalculée (dedans ou dehors)
    if (this.dernierEtat) this.appliquerEtat(this.dernierEtat);
    this.surCarteAffichee?.();
  }

  // La carte a été modifiée (mode créateur) : on la relit si on y est.
  rechargerCarte(nom) {
    const cle = `carte:${nom}`;
    if (this.cache.tilemap.exists(cle)) this.cache.tilemap.remove(cle);
    if (this.carte?.nom === nom && this.urlCarte) return this.chargerCarte(nom, this.urlCarte);
    return Promise.resolve();
  }

  // Calque du mode créateur : tous les objets de la carte (contours,
  // icône, nom), l'objet choisi en évidence, l'aperçu d'un objet à poser.
  dessinerCreateur(objets, selection, apercu, couleurs, icones) {
    this.calqueCreateur?.destroy();
    for (const t of this.textesCreateur ?? []) t.destroy();
    this.textesCreateur = [];
    this.calqueCreateur = null;
    if (!objets || !this.carte) return;
    const tw = this.carte.tw, th = this.carte.th;
    const g = this.add.graphics().setDepth(9e4);
    this.miniCarte?.ignore(g);
    const dessiner = (o, choisi, fantome) => {
      const c = Phaser.Display.Color.HexStringToColor(couleurs[o.classe] ?? "#ffffff").color;
      const x = o.x * tw, y = o.y * th, w = o.w * tw, h = o.h * th;
      if (o.forme === "point") {
        g.fillStyle(c, choisi ? 0.9 : 0.6).fillCircle(x + tw / 2, y + th / 2, choisi ? 9 : 6);
      } else {
        g.fillStyle(c, fantome ? 0.35 : choisi ? 0.3 : 0.12).fillRect(x, y, w, h);
      }
      g.lineStyle(choisi ? 3 : 1.5, choisi ? 0xffffff : c, choisi ? 1 : 0.9).strokeRect(x + 1, y + 1, w - 2, h - 2);
      const t = this.add.text(x + 2, y + 1, `${icones[o.classe] ?? "▪"} ${o.nom || ""}`, {
        fontFamily: "system-ui, sans-serif", fontSize: "10px", color: "#ffffff", stroke: "#000000", strokeThickness: 3,
      }).setResolution(2).setDepth(9e4 + 1).setAlpha(o.modifiable === false ? 0.6 : 1);
      this.miniCarte?.ignore(t);
      this.textesCreateur.push(t);
    };
    for (const o of objets) if (o.id !== selection) dessiner(o, false, false);
    const choisi = objets.find((o) => o.id === selection);
    if (choisi) dessiner(choisi, true, false);
    if (apercu) dessiner(apercu, true, true);
    this.calqueCreateur = g;
  }

  // Tuiles repeintes (message « tuiles ») : calque affiché et copie en cache.
  appliquerTuiles(msg) {
    const donnees = this.cache.tilemap.get(`carte:${msg.carte}`)?.data;
    const calque = donnees && trouverCalque(donnees.layers, msg.couche);
    for (const [x, y, g] of msg.cases) {
      if (calque) calque.data[y * calque.width + x] = g;
    }
    if (this.carte?.nom !== msg.carte) return;
    const couche = this.coucheTuiles(msg.couche);
    if (!couche) return;
    for (const [x, y, g] of msg.cases) {
      if (g) couche.putTileAt(g, x, y);
      else couche.removeTileAt(x, y);
    }
  }

  // Calque de tuiles affiché, par son nom (« groupe/calque »).
  coucheTuiles(nom) {
    return this.carte?.couches.find((c) => c.layer.name === nom) ?? null;
  }

  // Noms des calques de tuiles de la carte affichée.
  nomsCouches() {
    return this.carte?.couches.map((c) => c.layer.name) ?? [];
  }

  // Calque mis en avant pendant la peinture (les calques cachés, comme les
  // collisions, deviennent visibles en transparence).
  mettreEnAvant(nom) {
    for (const c of this.carte?.couches ?? []) {
      c.creatorVisible ??= c.visible;
      const actif = c.layer.name === nom;
      c.setVisible(c.creatorVisible || actif).setAlpha(actif && !c.creatorVisible ? 0.6 : 1);
    }
  }

  retablirCouches() {
    for (const c of this.carte?.couches ?? []) {
      if (c.creatorVisible !== undefined) c.setVisible(c.creatorVisible).setAlpha(1);
      delete c.creatorVisible;
    }
  }

  // Aperçu d'un rectangle de peinture.
  apercuRectangle(r) {
    this.apercuPeinture?.destroy();
    this.apercuPeinture = null;
    if (!r || !this.carte) return;
    const tw = this.carte.tw, th = this.carte.th;
    this.apercuPeinture = this.add.rectangle(r.x * tw, r.y * th, r.w * tw, r.h * th, 0xffffff, 0.15)
      .setOrigin(0).setStrokeStyle(2, 0xffffff, 0.9).setDepth(9e4 + 2);
    this.miniCarte?.ignore(this.apercuPeinture);
  }

  // Centre la vue sur une case (le personnage reste suivi ensuite).
  regarder(x, y) {
    if (!this.carte) return;
    const cam = this.cameras.main;
    cam.stopFollow();
    cam.pan(x * this.carte.tw + this.carte.tw / 2, y * this.carte.th + this.carte.th / 2, 300);
  }

  suivreMoi() {
    const e = this.entites.get(this.moi);
    if (e) this.cameras.main.startFollow(e.conteneur, true, 0.15, 0.15);
  }

  // Contours des propriétés (objets « propriete » de la carte), pour savoir
  // où l'on peut acheter, louer et poser des objets ; icônes des ressources
  // et des postes de travail.
  dessinerProprietes(cle) {
    this.contours?.destroy();
    const g = this.add.graphics().setDepth(-10);
    const couleurs = { maison: 0xe8c987, terrain_agricole: 0x9be36b, terrain_constructible: 0x6bb7e3 };
    for (const couche of this.cache.tilemap.get(cle).data.layers) {
      if (couche.type !== "objectgroup") continue;
      for (const o of couche.objects ?? []) {
        // Ressources et postes de travail : leur icône (emoji), s'il y en a une.
        if (o.type === "ressource" || o.type === "poste" || o.type === "banque") {
          const prop = (n, defaut) => o.properties?.find?.((p) => p.name === n)?.value ?? (n === "icone" && o.type === "banque" ? "🏦" : defaut);
          const texte = (emoji) => {
            const t = this.add.text(o.x + o.width / 2, o.y + o.height / 2, emoji, { fontSize: "20px" })
              .setOrigin(0.5).setResolution(2).setDepth(-8);
            this.etiquettesProprietes = [...(this.etiquettesProprietes ?? []), t];
            return t;
          };
          const icone = prop("icone", "") ? texte(prop("icone", "")) : null;
          if (o.type === "ressource") {
            // État épuisé : icône de remplacement (souche…), et l'icône et le
            // décor sous l'objet cachés si masquer_epuisee (vrai par défaut).
            const autre = prop("icone_epuisee", "") ? texte(prop("icone_epuisee", "")).setVisible(false) : null;
            const cases = [];
            const tw = this.carte.tw, th = this.carte.th;
            for (let y = Math.floor(o.y / th); y < Math.ceil((o.y + o.height) / th); y++) {
              for (let x = Math.floor(o.x / tw); x < Math.ceil((o.x + o.width) / tw); x++) cases.push([x, y]);
            }
            this.ressources.set(o.id, { icone, autre, cases, masquer: prop("masquer_epuisee", true), epuisee: false });
          }
          continue;
        }
        if (o.type !== "propriete" || !o.width) continue;
        const c = couleurs[o.properties?.find?.((p) => p.name === "type")?.value] ?? 0xe8c987;
        g.lineStyle(2, c, 0.8).strokeRect(o.x + 1, o.y + 1, o.width - 2, o.height - 2);
        g.fillStyle(c, 0.08).fillRect(o.x, o.y, o.width, o.height);
        const t = this.add.text(o.x + 4, o.y + 3, o.name, {
          fontFamily: "system-ui, sans-serif", fontSize: "10px", color: "#ffffff", stroke: "#000000", strokeThickness: 3,
        }).setResolution(2).setDepth(-9);
        this.etiquettesProprietes = [...(this.etiquettesProprietes ?? []), t];
      }
    }
    this.contours = g;
  }

  // Ressources épuisées (message « ressources »).
  appliquerRessources(msg) {
    this.dernieresRessources = msg;
    if (!this.carte || msg.carte !== this.carte.nom) return;
    const epuisees = new Set(msg.epuisees);
    for (const [id, r] of this.ressources) {
      const ep = epuisees.has(id);
      if (ep === r.epuisee) continue;
      r.epuisee = ep;
      r.autre?.setVisible(ep);
      if (!r.masquer) continue;
      r.icone?.setVisible(!ep);
      // Décor (tous les calques sauf le premier, le sol) sous la ressource.
      for (const couche of this.carte.couches.slice(1)) {
        for (const [x, y] of r.cases) {
          const tuile = couche.getTileAt(x, y);
          if (tuile) tuile.setVisible(!ep);
        }
      }
    }
  }

  // Met à jour les entités (message « etat »).
  appliquerEtat(etat) {
    this.dernierEtat = etat;
    const l = etat.heure.lumiere;
    this.voile.setAlpha((1 - l) * NUIT_MAX);
    this.appliquerCiel(etat.heure.saison, etat.heure.meteo);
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
      if (ent.sprite !== e.sprite && e.sprite?.startsWith("icone:")) {
        ent.image.setText(e.sprite.slice(6)); // culture qui pousse
      }
      ent.sprite = e.sprite;
      this.majJauge(ent, e.vie);
      // Nom (et guilde) des personnages.
      const nom = e.guilde ? `${e.nom}\n‹${e.guilde}›` : e.nom;
      if (ent.etiquette && e.nom && ent.nom !== nom && !e.sprite?.startsWith("monstre:")) {
        ent.etiquette.setText(nom);
        ent.nom = nom;
      }
      if (e.sprite === "arbre" && ent.variante !== e.variante) {
        ent.variante = e.variante;
        ent.image.setScale(0.6 + 0.12 * (e.variante ?? 0));
      }
    }
    for (const [id, ent] of this.entites) {
      if (!vus.has(id)) {
        if (this.anneauCible?.parentContainer === ent.conteneur) this.anneauCible = null;
        ent.conteneur.destroy();
        this.entites.delete(id);
      }
    }
  }

  // Écran en hauteur (smartphone) : le personnage est montré plus haut que
  // le centre, pour que les boutons d'action en bas ne le cachent pas.
  decalerCamera() {
    const { width, height } = this.scale;
    const zoom = this.cameras.main.zoom || 1;
    this.cameras.main.setFollowOffset(0, height > width ? -(height * 0.1) / zoom : 0);
  }

  // Jauge de vie au-dessus d'une entité blessée (vie en %, absente si
  // pleine).
  majJauge(ent, vie) {
    if (!vie) {
      ent.jauge?.setVisible(false);
      return;
    }
    if (!ent.jauge) {
      ent.jauge = this.add.graphics();
      ent.conteneur.add(ent.jauge);
      this.miniCarte?.ignore(ent.jauge);
    }
    const l = 28, y = ent.hautJauge ?? -26;
    ent.jauge.clear().setVisible(true);
    ent.jauge.fillStyle(0x000000, 0.6).fillRect(-l / 2 - 1, y - 1, l + 2, 5);
    ent.jauge.fillStyle(vie < 30 ? 0xff3b30 : 0xd9534f, 1).fillRect(-l / 2, y, (l * vie) / 100, 3);
  }

  // Bulle de parole au-dessus d'un personnage (canal local).
  bulle(id, texte) {
    const ent = this.entites.get(id);
    if (!ent) return;
    ent.bulle?.destroy();
    const court = texte.length > 80 ? texte.slice(0, 77) + "…" : texte;
    const t = this.add.text(0, ent.etiquette?.text?.includes("\n") ? -62 : -48, court, {
      fontFamily: "system-ui, sans-serif", fontSize: "12px", color: "#111111",
      backgroundColor: "#f4f1e8", padding: { x: 6, y: 4 }, wordWrap: { width: 180 }, align: "center",
    }).setOrigin(0.5, 1).setResolution(2);
    ent.conteneur.add(t);
    this.miniCarte?.ignore(t);
    ent.bulle = t;
    this.time.delayedCall(4500, () => { if (ent.bulle === t) { t.destroy(); ent.bulle = null; } });
  }

  // Un coup porté ou un sort (message « combat ») : projectile éventuel,
  // puis dégâts (ou soin) qui s'envolent.
  afficherCoup(msg) {
    const ent = this.entites.get(msg.cible);
    if (!ent) return;
    const source = this.entites.get(msg.source);
    const montrer = () => {
      const moi = msg.cible === this.moi;
      const texte = msg.soin ? `+${msg.soin}` : msg.degats ? `−${msg.degats}` : msg.icone ?? "";
      const couleur = msg.soin ? "#7dff8a" : moi ? "#ff5a4f" : "#ffe28a";
      const t = this.add.text(ent.conteneur.x, ent.conteneur.y - 30, texte, {
        fontFamily: "system-ui, sans-serif", fontSize: "16px", fontStyle: "bold",
        color: couleur, stroke: "#000000", strokeThickness: 4,
      }).setOrigin(0.5).setResolution(2).setDepth(1e5);
      this.miniCarte?.ignore(t);
      this.tweens.add({ targets: t, y: t.y - 28, alpha: 0, duration: 900, onComplete: () => t.destroy() });
      if (msg.degats) this.tweens.add({ targets: ent.image, alpha: 0.3, duration: 80, yoyo: true });
    };
    // Sort lancé sur un autre : l'icône vole du lanceur à la cible.
    if (msg.icone && source && source !== ent) {
      const p = this.add.text(source.conteneur.x, source.conteneur.y - 10, msg.icone, { fontSize: "22px" })
        .setOrigin(0.5).setResolution(2).setDepth(1e5);
      this.miniCarte?.ignore(p);
      this.tweens.add({
        targets: p, x: ent.conteneur.x, y: ent.conteneur.y - 10, duration: 250,
        onComplete: () => { p.destroy(); montrer(); },
      });
      return;
    }
    if (msg.icone && source === ent) {
      const halo = this.add.text(ent.conteneur.x, ent.conteneur.y - 10, msg.icone, { fontSize: "28px" })
        .setOrigin(0.5).setResolution(2).setDepth(1e5);
      this.miniCarte?.ignore(halo);
      this.tweens.add({ targets: halo, scale: 1.8, alpha: 0, duration: 600, onComplete: () => halo.destroy() });
    }
    montrer();
  }

  creerEntite(e, x, y) {
    // Monstre : son icône, son nom en rouge.
    // PNJ nommé à icône (module) : même rendu, nom en jaune pâle.
    const pnj = e.sprite?.startsWith("pnj:");
    if (e.sprite?.startsWith("monstre:") || pnj) {
      const icone = this.add.text(0, 0, e.sprite.slice(pnj ? 4 : 8), {
        fontFamily: "system-ui, 'Apple Color Emoji', 'Segoe UI Emoji', 'Noto Color Emoji', sans-serif", fontSize: "26px",
      }).setOrigin(0.5, 0.6).setResolution(2);
      const etiquette = this.add.text(0, -18, `${e.nom ?? ""}${e.niveau ? ` · niv. ${e.niveau}` : ""}`, {
        fontFamily: "system-ui, sans-serif", fontSize: "10px", color: pnj ? "#ffe9a8" : "#ffb3a8", stroke: "#000000", strokeThickness: 3,
      }).setOrigin(0.5, 1).setResolution(2);
      const conteneur = this.add.container(x, y, [icone, etiquette]);
      this.miniCarte?.ignore(etiquette);
      return { conteneur, image: icone, etiquette, cibleX: x, cibleY: y, variante: -1, sprite: e.sprite, hautJauge: -32 };
    }
    // Objet posé, culture, animal : une icône (emoji) en attendant les graphismes.
    const emoji = e.sprite?.startsWith("objet:") ? this.iconeObjet(e.sprite.slice(6))
      : e.sprite?.startsWith("icone:") ? e.sprite.slice(6) : null;
    if (emoji !== null) {
      const icone = this.add.text(0, 0, emoji, {
        fontFamily: "system-ui, 'Apple Color Emoji', 'Segoe UI Emoji', 'Noto Color Emoji', sans-serif", fontSize: "24px",
      }).setOrigin(0.5, 0.6).setResolution(2);
      const conteneur = this.add.container(x, y, [icone]);
      return { conteneur, image: icone, etiquette: null, cibleX: x, cibleY: y, variante: -1, sprite: e.sprite };
    }
    let texture = "inconnu";
    let origineY = 0.85;
    if (e.id === this.moi) texture = "moi";
    else if (e.sprite === "joueur") texture = "joueur";
    else if (e.sprite === "notaire") texture = "notaire";
    else if (e.sprite === "villageois") texture = `villageois${(e.variante ?? 0) % TEINTES_VILLAGEOIS.length}`;
    else if (e.sprite === "arbre") { texture = "arbre"; origineY = 0.9; }

    const image = this.add.image(0, 0, texture).setOrigin(0.5, origineY);
    const enfants = [image];
    let etiquette = null;
    if (e.nom && e.sprite !== "arbre") {
      etiquette = this.add.text(0, -28, e.guilde ? `${e.nom}\n‹${e.guilde}›` : e.nom, {
        fontFamily: "system-ui, sans-serif", fontSize: "11px", color: "#ffffff",
        stroke: "#000000", strokeThickness: 3, align: "center",
      }).setOrigin(0.5, 1).setResolution(2);
      enfants.push(etiquette);
    }
    const conteneur = this.add.container(x, y, enfants);
    const ent = { conteneur, image, etiquette, cibleX: x, cibleY: y, variante: -1, nom: e.guilde ? `${e.nom}\n‹${e.guilde}›` : e.nom };
    if (this.miniCarte && etiquette) this.miniCarte.ignore(etiquette);
    if (e.id === this.moi) {
      this.cameras.main.startFollow(conteneur, true, 0.15, 0.15);
      this.decalerCamera();
    }
    return ent;
  }

  // Saison et météo : teinte de saison, pluie, neige, brouillard, orage.
  // Rien à l'intérieur (propriété de carte « interieur »).
  appliquerCiel(saison, meteo) {
    const dedans = this.carte?.donnees?.properties?.some?.((p) => p.name === "interieur" && p.value);
    const cle = dedans ? "" : `${saison}/${meteo}`;
    if (cle === this.cleCiel) return;
    this.cleCiel = cle;
    for (const o of this.objetsCiel ?? []) o.destroy();
    this.objetsCiel = [];
    this.eclairs?.remove();
    this.eclairs = null;
    if (!cle) return;
    const l = this.scale.width, h = this.scale.height;
    const voile = (couleur, alpha) => {
      const r = this.add.rectangle(l / 2, h / 2, l * 4, h * 4, couleur, alpha).setScrollFactor(0).setDepth(1e6 - 2);
      this.miniCarte?.ignore(r);
      this.objetsCiel.push(r);
      return r;
    };
    const teinte = { hiver: [0xdfefff, 0.12], automne: [0xff9a3c, 0.06] }[saison];
    if (teinte) voile(...teinte);
    if (meteo === "nuageux" || meteo === "pluie" || meteo === "orage") voile(0x303844, meteo === "nuageux" ? 0.12 : 0.2);
    if (meteo === "brouillard") voile(0xc8ccd0, 0.38);
    const chute = (texture, cfg) => {
      const p = this.add.particles(0, 0, texture, {
        x: { min: -l, max: 2 * l }, y: -h / 2, ...cfg,
      }).setScrollFactor(0).setDepth(1e6 - 1);
      this.miniCarte?.ignore(p);
      this.objetsCiel.push(p);
    };
    if (meteo === "pluie" || meteo === "orage") {
      chute("goutte", { speedY: { min: 600, max: 800 }, speedX: -60, lifespan: 1600, quantity: meteo === "orage" ? 6 : 3, frequency: 16, alpha: 0.55 });
    }
    if (meteo === "neige") {
      chute("flocon", { y: { min: -h / 2, max: h * 1.5 }, speedY: { min: 40, max: 90 }, speedX: { min: -30, max: 30 }, lifespan: 12000, quantity: 2, frequency: 60, alpha: { start: 0.9, end: 0.6 }, scale: { min: 0.6, max: 1.3 } });
    }
    if (meteo === "orage") {
      const flash = voile(0xffffff, 0);
      this.eclairs = this.time.addEvent({ delay: 7000, loop: true, callback: () => {
        if (Math.random() < 0.6) this.tweens.add({ targets: flash, alpha: { from: 0.55, to: 0 }, duration: 350, ease: "Quad.easeOut" });
      } });
    }
  }

  // Monstre ou autre joueur sous un point (monde, pixels), le plus proche ; 0 : aucun.
  monstreSous(px, py) {
    let meilleur = 0, d2 = (this.carte.tw * 0.8) ** 2;
    for (const [id, ent] of this.entites) {
      if (!ent.sprite?.startsWith("monstre:") && !(ent.sprite === "joueur" && id !== this.moi)) continue;
      const dx = ent.conteneur.x - px, dy = ent.conteneur.y - (py + 6);
      if (dx * dx + dy * dy < d2) { d2 = dx * dx + dy * dy; meilleur = id; }
    }
    return meilleur;
  }

  // Monstres à moins de rayon cases de moi, du plus proche au plus loin.
  monstresProches(rayon) {
    const moi = this.entites.get(this.moi);
    if (!moi || !this.carte) return [];
    const max = rayon * this.carte.tw;
    return [...this.entites].filter(([, e]) => e.sprite?.startsWith("monstre:"))
      .map(([id, e]) => [id, Math.hypot(e.conteneur.x - moi.conteneur.x, e.conteneur.y - moi.conteneur.y)])
      .filter(([, d]) => d <= max).sort((a, b) => a[1] - b[1]).map(([id]) => id);
  }

  // Cercle sous la cible choisie.
  marquerCible(id) {
    this.anneauCible?.destroy();
    this.anneauCible = null;
    const ent = this.entites.get(id);
    if (!ent) return;
    this.anneauCible = this.add.ellipse(0, 6, 34, 14).setStrokeStyle(2, 0xff5040, 0.95);
    ent.conteneur.addAt(this.anneauCible, 0);
    this.miniCarte?.ignore(this.anneauCible);
  }

  // « Niveau N ! » au-dessus d'un personnage.
  afficherNiveau(id, niveau) {
    const ent = this.entites.get(id);
    if (!ent) return;
    const t = this.add.text(ent.conteneur.x, ent.conteneur.y - 40, `✨ Niveau ${niveau} !`, {
      fontFamily: "system-ui, sans-serif", fontSize: "16px", fontStyle: "bold", color: "#ffd94a", stroke: "#000000", strokeThickness: 4,
    }).setOrigin(0.5).setDepth(1e5).setResolution(2);
    this.miniCarte?.ignore(t);
    this.tweens.add({ targets: t, y: t.y - 36, alpha: 0, duration: 2200, ease: "Cubic.easeOut", onComplete: () => t.destroy() });
  }

  marqueur(x, y) {
    const tw = this.carte.tw, th = this.carte.th;
    const r = this.add.rectangle(x * tw + tw / 2, y * th + th / 2, tw - 4, th - 4)
      .setStrokeStyle(2, 0xffffff, 0.9).setDepth(1e5);
    this.miniCarte?.ignore(r);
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
  }

  // Le personnage qu'on suit (pour le panneau Personnage).
  maPosition() {
    const e = this.dernierEtat?.entites.find((x) => x.id === this.moi);
    return e ? { carte: this.carte?.nom ?? "", x: Math.floor(e.x), y: Math.floor(e.y) } : null;
  }
}

// Calque de tuiles d'un document Tiled par son nom (« groupe/calque »).
function trouverCalque(couches, nom, prefixe = "") {
  for (const c of couches ?? []) {
    if (c.type === "group") {
      const t = trouverCalque(c.layers, nom, `${prefixe}${c.name}/`);
      if (t) return t;
    } else if (c.type === "tilelayer" && prefixe + c.name === nom) {
      return c;
    }
  }
  return null;
}
