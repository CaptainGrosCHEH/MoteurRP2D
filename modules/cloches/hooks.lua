-- Module « cloches » : écoute l'horloge du monde (bus d'événements).

jeu.on("nouvelle_heure", function(d)
  if d.heure < jeu.reglage("heure_debut") or d.heure > jeu.reglage("heure_fin") then
    return
  end
  local coups = d.heure % 12
  if coups == 0 then coups = 12 end
  jeu.annoncer("Les cloches sonnent " .. coups .. " coup" .. (coups > 1 and "s" or "") .. ".")
  -- Les autres modules peuvent réagir aux cloches sans connaître ce module.
  jeu.emettre("cloches", {heure = d.heure, coups = coups})
end)

jeu.on("periode", function(d)
  if d.periode == "aube" then
    jeu.annoncer("Le soleil se lève sur le village.")
  elseif d.periode == "crépuscule" then
    jeu.annoncer("Le soleil se couche.")
  end
end)

-- Dépendance optionnelle : si le module « accueil » est actif, les cloches
-- saluent aussi les arrivants.
if jeu.actif("accueil") then
  jeu.on("joueur_entre", function(d)
    jeu.notifier(d.entite, "Au loin, une cloche tinte pour vous saluer.")
  end)
end
