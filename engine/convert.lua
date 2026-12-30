-- Converts one Path of Building 2 build (XML) into in-game BuildPlanner tables.
-- Runs inside Path of Building's own code, so gear text and ids always match it.
-- Globals set by the host: IN_XML (path), OUT_JSON (path).
dofile("exile/head.lua")
local dkjson = require "dkjson"
local Export = require("Modules.BuildExportPoE2")

local s_format = string.format
local function array(t) return setmetatable(t or {}, { __jsontype = "array" }) end
local function finish(result)
	local f = assert(io.open(OUT_JSON, "wb"))
	f:write((assert(dkjson.encode(result, { indent = false }))))
	f:close()
end
local function clean(s) return (StripEscapes(tostring(s or "")):gsub("[{}]", "")) end

local f = assert(io.open(IN_XML, "rb"))
local xmlText = f:read("*a")
f:close()

local function promptError()
	if launch.promptMsg then
		return StripEscapes(tostring(launch.promptMsg)):match("[^\n]+")
	end
end
local startupError = promptError()
if startupError then error("Path of Building did not start: " .. startupError) end
loadXML(xmlText, "import")
if promptError() then error("The build may be damaged or incomplete.") end
if not (build.treeTab and build.skillsTab and build.itemsTab and build.spec) then
	error("The build may be damaged or incomplete.")
end
local treeTab, skillsTab, itemsTab = build.treeTab, build.skillsTab, build.itemsTab

-- What the XML asked for, to spot anything Path of Building dropped while loading.
local xmlSpecNodes = {}
for attrs in xmlText:gmatch("<Spec%s([^>]*)>") do
	local ids = {}
	for id in (attrs:match('nodes="([^"]*)"') or ""):gmatch("%d+") do ids[#ids + 1] = tonumber(id) end
	xmlSpecNodes[#xmlSpecNodes + 1] = ids
end
local xmlItemNames = {}
for id, body in xmlText:gmatch('<Item%s[^>]-id="(%d+)"[^>]*>(.-)</Item>') do
	local lines = {}
	for line in body:gmatch("[^\r\n]+") do
		line = line:match("^%s*(.-)%s*$")
		if line ~= "" then lines[#lines + 1] = line end
	end
	xmlItemNames[tonumber(id)] = lines[2] or ("item " .. id)
end

local currentPassives = {}
for _, node in pairs(launch.main:LoadTree(latestTreeVersion).nodes) do
	if node.stringId then currentPassives[node.stringId] = true end
end

--------------------------------------------------------------------- stages
local function title(set) local t = set and set.title return (t and t ~= "") and t or "Default" end
local function trim(s) return (s:gsub("^%s+", ""):gsub("%s+$", "")) end
local function linkIds(t)
	local out, inner = {}, t:match("{([%w,]+)}")
	if inner then for id in inner:gmatch("[^,]+") do out[#out + 1] = id end end
	return out
end
local function plain(t) t = trim((t:gsub("{[%w,]+}", ""))) return t ~= "" and t or "Default" end

local usedSets = { gear = {}, skill = {} }
-- Same rules as Path of Building's loadouts ({link} ids, then equal titles), but
-- a stage without its own set falls back to the active one instead of vanishing.
local function findSet(kind, order, sets, active, stageTitle, link, notes)
	local found
	if #order == 1 then
		found = order[1]
	else
		for _, id in ipairs(order) do
			for _, l in ipairs(linkIds(title(sets[id]))) do if link and l == link then found = found or id end end
		end
		for _, id in ipairs(order) do
			if not found and plain(title(sets[id])):lower() == plain(stageTitle):lower() then found = id end
		end
		if not found then
			found = active
			if #treeTab.specList == 1 then
				notes[#notes + 1] = s_format("Uses the \"%s\" %s set.", plain(title(sets[active])), kind)
			else
				notes[#notes + 1] = s_format("No %s set is named after this stage, so it uses \"%s\".", kind, plain(title(sets[active])))
			end
		end
	end
	usedSets[kind][found] = true
	return found
end

local activeItemSet, activeSkillSet = itemsTab.activeItemSetId, skillsTab.activeSkillSetId
local plans = {}
for i, spec in ipairs(treeTab.specList) do
	local t = title(spec)
	local links = linkIds(t)
	if #links == 0 then links = { false } end
	for _, link in ipairs(links) do
		local notes = array()
		local plan = { spec = i, name = plain(t), notes = notes, active = i == treeTab.activeSpec }
		plan.items = findSet("gear", itemsTab.itemSetOrderList, itemsTab.itemSets, activeItemSet, t, link, notes)
		plan.skills = findSet("skill", skillsTab.skillSetOrderList, skillsTab.skillSets, activeSkillSet, t, link, notes)
		if #links > 1 then
			-- One tree shared by several stages: name each after its own gear or skill set.
			local own = plain(title(itemsTab.itemSets[plan.items]))
			if own == plan.name or own == "Default" then own = plain(title(skillsTab.skillSets[plan.skills])) end
			plan.name = own ~= plan.name and own ~= "Default" and own or (plan.name .. " " .. link)
		end
		plans[#plans + 1] = plan
	end
end
local seenNames = {}
for _, plan in ipairs(plans) do
	local base, n = plan.name, 1
	while seenNames[plan.name:lower()] do n = n + 1 plan.name = base .. " " .. n end
	seenNames[plan.name:lower()] = true
end

------------------------------------------------------------------- passives
local function modText(item)
	local out = {}
	for _, list in ipairs { item.enchantModLines, item.runeModLines, item.implicitModLines, item.explicitModLines } do
		for _, modLine in ipairs(list) do
			local count = modLine.line and modLine.line ~= "" and item:GetModLineVariantCount(modLine) or 0
			local text = count > 0 and itemLib.formatModLine(modLine, nil, true)
			if text then for _ = 1, count do out[#out + 1] = clean(text) end end
		end
	end
	return table.concat(out, "; ")
end
local function jewelText(item)
	local name = item.title and item.baseName and (item.title .. " (" .. item.baseName .. ")") or item.name
	return clean(name) .. ": " .. modText(item)
end

local function passives(plan, spec, exported, leftOut)
	local byString, dist, queue = {}, {}, {}
	for id, node in pairs(spec.allocNodes) do
		if node.stringId then byString[node.stringId] = node end
		if node.type == "ClassStart" or node.type == "AscendClassStart" then
			dist[id] = 0
			queue[#queue + 1] = node
		end
	end
	local head = 1
	while head <= #queue do
		local node = queue[head]
		head = head + 1
		for _, other in ipairs(node.linked or {}) do
			if spec.allocNodes[other.id] and not dist[other.id] then
				dist[other.id] = dist[node.id] + 1
				queue[#queue + 1] = other
			end
		end
	end
	local main, ascendancy = {}, {}
	for _, p in ipairs(exported) do
		local node = byString[p.id]
		if not currentPassives[p.id] then
			leftOut[#leftOut + 1] = "Passive: " .. clean(node.dn) .. " (no longer in the current tree)"
		else
			local list = node.ascendancyName and ascendancy or main
			list[#list + 1] = { node = node, out = p, d = dist[node.id] or math.huge }
		end
	end
	local function order(a, b)
		if a.d ~= b.d then return a.d < b.d end
		return a.node.id < b.node.id
	end
	table.sort(main, order)
	table.sort(ascendancy, order)

	local out, names, points, setPoints, ascPoints = array(), array(), 0, {}, 0
	local overrides = spec.hashOverrides or {}
	for _, e in ipairs(main) do
		local node, set, text = e.node, e.out.weapon_set or 0
		if node.type == "ClassStart" then
			text = "Class start."
		elseif set > 0 then
			setPoints[set] = (setPoints[set] or 0) + 1
			text = s_format("Weapon set %d, point %d.", set, setPoints[set])
		else
			points = points + 1
			text = s_format("Point %d.", points)
		end
		local override = overrides[node.id]
		if node.isAttribute and override then text = text .. " Pick " .. clean(override.dn or override.name) .. "." end
		if node.type == "Keystone" or node.type == "Notable" then text = text .. " " .. clean(node.dn) .. "." end
		local jewelId = spec.jewels and spec.jewels[node.id]
		if jewelId and jewelId ~= 0 then
			local jewel = itemsTab.items[jewelId]
			if jewel then
				text = text .. " Jewel socket. " .. jewelText(jewel)
			else
				leftOut[#leftOut + 1] = "Jewel: " .. clean(xmlItemNames[jewelId] or jewelId)
			end
		end
		if e.d == math.huge then text = text .. " Not connected to your other passives." end
		-- Newer Path of Building versions add "Allocate Strength", which "Pick" above already says.
		local extra = e.out.additional_text
		if extra and not (node.isAttribute and override and extra == "Allocate " .. tostring(override.dn)) then
			text = text .. " " .. clean(extra)
		end
		out[#out + 1] = { id = e.out.id, weapon_set = set, additional_text = text }
		names[#names + 1] = clean(node.isAttribute and override and (override.dn or override.name) or node.dn)
	end
	for _, e in ipairs(ascendancy) do
		if e.node.type ~= "AscendClassStart" then
			ascPoints = ascPoints + 1
			local text = s_format("Ascendancy point %d. %s.", ascPoints, clean(e.node.dn))
			if e.out.additional_text then text = text .. " " .. clean(e.out.additional_text) end
			out[#out + 1] = { id = e.out.id, additional_text = text }
			names[#names + 1] = clean(e.node.dn)
		end
	end
	for _, id in ipairs(xmlSpecNodes[plan.spec] or {}) do
		if not spec.allocNodes[id] and id < 65536 then
			leftOut[#leftOut + 1] = "Passive: number " .. id .. " (not recognised)"
		end
	end
	return out, names, points, setPoints, ascPoints
end

--------------------------------------------------------------------- skills
local function gemText(gem, isSupport)
	if gem.note and gem.note ~= "" then return clean(gem.note) end
	local level, quality = tonumber(gem.level) or 0, tonumber(gem.quality) or 0
	if level <= 0 or isSupport and level == 1 and quality == 0 then return nil end
	return "Level " .. level .. (quality > 0 and (", " .. quality .. "% Quality") or "")
end
local function gemName(gem)
	return clean(gem.gemData and gem.gemData.name or gem.nameSpec)
end

local function skills(leftOut)
	local entries = {}
	for _, group in ipairs(skillsTab.socketGroupList) do
		if group.enabled then
			local actives, supports = {}, {}
			for _, gem in ipairs(group.gemList) do
				if gem.enabled then
					local id = gem.gemData and gem.gemData.gameId
					if not id then
						if gem.nameSpec and gem.nameSpec ~= "" then leftOut[#leftOut + 1] = "Gem: " .. gemName(gem) .. " (not recognised)" end
					elseif gem.gemData.grantedEffect.support then
						local text = gemText(gem, true)
						supports[#supports + 1] = text and { id = id, additional_text = text } or id
					else
						actives[#actives + 1] = gem
					end
				end
			end
			if group.source == "Default Attack" and #supports == 0 then actives = {} end
			if #actives == 0 and #supports > 0 then leftOut[#leftOut + 1] = s_format("%d support gem(s) in a group with no skill", #supports) end
			for i, gem in ipairs(actives) do
				local text = gemText(gem, false)
				local function add(s) text = text and (text .. ". " .. s) or s end
				if group.sourceItem then add("Granted by " .. clean(group.sourceItem.title or group.sourceItem.name)) end
				if i > 1 then add("Socketed with " .. gemName(actives[1])) end
				local entry = { id = gem.gemData.gameId, additional_text = text }
				if i == 1 and #supports > 0 then entry.support_skills = array(supports) end
				entries[#entries + 1] = { out = entry, name = gemName(gem), bare = i == 1 and #supports == 0, granted = group.sourceItem ~= nil }
			end
		end
	end
	-- A skill can be listed again by the item or weapon that grants it, sometimes
	-- as a weapon-specific variant with the same name. Keep the copy with supports;
	-- for equal copies, keep the first.
	local out = array()
	for i, e in ipairs(entries) do
		local drop = false
		for j, other in ipairs(entries) do
			if i ~= j and not other.dropped and other.name == e.name then
				if e.bare and (not other.bare or j < i) or e.granted and other.granted and j < i then drop = true end
			end
		end
		e.dropped = drop
		if not drop then out[#out + 1] = e.out end
	end
	return out
end

----------------------------------------------------------------------- gear
local slotOrder = { "Weapon1", "Offhand1", "Weapon2", "Offhand2", "Weapon3", "Offhand3", "Helm1", "BodyArmour1", "Gloves1", "Boots1", "Amulet1", "Ring1", "Ring2", "Ring3", "Belt1", "Trinket1", "Flask1" }
local slotRank = {}
for i, id in ipairs(slotOrder) do slotRank[id] = i end

local function gear(itemSet, exported, leftOut)
	local map = data.buildFileInventorySlotMap
	local byPlace = {}
	for _, e in ipairs(exported) do byPlace[e.inventory_id .. ":" .. e.slot_x] = e end
	for slotName, slot in pairs(itemSet) do
		local id = type(slot) == "table" and slot.selItemId
		if type(slotName) == "string" and id and id ~= 0 then
			local item = itemsTab.items[id]
			local parent = slotName:match("^(.-) Jewel Socket %d+$")
			if not item or not item.base then
				leftOut[#leftOut + 1] = s_format("%s: %s (not recognised)", slotName, clean(item and item.name or xmlItemNames[id] or id))
			elseif parent then
				local place = map[parent] and byPlace[map[parent].id .. ":" .. map[parent].slot_x]
				if place then
					place.socketed = place.socketed or {}
					table.insert(place.socketed, { slotName, jewelText(item) })
				else
					leftOut[#leftOut + 1] = slotName .. ": " .. clean(item.name)
				end
			elseif not map[slotName] and not slotName:match("^Jewel %d+$") then
				leftOut[#leftOut + 1] = s_format("%s: %s (the planner has no such slot)", slotName, clean(item.name))
			end
		end
	end
	local out = array()
	for _, e in ipairs(exported) do
		if e.socketed then
			table.sort(e.socketed, function(a, b) return a[1] < b[1] end)
			for _, s in ipairs(e.socketed) do e.additional_text = e.additional_text .. "\n\nSocketed: " .. s[2] end
			e.socketed = nil
		end
		out[#out + 1] = e
	end
	table.sort(out, function(a, b)
		local ra, rb = slotRank[a.inventory_id] or 99, slotRank[b.inventory_id] or 99
		if ra ~= rb then return ra < rb end
		return (a.slot_x or 0) < (b.slot_x or 0)
	end)
	return out
end

-------------------------------------------------------------------- catalog
-- What the app's editor can pick from: gems, gear slots and items.
local slotLabels = { ["Weapon 1"] = "Weapon", ["Weapon 2"] = "Offhand", ["Weapon 1 Swap"] = "Weapon, second set", ["Weapon 2 Swap"] = "Offhand, second set",
	["Weapon 1 Set 3"] = "Weapon, third set", ["Weapon 2 Set 3"] = "Offhand, third set", ["Flask 1"] = "Life flask", ["Flask 2"] = "Mana flask" }

local function slotAccepts(slotName)
	if slotName:match("^Weapon 1") then return array { "weapon", "either" } end
	if slotName:match("^Weapon 2") then return array { "offhand", "either" } end
	if slotLabels[slotName] then return array { slotLabels[slotName] } end
	return array { (slotName:gsub(" %d+$", "")) }
end
local function itemPlace(base, baseName)
	if base.type == "Shield" or base.type == "Quiver" or base.type == "Focus" then return "offhand" end
	if base.type == "Flask" then return baseName:match("Mana Flask") and "Mana flask" or "Life flask" end
	if base.weapon or base.type == "Wand" or base.type == "Sceptre" or base.type == "Staff" then
		return (base.type:match("^One Hand") or base.type == "Wand" or base.type == "Sceptre" or base.type == "Dagger" or base.type == "Claw") and "either" or "weapon"
	end
	return base.type
end

local function catalog()
	local gems, best = array(), {}
	for gameId, variants in pairs(data.gemsByGameId) do
		local _, gem = next(variants)
		local support = gem.grantedEffect and gem.grantedEffect.support and true or false
		local out = { id = gameId, name = clean(gem.name), support = support }
		-- Copies that items and monsters grant are named, but not offered.
		out.hidden = gameId:match("SkillGemUnique") ~= nil or gameId:match("PlayerDefault") ~= nil
		gems[#gems + 1] = out
		local key = tostring(support) .. out.name
		local other = best[key]
		if not out.hidden then
			if other and (#other.id < #gameId or #other.id == #gameId and other.id < gameId) then
				out.hidden = true
			else
				if other then other.hidden = true end
				best[key] = out
			end
		end
	end
	table.sort(gems, function(a, b) if a.name ~= b.name then return a.name < b.name end return a.id < b.id end)

	local places, slots, items = {}, array(), array()
	for slotName, slot in pairs(data.buildFileInventorySlotMap) do
		local accepts = slotAccepts(slotName)
		for _, place in ipairs(accepts) do places[place] = true end
		slots[#slots + 1] = { id = slot.id, x = slot.slot_x, name = slotLabels[slotName] or slotName, accepts = accepts }
	end
	table.sort(slots, function(a, b)
		local ra, rb = slotRank[a.id] or 99, slotRank[b.id] or 99
		if ra ~= rb then return ra < rb end
		return a.x < b.x
	end)
	for baseName, base in pairs(data.itemBases) do
		local place = itemPlace(base, baseName)
		if places[place] and not base.hidden then items[#items + 1] = { name = clean(baseName), place = place, mods = array() } end
	end
	for _, list in pairs(data.uniques) do
		for _, raw in pairs(list) do
			local ok, item = pcall(function() return new("Item"):Item(raw, "UNIQUE", true) end)
			local place = ok and item.base and item.title and itemPlace(item.base, item.baseName)
			if place and places[place] then
				local mods = array()
				for _, lines in ipairs { item.enchantModLines, item.runeModLines, item.implicitModLines, item.explicitModLines } do
					for _, modLine in ipairs(lines) do
						if modLine.line and modLine.line ~= "" and item:GetModLineVariantCount(modLine) > 0 then mods[#mods + 1] = clean(modLine.line) end
					end
				end
				items[#items + 1] = { name = clean(item.title), base = clean(item.baseName), place = place, mods = mods }
			end
		end
	end
	table.sort(items, function(a, b)
		if a.name ~= b.name then return a.name < b.name end
		return (a.base or "") < (b.base or "")
	end)
	return { gems = gems, slots = slots, items = items }
end

----------------------------------------------------------------------- main
local stages = array()
for _, plan in ipairs(plans) do
	treeTab:SetActiveSpec(plan.spec, true)
	itemsTab:SetActiveItemSet(plan.items, true)
	skillsTab:SetActiveSkillSet(plan.skills, true)
	build.buildFlag = true
	runCallback("OnFrame")
	if promptError() then error("Path of Building failed on \"" .. plan.name .. "\": " .. promptError()) end
	local spec = treeTab.specList[plan.spec]
	local leftOut = array()
	local root = Export.BuildTable(build, { name = plan.name }, { specIndex = plan.spec, skillSetId = plan.skills, itemSetId = plan.items })
	local names, points, setPoints, ascPoints
	root.passives, names, points, setPoints, ascPoints = passives(plan, spec, root.passives, leftOut)
	root.skills = skills(leftOut)
	root.inventory_slots = gear(itemsTab.itemSets[plan.items], root.inventory_slots, leftOut)
	if spec.treeVersion ~= latestTreeVersion then
		plan.notes[#plan.notes + 1] = s_format("Made for the %s passive tree. The game now uses %s, so parts of the path may have changed.",
			(spec.treeVersion:gsub("_", ".")), (latestTreeVersion:gsub("_", ".")))
	end
	table.sort(leftOut)
	local ascName = spec.curAscendClassName
	stages[#stages + 1] = {
		name = plan.name, active = plan.active, build = root, passive_names = names, left_out = leftOut, notes = plan.notes,
		class = clean(spec.curClassName), ascendancy = ascName ~= "None" and clean(ascName) or nil,
		points = points, weapon_set_points = math.max(setPoints[1] or 0, setPoints[2] or 0), ascendancy_points = ascPoints,
	}
end

local unused = array()
for _, id in ipairs(itemsTab.itemSetOrderList) do
	if not usedSets.gear[id] then unused[#unused + 1] = "Gear set \"" .. plain(title(itemsTab.itemSets[id])) .. "\" doesn't belong to any passive tree" end
end
for _, id in ipairs(skillsTab.skillSetOrderList) do
	if not usedSets.skill[id] then unused[#unused + 1] = "Skill set \"" .. plain(title(skillsTab.skillSets[id])) .. "\" doesn't belong to any passive tree" end
end
finish({ level = build.characterLevel, stages = stages, unused = unused, catalog = catalog() })
