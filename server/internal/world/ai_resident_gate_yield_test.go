package world

import (
	"math/rand/v2"
	"testing"
	"time"
)

func TestGateYield(t *testing.T) {
	for _, mounted := range []bool{false, true} {
		gateYieldRun(t, mounted)
	}
}

func gateYieldRun(t *testing.T, mounted bool) {
	for _, level := range []int{103, 128} {
		w, _, _ := trainingCampaignTestWorld(t)
		w.Do(func() {
			w.rnd = rand.New(rand.NewPCG(32, 99))
			e, now, _ := waitCapResident(t, w, false)
			w.EnableResidentDecisionPoint()
			if err := w.EnableResidentWorkLedger("on"); err != nil {
				t.Fatal(err)
			}
			e.char.Level, e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex, e.char.Gold = level, 110, 85, 45, 88, 1500
			e.char.HP, e.char.MP = w.maxHPMP(e)
			pet := w.petAt(e, e.pets.Battle)
			for pet.Level < level-4 {
				w.petLevelUp(pet)
				pet.Level++
			}
			e.setEventDone(4)
			e.setEventDone(2)
			t.Log("HP", e.char.HP, w.petMaxHP(pet))
			pet.Level, pet.VariableAI = level-4, 10000
			pet.HP = w.petMaxHP(pet)
			if mounted {
				e.char.Sprite, e.char.Charm = 100005, 100
				m := w.petFromEnemy(w.game.Battle.Enemies[w.aiActorMountEnemy(e)])
				m.Owner, m.GetLevel, m.VariableAI = e.char.ID, 1, 10000
				for m.Level < level-4 {
					w.petLevelUp(m)
					m.Level++
				}
				m.HP = w.petMaxHP(m)
				e.pets.Pets[1], e.pets.Ride = m, -1
				w.maintainAIActorMount(e)
				t.Log("ride", e.pets.Ride, m.HP, w.rideRequirements(e, m, false))
			}
			r := e.aiActor.resident
			r.waitCap.lowerTierUntil = now.Add(time.Hour)
			d := w.diagnoseResidentTraining(e, residentVillageWait)
			r.nextGearSupply = now.Add(time.Hour)
			r.nextEnergySupply = now.Add(time.Hour)
			e.stepTokens = StepBurst
			w.commitResidentWaitIntent(e, residentBid{Goal: "forage", Reason: residentIdleForageReason}, *now)
			if len(d.candidates) == 0 || d.candidates[0].transport == nil {
				t.Fatal("missing stop")
			}
			spot := d.candidates[0]
			if !w.runResidentTrainingCandidate(e, &r.waitCap, spot, *now) || r.training.gateTransport.floor == 0 {
				t.Fatal("did not start walk")
			}
			if r.intent.Goal != "train" {
				t.Fatal("old hunt retained after departure")
			}
			last, arrived, gains := 0, false, 0
			for i := range 180 {
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				if e.fight != nil {
					before, from := e.char.Exp, e.floor
					w.aiBattleCommands(e)
					w.tryResolve(e.fight.room)
					if from == spot.floor && e.char.Exp > before {
						gains++
						t.Log(level, "xp", e.char.Exp-before)
					}
					continue
				}
				w.maintainAIActorMount(e)
				w.improveResidentBattlePet(e)
				w.stepAIResident(e)
				w.observeResidentWorkLedger(e)
				if last != e.floor || i%40 == 0 {
					t.Log(level, i, e.floor, e.x, e.y, e.char.Exp, e.aiActor.goal)
					last = e.floor
				}
				if !arrived && e.floor == fishingOutskirts {
					t.Fatal("diverted to village hunt before reaching training stop")
				}
				arrived = arrived || e.floor == spot.floor
				if gains >= 2 {
					break
				}
			}
			if !arrived {
				t.Errorf("Lv%d failed to reach selected floor %d, ended at %d", level, spot.floor, e.floor)
			}
		})
	}
}

func TestGateYieldProtectsEarnings(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Gold = 0
		idle := residentBid{Goal: "forage", Reason: residentIdleForageReason}
		w.commitResidentWaitIntent(e, idle, *now)
		w.releaseIdleForage(e, *now)
		if r.intent.Goal != "forage" {
			t.Error("interrupted emergency forage")
		}
		e.char.Gold = 10000
		r.gateFare = &residentEarnGoal{Target: 15000}
		w.releaseIdleForage(e, *now)
		if r.intent.Goal != "forage" {
			t.Error("interrupted funded trip")
		}
		r.gateFare = nil
		w.commitResidentWaitIntent(e, residentBid{Goal: "forage", Reason: "打猎补足药费"}, *now)
		w.releaseIdleForage(e, *now)
		if r.intent.Goal != "forage" {
			t.Error("interrupted other hunt")
		}
		w.commitResidentWaitIntent(e, idle, *now)
		prior := r.intent.Until
		if w.runResidentTrainingCandidate(e, &r.waitCap, residentLowerSpot{transport: &trainingTransportStop{floor: 999999}}, *now) || r.intent.Goal != "forage" {
			t.Error("invalid stop lost old intent")
		}
		w.releaseIdleForage(e, *now)
		if r.intent.Goal != "train" || !r.intent.Until.Equal(prior) {
			t.Error("did not yield remaining idle time")
		}
	})
}
