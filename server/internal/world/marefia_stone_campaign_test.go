package world

import (
	"os"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/battle"
)

// A staged 70/70 MM starts at home. No tickets, stones, necklaces,
// inventory resets, travel, healing or combat commands after the start.
func TestMarefiaStoneCircuit(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires script library")
	}
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		limit := 45000
		if os.Getenv("STONEAGE_MM_STONE_FULL") == "1" {
			limit = 400000
		}
		w.Do(func() {
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
				return
			}
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			// The short synthetic positive control must be able to reject
			// a necklace. TestMarefiaStoneCleanupConsent covers the default
			// hold. Full campaigns still require explicit operator opt-in.
			if limit == 45000 || os.Getenv("STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP") == "1" {
				w.EnableMMRejectedNecklaceCleanup()
			}
			if os.Getenv("STONEAGE_AI_MM_SURPLUS_CLEANUP") == "1" {
				w.EnableMMSurplusCleanup()
			}
			e.aiActor.mmCareOnly = true
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.char.Gold = 700000
			for i := 10; i < 16; i++ {
				e.inv[i] = w.newItem(g.Items[1506])
			}
			if limit == 45000 {
				m.Alloc = [4]int{48, 48, 48, 48}
			}
			if w.stoneCampaignPet(e) != m {
				t.Error("trial not eligible")
			}
			e.aiActor.nextStep = w.now()
		})
		before := m.Alloc
		var acquired, held [4]int
		feathers, tickets := 0, 0
		for sec := 1; sec <= limit && !t.Failed(); sec++ {
			time.Sleep(time.Second)
			synctest.Wait()
			full := false
			w.Do(func() {
				if m.Level != 70 || m.LimitLevel != 70 || m.Owner != e.char.ID || e.char.Trans != 0 || !w.hasItem(e, 19624) {
					t.Error("campaign advanced past stone stop", m.Level, m.LimitLevel)
					return
				}
				next := 0
				for _, it := range e.inv {
					if it != nil && it.ID >= 13040 && it.ID < 13080 {
						next += it.count()
					}
				}
				feathers += max(0, tickets-next)
				tickets = next
				for i := range held {
					n := w.countItem(e, 19625+i)
					acquired[i] += max(0, n-held[i])
					held[i] = n
				}
				full = m.Alloc == [4]int{50, 50, 50, 50}
				if sec == 5 || sec%500 == 0 || full {
					h := w.stoneCampaignTarget(e, m)
					t.Logf("MM-stones s=%d f=%d xy=%d,%d hp=%d mp=%d free=%d gold=%d alloc=%v item=%d held=%d goal=%s", sec, e.floor, e.x, e.y, e.char.HP, e.char.MP, w.freeBagSlots(e), e.char.Gold, m.Alloc, h.Item, w.countItem(e, h.Item), e.aiActor.goal)
				}
			})
			if sec == 500 && e.floor == fishingVillage && e.char.Gold == 700000 {
				t.Fatal("departure did not start")
			}
			if full {
				t.Logf("MM-circuit s=%d gold_cost=%d feathers=%d deaths=%d acquired=%v held=%v growth=%v", sec, 700000-e.char.Gold, feathers, e.aiActor.mmDeaths, acquired, held, stoneTrialGrowth(before, m.Alloc))
				for i, count := range acquired {
					if count <= held[i] || m.Alloc[i] <= before[i] {
						t.Error("growth without spending earned stones")
					}
				}
				return
			}
		}
		t.Error("stone circuit incomplete")
	})
}

func TestMarefiaStoneCampaignGuards(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 48, 47, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			const stone = 19625
			spare := w.newItem(g.Items[stone])
			e.inv[10] = spare
			if w.socketResidentMarefia(e) || e.inv[10] != spare {
				t.Error("ordinary resident spent its last stone")
			}
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMRejectedNecklaceCleanup()
			m.Level = 74
			if w.stoneCampaignPet(e) != nil || w.socketResidentMarefia(e) || e.inv[10] != spare {
				t.Error("campaign continued past the feeding limit")
			}
			m.Level = 70
			spare.QuestReward = true
			if w.socketResidentMarefia(e) || e.inv[10] != spare {
				t.Error("campaign spent a protected stone")
			}
			spare.QuestReward = false
			old := w.newItem(g.Items[19672])
			e.inv[11] = old
			w.rejectStoneRoll(e, m, stone, *e.inv)
			if w.socketResidentMarefia(e) || e.inv[11] != old || e.inv[10] != spare {
				t.Error("campaign removed an existing necklace")
			}
			e.inv[11] = nil
			if w.stoneCampaignPet(e) != m || !w.socketResidentMarefia(e) || w.hasItem(e, stone) || !w.hasItem(e, 19624) {
				t.Error("campaign failed a valid exchange")
			}
		})
	})
}

func TestMarefiaStoneCleanupConsent(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 48, 47, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			const stone = 19625
			e.inv[10] = w.newItem(g.Items[stone])
			before := *e.inv
			mixed := w.newItem(g.Items[19672])
			if effect := necklaceChange(m, mixed); effect != (necklaceEffect{0, -1, 2, 0}) {
				t.Errorf("expected positive total with one loss, got %v", effect)
				return
			}
			e.inv[10] = mixed
			keep := func(reason string, previous inventory) {
				t.Helper()
				w.rejectStoneRoll(e, m, stone, previous)
				if e.inv[10] != mixed {
					t.Errorf("removed necklace despite %s", reason)
				}
			}
			keep("default settings", before)
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMRejectedNecklaceCleanup() // Too early, consent must not latch.
			w.EnableMMTrainingCampaign()
			keep("campaign without explicit cleanup", before)
			if w.feedResidentMarefia(e) || !w.stepMarefiaStoneCampaign(e, m) || e.inv[10] != mixed {
				t.Error("campaign did not pause with a retained necklace")
			}
			w.EnableMMRejectedNecklaceCleanup()
			actor := e.aiActor
			e.aiActor = nil
			keep("human player", before)
			e.aiActor = actor
			w.aiActors.petFirstCampaign = false
			keep("inactive MM campaign", before)
			w.EnableMMTrainingCampaign()
			w.aiActors.fixedLevelingCampaign = false
			keep("inactive leveling campaign", before)
			w.EnableFixedResidentLevelingCampaign()
			m.Level = 74
			keep("pet past feeding limit", before)
			m.Level = 70
			noStone := before
			noStone[10] = nil
			keep("no stone spent", noStone)
			old := before
			old[11] = mixed
			keep("moved necklace", old)
			old[11] = w.newItem(g.Items[19672])
			keep("previous copy", old)
			mixed.QuestReward = true
			keep("quest reward", before)
			mixed.QuestReward = false
			mixed.Merged = true
			keep("crafted item", before)
			mixed.Merged = false
			attack := m.Alloc[1]
			m.Alloc[1] = 0
			keep("loss clipped at zero, safe to feed", before)
			m.Alloc[1] = attack
			w.rejectStoneRoll(e, m, stone, before)
			if e.inv[10] != nil || e.inv[9] != before[9] {
				t.Error("explicit cleanup failed to remove just the new mixed roll")
			}
		})
	})
}

// A failed hunt can still have a longer hold after the ordinary script
// cooldown. Do not use this gap to visit the mine or spend another fare.
func TestMarefiaStoneHuntHold(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires script library")
	}
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
				return
			}
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			h := w.stoneCampaignTarget(e, m)
			r := e.aiActor.resident
			m.HP = w.petMaxHP(m)
			r.lastScript, r.lastScriptUntil = h.Script, w.now().Add(-time.Second)
			r.scriptExperience = map[string]residentScriptExperience{h.Script: {Until: w.now().Add(time.Minute)}}
			e.char.Gold = 20000
			e.inv[10] = w.newItem(g.Items[13070])
			if !w.stepMarefiaStoneCampaign(e, m) || e.char.Gold != 20000 || w.countItem(e, 13070) != 1 || e.floor != fishingVillage || r.script != nil {
				t.Error("failed hunt hold did not retain the campaign")
			}
			delete(r.scriptExperience, h.Script)
			area := g.Battle.AreaAt(h.Floor, h.X, h.Y)
			unmounted := w.residentTrainingLoadout(e)
			r.training.known = map[int]residentTrainingSample{area.Index: {UnsafeUntil: w.now(), UnsafeLoadout: &unmounted}}
			mount := w.petFromEnemy(g.Battle.Enemies[1])
			mount.Owner, mount.Level = e.char.ID, MaxLevel
			mount.HP = w.petMaxHP(mount)
			e.pets.Pets[2], e.pets.Ride = mount, 2
			if !w.mmHuntHeld(e, h) || e.pets.Ride != 2 || e.pets.Pets[2] != mount {
				t.Error("mounted travel changed stationary hunt safety")
			}
			e.pets.Pets[2], e.pets.Ride = nil, -1
			r.training.known = map[int]residentTrainingSample{area.Index: {PetDownAt: w.now()}}
			if !w.stepMarefiaStoneCampaign(e, m) || w.countItem(e, 13070) != 1 || e.floor != fishingVillage {
				t.Error("repeated a hunt immediately after a pet went down")
			}
			delete(r.training.known, area.Index)
			if !w.stepMarefiaStoneCampaign(e, m) || e.char.Gold != 20000 || w.hasItem(e, 13070) || e.floor != h.start {
				t.Error("cleared hold did not resume with the existing fare")
			}
		})
	})
}

func TestMarefiaStoneCampaignEscape(t *testing.T) {
	g := testWorldGame(t)
	h := mmHunts["mm-stone-wind"]
	runStoneTrial(t, g, 2, h.Floor, h.X, h.Y, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			if !w.stoneCampaignOnFoot(e) {
				t.Error("mount must rest at the hunt point")
			}
			e.assist.nextEncounter = w.now().Add(10 * time.Second)
			foe := &battle.Fighter{Slot: battle.EnemySlot(0), Name: "其他敌人", Level: 55, HP: 500, MaxHP: 500}
			w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
			ft := e.fight
			ft.room.practiceArea = g.Battle.AreaAt(e.floor, e.x, e.y)
			if !w.residentEscapesWildEncounter(e, ft) {
				t.Error("unrelated wild encounter")
			}
			foe.Name = g.Battle.Temps[g.Battle.Enemies[h.Enemy].TempNo].Name
			if w.residentEscapesWildEncounter(e, ft) {
				t.Error("ignored visible target")
			}
			foe.Name = "其他敌人"
			w.aiActors.petFirstCampaign = false
			if w.residentEscapesWildEncounter(e, ft) {
				t.Error("ordinary hunt changed")
			}
			w.EnableMMTrainingCampaign()
			w.Rules.NoEscapeFloors = append(w.Rules.NoEscapeFloors, e.floor)
			if w.residentEscapesWildEncounter(e, ft) {
				t.Error("ignored escape prohibition")
			}
		})
	})
}

// The blue and Kel connections need inventory slots. A normal resident
// and a bound reward must remain untouched even under a full bag.
func TestMMTravelRoom(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 3300, 45, 67, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			for i := 10; i < len(e.inv); i++ {
				e.inv[i] = w.newItem(g.Items[1501])
			}
			n := w.inventoryPileLimit(e)
			for i := 10; i <= 12; i++ {
				e.inv[i] = w.newItem(g.Items[1247])
				e.inv[i].Pile = n
			}
			e.inv[11].QuestReward = true
			if w.mmSupplyRoom(e) {
				t.Error("ordinary resident cleaned inventory")
			}
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			if w.mmSupplyRoom(e) {
				t.Fatal("missing surplus consent")
			}
			e.char.HP /= 2
			if w.mmTravelRation(e) {
				t.Fatal("spent travel ration without consent")
			}
			e.char.HP, _ = w.maxHPMP(e)
			w.EnableMMSurplusCleanup()
			for left := n - 1; left > 0; left-- {
				if !w.mmSupplyRoom(e) || e.inv[12] == nil || e.inv[12].count() != left || w.freeBagSlots(e) != 0 {
					t.Fatalf("expected one native drop and no free slot, left=%d", left)
				}
			}
			if !w.mmSupplyRoom(e) || e.inv[10] == nil || e.inv[11] == nil || e.inv[12] != nil || !e.inv[11].QuestReward || w.freeBagSlots(e) != 1 {
				t.Error("lost status reserve or missed extra stack")
			}
			if w.mmSupplyRoom(e) || w.mmTravelRation(e) {
				t.Error("full health or protected stack")
			}
			e.char.HP /= 2
			before := e.char.HP
			if !w.mmTravelRation(e) || e.char.HP <= before || w.freeBagSlots(e) != 2 {
				t.Error("failed to consume ordinary ration")
			}
		})
	})
}

func TestMMEscortCare(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			p := e.aiActor
			pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
			pet.Level, pet.VariableAI = MaxLevel, -9000
			pet.HP = w.petMaxHP(pet)
			e.char.Charm = 100
			e.pets.Pets[2] = pet
			p.mmTarget = pet
			p.mmBinding = &mmVeteranBinding{Profile: p.key, Pet: mmVeteran(pet)}
			e.inv[10] = w.newItem(g.Items[1598])
			before := w.petLoyalty(e, pet)
			e.inv[10].QuestReward = true
			if w.mmFeedEscort(e) || !w.hasItem(e, 1598) {
				t.Error("spent protected food")
				return
			}
			e.inv[10].QuestReward = false
			pet.Owner++
			if w.mmFeedEscort(e) || !w.hasItem(e, 1598) {
				t.Error("fed a transferred escort")
				return
			}
			pet.Owner--
			if !w.mmFeedEscort(e) || w.hasItem(e, 1598) || w.petLoyalty(e, pet) <= before || e.pets.Battle != -1 || p.mmBinding.resolve(e) != pet {
				t.Error("feeding did not preserve the target", before, w.petLoyalty(e, pet))
			}
		})
	})
}

func TestMMProgressFare(t *testing.T) {
	const k = "travel:mm-test"
	if mmProgressFare(map[string]int{k: 0}, k, 20) != "" || mmProgressFare(map[string]int{k + ":xp:bad": 0}, k, 20) != "" {
		t.Fatal("legacy or malformed receipt")
	}
	paid := map[string]int{}
	for i := 0; i < 4; i++ {
		key := mmProgressFare(paid, k, i)
		if key == "" {
			t.Fatal("lost actual progress", i)
		}
		paid[key] = 0
		if mmProgressFare(paid, k, i) != "" || mmProgressFare(paid, k, 0) != "" {
			t.Fatal("replayed without progress")
		}
	}
	if mmProgressFare(paid, k, 50) != "" {
		t.Fatal("unbounded top ups")
	}
}

func TestMMFireHold(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			m.Level, m.LimitLevel, m.Alloc = 70, 70, [4]int{50, 32, 24, 50}
			r := e.aiActor.resident
			fire := mmHunts[MarefiaStoneReferences()[2].Script]
			for i, it := range e.inv {
				if it != nil && (it.ID >= 19625 && it.ID <= 19628 || it.ID == 13067 || it.ID == 13047) {
					e.inv[i] = nil
				}
			}
			r.lastScript, r.lastScriptUntil = fire.Script, w.now().Add(time.Hour)
			want := func(item int) {
				t.Helper()
				if got := w.stoneCampaignTarget(e, m); got.Item != item {
					t.Errorf("target %d, want %d", got.Item, item)
				}
			}
			want(19625)
			// The dedicated itinerary must not let an earlier raw stone
			// block the final fire point even through a long hold.
			e.aiActor.mmCareOnly = true
			m.Alloc = [4]int{49, 49, 24, 50}
			want(19627)
			m.Alloc = [4]int{50, 32, 24, 50}
			e.aiActor.mmCareOnly = false
			r.nextScriptTrial = w.now().Add(time.Minute)
			want(19627)
			r.nextScriptTrial = time.Time{}
			e.inv[10] = w.newItem(g.Items[13067])
			want(19627)
			e.inv[10] = w.newItem(g.Items[19627])
			want(19627)
			e.inv[10] = nil
			m.Alloc[2] = 50
			want(19627)
			m.Alloc[2] = 24
			r.lastScriptUntil = w.now()
			want(19627)
		})
	})
}

func TestMMTransitGuards(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 48, 47, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			e.aiActor.mmCareOnly = true
			e.char.Gold = 70000
			m.Level, m.LimitLevel = 30, 35
			at := *e
			for _, f := range []int{4000, 200, 3000} {
				at.floor = f
				if !kelStockLeg(&at, m) || !w.deferTrainingForMM(&at) {
					t.Errorf("unrelated paid route at %d", f)
				}
			}
			at.floor = 100
			if w.deferTrainingForMM(&at) {
				t.Error("blocked unrelated map")
			}
			at.floor = 200
			at.char.Gold = 200
			if w.deferTrainingForMM(&at) {
				t.Error("blocked earning fares")
			}
			m.Level, m.LimitLevel = 55, 60
			if !w.deferTrainingForMM(e) {
				t.Error("lost Qinui cap after returning home")
			}
			// Only the outbound ticket is bought at home. Quote the
			// second one at Ford, without touching the source inventory.
			stack := &Item{ID: 1501, Pile: 3}
			storedValue := *stack
			existing := w.addItem(e.inv, stack)
			if existing < 0 {
				t.Fatal("no slot for pre-existing supplies")
			}
			ticket := w.addItem(e.inv, &Item{ID: 13045, Pile: 1})
			if ticket < 0 {
				t.Fatal("no outbound slot")
			}
			before, gold := *e.inv, e.char.Gold
			landing := afterPracticeFlight(e, ticket, 5000, 45, 53)
			q := mmFordOrder{cap: 60, level: 55, pet: m, feather: 1, energy: 1, doses: 1}
			if !w.projectFordRestock(&landing, q, m) || w.countItem(&landing, 13065) != 1 || landing.char.Gold != gold-q.total() || *e.inv != before || e.char.Gold != gold {
				t.Fatal("unsafe Ford projection")
			}
			if *stack != storedValue || w.countItem(&landing, 1501) != w.countItem(e, 1501)+1 {
				t.Fatal("quote mutated an existing stack")
			}
			if w.projectFordRestock(&landing, q, m) {
				t.Fatal("second order for held fare")
			}
			landing = afterPracticeFlight(e, ticket, 5000, 45, 53)
			landing.char.Gold = q.total() - 1
			if w.projectFordRestock(&landing, q, m) {
				t.Fatal("unfunded return fare")
			}
			landing.char.Gold = gold
			q.stored = true
			if w.projectFordRestock(&landing, q, m) {
				t.Fatal("duplicate stored fare")
			}
			e.inv[ticket], e.inv[existing] = nil, nil
			m.Level, m.LimitLevel = 75, 79
			for i := 10; i < len(e.inv); i++ {
				e.inv[i] = w.newItem(g.Items[13064])
			}
			for i := 10; i < 14; i++ {
				e.inv[i] = w.newItem(g.Items[1246])
			}
			e.inv[13].QuestReward = true
			held := e.inv[13]
			if !w.packMarefiaSupplies(e, 4) || w.freeBagSlots(e) != 2 || w.kelDoses(e) != 0 || w.countItem(e, 1246) != 4 || e.inv[13] != held {
				t.Errorf("stacking changed medicine, quantity or reservation free=%d doses=%d", w.freeBagSlots(e), w.kelDoses(e))
			}
		})
	})
}
