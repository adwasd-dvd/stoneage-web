package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentBuildPrefersUsableGrowthAndDeduplicatesMilestones(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingElderHouse, 20, 16)
		old := e.pets.Pets[e.pets.Battle]
		strong := *old
		strong.Str += 2000
		strong.HP = w.petMaxHP(&strong)
		strong.addVariableAI(10000)
		slot := w.addPet(e, &strong)
		strong.Away = true
		w.improveResidentBattlePet(e)
		if e.pets.Battle == slot {
			t.Error("equipped a pet away delivering mail")
		}
		strong.Away = false
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot {
			t.Error("did not use the stronger healthy, loyal pet")
		}
		if !w.awardResidentMilestone(e, "challenge:fixture", 20) ||
			w.awardResidentMilestone(e, "challenge:fixture", 20) ||
			w.aiActorSnapshot(e, e.char).Milestones["challenge:fixture"] != 20 {
			t.Error("challenge points did not survive a save or could be credited twice")
		}
	})
	if residentGearValue(12, -12, 0, 0, false) >= residentGearValue(7, 0, 0, 0, false) {
		t.Error("an unbalanced weapon should not outrank a balanced one")
	}
	built := (residentTrainingScore{PetLevels: 4, PetDowns: 1}).settle(2 * time.Minute)
	if built.PerMinute != 2.5 {
		t.Errorf("pet growth should be capped and pet defeats should cost points: %+v", built)
	}
}

func TestFixedCampaignKeepsYearBeastSelectedDuringPracticeTravel(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:shell"
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Charm = 52, -1, 100
		w.Rules.ShareExp = true
		veteran := w.petAt(e, e.pets.Battle)
		veteran.Level, veteran.Rank, veteran.HP = 48, 5, w.petMaxHP(veteran)
		veteran.Vital, veteran.Str, veteran.Tgh, veteran.Dex = 4600, 5400, 4200, 5100
		yearBeast := w.petFromEnemy(game.Battle.Enemies[1797])
		yearBeast.Owner, yearBeast.Level, yearBeast.GetLevel = e.char.ID, 6, 1
		yearBeast.Vital, yearBeast.Str, yearBeast.Tgh, yearBeast.Dex = 1859, 3106, 1999, 2379
		yearBeast.Alloc, yearBeast.Rank, yearBeast.ModAI = [4]int{28, 45, 28, 35}, 0, 350
		yearBeast.VariableAI = 10000
		yearBeast.Born = &[4]int{1120, 1960, 1280, 1480}
		yearBeast.HP = w.petMaxHP(yearBeast)
		const slot = 4
		e.pets.Pets[slot] = yearBeast
		p.resident.intent = residentIntent{Goal: "pet", Until: w.now().Add(time.Minute)}
		p.resident.practicePet, p.resident.previousBattlePet = yearBeast, veteran
		e.pets.Battle = slot
		if w.residentPetPracticeOffer(e) != slot {
			t.Fatal("the issued year-beast should have a valid supervised practice offer")
		}
		e.floor = 100 // The practice goal may momentarily route through a connected region.
		w.improveResidentBattlePet(e)
		if e.pets.Battle != slot || p.resident.practicePet != yearBeast {
			t.Error("normal combat scoring switched away from the year-beast during its committed practice plan")
		}
	})
}

func TestResidentQualityPlansAndEarnedItems(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		for i, target := range []int{80, 120, 130} {
			p := w.aiActors.profiles[aiCompanionProfiles+i]
			e := &entity{aiActor: p}
			e.char.Level = 80
			if got := residentRebirthTarget(e); got != target {
				t.Errorf("rebirth target = %d, want %d", got, target)
			}
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingElderHouse, 20, 16)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		const slot = data.EquipSlots
		e.inv[slot] = w.newItem(game.Items[18543])
		before := e.char.Vital + e.char.Str + e.char.Tgh + e.char.Dex
		if !w.useResidentBlessing(e) || e.inv[slot] != nil || e.char.Vital+e.char.Str+e.char.Tgh+e.char.Dex != before+1 {
			t.Error("earned hero blessing did not add its one native point")
		}
		bag := &petBag{Battle: 0, Ride: -1}
		bag.Pets[0] = &Pet{TempNo: transPetRebel, Level: 79, HP: 20}
		bag.Pets[1] = &Pet{TempNo: 2, Level: 15, HP: 20}
		chooseAIActorBattlePet(bag, true, &e.char)
		if bag.Battle != 1 {
			t.Error("resident did not reserve its level-79 Marefia")
		}
	})
}

func TestResidentTradeRewardsAvoidRoundTrips(t *testing.T) {
	var merit residentTradeMerit
	now := time.Now()
	for i, call := range []struct {
		key   string
		sells bool
		want  int
	}{
		{"a", true, 2}, {"a", true, 0}, {"a", false, 0}, {"b", true, 2}, {"a", true, -4},
	} {
		if got := merit.settled(call.key, call.sells, now.Add(time.Duration(i)*time.Second)); got != call.want {
			t.Errorf("trade %d returned %d, want %d", i, got, call.want)
		}
	}
	if merit.Points != 0 || merit.settled("a", false, now.Add(6*time.Minute)) != 2 {
		t.Error("trade scores did not expire or accumulate correctly")
	}
}

func TestResidentMayAcceptEarlyNativeRebirth(t *testing.T) {
	w, _, _ := setup(t)
	n := transNPC(t, w)
	client := &fakeClient{}
	var id int
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles+2]
		e := w.spawnAIActor(p, n, 1)
		if e == nil {
			t.Error("could not place resident at the spirit king")
			return
		}
		id, e.client = e.id, client
		e.char.Level, e.char.Points = 80, 0
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		enemy := w.game.Battle.Enemies[1373]
		w.addPet(e, w.petFromEnemy(enemy))
	})
	if id == 0 {
		t.Fatal("missing resident")
	}
	client.take()
	w.Talk(id, n.id)
	win := transWin(t, client, "帖拉所依朵来到我这里")
	w.NpcWindowReply(id, n.id, win.Seq, BtnNext, "")
	win = transWin(t, client, "下定决心要进行转生")
	w.NpcWindowReply(id, n.id, win.Seq, BtnOK, "")
	w.Do(func() {
		if e := w.players[id]; e.char.Level != 1 || e.char.Trans != 1 {
			t.Errorf("an eligible resident preferring 130 could not rebirth at 80: Lv.%d, rebirths %d", e.char.Level, e.char.Trans)
		}
	})
}

func TestResidentChoosesAndExecutesCharacterRebirthScript(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the native script catalog")
	}
	w, _, game := setup(t)

	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles+2]
		e := w.placeAIActor(p, spiritKingFloor, 29, 57)
		if e == nil {
			t.Error("missing native arrival near the spirit king")
			return
		}
		e.char.Level, e.char.Points, e.char.HP, e.char.MP, e.char.Gold = 80, 0, -1, 0, 5000
		if _, ok := w.residentScriptStart(e, &residentRebirthScript); ok {
			t.Error("the script should require the real rebirth prerequisites")
		}
		assertTrainingFallback := func() {
			t.Helper()
			ranking := w.rankResidentActions(e, w.residentDecisionState(e))
			for _, bid := range ranking {
				if bid.Script == residentRebirthScript.ID {
					t.Errorf("Lv.%d: ineligible resident offered rebirth", e.char.Level)
				}
			}
			if best := ranking[0]; best.Goal != "train" && best.Goal != "explore" {
				t.Errorf("Lv.%d: expected a training or exploration intent, got %+v", e.char.Level, best)
			}
		}
		assertTrainingFallback()
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		w.addPet(e, w.petFromEnemy(game.Battle.Enemies[1373]))
		for _, level := range []int{69, 70, 79} {
			e.char.Level = level
			assertTrainingFallback()
		}
		e.char.Level, e.char.Points = 80, 8
		slot := e.pets.free()
		e.pets.Pets[slot] = &Pet{TempNo: transPetRebel, Level: 79}
		if _, ok := w.residentScriptStart(e, &residentRebirthScript); ok {
			t.Error("the character rebirth script must not enter pet rebirth dialogue")
		}
		e.pets.Pets[slot] = nil
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(p.resident.intent)
		if bid.Script != residentRebirthScript.ID || !w.stepResidentSelectedSkill(e) {
			t.Errorf("eligible resident should select the executable rebirth script: %+v", bid)
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 160 {
			now = now.Add(time.Second)
			if p.resident.script == nil {
				break
			}
			w.stepResidentScript(e)
		}
		t.Logf("ended on floor %d at (%d,%d), busy=%v", e.floor, e.x, e.y, e.busy())
		outcome := p.resident.scriptExperience[residentRebirthScript.ID]
		if e.char.Level != 1 || e.char.Trans != 1 || e.floor == spiritKingFloor || !outcome.Useful || outcome.Rebirths != 1 ||
			p.resident.milestones["character-rebirth:1"] != 35 ||
			transFindPet(e, func(pet *Pet) bool { return pet.TempNo == transGuardians[0] }) >= 0 {
			t.Errorf("expected native rebirth, return to the village and an observed outcome, got Lv.%d/#%d floor %d script %+v goal %q",
				e.char.Level, e.char.Trans, e.floor, outcome, p.goal)
		}
	})
}
