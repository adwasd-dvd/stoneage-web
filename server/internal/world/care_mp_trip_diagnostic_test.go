package world

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"testing"
	"time"

	"sa/server/internal/data"
)

// TestResidentPetReturnMPPriceDiagnostic2709 is separate from the five original
// return assertions. Compare two real items, then isolate the MP price using
// two independent instances of the SAME item and the same spell. The second
// pair uses the existing equipment override as a fixture, not a catalog claim.
func TestResidentPetReturnMPPriceDiagnostic2709(t *testing.T) {
	g := testWorldGame(t)
	const enemyID = 1481
	if g.Battle == nil || g.Battle.Enemies[enemyID] == nil || g.Battle.Temps[g.Battle.Enemies[enemyID].TempNo] == nil {
		t.Fatalf("diagnostic input: missing enemy %d or its template", enemyID)
	}
	realFree, realPaid := residentMPTripItems2709(t, g)
	type trial struct {
		name     string
		def      *data.ItemDef
		price    int
		override bool
	}
	trials := []trial{
		{"catalog_zero_mp", realFree, 0, false},
		{"catalog_paid_mp", realPaid, realPaid.MagicMP, false},
		{"same_item_override_zero_mp", realPaid, 0, true},
		{"same_item_override_paid_mp", realPaid, realPaid.MagicMP, true},
	}
	type start struct {
		state                        residentMPTripSample2709
		pet                          Pet
		gear                         Item
		bag                          string
		battle, ride, slot, nurseFee int
	}
	starts := make([]*start, len(trials))
	for i, tc := range trials {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setupWithGame(t, g)
			var inputErr error
			var tr residentMPTripTrace2709
			w.Do(func() {
				now := time.Unix(1_800_000_000, 0)
				w.now = func() time.Time { return now }
				w.rnd = rand.New(rand.NewPCG(2709, enemyID))
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					inputErr = err
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				r := p.resident
				door := r.circuit.enterClinic[r.doorOffset]
				e := w.placeAIActor(p, fishingVillage, door.x-2, door.y)
				if e == nil {
					inputErr = fmt.Errorf("resident not placed")
					return
				}
				e.char.Level, e.char.HP, e.char.MP = 30, -1, 0
				clear(e.pets.Pets[:])
				// The generated starter pets were discarded as in the old test.
				// Seed this pet independently of starter or gear generation.
				w.rnd = rand.New(rand.NewPCG(enemyID, 2709))
				pet := w.petFromEnemy(g.Battle.Enemies[enemyID])
				pet.HP = 1
				e.pets.Pets[0], e.pets.Battle, e.pets.Ride = pet, 0, -1
				slot := data.EquipSlot(tc.def.Type)
				// Resolve the gear roll on its own stream so a different number
				// of random equipment modifiers cannot shift future world draws.
				runRNG := w.rnd
				w.rnd = rand.New(rand.NewPCG(2709, 15))
				gear := w.newItem(tc.def)
				w.rnd = runRNG
				if tc.override {
					gear.Magic = &[2]int{tc.def.MagicID, tc.price}
				}
				e.inv[slot] = gear
				nurse := w.careNurse(r.circuit)
				if nurse == nil {
					inputErr = fmt.Errorf("no native nurse")
					return
				}
				fee := healerCost(e, nurse, false, true)
				e.char.Gold = fee - 1
				r.returning, r.clinicVisited = true, false
				m, price := w.equipMagic(e, slot)
				if m == nil || m.ID != tc.def.MagicID || price != tc.price || fee <= 0 {
					inputErr = fmt.Errorf("item %d slot %d: equipped spell or actual MP price differs from input; MP price=%d nurse quote=%d", gear.ID, slot, price, fee)
					return
				}
				t.Logf("input item=%d slot=%d spell=%d actual-cost=%d field=%d target=%d nurse-MP-quote=%d mods=%v resist=%v rolled-mods=%v rolled-resist=%v dur=%d override=%v",
					gear.ID, slot, m.ID, price, m.Field, m.Target, fee, tc.def.Mods, tc.def.Resist, gear.Mods, gear.Resist, gear.Dur, tc.override)
				s := tr.read(w, e, pet, 0, "before-first-step")
				slotAtZero, actual, selected := w.residentHealingSpirit(e, s.PetMax-s.PetHP, e.char.MP, false, true)
				selectedID := -1
				if selected != nil {
					selectedID = selected.ID
				}
				t.Logf("field choice at MP=0: slot=%d spell=%d cost=%d", slotAtZero, selectedID, actual)
				if !s.SamePet || !s.Hurt || !s.ReturnNeedsClinic || s.PetHP != 1 || s.PetMax <= 1 ||
					(tc.price == 0 && (slotAtZero != slot || selectedID != m.ID || actual != 0)) || (tc.price > 0 && selected != nil) {
					inputErr = fmt.Errorf("start calibration or competing spirit differs: %+v", s)
					return
				}
				gearWithoutOverride := *gear
				gearWithoutOverride.Magic = nil
				invWithoutTestGear := *e.inv
				invWithoutTestGear[slot] = nil
				starts[i] = &start{s, *pet, gearWithoutOverride, invWithoutTestGear.String(), e.pets.Battle, e.pets.Ride, slot, fee}
				// Match the five original cases' time scale and controller order.
				for tick := 1; tick <= 400; tick++ {
					now = now.Add(time.Second)
					p.nextStep = now
					w.stepAIResident(e)
					tr.read(w, e, pet, tick, "resident-step")
					w.tickPlayerAssistTasks()
					tr.read(w, e, pet, tick, "assist-tick")
					if !r.returning || r.clinicVisited {
						break
					}
				}
				if w.Panics() != 0 {
					inputErr = fmt.Errorf("world panic")
				}
			})
			tr.log(t)
			if inputErr != nil || starts[i] == nil || w.Panics() != 0 {
				t.Fatalf("diagnostic not calibrated: %v", inputErr)
			}
			last := tr.last
			if !last.SamePet || last.PetHP != last.PetMax || tr.assetDelta || last.MP != 0 {
				t.Error("same pet must recover, without an observed MP or stone change")
			}
			if tc.price == 0 {
				if tr.firstHeal.Tick == 0 || tr.firstHeal.Floor != tr.first.Floor || tr.firstHeal.Phase != "resident-step" ||
					tr.started.Tick != 0 || tr.arrived.Tick != 0 || last.Returning || !last.AtHome {
					t.Error("hypothesis not reproduced: no verified field heal followed by home without a clinic trip")
				}
			} else if tr.started.Tick == 0 || tr.arrived.Tick == 0 || !last.ClinicVisited ||
				tr.firstHeal.Tick == 0 || !tr.firstHeal.AtClinic {
				t.Error("paid-spell control did not complete real free pet treatment at the clinic")
			}
		})
	}
	if starts[0] != nil && starts[1] != nil {
		a, b := starts[0], starts[1]
		t.Logf("real-item differences: slot %d/%d, roll equal=%v, max HP %d/%d, max MP %d/%d, nurse MP quote %d/%d",
			a.slot, b.slot, a.gear.Mods == b.gear.Mods && reflect.DeepEqual(a.gear.Resist, b.gear.Resist),
			a.state.MaxHP, b.state.MaxHP, a.state.MaxMP, b.state.MaxMP, a.nurseFee, b.nurseFee)
		if !reflect.DeepEqual(a.pet, b.pet) || a.battle != b.battle || a.ride != b.ride ||
			a.bag != b.bag || a.state.HP != b.state.HP || a.state.MP != b.state.MP || a.state.Gold != b.state.Gold ||
			a.state.Floor != b.state.Floor || a.state.X != b.state.X || a.state.Y != b.state.Y {
			t.Error("real-item pair has unequal pet, bag, starting assets or route")
		}
	}
	if starts[1] != nil && starts[2] != nil && starts[3] != nil {
		if !reflect.DeepEqual(starts[1], starts[3]) || !reflect.DeepEqual(starts[2], starts[3]) {
			t.Error("fee-only pair differs before the first step beyond the MP override")
		}
	} else {
		t.Error("fee-only start comparison incomplete")
	}
}

func residentMPTripItems2709(t *testing.T, g *data.Game) (*data.ItemDef, *data.ItemDef) {
	t.Helper()
	// The ok reference and the repository fallback are different catalogs.
	// Accept only the checked identity, spell, slot and price of each pair.
	for _, p := range []struct{ free, paid, freeSpell, paidSpell, price, slot int }{
		{20854, 19017, 15, 15, 12, data.SlotDeco1},
		{20627, 2922, 11, 15, 15, data.SlotBody},
	} {
		valid := func(id, spell, price int) bool {
			d := g.Items[id]
			if d == nil {
				t.Logf("catalog item %d absent", id)
				return false
			}
			m := g.Battle.Magics[d.MagicID]
			slot := data.EquipSlot(d.Type)
			t.Logf("catalog item key=%d id=%d slot=%d spell=%d price=%d", id, d.ID, slot, d.MagicID, d.MagicMP)
			return d.ID == id && slot == p.slot && d.MagicID == spell && d.MagicMP == price &&
				m != nil && m.Func == "MAGIC_OtherRecovery" && m.Field != 1 && m.Target == 1
		}
		freeOK, paidOK := valid(p.free, p.freeSpell, 0), valid(p.paid, p.paidSpell, p.price)
		if freeOK && paidOK {
			return g.Items[p.free], g.Items[p.paid]
		}
	}
	t.Fatal("execution catalog matches neither checked real-item pair; do not silently substitute or skip")
	return nil, nil
}

type residentMPTripSample2709 struct {
	Tick, Floor, X, Y, PetHP, PetMax, HP, MaxHP, MP, MaxMP, Gold                 int
	Phase, TaskID, Goal                                                          string
	Returning, ClinicVisited, AtClinic, AtHome, SamePet, Hurt, ReturnNeedsClinic bool
}

type residentMPTripTrace2709 struct {
	first, afterStep, afterAssist, firstHeal, started, arrived, last residentMPTripSample2709
	clinic                                                           *playerAssistTask
	result                                                           assistTaskResult
	assetDelta                                                       bool
}

func (tr *residentMPTripTrace2709) read(w *World, e *entity, pet *Pet, tick int, phase string) residentMPTripSample2709 {
	r := e.aiActor.resident
	hp, mp := w.maxHPMP(e)
	s := residentMPTripSample2709{Tick: tick, Phase: phase, Floor: e.floor, X: e.x, Y: e.y,
		PetHP: pet.HP, PetMax: w.petMaxHP(pet), HP: e.char.HP, MaxHP: hp, MP: e.char.MP, MaxMP: mp, Gold: e.char.Gold,
		Returning: r.returning, ClinicVisited: r.clinicVisited, AtClinic: e.floor == r.circuit.clinicFloor, AtHome: e.floor == r.circuit.homeFloor,
		SamePet: e.pets.Pets[0] == pet, Hurt: w.petsHurt(e), ReturnNeedsClinic: w.residentReturnNeedsClinic(e), Goal: e.aiActor.goal}
	if run := r.sharedAssist; run != nil {
		s.TaskID = run.id
		if run.id == clinicCareScript.ID && tr.started.Tick == 0 {
			tr.started, tr.clinic = s, run.task
		}
	}
	if tr.clinic != nil {
		tr.result = tr.clinic.result()
	}
	if tick == 0 {
		tr.first = s
	} else {
		if s.AtClinic && tr.arrived.Tick == 0 {
			tr.arrived = s
		}
		if s.PetHP > tr.last.PetHP && tr.firstHeal.Tick == 0 {
			tr.firstHeal = s
		}
		if tick == 1 && phase == "resident-step" {
			tr.afterStep = s
		}
		if tick == 1 && phase == "assist-tick" {
			tr.afterAssist = s
		}
		tr.assetDelta = tr.assetDelta || s.Gold != tr.first.Gold || s.MP != tr.first.MP
	}
	tr.last = s
	return s
}

func (tr *residentMPTripTrace2709) log(t *testing.T) {
	t.Helper()
	t.Logf("before=%+v\nafter-first-resident=%+v\nafter-first-assist=%+v", tr.first, tr.afterStep, tr.afterAssist)
	t.Logf("first-HP-gain=%+v\nfirst-clinic-task=%+v\nfirst-clinic-floor=%+v\nend=%+v\nclinic-result=%+v paid=%d sampled-asset-change=%v",
		tr.firstHeal, tr.started, tr.arrived, tr.last, tr.result, tr.first.Gold-tr.last.Gold, tr.assetDelta)
}
