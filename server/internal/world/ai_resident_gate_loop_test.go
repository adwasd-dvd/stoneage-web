package world

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestAIHistorySkipsRecentIdenticalStateLine(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		w.RecordAIHistory = true
		now := time.Unix(1_800_000_000, 0)
		w.now = func() time.Time { return now }
		p := &aiActorProfile{}
		w.recordAIProfileState(p, "补给", "先回村准备")
		now = now.Add(time.Second)
		w.recordAIProfileState(p, "补给", "先回村准备")
		w.recordAIProfile(p, "换练级点", "去别处")
		w.recordAIProfileState(p, "补给", "先回村准备")
		if len(p.history) != 2 {
			t.Fatalf("a repeated state line within the window should be kept once, got %d entries", len(p.history))
		}
		w.recordAIProfileState(p, "出售", "先回村准备")
		if len(p.history) != 3 {
			t.Fatal("the same text under another kind is a different line")
		}
		now = now.Add(aiHistoryRepeatWindow*time.Second + time.Second)
		w.recordAIProfileState(p, "补给", "先回村准备")
		if len(p.history) != 4 {
			t.Fatal("the line should be recorded again after the window")
		}
		for i := range aiHistoryRepeatScan {
			w.recordAIProfile(p, "升级", strings.Repeat("·", i+1))
		}
		w.recordAIProfileState(p, "补给", "先回村准备")
		if got := p.history[len(p.history)-1].Text; got != "先回村准备" {
			t.Fatalf("a line beyond the scanned tail is recorded again, last=%q", got)
		}
		n := len(p.history)
		w.recordAIProfile(p, "补给", "先回村准备")
		if len(p.history) != n+1 {
			t.Fatal("an ordinary record is never folded into an earlier one")
		}
	})
}

// #672 review: two separate sales that read the same are both credited and
// both kept on record.
func TestResidentIdenticalSalesKeepEachHistoryLine(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 2002, 15, 21)
		e.inv = &inventory{}
		for _, slot := range []int{data.SlotDeco1, data.SlotDeco2} {
			e.inv[slot] = w.newItem(g.Items[1206])
			e.inv[slot].Mods[data.ModDef] += 10
		}
		if ok, _ := w.exAddItems(e, "1206"); !ok {
			t.Fatal("could not give the retired accessory")
		}
		offer := w.residentGearOffer(e, 2002, false)
		if offer.shop == nil {
			t.Fatal("the native shop should buy the retired accessory")
		}
		w.placeOnFloor(e, 2002, offer.shop.x, offer.shop.y+1, 0)
		sales := func() []string {
			var lines []string
			for _, h := range p.history {
				if h.Kind == "出售" {
					lines = append(lines, h.Text)
				}
			}
			return lines
		}
		for i := range 3 {
			if i > 0 {
				if ok, _ := w.exAddItems(e, "1206"); !ok {
					t.Fatal("could not give the retired accessory")
				}
			}
			gold := e.char.Gold
			if !w.sellResidentGear(e) || e.char.Gold <= gold {
				t.Fatalf("sale %d was not credited", i+1)
			}
		}
		lines := sales()
		if len(lines) != 3 || lines[1] != lines[2] {
			t.Fatalf("each sale should keep its own line, got %q", lines)
		}
	})
}

// gateBounceFixture is a level-52 resident on the fishing meadow, with no
// safe training spot nearby, that walks back into the village (#647).
type gateBounceFixture struct {
	w     *World
	p     *aiActorProfile
	e     *entity
	pet   *Pet
	trial *residentTrainingTrial
	now   time.Time
}

func newGateBounceFixture(t *testing.T, w *World) *gateBounceFixture {
	t.Helper()
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	p := w.aiActors.profiles[aiCompanionProfiles]
	e := w.placeAIActor(p, fishingOutskirts, 114, 662)
	e.char.Level, e.char.HP, e.char.Gold, e.char.Charm, e.noenemy = 52, -1, 120, 100, 1
	pet := w.petAt(e, e.pets.Battle)
	pet.Level, pet.LimitLevel, pet.VariableAI = 25, 25, -100000
	f := &gateBounceFixture{w: w, p: p, e: e, pet: pet, trial: &p.resident.training, now: w.now()}
	w.now = func() time.Time { return f.now }
	return f
}

func (f *gateBounceFixture) walkIn(t *testing.T) {
	t.Helper()
	f.trial.nextAdvice = time.Time{}
	f.w.seekResidentTraining(f.e)
	for range 20 {
		if f.e.floor == fishingVillage {
			return
		}
		f.now = f.now.Add(time.Second)
		f.e.stepTokens = 2
		f.w.stepResidentGateLayover(f.e)
	}
	t.Fatalf("resident did not walk back in: map %d (%d,%d) %q", f.e.floor, f.e.x, f.e.y, f.p.goal)
}

// sendOut stands for a plan that walks the resident straight back out to
// the same map, which still has nothing for it.
func (f *gateBounceFixture) sendOut() {
	f.w.placeOnFloor(f.e, fishingOutskirts, 114, 662, f.e.dir)
	f.trial.gateLayover = false
}

func (f *gateBounceFixture) step() {
	f.now = f.now.Add(time.Second)
	f.e.stepTokens = 2
	f.p.nextStep, f.p.pacedStep = time.Time{}, time.Time{}
	f.w.stepAIResident(f.e)
}

// bounce brings the resident in, out and in again, so it is held.
func (f *gateBounceFixture) bounce(t *testing.T) {
	t.Helper()
	f.walkIn(t)
	if f.trial.gateBounces != 0 || f.w.residentGateHeld(f.e) {
		t.Fatal("a first return is not a bounce")
	}
	f.now = f.trial.gateRecheck
	f.sendOut()
	f.walkIn(t)
	if f.trial.gateBounces != 1 || !f.trial.gateRecheck.Equal(f.now.Add(2*residentGateRecheck)) || !f.w.residentGateHeld(f.e) {
		t.Fatalf("second return should double the wait and hold: bounces=%d recheck in %s",
			f.trial.gateBounces, f.trial.gateRecheck.Sub(f.now))
	}
}

// #647: a resident that bounced through the fishing-village gate waits
// inside instead of crossing back out on the next step.
func TestResidentGateBounceHoldsResidentInVillage(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		f := newGateBounceFixture(t, w)
		f.bounce(t)
		n := 0
		for _, h := range f.p.history {
			if strings.Contains(h.Text, "先回村准备") {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("the repeated supply line should be on record once, got %d", n)
		}
		f.trial.gateLayover = false // a plan that would otherwise walk it out
		for range 60 {
			f.step()
			if f.e.floor != fishingVillage {
				t.Fatalf("held resident left the village: map %d (%d,%d) %q", f.e.floor, f.e.x, f.e.y, f.p.goal)
			}
		}
		f.pet.Level++
		if w.residentGateHeld(f.e) || f.trial.gateBounces != 0 {
			t.Fatal("a change of the resident's own state should end the hold")
		}
	})
}

// #647 review: a resident that holds an active activity script and comes
// back through the gate a second time. The script runs through the hold, so
// the quest keeps moving, but it does not clear the bounce count: once the
// script stops the resident waits inside again, and the next return still
// doubles the wait instead of starting over.
func TestResidentGateHoldLetsScriptRunWithoutResettingBounces(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		f := newGateBounceFixture(t, w)
		e, r, trial := f.e, f.p.resident, f.trial
		f.bounce(t)

		// A quest script picked up inside the village while held: it walks
		// one step inside the village and waits once, then ends.
		target := aiWaypoint{}
		for _, d := range [][2]int{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {-1, -1}, {1, -1}, {-1, 1}} {
			if x, y := e.x+d[0], e.y+d[1]; w.aiWalkable(e.floor, x, y) {
				target = aiWaypoint{x: x, y: y}
				break
			}
		}
		if target == (aiWaypoint{}) {
			t.Fatalf("no walkable tile next to (%d,%d)", e.x, e.y)
		}
		program := &activities.Script{ID: "gate-hold-quest", Title: "村内任务", Category: "任务", Code: [][]string{
			{"walkpos", strconv.Itoa(target.x), strconv.Itoa(target.y)}, {"delay", "2000"}, {"end"},
		}}
		w.startResidentScript(e, program)
		run := r.script
		if w.residentGateHeld(e) {
			t.Fatal("an active script should run through the hold")
		}
		for range 30 {
			if r.script == nil {
				break
			}
			f.step()
			if e.floor != fishingVillage {
				t.Fatalf("scripted resident left the village: map %d (%d,%d) %q", e.floor, e.x, e.y, f.p.goal)
			}
		}
		// walkpos advances only once the target is reached.
		if r.script != nil || run.pc < len(program.Code)-1 {
			t.Fatalf("the script was starved by the hold: running=%v pc=%d at (%d,%d) %q",
				r.script != nil, run.pc, e.x, e.y, f.p.goal)
		}
		if trial.gateBounces != 1 || !f.now.Before(trial.gateRecheck) || !w.residentGateHeld(e) {
			t.Fatalf("the script should not end the hold: bounces=%d recheck in %s",
				trial.gateBounces, trial.gateRecheck.Sub(f.now))
		}
		trial.gateLayover = false // a plan that would otherwise walk it out
		for range 20 {
			f.step()
			if e.floor != fishingVillage {
				t.Fatalf("held resident left after its script: map %d (%d,%d) %q", e.floor, e.x, e.y, f.p.goal)
			}
		}

		// Third return soon after the wait: the wait doubles again.
		f.now = trial.gateRecheck
		f.sendOut()
		f.walkIn(t)
		if trial.gateBounces != 2 || !trial.gateRecheck.Equal(f.now.Add(4*residentGateRecheck)) || !w.residentGateHeld(e) {
			t.Fatalf("third return should double the wait again: bounces=%d recheck in %s",
				trial.gateBounces, trial.gateRecheck.Sub(f.now))
		}

		// Quest progress the script makes is a change of the resident's own
		// state, and ends the hold.
		w.startResidentScript(e, &activities.Script{ID: "gate-hold-event", Title: "村内任务", Code: [][]string{{"end"}}})
		bit := 1
		for e.eventDone(bit) {
			bit++
		}
		e.setEventDone(bit)
		f.step()
		if r.script != nil || w.residentGateHeld(e) || trial.gateBounces != 0 {
			t.Fatalf("quest progress should end the hold: running=%v bounces=%d", r.script != nil, trial.gateBounces)
		}
	})
}

// #672 review: the hold keeps an ordinary retry with no safe training spot
// inside, but lets an accepted capture commission whose meadow offers the
// target walk out, without clearing the bounce count.
func TestResidentGateHoldLetsAcceptedCommissionAdvance(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		f := newGateBounceFixture(t, w)
		e, trial := f.e, f.trial
		f.bounce(t)
		e.aiActor.commission = store.Commission{ID: 1, Kind: "capture", Target: -1, State: "accepted"}
		if w.commissionHuntAdvances(e) || !w.residentGateHeld(e) {
			t.Fatal("a commission the meadow cannot serve should not lift the hold")
		}
		trial.gateLayover = false
		for range 10 {
			f.step()
			if e.floor != fishingVillage {
				t.Fatalf("held resident left for an unserved commission: map %d (%d,%d) %q", e.floor, e.x, e.y, f.p.goal)
			}
		}
		e.aiActor.commission.Target = 1 // Wuli on the meadow
		if !w.commissionHuntAdvances(e) || w.residentGateHeld(e) || trial.gateBounces != 1 {
			t.Fatalf("an accepted commission should run through the hold: advances=%v bounces=%d",
				w.commissionHuntAdvances(e), trial.gateBounces)
		}
		for range 30 {
			if e.floor != fishingVillage {
				break
			}
			f.step()
		}
		if e.floor != fishingOutskirts {
			t.Fatalf("the accepted commission did not leave the village: map %d (%d,%d) %q", e.floor, e.x, e.y, f.p.goal)
		}
	})
}

// #647 replay: a rebirth-campaign resident whose next cave quest cannot
// start in the fishing village was walked out by the village circuit and
// straight back in from the gate for that quest, about 700 times an hour.
func TestCampaignResidentDoesNotBounceAtVillageGate(t *testing.T) {
	for _, tc := range []struct {
		name string
		done []int
	}{
		{"shinku", nil},
		{"ruri", []int{40}},
		{"hekisei", []int{40, 39}},
		{"genou", []int{40, 39, 46}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				w.EnableFixedResidentLevelingCampaign()
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.key = "ai-player:v1:1:reef"
				gate := w.fishingResidentCircuit().leaveVillage[p.resident.doorOffset]
				e := w.placeAIActor(p, fishingVillage, gate.x-1, gate.y)
				e.char.Level, e.char.Trans, e.char.HP, e.char.Gold = 122, 3, -1, 99600
				e.setEventDone(4)
				for _, ev := range tc.done {
					e.setEventDone(ev)
				}
				now := w.now()
				w.now = func() time.Time { return now }
				crossings, floor := 0, e.floor
				for range 300 {
					now = now.Add(time.Second)
					e.stepTokens = 2
					p.nextStep, p.pacedStep = time.Time{}, time.Time{}
					w.stepAIResident(e)
					if e.floor != floor && (e.floor == fishingVillage || e.floor == fishingOutskirts) &&
						(floor == fishingVillage || floor == fishingOutskirts) {
						crossings++
					}
					floor = e.floor
				}
				t.Logf("crossings=%d map %d (%d,%d) goal=%q", crossings, e.floor, e.x, e.y, p.goal)
				if crossings > 4 {
					t.Fatalf("campaign resident crossed the village gate %d times in 5 minutes", crossings)
				}
			})
		})
	}
}
