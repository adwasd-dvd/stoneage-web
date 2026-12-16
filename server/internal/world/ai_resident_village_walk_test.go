package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestVillageWalkOfferAndHandoff(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingVillage, 65, 58)
		e.char.Level, e.char.MP, e.char.Gold = 42, 100, 15000
		p := &activities.Script{ID: "test-walk", Title: "步行到卡鲁他那", Floor: fishingVillage, Category: "交通", Code: [][]string{{"pause", "过桥"}, {"end"}}}
		check := &activities.EquippedItemCheck{Slots: "104-105", Operator: "LIKE", Name: "*太阳神*"}
		route := &activities.NativeRoute{Steps: []activities.NativeRouteStep{{Action: activities.RoutePause, SkipPauseIfEquipped: check}}, Destination: activities.RouteDestination{Floor: 4000, At: activities.Point{92, 64}}}
		d := residentTrainingDestination{program: p, script: route, floor: 4000, anchor: aiWaypoint{x: 92, y: 64}}
		w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
		w.aiActors.scriptStarts = make(map[int][]residentScriptEntry)
		w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{{program: p, anchor: activities.Point{65, 58}}}
		w.importedAssistRoutes = map[string]residentTrainingDestination{p.ID: d}
		offer := func() bool { best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); return best == p }
		e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
		if verifiedVillageWalk(p, route) || offer() {
			t.Error("unverified transport offered")
		}
		d.verifiedWalk = true
		w.importedAssistRoutes[p.ID] = d
		// An unaccepted quest can still have a useful first step in town.
		// For the no-objective control mark all local quest lines complete.
		done := e.char.EndEvents
		for _, plan := range residentActivities {
			e.setEventDone(plan.Event)
		}
		if offer() {
			t.Error("no follow-up quest")
		}
		e.char.EndEvents = done
		e.setEventNow(6)
		r := profile.resident
		r.nextPetQuest = w.now().Add(time.Minute)
		if offer() {
			t.Error("quest cooldown")
		}
		r.nextPetQuest = time.Time{}
		w.aiActors.activityScripts = map[string]*activities.Script{"goaya": {ID: "shell-quest"}}
		r.scriptExperience = map[string]residentScriptExperience{"shell-quest": {Deaths: 1, Until: w.now().Add(time.Minute)}}
		if offer() {
			t.Error("death cooldown")
		}
		delete(r.scriptExperience, "shell-quest")
		delete(w.aiActors.activityScripts, "goaya")
		if !offer() {
			t.Error("expected a useful walk to the shell merchant")
			return
		}
		d.verifiedWalk = false
		w.importedAssistRoutes[p.ID] = d
		if offer() {
			t.Error("unverified walk chosen for an active quest")
		}
		d.verifiedWalk = true
		w.importedAssistRoutes[p.ID] = d
		e.inv[data.SlotDeco1] = nil
		if offer() || w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) {
			t.Error("missing equipment")
		}
		item := w.newItem(w.game.Items[18546])
		e.inv[data.EquipSlots] = item
		e.char.Level = max(e.char.Level, w.game.Items[item.ID].Level)
		if !offer() || e.inv[data.EquipSlots] != item || e.inv[data.SlotDeco1] != nil {
			t.Error("planning must leave the accessory in the bag")
			return
		}
		// A separate manual handoff or lack of equipment space must still block.
		route.Steps = append(route.Steps, activities.NativeRouteStep{Action: activities.RoutePause})
		if offer() {
			t.Error("manual handoff bypassed")
		}
		route.Steps = route.Steps[:1]
		e.inv[data.SlotDeco1], e.inv[data.SlotDeco2] = w.newItem(w.game.Items[20130]), w.newItem(w.game.Items[20130])
		if offer() {
			t.Error("would replace an accessory")
		}
		e.inv[data.SlotDeco1], e.inv[data.SlotDeco2] = nil, nil
		p.Code = [][]string{{"walkpos", "70", "58"}, {"end"}}
		if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) || r.script == nil || r.script.travelQuest != "goaya" || e.inv[data.SlotDeco1] != item || e.inv[data.EquipSlots] != nil {
			t.Error("selected walk did not equip the resident")
			return
		}
		w.saveAIActor(e)
		saved := parseInventory(profile.char.Items)
		if saved[data.EquipSlots] == nil || saved[data.EquipSlots].ID != item.ID || saved[data.SlotDeco1] != nil || e.inv[data.SlotDeco1] != item {
			t.Error("autosave changed or lost the normal loadout")
		}
		if !w.suspendResidentScript(e, "测试断点") || e.inv[data.EquipSlots] != item || e.inv[data.SlotDeco1] != nil {
			t.Error("failed to return item on suspension")
			return
		}
		if !w.resumeResidentScript(e) || r.script == nil || e.inv[data.SlotDeco1] != item {
			t.Error("did not re-equip on resume")
			return
		}
		// No explicit save here: the first durable write on resume comes
		// from ItemMoveLocked. It must contain the restored frame and bag.
		if !w.Flush(5 * time.Second) {
			t.Error("resume save did not drain")
			return
		}
		raw, err := w.db.GetKV(t.Context(), profile.key)
		var snapshot aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &snapshot) != nil || snapshot.ScriptCheckpoint == nil || snapshot.ScriptCheckpoint.Resident == nil || snapshot.ScriptCheckpoint.Resident.TravelQuest != "goaya" || snapshot.ScriptCheckpoint.Program != p.ID {
			t.Error("resume save lost the walk checkpoint or objective")
			return
		}
		saved = parseInventory(snapshot.Items)
		if saved[data.EquipSlots] == nil || saved[data.EquipSlots].ID != item.ID || saved[data.SlotDeco1] != nil {
			t.Error("resume save persisted the temporary loadout")
		}
		e = pauseByRoster(w, e)
		if e == nil || e.inv[data.SlotDeco1] != nil || e.inv[data.EquipSlots] == nil || e.inv[data.EquipSlots].ID != item.ID {
			t.Error("roster return lost bag loadout")
			return
		}
		item = e.inv[data.EquipSlots]
		if !w.resumeResidentScript(e) || r.script == nil || r.script.travelQuest != "goaya" || e.inv[data.SlotDeco1] != item {
			t.Error("roster checkpoint lost objective or item")
			return
		}
		w.placeOnFloor(e, 4000, 91, 64, 0)
		if w.transportArrived(e, p) {
			t.Error("wrong endpoint")
		}
		w.placeOnFloor(e, 4000, 92, 64, 0)
		if !w.transportArrived(e, p) {
			t.Error("expected arrival")
		}
		r.nextPetQuest = w.now().Add(time.Minute)
		w.finishResidentScript(e, "抵达", true)
		if e.inv[data.EquipSlots] != item || e.inv[data.SlotDeco1] != nil {
			t.Error("accessory not returned")
		}
		if residentSelectedBid(r.intent).Quest == "goaya" {
			t.Error("handed off during cooldown")
		}
		r.nextPetQuest = time.Time{}
		w.startResidentScript(e, p)
		r.script.travelQuest = "goaya"
		w.finishResidentScript(e, "抵达", true)
		if bid := residentSelectedBid(profile.resident.intent); bid.Goal != "quest" || bid.Quest != "goaya" {
			t.Errorf("lost follow-up: %+v", bid)
		}
		if !w.stepResidentSelectedSkill(e) {
			t.Error("regular dispatch rejected quest")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world recovered panic during village walk")
	}
}

func TestVillageWalkAccessoryReturn(t *testing.T) {
	item, other := &Item{ID: 18546}, &Item{ID: 18546}
	gear := walkAccessory{item, data.EquipSlots, data.SlotDeco1}
	inv := &inventory{}
	inv[gear.to] = other
	if gear.returnToBag(inv) || inv[gear.to] != other {
		t.Fatal("moved another instance")
	}
	inv[gear.to] = item
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		inv[i] = &Item{ID: 1402}
	}
	if gear.returnToBag(inv) || inv[gear.to] != item {
		t.Fatal("full bag lost accessory")
	}
	inv[data.ItemSlots-1] = nil
	if !gear.returnToBag(inv) || inv[gear.to] != nil || inv[data.ItemSlots-1] != item || inv[gear.from].ID != 1402 {
		t.Fatal("expected alternate free bag slot")
	}
}

func TestResidentWalkGearTrade(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingClinic, 7, 10)
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingClinic, 8, 10)
		r := e.aiActor.resident
		g := walkAccessory{item: &Item{ID: 18546, Dur: 27}, from: data.EquipSlots, to: data.SlotDeco1}
		e.inv = &inventory{}
		e.inv[g.to] = g.item
		for _, phase := range []string{"start", "shared", "script"} {
			switch phase {
			case "start":
				r.startingTransfer = &residentTransfer{gear: g}
			case "shared":
				r.sharedAssist = &residentSharedAssist{walkGear: g}
			case "script":
				r.script = &residentScriptRun{walkGear: g}
			}
			if aiTradePartners(peer, e) || aiTradePartners(e, peer) || aiTradePartners(&entity{}, e) {
				t.Errorf("trade invited during %s", phase)
			}
			for _, pair := range [][2]*entity{{e, peer}, {peer, e}} {
				a, b := pair[0], pair[1]
				tx := &trade{sides: [2]*tradeSide{{e: a}, {e: b}}, aiGear: true}
				if w.tradeSwap(tx) {
					t.Errorf("settled during %s", phase)
				}
			}
			r.startingTransfer, r.sharedAssist, r.script = nil, nil, nil
		}
		r.sharedAssist = &residentSharedAssist{walkGear: g}
		if err := w.renameResident(peer, e, "旅人甲"); err != nil {
			t.Error(err)
			return
		}
		raw, err := db.GetKV(t.Context(), e.aiActor.key)
		var saved aiActorSave
		want := inventory{}
		want[g.from] = g.item
		if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.Items != want.String() || saved.Name != "旅人甲·AI" {
			t.Error("rename saved the temporary outfit")
		}
		peer.char.Gold = 100
		e.char.Gold = 10
		e.inv[g.from+1] = &Item{ID: 18546}
		e.stall = &vendorStall{entries: []vendorEntry{{slot: g.from + 1, price: 20, itemID: 18546, pile: 1}}, who: peer}
		peer.buying = e
		w.vendorBuy(peer, []int{0})
		if peer.char.Gold != 100 || e.char.Gold != 10 || e.stall.entries[0].sold || e.inv[g.to] != g.item {
			t.Error("sale changed active walk")
		}
		peer.buying, e.stall = nil, nil
		if !g.returnToBag(e.inv) || e.inv[g.from] != g.item {
			t.Error("lost borrowed item")
		}
		r.sharedAssist.walkGear = walkAccessory{}
		if !aiTradePartners(peer, e) {
			t.Error("blocked trade after accessory return")
		}
		r.sharedAssist = nil
	})
}
