-- Module artisanat : annonce (facultative) des grandes constructions.
jeu.on("objet_fabrique", function(e)
  if e.objet == "base.cabane" and jeu.reglage("annoncer_fabrication") then
    jeu.annoncer(jeu.nom(e.entite) .. " vient de fabriquer une cabane !")
  end
end)
