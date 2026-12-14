package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentRouteWalk(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := contractTestResident(t, w, 2000, 61, 57)
		prepareSharedAssistResident(w, e)
		p := e.aiActor
		r := p.resident
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.residentPace = &residentPacing{hostLimit: 1}
		w.Rules.WalkSpeed = 3
		run := w.newResidentScriptRun(e, &activities.Script{ID: "walk", Category: "交通", Code: [][]string{{"walkpos", "54", "92"}, {"end"}}}, time.Minute)
		r.script = run
		p.nextStep = now.Add(residentStepGap)
		p.pacedStep = p.nextStep
		w.stepResidentScript(e)
		if w.residentPace.moves != 1 || !w.nextAssistWalk().Equal(now.Add(baseWalkStep)) {
			t.Errorf("first move %d, path %d, queued %v", w.residentPace.moves, len(r.path), w.nextAssistWalk())
			return
		}
		// A pending step must be invalidated even when its timer has fired.
		pending := w.assistWalks[e]
		start := now
		now = pending.at
		checkStop := func(reason string) {
			delete(w.assistWalks, e)
			pending.step()
			if w.residentPace.moves != 1 || !w.nextAssistWalk().IsZero() {
				t.Errorf("moved or requeued on %s", reason)
			}
		}
		run.pc++
		checkStop("changed script line")
		run.pc--
		expiry := run.expires
		run.expires = now
		checkStop("expiry")
		run.expires = expiry
		e.party = &party{}
		checkStop("joined party")
		e.party = nil
		p.nextStep = now.Add(time.Minute)
		checkStop("explicit wait")
		p.nextStep = p.pacedStep
		w.residentPace.hostLimit = 2
		checkStop("accelerated batch")
		w.residentPace.hostLimit = 1
		w.players[-100000] = &entity{}
		checkStop("human arrival")
		delete(w.players, -100000)
		w.assistWalks[e] = pending
		for i := 1; i <= 5; i++ {
			now = start.Add(time.Duration(i)*baseWalkStep - time.Millisecond)
			w.tickAssistWalks()
			if w.residentPace.moves != uint64(i) {
				t.Error("early movement")
			}
			now = now.Add(time.Millisecond)
			w.tickAssistWalks()
			if w.residentPace.moves != uint64(i+1) {
				t.Errorf("after %s, moves %d", now.Sub(start), w.residentPace.moves)
			}
		}
		if !w.nextAssistWalk().IsZero() || run.pc != 0 || !p.nextStep.Equal(start.Add(residentStepGap)) {
			t.Error("movement consumed decision slot")
		}
		t.Logf("same-map moves by %s: %d", now.Sub(start), w.residentPace.moves)
	})
}

func TestResidentRouteWalkAcrossTransportDeadline(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, script := ledgerResident(t, w, "on")
		prepareSharedAssistResident(w, e)
		p := e.aiActor
		r := p.resident
		w.residentPace = &residentPacing{hostLimit: 1}
		w.Rules.WalkSpeed = 3
		script.Category = "交通"
		script.Code = [][]string{{"delay", "1"}, {"walkpos", "54", "92"}, {"end"}}
		w.startResidentScript(e, script)
		r.script.pc = 1
		p.nextStep = now.Add(residentStepGap)
		p.pacedStep = p.nextStep
		w.stepResidentScript(e)
		stale, ok := w.assistWalks[e]
		if !ok || w.residentPace.moves != 1 {
			t.Fatalf("no pending move at %d (%d,%d)", e.floor, e.x, e.y)
		}
		*now = r.script.expires
		if !w.stepResidentScript(e) || r.scriptCheckpoint == nil || !w.resumeResidentScript(e) || r.script.pc != 1 {
			t.Fatal("expected resume on same walk line")
		}
		x, y := e.x, e.y
		stale.step()
		if x != e.x || y != e.y || w.residentPace.moves != 1 {
			t.Fatal("expired walk moved after resume")
		}
		p.nextStep = now.Add(residentStepGap)
		p.pacedStep = p.nextStep
		w.stepResidentScript(e)
		next, ok := w.assistWalks[e]
		if !ok || w.residentPace.moves != 2 || !next.at.After(*now) {
			t.Fatal("expected fresh movement timer after resume")
		}
		*now = next.at
		stale.step()
		w.tickAssistWalks()
		w.tickAssistWalks()
		if w.residentPace.moves != 3 || r.script.pc != 1 {
			t.Fatal("expected exactly one fresh step")
		}
	})
}
