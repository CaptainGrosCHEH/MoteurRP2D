-- Module « accueil » : réactions à l'arrivée des joueurs.
-- Les visites sont rangées dans les données propres au module (jeu.donnee),
-- sauvegardées avec le monde.

jeu.on("joueur_entre", function(d)
  local visites = (jeu.donnee(d.entite, "visites") or 0) + 1
  jeu.donnee(d.entite, "visites", visites)

  if visites == 1 then
    jeu.notifier(d.entite, "Bienvenue, " .. d.nom .. " ! C'est votre première visite.")
  else
    local texte = string.gsub(jeu.reglage("message"), "{nom}", d.nom)
    jeu.notifier(d.entite, texte .. " (visite n° " .. visites .. ")")
  end

  if jeu.reglage("annoncer_arrivees") then
    for _, autre in ipairs(jeu.joueurs()) do
      if autre ~= d.entite then
        jeu.notifier(autre, d.nom .. " vient d'arriver.")
      end
    end
  end
end)

-- Commande utilisable dans les événements : {"lua": "accueil.visites"}
jeu.commande("visites", function(entite, args)
  local n = jeu.donnee(entite, "visites") or 0
  return "Le registre indique " .. n .. " visite(s) au nom de " .. jeu.nom(entite) .. "."
end)

-- Condition utilisable dans les événements :
-- {"si": {"lua": "accueil.habitue", "args": {"min": 3}}, ...}
jeu.condition("habitue", function(entite, args)
  local min = (args and args.min) or 3
  return (jeu.donnee(entite, "visites") or 0) >= min
end)
