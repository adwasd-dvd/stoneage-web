package world

import (
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// First post-rest cooldown write, sampled inside the original A step. A
// future unpaired nextStep is a route guard, not an empty-path observation.
// The test never calls a route planner, mover, or observer to obtain evidence.
type continuityCooldownPoint2178 struct {
	frame continuityPaceFrame2178
	goal  aiWaypoint
	path  int
}

type continuityCooldownFirst2178 struct {
	active, done, truncated, changed, owned, reason bool
	before, token, walk, guard, writer, after       continuityCooldownPoint2178
	tokens, moves, empty, guards, writers           int
	walkPC, tokenPC                                 uintptr
	guardAt, writerAt                               int
	tick                                            int
	now, rest                                       time.Time
}

func (d *continuityCooldownFirst2178) sample(e *entity) {
	var pcs [64]uintptr
	n := runtime.Callers(3, pcs[:]) // Callers, sample, original fixture clock wrapper
	if n == 0 || n == len(pcs) {
		d.truncated = true
		return
	}
	frames := runtime.CallersFrames(pcs[:n])
	var leaf, caller, execute runtime.Frame
	var walk, step bool
	method := func(f runtime.Frame) string {
		_, name, _ := strings.Cut(f.Function, ").")
		return name
	}
	for i := 0; ; i++ {
		f, more := frames.Next()
		if i == 0 {
			leaf = f
		} else if i == 1 {
			caller = f
		}
		switch method(f) {
		case "executeResidentActivity":
			execute = f
		case "walkAIResidentWithWarp":
			walk = true
		case "stepAIResident":
			step = true
		}
		if !more {
			break
		}
	}
	if !step {
		return
	}
	r := e.aiActor.resident
	pt := continuityCooldownPoint2178{continuityPaceFrameAt2178(e), r.destination, len(r.path)}
	if !pt.frame.cooldown.Equal(d.before.frame.cooldown) && !d.changed {
		d.changed = true
		d.owned = d.writers == 1 && method(leaf) == "residentActivityBlocked" && method(caller) == "executeResidentActivity" && caller.Line == d.writerAt && pt.frame.cooldown.Equal(d.now.Add(time.Minute))
	}
	if d.changed {
		if d.owned && method(leaf) == "residentActivityBlocked" && method(caller) == "executeResidentActivity" && caller.Line == d.writerAt {
			d.reason = d.reason || strings.HasSuffix(pt.frame.goal, fmt.Sprintf(" · 原生寻路无法走到路标 (%d,%d)", d.walk.goal.x, d.walk.goal.y))
		}
		return
	}
	if walk && execute.PC != 0 {
		switch method(leaf) {
		case "takeStepToken":
			if method(caller) == "movePlayer" {
				d.tokens++
				d.token, d.tokenPC = pt, execute.PC
			}
		case "movePlayer": // its own w.now reads after position is committed
			d.moves++
			d.walk, d.walkPC = pt, execute.PC
		case "noteResidentNoPath": // only called by the actual empty path branch
			if method(caller) == "walkAIResidentWithWarp" {
				d.empty++
				d.walk, d.walkPC = pt, execute.PC
			}
		}
		return
	}
	switch method(leaf) {
	case "executeResidentActivity":
		if d.walkPC != 0 && d.writers == 0 {
			d.guards++
			d.guard, d.guardAt = pt, leaf.Line
		}
	case "residentActivityBlocked":
		if method(caller) == "executeResidentActivity" {
			d.writers++
			d.writer, d.writerAt = pt, caller.Line
		}
	}
}

func (d continuityCooldownFirst2178) verdict() string {
	if !d.done || d.truncated || !d.changed || !d.owned || !d.reason || d.guards != 1 || d.writers != 1 ||
		d.guardAt <= 0 || d.writerAt <= d.guardAt || d.walk.goal != d.guard.goal || d.writer.goal != d.guard.goal ||
		!d.guard.frame.next.Equal(d.writer.frame.next) || !d.guard.frame.paced.Equal(d.writer.frame.paced) ||
		!d.now.Before(d.guard.frame.next) || d.guard.frame.next.Equal(d.guard.frame.paced) ||
		!d.after.frame.cooldown.Equal(d.now.Add(time.Minute)) {
		return "inconclusive"
	}
	before, guard := d.before.frame, d.guard.frame
	switch {
	case d.empty == 1 && d.tokens == 0 && d.moves == 0 && d.walk.path == 0 &&
		d.walk.frame.next.Equal(d.now.Add(5*time.Second)) && d.walk.frame.next.Equal(guard.next):
		return "actual-empty-path"
	case d.empty == 0 && d.tokens == 1 && d.moves == 1 && d.tokenPC == d.walkPC && d.token.goal == d.walk.goal &&
		d.token.frame.at != d.walk.frame.at && d.walk.frame.at == guard.at && d.token.path > 0 &&
		d.token.frame.next.Equal(guard.next) && d.token.frame.paced.Equal(guard.paced) &&
		d.walk.frame.next.Equal(guard.next) && d.walk.frame.paced.Equal(guard.paced):
		if d.now.Before(d.rest) && before.next.Equal(d.rest) && guard.next.Equal(before.next) && guard.paced.Equal(before.paced) {
			return "moved-with-old-unready-rest-pair"
		}
		return "moved-with-other-unpaired-clock"
	default:
		return "inconclusive"
	}
}

// runVerdict emits exactly one diagnostic leaf. Its status describes the
// witness, not the original continuity assertion on the enclosing test.
func (d *continuityCooldownFirst2178) runVerdict(t *testing.T) {
	t.Helper()
	const prefix = "first_cooldown_write_"
	switch verdict := d.verdict(); verdict {
	case "actual-empty-path", "moved-with-old-unready-rest-pair", "moved-with-other-unpaired-clock":
		t.Run(prefix+verdict, func(t *testing.T) {})
	default:
		t.Run(prefix+"inconclusive", func(t *testing.T) {
			t.Fatal("first cooldown write not uniquely witnessed (missing, truncated, or ambiguous evidence)")
		})
	}
}

func (d continuityCooldownFirst2178) report(t *testing.T, origin time.Time) {
	t.Helper()
	if !d.done {
		t.Log("first-cooldown-write A verdict=inconclusive: no post-rest write witnessed during the original unpaid step")
		return
	}
	t.Logf("first-cooldown-write A verdict=%s tick=%d rest-until=%s step-ready=%t explicit-rest=%t owned=%t reason=%t truncated=%t goal=(%d,%d) reads token/move/empty/guard/write=%d/%d/%d/%d/%d guard-line=%d write-line=%d before=[%s] walk=[%s] guard=[%s] writer=[%s] after=[%s]",
		d.verdict(), d.tick, d.rest.Sub(origin), continuityGateReady2178(d.now, d.before.frame, false), d.now.Before(d.rest), d.owned, d.reason, d.truncated, d.walk.goal.x, d.walk.goal.y,
		d.tokens, d.moves, d.empty, d.guards, d.writers, d.guardAt, d.writerAt, d.before.frame.describe(origin),
		d.walk.frame.describe(origin), d.guard.frame.describe(origin), d.writer.frame.describe(origin), d.after.frame.describe(origin))
}

type continuityNativeRestGate2178 struct {
	waited, readyTick int
	invalid, paired   bool
}

func continuityGateReady2178(now time.Time, before continuityPaceFrame2178, fast bool) bool {
	return !now.Before(before.next) || fast && before.next.Equal(before.paced)
}

func (g *continuityNativeRestGate2178) observe(tick int, now, rest time.Time, before, after, inStep continuityPaceFrame2178, steps uint64, ledger, fast bool) {
	if g.readyTick != 0 {
		return
	}
	if now.Before(rest) && !continuityGateReady2178(now, before, fast) {
		if steps != 0 || before != after || ledger || !before.next.Equal(rest) {
			g.invalid = true
		}
		g.waited++
		return
	}
	if steps == 0 { // a ready slot alone does not show dispatch
		return
	}
	g.readyTick = tick
	g.paired = continuityGateReady2178(now, before, fast) && (!now.Before(rest) || fast) &&
		steps == 1 && ledger && inStep.next.Equal(now.Add(residentStepGap)) && inStep.next.Equal(inStep.paced)
}

func (g continuityNativeRestGate2178) ok() bool {
	return g.waited > 0 && !g.invalid && g.paired
}
