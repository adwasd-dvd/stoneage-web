package world

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
)

func abuFirstFloorPair(t *testing.T, w *World) (*entity, *time.Time, int) {
	t.Helper()
	e, now, _ := waitCapResident(t, w, false)
	w.rnd = rand.New(rand.NewPCG(15, 937))
	w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
	r := e.aiActor.resident
	r.training.gateLayover = false
	r.doorOffset = 0
	e.char.Charm, e.char.Hometown, e.char.Gold = 100, 1, 6500
	e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 200, 200, 200, 80
	e.setEventNow(2)
	e.setEventDone(4)
	e.pets.Ride, e.pets.LearnRide = -1, 0
	old := e.pets.Battle
	for i := range e.pets.Pets {
		if i != old {
			e.pets.Pets[i] = nil
		}
	}
	growHeroHunter(w, e)
	veteran := w.petAt(e, old)
	veteran.HP, veteran.VariableAI = w.petMaxHP(veteran), 10000
	p := w.petFromEnemy(w.game.Battle.Enemies[983])
	p.Owner, p.Level, p.GetLevel = e.char.ID, 24, 1
	p.Vital, p.Str, p.Tgh, p.Dex = 5000, 5000, 5000, 5000
	p.Born = &[4]int{1000, 1000, 1000, 1000}
	p.HP, p.VariableAI = w.petMaxHP(p), 10000
	slot := e.pets.free()
	e.pets.Pets[slot] = p
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.inv = &inventory{}
	return e, now, slot
}

func TestResidentAbuFirstFloorOffer(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, slot := abuFirstFloorPair(t, w)
		old := e.pets.Battle
		veteran, p := w.petAt(e, old), w.petAt(e, slot)
		p.Level = 23
		if w.residentMountAbuReady(e, slot) || w.residentPetPracticeOffer(e) != slot {
			t.Error("lost village practice at 23")
		}
		p.Level = 24
		e.char.Gold = 0
		if w.residentMountAbuReady(e, slot) {
			t.Error("sent underfunded resident")
		}
		e.char.Gold = 6500
		veteran.HP = 1
		if w.residentMountAbuReady(e, slot) {
			t.Error("sent injured escort")
		}
		veteran.HP = w.petMaxHP(veteran)
		p.HP = 1
		if w.residentMountAbuReady(e, slot) {
			t.Error("sent injured trainee")
		}
		p.HP = w.petMaxHP(p)
		p.CommissionID = 1
		if w.residentMountAbuReady(e, slot) {
			t.Error("sent commissioned pet")
		}
		p.CommissionID = 0
		if w.residentPetPracticeOffer(e) != slot || e.pets.Battle != old {
			t.Error("expected non-mutating offer at 24")
		}
	})
}

func TestResidentAbuFirstFloorReturn(t *testing.T) {
	for _, scenario := range []string{"full", "urgent", "exhausted"} {
		t.Run(scenario, func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				e, now, slot := abuFirstFloorPair(t, w)
				r := e.aiActor.resident
				veteran, p := w.petAt(e, e.pets.Battle), w.petAt(e, slot)
				r.intent = residentIntent{Goal: "pet", Until: now.Add(time.Minute)}
				if !w.stepResidentPetPracticeFor(e, nil) || r.previousBattlePet != veteran || r.practicePet != p ||
					r.abuPracticePet != p || r.abuPracticeTarget != 25 || e.pets.Battle != slot {
					t.Error("missing supervised first-floor commitment")
					return
				}
				plan := w.residentAbuPetPractice(e)
				if plan.floor != 10001 || plan.target != 25 || plan.nextRoute != nil {
					t.Error("unexpected first leg")
					return
				}

				// Recreate the settlement boundary, then let the scheduler choose care and return.
				w.placeOnFloor(e, plan.floor, plan.anchor.x, plan.anchor.y, 0)
				r.trainingRoute = &residentDungeons[1]
				e.noenemy = 1
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					it := w.newItem(g.Items[1612])
					if i == data.EquipSlots+8 {
						it = w.newItem(g.Items[2414])
					} else if i > data.EquipSlots+8 {
						it.QuestReward = true
					}
					e.inv[i] = it
				}
				protected := slices.Clone(e.inv[data.EquipSlots+8:])
				p.Exp = g.Battle.NextLevelExp(24) - 1
				w.petGainExp(e, p, 1)
				if p.Level != 25 || w.freeBagSlots(e) != 0 {
					t.Error("expected simultaneous level and full bag")
					return
				}
				urgent := scenario != "full"
				if urgent {
					e.char.HP = 1
				}
				if scenario == "exhausted" {
					e.char.MP = 0
				}
				home := false
				for sec := 1; sec <= 300; sec++ {
					*now = now.Add(time.Second)
					e.stepTokens = 2
					w.stepAIActors(*now, true, false, false)
					hp, _ := w.maxHPMP(e)
					if urgent && sec == 1 && e.char.HP == 1 {
						t.Error("delayed emergency care")
						return
					}
					critical := e.char.HP >= 0 && e.char.HP*2 < hp
					if e.floor >= 10002 && e.floor <= 10006 || critical && (e.floor == r.circuit.marketFloor || e.fight != nil) {
						t.Error("unsafe detour")
						return
					}
					if e.floor == r.circuit.homeFloor || e.floor == fishingVillage {
						home = true
						if w.petAt(e, e.pets.Battle) != veteran || r.practicePet != nil {
							t.Error("escort not restored on return")
							return
						}
					}
					if home && (!urgent || e.floor == r.circuit.clinicFloor && (e.char.HP < 0 || e.char.HP >= hp)) {
						if w.petAt(e, slot) != p || e.char.Gold < w.residentProtectedGold(e) {
							t.Error("pet or reserve lost")
						}
						for _, it := range protected {
							if !slices.Contains(e.inv[:], it) {
								t.Error("protected item lost")
								return
							}
						}
						t.Logf("settled at +%ds", sec)
						return
					}
				}
				t.Errorf("return incomplete home=%t floor=%d hp=%d", home, e.floor, e.char.HP)
			})
		})
	}
}
