package world

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentFordRebuy(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		r := e.aiActor.resident
		p := w.aiActors.scripts[fordBrachios]
		for _, plan := range residentActivities {
			e.setEventDone(plan.Event)
		}
		if p == nil {
			t.Fatal("missing Ford hunt")
		}
		e.char.Level, e.char.Luck = 61, 1
		target, _ := arrivalFor(p)
		for sprite := 100000; sprite < 100100; sprite++ {
			e.char.Sprite = sprite
			if w.residentFirstMountRoute(e, target) {
				break
			}
		}
		pet := w.petAt(e, e.pets.Battle)
		for i := range pet.Skills {
			pet.Skills[i] = -1
		}
		ticket, price := w.residentScriptFeatherQuote(e, 5000)
		if ticket == nil || price != 7500 || !w.residentScriptReady(e, p) || w.captureStorageSlot(e, p) != 4 {
			t.Fatal("first trip unavailable")
		}
		before, spare := e.char.Gold, e.pets.Pets[4]
		e.pets.Pets[4] = nil
		area := w.game.Battle.AreaAt(target.floor, target.x, target.y)
		now := w.now()
		w.now = func() time.Time { return now }
		// Use the real decision and timeout paths with a fixed full-health
		// target. Do not rely on rare spawns to distinguish a miss from no sighting.
		hunt := func(level int, canTry bool, attempts int) {
			w.startResidentScript(e, p)
			run := r.script
			run.arrival = &arrivalJob{firstMount: true, arrivalTarget: target}
			run.patrolEncounter, run.catch, run.huntBattles = area, true, 96
			if level == 1 {
				run.huntSightings = 1
			}
			b := battle.New(w.rnd)
			player := w.playerFighter(e, 0)
			baby := &battle.Fighter{Slot: battle.EnemySlot(0), Name: target.pet, Level: level, HP: 53, MaxHP: 53, Seed: &battle.PetSeed{Capture: true}}
			b.Add(player)
			b.Add(baby)
			ft := &fight{b: b, pet: -1, room: &battleRoom{b: b, members: []*entity{e}, practiceArea: area}}
			e.fight = ft
			if !w.commandArrivalCapture(e, run, player) || ft.cmd == nil || ft.cmd.Kind != battle.Escape || (level == 1 && run.arrival.fordMiss == nil) {
				t.Fatalf("unexpected choice, rate=%f", battle.CaptureRate(player, baby))
			}
			if canTry {
				// A later command can lose its target before execution.
				ft.cmd = nil
				baby.HP = 1
				if !w.commandArrivalCapture(e, run, player) || ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.CaptureOnly != baby {
					t.Fatal("expected capture")
				}
			}
			e.fight = nil
			run.huntAttempts = attempts
			w.stepArrival(e, run)
			now = now.Add(time.Hour)
		}
		hunt(2, false, 0)
		if r.fordMiss != nil {
			t.Fatal("no Lv.1 sighting")
		}
		hunt(1, true, 0)
		if r.fordMiss != nil {
			t.Fatal("available capture was ignored")
		}
		hunt(1, false, 1)
		if r.fordMiss != nil {
			t.Fatal("executed capture was ignored")
		}
		hunt(1, false, 0)
		if r.fordMiss == nil || !w.holdFordMountFare(e, p) || w.residentScriptReady(e, p) || w.runResidentScoredAction(e, residentBid{Goal: "script", Script: p.ID}) || r.script != nil || e.char.Gold != before {
			t.Fatal("repeated paid trip")
		}
		if w.holdFordMountFare(e, w.aiActors.scripts[fordMountLegs[0].id]) || w.holdFordMountFare(e, w.aiActors.scripts[fordMountFlight]) {
			t.Fatal("blocked another objective")
		}
		e.pets.Pets[4] = spare
		if w.captureStorageSlot(e, p) >= 0 || w.beginCaptureStorage(e, p) || r.captureStorage != nil || e.char.Gold != before {
			t.Fatal("paid for storage before a blocked retry")
		}
		e.inv[data.EquipSlots] = w.newItem(ticket)
		if !w.residentScriptReady(e, p) || w.captureStorageSlot(e, p) != 4 {
			t.Fatal("held ticket blocked")
		}
		e.inv[data.EquipSlots] = nil
		e.pets.Pets[4] = nil
		shop := w.residentFeatherOffer(e, fishingVillage, "feather:5000", before).shop
		old := shop.npc
		free := *old
		free.Source, free.Arg = "", fmt.Sprintf("ItemList:%d|buy_rate:0", ticket.ID)
		shop.npc = &free
		if def, cost := w.residentScriptFeatherQuote(e, 5000); def == nil || cost != 0 || !w.residentScriptReady(e, p) {
			t.Fatal("free offer blocked")
		}
		shop.npc = old
		e.char.Level = 100
		if !w.residentScriptReady(e, p) {
			t.Fatal("higher capture rate blocked")
		}
		e.char.Level = 61
		for _, skill := range w.game.Battle.Skills {
			if skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 {
				pet.Skills[0] = skill.ID
				break
			}
		}
		if !w.residentScriptReady(e, p) {
			t.Fatal("usable mercy blocked")
		}
		pet.VariableAI = -10000
		if !w.holdFordMountFare(e, p) {
			t.Fatal("unreliable mercy authorized spending")
		}
		pet.VariableAI, pet.Skills[0] = 10000, -1
		saved := now
		now = r.fordMiss.until
		if !w.residentScriptReady(e, p) {
			t.Fatal("expired evidence blocked")
		}
		now = saved
		if !w.holdFordMountFare(e, p) {
			t.Fatal("preview consumed evidence")
		}
		// The trip may have been accepted with a held ticket that is
		// no longer in the bag at the actual merchant.
		e.inv[data.EquipSlots] = w.newItem(ticket)
		w.startResidentScript(e, p)
		e.inv[data.EquipSlots] = nil
		e.x, e.y = shop.x+1, shop.y
		args := []string{"feather:5000", "1", fmt.Sprint(shop.x), fmt.Sprint(shop.y)}
		if w.residentScriptShop(e, "buyitem", args) || e.char.Gold != before {
			t.Fatal("bought a replacement ticket at checkout")
		}
		w.finishResidentScript(e, "test", false)
		if msg := w.assignResidentScript(e, p.ID); r.script == nil || r.script.script != p {
			t.Fatalf("manual assignment blocked: %s", msg)
		}
		if !w.residentScriptShop(e, "buyitem", args) || e.char.Gold != before-price || w.countItem(e, ticket.ID) != 1 {
			t.Fatal("manual purchase blocked")
		}
	})
}

// The generated Ford script always has one entry. A replacement catalog
// can define the same ID with no entries and start at the current position.
func TestResidentFordAssignedWithoutEntry(t *testing.T) {
	testCaptureStorageAt(t, arrivalTarget{floor: fishingVillage, x: 64, y: 58}, func(t *testing.T, w *World, e *entity, _ *activities.Script) {
		r := e.aiActor.resident
		generated := w.aiActors.scripts[fordBrachios]
		if generated == nil || len(generated.Entries) != 1 {
			t.Fatal("expected the generated route")
		}
		p := *generated
		p.Entries = nil
		raw, err := json.Marshal(map[string]any{"version": 1, "programs": []activities.Script{p}})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(t.TempDir(), "current-position.json")
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = w.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		e.pets.Pets[4] = nil
		pet := w.petAt(e, e.pets.Battle)
		for i := range pet.Skills {
			pet.Skills[i] = -1
		}
		r.fordMiss = &fordCaptureMiss{hp: 200, until: w.now().Add(time.Hour)}
		if !w.fordCaptureBlocked(e) {
			t.Fatal("expected a paid retry hold")
		}
		if msg := w.assignResidentScript(e, p.ID); r.script == nil || len(r.script.script.Entries) != 0 || !r.script.fordAssigned {
			t.Fatalf("manual assignment missing: %s", msg)
		}
		shop := w.residentFeatherOffer(e, fishingVillage, "feather:5000", e.char.Gold).shop
		if shop == nil {
			t.Fatal("missing feather merchant")
		}
		e.x, e.y = shop.x+1, shop.y
		before := e.char.Gold
		if !w.residentScriptShop(e, "buyitem", []string{"feather:5000", "1", fmt.Sprint(shop.x), fmt.Sprint(shop.y)}) || e.char.Gold != before-7500 {
			t.Fatal("manual purchase blocked")
		}
		run := r.script
		run.arrival = &arrivalJob{firstMount: true}
		baby := &battle.Fighter{Level: 1, HP: 53, MaxHP: 53, Seed: &battle.PetSeed{Capture: true}}
		old := r.fordMiss
		run.noteFordCapture(e, baby, false)
		run.noteFordCapture(e, baby, true)
		if run.arrival.fordMiss != nil || run.arrival.fordCanTry || r.fordMiss != old {
			t.Fatal("manual run changed autonomous evidence")
		}
	})
}
