-- Module « habitants » : des PNJ nommés (voir pnj.json).

-- Commande des événements : {"lua": "habitants.travail"} — ce que dit
-- Bertrand selon l'heure.
jeu.commande("travail", function(entite, args)
  local h = jeu.heure().heure
  if h < 12 then
    return "Ce matin, je forge des fers à cheval."
  elseif h < 14 then
    return "Je mange ! Repassez plus tard."
  end
  return "Cet après-midi, j'affûte les outils du village."
end)

-- Le garde compte les contrôles (donnée globale du module).
jeu.commande("controle", function(entite, args)
  local n = (jeu.donnee(0, "controles") or 0) + 1
  jeu.donnee(0, "controles", n)
  return "Contrôle n° " .. n .. ". Vous pouvez passer, " .. jeu.nom(entite) .. "."
end)

-- Réagit aux changements d'activité des PNJ.
jeu.on("pnj_activite", function(d)
  if d.pnj == "habitants.odon" and d.activite == "rester" then
    jeu.journal("Odon prend la garde de nuit sur la place.")
  end
end)

-- Besoins des PNJ : un joueur qui nourrit Bertrand reçoit un petit
-- pourboire, et le journal garde trace des besoins devenus urgents.
jeu.on("pnj_besoin", function(d)
  if d.etat == "comble" and d.par ~= 0 and d.pnj == "habitants.bertrand" then
    jeu.crediter(d.par, 2, "pourboire de Bertrand")
    jeu.notifier(d.par, "Bertrand vous glisse deux pièces.")
  elseif d.etat == "urgent" then
    jeu.journal(d.nom .. " part combler : " .. d.besoin)
  end
end)
