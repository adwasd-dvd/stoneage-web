package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentBagBufferResumesSelectedScript(t *testing.T) {
	for _, tc := range []string{"resume", "expired", "changed", "reranked", "new-payment", "resume-pending", "medical", "takeover", "held", "funded", "enough"} {
		t.Run(tc, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Gold = 500
				fillDispositionBag(e, 15)
				first := data.EquipSlots
				e.inv[first] = &Item{ID: 1572, Pile: 4}
				e.inv[first+1] = &Item{ID: 1572, Pile: 4}
				battle := e.pets.Battle
				pet := e.pets.Pets[battle]
				program.Floor = e.floor
				program.Code = [][]string{{"delay", "500"}, {"end"}}
				program.Contract = &activities.ScriptContract{Requires: activities.ContractRequires{FreeBag: 16}}
				w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: program, anchor: activities.Point{e.x, e.y}, trial: true}}}
				bid := residentBid{Goal: "script", Script: program.ID}
				r.intent = residentIntent{Goal: "script", Until: now.Add(10 * time.Minute), Ranking: &[13]residentBid{bid}}
				original := r.intent
				switch tc {
				case "funded":
					r.intent.Ranking[0].fundedDispatch = &residentWorkResume{}
				case "enough":
					e.inv[first+2] = nil
				case "held":
					r.scriptCheckpoint = &scriptCheckpoint{}
				}
				started := w.stepResidentBagBuffer(e)
				if tc == "held" || tc == "funded" || tc == "enough" {
					if started || r.bagBuffer != nil || e.char.Gold != 500 {
						t.Error("detoured with a prior commitment or no need")
					}
					return
				}
				if !started || r.bagBuffer == nil {
					t.Error("missing detour")
					return
				}
				switch tc {
				case "expired":
					*now = original.Until
				case "reranked":
					r.intent.Ranking[0].Script = "different-script"
				case "new-payment":
					r.intent.Ranking[0].fundedDispatch = &residentWorkResume{}
				case "resume-pending":
					w.ensureResidentWorkLedger(e).Resume = &residentWorkResume{Deadline: now.Add(2 * time.Minute)}
				case "changed":
					r.intent = residentIntent{Goal: "rest"}
				case "medical":
					e.char.HP = 1
				case "takeover":
					e.assistTask = &playerAssistTask{}
				}
				for n := 0; n < 300 && r.bagBuffer != nil; n++ {
					*now = now.Add(500 * time.Millisecond)
					w.stepResidentBagBuffer(e)
				}
				if r.bagBuffer != nil || e.pets.Battle != battle || e.pets.Pets[battle] != pet {
					t.Error("detour stuck or changed combat pet")
				}
				if tc != "resume" {
					if e.char.Gold != 500 || w.countItem(e, 1572) != 8 || r.script != nil || r.sharedAssist != nil {
						t.Error("invalidated contract was executed")
					}
					return
				}
				for n := 0; n < 100 && r.script == nil && r.sharedAssist == nil; n++ {
					*now = now.Add(time.Second)
					w.stepAIResident(e)
				}
				if w.freeBagSlots(e) != 16 || w.countItem(e, 1572) != 4 || e.char.Gold != 600 || r.script == nil || r.script.script != program || r.script.waitPC != 0 || w.aiActors.activeScriptTrials != 1 {
					t.Errorf("expected single sale and original script, free=%d count=%d gold=%d script=%t shared=%t trials=%d floor=%d", w.freeBagSlots(e), w.countItem(e, 1572), e.char.Gold, r.script != nil, r.sharedAssist != nil, w.aiActors.activeScriptTrials, e.floor)
					if r.sharedAssist != nil {
						t.Errorf("unexpected action %s", r.sharedAssist.id)
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestResidentBagBufferBothCounters(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets = petBufferRoster(w, e)
		original := e.pets.Pets
		fillDispositionBag(e, 15)
		for i := range 2 {
			e.inv[data.EquipSlots+i] = &Item{ID: 1572, Pile: 4}
		}
		p.Floor = e.floor
		p.Code = [][]string{{"delay", "1000"}, {"end"}}
		p.Contract = &activities.ScriptContract{Requires: activities.ContractRequires{FreeBag: 16, FreePetSlots: 2, Gold: 80}}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: activities.Point{e.x, e.y}, trial: true}}}
		e.char.Gold = w.residentProtectedGold(e) + 80 + 2*petPoolCost(e) - 100
		r.intent = residentIntent{Goal: "script", Until: now.Add(10 * time.Minute), Ranking: &[13]residentBid{{Goal: "script", Script: p.ID}}}
		for n := 0; n < 600 && r.script == nil && r.sharedAssist == nil; n++ {
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			*now = now.Add(500 * time.Millisecond)
		}
		if r.script == nil || r.script.script != p || r.script.waitPC != 0 || e.pets.freeCount() != 2 || len(e.pets.Pool) != 2 || w.freeBagSlots(e) != 16 || e.char.Gold != w.residentProtectedGold(e)+80 || e.pets.Pets[0] != original[0] || e.pets.Pets[2] != original[2] || e.pets.Pets[3] != original[3] {
			t.Errorf("two counters: floor=%d free=%d pets=%d stored=%d gold=%d script=%t supply=%t", e.floor, w.freeBagSlots(e), e.pets.freeCount(), len(e.pets.Pool), e.char.Gold, r.script != nil, r.sharedAssist != nil)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
