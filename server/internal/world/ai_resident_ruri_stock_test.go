package world

import (
	"os"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestFixedResidentRuriStock(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.adaptiveTraining = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		p.resident.circuit, p.resident.doorOffset = w.fishingResidentCircuit(), 0
		e := w.placeAIActor(p, 2000, 95, 82)
		e.char.Level, e.char.Trans, e.char.Gold = 103, 2, 99600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if pet := w.petAt(e, e.pets.Battle); pet != nil {
			pet.Level, pet.VariableAI = 100, 10000
			pet.HP = w.petMaxHP(pet)
		}
		e.setEventDone(4)
		e.setEventDone(40)
		ticket := w.newItem(w.playerFeatherOfferAt(e, 2000, 3400).good.def)
		if !poolable(w.itemDef(ticket)) {
			t.Error("not poolable")
			return
		}
		other := w.newItem(w.playerFeatherOfferAt(e, 2000, 3300).good.def)
		unrelated := poolString([]*Item{other})
		e.char.Pool = unrelated
		if _, ok := w.planStockDeparture(e, nil, "ruri-cave"); ok {
			t.Error("wrong destination accepted")
		}
		e.char.Pool = poolString([]*Item{other, ticket})
		bag := *e.inv
		e.inv[data.EquipSlots] = ticket
		if _, ok := w.planStockDeparture(e, nil, "ruri-cave"); ok {
			t.Error("ticket already held")
		}
		*e.inv = bag
		stored := e.char.Pool
		p.resident.stockTrip = &residentStockTrip{ruriPool: unrelated, until: w.now().Add(time.Minute)}
		if !w.stepResidentStock(e) || p.resident.stockTrip != nil || e.char.Pool != stored || e.char.Gold != 99600 || !w.now().Before(p.resident.stockRetry) {
			t.Error("stale storage trip not cancelled")
		}
		p.resident.stockRetry = time.Time{}

		now := w.now()
		w.now = func() time.Time { return now }
		visited := false
		for range 600 {
			visited = visited || e.floor == 2009
			now = now.Add(time.Second)
			e.stepTokens = 2
			if e.eventNow(39) {
				break
			}
			if p.resident.script != nil {
				w.stepResidentScript(e)
			} else {
				w.stepAIResident(e)
			}
		}
		if !visited || !e.eventNow(39) || e.char.Gold != 99600 || e.char.Pool != unrelated {
			t.Log("stored", len(parsePool(e.char.Pool)))
			t.Errorf("Ruri acceptance after landing: floor=%d pos=(%d,%d) gold=%d goal=%s", e.floor, e.x, e.y, e.char.Gold, p.goal)
		}
	})
}
