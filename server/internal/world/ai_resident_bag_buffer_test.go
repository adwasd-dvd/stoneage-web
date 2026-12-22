package world

import (
	"strconv"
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
		x, y := e.x, e.y
		for _, d := range MOVE {
			if w.residentCanStep(e, e.x+d[0], e.y+d[1]) {
				x, y = e.x+d[0], e.y+d[1]
				break
			}
		}
		if e.x == x && e.y == y {
			t.Error("no walk target")
			return
		}
		p.Code = [][]string{{"delay", "1000"}, {"walkpos", strconv.Itoa(x), strconv.Itoa(y)}, {"delay", "500"}, {"end"}}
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
			return
		}
		run := r.script
		for range 20 {
			*now = now.Add(500 * time.Millisecond)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if r.script != run || run.waitPC == 2 {
				break
			}
		}
		if r.script != run || run.waitPC != 2 || e.x != x || e.y != y || e.char.Gold != w.residentProtectedGold(e)+80 || len(e.pets.Pool) != 2 || e.pets.Pets[0] != original[0] {
			t.Errorf("original walk not completed exactly once, pc=%d wait=%d floor=%d", run.pc, run.waitPC, e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentBagBufferTownLimits(t *testing.T) {
	for _, kind := range []string{"merge", "stock", "stake", "discard", "off", "expires", "arrival"} {
		t.Run(kind, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.char.Gold = 2000
				r.training.gateLayover = true
				r.intent = residentIntent{Goal: "train", Until: now.Add(10 * time.Minute)}
				fillDispositionBag(e, 15)
				const a = data.EquipSlots
				for i := range 2 {
					e.inv[a+i] = &Item{ID: 21729}
				}
				// Two loose units should consolidate without leaving town. Other
				// cases start with a full pile so the clerk is actually needed.
				if kind == "merge" {
					if !w.stepResidentBagBuffer(e) || w.countItem(e, 21729) != 2 || w.freeBagSlots(e) != 16 || e.char.Gold != 2000 || e.floor != fishingVillage || e.inv[a+1] != nil {
						t.Error("free consolidation failed")
					}
					return
				}
				reserve := w.inventoryPileLimit(e)
				e.inv[a].Pile = reserve
				before := e.inv.String()
				switch kind {
				case "off":
					w.aiActors.workLedger = residentLedgerOff
					if w.stepResidentBagBuffer(e) || e.inv.String() != before || r.bagBuffer != nil {
						t.Error("legacy detour")
					}
					return
				case "stake":
					r.credit.FreightStake = 100
					e.inv[a], e.inv[a+1] = &Item{ID: 1585, Pile: 4}, &Item{ID: 1585}
					x, y := e.x, e.y
					if !w.stepResidentBagBuffer(e) || e.x != x || e.y != y || e.char.Gold != 2000 || r.bagBuffer != nil || w.countItem(e, 1585) != 4 || r.credit.FreightStake != 100 {
						t.Error("stake blocked safe in-place cleanup or funded a trip")
					}
					return
				case "discard":
					e.char.Gold = 0
					d := g.Items[1585]
					for _, m := range MOVE {
						w.putGround(e.floor, e.x+m[0], e.y+m[1], "item", d.Name, d.Image, &ground{item: &Item{ID: 1585}})
					}
					x, y := e.x, e.y
					if !w.stepResidentBagBuffer(e) || e.inv.String() != before || max(abs(e.x-x), abs(e.y-y)) != 1 {
						t.Error("failed to step aside")
						return
					}
					*now = now.Add(time.Second)
					if !w.stepResidentBagBuffer(e) || w.countItem(e, 21729) != reserve || e.char.Gold != 0 || w.freeBagSlots(e) != 16 {
						t.Error("did not keep one plain spare on discard")
					}
					return
				case "expires":
					r.intent.Until = now.Add(time.Second)
				}
				clerk, _ := w.stockCounter(e)
				if clerk == nil || !w.stepResidentBagBuffer(e) || r.bagBuffer == nil {
					t.Error("no trip to clerk")
					return
				}
				if kind == "arrival" {
					r.intent.heroGate = true
					*now = now.Add(time.Second)
					w.stepAIResident(e)
					if r.bagBuffer != nil || r.petBuffer != nil || len(parsePool(e.char.Pool)) != 0 || w.countItem(e, 21729) != reserve+1 {
						t.Error("storage trip stole arrival")
					}
					return
				}
				for n := 0; n < 240 && r.bagBuffer != nil; n++ {
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.stepResidentBagBuffer(e)
				}
				if kind == "expires" {
					if r.bagBuffer != nil || e.char.Gold != 2000 || e.inv.String() != before {
						t.Error("spent after training expired")
					}
					return
				}
				pool := parsePool(e.char.Pool)
				if len(pool) != 1 || pool[0].ID != 21729 || pool[0].count() != 1 || w.freeBagSlots(e) != 16 || w.countItem(e, 21729) != reserve || e.char.Gold != 2000-poolCost(clerk.npc.Arg) || r.bagBuffer != nil || e.floor != fishingVillage {
					t.Errorf("deposit mismatch pool=%d gold=%d free=%d floor=%d", len(pool), e.char.Gold, w.freeBagSlots(e), e.floor)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}

func TestResidentBagBufferOptionalBox(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		e, _, _ := ledgerResident(t, w, "on")
		e.inv = &inventory{}
		box := w.newItem(g.Items[25833])
		for _, tc := range []struct {
			bag, pets int
			want      bool
		}{{16, 3, false}, {17, 2, false}, {17, 3, true}} {
			offer := w.residentItemIntake(e, box, residentIntake{bag: tc.bag, pets: tc.pets})
			if (offer.score > 0) != tc.want {
				t.Errorf("unexpected box intake bag=%d pets=%d score=%d", tc.bag, tc.pets, offer.score)
			}
		}
		if w.residentItemIntake(e, box, residentIntake{bag: 1, inputs: []activities.ContractItem{{ID: box.ID, Count: 1}}}).score == 0 {
			t.Error("contract box blocked by optional reserve")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentPetBufferExchange(t *testing.T) {
	for _, tc := range []struct {
		name      string
		free, bag int
		box, want bool
	}{
		{"full", 0, 17, false, false}, {"two", 2, 17, false, false}, {"direct", 3, 17, false, true}, {"box", 3, 17, true, true}, {"no bag", 3, 16, true, false}, {"box pet", 2, 17, true, false}, {"queued", 0, 17, false, false}, {"late", 2, 17, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, p, e, now := residentExchangeFixture(t)
			w.Do(func() {
				w.aiActors.workLedger = residentLedgerOn
				r := p.resident
				r.training.points = 2000
				e.char.Gold = 5000
				e.pets = petBufferRoster(w, e)
				fillDispositionBag(e, tc.bag)
				id := 55
				if tc.box {
					id = 933
				}
				offer := residentOffer(w, "pet", id)
				if offer == nil {
					t.Error("missing exchange")
					return
				}
				if tc.name == "late" {
					old := e.pets.Pets
					for i := 2; i < PetSlots; i++ {
						e.pets.Pets[i] = nil
					}
					if why := w.residentSpendBlock(e, offer, 2000); why != "" {
						t.Error(why)
					}
					e.pets.Pets = old
				}
				for i := PetSlots - tc.free; i < PetSlots; i++ {
					e.pets.Pets[i] = nil
				}
				before := r.netPoints()
				if tc.name == "queued" {
					r.spendRoom = &residentSpendRoom{offer: offer, until: now.Add(time.Minute)}
					if w.stepResidentSpendRoom(e) || r.spendRoom != nil || e.char.Gold != 5000 || len(e.pets.Pool) != 0 || r.netPoints() != before {
						t.Error("optional exchange paid for storage")
					}
					return
				}
				if (w.residentSpendBlock(e, offer, 2000) == "") != tc.want {
					t.Error("selection ignores reserve")
				}
				got := w.commitResidentExchange(e, offer, "test", "test", "")
				if got != tc.want || r.spendRoom != nil || e.char.Gold != 5000 || len(e.pets.Pool) != 0 {
					t.Error("exchange evicted a pet or violated reserve")
				}
				cost, bag, free := 0, tc.bag, tc.free
				if tc.want {
					cost = offer.price
					if tc.box {
						bag--
					} else {
						free--
					}
				}
				if r.netPoints() != before-float64(cost) || w.freeBagSlots(e) != bag || e.pets.freeCount() != free {
					t.Errorf("bad settlement points=%v bag=%d free=%d", r.netPoints(), w.freeBagSlots(e), e.pets.freeCount())
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
