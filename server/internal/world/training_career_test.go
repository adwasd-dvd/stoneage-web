package world

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"testing"
	"testing/synctest"
	"time"
)

// TestPureTrainingCareer runs an opt-in career on a single clock. No quest
// flags, stat edits, artificial victories or post-start grants.
func TestPureTrainingCareer(t *testing.T) {
	runTrainingCareer(t, 1, 3)
}

// Stress the entire route at a higher configured experience rate. This
// exercises real battles but cannot establish the economics at the normal rate.
func TestAcceleratedTrainingRoute(t *testing.T) {
	runTrainingCareer(t, 1, 300)
}

func TestTrainingOrigins(t *testing.T) {
	for _, i := range []int{0, 2, 3} {
		t.Run(fmt.Sprint(i), func(t *testing.T) { runTrainingCareer(t, i, 3) })
	}
}

func runTrainingCareer(t *testing.T, hometown int, rate float64) {
	if os.Getenv("STONEAGE_TRAINING_CAREER") != "1" {
		t.Skip("long training replay")
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		db, err := store.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
		start := time.Now()
		w.now = func() time.Time { return time.Unix(1800000000, 0).UTC().Add(time.Since(start)) }
		w.started = w.now()
		w.rnd = rand.New(rand.NewPCG(2519, 2520))
		w.Rules.ExpRate = rate
		w.Rules.BattleGold = 100
		w.UseAIDialogue(t.Context())
		w.RecordAIHistory = true
		if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		var actor *aiActorProfile
		for _, p := range w.aiActors.profiles {
			if p.resident != nil {
				actor = p
				break
			}
		}
		if actor == nil || actor.char.Level != 1 {
			t.Fatal("need a fresh resident")
		}
		actor.char.Hometown, actor.char.Elder = hometown, -1
		if hometown != 1 {
			h := data.Hometowns[hometown]
			actor.char.Floor, actor.char.X, actor.char.Y = h.Floor, h.X, h.Y
			if hometown == 0 {
				actor.resident.circuit = &samugirCircuit
			}
		}
		w.startAIResident(actor)
		e := actor.entity
		if e == nil {
			t.Fatal("missing resident")
		}
		fmt.Printf("START rate=%.0f lv=%d gold=%d hp=%d stats=%d/%d/%d/%d floor=%d home=%d pet=%d\n", rate, e.char.Level, e.char.Gold, e.char.HP, e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, e.floor, w.elderPos(e).Floor, e.pets.Battle)
		if !w.startResidentSharedAssist(e, trainingCampaignID, "纯练级") {
			_, why := w.trainingCampaignPlan(e, residentTrainingDestination{campaign: true})
			t.Fatal("start", why)
		}
		task := e.assistTask
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done; close(w.saves); close(w.fam.saves) }()
		last, level, xp := 0, 0, 0
		arrived, first, returned := false, false, false
		var complete bool
		// A day boundary is a measurement, never a success or stop condition.
		// Observe less often on the long run. Every world tick and all combat,
		// movement and recovery timers still run on the same synctest clock.
		step := 1
		if hometown == 1 {
			step = 30
		}
		for sec := step; ; sec += step {
			time.Sleep(time.Duration(step) * time.Second)
			synctest.Wait()
			if w.Panics() != 0 || time.Since(start) != time.Duration(sec)*time.Second {
				t.Fatal("world or clock error")
			}
			end := false
			w.Do(func() {
				if level != e.char.Level || xp != e.char.Exp || w.now().Before(task.training.checkAgain) {
					last = sec
				}
				atStop := hometown != 1 && w.elderPos(e).Floor == data.Hometowns[hometown].Floor && w.countItem(e, 13062) == 1 && task.training.area > 0 && !task.training.gate && w.trainingCampaignAtStop(e) && task.state == "running"
				if first && e.floor == fishingVillage && w.countItem(e, 13062) == 0 {
					returned = true
				}
				first = first || atStop
				arrived = atStop && returned
				complete = e.char.Level == 140 && task.state == "done" && !e.eventDone(4)
				end = arrived || task.state != "running" || e.assistTask != task || sec-last > 1800 && (hometown == 1 || sec-last > 5400)
				if end {
					if !arrived && !complete {
						for _, stop := range trainingTransportStops {
							if stop.level > level || stop.level+32 < level {
								continue
							}
							land, ok := w.trainingTransportLanding(stop)
							if !ok {
								continue
							}
							area := w.trainingTransportArea(land)
							sample := actor.resident.training.known[stop.encounter]
							fmt.Printf("ZONE id=%d mob=%d safe=%t danger=%t floorDown=%t shared=%t blocked=%t eligible=%t wait=%v\n", stop.encounter, w.residentAreaMonsterLevel(e, area), w.residentTrainingSpotSafe(e, area), w.residentTrainingAreaDanger(e, area, sample), w.residentFreshOwnDownOnFloor(e, stop.floor), w.residentSharedTrainingDanger(e, stop.encounter), w.residentDownBlocked(e, stop.encounter), w.residentTrainingAreaFitsWithin(e, area, 20, 1), task.training.checkAgain.Sub(w.now()))
						}
					}
					fmt.Printf("LEDGER spent=%.1f wins=%d\n", actor.resident.ledger.Spent, task.training.wins)
					fmt.Printf("KIT spirit=%t potions=%d spare=%d stats=%d/%d/%d/%d free=%d\n", w.residentHasHealingSpirit(e), trainingBottles(w, e), w.countItem(e, 13062), e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex, w.freeBagSlots(e))
					fmt.Printf("EVENT pending=%v window=%v near=%v deaths=%v wait=%v run=%v visits=%d\n", e.fight != nil, e.window != nil, e.busy(), w.residentDownBlocked(e, task.training.area), w.encounterBlocked(e), task.training.next.Sub(w.now()), task.training.visits)
					for _, ev := range actor.history[max(0, len(actor.history)-6):] {
						fmt.Printf("EVENT %s %s\n", ev.Kind, ev.Text)
					}
					if pet := w.petAt(e, e.pets.Battle); pet != nil {
						fmt.Printf("EVENT pet=%d hp=%d/%d charm=%d loyal=%d\n", pet.Level, pet.HP, w.petMaxHP(pet), e.char.Charm, w.petLoyalty(e, pet))
					}
				}
				if end || e.char.Level != level || sec%86400 == 0 {
					fmt.Printf("STEP s=%d lv=%d xp=%d hp=%d gold=%d f=%d x=%d y=%d battles=%d wins=%d visits=%d points=%.0f spent=%.0f state=%s detail=%s\n", sec, e.char.Level, e.char.Exp, e.char.HP, e.char.Gold, e.floor, e.x, e.y, w.battleSeq, task.training.wins, task.training.visits, actor.resident.netPoints(), actor.resident.ledger.Spent, task.state, task.detail)
				}
				level, xp = e.char.Level, e.char.Exp
			})
			if end {
				if arrived && w.Panics() == 0 {
					return
				}
				if !complete || w.Panics() != 0 {
					t.Fatal("incomplete campaign")
				}
				return
			}
		}
	})
}

func TestTrainingCatalog(t *testing.T) {
	refs := TrainingReferences()
	if len(refs) != 18 || refs[0].ID != trainingCampaignID || refs[0].Until != 140 {
		t.Fatal(refs)
	}
	next := 1
	seen := map[string]bool{}
	for i, r := range refs[1:] {
		if seen[r.ID] || r.Level != next || r.Until <= r.Level || r.Until-r.Level > 22 || playerTrainingID(residentTrainingDestination{campaign: true, stage: i + 1}) != r.ID {
			t.Fatal(r)
		}
		seen[r.ID] = true
		for l := r.Level; l < r.Until; l++ {
			hint, ok := publicGameGuide(fmt.Sprintf("%d级去哪练级", l))
			if !ok || hint.Title != r.Title || hint.Text != r.Text {
				t.Fatal(l, hint)
			}
		}
		next = r.Until
	}
	if next != 140 {
		t.Fatal(next)
	}
}

func TestTrainingStageAndClinicalConsent(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	ch := newChar(t, db, "stage-budget", h.Floor, h.X, h.Y)
	ch.Hometown, ch.Elder, ch.Level = 1, -1, 1
	id := int(ch.ID)
	w.Enter(ch, &fakeClient{})
	for _, budget := range []int{0, 73, trainingClinicLimit} {
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 1
			e.noenemy = 1
			if d, ok := w.playerTrainingDestination(trainingStage(1).ID); !ok || w.playerTrainingBlock(e, d) == "" {
				t.Error("next stage allowed early")
			}
		})
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: trainingStage(0).ID, ConfirmGold: budget != 0, GoldLimit: map[int]int{0: 500, 73: 73, trainingClinicLimit: 999999}[budget]})
		w.Do(func() {
			e := w.players[id]
			task := e.assistTask
			if task == nil || task.training == nil || task.training.budget != budget {
				t.Error("unexpected authorization", budget)
				return
			}
			e.char.Level = 4
			w.stepPlayerAssistTraining(e, task)
			if task.state != "done" {
				t.Error("single stage ran beyond target", task.detail)
			}
		})
	}
}

func TestTrainingLoyaltyGate(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 62)
		e.char.Hometown, e.char.Elder, e.char.Charm, e.char.Gold = 1, -1, 5, 10000
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("no starter pet")
			return
		}
		pet.ModAI, pet.VariableAI, pet.Level = 100, 0, e.char.Level
		if w.petLoyalty(e, pet) >= residentSafeBattleLoyalty {
			t.Error("expected low loyalty")
			return
		}
		task := &playerAssistTask{training: &playerAssistTraining{destination: residentTrainingDestination{campaign: true}}}
		if w.stepTrainingKit(e, task) || !task.training.clinic || e.char.Gold != 10000 {
			t.Error("low loyalty should route to the clinic without paying remotely")
		}
		e.char.Charm = 100
		pet.VariableAI = -10000
		if w.residentLoyaltyCharmPet(e) != nil || e.char.Gold != 10000 {
			t.Error("charm cap must stop further stylist visits")
		}
	})
}

// A return trip must keep the original target and the actual unspent
// balance. The nurse's first quote consumes the entire allowance.
func TestTrainingClinicRoundTrip(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	ch := newChar(t, db, "clinic-training", h.Floor, h.X, h.Y)
	ch.Hometown, ch.Elder, ch.Level, ch.Gold = 1, -1, 40, 30000
	w.Enter(ch, &fakeClient{})
	w.Do(func() {
		e := w.players[int(ch.ID)]
		maxHP, maxMP := w.maxHPMP(e)
		e.char.HP, e.char.MP = maxHP/4, maxMP
		c := w.fishingResidentCircuit()
		price := healerCost(e, w.careNurse(c), true, false)
		if price <= 0 {
			t.Error("expected a paid visit")
			return
		}
		gold, battlePet, ride := e.char.Gold, e.pets.Battle, e.pets.Ride
		stop := w.trainingCampaignStop(e, residentTrainingDestination{campaign: true})
		w.placeOnFloor(e, stop.floor, stop.x, stop.y, e.dir)
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: trainingCampaignID, ConfirmGold: true, GoldLimit: price})
		if task == nil {
			t.Error(res)
			return
		}
		task.training.wins = 7
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 600 {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			if e.assistTask != task || task.state != "running" || task.training.visits > 0 && w.trainingCampaignAtStop(e) {
				break
			}
		}
		if e.assistTask != task || task.state != "running" || e.floor != stop.floor || !w.trainingCampaignAtStop(e) || task.training.visits != 1 || task.training.wins != 7 || task.training.budget != 0 || gold-e.char.Gold != price || w.belowEncounterHP(e, 95) || e.pets.Battle != battlePet || e.pets.Ride != ride {
			t.Errorf("clinic did not resume training: %s %s floor %d visits %d wins %d left %d cost %d/%d", task.state, task.detail, e.floor, task.training.visits, task.training.wins, task.training.budget, gold-e.char.Gold, price)
			return
		}
		e.char.HP = maxHP / 4
		for range 10 {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if task.training.visits != 1 || e.char.Gold != gold-price || task.state == "running" {
			t.Error("exhausted allowance did not stop care", task.state)
		}
	})
}

func TestTrainingAvoidsBlockedArea(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 62)
		e.char.Hometown, e.char.Elder, e.char.Level = 1, -1, 26
		d := residentTrainingDestination{campaign: true}
		original := w.trainingCampaignStop(e, d)
		if original.floor == 0 {
			t.Error("no original area")
			return
		}
		e.aiActor.resident.downGuard.blocked = map[int]time.Time{original.encounter: w.now().Add(2 * time.Hour)}
		other, detail := w.trainingCampaignPlan(e, d)
		if detail != "" || other.floor == 0 || other.encounter == original.encounter || !w.residentDownBlocked(e, original.encounter) {
			t.Error("failed to pick alternative while preserving ban", original, other, detail)
		}
	})
}

func TestTrainingWaitsForFreshFloorDown(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 67, 62)
		e.char.Hometown, e.char.Elder, e.char.Level, e.char.HP = 1, -1, 135, -1
		if p := w.petAt(e, e.pets.Battle); p != nil {
			p.HP = w.petMaxHP(p)
		}
		r := e.aiActor.resident
		original := w.now
		defer func() { w.now = original }()
		now := w.now()
		w.now = func() time.Time { return now }
		floor := 60049
		r.downGuard.noteFloorDown(floor, now)
		task := &playerAssistTask{training: &playerAssistTraining{destination: residentTrainingDestination{campaign: true}}}
		if !w.restTraining(e, task) || !task.training.checkAgain.Equal(now.Add(residentDangerReportLifetime)) || !w.residentFreshOwnDownOnFloor(e, floor) {
			t.Error("failed to retain the floor protection deadline", task.training.checkAgain)
		}
		now = task.training.checkAgain
		if w.residentFreshOwnDownOnFloor(e, floor) || w.restTraining(e, task) {
			t.Error("expired floor evidence should not cause another wait")
		}
	})
}
