package world

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentsShareAndReplicateObservedPractice(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		area := g.Battle.AreaAt(fishingOutskirts, 118, 663)
		if area == nil {
			t.Error("native encounter area missing")
			return
		}
		var first *aiActorProfile
		for i := range 2 {
			p := w.aiActors.profiles[aiCompanionProfiles+i]
			e := w.placeAIActor(p, fishingOutskirts, 118, 663)
			e.char.Level, e.char.Vital, e.char.HP = 8, 16, -1
			r := p.resident
			r.disposition.Sociability = 4
			r.training.area = area.Index
			r.training.begin(now)
			w.startBattle(e, area)
			if e.fight == nil || r.training.spot == nil || len(r.training.spot.Monsters) == 0 {
				t.Error("native encounter did not record its actual monsters")
				return
			}
			for _, f := range e.fight.b.F {
				if f != nil && f.Enemy() {
					f.HP, f.KilledBy = 0, e.fight.slot
				}
			}
			w.resolveTurn(e.fight.room)
			now = now.Add(time.Minute)
			w.settleResidentTraining(e, &r.training)
			if r.training.latestShare == nil {
				t.Errorf("%s did not publish its successful native encounter: %+v", e.name, r.training)
				return
			}
			found := false
			for _, event := range p.history {
				if event.Kind == "练级分享" && strings.Contains(event.Text, "萨伊那斯 (118,663)") &&
					strings.Contains(event.Text, r.training.spot.Monsters[0]) && strings.Contains(event.Text, "单刷") &&
					strings.Contains(event.Text, fmt.Sprintf("%.0f 经验/分", r.training.spot.XPPerMinute)) {
					found = true
				}
			}
			if !found {
				t.Errorf("%s has no detailed share in its history", e.name)
			}
			if first == nil {
				first = p
				continue
			}
			var author, verifier bool
			for _, event := range first.history {
				author = author || event.Kind == "练级复测" && event.Peer == e.name && event.Points == 8
			}
			for _, event := range p.history {
				verifier = verifier || event.Kind == "练级复测" && event.Peer == first.entity.name && event.Points == 3
			}
			if !author || !verifier {
				t.Error("both residents should name each other in the replication history")
			}
		}
	})
}

func TestResidentTrainingChargesRecoveryOnlyAfterUse(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("native encounter area missing")
			return
		}
		var food *data.ItemDef
		for _, def := range game.Items {
			if def.Cost > 0 && def.Field == 0 && def.UseFunc == "ITEM_useRecovery" && argNum(def.Argument, "体", 0) > 0 {
				food = def
				break
			}
		}
		if food == nil {
			t.Error("no ration that works in and out of battle")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		trial := &p.resident.training
		trial.floor, trial.area = area.Floor, area.Index
		trial.begin(now)
		const slot = data.EquipSlots
		e.inv[slot] = w.newItem(food)
		e.char.HP = 10
		w.useRecoveryField(e, e, slot, food, nil)
		if trial.outcome.SupplyValue != food.Cost || e.inv[slot] != nil {
			t.Errorf("field ration cost = %d, want %d exactly once", trial.outcome.SupplyValue, food.Cost)
		}
		w.startBattle(e, area)
		if e.fight == nil {
			t.Error("native battle did not start")
			return
		}
		ft := e.fight
		e.inv[slot] = w.newItem(food)
		command := &battle.Command{Kind: battle.UseItem, ItemSlot: slot}
		ft.cmd = command
		w.afterMemberTurn(e, nil)
		if trial.outcome.SupplyValue != food.Cost || e.inv[slot] == nil {
			t.Error("an unused battle item should have no cost")
		}
		ft.cmd = command
		w.afterMemberTurn(e, []battle.Event{{Actor: ft.slot, Kind: battle.UseItem, Consume: true}})
		if trial.outcome.SupplyValue != 2*food.Cost || e.inv[slot] != nil {
			t.Errorf("total consumed recovery cost = %d, want %d", trial.outcome.SupplyValue, 2*food.Cost)
		}
		now = now.Add(3 * time.Minute)
		freePractice := trial.outcome.settle(3 * time.Minute).PerMinute
		w.settleResidentTraining(e, trial)
		if got := trial.known[area.Index].Score; got >= freePractice || trial.points >= 0 {
			t.Errorf("paid supplies should lower route utility and behavior points: %f, %f", got, trial.points)
		}
	})
}

func TestResidentLeavesAreaAfterRepeatedOneExperienceWins(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level = 13
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("missing village encounter")
			return
		}
		trial := &p.resident.training
		trial.assigned, trial.area, trial.floor = true, area.Index, area.Floor
		trial.begin(w.now().Add(-time.Minute))
		for range 2 {
			w.observeResidentOneXP(e, area, 1, "win")
		}
		if !trial.assigned {
			t.Error("an isolated pair of poor fights should not abandon the route")
		}
		w.observeResidentOneXP(e, area, 30, "win")
		for range 3 {
			w.observeResidentOneXP(e, area, 1, "win")
		}
		if trial.assigned || !trial.known[area.Index].Avoid || w.residentTrainingSpotAllowed(e, area) {
			t.Error("three consecutive one-XP wins should end the solo training attempt and prevent immediate retry")
		}
	})
}

func TestResidentTrainingScoresNativeOutcomes(t *testing.T) {
	var win, death, retreat residentTrainingScore
	win.battle(20, 40, 1, "win", false)
	death.battle(20, 40, 1, "win", false)
	death.battle(0, 40, 0, "lose", true)
	retreat.battle(0, 40, 0, "escape", false)
	if got := win.settle(4 * time.Minute); got.PerMinute != 5.75 || got.Dry || got.Wins != 1 {
		t.Fatalf("incorrect winning score: %+v", got)
	}
	if got := death.settle(4 * time.Minute); got.PerMinute != 4 || got.Deaths != 1 || got.Defeats != 0 {
		t.Fatalf("the same XP with a death should score lower without counting the defeat twice: %+v", got)
	}
	if got := retreat.settle(4 * time.Minute); got.PerMinute != 0 || !got.Dry || got.Escapes != 1 {
		t.Fatalf("escaping without casualties should count time and add no extra penalty: %+v", got)
	}
	var trivial, productive residentTrainingScore
	for range 11 {
		trivial.battle(3, 80000, 0, "win", false)
	}
	productive.battle(3200, 80000, 0, "win", false)
	if low, good := trivial.settle(time.Minute), productive.settle(time.Minute); low.Wins != 11 ||
		low.PerMinute >= .06 || good.PerMinute < 2 {
		t.Errorf("routine low-XP wins outweighed useful training: trivial %+v, productive %+v", low, good)
	}
	e := &entity{}
	e.char.Level = 15
	if got := playerResidentCareer(e).Name; got != "培养主力与装备" {
		t.Errorf("incorrect career goal at level 15: %s", got)
	}
	e.char.Level = 35
	if got := playerResidentCareer(e).Name; got != "完成成人礼" {
		t.Errorf("incorrect career goal before adulthood: %s", got)
	}
	e.char.EndEvents = "4"
	if got := playerResidentCareer(e).Name; got != "解五兄弟之谜" {
		t.Errorf("incorrect career goal after adulthood: %s", got)
	}
	base := residentTrainingScore{Experience: 10, PetLevels: 1, Deaths: 1}
	newcomer, prepared := base, base
	newcomer.Stage, prepared.Stage = "站稳新手期", "准备转生"
	if newcomer.settle(2*time.Minute).PerMinute >= base.settle(2*time.Minute).PerMinute ||
		prepared.settle(2*time.Minute).PerMinute >= newcomer.settle(2*time.Minute).PerMinute {
		t.Error("newcomer and rebirth preparation did not penalize dying more heavily")
	}
}

func TestResidentComparesTrainingAndExploringOnSameScale(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Gold = 4 * w.residentCashReserve(e)
		p.resident.disposition = residentDisposition{}
		p.resident.training.latest = &residentTrainingScore{Experience: 0.7, PerMinute: -1.5}
		sample := residentTrainingSample{Floor: e.floor, Level: e.char.Level, Score: -1.5,
			MeasuredAt: w.now(), Until: w.now().Add(time.Minute),
			Spot: &residentPracticeSpot{X: e.x, Y: e.y, PartySize: 1, XPPerMinute: 30}}
		p.resident.training.known = map[int]residentTrainingSample{28: sample}
		w.chooseResidentIntent(e)
		ranking := p.resident.intent.Ranking
		if p.resident.intent.Goal != "explore" || ranking == nil || ranking[1].Goal != "train" ||
			ranking[1].Base == nil || *ranking[1].Base != -1.5 {
			t.Errorf("lower measured return should make exploration win: %+v", p.resident.intent)
		}
		p.resident.intent, p.resident.nextIntent = residentIntent{}, time.Time{}
		now := sample.Until
		w.now = func() time.Time { return now }
		w.chooseResidentIntent(e)
		if p.resident.intent.Goal != "train" {
			t.Errorf("an expired result dictated the current training estimate: %+v", p.resident.intent)
		}
	})
}

func TestResidentLeavesTrainingAfterTenLowYieldMinutes(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 36
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.HP, e.char.Charm = -1, 80
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 33, 0
		pet.HP = w.petMaxHP(pet)
		now := w.now()
		w.now = func() time.Time { return now }
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if !w.residentTrainingAreaFits(e, area) {
			t.Error("Lv.36 should still learn from the native Abu 6F encounters")
			return
		}
		r := p.resident
		r.training = residentTrainingTrial{area: area.Index, floor: e.floor, anchor: aiWaypoint{x: e.x, y: e.y},
			start: now, assigned: true}
		for range 3 {
			now = now.Add(3 * time.Minute)
			r.training.exp = 1
			w.residentTrainingGoal(e, r.training.anchor)
		}
		if r.training.latest.LowYieldCost != 0 || r.training.known[area.Index].Avoid {
			t.Error("penalized the resident before ten minutes")
			return
		}
		now = now.Add(time.Minute)
		r.training.exp = 1
		w.residentTrainingGoal(e, r.training.anchor)
		if r.training.latest.LowYieldCost != residentLowYieldScoreCost || !r.training.known[area.Index].Avoid {
			t.Errorf("did not record the penalty or avoid the spot after ten minutes: %+v", r.training)
		}
		if saved := w.aiActorSnapshot(e, e.char); saved.TrainingPoints != -residentLowYieldScoreCost {
			t.Errorf("low-yield penalty was not included in saved points: %v", saved.TrainingPoints)
		}
		w.grindAIResident(e, aiWaypoint{x: e.x, y: e.y})
		if !r.returning || !strings.Contains(p.goal, "海主人") {
			t.Errorf("unsafe fallback to the weak spot instead of recommending the next native route: %s", p.goal)
		}
		e.char.Level = 65
		if w.residentTrainingAreaFits(e, area) {
			t.Error("should not grind native Abu 6F at Lv.65")
		}
	})
}

func TestResidentShortTrainingWindowsCountTowardLowYield(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.char.Level = 40
		e := w.placeAIActor(p, 10006, 25, 50)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		now := w.now()
		w.now = func() time.Time { return now }
		r := p.resident
		r.intent = residentIntent{Goal: "train", Until: now.Add(20 * time.Minute)}
		r.nextIntent = r.intent.Until
		r.training = residentTrainingTrial{area: area.Index, floor: e.floor, assigned: true}
		for i := range 20 {
			r.training.begin(now)
			now = now.Add(30 * time.Second)
			r.training.exp = 1
			w.pauseResidentTraining(e)
			if i < 19 && r.training.latest.LowYieldCost != 0 {
				t.Errorf("charged before ten minutes at sample %d", i+1)
			}
		}
		if r.training.latest.LowYieldCost != residentLowYieldScoreCost || r.training.assigned ||
			r.intent.Goal != "" || !r.nextIntent.IsZero() || w.residentTrainingSpotAllowed(e, area) {
			t.Errorf("resident should leave the low-yield spot and reevaluate goals: %+v, %+v", r.training.latest, r.intent)
		}
	})
}

func TestResidentsEarnAidOnlyForActualHealing(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		a, b := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		helper := w.placeAIActor(a, fishingElderHouse, 20, 16)
		peer := w.placeAIActor(b, fishingElderHouse, 21, 16)
		if helper == nil || peer == nil {
			t.Error("could not place residents together")
			return
		}
		const slot = data.EquipSlots
		helper.inv[slot] = w.newItem(game.Items[1612])
		helper.inv[slot].Pile = 3
		helper.char.HP, peer.char.HP = -1, 1
		if !w.helpNearbyResident(helper) || a.resident.helpPoints <= 0 || peer.char.HP == 1 ||
			helper.inv[slot].count() != 2 || helper.party != nil || peer.party != nil {
			t.Errorf("native aid did not use one spare ration, heal and award points: HP=%d, points=%d", peer.char.HP, a.resident.helpPoints)
			return
		}
		points := a.resident.helpPoints
		peer.char.HP = 1
		helper.inv[slot].Pile = 3
		if w.helpNearbyResident(helper) || a.resident.helpPoints != points || helper.inv[slot].count() != 3 {
			t.Error("resident was able to farm repeated aid points")
		}
	})
}

func TestResidentTrainingTriesReachableAreaAfterDryWindow(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, DefaultAIResidents); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		for _, profile := range w.aiActors.profiles {
			r := profile.resident
			if r == nil || r.doorOffset != 0 || (r.index != 0 && r.circuit != &samugirCircuit) {
				continue
			}
			profile.char.Level = 13
			start := r.circuit.training[r.doorOffset]
			e := w.placeAIActor(profile, fishingOutskirts, start.x, start.y)
			if e == nil {
				t.Error("could not enter starter training area")
				continue
			}
			area := game.Battle.AreaAt(e.floor, e.x, e.y)
			if area == nil {
				t.Error("missing starter encounter area")
				continue
			}
			r.training = residentTrainingTrial{area: area.Index, anchor: start, start: w.now().Add(-4 * time.Minute)}
			target := w.residentTrainingGoal(e, start)
			if target == start || r.training.switches != 1 || !r.training.measured || r.training.rate != 0 {
				t.Errorf("%s did not choose a new reachable area after earning no XP: area=%d target=%+v", e.name, area.Index, target)
			}
			if target != start && len(w.aiResidentPath(e, target)) == 0 {
				t.Errorf("%s picked an unreachable training point: %+v", e.name, target)
			}
		}
	})
}

func TestResidentAvoidsConfirmedTrainingLossAfterRest(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 356, 178)
		e.char.Level = 54
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 478 || !w.residentTrainingSpotAllowed(e, area) {
			t.Error("expected the native Danna encounter area to be a suitable first trial")
			return
		}
		now := w.now()
		w.now = func() time.Time { return now }
		r := p.resident
		r.training.area, r.training.floor = area.Index, e.floor
		r.training.begin(now.Add(-time.Minute))
		r.training.losses = 1
		w.markResidentTrainingDanger(e, area, 1, nil)
		w.pauseResidentTraining(e)
		r.returning = false // Clinic recovery does not erase the encounter result.
		e.char.HP = -1
		if w.residentTrainingSpotAllowed(e, area) {
			t.Error("resting and settling the short XP sample must not erase the death")
		}
		now = now.Add(26 * time.Minute)
		if !w.residentTrainingSpotAllowed(e, area) {
			t.Error("a single death should not block the route permanently")
		}
	})
}

func TestResidentKeepsMeasuredTrainingEvidenceAfterShortInterruption(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 356, 178)
		e.char.Level = 54
		trial := &p.resident.training
		trial.area, trial.floor = 478, e.floor
		now := w.now()
		trial.known = map[int]residentTrainingSample{478: {
			Score: 4, Minutes: 3, MeasuredAt: now.Add(-time.Minute), Until: now.Add(11 * time.Minute),
		}}
		trial.begin(now.Add(-20 * time.Second))
		trial.exp = 800
		trial.outcome.battle(trial.exp, 80000, 0, "win", false)
		w.settleResidentTraining(e, trial)
		if trial.points <= 0 || trial.known[478].Minutes != 3 || trial.known[478].Score != 4 {
			t.Error("brief encounters should add their earned points without replacing established route evidence")
		}
	})
}

func TestResidentFindsActualTrainingAreaAcrossSeveralTiles(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.Level = 30
		// Keep the real turtle group and collision map, but start outside a
		// narrowed encounter rectangle so the first walk step earns no XP.
		turtles := *game.Battle.AreaAt(e.floor, e.x, e.y)
		turtles.X1, turtles.X2, turtles.Y1, turtles.Y2 = 25, 28, 54, 58
		bd, localGame := *game.Battle, *game
		bd.Areas = []data.EncountArea{turtles}
		localGame.Battle, w.aiActors.training[e.floor] = &bd, bd.Areas
		w.game = &localGame
		anchor, ok := w.residentNearbyTrainingAnchor(e)
		area := bd.AreaAt(e.floor, anchor.x, anchor.y)
		if !ok || area == nil || area.Index != turtles.Index || max(abs(e.x-anchor.x), abs(e.y-anchor.y)) < 2 {
			t.Errorf("expected a reachable tile within the turtle area, got %+v", anchor)
		}
	})
}

func TestResidentUsesReachableSideOfFishingEncounter(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 111, 660)
		e.char.Level, e.stepTokens = 1, 2
		anchor := aiWaypoint{x: 122, y: 666, radius: 2}
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || game.Battle.AreaAt(e.floor, anchor.x, anchor.y) != area || len(w.aiResidentPath(e, anchor)) != 0 {
			t.Error("expected the original encounter area to span two disconnected paths")
			return
		}
		w.grindAIResident(e, anchor)
		if e.x == 111 && e.y == 660 || game.Battle.AreaAt(e.floor, e.x, e.y) != area {
			t.Errorf("expected a legal encounter step on the reachable side, got %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentRetainsAbuSoloEvidenceUntilARealFailure(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.Level = 43
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || w.residentTrainingAreaFits(e, area) {
			t.Error("expected the real Abu spot to require personal evidence at this level")
			return
		}
		trial := &p.resident.training
		trial.area, trial.floor = area.Index, e.floor
		now := w.now()
		trial.known = map[int]residentTrainingSample{area.Index: {
			Level: 42, Floor: e.floor, Score: 3, MeasuredAt: now.Add(-time.Hour), Minutes: 3,
			Spot: &residentPracticeSpot{PartySize: 1, XPPerMinute: 150},
		}}
		trial.begin(now.Add(-3 * time.Minute))
		w.settleResidentTraining(e, trial)
		if !w.residentTrainingSpotAllowed(e, area) {
			t.Error("a dry sample should preserve recent solo wins")
		}
		w.markResidentTrainingDanger(e, area, 1, nil)
		if w.residentTrainingSpotAllowed(e, area) {
			t.Error("prior earnings must never bypass recent death")
		}
	})
}

func TestResidentRejectsRepeatedPaidTripWithNegativeMeasuredReturn(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level = 54
		route := residentNativeRouteByID("giiru-danna-training")
		d := residentTrainingDestination{name: route.Title, level: route.Level, floor: route.Destination.Floor, script: route}
		now := w.now()
		p.resident.training.known = map[int]residentTrainingSample{route.Destination.Encounter: {
			Level: e.char.Level, Score: -1, Minutes: 3, MeasuredAt: now.Add(-30 * time.Minute), Until: now.Add(-18 * time.Minute),
		}}
		if _, ok := w.residentNativeRouteUtility(e, d); ok {
			t.Error("a resident should skip paying again for a recently unprofitable trip")
		}
		active := p.resident
		active.nativeRouteID = route.ID
		if _, ok := w.residentNativeRouteUtility(e, d); !ok {
			t.Error("a new price comparison must not abort an already committed journey")
		}
		active.nativeRouteID = ""
		e.char.Level += 3
		if _, ok := w.residentNativeRouteUtility(e, d); !ok {
			t.Error("the route should be eligible for a new trial after meaningful progression")
		}
	})
}

func TestResidentSeaEntryLossPreventsImmediateRedispatch(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31401, 48, 31)
		e.char.Level, e.char.HP, e.char.Charm = 42, -1, 0
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 37, -10000
		pet.HP = w.petMaxHP(pet)
		if w.residentReadyForSea(e) {
			t.Error("a full-health, completely disobedient pet should not qualify the solo resident")
		}
		e.party = &party{slots: [partyMax]*entity{e}}
		if w.residentReadyForSea(e) {
			t.Error("a party should not waive sea route pet readiness")
		}
		e.party = nil
		sea := residentDungeonAt(e.floor)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if sea == nil || area == nil {
			t.Error("missing native sea test area")
			return
		}
		w.markResidentTrainingDanger(e, area, 1, nil)
		if !p.resident.returning || w.residentDungeonTrainingFits(e, sea) {
			t.Error("an entrance defeat without a started training window should force recovery and hold the route")
		}
	})
}

func TestResidentAvoidsPayingAgainForRouteAfterLossInTransit(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 54, -1, 5000, 100
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 50, 10000
		pet.HP = w.petMaxHP(pet)
		route := residentNativeRouteByID("giiru-danna-training")
		p.resident.nativeRouteID = route.ID
		if d, ok := w.residentNativeTrainingDestination(e); !ok || d.script != route {
			t.Fatalf("expected route to be viable before the encounter: %+v", d)
		}
		area := game.Battle.AreaAt(300, 324, 384)
		if area == nil || area.Index == route.Destination.Encounter {
			t.Fatal("expected an actual encounter before the training spot")
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.placeOnFloor(e, 300, 324, 384, 0)
		w.markResidentTrainingDanger(e, area, 1, nil)
		w.placeOnFloor(e, fishingOutskirts, 118, 663, 0)
		p.resident.returning = false
		if d, ok := w.residentNativeTrainingDestination(e); !ok || d.script == route {
			t.Errorf("expected a different viable route after the defeat, got %+v", d)
		}
		now = now.Add(26 * time.Minute)
		p.resident.nativeRouteID = route.ID
		if d, ok := w.residentNativeTrainingDestination(e); !ok || d.script != route {
			t.Errorf("route should be available after the observation window, got %+v", d)
		}
	})
}

func TestResidentRechecksSeaReadinessAfterLosingBattlePet(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31401, 48, 31)
		e.char.Level, e.char.HP = 43, -1
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		pet.Level, pet.VariableAI = 10, 10000
		pet.HP = w.petMaxHP(pet)
		backup := *pet
		backup.Level = 35
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 8500, 9000, 8500, 8500
		pet.HP = w.petMaxHP(pet)
		// The strong pet fails the sea gate on health (with loyalty, the only
		// pet gates left, #530), so the qualified reserve must take over.
		pet.HP = w.petMaxHP(pet) * 7 / 10
		e.pets.Pets[2] = &backup
		if w.residentSeaPetReady(e, pet) || !w.residentSeaPetReady(e, &backup) {
			t.Fatalf("scenario: main loyalty=%d backup loyalty=%d", w.petLoyalty(e, pet), w.petLoyalty(e, &backup))
		}

		if !w.travelAIResident(e) || e.pets.Battle != 2 || p.resident.returning {
			t.Errorf("expected reserve: map=%d busy=%v type=%d loyalty=%d health=%d/%d ready=%v available=%v standby=%d mounted=%d returning=%v", e.floor, e.busy(), backup.TempNo, w.petLoyalty(e, &backup), backup.HP, w.petMaxHP(&backup), w.residentSeaPetReady(e, &backup), w.residentBattlePetAvailable(e, 2), e.pets.Standby, e.pets.Ride, p.resident.returning)
			return
		}
		if w.residentBattlePetValue(e, pet) <= w.residentBattlePetValue(e, &backup)*115/100 {
			t.Error("the unqualified pet should have the higher general combat score for this regression")
			return
		}
		for range 5 {
			w.improveResidentBattlePet(e)
			if e.pets.Battle != 2 {
				t.Error("general pet selection should keep a qualified pet in the sea cave")
				return
			}
		}
		e.pets.Pets[2] = nil
		e.pets.Battle = slot
		p.resident.training.assigned = true
		w.travelAIResident(e)
		if !p.resident.returning || p.resident.training.assigned || e.fight != nil {
			t.Errorf("expected recovery: map %d returning=%v assigned=%v busy=%v", e.floor, p.resident.returning, p.resident.training.assigned, e.busy())
		}
	})
}

func TestResidentUsesImprovedBattlePetAfterRememberedSeaLoss(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 43, -1, 500, 100
		original := e.pets.Battle
		pet := w.petAt(e, original)
		pet.Level, pet.VariableAI = 34, 10000
		pet.HP = w.petMaxHP(pet)
		sea := &residentDungeons[2]
		area := game.Battle.AreaAt(sea.floor, sea.hunt.x, sea.hunt.y)
		if area == nil || !w.residentDungeonTrainingFits(e, sea) {
			t.Error("fixture requires the basic sea entrance to be viable before defeat")
			return
		}
		lostWith := w.residentTrainingLoadout(e)
		w.markResidentTrainingDanger(e, area, 1, &lostWith)
		p.resident.returning = false
		if w.residentReadyForSea(e) || w.residentDungeonTrainingFits(e, sea) {
			t.Error("the same healed battle pet must not reopen the route")
			return
		}
		backup := *pet
		backup.Str += 7000
		backup.Tgh += 5000
		backup.HP = w.petMaxHP(&backup)
		e.pets.Pets[2] = &backup
		if w.residentWalkingTrainingRoute(e, false, false) != sea || e.pets.Battle != original {
			t.Error("the resident should quote the improved reserve without changing the selected pet")
			return
		}
		if !w.prepareResidentSeaTeam(e) || e.pets.Battle != 2 {
			t.Error("the original travel process should equip the pet used to quote the route")
			return
		}
		p.resident.trainingRoute = sea
		w.improveResidentBattlePet(e)
		if e.pets.Battle != 2 {
			t.Error("the native journey should keep the pet that improved the defeated configuration")
		}
	})
}

func TestResidentKeepsProductiveAbuFallback(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 10006, 25, 50)
		e.char.Level = 42
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || w.residentTrainingAreaFits(e, area) {
			t.Fatal("expected Abu B6 at this level to be below the usual target")
		}
		sample := residentTrainingSample{Level: 42, Floor: e.floor, Score: 5, MeasuredAt: w.now(),
			Minutes: 2, Spot: &residentPracticeSpot{X: e.x, Y: e.y, PartySize: 1, XPPerMinute: 40}}
		p.resident.training.known = map[int]residentTrainingSample{area.Index: sample}
		if !w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
			t.Error("a proven useful spot should remain available below full preferred yield")
		}
		e.char.Level = 43
		sample.MeasuredAt = w.now().Add(-3 * time.Hour)
		sample.Spot.XPPerMinute = 450
		p.resident.training.known[area.Index] = sample
		if !w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
			t.Error("a useful Abu B6 result should survive a recent level-up and a resupply trip")
		}
		sample.Level = 44
		p.resident.training.known[area.Index] = sample
		// Keep the sea closed (pet below the battle loyalty floor) so Abu is
		// the strongest option left; an open sea route correctly wins (#530).
		pet := w.petAt(e, e.pets.Battle)
		pet.VariableAI = -100000
		if w.residentReadyForSea(e) {
			t.Fatal("scenario: the sea should be closed")
		}
		for _, level := range []int{47, 48} {
			e.char.Level = level
			if !w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
				t.Errorf("a proven safe route should bridge level %d if stronger options are unavailable", level)
			}
		}
		e.char.Level = 49
		if w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
			t.Error("a safe route should not keep the resident fighting one-XP mobs")
		}
		pet.VariableAI, pet.Level = 10000, 40
		pet.HP = w.petMaxHP(pet)
		e.char.Level = 48
		if !w.residentReadyForSea(e) {
			t.Fatal("scenario: a loyal Lv40 pet should open the sea")
		}
		if w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
			t.Error("Abu should give way once the sea route opens")
		}
		pet.VariableAI = -100000
		e.char.Level = 47
		w.markResidentTrainingDanger(e, area, 1, nil)
		if w.residentDungeonTrainingFits(e, &residentDungeons[1]) {
			t.Error("a fresh defeat should override the positive XP sample")
		}
	})
}

func TestResidentDoesNotUsePetLevelToQualifyAbu(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.rnd = rand.New(rand.NewPCG(43, 1843))
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		anchor := residentAbuSixthHunt
		e := w.placeAIActor(p, 10006, anchor.x, anchor.y)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, e.char.Charm = 56, 60, 160, 120, 78, 100
		e.char.HP = -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex, pet.VariableAI = 38, 6517, 8266, 6026, 5887, 10000
		pet.HP = w.petMaxHP(pet)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || w.residentTrainingAreaFitsWithin(e, area, 18, 15) {
			t.Fatal("fixture should be past the ordinary Abu range")
		}
		if w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("a lower-level pet does not increase the resident's own experience")
		}
	})
}

func TestResidentDoesNotUsePetLevelToQualifyFordeSouth(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
		w.rnd = rand.New(rand.NewPCG(43, 1843))
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		anchor := aiWaypoint{x: 264, y: 417}
		e := w.placeAIActor(p, 300, anchor.x, anchor.y)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, e.char.Charm = 58, 75, 160, 120, 78, 100
		e.char.HP = -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex, pet.VariableAI = 45, 8517, 10266, 8026, 5887, 10000
		pet.HP = w.petMaxHP(pet)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 306 || w.residentTrainingAreaFits(e, area) {
			t.Fatal("expected a verified Forde encounter beyond the normal level range")
		}
		if w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("a lower-level pet does not increase the resident's own experience")
		}
	})
}

func TestFixedCampaignUsesSafePositiveXPFallback(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 264, 417) // Reef, level 58.
		e.char.Level = 58
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 306 {
			t.Fatalf("expected Forde area 306, got %#v", area)
		}
		if w.residentTrainingAreaFitsWithin(e, area, 12, 50) {
			t.Fatal("fixture should be below the standard training yield")
		}
		if w.residentTrainingAreaFits(e, area) {
			t.Fatal("an ordinary world must still apply the standard yield to a fixed resident key")
		}
		w.EnableFixedResidentLevelingCampaign()
		if !w.residentTrainingAreaFitsWithin(e, area, 20, 1) || !w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("campaign resident should accept safe positive character XP as a fallback")
		}
		if anchor, ok := w.residentNearbyTrainingAnchorWithin(e, 0); !ok || anchor != (aiWaypoint{x: e.x, y: e.y}) {
			t.Fatalf("expected current safe low-yield area as the fallback anchor, got %#v, %t", anchor, ok)
		}
		w.markResidentTrainingDanger(e, area, 1, nil)
		if w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("positive XP fallback must not override a danger record")
		}
		if _, ok := w.residentNearbyTrainingAnchorWithin(e, 0); ok {
			t.Fatal("nearby fallback search must honor a danger record")
		}
		e.char.Level = 70
		if w.residentTrainingAreaFits(e, area) {
			t.Fatal("fallback should end at level 70")
		}
	})
}

func TestResidentUsesSeaMastersAsTemporaryTrainingBridge(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.rnd = rand.New(rand.NewPCG(43, 1843))
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, e.char.Charm = 52, 52, 85, 86, 78, 100
		e.char.Gold, e.char.HP = 120, -1
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex = 44, 5517, 6266, 3026, 5887
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		sea := &residentDungeons[2]
		area := game.Battle.AreaAt(sea.floor, sea.hunt.x, sea.hunt.y)
		if area == nil || w.residentTrainingAreaFits(e, area) || w.residentWalkingTrainingRoute(e, false, false) != sea {
			t.Error("sea masters should be a free bridge reachable from the village")
			return
		}
		e.char.Level = 58
		if w.residentTrainingSpotAllowed(e, area) {
			t.Error("the bridge must stop when the native XP penalty is too large")
		}
		e.char.Level = 52
		pet.HP = 1
		if w.residentTrainingSpotAllowed(e, area) {
			t.Error("the bridge must not override sea readiness")
		}
		pet.HP = w.petMaxHP(pet)
		trial := &p.resident.training
		loadout := w.residentTrainingLoadout(e)
		trial.known = map[int]residentTrainingSample{area.Index: {UnsafeLoadout: &loadout, UnsafeLevel: e.char.Level}}
		if w.residentTrainingSpotAllowed(e, area) {
			t.Error("the bridge must not override the resident's failure memory")
		}
		delete(trial.known, area.Index)
		w.placeOnFloor(e, sea.floor, sea.hunt.x, sea.hunt.y, 0)
		for range 250 {
			now = now.Add(time.Second)
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			} else {
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = 2
				w.travelAIResident(e)
			}
			if trial.exp > 1 {
				return
			}
		}
		t.Errorf("expected real sea master XP at Lv.52: got %d, floor=%d goal=%s", trial.exp, e.floor, p.goal)
	})
}

func TestResidentRecoversAndEarnsExperienceAfterSeaLoss(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		w.rnd = rand.New(rand.NewPCG(43, 1843))
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 1
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 114, 662)
		e.char.Level, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 43, 8, 21, 53, 80
		e.char.Gold = 3501
		e.inv = &inventory{}
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.Vital, pet.Str, pet.Tgh, pet.Dex = 37, 5517, 6266, 3026, 5887
		pet.HP = w.petMaxHP(pet)
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = maxHP * 3 / 4
		for _, def := range game.Items {
			if residentMeat(def) && def.Field != 1 && argNum(def.Argument, "体", 0) >= maxHP/4 {
				e.inv[data.EquipSlots] = w.newItem(def)
				break
			}
		}
		if e.inv[data.EquipSlots] == nil {
			t.Error("missing a native health ration")
			return
		}
		// Use the actual equipment carried on the observed route.
		for _, id := range []int{820, 1111, 24138} {
			def := game.Items[id]
			if def == nil || data.EquipSlot(def.Type) < 0 {
				t.Errorf("missing native equipment %d", id)
				return
			}
			e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
		}
		r := p.resident
		r.training.known = map[int]residentTrainingSample{-31401: {
			UnsafeUntil: now.Add(25 * time.Minute), UnsafeLevel: 43, UnsafeParty: 1,
		}}
		w.stepAIResident(e)
		if e.floor != fishingOutskirts || e.x != 114 || e.y != 662 || decisionHP(e.char.HP, maxHP) < 80 {
			t.Errorf("expected to recover before moving: %d (%d,%d), HP %d/%d", e.floor, e.x, e.y, e.char.HP, maxHP)
			return
		}
		for range 1200 {
			now = now.Add(time.Second)
			if e.fight != nil {
				room := e.fight.room
				w.aiBattleCommands(e)
				w.tryResolve(room)
			} else if !w.prepareAIResident(e) {
				p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
				e.stepTokens = 2
				w.travelAIResident(e)
			}
			if r.lastBattleXP > 0 && e.floor == 10006 && r.training.assigned && r.training.exp > 0 {
				return
			}
			if e.floor == fishingVillage || e.floor == r.circuit.homeFloor || e.floor == 31401 {
				break
			}
		}
		t.Errorf("expected real Abu B6 battle XP after sea loss: map %d (%d,%d), goal %s, latest XP %d", e.floor, e.x, e.y, p.goal, r.lastBattleXP)
		for _, item := range p.history {
			t.Log(item.Kind, item.Text)
		}
	})
}
