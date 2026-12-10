-- Module « base » : ce qui se passe quand on utilise ses objets.
-- Les autres modules peuvent aussi écouter « objet_utilise » et réagir aux
-- tags (par exemple un module de faim qui réagit au tag « nourriture »).

local function a_tag(tags, cherche)
  for _, t in ipairs(tags or {}) do
    if t == cherche then return true end
  end
  return false
end

jeu.on("objet_utilise", function(d)
  local def = jeu.objet(d.objet)
  if def == nil then return end
  if a_tag(d.tags, "nourriture") then
    jeu.notifier(d.entite, "Vous mangez : " .. def.nom .. ". Miam !")
  elseif d.objet == "base.lettre" then
    jeu.notifier(d.entite, "« Le trésor du village est dans le coffre de la maison. La clé est sur la place. »")
  end
end)
