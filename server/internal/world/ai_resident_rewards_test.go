package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentQuestChoiceValuesRelevantPetAndTime(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		ref := residentPetReferences["布鲁顿"]
		if ref.Growth[1] < 2 || !strings.Contains(ref.Where, "五兄弟") {
			t.Errorf("wrong public reference: %+v", ref)
		}
		plan := activities.Plan{ID: "five-brothers", Title: "五兄弟之谜", Reward: activities.Reward{
			Pets: []string{"布鲁顿"}, Minutes: 15,
		}}
		state := residentDecisionState{Level: 54, HP: 100, PetHP: 100}
		step := activities.Step{Target: activities.Route{At: activities.Point{e.x, e.y}}}
		need := w.residentQuestOpportunity(e, plan, step, state)
		pet := w.petAt(e, e.pets.Battle)
		pet.Name, pet.Level = "布鲁顿", 54
		state.PetLevel = pet.Level
		redundant := w.residentQuestOpportunity(e, plan, step, state)
		step.Phase = "submit"
		ready := w.residentQuestOpportunity(e, plan, step, state)
		if need.value <= redundant.value || ready.value <= redundant.value ||
			!strings.Contains(need.reason, "布鲁顿") || !strings.Contains(need.reason, "分钟") || strings.Contains(need.reason, w.game.Items[0].Name) {
			t.Errorf("expected relevance and remaining time to affect the decision: %+v %+v %+v", need, redundant, ready)
		}
	})
}

func TestResidentRewardUsesARealBuybackQuoteForSpareGear(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level = 80
		state := residentDecisionState{Reserve: 120}
		for _, def := range g.Items {
			slot := data.EquipSlot(def.Type)
			if slot < 0 || slot == data.SlotDeco1 || !def.CanPetMail || def.MagicID >= 0 || def.UseFunc != "" ||
				def.AttachFunc != "" || def.DetachFunc != "" || w.residentBuybackQuote(e, def) <= 0 {
				continue
			}
			original := e.inv[slot]
			e.inv[slot] = w.newItem(def)
			e.inv[slot].Mods[data.ModDef] = 500
			value, detail := w.residentRewardGearValue(e, def, state)
			e.inv[slot] = original
			if value <= 0 || !strings.Contains(detail, "收购报价") {
				t.Errorf("an NPC quote should value redundant gear %s: %g %s", def.Name, value, detail)
			}
			return
		}
		t.Error("the native village should have a buyer for at least one ordinary equipment item")
	})
}

func TestResidentScriptRecordsActualRewardsAndSpentGold(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		now := w.now()
		w.now = func() time.Time { return now }
		e.char.Gold = 1000
		program := &activities.Script{ID: "rewarded-flow", Title: "奖励实测", Category: "任务"}
		w.startResidentScript(e, program)
		now = now.Add(2 * time.Minute)
		e.char.Gold -= 65
		ok, _ := w.exAddItems(e, "1206")
		if !ok {
			t.Error("expected real reward delivery")
			return
		}
		w.finishResidentScript(e, "试跑结束", true)
		o := p.resident.scriptExperience[program.ID]
		if !o.Useful || o.Gold != -65 || o.Seconds != 120 || !slices.Contains(o.ItemIDs, 1206) {
			t.Errorf("did not reflect the run's realized cost and reward: %+v", o)
		}
		w.startResidentScript(e, program)
		w.placeOnFloor(e, fishingElderHouse, 18, 18, 0)
		w.finishResidentScript(e, "只换了地图", true)
		if p.resident.scriptExperience[program.ID].Useful {
			t.Error("a quest should not look profitable simply because it changed maps")
		}
	})
}

func TestResidentPicksLessCostlyScriptForSameMeasuredReward(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level = 30
		e.char.MP = 100
		e.char.Gold = 3000
		now := w.now()
		w.now = func() time.Time { return now }
		costly := &activities.Script{ID: "a-costly", Title: "交材料路线", Category: "任务"}
		cheap := &activities.Script{ID: "z-cheap", Title: "直接领路线", Category: "任务"}
		at := activities.Point{e.x, e.y}
		w.aiActors.scriptStarts = make(map[int][]residentScriptEntry)
		w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{{program: costly, anchor: at, trial: true}, {program: cheap, anchor: at, trial: true}}
		original := *e.inv
		e.inv[9] = w.newItem(game.Items[11881])
		w.startResidentScript(e, costly)
		now = now.Add(2 * time.Minute)
		e.inv[9] = nil
		if ok, _ := w.exAddItems(e, "1206"); !ok {
			t.Error("could not grant the native reward")
			return
		}
		w.finishResidentScript(e, "交付结束", true)
		if o := p.resident.scriptExperience[costly.ID]; o.InputValue <= 0 {
			t.Error("removed material must appear as the cost of the script")
		}
		*e.inv = original
		w.startResidentScript(e, cheap)
		now = now.Add(2 * time.Minute)
		w.exAddItems(e, "1206")
		w.finishResidentScript(e, "交付结束", true)
		*e.inv = original
		now = now.Add(21 * time.Minute)
		if best, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); best != cheap {
			t.Errorf("expected cheaper route for the same measured reward, got %+v", best)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world recovered panic during script selection")
	}
}

func TestResidentTransportRequiresAReachableQuestAtArrival(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.MP, e.char.Gold = 42, 100, 15000
		def := game.Items[13064]
		if def == nil || def.UseFunc != "ITEM_useWarp" || def.Argument != "0 4000 66 55" {
			t.Error("missing native Karutana feather")
			return
		}
		e.inv[data.EquipSlots] = w.newItem(def)
		program := &activities.Script{ID: "test-ferry", Title: "渔村-卡鲁它那", Category: "任务",
			Purpose: "从渔村前往卡鲁它那。", StartFeather: 4000, Code: [][]string{{"delay", "2000"}, {"useitem", "1"}, {"end"}}}
		at := activities.Point{65, 58}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		w.aiActors.scriptStarts = make(map[int][]residentScriptEntry)
		w.aiActors.scriptStarts[e.floor] = []residentScriptEntry{{program: program, anchor: at, trial: true}}
		done := e.char.EndEvents
		for _, plan := range residentActivities {
			e.setEventDone(plan.Event)
		}
		if offer, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offer != nil {
			t.Error("a transport script without a task at its destination must not be selected")
		}
		e.char.EndEvents = done
		e.setEventNow(6)
		if offer, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); offer != program {
			t.Error("the resident should consider a useful script at a walkable village entrance")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		bid := residentBid{Goal: "script", Script: program.ID}
		if !w.runResidentScoredAction(e, bid) || p.resident.script != nil {
			t.Error("a resident must walk to the entrance before starting the script")
			return
		}
		for range 60 {
			if p.resident.script != nil {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = 2
			if !w.runResidentScoredAction(e, bid) {
				break
			}
		}
		if max(abs(e.x-at[0]), abs(e.y-at[1])) > residentScriptStartRadius ||
			p.resident.script == nil || p.resident.script.travelQuest != "goaya" {
			t.Error("the needed shell task should make the existing feather worth using")
			return
		}
		for i := 0; i < 10 && p.resident.script != nil; i++ {
			now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		if p.resident.script != nil || e.floor != 4000 || e.x != 66 || e.y != 55 || e.inv[data.EquipSlots] != nil {
			t.Errorf("feather trip failed: active=%t floor=%d position=%d,%d", p.resident.script != nil, e.floor, e.x, e.y)
			return
		}
		if selected := residentSelectedBid(p.resident.intent); selected.Goal != "quest" || selected.Quest != "goaya" {
			t.Errorf("arrival left no task to continue: %+v", selected)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world recovered panic during script selection")
	}
}

// Same-name variants exist for all five native rewards. Neither a different
// sprite nor a shared sprite can establish that two templates are identical.
func TestResidentFiveBrothersTemplateValue(t *testing.T) {
	w, _, g := setup(t)
	plan, ok := playerAssistPlan(playerQuestPrefix + "five-brothers")
	if !ok || len(plan.Reward.Pets) != len(fiveBrothersRewards) {
		t.Fatal("missing reward pool")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 31706, 32, 5)
		e.pets = parsePets("")
		state := residentDecisionState{Level: 50, PetLevel: 50, PetHP: 100, HP: 100}
		step := activities.Step{Target: activities.Route{At: activities.Point{e.x, e.y}}}
		baseline := w.residentQuestOpportunity(e, plan, step, state)
		selected := w.residentFiveBrothersReward(e)
		for _, r := range fiveBrothersRewards {
			original := g.Battle.Temps[r.petTemplate]
			if original == nil || original.Name != r.pet {
				t.Errorf("invalid reward %v", r)
				continue
			}
			names := []string{r.pet}
			e.pets.Pets[0] = nil
			empty := w.residentQuestPetValue(e, names, r.petTemplate, state)
			variants := 0
			for id, alt := range g.Battle.Temps {
				if alt.Name != r.pet || id == r.petTemplate {
					continue
				}
				variants++
				pet := &Pet{TempNo: id, Name: alt.Name, Level: 50, Sprite: alt.Image}
				e.pets.Pets[0] = pet
				if got := w.residentQuestPetValue(e, names, r.petTemplate, state); got != empty {
					t.Errorf("variant %d reduced value: %v vs %v", id, got, empty)
				}
				if exact, other := rewardPetAlternative(e, names, r.petTemplate, alt.Name, id, 1); exact || other {
					t.Errorf("false market or wild substitute %d", id)
				}
				if r == selected {
					seen := w.residentQuestOpportunity(e, plan, step, state)
					if seen.value != baseline.value || seen.reason != baseline.reason {
						t.Errorf("variant %d changed real plan: %+v vs %+v", id, seen, baseline)
					}
				}
			}
			if variants == 0 {
				t.Errorf("missing same-name fixture for %s", r.pet)
			}
			e.pets.Pets[0] = &Pet{TempNo: r.petTemplate, Name: r.pet, FreeName: "旧伙伴", Level: 50}
			if got := w.residentQuestPetValue(e, names, r.petTemplate, state); got >= empty {
				t.Errorf("no penalty for true duplicate %s", r.pet)
			}
			if exact, _ := rewardPetAlternative(e, names, r.petTemplate, r.pet, r.petTemplate, 1); !exact {
				t.Error("lost actual alternative", r.pet)
			}
			if exact, _ := rewardPetAlternative(e, names, 0, r.pet, 0, 1); !exact {
				t.Error("lost script estimate", r.pet)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentFiveBrothersAlternatives(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		seller := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 68, 61)
		buyer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingVillage, 67, 61)
		seller.char.Gold, seller.char.Level, seller.pets = 1000, 35, marketPets(seller.char.ID)
		buyer.char.Gold, buyer.char.Level = 4500, 20
		buyer.pets = &petBag{Battle: 0, Ride: -1, Pets: [PetSlots]*Pet{{Name: "乌力", TempNo: 1, Owner: buyer.char.ID, Level: 1, GetLevel: 1, HP: 10, Vital: 100, Str: 100, Tgh: 100, Dex: 100}}}
		value := func(id int) float64 {
			return w.residentQuestPetValue(buyer, []string{g.Battle.Temps[id].Name}, id, residentDecisionState{Level: 20})
		}
		seller.fs &^= fsTrade
		base := value(95)
		seller.fs |= fsTrade
		for _, id := range []int{702, 95} {
			spare := seller.pets.Pets[1]
			temp := g.Battle.Temps[id]
			spare.Name, spare.TempNo, spare.Sprite = temp.Name, id, temp.Image
			offer := w.residentPetMarketOffer(seller)
			if offer == nil || offer.pet != spare || !w.residentPetWorthBuying(buyer, offer) {
				t.Errorf("missing market alternative %d", id)
				return
			}
			want := base
			if id == 95 {
				want -= 2.5
			}
			if got := value(95); got != want {
				t.Errorf("market %d got %v want %v", id, got, want)
			}
		}
		w.placeOnFloor(buyer, 300, 511, 93, 2)
		buyer.char.Level, buyer.char.Charm, buyer.char.HP = 60, 100, -1
		buyer.pets = parsePets("")
		buyer.pets.Ride = -1
		w.Rules.EncounterRate = 0
		base = value(92)
		w.Rules.EncounterRate = 1
		if _, wild := w.residentBabyHuntTarget(buyer, 2); wild == nil || wild.TempNo != 92 {
			t.Errorf("unexpected wild target %v", wild)
			return
		}
		if got, other := value(92), value(1283); got != base-3 || other != base {
			t.Errorf("wild exact %v other %v base %v", got, other, base)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
