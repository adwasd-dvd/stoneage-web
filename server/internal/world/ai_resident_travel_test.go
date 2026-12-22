package world

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentRaisesSupplyCashInDannaWithWisdomCrystal(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 498, 168)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 50, -1, 0, 1
		e.setEventNow(31)
		clear(e.inv[:])
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		for slot := data.EquipSlots + 1; slot <= data.EquipSlots+4; slot++ {
			e.inv[slot] = w.newItem(game.Items[1249])
		}
		p.resident.livelihood = &residentLivelihood{Generation: 1, CashWarning: true}
		now := w.now()
		w.now = func() time.Time { return now }
		offer := w.residentMeatOffer(e, dannaMarketFloor, false)
		if offer.shop == nil || offer.count != 1 || offer.total != 60 || w.returnHome(e) {
			t.Errorf("expected one 60-stone cure and blocked recall: %+v", offer)
			return
		}
		for range 180 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepResidentCashReturn(e)
			if e.char.Gold > 0 {
				break
			}
		}
		if e.floor != dannaMarketFloor || e.char.Gold != 60 || p.resident.tradeMerit.Points != 2 ||
			w.countItem(e, 1249) != 3 || e.inv[data.EquipSlots] != crystal || !e.eventNow(31) || e.eventDone(31) {
			t.Errorf("expected native sale while keeping three cures and the quest: floor=%d gold=%d stock=%d goal=%s",
				e.floor, e.char.Gold, w.countItem(e, 1249), p.goal)
		}
	})
}

func TestResidentTakesNativeReverseCaveToFordeWithWisdomCrystal(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 498, 168)
		e.char.Level, e.char.HP, e.char.Charm, e.noenemy = 50, -1, 100, 1
		e.char.Gold = w.residentCashReserve(e)
		e.setEventDone(28)
		e.setEventNow(31)
		clear(e.inv[:])
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 50, 10000
		pet.HP = w.petMaxHP(pet)
		now := w.now()
		w.now = func() time.Time { return now }
		loadout := w.residentTrainingLoadout(e)
		p.resident.training.known = map[int]residentTrainingSample{478: {UnsafeLoadout: &loadout}}
		if w.returnHome(e) {
			t.Fatal("the native recall must respect the quest crystal")
		}
		got, found := w.residentNativeTrainingDestination(e)
		if !found || got.script.ID != "giiru-danna-forde-return-training" {
			t.Fatalf("expected to choose the native way back through the cave, got %+v", got)
		}
		visited := map[int]bool{}
		for range 1400 {
			now = now.Add(time.Second)
			visited[e.floor] = true
			e.stepTokens = 2
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.travelAIResident(e)
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == 306 && p.resident.nativeRouteID == "" {
				break
			}
		}
		if area := game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.Index != 306 ||
			!visited[30108] || !visited[30107] || !visited[30101] ||
			!e.eventNow(31) || !w.hasItem(e, 2517) || e.char.Gold != w.residentCashReserve(e) {
			t.Fatalf("expected a real cave crossing with the quest intact: floor=%d (%d,%d), stages=%v goal=%q",
				e.floor, e.x, e.y, visited, p.goal)
		}
	})
}

func TestFixedYearBeastCampaignDropsDemoRecallItemsAtForde(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		p.resident.circuit = &fishingCircuit
		e := w.placeAIActor(p, 5000, 48, 47)
		e.char.Level, e.char.HP, e.char.Gold = 60, -1, 300_000
		e.inv = &inventory{}
		yearBeast := w.petFromEnemy(game.Battle.Enemies[1797])
		yearBeast.Owner, yearBeast.Level, yearBeast.GetLevel = e.char.ID, 3, 1
		yearBeast.HP = w.petMaxHP(yearBeast)
		e.pets.Pets[4] = yearBeast
		e.aiActor.resident.returning = true
		e.inv[data.EquipSlots] = w.newItem(game.Items[2507])   // 问题1的答案用纸
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[2422]) // 通行证
		if w.returnHome(e) {
			t.Fatal("the original record-point rule must refuse the carried answer paper")
		}
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		for range 5 {
			w.travelAIResident(e)
			if e.floor != 5000 {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
		}
		home := w.elderPos(e)
		if e.floor != home.Floor || e.x != home.X || e.y != home.Y ||
			w.countItem(e, 2507) != 0 || w.countItem(e, 2422) != 0 || e.char.Gold != gold ||
			w.residentCampaignYearBeast(e) < 0 {
			t.Errorf("expected the two demonstrated items to be discarded and the resident to return without cost while retaining the year-beast: floor=%d (%d,%d), gold=%d, paper=%d, pass=%d",
				e.floor, e.x, e.y, e.char.Gold, w.countItem(e, 2507), w.countItem(e, 2422))
		}
		kinds := map[string]int{}
		for _, event := range p.history {
			kinds[event.Kind]++
		}
		if kinds["整理背包"] < 2 || kinds["路线恢复"] == 0 {
			t.Errorf("return should record both item drops and the successful record-point recovery: %v", kinds)
		}
	})
}

func TestFixedYearBeastCampaignDropsAbandonedQuestBlockerBeforeRecall(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:shell"
		p.resident.circuit = &fishingCircuit
		e := w.placeAIActor(p, 100, 663, 232)
		e.char.Level, e.char.HP, e.char.Gold = 53, -1, 300_000
		e.inv = &inventory{}
		yearBeast := w.petFromEnemy(game.Battle.Enemies[1797])
		yearBeast.Owner, yearBeast.Level, yearBeast.GetLevel = e.char.ID, 24, 0
		yearBeast.HP = w.petMaxHP(yearBeast)
		e.pets.Pets[4] = yearBeast
		e.aiActor.resident.returning = true
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517]) // abandoned-task wisdom crystal
		if w.returnHome(e) {
			t.Fatal("the original record-point rule must refuse the abandoned quest item")
		}
		gold := e.char.Gold
		w.travelAIResident(e) // Drop the original-rule blocker.
		w.travelAIResident(e) // Now use the native record-point return.
		home := w.elderPos(e)
		if e.floor != home.Floor || e.x != home.X || e.y != home.Y ||
			w.countItem(e, 2517) != 0 || e.char.Gold != gold || w.residentCampaignYearBeast(e) < 0 {
			t.Errorf("expected to abandon the blocked quest item and return without cost while keeping the year-beast: floor=%d (%d,%d), gold=%d, crystal=%d",
				e.floor, e.x, e.y, e.char.Gold, w.countItem(e, 2517))
		}
		recordedReturn := false
		for _, event := range p.history {
			if event.Kind == "赶路" && strings.Contains(event.Text, "返回记录点") {
				recordedReturn = true
			}
		}
		if !recordedReturn {
			t.Error("successful record-point recovery was not recorded")
		}
	})
}

func TestResidentRetreatsFromBrudeToDannaWithWisdomCrystal(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31706, 15, 64)
		e.setEventDone(28)
		e.setEventNow(31)
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		e.char.Level, e.char.HP, e.char.Gold = 49, 1, 4700
		pet := w.petAt(e, e.pets.Battle)
		pet.HP = 1
		p.resident.returning = true
		e.noenemy = 1
		reachedClinic := false
		for range 1800 {
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.travelAIResident(e)
			if e.floor == 5105 && !p.resident.returning {
				reachedClinic = true
			}
			if reachedClinic && e.floor == 300 {
				break
			}
		}
		hp, _ := w.maxHPMP(e)
		if !reachedClinic || e.floor != 300 || decisionHP(e.char.HP, hp) != 100 || pet.HP != w.petMaxHP(pet) || e.char.Gold >= 4700 ||
			!w.hasItem(e, 2517) || !e.eventNow(31) || e.eventDone(31) {
			t.Errorf("expected a genuine clinic visit and return to the island with the quest intact: clinic=%v floor=%d pos=(%d,%d) health=%d gold=%d action=%s",
				reachedClinic, e.floor, e.x, e.y, e.char.HP, e.char.Gold, p.goal)
		}
	})
}

func TestResidentResumesFromNativeDannaHospitalLanding(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		landing, ok := game.WarpAt(5100, 43, 31)
		if !ok || landing.ToFloor != 5105 {
			t.Error("missing the native hospital landing")
			return
		}
		prepare := func(p *aiActorProfile, y int) {
			c := &entity{char: p.char}
			c.setEventDone(28)
			c.setEventNow(31)
			inv := parseInventory(p.char.Items)
			inv[data.EquipSlots] = w.newItem(game.Items[2517])
			p.char = c.char
			p.char.Floor, p.char.X, p.char.Y = landing.ToFloor, 24, y
			p.char.Gold, p.char.HP, p.char.Items = 4700, -1, inv.String()
		}
		connected := w.aiActors.profiles[aiCompanionProfiles]
		prepare(connected, 12)
		w.startAIResident(connected)
		if e := connected.entity; e == nil || e.x != 24 || e.y != 12 {
			t.Error("a connected hospital save should resume at its saved tile")
			return
		}
		trapped := w.aiActors.profiles[aiCompanionProfiles+1]
		prepare(trapped, 10)
		w.startAIResident(trapped)
		e := trapped.entity
		if e == nil || e.floor != landing.ToFloor || e.x != landing.ToX || e.y != landing.ToY {
			t.Error("a disconnected hospital save should resume at the hospital's native landing")
			return
		}
		trapped.resident.intent = residentIntent{Goal: "market", Until: now.Add(time.Minute)}
		for range 20 {
			if e.floor != landing.ToFloor {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		if e.floor != 5100 || e.char.Gold != 4700 || !w.hasItem(e, 2517) || !e.eventNow(31) || e.eventDone(31) {
			t.Errorf("expected a native exit with the same task, crystal and money: floor=%d gold=%d", e.floor, e.char.Gold)
		}
		occupied := w.aiActors.profiles[aiCompanionProfiles+2]
		prepare(occupied, 12)
		w.startAIResident(occupied)
		if e := occupied.entity; e == nil || e.floor != landing.ToFloor || e.x != landing.ToX || e.y != landing.ToY {
			t.Error("an occupied connected tile should fall back to the native landing, not the disconnected room")
		}
	})
	if w.Panics() != 0 {
		t.Error("resuming a hospital save panicked")
	}
}

func TestResidentWithoutTreatableInjuriesContinuesFromDannaVillage(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, dannaVillageFloor, 43, 31)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 55, -1, 47000, 1
		e.setEventDone(28)
		e.setEventNow(31)
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		_, mp := w.maxHPMP(e)
		e.char.MP = mp * 85 / 100
		for _, pet := range e.pets.Pets {
			if pet != nil {
				pet.HP = w.petMaxHP(pet)
			}
		}
		p.resident.returning = true
		for range 50 {
			if e.floor != dannaVillageFloor {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.travelAIResident(e)
		}
		if e.floor != 300 || p.resident.returning || e.char.Gold != 47000 || !w.hasItem(e, 2517) || !e.eventNow(31) {
			t.Errorf("expected return to the native field without an unnecessary hospital visit: floor=%d, goal=%s", e.floor, p.goal)
		}
	})
}

func TestResidentLeavesTearSeaAndSellsWithWisdomCrystal(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, tearSeaFloor, 151, 77)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 52, -1, 12, 1
		e.setEventNow(31)
		clear(e.inv[:])
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		for slot := data.EquipSlots + 1; slot < data.EquipSlots+9; slot++ {
			e.inv[slot] = w.newItem(game.Items[1234])
		}
		p.resident.returning = true
		p.resident.livelihood = &residentLivelihood{Generation: 1, CashWarning: true}
		market := w.residentMeatOffer(e, chikakaMeatFloor, false)
		if market.shop == nil || w.returnHome(e) {
			t.Error("fixture requires a native quote and a crystal blocking recall")
			return
		}
		for range 900 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep = now.Add(residentStepGap)
			w.travelAIResident(e)
			if e.floor == chikakaMeatFloor && e.char.Gold > 12 {
				break
			}
		}
		if e.floor != chikakaMeatFloor || e.char.Gold != 12+market.total || e.inv[data.EquipSlots] != crystal ||
			!e.eventNow(31) || e.eventDone(31) {
			t.Errorf("expected native sale with the quest still intact, floor=%d pos=(%d,%d) balance=%d action=%s",
				e.floor, e.x, e.y, e.char.Gold, p.goal)
		}
	})
}

func TestResidentJoinsNamidaReturnRoadOutsideMarketArea(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 200, 180, 977)
		clear(e.inv[:])
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		p.resident.returning = true
		if w.stepResidentTearSeaRetreat(e) {
			t.Error("a resident without the native pass should not start this return road")
			return
		}
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[2422])
		if w.returnHome(e) || !w.travelAIResident(e) || p.resident.namidaRetreatStep == 0 ||
			e.floor != 200 || e.inv[data.EquipSlots] != crystal || !w.hasItem(e, 2422) {
			t.Error("the native pass should let the resident join the return road on foot with the crystal")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the retreat test panicked")
	}
}

func TestResidentCrystalRetreatFromJiajiaUsesPublicDoorAndNativePass(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		door := residentJiajiaCrystalDoor
		e := w.placeAIActor(p, jiajiaFreightCircuit.villageFloor, door.x+1, door.y)
		e.char.Level, e.char.HP = 55, -1
		e.setEventDone(28)
		e.setEventNow(31)
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		if w.startResidentJiajiaCrystalRetreat(e) || p.resident.returning {
			t.Error("the resident must retain the crystal and stay in town without the native pass")
			return
		}
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[2422])
		point := [2]int{door.x, door.y}
		warp := game.Warps[e.floor][point]
		delete(game.Warps[e.floor], point)
		if w.startResidentJiajiaCrystalRetreat(e) || p.resident.returning {
			t.Error("a missing public door must prevent the route from starting")
			return
		}
		game.Warps[e.floor][point] = warp
		if !w.startResidentJiajiaCrystalRetreat(e) || !p.resident.returning ||
			!residentTrainingRecoveryActive(e, w.now()) || e.inv[data.EquipSlots] != crystal {
			t.Error("the pass and reviewed public route should start a protected retreat")
			return
		}
		live := p.resident.jiajiaCrystalRetreat
		saved := w.aiActorSnapshot(e, e.char)
		if !saved.Returning || saved.JiajiaRetreat == nil || *saved.JiajiaRetreat != *live || saved.JiajiaRetreat == live {
			t.Error("the saved route should contain its own copy of the active checkpoint")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the retreat test panicked")
	}
}

func TestResidentLeavesTearSeaForKoaoWithoutGoodsToSell(t *testing.T) {
	w, db, game := setup(t)
	var learned learnedAssistRoute
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, tearSeaFloor, 151, 77)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 52, -1, 12, 1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 45, 10000
		prepareNamidaTeam(w, e, pet)
		e.setEventNow(31)
		clear(e.inv[:])
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[2422])
		p.resident.returning = true
		p.resident.livelihood = &residentLivelihood{Generation: 1, CashWarning: true, Due: now.Add(time.Hour)}
		if w.returnHome(e) || w.residentNamidaReturnGate(e) == nil || w.residentMeatOffer(e, chikakaMeatFloor, false).shop != nil {
			t.Fatal("fixture requires a blocked recall, usable return pass and no saleable stock")
		}
		visited := map[int]bool{}
		for range 2800 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep = now.Add(residentStepGap)
			if e.fight != nil || !w.stepResidentCashReturn(e) {
				stepNamidaTrip(w, e)
			}
			visited[e.floor] = true
			if e.floor == fishingVillage {
				break
			}
		}
		if e.floor != fishingVillage || !visited[200] || !visited[10203] || !visited[10202] || !visited[10201] || !visited[1100] ||
			e.inv[data.EquipSlots] != crystal || !w.hasItem(e, 2422) || !e.eventNow(31) || e.char.Gold != 12 {
			t.Fatalf("expected native return via Koao with free passage and preserved quest, map %d (%d,%d), visited %v, goal %q",
				e.floor, e.x, e.y, visited, p.goal)
		}
		gates := 0
		for _, event := range p.history {
			if event.Kind == "赶路" && strings.Contains(event.Text, "通过海底洞窟关卡") {
				gates++
			}
		}
		if gates != 1 {
			t.Fatalf("the cash recovery path must cross the same-floor return gate once, got %d", gates)
		}
		for _, route := range w.learnedJourneys {
			if route.Source == namidaReturnAssistSource {
				learned = route
				break
			}
		}
	})
	if learned.ID == "" {
		t.Fatal("the native return did not publish the public cave approach")
	}
	start, finish := learned.Trace[0].From, learned.Trace[len(learned.Trace)-1].To
	if start.Floor != 200 || finish.Floor != 10203 {
		t.Fatalf("shared walking route must stop before the guarded passage: %+v → %+v", start, finish)
	}
	c := newChar(t, db, "namida-route-replay", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok ||
		status.State != "stopped" || !strings.Contains(status.Detail, "通行证") {
		t.Fatal("the shared return entry accepted a player without native passage")
	}
	w.Do(func() {
		player := w.players[id]
		player.inv[data.EquipSlots] = w.newItem(game.Items[2422])
		player.inv[data.EquipSlots+1] = w.newItem(game.Items[2517])
		player.setEventNow(31)
		player.noenemy = 1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: learned.ID, Action: "start"})
	w.Do(func() {
		clock, now := w.now, w.now()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		player := w.players[id]
		for range len(learned.Trace) + 5 {
			if player.assistTask == nil {
				break
			}
			now = now.Add(time.Second)
			player.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if (assistRoutePoint{player.floor, player.x, player.y}) != finish ||
			!w.hasItem(player, 2422) || !w.hasItem(player, 2517) || !player.eventNow(31) {
			t.Error("player did not replay the original public approach with the pass and quest preserved")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the shared retreat replay panicked")
	}
}

func TestResidentCashRetreatContinuesOutsideKoao(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, 1100, 64, 35)
		e.char.Level, e.char.HP, e.char.Gold = 52, -1, 12
		e.noenemy = 1
		e.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		e.inv[data.EquipSlots+1] = w.newItem(game.Items[2422])
		e.setEventDone(4)
		now := w.now()
		w.now = func() time.Time { return now }
		r.nextLifeReview = now.Add(time.Hour)
		r.livelihood = &residentLivelihood{CashWarning: true}
		if w.returnHome(e) {
			t.Error("fixture requires a quest item that blocks native recall")
			return
		}
		for range 12 {
			if e.floor != 1100 {
				break
			}
			now = now.Add(time.Second)
			w.stepResidentCashReturn(e)
		}
		if e.floor != fishingOutskirts || !r.returning {
			t.Errorf("cash retreat should continue after leaving Koao: floor %d, returning %t", e.floor, r.returning)
			return
		}
		for range 1100 {
			now = now.Add(time.Second)
			w.stepAIResident(e)
			if e.floor == 1100 {
				t.Error("returned straight through the same Koao entrance")
				return
			}
			if e.floor == fishingVillage {
				break
			}
		}
		if e.floor != fishingVillage || !w.hasItem(e, 2517) || !w.hasItem(e, 2422) || e.char.Gold != 12 {
			t.Errorf("should walk home with cash, quest item and pass intact: floor %d (%d,%d), cash %d, goal %q",
				e.floor, e.x, e.y, e.char.Gold, p.goal)
		}
	})
}

func TestResidentWalksMountainRoadHomeWithRecallBlockingQuestItem(t *testing.T) {
	for _, tc := range []struct {
		name           string
		x, y, item, ev int
	}{
		{"Koao", 472, 630, 2517, 31},
		{"Abu", 188, 362, 2507, 28},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				now := w.now()
				w.now = func() time.Time { return now }
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, fishingOutskirts, tc.x, tc.y)
				e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 52, -1, 0, 1
				e.setEventNow(tc.ev)
				item := w.newItem(game.Items[tc.item])
				e.inv[data.EquipSlots] = item
				for slot := data.EquipSlots + 1; slot < data.EquipSlots+8; slot++ {
					e.inv[slot] = w.newItem(game.Items[1236])
				}
				if w.returnHome(e) {
					t.Error("fixture requires the native recall check to reject the quest item")
					return
				}
				p.resident.returning = true
				for range 1000 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					if e.floor == fishingOutskirts {
						w.travelAIResident(e)
					} else {
						w.stepAIResident(e)
					}
					if e.char.Gold >= w.residentCashReserve(e) {
						break
					}
				}
				if e.floor != p.resident.circuit.marketFloor || e.char.Gold < w.residentCashReserve(e) ||
					e.inv[data.EquipSlots] != item || !e.eventNow(tc.ev) || e.eventDone(tc.ev) {
					t.Errorf("expected native walk and sale with the quest intact: floor=%d (%d,%d), gold=%d, goal=%s",
						e.floor, e.x, e.y, e.char.Gold, p.goal)
				}
			})
		})
	}
}

func TestResidentWalksHomeFromForeignFreightStopWithWisdomCrystal(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &fishingCircuit
		e := w.placeAIActor(p, samugirCircuit.villageFloor, 61, 114)
		e.setEventDone(28)
		e.setEventNow(31)
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		e.char.Level, e.char.Gold, e.char.HP = 52, 10, -1
		e.noenemy = 1
		w.returnResidentForTraining(e)
		if !w.aiActorSnapshot(e, e.char).FreightWalkHome {
			t.Fatal("expected the return trip to be persisted")
		}
		for range 1500 {
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.stepResidentFreightWalkHome(e)
			if !p.resident.freightWalkHome {
				break
			}
		}
		if e.floor != fishingVillage || e.inv[data.EquipSlots] != crystal || e.char.Gold != 10 ||
			!e.eventNow(31) || e.eventDone(31) || p.resident.freightWalkHome {
			t.Errorf("expected to walk back with cash and the original crystal intact: floor=%d (%d,%d), gold=%d, returning=%v",
				e.floor, e.x, e.y, e.char.Gold, p.resident.freightWalkHome)
		}
	})
}

func TestResidentChoosesReachableGiiruActionsAfterUnsafeTraining(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 352, 176)
		ally := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 300, 353, 176)
		e.char.Level, e.char.HP, e.char.Gold = 49, -1, 4700
		ally.char.Level, ally.char.HP, ally.char.Str, ally.char.Tgh = 55, -1, 150, 120
		e.pets.Pets[e.pets.Battle].VariableAI = 10000
		r := e.aiActor.resident
		prior := w.residentTrainingLoadout(e)
		r.training.known = map[int]residentTrainingSample{478: {
			UnsafeUntil: w.now(), UnsafeLevel: e.char.Level, UnsafeLoadout: &prior,
		}}
		w.Rules.EncounterRate = 1
		if route, ok := w.residentNativeTrainingDestination(e); ok && route.script.ID == "giiru-forde-south-training" {
			t.Fatal("Danna should not choose the disconnected Forde south shore as its next training route")
		}
		w.seekResidentTraining(e)
		if strings.Contains(e.aiActor.goal, "福尔德南岸") {
			t.Fatal("the resident should only suggest reachable native training routes")
		}
		w.chooseResidentIntent(e)
		if r.intent.Goal != "team" || !w.stepResidentSelectedSkill(e) || e.party == nil || ally.party != e.party {
			t.Fatalf("expected an ordinary party with the capable resident nearby, intent=%+v", r.intent)
		}
		if w.residentRecentTrainingDanger(e, r.training.known[478]) {
			t.Error("the resident should reassess the training spot after gaining real party support")
		}
	})
}

func TestResidentDungeonRoutesUseNativeWarps(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		for _, route := range residentDungeons[:2] {
			x, y := 114, 662
			for _, waypoint := range route.approach {
				path := w.searchAIResidentPath(e, x, y, waypoint, 0)
				if len(path) == 0 {
					t.Errorf("%s: no route from (%d,%d) to %+v", route.name, x, y, waypoint)
					break
				}
				for _, dir := range path {
					x, y = x+MOVE[dir][0], y+MOVE[dir][1]
				}
			}
			warp, ok := w.game.WarpAt(fishingOutskirts, x, y)
			if !ok || warp.Free != "" || warp.ToFloor != route.floor {
				t.Errorf("%s: expected public entrance at (%d,%d)", route.name, x, y)
				continue
			}
			inside := *e
			inside.floor = warp.ToFloor
			if len(w.searchAIResidentPath(&inside, warp.ToX, warp.ToY, route.hunt, 0)) == 0 ||
				w.game.Battle.AreaAt(route.floor, route.hunt.x, route.hunt.y) == nil {
				t.Errorf("%s: entrance cannot reach a real encounter area", route.name)
			}
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 1
		e.noenemy = 1 // Keep the native movement test independent of encounter draws.
		for _, journey := range []struct{ level, target, x, y int }{
			{12, 11001, 114, 662}, {30, 10006, 114, 662}, {33, 10006, 633, 492},
			{36, 31401, 114, 662}, {38, 31401, 633, 492}, {38, 31401, 605, 465},
		} {
			w.placeOnFloor(e, fishingOutskirts, journey.x, journey.y, 0)
			p.resident.circuit = &fishingCircuit
			if journey.x == 633 {
				p.resident.circuit = &samugirCircuit
			}
			p.resident.trainingRoute, p.resident.path = nil, nil
			p.resident.retryTrainingRoute = time.Time{}
			p.resident.returning = false
			e.char.Level = journey.level
			e.char.HP, e.char.MP = -1, 100
			if journey.target == 31401 {
				now = now.Add(2 * time.Minute)
				for _, npc := range w.floors[fishingOutskirts] {
					if npc.npc != nil && npc.name == "坏心眼的愿藏" {
						w.npcEnemyLoop(npc)
					}
				}
				// Isolate navigation and the native bridge gate from battle balance.
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 60, 95, 65, 65
				pet := e.pets.Pets[0]
				pet.Level = 36
				pet.Vital, pet.Str, pet.Tgh, pet.Dex = 6000, 9500, 6500, 6500
				pet.HP = w.petMaxHP(pet)
				e.pets.Battle = 0
			}
			foughtBridge := false
			for range 900 {
				if e.floor == journey.target {
					break
				}
				now = now.Add(2 * time.Second)
				if e.fight != nil {
					if e.fight.room.npc == nil || e.fight.room.npc.name != "坏心眼的愿藏" {
						t.Errorf("unexpected battle while testing the native route")
						break
					}
					foughtBridge = true
					w.aiBattleCommands(e)
					w.tryResolve(e.fight.room)
					continue
				}
				if !w.travelAIResident(e) {
					break
				}
			}
			if e.floor != journey.target {
				t.Errorf("lv %d resident from (%d,%d) expected native floor %d; ended on %d at (%d,%d)", journey.level, journey.x, journey.y, journey.target, e.floor, e.x, e.y)
			}
			if journey.target == 31401 && !foughtBridge {
				t.Errorf("lv %d resident from (%d,%d) never fought the visible bridge guard", journey.level, journey.x, journey.y)
			}
		}
	})
}

func TestResidentUsesNativeRecallAndFeather(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 11001, 20, 38)
		r := p.resident
		r.returning = true
		home := w.elderPos(e)
		if !w.travelAIResident(e) || e.floor != home.Floor || e.x != home.X || e.y != home.Y {
			t.Error("resident did not return to its native record point")
		}
		feather := w.newItem(game.Items[13062])
		e.inv[data.EquipSlots] = feather
		w.placeOnFloor(e, 300, 528, 149, 0)
		r.nextTravel = time.Time{}
		if !w.travelAIResident(e) || e.floor != home.Floor || e.inv[data.EquipSlots] != feather {
			t.Fatal("return from Giiru should keep the feather when native recall succeeds")
		}
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots+1] = crystal
		w.placeOnFloor(e, 300, 528, 149, 0)
		r.nextTravel = time.Time{}
		if !w.travelAIResident(e) || e.floor != fishingVillage || e.inv[data.EquipSlots] != nil || e.inv[data.EquipSlots+1] != crystal {
			t.Fatal("a blocked recall should use the village feather and preserve the quest item")
		}
		e.inv[data.EquipSlots+1] = nil
		w.placeOnFloor(e, fishingOutskirts, 156, 628, 0)
		e.inv[data.EquipSlots] = w.newItem(game.Items[13042])
		if !w.useResidentFeather(e, nil) || e.floor != fishingVillage || e.inv[data.EquipSlots] != nil {
			t.Error("the matching one-use feather should go to its actual destination and be consumed")
		}
		r.nextTravel = time.Time{}
		e.inv[data.EquipSlots] = w.newItem(game.Items[13043])
		if w.useResidentFeather(e, nil) || e.inv[data.EquipSlots] == nil {
			t.Error("a feather for a different town must stay in the bag")
		}
	})
}

func TestResidentReachesNamidaThroughKoaoPass(t *testing.T) {
	w, _, game := setupWithGame(t, namidaRouteGame(t, false))
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 53, -1, 1000, 0
		if _, ok := w.residentNativeTrainingDestination(e); ok {
			t.Error("an unprepared pet should not qualify the resident for this expedition")
		}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 45, 10000
		pet.HP = w.petMaxHP(pet)
		e.noenemy = 1 // Isolate the native map, shop, and gate actions.
		now := w.now()
		w.now = func() time.Time { return now }
		d, ok := w.residentNativeTrainingDestination(e)
		if ok && d.script.Approach == "giiru-sea" {
			p.resident.training.known = map[int]residentTrainingSample{-31401: {
				UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
			}}
			d, ok = w.residentNativeTrainingDestination(e)
		}
		if !ok || d.script.ID != "jaruga-namida-training" {
			t.Errorf("expected a route around the recently unsafe sea entrance: %+v", d)
			return
		}
		prepareNamidaTeam(w, e, pet)
		for range 1800 {
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == d.script.Destination.Encounter || p.resident.returning {
				break
			}
			now = now.Add(2 * time.Second)
			if !stepNamidaTrip(w, e) {
				break
			}
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 996 || e.char.Gold != 800 || !w.hasItem(e, 2422) {
			t.Errorf("expected to buy one pass and reach the native encounter; got %d (%d,%d), %d coins, route %q step %d",
				e.floor, e.x, e.y, e.char.Gold, p.resident.nativeRouteID, p.resident.nativeRouteStep)
		}
	})
}

func TestResidentUsesNamidaShallowsBeforeDeeperRoute(t *testing.T) {
	// Without the old sea loyalty gate, Giiru would also open at Lv47 (#530).
	// Close it so this test keeps covering the Namida route choice and pass.
	for _, id := range []string{"giiru-forde-south-training", "giiru-danna-forde-return-training",
		"giiru-danna-training", "giiru-forde-training"} {
		withRouteRequirement(t, id, 101, 0)
	}
	w, _, game := setupWithGame(t, namidaRouteGame(t, false))
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 47, -1, 1000, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 38, 6000
		pet.HP = w.petMaxHP(pet)
		e.noenemy = 1
		now := w.now()
		w.now = func() time.Time { return now }
		d, ok := w.residentNativeTrainingDestination(e)
		if !ok || d.script.ID != "jaruga-namida-shallows-training" {
			t.Errorf("expected the accessible shallow route: %+v", d)
			return
		}
		prepareNamidaTeam(w, e, pet)
		for range 1800 {
			now = now.Add(2 * time.Second)
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == 921 || p.resident.returning || !stepNamidaTrip(w, e) {
				break
			}
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 921 || e.char.Gold != 800 || !w.hasItem(e, 2422) {
			t.Errorf("expected the real entrance shallows, map %d at (%d,%d), gold %d, goal %s, route step %d",
				e.floor, e.x, e.y, e.char.Gold, p.goal, p.resident.nativeRouteStep)
		}
	})
}

func TestResidentResumesNamidaReefAfterTheLastPublicGate(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, tearSeaFloor, 147, 72)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 58, -1, 70, 100
		e.inv[data.EquipSlots] = w.newItem(game.Items[2422])
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 54, 10000
		pet.HP = w.petMaxHP(pet)
		e.noenemy = 1
		now := w.now()
		w.now = func() time.Time { return now }
		d, ok := w.residentNativeTrainingDestination(e)
		if !ok || d.script.ID != "jaruga-namida-reef-training" {
			t.Errorf("expected reachable reef after the final gate, got %+v", d)
			return
		}
		for range 120 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.travelAIResident(e)
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == d.script.Destination.Encounter && !p.resident.returning {
				if e.char.Gold != 70 || !w.hasItem(e, 2422) {
					t.Error("resuming the last leg must not buy another pass")
				}
				return
			}
		}
		t.Errorf("did not reach the reef from the native landing: floor=%d (%d,%d), goal=%s", e.floor, e.x, e.y, p.goal)
	})
}

func TestResidentCanReachNamidaReefAfterAdultRiteWithoutPass(t *testing.T) {
	w, _, game := setupWithGame(t, namidaRouteGame(t, false))
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10202, 31, 15)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 58, -1, 1000, 50
		e.setEventDone(4)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 48, 10000
		pet.HP = w.petMaxHP(pet)
		pet.Level = 30
		pet.HP = w.petMaxHP(pet)
		if d, ok := w.residentNativeTrainingDestination(e); ok && d.script.ID == "jaruga-namida-reef-training" {
			t.Error("a pet far below the reef's monsters should not qualify for the reef expedition")
		}
		pet.Level = 58
		pet.HP = w.petMaxHP(pet)
		e.char.Gold = 199
		if d, ok := w.residentNativeTrainingDestination(e); ok && d.script.ID == "jaruga-namida-reef-training" {
			t.Error("a resident should not start the detour without money for the pass")
		}
		e.char.Gold = 1000
		e.noenemy = 1
		now := w.now()
		w.now = func() time.Time { return now }
		d, ok := w.residentNativeTrainingDestination(e)
		if !ok || d.script.ID != "jaruga-namida-reef-training" {
			t.Errorf("expected a suitable Lv.58 route after the adult rite, got %+v", d)
			return
		}
		collected := false
		if w.hasItem(e, waterBreathHerb) {
			t.Error("unexpected herb before departure")
			return
		}
		prepareNamidaTeam(w, e, pet)
		for range 2400 {
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area != nil && area.Index == 1025 || p.resident.returning {
				break
			}
			now = now.Add(2 * time.Second)
			if !stepNamidaTrip(w, e) {
				break
			}
			if e.floor == 200 && w.hasItem(e, waterBreathHerb) {
				collected = true
			}
		}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if !collected {
			t.Error("did not collect a breathing herb on shore")
		}
		if area == nil || area.Index != 1025 || e.char.Gold != 800 || !w.hasItem(e, 2422) || !e.eventDone(4) {
			t.Errorf("expected to backtrack, buy one pass and reach the reef; got %d (%d,%d), %d coins, step %d, goal %q",
				e.floor, e.x, e.y, e.char.Gold, p.resident.nativeRouteStep, p.goal)
		}
	})
}

func TestResidentGiiruTrainingAndNativeReturn(t *testing.T) {
	t.Run("FordeSouth", func(t *testing.T) { testResidentGiiruJourney(t, 45, 306, 0) })
	t.Run("Danna", func(t *testing.T) { testResidentGiiruJourney(t, 53, 478, 30108) })
	t.Run("Forde", func(t *testing.T) { testResidentGiiruJourney(t, 80, 607, 30703) })
}

func TestNativeTrainingRouteCatalogMatchesGame(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		for _, destination := range residentTrainingDestinations {
			route := destination.script
			if route == nil {
				continue
			}
			at := route.Destination.At
			area := game.Battle.AreaAt(route.Destination.Floor, at[0], at[1])
			if area == nil || area.Index != route.Destination.Encounter || area.ProbMax <= 0 {
				t.Errorf("%s: destination is no longer the expected native encounter area", route.ID)
			}
			for i, step := range route.Steps {
				point := step.At
				switch step.Action {
				case activities.RouteWalk:
					if !game.Tiles.Walkable(game.Floors[step.Floor], point[0], point[1]) {
						t.Errorf("%s step %d: waypoint is not walkable", route.ID, i+1)
					}
				case activities.RouteWarp:
					warp, ok := game.WarpAt(step.Floor, point[0], point[1])
					if !ok || warp.Free != "" || warp.ToFloor != step.To {
						t.Errorf("%s step %d: public warp does not match", route.ID, i+1)
					}
				case activities.RouteGate:
					if w.residentActivityNPC(activities.Route{Floor: step.Floor, At: point, To: step.To, Action: "gate"}) == nil {
						t.Errorf("%s step %d: native guard does not match", route.ID, i+1)
					}
				}
			}
		}
	})
}

func TestNativeRouteWildEscapeRespectsGameAndDestination(t *testing.T) {
	w, _, _ := setup(t)
	r := &aiResident{nativeRouteID: "giiru-danna-training"}
	e := &entity{floor: fishingOutskirts, aiActor: &aiActorProfile{resident: r}}
	fight := &fight{room: &battleRoom{}}
	if !w.residentEscapesWildEncounter(e, fight) {
		t.Error("should issue the native escape command for an incidental encounter")
	}
	fight.room.npc = &entity{}
	if w.residentEscapesWildEncounter(e, fight) {
		t.Error("should never treat a required NPC battle as a wild encounter")
	}
	fight.room.npc, fight.room.pvp = nil, true
	if w.residentEscapesWildEncounter(e, fight) {
		t.Error("should not automatically escape a player battle on behalf of the route")
	}
	fight.room.pvp = false
	w.Rules.NoEscapeFloors = append(w.Rules.NoEscapeFloors, 100)
	if w.residentEscapesWildEncounter(e, fight) {
		t.Error("should respect the native no-escape floors")
	}
	e.floor = 300
	fight.room.practiceArea = &data.EncountArea{Index: 478}
	if w.residentEscapesWildEncounter(e, fight) {
		t.Error("should fight on the destination's actual encounter tile even before route completion")
	}
}

func TestNativeRouteRetriesTransientFailureBeforeReporting(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31401, 12, 2)
		route := residentNativeRouteByID("giiru-danna-training")
		w.startResidentNativeRoute(e, route, 0)
		for attempt := 1; attempt < residentScriptRetries; attempt++ {
			w.retryResidentNativeRoute(e, route.Title, "临时挡路")
			r := p.resident
			if r.returning || r.nativeRouteID != route.ID || r.nativeRouteFailures != attempt || !r.nativeRouteRetry.After(w.now()) {
				t.Errorf("attempt %d should keep the script on the same step for another native search", attempt)
			}
		}
		w.retryResidentNativeRoute(e, route.Title, "临时挡路")
		if !p.resident.returning || p.resident.nativeRouteID != "" || p.resident.review != "" {
			t.Error("exhausted retries should return for supplies without requesting a model")
		}
		if last := p.history[len(p.history)-1]; last.Kind != "路线卡关" {
			t.Errorf("expected a route failure report, got %+v", last)
		}
	})
}

func testResidentGiiruJourney(t *testing.T, level, areaIndex, lastCave int) {
	t.Helper()
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level, e.char.Gold = level, 2000
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 72, 110, 72, 75
		pet := e.pets.Pets[0]
		pet.Level, pet.Str, pet.Tgh = 45, 9000, 6500
		pet.HP = w.petMaxHP(pet)
		e.pets.Battle = 0
		if areaIndex == 607 {
			// genout/wpm_300_118_171 requires LV>79 and ENDEV=4.
			if level < 80 {
				t.Fatal("invalid Forde owner level")
			}
			if _, ok := w.residentNativeTrainingDestination(e); ok {
				t.Error("Forde itinerary should wait for the native adult rite")
			}
			e.setEventDone(4)
		}
		e.noenemy = 1 // Test navigation and the visible bridge guard independently of random encounters.
		now := w.now()
		w.now = func() time.Time { return now }
		visited := make(map[int]bool)
		reportedScript := false
		// Keep the one-hour deadline and drive one native step per resident tick.
		for deadline := now.Add(time.Hour); !now.Add(residentStepGap).After(deadline); {
			now = now.Add(residentStepGap)
			visited[e.floor] = true
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
				continue
			}
			if e.floor == 300 && p.goal == "train" {
				break
			}
			if !w.travelAIResident(e) || p.resident.returning {
				t.Errorf("journey stopped at map %d (%d,%d) with goal %q, path destination %+v, island leg %d, visited %v",
					e.floor, e.x, e.y, p.goal, p.resident.destination, p.resident.nativeRouteStep, visited)
				return
			}
			if brief := residentNativeRouteStatus(p.resident); brief != nil && brief.Purpose != "" && brief.Step != "" {
				reportedScript = true
			}
		}
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if e.floor != 300 || area == nil || area.Index != areaIndex || p.goal != "train" ||
			!visited[31401] || !visited[40] || !visited[31301] || !visited[5000] || lastCave != 0 && !visited[lastCave] ||
			e.char.Gold != 1700 {
			t.Errorf("expected a paid native trip to training area %d, got map %d at (%d,%d), goal %q, funds %d, visited %v",
				areaIndex,
				e.floor, e.x, e.y, p.goal, e.char.Gold, visited)
			return
		}
		if !reportedScript || residentNativeRouteStatus(p.resident) != nil {
			t.Error("native route should report progress while running and clear it on arrival")
		}
		e.noenemy = 0
		for range 300 {
			now = now.Add(2 * time.Second)
			if e.fight != nil {
				break
			}
			w.travelAIResident(e)
		}
		if e.fight == nil {
			t.Error("resident walked the route but never started a native wild encounter")
		} else {
			for range 50 {
				if e.fight == nil {
					break
				}
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			}
			if e.fight != nil {
				t.Error("resident did not finish its first training battle")
				return
			}
		}
		e.noenemy = 1
		p.resident.returning = true
		home := w.elderPos(e)
		if !w.travelAIResident(e) || e.floor != home.Floor || e.x != home.X || e.y != home.Y {
			t.Error("resident should use its native record point for the resupply trip")
		}
	})
}

func TestResidentRecoversFromStalledFieldRoutes(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 514, 311)
		e.char.Level = 67
		e.noenemy = 1
		now := w.now()
		w.now = func() time.Time { return now }
		for _, start := range [][2]int{{514, 311}, {221, 466}, {188, 369}, {531, 331}} {
			w.placeOnFloor(e, fishingOutskirts, start[0], start[1], 0)
			p.resident.nextTravel = time.Time{}
			p.resident.training = residentTrainingTrial{}
			p.resident.lastMoved = time.Time{}
			p.resident.trainingRoute, p.resident.path = nil, nil
			p.resident.retryTrainingRoute = time.Time{}
			p.resident.returning = false
			for range 24 {
				now = now.Add(2 * time.Second)
				w.travelAIResident(e)
				if e.floor != fishingOutskirts || max(abs(start[0]-e.x), abs(start[1]-e.y)) >= 5 ||
					p.goal == "train" && !p.resident.lastMoved.Before(now) {
					break
				}
			}
			if e.floor == fishingOutskirts && (e.x == start[0] && e.y == start[1] || p.resident.lastMoved.IsZero()) {
				t.Errorf("resident was still stranded at live coordinate %v (now %d,%d, goal %q)", start, e.x, e.y, p.goal)
			}
		}
		w.placeOnFloor(e, 10202, 26, 5, 0)
		p.resident.nextTravel = time.Time{}
		p.resident.returning = true
		home := w.elderPos(e)
		if !w.travelAIResident(e) || e.floor != home.Floor || e.x != home.X || e.y != home.Y {
			t.Error("resident could not use the native record point from an unfamiliar floor")
		}
	})
}

func TestResidentPreservesRecallBlockingQuestItemAndWalksToKoaoClinic(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10202, 10, 8)
		e.char.Level, e.char.HP, e.char.Gold = 66, 1, 32077
		e.setEventDone(4)
		item := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = item
		if w.returnHome(e) {
			t.Error("the original game must reject recalling with the quest crystal")
			return
		}
		e.noenemy = 1
		r := p.resident
		r.returning = true
		now := w.now()
		w.now = func() time.Time { return now }
		for range 240 {
			if !r.returning {
				break
			}
			now = now.Add(2 * time.Second)
			w.travelAIResident(e)
		}
		hp, _ := w.maxHPMP(e)
		if r.returning || e.floor != 1100 || decisionHP(e.char.HP, hp) < 80 ||
			e.inv[data.EquipSlots] != item || e.char.Gold >= 32077 {
			t.Errorf("expected native clinic healing and the retained crystal, got map %d (%d,%d) HP=%d gold=%d goal=%q",
				e.floor, e.x, e.y, e.char.HP, e.char.Gold, p.goal)
		}
	})
}

func TestResidentReturnsFromForeignVillageToTrain(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 3300, 30, 25)
		e.char.Level = 41
		home := w.elderPos(e)
		w.seekResidentTraining(e)
		if e.floor != home.Floor || e.x != home.X || e.y != home.Y {
			t.Errorf("foreign village training advice left resident at %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentLeavesCrowdedGateUntilAnActualTrainingRouteOpens(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm, e.noenemy = 52, -1, 120, 100, 1
		pet := w.petAt(e, e.pets.Battle)
		// A capped, disloyal pet keeps the sea closed and cannot use Abu
		// practice while waiting. (Pet level alone no longer closes it, #530.)
		pet.Level, pet.LimitLevel, pet.VariableAI = 25, 25, -100000
		now := w.now()
		w.now = func() time.Time { return now }
		w.seekResidentTraining(e)
		for range 45 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentGateLayover(e)
		}
		trial := &p.resident.training
		door := p.resident.circuit.leaveVillage[p.resident.doorOffset]
		if e.floor != fishingVillage || !trial.gateLayover || max(abs(e.x-door.x), abs(e.y-door.y)) < 8 {
			t.Errorf("resident should wait inside away from the gate: map %d (%d,%d), %q", e.floor, e.x, e.y, p.goal)
		}
		pet.Level, pet.VariableAI, pet.LimitLevel = 40, 10000, 0
		pet.HP = w.petMaxHP(pet)
		now = now.Add(time.Minute)
		if w.stepResidentGateLayover(e) || trial.gateLayover {
			t.Error("a newly viable route should end the layover")
		}
	})
}

func TestResidentWalksBackToFishingVillageWhenTrainingOptionsFail(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 183, 601)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 58, -1, 2000, 1
		r := p.resident
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.LimitLevel = 25, 25
		loadout := w.residentTrainingLoadout(e)
		r.training.known = make(map[int]residentTrainingSample)
		for _, areas := range w.aiActors.training {
			for _, area := range areas {
				r.training.known[area.Index] = residentTrainingSample{UnsafeLoadout: &loadout, UnsafeUntil: now.Add(time.Hour)}
			}
		}
		door := r.circuit.returnVillage[r.doorOffset]
		path := w.searchAIResidentPath(e, e.x, e.y, door, 85)
		if len(path) <= 7 || len(path) > 85 {
			t.Errorf("expected a native return path in the middle distance, got %d steps", len(path))
			return
		}
		r.destination, r.path, r.pathFloor, r.pathX, r.pathY = door, path, e.floor, e.x, e.y
		if w.walkPublicResidentExitWithin(e, door, "只尝试短路径", len(path)-1) {
			t.Error("the exit walker accepted a cached path beyond its search limit")
			return
		}
		r.path = nil
		w.seekResidentTraining(e)
		for range len(path) + 5 {
			if e.floor == fishingVillage || !r.training.gateLayover {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentGateLayover(e)
		}
		if e.floor != fishingVillage || !r.training.gateLayover ||
			r.training.gateRecheck.Before(now.Add(45*time.Second)) {
			t.Errorf("expected native arrival and the existing village recheck: floor=%d goal=%s", e.floor, p.goal)
		}
	})
	if w.Panics() != 0 {
		t.Error("native retreat panicked")
	}
}

func TestResidentCanReachSeaRouteWithLowMP(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 148, 656)
		e.char.Level, e.char.MP = 42, 1
		e.char.HP, _ = w.maxHPMP(e)
		if e.pets.Battle < 0 || e.pets.Pets[e.pets.Battle] == nil {
			t.Error("resident missing its starter pet")
			return
		}
		pet := e.pets.Pets[e.pets.Battle]
		pet.Level = 32
		pet.HP = w.petMaxHP(pet)
		if !w.travelAIResident(e) || p.resident.trainingRoute == nil || p.resident.trainingRoute.floor != 31401 {
			t.Error("healthy fighter with a healthy pet should depart for sea using regular attacks")
		}
	})
}

func TestResidentTrainingTeamStaysTogetherPastFiveMinutesOfRealTravel(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		q := w.aiActors.profiles[aiCompanionProfiles+1]
		e := w.placeAIActor(p, fishingOutskirts, 148, 656)
		ally := w.placeAIActor(q, fishingOutskirts, 149, 656)
		for _, member := range []*entity{e, ally} {
			member.char.Level, member.char.HP, member.char.Charm, member.char.Gold = 42, -1, 100, 5000
			pet := w.petAt(member, member.pets.Battle)
			pet.Level, pet.VariableAI = 33, 10000
			pet.HP = w.petMaxHP(pet)
			member.noenemy = 1
		}
		original := ally.pets.Battle
		current := w.petAt(ally, original)
		backup := *current
		slot := ally.pets.free()
		ally.pets.Pets[slot] = &backup
		// The stronger current pet misses the sea gate on health (pet level
		// is no longer a gate, #530), so the healthy backup must step in.
		current.Level, current.Str = 29, 20000
		current.HP = w.petMaxHP(current) * 7 / 10
		if !w.setResidentIntent(e, "team", "一起走到海洞") || !w.residentSocialStep(e) || ally.party != e.party {
			t.Fatal("could not start an ordinary resident team")
		}
		if !w.residentReadyForSea(e) || ally.pets.Battle != original {
			t.Fatal("the route estimate should see the follower's backup without changing its current battle pet")
		}
		originalDeadline := p.resident.residentTeamUntil
		for range 210 {
			now = now.Add(1600 * time.Millisecond)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.expireResidentTrainingTeam(e, now)
			if e.party == nil {
				t.Fatalf("team split during the validated walk at (%d,%d)", e.x, e.y)
			}
			w.travelAIResident(e)
		}
		if !now.After(originalDeadline) || !p.resident.residentTeamUntil.After(now) ||
			p.resident.trainingRoute == nil || p.resident.trainingRoute.floor != 31401 ||
			ally.pets.Battle != slot || chebyshev(e, ally) > 1 || max(abs(e.x-148), abs(e.y-656)) < 80 {
			t.Fatal("expected the team to renew only after progressing together toward the real sea route")
		}
		now = p.resident.residentTeamUntil
		w.expireResidentTrainingTeam(e, now)
		if e.party != nil || ally.party != nil {
			t.Fatal("a stalled team should split on the next agreed deadline")
		}
	})
}

func TestResidentUsesFreePetClinicWhenBroke(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level, p.char.Gold, p.char.HP = 35, 0, 1
		e := w.placeAIActor(p, fishingClinic, 11, 9)
		pet := e.pets.Pets[0]
		pet.HP = 1
		w.residentClinic(e)
		if pet.HP <= 1 || e.char.HP != 1 || e.char.Gold != 0 {
			t.Errorf("free native pet treatment changed the wrong resources: pet hp=%d, player hp=%d, gold=%d", pet.HP, e.char.HP, e.char.Gold)
		}
	})
}

func TestResidentDoesNotRepaySameGateAfterAbortedTrip(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		danna, forde := residentNativeRouteByID("giiru-danna-training"), residentNativeRouteByID("giiru-forde-training")
		p := w.aiActors.profiles[aiCompanionProfiles]
		step := danna.Steps[1]
		gate := w.residentActivityNPC(activities.Route{Floor: step.Floor, At: step.At, To: step.To, Action: "gate"})
		if gate == nil {
			t.Error("expected the native sea passage tollkeeper")
			return
		}
		e := w.placeAIActor(p, step.Floor, gate.x-1, gate.y)
		e.char.Level, e.char.Gold = 68, 2000
		w.startResidentNativeRoute(e, danna, 1)
		if !w.useResidentNativeRouteGate(e, gate, step.To, danna.Title) || e.floor != step.To || e.char.Gold != 1700 {
			t.Errorf("initial ordinary crossing failed: floor %d, balance %d", e.floor, e.char.Gold)
			return
		}
		saved := w.aiActorSnapshot(e, e.char)
		if !w.now().Before(saved.NativeRouteFees[residentRouteFeeKey(forde)]) {
			t.Error("the paid approach should be saved and shared by the two routes")
		}
		w.placeOnFloor(e, step.Floor, gate.x-1, gate.y, 0)
		w.talkNPC(e, gate)
		if e.window == nil || e.window.seq != seqWarpMan {
			t.Error("expected the legacy dialog to receive a normal native quote")
			return
		}
		w.npcWindowReply(e.id, gate.id, seqWarpMan, BtnYes, "")
		if e.floor != step.Floor || e.char.Gold != 1700 {
			t.Error("the original NPC dialog must also reject an immediate second charge")
		}
		w.startResidentNativeRoute(e, forde, 1)
		w.useResidentNativeRouteGate(e, gate, step.To, forde.Title)
		if e.floor != step.Floor || e.char.Gold != 1700 || !p.resident.returning {
			t.Errorf("returning to the same tollkeeper should not pay again: floor %d, balance %d", e.floor, e.char.Gold)
		}
	})
}

func TestResidentBuysFordeFeatherAndResumesNativeTrainingRoute(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.Charm, e.char.Gold, e.char.HP = 48, 80, 4000, -1
		e.inv = &inventory{}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex = 38, 6000, 6500, 6200, 6200
		pet.VariableAI = 0
		pet.HP = w.petMaxHP(pet)
		r := p.resident
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(25 * time.Minute), UnsafeLevel: 48, UnsafeParty: 1,
		}}
		w.Rules.EncounterRate = 1
		if w.takeResidentFordeFeather(e) || e.char.Gold != 4000 {
			t.Error("the expensive shortcut should leave a resident with limited capital alone")
			return
		}
		e.char.Gold = 30000
		offer := w.residentFeatherOffer(e, e.floor, fordeFeather, e.char.Gold)
		if offer.shop == nil || offer.good.price != 7500 {
			t.Errorf("expected the ordinary fishing village feather at the native price: %+v", offer)
			return
		}
		e.noenemy = 1
		for range 950 {
			now = now.Add(500 * time.Millisecond)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			// The feather purchase is the shared resupply script, which the
			// resident steps before the rest of its plan.
			if !w.stepResidentSharedAssist(e) {
				w.travelAIResident(e)
			}
			if e.floor == 300 && r.training.assigned {
				if area := game.Battle.AreaAt(e.floor, e.x, e.y); area == nil || area.Index != r.training.area ||
					r.training.area != 478 || e.char.Gold != 22500 || w.hasItem(e, offer.good.def.ID) {
					t.Errorf("expected the real Danna encounter and one consumed feather: floor=%d (%d,%d), area=%d, gold=%d",
						e.floor, e.x, e.y, r.training.area, e.char.Gold)
				}
				return
			}
		}
		t.Errorf("the resident did not resume the native route: floor=%d (%d,%d), gold=%d, goal=%s", e.floor, e.x, e.y, e.char.Gold, p.goal)
		for _, line := range p.history {
			t.Log(line.Kind, line.Text)
		}
	})
}

func TestResidentDoesNotRebuyFordeFeatherAfterPetClinicWithoutImprovement(t *testing.T) {
	t.Run("clinic", func(t *testing.T) { testFordeFeatherRisk(t, false, false) })
	t.Run("shared-clinic", func(t *testing.T) { testFordeFeatherRisk(t, true, true) })
	t.Run("shared-defeat", func(t *testing.T) { testFordeFeatherRisk(t, true, false) })
}
func testFordeFeatherRisk(t *testing.T, shared, clinic bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 91, 90)
		e.char.Level, e.char.Charm, e.char.Gold, e.char.HP = 48, 80, 30_000, -1
		e.inv = &inventory{}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex = 38, 6000, 6500, 6200, 6200
		pet.VariableAI = 0
		pet.HP = w.petMaxHP(pet)
		r := e.aiActor.resident
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(2 * time.Hour), UnsafeLevel: 48, UnsafeParty: 1,
		}}
		w.Rules.EncounterRate = 1
		offer := w.residentFeatherOffer(e, e.floor, fordeFeather, e.char.Gold)
		if offer.good.def == nil {
			t.Fatal("missing native feather offer")
		}
		e.inv[data.EquipSlots] = w.newItem(offer.good.def)
		if !w.takeResidentFordeFeather(e) || e.floor != 5000 || r.fordeShortcutLoadout == nil {
			t.Fatal("expected departure using the real feather")
		}
		if shared {
			w.EnableResidentGoalSegments()
			e.noenemy = 1
			route := residentNativeRouteByID(r.nativeRouteID)
			initial := r.fordeShortcutLoadout
			for range 250 {
				now = now.Add(time.Second)
				w.travelAIResident(e)
				if r.sharedAssist != nil {
					break
				}
			}
			if r.sharedAssist == nil || r.nativeRouteID != "" || route == nil || r.fordeShortcutLoadout != nil {
				t.Errorf("feather handoff failed floor=%d id=%s", e.floor, r.nativeRouteID)
				return
			}
			if clinic {
				pet.HP = 1
				w.pausePlayerAssistTaskFor(e, assistReasonPetHP, "clinic")
			} else {
				checkGiiruLoss(t, w, e, route.Destination.Encounter, false)
			}
			w.stepResidentSharedAssist(e)
			if clinic && !r.returning {
				t.Error("expected clinic return after handback")
			}
			if r.training.known[residentFordeApproachKey].UnsafeLoadout != initial {
				t.Error("lost feather build")
			}
			e.char.HP = -1
			e.noenemy = 0
		} else {
			pet.HP = 1
			w.prepareAIResident(e)
			if !r.returning || r.training.known[residentFordeApproachKey].UnsafeLoadout == nil {
				t.Fatal("the forced trip to the clinic should store the original loadout")
			}
		}
		w.travelAIResident(e)
		w.warpTo(e, fishingVillage, 91, 90)
		r.returning = false
		pet.HP = w.petMaxHP(pet)
		now = now.Add(30 * time.Minute)
		if w.takeResidentFordeFeather(e) || e.char.Gold != 30_000 {
			t.Fatal("full health and elapsed time should not authorize another purchase")
		}
		pet.Str += 3000
		if !w.takeResidentFordeFeather(e) {
			t.Fatal("a meaningful combat improvement should allow reconsidering the route")
		}
	})
}

func TestResidentTakesNativeReefRouteFromSamugir(t *testing.T) {
	w, _, game := setupWithGame(t, namidaRouteGame(t, false))
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		r.circuit = &samugirCircuit
		e := w.placeAIActor(p, fishingOutskirts, 637, 493)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 58, -1, 1000, 0
		original := e.pets.Battle
		pet := w.petAt(e, original)
		// Both pets can survive Kinzo. The veteran remains stronger,
		// while only the reserve meets the reef's level requirement.
		prepareNamidaTeam(w, e, pet)
		backup := *pet
		slot := e.pets.free()
		e.pets.Pets[slot] = &backup
		pet.Level, pet.Str, pet.VariableAI = 35, 20000, 10000
		pet.HP = w.petMaxHP(pet)
		backup.Level, backup.VariableAI = 58, 10000
		backup.HP = w.petMaxHP(&backup)
		e.noenemy = 1
		now := w.now()
		w.now = func() time.Time { return now }
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		}}
		reef := residentNativeRouteByID("jaruga-namida-reef-training")
		if w.residentBattlePetValue(e, pet)*100 < w.residentBattlePetValue(e, &backup)*115 {
			t.Fatal("fixture must favor the original pet in ordinary combat decisions")
		}
		e.pets.Standby |= 1 << slot
		if w.residentRoutePetSlot(e, reef) >= 0 {
			t.Error("a pet on standby cannot qualify")
		}
		e.pets.Standby &^= 1 << slot
		e.pets.Ride = slot
		if w.residentRoutePetSlot(e, reef) >= 0 {
			t.Error("a mounted pet cannot qualify")
		}
		e.pets.Ride = -1
		backup.VariableAI = -9500 // below the safe battle line of 20 (#633)
		if w.residentRoutePetSlot(e, reef) >= 0 {
			t.Error("a pet below route loyalty cannot qualify")
		}
		backup.VariableAI, backup.HP = 10000, 1
		if w.residentRoutePetSlot(e, reef) >= 0 {
			t.Error("an injured pet cannot qualify")
		}
		backup.HP = w.petMaxHP(&backup)
		d, ok := w.residentNativeTrainingDestination(e)
		if !ok || d.script != reef || e.pets.Battle != original {
			t.Fatalf("should plan the reef route with the reserve before changing combat pet: %+v, slot=%d", d, e.pets.Battle)
		}
		visitedKoao := false
		for range 2400 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			w.improveResidentBattlePet(e)
			if r.returning || !stepNamidaTrip(w, e) {
				break
			}
			if e.pets.Battle != slot {
				t.Fatalf("expected the suitable reserve to remain active en route, slot=%d", e.pets.Battle)
			}
			visitedKoao = visitedKoao || e.floor == 1100
			if area := game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.Index == 1025 {
				if !visitedKoao || !w.hasItem(e, 2422) || e.char.Gold != 800 {
					t.Errorf("expected a native village crossing and one paid pass: Koao=%t gold=%d", visitedKoao, e.char.Gold)
				}
				return
			}
		}
		t.Errorf("expected native Samugir route to the reef: map=%d (%d,%d) gold=%d goal=%q", e.floor, e.x, e.y, e.char.Gold, p.goal)
	})
}

func TestResidentQuestRetreatUsesLocalSeaClinic(t *testing.T) {
	for _, route := range []struct {
		name                               string
		floor, x, y, village, clinic, item int
		escapeOnly                         bool
	}{
		{"Forde", 300, 328, 376, 5000, 5005, 2517, false},
		{"Danna ridge", 30101, 61, 65, 5100, 5105, 2517, true},
		{"Chinui", 40, 10, 1, 6000, 6005, 2507, false},
	} {
		t.Run(route.name, func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				e := w.placeAIActor(p, route.floor, route.x, route.y)
				e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 52, 20, 2000, 1
				p.resident.returning = true
				e.setEventNow(31)
				clear(e.inv[:])
				questItem := w.newItem(game.Items[route.item])
				e.inv[data.EquipSlots] = questItem
				if w.returnHome(e) {
					t.Error("fixture must be blocked from using the record point")
					return
				}
				now := w.now()
				w.now = func() time.Time { return now }
				visited := false
				for range 1800 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
					w.stepAIResident(e)
					visited = visited || e.floor == route.clinic
					if route.escapeOnly && e.floor != route.floor && p.goal != "随身物品限制回记录点，等待安全撤离" {
						break
					}
					if visited && !p.resident.returning {
						break
					}
				}
				if route.escapeOnly {
					if e.floor == route.floor || e.inv[data.EquipSlots] != questItem || !e.eventNow(31) ||
						p.goal == "随身物品限制回记录点，等待安全撤离" {
						t.Errorf("quest-item retreat stalled on the Danna ridge: floor=%d (%d,%d) goal=%q", e.floor, e.x, e.y, p.goal)
					}
					return
				}
				if !visited || e.floor != route.village || p.resident.returning ||
					e.char.HP == 20 || e.char.Gold >= 2000 ||
					e.inv[data.EquipSlots] != questItem || !e.eventNow(31) {
					t.Errorf("retreat did not finish through the local clinic: floor=%d (%d,%d) hp=%d paid=%d goal=%q", e.floor, e.x, e.y, e.char.HP, 2000-e.char.Gold, p.goal)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("the clinic replay panicked")
			}
		})
	}
}

func TestResidentWisdomCrystalClinicRoundTrip(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 200, 517, 766)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 30, 1, 2000, 1
		p.resident.returning = true
		p.resident.namidaRetreatStep = 11
		e.setEventNow(31)
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		for slot := data.EquipSlots + 1; slot < data.ItemSlots; slot++ {
			e.inv[slot] = w.newItem(game.Items[1249])
		}
		now := w.now()
		w.now = func() time.Time { return now }
		visited := false
		for range 400 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentCrystalClinic(e)
			visited = visited || e.floor == wuliClinicFloor
			if visited && e.floor == 200 {
				break
			}
		}
		if !visited || e.floor != 200 || p.resident.returning || p.resident.namidaRetreatStep != 0 ||
			e.char.HP == 1 || e.char.Gold >= 2000 ||
			e.inv[data.EquipSlots] != crystal || !e.eventNow(31) || w.freeBagSlots(e) != 0 {
			t.Errorf("clinic round trip: visited=%t floor=%d hp=%d gold=%d", visited, e.floor, e.char.HP, e.char.Gold)
		}
	})
}

func TestResidentOnlyOffersJarugaRoutesWithANativeNextStep(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 200, 570, 377)
		e.char.Level, e.char.HP, e.char.Charm, e.char.Gold = 55, -1, 100, 15000
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 53, 10000
		pet.HP = w.petMaxHP(pet)
		paper := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = paper
		e.setEventNow(31)
		var checks []residentStallAttempt
		if route, ok := w.inspectResidentNativeTraining(e, &checks); ok {
			t.Fatalf("the Jiajia landing should not offer an unconnected route: %q", route.name)
		}
		reason := false
		for _, check := range checks {
			reason = reason || check.Direction == "加鲁卡泪之海海底" &&
				strings.Contains(check.Result, "接不上这条路线的下一段原生入口")
		}
		if !reason {
			t.Errorf("expected the disconnected-route reason among %v", checks)
		}
		if p.resident.returning || !p.resident.retryTrainingRoute.IsZero() || e.inv[data.EquipSlots] != paper || !e.eventNow(31) {
			t.Error("checking the route should preserve the crystal and avoid starting a failed trip")
		}

		w.placeOnFloor(e, 200, 480, 505, 0)
		if route, ok := w.residentNativeTrainingDestination(e); !ok || route.script.ID != "jaruga-namida-training" {
			t.Errorf("an established native road should continue to offer Namida, got %q", route.name)
		}
	})
}

// Restore the same shore supply as saserver, without changing gameOnce.
// The support assembly also exercises transport from the fishing pack.
func namidaRouteGame(t *testing.T, transport bool) *data.Game {
	t.Helper()
	base := testWorldGame(t)
	if !transport && slices.ContainsFunc(base.NPCs[200], data.NPC.IsTearSeaFisher) {
		return base
	}
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("base data lacks the shore fisherman; set STONEAGE_FISHING_AREA_TEST_DATA")
	}
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if transport {
		if err := game.ApplyFishingArea(pack); err != nil {
			t.Fatal(err)
		}
	}
	if err := game.RestoreTearSeaFisher(pack); err != nil {
		t.Fatal(err)
	}
	return game
}
