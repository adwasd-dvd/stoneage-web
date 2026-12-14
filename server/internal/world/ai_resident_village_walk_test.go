package world

import (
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
		w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{{program: p, anchor: activities.Point{65, 58}}}
		w.importedAssistRoutes = map[string]residentTrainingDestination{p.ID: d}
		offer := func() bool { best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); return best == p }
		e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
		if verifiedVillageWalk(p, route) || offer() {
			t.Error("unverified transport offered")
		}
		d.verifiedWalk = true
		w.importedAssistRoutes[p.ID] = d
		if offer() {
			t.Error("no follow-up quest")
		}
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
		e.inv[data.SlotDeco1] = w.newItem(w.game.Items[18546])
		w.startResidentScript(e, p)
		profile.resident.script.travelQuest = "goaya"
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
}
