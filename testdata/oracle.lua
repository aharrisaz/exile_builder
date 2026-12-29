-- Path of Building's own exporter, untouched, for every tree/gear/skill set we pick.
dofile("exile/head.lua")
local f = assert(io.open(IN_XML, "rb")) local x = f:read("*a") f:close()
loadXML(x, "t")
local E, dk, out = require("Modules.BuildExportPoE2"), require("dkjson"), {}
for i, spec in ipairs(build.treeTab.specList) do
	local function pick(order, sets, active)
		if #order == 1 then return order[1] end
		for _, id in ipairs(order) do if sets[id].title == spec.title then return id end end
		return active
	end
	local items = pick(build.itemsTab.itemSetOrderList, build.itemsTab.itemSets, build.itemsTab.activeItemSetId)
	local skills = pick(build.skillsTab.skillSetOrderList, build.skillsTab.skillSets, build.skillsTab.activeSkillSetId)
	build:SetActiveLoadout({ specId = i, itemSetId = items, skillSetId = skills, configSetId = build.configTab.activeConfigSetId })
	build.buildFlag = true runCallback("OnFrame")
	out[i] = E.BuildTable(build, { name = spec.title or "Default" }, { specIndex = i, skillSetId = skills, itemSetId = items })
end
f = assert(io.open(OUT_JSON, "wb")) f:write((dk.encode(out))) f:close()
