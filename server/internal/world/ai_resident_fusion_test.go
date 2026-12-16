package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/petfusion"
)

// fusionResidents loads two residents with fusion on (rules.petFusion and
// rules.residentPetFusion), a fake clock and no wild encounters. The world
// loop does not step them: the test drives each step.
func fusionResidents(t *testing.T) (*World, *data.Game, [2]*entity, func(time.Duration)) {
	t.Helper()
	w, _, g := setup(t)
	advance := enablePetFusion(t, w)
	var residents [2]*entity
	w.Do(func() {
		w.RecordAIHistory = true
		w.Rules.ResidentPetFusion = true
		w.Rules.EncounterRate = 0
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(10000 * time.Hour)
		for i := range residents {
			p := w.aiActors.profiles[aiCompanionProfiles+i]
			e := w.placeAIActor(p, fishingVillage, 67+i, 61)
			if e == nil {
				t.Errorf("resident %d was not placed", i)
				return
			}
			e.char.Level, e.char.Gold = 40, 0
			for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
				e.inv[slot] = nil
			}
			residents[i] = e
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	return w, g, residents, advance
}

func fusionPet(t *testing.T, w *World, g *data.Game, tempNo, level int, owner int64) *Pet {
	t.Helper()
	pet := enemyPet(t, w, petEnemy(t, g, tempNo).ID, level, owner)
	pet.HP = w.petMaxHP(pet)
	return pet
}

// giveResidentEgg makes an egg the way the fusion NPC does and puts it in the bag.
func giveResidentEgg(t *testing.T, w *World, g *data.Game, e *entity) *Pet {
	t.Helper()
	a, b := fusionPet(t, w, g, 1, 30, e.char.ID), fusionPet(t, w, g, 1, 20, e.char.ID)
	var egg *Pet
	w.Do(func() {
		pa := petfusion.Parent{Slot: 0, TempNo: a.TempNo, Code: g.Battle.Temps[a.TempNo].FusionCode, Level: a.Level, Alloc: a.Alloc, Attr: a.Attr, Skills: a.Skills}
		pb := pa
		pb.Slot, pb.Level, pb.Alloc = 1, b.Level, b.Alloc
		plan, msg := petfusion.Prepare(pa, []petfusion.Parent{pb})
		if msg != "" {
			t.Errorf("prepare: %s", msg)
			return
		}
		egg = w.newFusionEgg(e, g.Battle.Enemies[petfusion.EggEnemy], g.Battle.Temps[plan.Result], plan)
		if w.addPet(e, egg) < 0 {
			t.Error("no room for the egg")
		}
	})
	if egg == nil {
		t.FailNow()
	}
	return egg
}

// bridgeReadyKeeper is a battle pet strong and loyal enough for the bridge
// guard on the way to 霍特尔村, as in the native sea route test.
func bridgeReadyKeeper(t *testing.T, w *World, g *data.Game, e *entity) *Pet {
	t.Helper()
	keeper := fusionPet(t, w, g, 1, 36, e.char.ID)
	w.Do(func() {
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 60, 95, 65, 65
		keeper.Vital, keeper.Str, keeper.Tgh, keeper.Dex = 6000, 9500, 6500, 6500
		keeper.VariableAI = 3000 // a loyal, long-kept pet
		keeper.HP = w.petMaxHP(keeper)
	})
	return keeper
}

func residentHistory(e *entity) string {
	var b strings.Builder
	for _, m := range e.aiActor.history {
		b.WriteString(m.Kind + "：" + m.Text + "\n")
	}
	return b.String()
}

// The whole chain with a fake clock: the resident has one spare pet, buys the
// second parent from another resident, walks to the nutrient shop because it
// has none, makes the egg at the fusion NPC, feeds it 40 times (restocking on
// the way) and hatches it.
func TestResidentFusionChainEndToEnd(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	buyer, seller := rs[0], rs[1]
	var spare *Pet
	attr := fusionPet(t, w, g, 1, 6, seller.char.ID).Attr
	w.Do(func() {
		if buyer.aiActor.resident.circuit.villageFloor != fishingVillage || w.elderPos(buyer).Floor != fishingElderHouse {
			t.Errorf("test resident should live in the fishing village: circuit %d, record point %d",
				buyer.aiActor.resident.circuit.villageFloor, w.elderPos(buyer).Floor)
		}
		// The seller's surplus is a trained level-1 catch, as in the pet
		// market tests, of a species that can be a fusion parent.
		seller.char.Gold, seller.char.Level = 1000, 35
		seller.pets = marketPets(seller.char.ID)
		seller.pets.Pets[1].TempNo, seller.pets.Pets[1].Name, seller.pets.Pets[1].Attr = 1, "乌力", attr
		buyer.char.Gold = 200_000
	})
	keeper := bridgeReadyKeeper(t, w, g, buyer)
	spare = fusionPet(t, w, g, 1, 25, buyer.char.ID)
	w.Do(func() {
		buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{keeper, spare}}
		w.petsChanged(buyer)
		if !w.residentReadyForSea(buyer) {
			t.Errorf("the buyer should be ready for the bridge guard: loyalty %d", w.petLoyalty(buyer, keeper))
		}
		offer := w.residentPetMarketOffer(seller)
		if offer == nil || petfusion.Refuse(w.fusionParent(seller, offer.slot)) != "" {
			t.Errorf("the seller should offer a pet that can be a parent: %+v", offer)
		}
		if spares := w.residentFusionSpares(buyer); len(spares) != 1 {
			t.Errorf("one spare parent before buying, got %v", spares)
		}
		if v, why := w.residentFusionOpportunity(buyer, w.residentDecisionState(buyer)); v <= 0 || !strings.Contains(why, "还缺 1 只") {
			t.Errorf("fusion should be considered with one parent missing: %.2f %q", v, why)
		}
		if !w.startResidentFusion(buyer, "测试") {
			t.Error("the first step (buying a parent) did not start")
		}
	})
	if t.Failed() {
		t.FailNow()
	}

	visited := map[int]bool{}
	var egg *Pet
	feeds, eggs := 0, 0
	foughtBridge := false
	for i := 0; i < 20000; i++ {
		acted, done := false, false
		w.Do(func() {
			buyer.stepTokens = StepBurst
			visited[buyer.floor] = true
			if buyer.fight != nil {
				if buyer.fight.room.npc != nil && buyer.fight.room.npc.name == "坏心眼的愿藏" {
					foughtBridge = true
				}
				w.aiBattleCommands(buyer)
				w.tryResolve(buyer.fight.room)
				acted = true
				return
			}
			if w.feedResidentEgg(buyer) {
				feeds++
				acted = true
			} else {
				acted = w.stepResidentFusion(buyer)
			}
			w.tickEggs(buyer)
			count := 0
			for _, p := range buyer.pets.Pets {
				if p.incubating() {
					count++
					if egg == nil {
						egg = p
						eggs++
					}
				}
			}
			if count > 1 {
				t.Errorf("more than one egg: %v", buyer.pets.Pets)
			}
			if egg != nil && count == 0 {
				done = true
			}
		})
		if done || t.Failed() {
			break
		}
		if acted {
			advance(2 * time.Second)
		} else {
			advance(time.Minute)
		}
	}
	var m ResidentFusionMetrics
	var hatched *Pet
	var target int
	w.Do(func() {
		m = w.aiActors.fusion.snapshot()
		if egg != nil {
			target = egg.Egg.Target
		}
		for _, p := range buyer.pets.Pets {
			if p != nil && p.Fused > 0 && p.Egg == nil {
				hatched = p
			}
		}
	})
	history := residentHistory(buyer)
	if egg == nil || hatched == nil {
		t.Fatalf("no hatch (egg %v): metrics %+v\n%s", egg != nil, m, history)
	}
	if !visited[residentFusionTownFloor] || !visited[residentFusionShopFloor] || !foughtBridge {
		t.Errorf("the resident should walk to the nutrient shop past the bridge guard: %v, bridge %v", visited, foughtBridge)
	}
	if m.ParentsBought != 1 || m.EggsStarted != 1 || m.Feeds != petfusion.FeedTimes || feeds != petfusion.FeedTimes ||
		m.Hatched != 1 || m.Penalties != 0 || m.NutrientsBought < petfusion.FeedTimes || m.Started != 1 {
		t.Errorf("metrics %+v, resident feeds %d", m, feeds)
	}
	if hatched.TempNo != target || hatched.Trans != petfusion.FusedTrans || hatched.Owner != buyer.char.ID {
		t.Errorf("hatched pet: %+v (target %d)", hatched, target)
	}
	for _, want := range []string{"开始融合", "买下", "出发去营养剂研究名人买", "融合成宠物蛋", "还要喂 10 次", "孵化成"} {
		if !strings.Contains(history, want) {
			t.Errorf("history lacks %q:\n%s", want, history)
		}
	}
	w.Do(func() {
		for _, p := range buyer.pets.Pets {
			if p == spare {
				t.Error("the spare parent should have gone into the egg")
			}
		}
		w.EnableResidentPacing()
	})
	status := w.ResidentStatus(1)
	if status.PetFusion.Hatched != 1 || status.PetFusion.EggsStarted != 1 {
		t.Errorf("status metrics: %+v", status.PetFusion)
	}
}

// An egg without nutrients and no money to buy them: the resident records the
// shortfall and does something else instead of waiting at the egg.
func TestResidentFusionImpossibleRemedyFallsBack(t *testing.T) {
	w, g, rs, _ := fusionResidents(t)
	e := rs[0]
	giveResidentEgg(t, w, g, e)
	w.Do(func() {
		r := e.aiActor.resident
		if w.stepResidentFusion(e) {
			t.Error("a resident without money should not act on the egg")
		}
		if !r.fusion.RetryAt.After(w.now()) || r.fusionTrip != nil {
			t.Errorf("the shortfall should pause the fusion work: %+v", r.fusion)
		}
		if w.aiActors.fusion.Skips["native-fusion-nutrients:gold"] != 1 {
			t.Errorf("skip metrics: %v", w.aiActors.fusion.Skips)
		}
		if residentFusionEgg(e) < 0 {
			t.Error("the egg must stay")
		}
		if s := w.residentFusionStatusFor(e); s == nil || s.Stage != "孵蛋" || !strings.Contains(s.Blocked, "买 1–3 级营养剂") {
			t.Errorf("status: %+v", s)
		}
		// The ordinary plan goes on: the step is not spent on the egg.
		e.stepTokens = StepBurst
		w.stepAIResident(e)
		if strings.HasPrefix(e.aiActor.goal, "融合") {
			t.Errorf("goal after the shortfall: %q", e.aiActor.goal)
		}
	})
	if h := residentHistory(e); !strings.Contains(h, "脚本跳过：融合 · 买 1–3 级营养剂") || !strings.Contains(h, "石币") {
		t.Errorf("history:\n%s", h)
	}

	// No spare parents, no seller and nothing to catch: the plan is dropped.
	other := rs[1]
	w.Do(func() {
		other.char.Gold = 100_000
		r := other.aiActor.resident
		r.fusion = residentFusionPlan{Since: w.now()}
		if w.stepResidentFusion(other) {
			t.Error("there is nothing to buy or catch")
		}
		if !r.fusion.Since.IsZero() || !r.fusion.RetryAt.After(w.now()) {
			t.Errorf("an impossible parent remedy should drop the plan: %+v", r.fusion)
		}
	})
	if h := residentHistory(other); !strings.Contains(h, "融合 · 备齐父母宠物") || !strings.Contains(h, "附近没有可买的可融合宠物") {
		t.Errorf("history:\n%s", h)
	}
}

// The higher-tier segment is checked against its contract; the research
// center has no entrance in this data, so the resident records that and buys
// the shop's nutrients instead.
func TestResidentFusionBoneSegmentFallsBackToShop(t *testing.T) {
	w, g, rs, _ := fusionResidents(t)
	e := rs[0]
	keeper := bridgeReadyKeeper(t, w, g, e)
	w.Do(func() {
		e.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{keeper}}
	})
	giveResidentEgg(t, w, g, e)
	w.Do(func() {
		e.char.Gold = 200_000
		e.aiActor.resident.disposition.Style = "养宠"
		if w.residentFusionAlchemyEntrance() {
			t.Skip("the data now has an entrance to the research center")
		}
		if !w.stepResidentFusion(e) || e.aiActor.resident.fusionTrip == nil {
			t.Error("the resident should still set out for the shop")
		}
	})
	if h := residentHistory(e); !strings.Contains(h, "融合 · 龙骨粉末与 4–5 级营养剂") || !strings.Contains(h, "没有入口") {
		t.Errorf("history:\n%s", h)
	}

	// A resident whose pet could not pass the bridge guard does not set out.
	weak := rs[1]
	giveResidentEgg(t, w, g, weak)
	w.Do(func() {
		weak.char.Gold = 200_000
		// The sea passage asks only for an obedient pet (#633): one below
		// the safe battle line keeps this resident from the bridge guard.
		for _, pet := range weak.pets.Pets {
			if pet != nil {
				pet.VariableAI = -9500
			}
		}
		if w.residentReadyForSea(weak) {
			t.Skip("the default resident is already ready for the bridge")
		}
		if w.stepResidentFusion(weak) || weak.aiActor.resident.fusionTrip != nil {
			t.Error("a resident not ready for the bridge guard should not set out")
		}
	})
	if h := residentHistory(weak); !strings.Contains(h, "坏心眼的愿藏") {
		t.Errorf("history:\n%s", h)
	}
}

// One egg per resident: an egg in the bag or at the pet shop stops a new one.
func TestResidentFusionOneEggAtATime(t *testing.T) {
	w, g, rs, _ := fusionResidents(t)
	e := rs[0]
	a, b := fusionPet(t, w, g, 1, 30, e.char.ID), fusionPet(t, w, g, 1, 20, e.char.ID)
	keeper := fusionPet(t, w, g, 1, 45, e.char.ID)
	w.Do(func() {
		e.char.Gold = 200_000
		e.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{keeper, a, b}}
		if v, _ := w.residentFusionOpportunity(e, w.residentDecisionState(e)); v <= 0 {
			t.Error("two spare pets and money: fusion should be an option")
		}
	})
	egg := giveResidentEgg(t, w, g, e)
	w.Do(func() {
		if v, _ := w.residentFusionOpportunity(e, w.residentDecisionState(e)); v != 0 {
			t.Errorf("a resident with an egg should not plan another: %.2f", v)
		}
		if w.startResidentFusion(e, "测试") {
			t.Error("a second egg must not start")
		}
		for i, p := range e.pets.Pets {
			if p == egg {
				e.pets.Pets[i] = nil
			}
		}
		e.pets.Pool = append(e.pets.Pool, egg)
		if v, _ := w.residentFusionOpportunity(e, w.residentDecisionState(e)); v != 0 || w.startResidentFusion(e, "测试") {
			t.Error("an egg left at the pet shop still counts")
		}
		// Eggs never fight, practise or go on sale.
		e.pets.Pool = nil
		slot := w.addPet(e, egg)
		if w.residentBattlePetAvailable(e, slot) || !w.residentPetSaleProtected(e, slot) {
			t.Error("an egg must not be a battle pet or a sale")
		}
	})
}

// Feeding interrupts other work: a resident in the middle of a script feeds
// the egg on its next step, but never while it is busy trading.
func TestResidentFeedsEggMidActivity(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	egg := giveResidentEgg(t, w, g, e)
	giveItem(w, int(e.char.ID), 1556)
	advance(time.Hour)
	w.Do(func() {
		w.startResidentScript(e, &residentForageScript)
		e.trade = &trade{}
		if w.feedResidentEgg(e) || egg.Egg.Feeds != petfusion.FeedTimes {
			t.Error("fed while trading")
		}
		e.trade = nil
		w.stepAIResident(e)
		if egg.Egg.Feeds != petfusion.FeedTimes-1 || e.aiActor.resident.script == nil {
			t.Errorf("the egg should be fed mid-script: feeds %d, script %v", egg.Egg.Feeds, e.aiActor.resident.script != nil)
		}
		if w.aiActors.fusion.Feeds != 1 {
			t.Errorf("feed metric %d", w.aiActors.fusion.Feeds)
		}
	})
}

// The decision: style and personality move the fusion option, and the pet
// goal carries the fusion script when it wins.
func TestResidentFusionDecision(t *testing.T) {
	w, g, rs, _ := fusionResidents(t)
	e := rs[0]
	a, b := fusionPet(t, w, g, 1, 30, e.char.ID), fusionPet(t, w, g, 1, 20, e.char.ID)
	keeper := fusionPet(t, w, g, 1, 45, e.char.ID)
	w.Do(func() {
		e.char.Gold = 200_000
		e.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{keeper, a, b}}
		r := e.aiActor.resident
		state := w.residentDecisionState(e)
		r.disposition.Style = "冲级"
		level, _ := w.residentFusionOpportunity(e, state)
		r.disposition.Style = "养宠"
		pets, why := w.residentFusionOpportunity(e, state)
		if pets <= level || !strings.Contains(why, "喜欢养宠") {
			t.Errorf("a pet raiser should value fusion more: %.2f vs %.2f (%s)", pets, level, why)
		}
		ranking := w.rankResidentActions(e, state)
		found := false
		for _, bid := range ranking {
			if bid.Goal == "pet" && bid.Script == residentFusionScript.ID {
				found = true
			}
		}
		if !found {
			t.Errorf("the pet goal should carry the fusion script: %+v", ranking)
		}
		w.Rules.ResidentPetFusion = false
		if v, _ := w.residentFusionOpportunity(e, state); v != 0 {
			t.Error("the resident flag is off")
		}
		w.Rules.ResidentPetFusion, w.Rules.PetFusion = true, false
		if v, _ := w.residentFusionOpportunity(e, state); v != 0 {
			t.Error("rules.petFusion is off")
		}
	})
}

// The chain's contracts: each segment declares what it needs and makes, and
// the composite contract is combined from them.
func TestResidentFusionContracts(t *testing.T) {
	for _, s := range append(residentFusionSegments, &residentFusionBoneScript, &residentFusionTravelScript) {
		if s.Contract == nil || s.Category != "片段" || len(s.Contract.Produces.Pets)+len(s.Contract.Produces.Items) == 0 && s.Contract.Produces.At == nil {
			t.Errorf("segment %s: %+v", s.ID, s.Contract)
		}
	}
	c := residentFusionScript.Contract
	if c == nil || c.Status != "待确认" || len(residentFusionScript.Segments) != len(residentFusionSegments) {
		t.Errorf("composite contract: %+v", c)
	}
	for i, s := range residentFusionSegments {
		if residentFusionScript.Segments[i] != s.ID {
			t.Errorf("segment %d: %s, want %s", i, residentFusionScript.Segments[i], s.ID)
		}
	}
}

// samugirFusionResident moves a resident to 萨姆吉尔村, whose village has no
// fusion NPC, with two spare parents, nutrients and money: only the trip to
// a fusion village is missing.
func samugirFusionResident(t *testing.T, w *World, g *data.Game, e *entity, style string, meat bool) {
	t.Helper()
	keeper := fusionPet(t, w, g, 1, 36, e.char.ID)
	a, b := fusionPet(t, w, g, 1, 30, e.char.ID), fusionPet(t, w, g, 1, 20, e.char.ID)
	w.Do(func() {
		r := e.aiActor.resident
		e.char.Hometown, e.char.Elder, e.char.SavePoints = 0, -1, 0
		r.circuit, r.disposition.Style = &samugirCircuit, style
		e.char.Gold = 200_000
		e.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{keeper, a, b}}
		w.placeOnFloor(e, samugirCircuit.homeFloor, samugirCircuit.home.x, samugirCircuit.home.y, 0)
		if w.residentFusionNPC(e.floor) != nil || w.residentFusionNPC(samugirCircuit.villageFloor) != nil {
			t.Error("萨姆吉尔村 should have no fusion NPC")
		}
	})
	for range 4 {
		giveItem(w, int(e.char.ID), 1556)
	}
	if meat {
		giveItem(w, int(e.char.ID), 1612)
	}
}

// runResidentFusionUntilEgg steps a resident's fusion work until it has an egg.
func runResidentFusionUntilEgg(t *testing.T, w *World, e *entity, advance func(time.Duration)) map[int]bool {
	t.Helper()
	visited := map[int]bool{}
	for range 3000 {
		done := false
		w.Do(func() {
			e.stepTokens = StepBurst
			visited[e.floor] = true
			w.stepResidentFusion(e)
			visited[e.floor] = true
			done = residentFusionEgg(e) >= 0
		})

		if done {
			return visited
		}
		advance(2 * time.Second)
	}
	t.Fatalf("no egg:\n%s", residentHistory(e))
	return nil
}

// A resident from a village without a fusion NPC buys a feather to the
// fishing village at home, flies there, makes the egg and goes back to its
// record point. Without the totem's item it keeps its record point.
func TestResidentFusionTravelsByFeather(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	samugirFusionResident(t, w, g, e, "养宠", false)
	w.Do(func() {
		slot := w.addItem(e.inv, w.newItem(g.Items[1528]))
		if slot < 0 {
			t.Error("no room for wares")
			return
		}
		if v, _, offer := w.residentFusionFeather(e); v != 0 || offer.shop != nil {
			t.Error("offered blocked flight")
		}
		e.inv[slot] = nil
		if v, why := w.residentFusionOpportunity(e, w.residentDecisionState(e)); v <= 0 {
			t.Errorf("a fusion village reachable by feather should count: %.2f %q", v, why)
		}
		if !w.startResidentFusion(e, "测试") {
			t.Error("the travel segment should start")
		}
	})
	visited := runResidentFusionUntilEgg(t, w, e, advance)
	h := residentHistory(e)
	w.Do(func() {
		r := e.aiActor.resident
		if !visited[fishingVillage] {
			t.Errorf("the resident should fly to the fishing village: %v", visited)
		}
		if e.floor != samugirCircuit.villageFloor && e.floor != samugirCircuit.homeFloor {
			t.Errorf("after the exchange the resident should be back home, on %d", e.floor)
		}
		if r.circuit.villageFloor != samugirCircuit.villageFloor || r.recordPoint.Village != 0 || w.elderPos(e).Floor != samugirCircuit.homeFloor {
			t.Errorf("the record point should not move without the totem's item: circuit %d moved %+v", r.circuit.villageFloor, r.recordPoint)
		}
		if w.aiActors.fusion.EggsStarted != 1 {
			t.Errorf("metrics %+v", w.aiActors.fusion)
		}
	})
	for _, want := range []string{"本村没有融合助手，在", "用", "前往融合村", "脚本跳过：切换记录点", "融合成宠物蛋", "换完蛋，返回记录点"} {
		if !strings.Contains(h, want) {
			t.Errorf("history lacks %q:\n%s", want, h)
		}
	}
}

// A pet raiser carrying what the totem asks for moves its record point to
// the fishing village while it is there, like a player at the totem, and
// its daily circuit follows; the choice is kept across a reload.
func TestResidentFusionMovesRecordPoint(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	samugirFusionResident(t, w, g, e, "养宠", true)
	w.Do(func() {
		if !w.startResidentFusion(e, "测试") {
			t.Error("the travel segment should start")
		}
	})
	runResidentFusionUntilEgg(t, w, e, advance)
	w.Do(func() {
		r := e.aiActor.resident
		totem, id := w.residentRecordPointTotem(fishingVillage)
		if totem == nil || e.char.Elder != id || !savePointFlag(e, id) {
			t.Errorf("the record point should be the fishing village totem: elder %d", e.char.Elder)
		}
		if r.recordPoint.Village != fishingVillage || r.circuit.villageFloor != fishingVillage || e.floor != fishingVillage {
			t.Errorf("the circuit should follow: moved %+v circuit %d floor %d", r.recordPoint, r.circuit.villageFloor, e.floor)
		}
		if countItem(e, 1612) != 0 {
			t.Error("the totem keeps the meat")
		}
		if !w.residentFusionNPCReachable(e) {
			t.Error("the fusion NPC is now in the home village")
		}
		if state := w.aiActorSnapshot(e, e.char); state.RecordPoint == nil || state.RecordPoint.Village != fishingVillage {
			t.Errorf("saved record point %+v", state.RecordPoint)
		}
	})
	if h := residentHistory(e); !strings.Contains(h, "切换记录点：要长期养融合宠") {
		t.Errorf("history:\n%s", h)
	}
}

// The generic 切换记录点 step: its contract comes from the totem, and the
// cooldown keeps a resident from moving back right away.
func TestResidentRecordPointContractAndCooldown(t *testing.T) {
	w, _, rs, advance := fusionResidents(t)
	e := rs[0]
	w.Do(func() {
		c := w.residentRecordPointContract(fishingVillage)
		if c.Requires.At == nil || c.Requires.At.Floor != fishingVillage || len(c.Requires.Items) == 0 ||
			c.Produces.At == nil || c.Produces.At.Floor != fishingVillage {
			t.Errorf("contract from the totem: %+v", c)
		}
		if s := w.residentRecordPointShortfall(e, fishingVillage); s == nil || s.Kind != shortfallStart {
			t.Errorf("already there: %+v", s)
		}
		if s := w.residentRecordPointShortfall(e, 4000); s == nil || s.Kind != shortfallGate {
			t.Errorf("no resident circuit at 4000: %+v", s)
		}
		e.aiActor.resident.circuit = &samugirCircuit
		e.aiActor.resident.recordPoint = residentRecordPoint{Village: samugirCircuit.villageFloor, MovedAt: w.now()}
		if s := w.residentRecordPointShortfall(e, fishingVillage); s == nil || !strings.Contains(s.Detail, "避免来回搬") {
			t.Errorf("cooldown: %+v", s)
		}
	})
	advance(residentRecordPointCooldown + time.Minute)
	w.Do(func() {
		if _, cooling := w.residentRecordPointCooling(e); cooling {
			t.Error("the cooldown should be over")
		}
		if s := w.residentRecordPointShortfall(e, fishingVillage); s == nil || s.Kind != shortfallItem {
			t.Errorf("after the cooldown only the totem's item is missing: %+v", s)
		}
	})
}

// Floor 100 has two different totems. Carry a valid offering for both so
// the result cannot depend on which NPC the floor lookup visits first.
func TestResidentRecordPointFieldWithoutCircuit(t *testing.T) {
	w, _, rs, _ := fusionResidents(t)
	e := rs[0]
	items := []int{2044, 1612, 2320, 1642, 2212}
	for _, id := range items {
		giveItem(w, int(e.char.ID), id)
	}
	w.Do(func() {
		r := e.aiActor.resident
		circuit := r.circuit
		if circuit == nil || circuit.villageFloor != fishingVillage {
			t.Error("expected a fishing village circuit")
			return
		}
		record, elder, flags := r.recordPoint, e.char.Elder, e.char.SavePoints
		seen := map[int]bool{}
		for _, n := range w.floors[100] {
			if n.npc == nil || n.npc.Function != "SavePoint" || n.hidden() {
				continue
			}
			id, ok := savePointArg(n)
			needs, ready := w.savePointItems(e, n.npc.Arg)
			if !ok || savePointFlag(e, id) || !ready || len(needs) == 0 {
				t.Errorf("expected unregistered field totem with payable cost: id=%d needs=%v", id, needs)
				continue
			}
			seen[id] = true
			w.placeOnFloor(e, 100, n.x, n.y+1, 0)
			acting, done, s := w.stepResidentRecordPoint(e, 100, "测试")
			if acting || done || s == nil || s.Kind != shortfallGate || s.Reason != assistReasonUnavailable ||
				!strings.Contains(s.Detail, "日常路线") {
				t.Errorf("totem %d: acting=%v done=%v shortfall=%+v", id, acting, done, s)
			}
			if r.circuit != circuit || r.recordPoint != record || e.char.Elder != elder || e.char.SavePoints != flags {
				t.Errorf("totem %d changed resident registration or circuit", id)
			}
			for _, item := range items {
				if got := countItem(e, item); got != 1 {
					t.Errorf("totem %d: item %d count=%d, want 1", id, item, got)
				}
			}
		}
		if !seen[20] || !seen[21] {
			t.Errorf("missing field totems: %v", seen)
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during field totem checks", n)
	}
}

func TestResidentRecordPointSwitchAtExpiry(t *testing.T) {
	w, _, rs, advance := fusionResidents(t)
	e := rs[0]
	for range 2 {
		giveItem(w, int(e.char.ID), 1612)
	}
	w.Do(func() {
		n, _ := w.residentRecordPointTotem(fishingVillage)
		if n == nil {
			t.Error("missing fishing village totem")
			return
		}
		w.placeOnFloor(e, fishingVillage, n.x, n.y+1, 0)
		home, homeID := w.residentRecordPointTotem(samugirCircuit.villageFloor)
		if home == nil {
			t.Error("missing Samugir totem")
			return
		}
		e.char.Elder, e.char.SavePoints = homeID, 1<<homeID
		r := e.aiActor.resident
		r.circuit = &samugirCircuit
		r.recordPoint = residentRecordPoint{Village: r.circuit.villageFloor, MovedAt: w.now()}
	})
	if t.Failed() {
		return
	}

	advance(residentRecordPointCooldown - time.Second)
	w.Do(func() {
		acting, done, s := w.stepResidentRecordPoint(e, fishingVillage, "测试")
		if acting || done || s == nil || s.Reason != assistReasonBusy || w.elderPos(e).Floor != samugirCircuit.villageFloor ||
			countItem(e, 1612) != 2 || e.aiActor.resident.circuit != &samugirCircuit {
			t.Errorf("before expiry: acting=%v done=%v shortfall=%+v", acting, done, s)
		}
	})
	advance(time.Second)
	w.Do(func() {
		_, id := w.residentRecordPointTotem(fishingVillage)
		acting, done, s := w.stepResidentRecordPoint(e, fishingVillage, "测试")
		r := e.aiActor.resident
		if !acting || !done || s != nil || e.char.Elder != id || !savePointFlag(e, id) ||
			r.circuit == nil || r.circuit.villageFloor != fishingVillage || r.recordPoint.Village != fishingVillage ||
			!r.recordPoint.MovedAt.Equal(w.now()) || countItem(e, 1612) != 1 {
			t.Errorf("at expiry: acting=%v done=%v shortfall=%+v record=%+v meat=%d", acting, done, s, r.recordPoint, countItem(e, 1612))
		}
	})
	advance(time.Second)
	w.Do(func() {
		acting, done, s := w.stepResidentRecordPoint(e, fishingVillage, "测试")
		if acting || done || s == nil || s.Reason != assistReasonUnavailable ||
			countItem(e, 1612) != 1 || !e.aiActor.resident.recordPoint.MovedAt.Equal(w.now().Add(-time.Second)) {
			t.Errorf("repeat: acting=%v done=%v shortfall=%+v", acting, done, s)
		}
	})
	// Returning to a previously registered village still requires a full stay.
	home := samugirCircuit.villageFloor
	advance(residentRecordPointCooldown - 2*time.Second)
	w.Do(func() {
		n, id := w.residentRecordPointTotem(home)
		if n == nil || !savePointFlag(e, id) {
			t.Error("previous registration was lost")
			return
		}
		w.placeOnFloor(e, home, n.x, n.y+1, 0)
		r := e.aiActor.resident
		before := r.recordPoint
		acting, done, s := w.stepResidentRecordPoint(e, home, "返村")
		if acting || done || s == nil || s.Reason != assistReasonBusy || r.recordPoint != before ||
			w.elderPos(e).Floor != fishingVillage || r.circuit.villageFloor != fishingVillage || countItem(e, 1612) != 1 {
			t.Errorf("early return: acting=%v done=%v shortfall=%+v record=%+v", acting, done, s, r.recordPoint)
		}
	})
	advance(time.Second)
	w.Do(func() {
		_, id := w.residentRecordPointTotem(home)
		acting, done, s := w.stepResidentRecordPoint(e, home, "返村")
		r := e.aiActor.resident
		if !acting || !done || s != nil || e.char.Elder != id || w.elderPos(e).Floor != home ||
			r.circuit != &samugirCircuit || r.recordPoint.Village != home ||
			!r.recordPoint.MovedAt.Equal(w.now()) || countItem(e, 1612) != 1 {
			t.Errorf("return at expiry: acting=%v done=%v shortfall=%+v record=%+v", acting, done, s, r.recordPoint)
		}
	})
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during record point switch", n)
	}
}

// wallIn surrounds a resident with standing occupants so that no walk from
// its tile can start.
func wallIn(w *World, e *entity) {
	for i, m := range MOVE {
		id := -1000 - i
		w.floors[e.floor][id] = &entity{id: id, kind: "wall", floor: e.floor, x: e.x + m[0], y: e.y + m[1]}
	}
}

// An unreachable nutrient counter: the resident yields its turn at once,
// records the skip after a bounded number of tries, keeps its egg and goes
// back to other work.
func TestResidentFusionUnreachableNutrientCounter(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	giveResidentEgg(t, w, g, e)
	w.Do(func() {
		e.char.Gold = 200_000
		shop, _, ok := w.residentFusionShop()
		if !ok {
			t.Fatal("no nutrient shop")
		}
		counter := residentCounter(shop)
		w.placeOnFloor(e, residentFusionShopFloor, counter.x, counter.y+4, 0)
		if counter.reached(e.x, e.y) {
			t.Fatal("the test should start away from the counter")
		}
		e.aiActor.resident.fusionTrip = &residentFusionTrip{want: 5}
		wallIn(w, e)
	})
	for i := range residentFusionWalkRetries {
		w.Do(func() {
			e.stepTokens = StepBurst
			if w.stepResidentFusion(e) {
				t.Errorf("try %d: an unreachable counter must not claim the turn", i)
			}
		})
		advance(2 * time.Second)
	}
	w.Do(func() {
		r := e.aiActor.resident
		if r.fusionTrip != nil || !r.fusion.RetryAt.After(w.now()) || residentFusionEgg(e) < 0 {
			t.Errorf("after %d blocked tries the trip should stop with the egg kept: trip %v retry %v", residentFusionWalkRetries, r.fusionTrip != nil, r.fusion.RetryAt)
		}
		if w.aiActors.fusion.Skips["native-fusion-nutrients:gate"] != 1 {
			t.Errorf("skip metrics: %v", w.aiActors.fusion.Skips)
		}
		if w.stepResidentFusion(e) {
			t.Error("during the retry delay the resident does other work")
		}
	})
	if h := residentHistory(e); !strings.Contains(h, "脚本跳过：融合 · 买 1–3 级营养剂") || !strings.Contains(h, "走不到") {
		t.Errorf("history:\n%s", h)
	}
}

// An unreachable feather counter in a village without a fusion NPC: the same
// bounded yield and skip, and the plan without an egg is dropped.
func TestResidentFusionUnreachableFeatherCounter(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	samugirFusionResident(t, w, g, e, "冲级", false)
	w.Do(func() {
		_, _, offer := w.residentFusionFeather(e)
		if offer.shop == nil {
			t.Fatal("萨姆吉尔村 should sell a feather to a fusion village")
		}
		counter := residentCounter(offer.shop)
		w.placeOnFloor(e, samugirCircuit.villageFloor, counter.x, counter.y-4, 0)
		if counter.reached(e.x, e.y) {
			t.Fatal("the test should start away from the counter")
		}
		wallIn(w, e)
		r := e.aiActor.resident
		r.fusion = residentFusionPlan{Since: w.now()}
	})
	for i := range residentFusionWalkRetries {
		w.Do(func() {
			e.stepTokens = StepBurst
			if w.stepResidentFusion(e) {
				t.Errorf("try %d: an unreachable feather counter must not claim the turn", i)
			}
		})
		advance(2 * time.Second)
	}
	w.Do(func() {
		r := e.aiActor.resident
		if !r.fusion.Since.IsZero() || !r.fusion.RetryAt.After(w.now()) {
			t.Errorf("the plan should be dropped and retried later: %+v", r.fusion)
		}
		if w.aiActors.fusion.Skips["native-fusion-travel:gate"] != 1 {
			t.Errorf("skip metrics: %v", w.aiActors.fusion.Skips)
		}
		if v, _ := w.residentFusionOpportunity(e, w.residentDecisionState(e)); v != 0 {
			t.Error("during the retry delay fusion is not offered again")
		}
	})
	if h := residentHistory(e); !strings.Contains(h, "脚本跳过：融合 · 用羽毛前往融合村") || !strings.Contains(h, "走不到") {
		t.Errorf("history:\n%s", h)
	}
}

// A resident already standing on the warp tile it is walking to, with no
// path cached: the walker steps off and back on, and the trip goes through.
func TestResidentFusionTripStandingOnWarp(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	giveResidentEgg(t, w, g, e)
	w.Do(func() {
		e.char.Gold = 200_000
		tiles := w.warpTiles(residentFusionTownFloor, residentFusionShopFloor)
		if len(tiles) == 0 {
			t.Fatal("no warp into the nutrient shop")
		}
		w.placeOnFloor(e, residentFusionTownFloor, tiles[0].x, tiles[0].y, 0)
		r := e.aiActor.resident
		r.path, r.destination = nil, aiWaypoint{}
		if e.floor != residentFusionTownFloor {
			t.Fatalf("placing on the warp tile should not warp yet: floor %d", e.floor)
		}
		r.fusionTrip = &residentFusionTrip{want: 3}
	})
	for i := 0; i < 6; i++ {
		arrived := false
		w.Do(func() {
			e.stepTokens = StepBurst
			w.stepResidentFusion(e)
			arrived = e.floor == residentFusionShopFloor
		})
		if arrived {
			break
		}
		advance(2 * time.Second)
	}
	w.Do(func() {
		r := e.aiActor.resident
		if e.floor != residentFusionShopFloor || r.fusionWalkFails != 0 || len(w.aiActors.fusion.Skips) != 0 {
			t.Errorf("the warp should be taken: floor %d fails %d skips %v", e.floor, r.fusionWalkFails, w.aiActors.fusion.Skips)
		}
	})
}

// A path left over from an earlier goal does not count as a way to the new
// one: the blocked walk still yields and is skipped after bounded tries.
func TestResidentFusionStalePathStillCountsMiss(t *testing.T) {
	w, g, rs, advance := fusionResidents(t)
	e := rs[0]
	giveResidentEgg(t, w, g, e)
	w.Do(func() {
		e.char.Gold = 200_000
		shop, _, _ := w.residentFusionShop()
		counter := residentCounter(shop)
		w.placeOnFloor(e, residentFusionShopFloor, counter.x, counter.y+4, 0)
		r := e.aiActor.resident
		r.fusionTrip = &residentFusionTrip{want: 5}
		r.destination, r.path = aiWaypoint{x: 1, y: 1}, []int{0, 0, 0, 0}
		wallIn(w, e)
	})
	for i := range residentFusionWalkRetries {
		w.Do(func() {
			e.stepTokens = StepBurst
			if w.stepResidentFusion(e) {
				t.Errorf("try %d: a stale path must not claim the turn", i)
			}
		})
		advance(2 * time.Second)
	}
	w.Do(func() {
		r := e.aiActor.resident
		if r.fusionTrip != nil || !r.fusion.RetryAt.After(w.now()) || w.aiActors.fusion.Skips["native-fusion-nutrients:gate"] != 1 {
			t.Errorf("the blocked walk should be skipped after %d tries: trip %v skips %v", residentFusionWalkRetries, r.fusionTrip != nil, w.aiActors.fusion.Skips)
		}
	})
}
