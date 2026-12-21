package world

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

type scriptHelpModel struct {
	input chan string
	reply chan string
}

func (m scriptHelpModel) Reply(ctx context.Context, _, input string) (string, error) {
	m.input <- input
	select {
	case reply := <-m.reply:
		return reply, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func useTestScriptHelp(w *World, ctx context.Context) scriptHelpModel {
	m := scriptHelpModel{input: make(chan string, 4), reply: make(chan string, 4)}
	w.UseAIDialogue(ctx)
	if w.aiActors == nil {
		w.aiActors = &aiActorRoster{}
	}
	w.UseAIActorBrain(NewAIDialogue(m, 0, "", "").NewActorBrain())
	return m
}

func nextScriptHelpFacts(t *testing.T, m scriptHelpModel) assistHelpFacts {
	t.Helper()
	select {
	case raw := <-m.input:
		if strings.Contains(raw, "private") || strings.Contains(raw, "goldOnHand") {
			t.Fatalf("the model received unnecessary data: %s", raw)
		}
		var facts assistHelpFacts
		if err := json.Unmarshal([]byte(raw), &facts); err != nil {
			t.Fatal(err)
		}
		return facts
	case <-time.After(2 * time.Second):
		t.Fatal("model was not called")
		return assistHelpFacts{}
	}
}

func TestScriptHelpPlayerPreviewsThenContinuesOriginal(t *testing.T) {
	checkPlayerHelpPreview(t, "walk")
}

func TestScriptHelpPlayerPreviewMixedFeatherHistory(t *testing.T) {
	checkPlayerHelpPreview(t, "mixed-walk")
}

func TestScriptHelpPlayerNativeFlightMixedFeatherHistory(t *testing.T) {
	checkPlayerHelpPreview(t, "mixed-flight")
}

func TestScriptHelpPlayerFlightNeedsFreshConsentAfterFill(t *testing.T) {
	checkPlayerHelpPreview(t, "mixed-flight-expired")
}

func TestScriptHelpPlayerNewForumFareInvalidatesPreview(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	checkPlayerHelpPreview(t, "new-forum-fare")
}

func TestScriptHelpPlayerFordeFlightMixedHistory(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	checkPlayerHelpPreview(t, "forde")
}

func checkPlayerHelpPreview(t *testing.T, scenario string) {
	t.Helper()
	w, client, id, program, now := gapPlayer(t, "private-player")
	item := villageFeather
	want := ScriptHelpStatus{
		PlayerFills: sharedFillCounts{Requested: 1, ModelFill: 1, Fill: 1},
		Routing:     scriptHelpRouting{PlayerOffers: 1, PlayerAttempts: 1},
		Player:      ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1},
	}
	expired := scenario == "mixed-flight-expired"
	newFare := scenario == "new-forum-fare"
	flight := newFare || scenario == "mixed-flight" || expired || scenario == "forde"
	mixedHistory := scenario != "walk"
	step := activities.Step{Task: "flight", Target: activities.Route{Action: "feather", Floor: fishingVillage, To: 3000}}
	var price int
	var lesson *experienceScript
	if mixedHistory {
		if scenario == "forde" {
			step.Target.To = 5000
			want.Player.TravelReference = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}
			want.Player.ForumFareWarning = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}
		}
		item = activities.ContractItem{Name: fmt.Sprintf("feather:%d", step.Target.To), Count: 1}
		want.Player.WithFeatherProof = 1
		want.Player.FeatherProof = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}
		want.Player.FeatherPriceConflict = want.Player.FeatherProof
		want.Player.FeatherNeedsRecheck = want.Player.FeatherProof
		w.Do(func() {
			author, clock, source := ledgerResident(t, w, "on")
			lesson = publishLedgerFlightUsing(t, w, author, clock, source, item.Name)
			addAlternativeFeatherRecords(w, lesson)
			if scenario == "forde" {
				seedForumFare(w, w.players[id], lesson)
			}
			// Publishing runs the resident interpreter before the player asks.
			routing := w.aiActors.scriptHelp.Routing
			want.Routing.InterpreterRetries = routing.InterpreterRetries
			want.Routing.InterpreterItemHandbacks = routing.InterpreterItemHandbacks
			price = lesson.spec.Price
			*now = w.now()
			w.now = func() time.Time { return *now }
		})
	}
	if !flight {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	}
	var original *playerAssistTask
	var m scriptHelpModel
	var pause string
	w.Do(func() {
		m = useTestScriptHelp(w, t.Context())
		if scenario == "forde" {
			loadTravelNotes(t, w.aiActors.brain, false)
		}
		e := w.players[id]
		if flight {
			// Start at an already authorized native flight, before the missing ticket check.
			original = &playerAssistTask{state: "running", confirmTravelTicket: true, goldRemaining: 10000}
			original.plan.ID = "test-player-flight"
			e.assistTask = original
			w.stepPlayerNativeActivity(e, original, step)
			if original.reason != assistReasonMissingItem || original.gap == nil {
				t.Fatalf("expected native ticket gap: %+v", original.result())
			}
			pause = original.help.pauseID
			return
		}
		original = e.assistTask
		if original == nil {
			t.Fatal("script did not start")
		}
		w.pausePlayerAssistForItem(e, item, "private failure detail")
		pause = original.help.pauseID
	})
	checkHistory := func(detail string) {
		t.Helper()
		wantNotes := 0
		if scenario == "forde" {
			wantNotes = 1
		}
		for _, hint := range []string{travelBudgetNote, travelWindowNote} {
			if strings.Count(detail, hint) != wantNotes {
				t.Fatalf("wrong guide for %s: %s", scenario, detail)
			}
		}
		for _, hint := range []string{"居民曾按现价购票并飞抵", "另有不同价格", "待复验"} {
			if strings.Contains(detail, hint) != mixedHistory {
				t.Fatalf("history mismatch %q: %s", hint, detail)
			}
		}
		if mixedHistory && (!strings.Contains(detail, fmt.Sprintf("落点地图 %d", step.Target.To)) || strings.Contains(detail, "other-price") || strings.Contains(detail, fmt.Sprint(price+1))) {
			t.Fatalf("wrong destination or exposed history: %s", detail)
		}
	}
	w.Do(func() {
		if len(original.gapView.gaps) != 1 || original.help.calls != 0 || w.players[id].char.Gold != 100000 {
			t.Error("pause must be available before help or purchase")
		}
	})
	var paused *proto.AssistTaskStatus
	for _, msg := range client.take() {
		if status, ok := msg.(*proto.AssistTaskStatus); ok && status.State == "paused" && status.HelpID == pause {
			paused = status
		}
	}
	if paused == nil || len(paused.Gaps) != 1 {
		t.Fatal("missing player pause")
	}
	checkHistory(paused.Gaps[0].Remedy)
	checkHistory(paused.Detail)
	if scenario == "forde" && !strings.Contains(paused.Detail, "论坛有本地图") {
		t.Fatal("missing forum notice")
	}
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
	facts := nextScriptHelpFacts(t, m)
	if scenario == "forde" && (facts.ForumFareWarning == "" || facts.Reference == nil || len(facts.Reference.Sections) != 2 || facts.TravelQuote == nil || !facts.TravelQuote.Group || facts.TravelQuote.Destination != 5000) {
		t.Fatal("player help missing scoped reference and native group quote")
	}
	if facts.Failure != assistReasonMissingItem || facts.Need != 1 || facts.Have != 0 || facts.FillGold <= 0 {
		t.Fatalf("missing item facts: %+v", facts)
	}
	if flight && (facts.Checkpoint.Action != "feather" || facts.Checkpoint.TargetFloor != step.Target.To ||
		facts.Checkpoint.Floor != step.Target.Floor || facts.Checkpoint.Script != original.plan.ID) {
		t.Fatalf("wrong flight checkpoint: %+v", facts.Checkpoint)
	}
	if mixedHistory && (facts.PriorFeatherFlight == "" || facts.FeatherPriceConflict == "" ||
		facts.FeatherNeedsRecheck == "" || facts.FillGold != price) {
		t.Fatalf("expected three history categories and the current quote: %+v", facts)
	}
	previewFill := func() *proto.AssistHelpStatus {
		t.Helper()
		m.reply <- `{"goal":"fill","reply":"private model text"}`
		waitActorCondition(t, w, func() bool {
			return original.help.request != nil && original.help.request.choice == "fill"
		})
		var preview *proto.AssistHelpStatus
		for _, msg := range client.take() {
			if status, ok := msg.(*proto.AssistHelpStatus); ok && status.State == "preview" && status.PauseID == pause {
				preview = status
			}
		}
		if preview == nil || preview.PreviewID == "" || strings.Contains(preview.Detail, "private") {
			t.Fatalf("expected server-rendered confirmation: %+v", preview)
		}
		checkHistory(preview.Detail)
		if !strings.Contains(preview.Detail, fmt.Sprintf("最多支付 %d 石币", facts.FillGold)) {
			t.Fatalf("preview missing the quoted limit: %s", preview.Detail)
		}
		return preview
	}
	preview := previewFill()
	w.Do(func() {
		e := w.players[id]
		w.settleAssistHelp(e, original, original.help.request, "fill", false)
		if got := w.aiActors.scriptHelp; got != want || original.help.request.previewID != preview.PreviewID {
			t.Errorf("duplicate preview changed request %+v", got)
		}
		if e.assistTask != original || e.char.Gold != 100000 {
			t.Fatal("preview spent gold or replaced the script")
		}
	})
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause, PreviewID: "previous-preview"})
	w.Do(func() {
		if e := w.players[id]; e.assistTask != original || e.char.Gold != 100000 {
			t.Fatal("an older preview must never approve the current quote")
		}
	})
	if newFare {
		w.Do(func() {
			e := w.players[id]
			q := original.help.request
			seedForumFare(w, e, lesson)
			fresh := w.assistHelpPlan(e, original)
			if !w.now().Before(q.deadline) || facts.ForumFareWarning != "" || fresh.ForumFareWarning == "" {
				t.Fatal("expected a new forum caution during a valid preview")
			}
			fresh.ForumFareWarning = ""
			if !q.plan.matches(fresh) {
				t.Fatal("something besides the forum caution changed")
			}
		})
	}
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause, PreviewID: preview.PreviewID})
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause, PreviewID: preview.PreviewID})
	if newFare {
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != original || original.state != "paused" || original.help.pauseID != pause ||
				original.help.request != nil || e.char.Gold != 100000 || w.contractItemCount(e, item) != 0 {
				t.Fatal("stale consent must leave the original pause intact and unspent")
			}
			if got := w.aiActors.scriptHelp.Player; got != want.Player {
				t.Fatalf("stale consent changed execution counters: %+v", got)
			}
		})
		stale := 0
		for _, msg := range client.take() {
			if status, ok := msg.(*proto.AssistHelpStatus); ok && status.PauseID == pause && status.State == "stale" {
				stale++
			}
		}
		if stale != 1 {
			t.Fatalf("duplicate confirmation produced %d stale responses, want one", stale)
		}
		// Ask again at the same pause. An old click must not consume the new quote.
		w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
		retry := nextScriptHelpFacts(t, m)
		if retry.Checkpoint != facts.Checkpoint || retry.ForumFareWarning == "" ||
			retry.FillGold != facts.FillGold || retry.PriorFeatherFlight != facts.PriorFeatherFlight {
			t.Fatalf("wrong re-diagnosis at the original pause: %+v", retry)
		}
		fresh := previewFill()
		if fresh.PreviewID == preview.PreviewID || !strings.Contains(fresh.Detail, retry.ForumFareWarning) {
			t.Fatal("expected a distinct preview with the new forum warning")
		}
		want.Routing.PlayerAttempts++
		want.Player.Requested++
		want.PlayerFills.Requested++
		want.PlayerFills.ModelFill++
		want.PlayerFills.Fill++
		want.Player.WithFeatherProof++
		want.Player.FeatherProof.Requested++
		want.Player.FeatherProof.FillOffered++
		want.Player.FeatherProof.ModelFill++
		want.Player.FeatherProof.Fill++
		want.Player.FeatherPriceConflict = want.Player.FeatherProof
		want.Player.FeatherNeedsRecheck = want.Player.FeatherProof
		want.Player.Valid++
		want.Player.Selected++
		want.Player.ForumFareWarning = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}
		w.AssistHelp(id, proto.AssistHelp{PauseID: pause, PreviewID: preview.PreviewID})
		w.Do(func() {
			e := w.players[id]
			q := original.help.request
			if e.assistTask != original || original.state != "paused" || q == nil || q.previewID != fresh.PreviewID ||
				e.char.Gold != 100000 || w.contractItemCount(e, item) != 0 || w.aiActors.scriptHelp != want {
				t.Fatal("old confirmation disturbed the replacement preview")
			}
		})
		confirm := proto.AssistHelp{PauseID: pause, PreviewID: fresh.PreviewID}
		w.AssistHelp(id, confirm)
		w.AssistHelp(id, confirm)
	}
	w.Do(func() {
		e := w.players[id]
		for range 600 {
			if e.assistTask == original {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != original || original.state != "running" || e.char.Gold != 100000-facts.FillGold ||
			w.contractItemCount(e, item) != 1 {
			t.Fatal("the original script should resume after exactly one purchase")
		}
		want.PlayerFills.Started, want.PlayerFills.Paid, want.PlayerFills.Executed = 1, 1, 1
		want.Player.Executed = 1
		if mixedHistory {
			want.Player.FeatherProof.Executed = 1
			want.Player.FeatherProof.FillExecuted = 1
			want.Player.FeatherPriceConflict = want.Player.FeatherProof
			want.Player.FeatherNeedsRecheck = want.Player.FeatherProof
		}
		if scenario == "forde" {
			want.Player.TravelReference.Executed = 1
			want.Player.TravelReference.FillExecuted = 1
		}
		if newFare || scenario == "forde" {
			want.Player.ForumFareWarning.Executed = 1
			want.Player.ForumFareWarning.FillExecuted = 1
		}
		if got := w.aiActors.scriptHelp.Player; got != want.Player {
			t.Fatalf("purchase should resume without crediting progress: %+v", got)
		}
		if flight {
			if e.floor != step.Target.Floor || (activities.Point{e.x, e.y}) != program.Anchor {
				t.Fatalf("purchase did not return to departure: %d/%d/%d", e.floor, e.x, e.y)
			}
			if expired {
				// Simulate lost travel consent after the separately approved purchase.
				original.confirmTravelTicket = false
				w.stepPlayerNativeActivity(e, original, step)
				if e.assistTask != original || original.state != "paused" || original.reason != assistReasonConfirmation ||
					original.ticket == "" || original.confirmTravelTicket || w.assistHelpCheckpoint(e, original) != facts.Checkpoint {
					t.Fatalf("expected fresh consent at the original flight checkpoint: %+v", original.result())
				}
				if e.floor != step.Target.Floor || (activities.Point{e.x, e.y}) != program.Anchor ||
					w.contractItemCount(e, item) != 1 || e.char.Gold != 100000-price {
					t.Fatal("unapproved flight changed departure, ticket or gold")
				}
				if got := w.aiActors.scriptHelp; got != want || original.help.calls != 1 {
					t.Fatalf("confirmation pause changed help counts: %+v calls=%d", got, original.help.calls)
				}
				return
			}
			w.stepPlayerNativeActivity(e, original, step)
			if e.floor != step.Target.To || w.contractItemCount(e, item) != 0 ||
				e.char.Gold != 100000-price || original.help.progress != nil || original.help.calls != int(want.Player.Requested) {
				t.Fatalf("flight floor=%d tickets=%d gold=%d calls=%d", e.floor, w.contractItemCount(e, item), e.char.Gold, original.help.calls)
			}
		} else {
			for range 60 {
				if e.assistTask == nil {
					break
				}
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
		}
		want.PlayerFills.Advanced = 1
		want.Player.Advanced = 1
		if scenario == "forde" {
			want.Player.TravelReference.Advanced = 1
			want.Player.TravelReference.FillAdvanced = 1
		}
		if newFare || scenario == "forde" {
			want.Player.ForumFareWarning.Advanced = 1
			want.Player.ForumFareWarning.FillAdvanced = 1
		}
		want.Player.FeatherProof.Advanced = min(1, want.Player.WithFeatherProof)
		want.Player.FeatherProof.FillAdvanced = min(1, want.Player.WithFeatherProof)
		want.Player.FeatherPriceConflict = want.Player.FeatherProof
		want.Player.FeatherNeedsRecheck = want.Player.FeatherProof
		want.Player.AdvancedWithFeatherProof = min(1, want.Player.WithFeatherProof)
		if got := w.aiActors.scriptHelp; got != want {
			t.Errorf("player progress %+v checkpoint %+v", got, facts.Checkpoint)
		}
		if !flight && original.result().State != assistTaskCompleted {
			t.Fatalf("the resumed script must reach its native destination: %+v", original.result())
		}
	})
}

func TestScriptHelpRejectsInvalidStaleAndTimedOutResults(t *testing.T) {
	for _, tc := range []struct {
		name, choice          string
		move, expire, replace bool
		want                  string
	}{
		{name: "invalid action", choice: "switch-script", want: "unavailable"},
		{name: "new location", choice: "check", move: true, want: "stale"},
		{name: "timeout", choice: "check", expire: true, want: "timeout"},
		{name: "new script", choice: "check", replace: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, client, id, program, now := gapPlayer(t, "private-check")
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
			w.Do(func() {
				e := w.players[id]
				original := e.assistTask
				w.pausePlayerAssistTaskFor(e, assistReasonNPC, "private NPC text")
				q := &assistHelpRequest{plan: w.assistHelpPlan(e, original), deadline: now.Add(assistHelpDeadline)}
				original.help.request = q
				if tc.move {
					e.x++
				}
				if tc.expire {
					*now = q.deadline
				}
				if tc.replace {
					e.assistTask = &playerAssistTask{state: "paused"}
				}
				client.take()
				w.settleAssistHelp(e, original, q, tc.choice, false)
				status, _ := find[*proto.AssistHelpStatus](client.take())
				if tc.want == "" && status != nil || tc.want != "" && (status == nil || status.State != tc.want || status.PreviewID != "") {
					t.Fatalf("response: %+v want %q", status, tc.want)
				}
				if e.assistTask.state != "paused" || e.char.Gold != 100000 {
					t.Fatal("a rejected result must leave the task and balance alone")
				}
			})
		})
	}
}

func TestScriptHelpResidentRetriesNativeStepAndDeduplicates(t *testing.T) {
	w, _, _ := setup(t)
	var m scriptHelpModel
	var e *entity
	var task *playerAssistTask
	var now time.Time
	var gold int
	w.Do(func() {
		p, actor, program := sharedAssistResidentFixture(t, w)
		e = actor
		gold = e.char.Gold
		now = w.now()
		w.now = func() time.Time { return now }
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.adaptiveTraining = true
		w.EnableResidentLedgerModel()
		p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
		m = useTestScriptHelp(w, t.Context())
		if !w.startResidentSharedAssist(e, program.ID, program.Title) {
			t.Fatal("resident script did not start")
		}
		task = e.assistTask
		to := program.Contract.Produces.At.Anchor
		task.hasRoute = true
		task.route = activities.Route{Floor: e.floor, Action: activities.RouteWalk, At: to}
		task.goal = aiWaypoint{x: to[0], y: to[1]}
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "private route detail")
		if !w.stepResidentSharedAssist(e) || !w.stepResidentSharedAssist(e) {
			t.Fatal("the original task should wait for its one request")
		}
		if got := w.aiActors.scriptHelp.Routing; got != (scriptHelpRouting{SharedChecks: 1}) {
			t.Errorf("poll counted twice: %+v", got)
		}
	})
	facts := nextScriptHelpFacts(t, m)
	if facts.PathRecheck != plainWalkRecheck || !facts.PathReachableNow || facts.Failure != assistReasonPath || facts.Checkpoint.Action != string(activities.RouteWalk) || facts.Attempts != 1 {
		t.Fatalf("wrong route facts: %+v", facts)
	}
	m.reply <- `{"goal":"retry"}`
	waitActorCondition(t, w, func() bool { return e.assistTask == task && task.state == "running" })
	w.Do(func() {
		// Repeating the same failure before the checkpoint advances goes
		// back through the normal handback and never gets a second call.
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "same step")
		if task.help.attempts != 2 {
			t.Errorf("repeated failure attempts = %d, want 2", task.help.attempts)
		}
		// Expire the resident-wide cooldown so it cannot mask duplicate calls.
		now = now.Add(5 * time.Minute)
		if w.stepResidentSharedAssist(e) {
			t.Error("repeated failure kept control from the resident planner")
		}
		r := e.aiActor.resident
		if e.assistTask != nil || r.sharedAssist != nil {
			t.Error("repeated failure did not clear the task and planner hold")
		}
		if r.sharedAssistHandback.reason != assistReasonPath || r.sharedAssistHandback.id != task.training.destination.program.ID {
			t.Error("planner did not receive the original route failure")
		}
		if got := w.aiActors.scriptHelp.ResidentPaths.WithRetry; got != (interpreterChoiceCounts{Requested: 1, ModelRetry: 1, Retry: 1, Executed: 1}) {
			t.Errorf("resident route choices %+v", got)
		}
		if got := w.aiActors.scriptHelp.Resident; got != (ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1, Handback: 1}) {
			t.Errorf("retry handback %+v", got)
		}
		if got := w.aiActors.scriptHelp.SharedSkips; got != (scriptHelpSkips{Used: 1}) {
			t.Errorf("duplicate checkpoint skips %+v", got)
		}
		if task.help.calls != 1 {
			t.Errorf("calls after retry = %d, want 1", task.help.calls)
		}
		if e.char.Gold != gold {
			t.Error("repeated failure changed the balance")
		}
	})
	select {
	case <-m.input:
		t.Fatal("duplicate resident diagnostic")
	default:
	}
}

func TestScriptHelpResidentPathRecheck(t *testing.T) {
	for _, tc := range []struct {
		name, choice                         string
		openAtRequest, openAtReply           bool
		learned, restored, noExit            bool
		freshWorld, freshProcess             bool
		disconnected, nearbyGoal             bool
		learnDetour, secondWalk              string
		budgetChange, blockDetour, afterMove string
		loseBudget                           bool
		deadlineFirst                        string
		delayFirstStep                       bool
	}{
		{name: "blocked keep", choice: "keep"},
		{name: "blocked check", choice: "check"},
		{name: "blocked retry", choice: "retry"},
		{name: "cleared check", choice: "check", openAtReply: true},
		{name: "cleared retry", choice: "retry", openAtReply: true},
		{name: "blocked again", choice: "retry", openAtRequest: true},
		{name: "ordinary check at deadline", choice: "check", openAtRequest: true, openAtReply: true, deadlineFirst: "callback"},
		{name: "stays clear", choice: "retry", openAtRequest: true, openAtReply: true},
		{name: "detour learned before reply", choice: "retry", openAtRequest: true, openAtReply: true, learnDetour: "before reply"},
		{name: "detour learned after reply", choice: "retry", openAtRequest: true, openAtReply: true, learnDetour: "after reply"},
		{name: "learned detour", choice: "retry", openAtRequest: true, openAtReply: true, learned: true},
		{name: "learned detour keep", choice: "keep", openAtRequest: true, openAtReply: true, learned: true},
		{name: "learned detour retry before deadline walks after deadline", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, delayFirstStep: true},
		{name: "learned detour retry after timeout handback", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, deadlineFirst: "planner"},
		{name: "learned detour retry at deadline before poll", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, deadlineFirst: "callback"},
		{name: "detour restored from another resident", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true},
		{name: "peer detour restored in a fresh world", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true, freshWorld: true},
		{name: "restored peer detour misses adjacent goal", choice: "retry", openAtRequest: true, openAtReply: true, restored: true, nearbyGoal: true},
		{name: "disconnected peer detour rejected in a fresh world", choice: "retry", openAtRequest: true, openAtReply: true, disconnected: true},
		{name: "peer detour restored alongside a disconnected fragment", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true, disconnected: true},
		{name: "peer detour restored after publisher exit", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true, freshProcess: true},
		{name: "shortened detour restored from another resident", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true, secondWalk: "shorter before request"},
		{name: "learned detour shortened before reply", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, secondWalk: "shorter before reply"},
		{name: "another resident shortens and saves detour before reply", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true, secondWalk: "shorter before reply"},
		{name: "another resident walks a longer detour before reply", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, restored: true, secondWalk: "longer before reply"},
		{name: "detour learned during budget wait", choice: "retry", openAtRequest: true, openAtReply: true, budgetChange: "learn detour"},
		{name: "shared slot lost after learning detour", budgetChange: "learn detour", loseBudget: true},
		{name: "learned detour blocked during budget wait", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, budgetChange: "block detour"},
		{name: "goal blocked during budget wait", choice: "retry", learned: true, budgetChange: "block goal"},
		{name: "goal cleared during budget wait", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, budgetChange: "clear goal"},
		{name: "learned detour blocked before reply", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, blockDetour: "before reply"},
		{name: "learned detour blocked after reply", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, blockDetour: "after reply"},
		{name: "learned detour blocked after first step", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, afterMove: "detour npc"},
		{name: "goal blocked after switching to ordinary route", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, afterMove: "block after reroute"},
		{name: "learned detour trapped after first step", choice: "retry", openAtRequest: true, openAtReply: true, learned: true, afterMove: "detour npc", noExit: true},
		{name: "blocked after first step", choice: "retry", openAtRequest: true, openAtReply: true, afterMove: "npc"},
		{name: "shared after first step", choice: "retry", openAtRequest: true, openAtReply: true, afterMove: "resident"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var w *World
			var m scriptHelpModel
			var e, blocker *entity
			var now time.Time
			var task *playerAssistTask
			var program *activities.Script
			var checkpoint assistHelpCheckpoint
			var request *assistHelpRequest
			var detour, ordinaryFallback, wakeRoute []assistRouteMove
			var publisher *aiActorProfile
			waitForBudget := tc.budgetChange != ""
			routing := scriptHelpRouting{SharedChecks: 1}
			hitChanged := tc.blockDetour == "before reply" || tc.learnDetour == "before reply"
			changed := tc.openAtRequest != tc.openAtReply || hitChanged
			expires := tc.deadlineFirst != ""
			expectRetry := tc.openAtRequest && !changed && !expires && tc.choice == "retry"
			const gold = 10000
			switch {
			case tc.freshProcess:
				dir := os.Getenv(detourProcessDir)
				switch os.Getenv(detourProcessRole) {
				case "":
					testWorldGame(t) // Preserve the usual skip when game data is unavailable.
					dir = filepath.Join(t.TempDir(), "peer")
					published := runDetourProcess(t, dir, "publisher")
					loaded := runDetourProcess(t, dir, "reader")
					checkPeerDetour(t, published, loaded)
					return
				case "publisher":
					if err := os.Mkdir(dir, 0700); err != nil {
						t.Fatal(err)
					}
					w = openDetourWorld(t, dir)
					runDetourWorld(t, w)
					writeDetourWitness(t, dir, publishPeerDetour(t, w))
					return
				case "reader":
					w = openDetourWorld(t, dir)
					var loaded detourWitness
					e, program, loaded = restoreDetourInFreshWorld(t, w)
					writeDetourWitness(t, dir, loaded)
					detour = loaded.Trace
				default:
					t.Fatal("unknown detour test process")
				}
			case tc.freshWorld || tc.disconnected || tc.nearbyGoal:
				source, db, game := setup(t)
				published := publishPeerDetour(t, source)
				w = New(game, db, source.log, 1)
				t.Cleanup(func() { close(w.saves) })
				if tc.nearbyGoal {
					e, program = restoreDetourForAdjacentGoal(t, w, published)
					detour = published.Trace
					break
				}
				if tc.disconnected {
					e, program = rejectDisconnectedDetour(t, w, published, tc.restored)
					detour = published.Trace
					break
				}
				var loaded detourWitness
				e, program, loaded = restoreDetourInFreshWorld(t, w)
				checkPeerDetour(t, published, loaded)
				detour = loaded.Trace
			default:
				w, _, _ = setup(t)
				if tc.restored {
					e, program, detour, publisher = restorePeerWalkDetour(t, w, tc.secondWalk)
				}
			}
			w.Do(func() {
				if !tc.restored && !tc.disconnected {
					_, e, program = sharedAssistResidentFixture(t, w)
				}
				p := e.aiActor
				e.char.Gold = gold
				now = w.now()
				w.now = func() time.Time { return now }
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) || e.assistTask == nil {
					t.Error("resident script bid did not start the walk")
					return
				}
				task = e.assistTask
				// Every case starts with a real path failure at the same goal.
				to := program.Contract.Produces.At.Anchor
				blocker = &entity{id: -600, kind: "npc", floor: e.floor, x: to[0], y: to[1]}
				floor := w.floors[e.floor]
				if floor[blocker.id] != nil {
					t.Error("blocker ID in use")
					return
				}
				floor[blocker.id] = blocker
				for i := 0; i < 6 && task.state == "running"; i++ {
					now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
				}
				if task.state != "paused" || task.reason != assistReasonPath || !task.hasRoute || task.goal != (aiWaypoint{x: to[0], y: to[1]}) {
					t.Errorf("expected blocked walk, got %+v goal %+v", task.result(), task.goal)
					return
				}
				checkpoint = assistHelpCheckpoint{Script: program.ID, Step: task.training.step, Action: activities.RouteWalk, Floor: e.floor, Target: to}
				// Clear the goal before applying the case-specific route conditions.
				if tc.openAtRequest || waitForBudget {
					delete(floor, blocker.id)
				}
				if tc.nearbyGoal || (tc.disconnected && !tc.restored) {
					ordinaryFallback = helpWalkTrace(e, w.searchAIResidentPath(e, e.x, e.y, task.goal, 0))
					if len(ordinaryFallback) != 3 || ordinaryFallback[0] == detour[0] || len(w.learnedAssistPath(e, task.goal)) != 0 {
						t.Error("expected only the three-step ordinary path after clearing the goal")
						return
					}
				} else if tc.restored {
					ordinary := w.searchAIResidentPath(e, e.x, e.y, task.goal, 0)
					if (tc.freshProcess || tc.disconnected) && (len(ordinary) != 3 || len(detour) != 4) {
						t.Errorf("expected 3 ordinary steps and 4 restored steps, got %d and %d", len(ordinary), len(detour))
						return
					}
					if len(ordinary) == 0 || helpWalkTrace(e, ordinary)[0] == detour[0] ||
						!slices.Equal(helpWalkTrace(e, w.learnedAssistPath(e, task.goal)), detour) {
						t.Error("expected the restored peer detour and a distinct ordinary first step")
						return
					}
				} else if tc.secondWalk == "shorter before reply" {
					detour = storeHelpWalkDetour(t, w, e, task.goal, 2)
					if detour == nil {
						return
					}
				} else if tc.learned {
					detour = learnHelpWalkDetour(t, w, e, task.goal)
					if detour == nil {
						return
					}
				}
				if waitForBudget {
					detour = changeRouteDuringBudgetWait(t, w, e, task, blocker, tc.budgetChange, detour, &now)
					if detour == nil {
						return
					}
					routing.SharedBudgetWaits = 1
					switch tc.budgetChange {
					case "clear goal", "learn detour":
						wakeRoute = detour
						if !slices.Equal(helpWalkTrace(e, w.learnedAssistPath(e, task.goal)), detour) || len(w.searchAIResidentPath(e, e.x, e.y, task.goal, 0)) == 0 {
							t.Error("expected both the learned detour and ordinary route at wake-up")
							return
						}
					case "block detour":
						wakeRoute = ordinaryHelpWalkAround(t, w, e, task.goal, detour[0].Through)
						if wakeRoute == nil {
							return
						}
					case "block goal":
						if len(w.learnedAssistPath(e, task.goal)) != 0 || len(w.searchAIResidentPath(e, e.x, e.y, task.goal, 0)) != 0 {
							t.Error("expected both routes to be blocked at wake-up")
							return
						}
					}
					if tc.loseBudget {
						checkLostWalkBudget(t, w, e, task, blocker, &now, gold, checkpoint, m)
						return
					}
					routing.SharedBudgetSent = 1
				}
				if !w.stepResidentSharedAssist(e) || !w.stepResidentSharedAssist(e) {
					t.Error("resident did not wait for the diagnosis")
				}
				request = task.help.request
				if request == nil || request.plan.Checkpoint != checkpoint {
					t.Error("missing request for the blocked walk")
					return
				}
				if expectRetry {
					// Keep the world ticker from walking between the callback and our first observation.
					task.retryAt = now.Add(time.Second)
				}
			})
			if t.Failed() || w.Panics() != 0 {
				t.Fatal("blocked walk setup failed")
			}
			if tc.loseBudget {
				return // No model callback on a budget skip.
			}
			facts := nextScriptHelpFacts(t, m)
			options, recheck := []string{"keep", "check"}, ""
			if tc.openAtRequest {
				options, recheck = append(options, "retry"), plainWalkRecheck
			}
			wantLearned := tc.learned
			if waitForBudget {
				wantLearned = tc.budgetChange == "clear goal" || tc.budgetChange == "learn detour"
			}
			if facts.Checkpoint != checkpoint || facts.Failure != assistReasonPath || facts.Attempts != 1 ||
				facts.Map != program.Floor || facts.At != program.Anchor || facts.PathReachableNow != tc.openAtRequest || facts.LearnedPath != wantLearned ||
				facts.PathRecheck != recheck || !slices.Equal(facts.Options, options) {
				t.Fatalf("unexpected walk facts: %+v", facts)
			}
			if expires || tc.delayFirstStep {
				// All deadline cases are still pending one nanosecond before expiry.
				w.Do(func() {
					want := ScriptHelpStatus{Routing: routing, Resident: ScriptHelpStats{Requested: 1}}
					want.ResidentPaths.WithRetry.Requested = 1
					if wantLearned {
						want.ResidentPaths.LearnedHit.Requested = 1
					} else {
						want.ResidentPaths.OrdinaryOffer.Requested = 1
					}
					now = now.Add(assistHelpDeadline - time.Nanosecond)
					if request.deadline.Sub(now) != time.Nanosecond ||
						!w.stepResidentSharedAssist(e) || !e.aiActor.planning || task.help.request != request ||
						request.choice != "" || w.aiActors.scriptHelp != want {
						t.Errorf("expected one pending route request before expiry: %+v", w.aiActors.scriptHelp)
						return
					}
					if tc.delayFirstStep {
						task.retryAt = request.deadline.Add(time.Second)
						return
					}
					now = now.Add(time.Nanosecond)
					if tc.deadlineFirst == "callback" {
						return
					}
					want.Resident.Timeout, want.Resident.Handback = 1, 1
					if w.stepResidentSharedAssist(e) || !e.aiActor.planning || request.choice != "keep" ||
						e.assistTask != nil || e.aiActor.resident.sharedAssist != nil || task.result().Reason != assistReasonStopped ||
						!e.aiActor.resident.sharedAssistHandback.at.Equal(now) || w.aiActors.scriptHelp != want {
						t.Errorf("expected timeout and handback before the model replied: %+v", w.aiActors.scriptHelp)
					}
				})
			}
			if tc.secondWalk == "shorter before reply" || tc.secondWalk == "longer before reply" {
				var wantTrace []assistRouteMove
				var originalID string
				w.Do(func() {
					// Both plans report a hit. The model never sees the individual steps.
					if e.assistTask != task || !e.aiActor.planning || task.help.request != request || request.choice != "" ||
						!slices.Equal(helpWalkTrace(e, w.learnedAssistPath(e, task.goal)), detour) {
						t.Error("expected the original detour while waiting for the reply")
						return
					}
					for id, route := range w.learnedRoutes {
						if route.Observations != 1 {
							t.Errorf("expected one initial observation, got %d", route.Observations)
							return
						}
						originalID = id
					}
					if !tc.restored {
						wantTrace = storeHelpWalkDetour(t, w, e, task.goal, 1)
					}
				})
				if t.Failed() || w.Panics() != 0 {
					t.Fatal("missing pending request before the second walk")
				}
				if tc.restored {
					radius := 1
					var retain []assistRouteMove
					if tc.secondWalk == "longer before reply" {
						radius, retain = 2, slices.Clone(detour)
					}
					reader, route := walkAndReloadDetour(t, w, publisher, e.aiActor, program, radius, retain)
					if reader != e {
						t.Fatal("reloading the peer walk replaced the waiting resident")
					}
					wantTrace = route.Trace
				}
				w.Do(func() {
					if len(wantTrace) == 0 || (tc.secondWalk == "shorter before reply" && len(wantTrace) >= len(detour)) {
						t.Error("expected a nonempty shortest fragment after the second walk")
						return
					}
					route := w.learnedRoutes[originalID]
					if len(w.learnedRoutes) != 1 || route.Observations != 2 || !slices.Equal(route.Trace, wantTrace) {
						t.Error("expected the second observation to retain only the shorter trace")
						return
					}
					if e.assistTask != task || task.state != "paused" || !e.aiActor.planning || task.help.request != request || request.choice != "" {
						t.Error("expected the original task and request to stay pending after the second walk")
						return
					}
					current := w.assistHelpPlan(e, task)
					if !reflect.DeepEqual(current.assistHelpFacts, facts) || !request.plan.matches(current) {
						t.Errorf("second walk changed the offer: before=%+v after=%+v", facts, current)
					}
					detour = wantTrace
				})
			}
			if changed {
				w.Do(func() {
					floor := w.floors[blocker.floor]
					if tc.learnDetour == "before reply" {
						if learnHelpWalkDetour(t, w, e, task.goal) == nil {
							return
						}
					} else if tc.blockDetour == "before reply" {
						// The ordinary route stays open. Only the learned route disappears.
						first := detour[0].Through
						blocker.x, blocker.y = first.X, first.Y
						floor[blocker.id] = blocker
					} else if tc.openAtReply {
						delete(floor, blocker.id)
					} else {
						floor[blocker.id] = blocker
					}
					current := w.assistHelpPlan(e, task)
					if !e.aiActor.planning || current.Checkpoint != checkpoint || current.PathReachableNow != tc.openAtReply ||
						slices.Contains(current.Options, "retry") != tc.openAtReply {
						t.Errorf("expected a changed route at the pending checkpoint: %+v", current)
					}
					if hitChanged {
						want := request.plan
						want.LearnedPath = !wantLearned
						if request.plan.LearnedPath != wantLearned || !reflect.DeepEqual(current, want) || len(w.searchAIResidentPath(e, e.x, e.y, task.goal, 0)) == 0 {
							t.Errorf("expected only the learned path hit to change: before=%+v after=%+v", request.plan, current)
						}
					}
				})
			}
			m.reply <- fmt.Sprintf(`{"goal":%q}`, tc.choice)
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				if expectRetry {
					if tc.delayFirstStep {
						if request.deadline.Sub(now) != time.Nanosecond || request.choice != "retry" || task.help.progress != request {
							t.Error("expected the original retry to be authorized just before expiry")
							return
						}
						// Poll the resumed task past the reply deadline, before its first movement tick.
						now = request.deadline.Add(time.Nanosecond)
					}
					retry := walkRetryExpectation{
						route: detour, noExit: tc.noExit, routing: routing,
						offeredLearned: wantLearned,
						firstLearned:   wantLearned && tc.blockDetour != "after reply",
					}
					if ordinaryFallback != nil {
						retry.route = ordinaryFallback
					}
					if tc.learnDetour == "after reply" {
						// The model and the authorization check saw only the ordinary
						// route. Add a fragment before the engine plans its first step.
						if task.help.progress != request || request.choice != "retry" || request.plan.LearnedPath {
							t.Error("expected an authorized ordinary retry before learning")
							return
						}
						retry.route = learnHelpWalkDetour(t, w, e, task.goal)
						if retry.route == nil {
							return
						}
						retry.firstLearned = true
					}
					switch tc.afterMove {
					case "detour npc", "block after reroute":
						retry.blockAfterReroute = tc.afterMove == "block after reroute"
						if len(detour) < 3 {
							t.Error("need an intermediate step after the first move")
							return
						}
						retry.obstacle = blocker
						retry.obstacle.x, retry.obstacle.y = detour[1].Through.X, detour[1].Through.Y
					case "npc":
						retry.obstacle = blocker
					case "resident":
						retry.obstacle = &entity{id: blocker.id, kind: "player", floor: blocker.floor, x: blocker.x, y: blocker.y,
							aiActor: &aiActorProfile{resident: &aiResident{}}}
					}
					if tc.blockDetour == "after reply" {
						// The retry was accepted with the detour still usable. Change
						// occupancy only, leaving the engine to plan the first move.
						if task.help.progress != request || request.choice != "retry" ||
							!slices.Equal(helpWalkTrace(e, w.learnedAssistPath(e, task.goal)), detour) {
							t.Error("expected an accepted retry with the original detour")
							return
						}
						first := detour[0].Through
						blocker.x, blocker.y = first.X, first.Y
						w.floors[blocker.floor][blocker.id] = blocker
						retry.route = ordinaryHelpWalkAround(t, w, e, task.goal, first)
						if retry.route == nil {
							return
						}
					}
					if waitForBudget {
						retry.route = wakeRoute
					}
					checkResidentWalkRetry(t, w, e, task, request, &now, gold, retry)
					return
				}
				want := ScriptHelpStatus{Routing: routing, Resident: ScriptHelpStats{Requested: 1, Handback: 1}}
				offer := interpreterChoiceCounts{Requested: 1}
				// Count offered replies even after the original path changes.
				switch tc.choice {
				case "keep":
					offer.ModelKeep = 1
				case "check":
					offer.ModelCheck = 1
				case "retry":
					if tc.openAtRequest {
						offer.ModelRetry = 1
					}
				}
				if expires {
					want.Resident.Timeout = 1
				} else if !changed {
					// Only a valid choice counts, even when every outcome leaves the task paused.
					switch tc.choice {
					case "keep":
						want.Resident.Valid = 1
						offer.Keep = 1
					case "check":
						want.Resident.Valid = 1
						offer.Check = 1
					}
				}
				if tc.openAtRequest {
					want.ResidentPaths.WithRetry = offer
					if wantLearned {
						want.ResidentPaths.LearnedHit.interpreterChoiceCounts = offer
					} else {
						want.ResidentPaths.OrdinaryOffer.interpreterChoiceCounts = offer
					}
				} else {
					want.ResidentPaths.WithoutRetry = offer
				}
				r := e.aiActor.resident
				if tc.deadlineFirst == "planner" {
					if request.choice != "keep" || e.assistTask != nil || r.sharedAssist != nil {
						t.Error("late reply revived the expired walk")
					}
				} else {
					if e.assistTask != task || task.state != "paused" || task.help.request != request || request.choice != "keep" {
						t.Error("callback must leave the original pause for the planner")
					}
					beforePoll := want
					beforePoll.Resident.Handback = 0
					if tc.deadlineFirst == "callback" && !now.Equal(request.deadline) {
						t.Error("expected the callback at the deadline")
					}
					if r.sharedAssist == nil || r.sharedAssist.task != task ||
						task.help.progress != nil || !r.sharedAssistHandback.at.IsZero() || residentHistoryCount(e.aiActor, program.Title) != 0 ||
						w.aiActors.scriptHelp != beforePoll {
						t.Errorf("unexpected diagnosis before planner handback: %+v", w.aiActors.scriptHelp)
					}
				}
				if w.stepResidentSharedAssist(e) || r.sharedAssist != nil || w.aiActors.scriptHelp.Resident.Handback != 1 {
					t.Error("expected handback by the first poll after diagnosis")
				}
				if w.stepResidentSharedAssist(e) {
					t.Error("blocked walk retained control after diagnosis")
				}
				if e.assistTask != nil || r.sharedAssist != nil || task.result().Reason != assistReasonStopped ||
					r.sharedAssistHandback.id != program.ID || r.sharedAssistHandback.reason != assistReasonPath ||
					residentHistoryCount(e.aiActor, program.Title) != 1 {
					t.Errorf("expected one path handback: %+v", r.sharedAssistHandback)
				}
				if task.training.step != checkpoint.Step || task.help.progress != nil || e.floor != program.Floor ||
					(activities.Point{e.x, e.y}) != program.Anchor || e.char.Gold != gold {
					t.Error("diagnosis moved the resident, advanced the script or changed the balance")
				}
				if got := w.aiActors.scriptHelp; got != want || task.help.calls != 1 {
					t.Errorf("unexpected diagnosis accounting: %+v calls=%d", got, task.help.calls)
				}
				if t.Failed() {
					return
				}
				checkFreshResidentWalk(t, w, e, task, blocker, &now, gold, checkpoint, want)
			})
			if w.Panics() != 0 {
				t.Fatal("recovered panic during path recheck")
			}
		})
	}
}

func checkLostWalkBudget(t *testing.T, w *World, e *entity, task *playerAssistTask, blocker *entity, now *time.Time, gold int, checkpoint assistHelpCheckpoint, m scriptHelpModel) {
	t.Helper()
	b, p := w.aiActors.brain, e.aiActor
	program := task.training.destination.program
	plan := w.assistHelpPlan(e, task)
	if plan.Checkpoint != checkpoint || !plan.LearnedPath || !plan.PathReachableNow || !slices.Contains(plan.Options, "retry") {
		t.Errorf("expected a retryable learned walk at wake-up: %+v", plan)
		return
	}
	// Another caller takes the newly available shared slot before the resident wakes.
	if _, full := b.modelBudgetFull(*now, aiModelPoolShared); full {
		t.Error("shared slot did not reopen")
		return
	}
	b.spendModelBudget(*now, aiModelPoolShared)
	personal, shared, reserved := p.modelCalls, b.planningCalls, b.stallCalls
	want := ScriptHelpStatus{
		Routing:     scriptHelpRouting{SharedChecks: 1, SharedBudgetWaits: 1},
		SharedSkips: scriptHelpSkips{SharedBudget: 1},
	}
	if w.stepResidentSharedAssist(e) || e.assistTask != nil || p.resident.sharedAssist != nil ||
		task.result().Reason != assistReasonStopped || task.training.step != checkpoint.Step ||
		e.floor != program.Floor || (activities.Point{e.x, e.y}) != program.Anchor || e.char.Gold != gold {
		t.Error("lost slot should stop the original walk in place")
		return
	}
	back := p.resident.sharedAssistHandback
	if back.id != program.ID || back.reason != assistReasonPath || !back.at.Equal(*now) ||
		w.stepResidentSharedAssist(e) || residentHistoryCount(p, program.Title) != 1 || w.aiActors.scriptHelp != want {
		t.Errorf("expected one planner handback and only a budget skip: %+v", w.aiActors.scriptHelp)
		return
	}
	checkFreshResidentWalk(t, w, e, task, blocker, now, gold, checkpoint, want)
	if task.help.request != nil || task.help.calls != 0 || len(m.input) != 0 || len(b.decisions) != 0 ||
		p.modelCalls != personal || b.planningCalls != shared || b.stallCalls != reserved {
		t.Error("budget skip or redispatch started a diagnosis or consumed capacity")
	}
}

// A later walk must finish without giving credit to the previous request.
func checkFreshResidentWalk(t *testing.T, w *World, e *entity, task *playerAssistTask, blocker *entity, now *time.Time, gold int, checkpoint assistHelpCheckpoint, want ScriptHelpStatus) {
	t.Helper()
	program := task.training.destination.program
	r := e.aiActor.resident
	delete(w.floors[blocker.floor], blocker.id)
	bid := residentBid{Goal: "script", Script: program.ID}
	landing := assistRoutePoint{e.floor, e.x, e.y}
	until := now.Add(residentSharedAssistCooldown)
	if !r.sharedAssistHandback.at.Equal(*now) || r.lastScript != program.ID || !r.lastScriptUntil.Equal(until) {
		t.Error("expected the same script's cooldown to start at handback")
		return
	}
	// The path is already clear. Even after the shorter trial delay expires,
	// this script must wait for its own cooldown.
	for _, at := range []time.Time{*now, until.Add(-time.Nanosecond)} {
		*now = at
		w.tickPlayerAssistTasks()
		if w.stepResidentSharedAssist(e) || w.runResidentScoredAction(e, bid) || e.assistTask != nil || r.sharedAssist != nil ||
			(assistRoutePoint{e.floor, e.x, e.y}) != landing || e.char.Gold != gold || residentHistoryCount(e.aiActor, program.Title) != 1 ||
			task.result().Reason != assistReasonStopped || task.training.step != checkpoint.Step || task.help.progress != nil || w.aiActors.scriptHelp != want {
			t.Errorf("walk restarted or changed state with %v of cooldown left: %+v", until.Sub(at), w.aiActors.scriptHelp)
			return
		}
	}
	*now = until
	// Expiry permits a fresh eligibility check, not an unconditional restart.
	program.Unavailable = "temporarily unavailable"
	started := w.runResidentScoredAction(e, bid)
	program.Unavailable = ""
	if started || e.assistTask != nil || r.sharedAssist != nil || w.aiActors.scriptHelp != want {
		t.Error("unavailable walk restarted at cooldown expiry")
		return
	}
	if !w.runResidentScoredAction(e, bid) ||
		e.assistTask == nil || e.assistTask == task || r.sharedAssist == nil || r.sharedAssist.task != e.assistTask {
		t.Error("expected a new walk after handback and cooldown")
		return
	}
	next := e.assistTask
	tickHelpWalk(w, e, next, now)
	if next.result().State != assistTaskCompleted || e.floor != checkpoint.Floor || (activities.Point{e.x, e.y}) != checkpoint.Target ||
		w.stepResidentSharedAssist(e) || r.sharedAssist != nil || residentHistoryCount(e.aiActor, program.Title) != 2 ||
		task.result().Reason != assistReasonStopped || task.training.step != checkpoint.Step || task.help.progress != nil ||
		next.help.calls != 0 || e.char.Gold != gold || w.aiActors.scriptHelp != want {
		t.Errorf("fresh walk must finish without credit to the old diagnosis: %+v %+v", next.result(), w.aiActors.scriptHelp)
	}
}

// Exclude the ordinary first step and force a sideways or backward start.
// Only the fixture search is constrained. The retry can take either route.
func helpWalkDetourPath(t *testing.T, w *World, e *entity, goal aiWaypoint, radius int) []int {
	t.Helper()
	direct := w.searchAIResidentPath(e, e.x, e.y, goal, 0)
	if len(direct) == 0 {
		t.Error("missing ordinary route for comparison")
		return nil
	}
	first := MOVE[direct[0]]
	allowed := func(x, y int) bool {
		dx, dy := x-e.x, y-e.y
		if max(abs(dx), abs(dy)) > radius {
			return true
		}
		return [2]int{dx, dy} != first && dx*(goal.x-e.x)+dy*(goal.y-e.y) <= 0
	}
	path := w.findAIPathWithin(e, e.x, e.y, goal, assistFragmentLimit, true, nil, allowed)
	t.Logf("ordinary route %d steps, detour %d steps", len(direct), len(path))
	return path
}

func learnHelpWalkDetour(t *testing.T, w *World, e *entity, goal aiWaypoint) []assistRouteMove {
	t.Helper()
	if len(w.learnedAssistPath(e, goal)) != 0 {
		t.Error("expected only the ordinary route before learning")
		return nil
	}
	return storeHelpWalkDetour(t, w, e, goal, 1)
}

func storeHelpWalkDetour(t *testing.T, w *World, e *entity, goal aiWaypoint, radius int) []assistRouteMove {
	t.Helper()
	ordinary := helpWalkTrace(e, w.searchAIResidentPath(e, e.x, e.y, goal, 0))
	path := helpWalkDetourPath(t, w, e, goal, radius)
	trace := helpWalkTrace(e, path)
	if !w.learnResidentAssistFragment(e, "help-detour", trace) {
		t.Errorf("could not learn detour %v", path)
		return nil
	}
	if len(trace) == 0 || len(ordinary) == 0 || trace[0] == ordinary[0] || !slices.Equal(helpWalkTrace(e, w.learnedAssistPath(e, goal)), trace) {
		t.Error("expected a newly available detour with a distinct first step")
		return nil
	}
	return trace
}

// Only the first resident sees the constrained search. The second must recover
// the witnessed moves from storage before asking for help on the same walk.
func restorePeerWalkDetour(t *testing.T, w *World, secondWalk string) (*entity, *activities.Script, []assistRouteMove, *aiActorProfile) {
	t.Helper()
	var publisher, peer *aiActorProfile
	var program *activities.Script
	w.Do(func() {
		publisher, _, program = sharedAssistResidentRoster(t, w, 2, 0)
		peer = w.aiActors.profiles[aiCompanionProfiles+1]
	})
	var old learnedAssistRoute
	radius := 1
	if secondWalk == "shorter before request" {
		// Force a wider detour first. The same resident must recover it
		// from storage before walking the shorter alternative.
		_, old = walkAndReloadDetour(t, w, publisher, publisher, program, 2, nil)
	} else if secondWalk == "shorter before reply" {
		radius = 2
	}
	reader, route := walkAndReloadDetour(t, w, publisher, peer, program, radius, nil)
	if reader.char.ID == publisher.char.ID {
		t.Fatal("expected a different resident to reuse the walk")
	}
	if secondWalk == "shorter before request" && (old.ID != route.ID || len(old.Trace) <= len(route.Trace) || old.Observations != 1 || route.Observations != 2) {
		t.Fatalf("expected a shorter second observation of the same fragment: before=%+v after=%+v", old, route)
	}
	return reader, program, route.Trace, publisher
}

func publishWalkDetour(t *testing.T, w *World, walker *entity, script *activities.Script, goal aiWaypoint, radius int) []assistRouteMove {
	t.Helper()
	path := helpWalkDetourPath(t, w, walker, goal, radius)
	if len(path) < 4 {
		t.Error("need a reusable detour of at least four steps")
		return nil
	}
	trace := helpWalkTrace(walker, path)
	w.startResidentScript(walker, script)
	for i, dir := range path {
		walker.stepTokens = StepBurst
		w.movePlayer(walker, walker.x, walker.y, dir)
		if got := (assistRoutePoint{walker.floor, walker.x, walker.y}); got != trace[i].To {
			t.Errorf("first resident landed at %v, want %v", got, trace[i].To)
			return nil
		}
	}
	// As in TestLearnedAssistRouteSharedAndRestored, qualify the walk
	// for publication without requiring a random encounter.
	walker.aiActor.resident.script.earnedXP = 1
	w.finishResidentScript(walker, "已走通", true)
	return trace
}

type detourWitness struct {
	ResidentID int64
	RouteID    string
	Trace      []assistRouteMove
}

func publishPeerDetour(t *testing.T, source *World) detourWitness {
	t.Helper()
	var publisherID int64
	var id string
	var trace []assistRouteMove
	source.Do(func() {
		publisher, walker, script := sharedAssistResidentFixture(t, source)
		publisherID = walker.char.ID
		to := script.Contract.Produces.At.Anchor
		trace = publishWalkDetour(t, source, walker, script, aiWaypoint{x: to[0], y: to[1]}, 1)
		publisher.suspended = true
		source.removeAIActor(publisher)
		for key := range source.learnedRoutes {
			id = key
		}
		if len(source.learnedRoutes) != 1 || !slices.Equal(source.learnedRoutes[id].Trace, trace) {
			t.Error("expected exactly the witnessed fragment before saving")
		}
	})
	if t.Failed() || source.Panics() != 0 || id == "" {
		t.Fatal("could not publish the detour")
	}
	flushSaves(source)
	return detourWitness{publisherID, id, trace}
}

func openDetourWorld(t *testing.T, dir string) *World {
	t.Helper()
	if !filepath.IsAbs(dir) {
		t.Fatal("missing absolute temporary directory for detour test")
	}
	game := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(dir, "world.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	t.Cleanup(func() {
		close(w.saves)
		if err := db.Close(); err != nil {
			t.Error(err)
		}
	})
	return w
}

const (
	detourProcessRole = "STONEAGE_TEST_DETOUR_ROLE"
	detourProcessDir  = "STONEAGE_TEST_DETOUR_DIR"
)

func writeDetourWitness(t *testing.T, dir string, witness detourWitness) {
	t.Helper()
	raw, err := json.Marshal(witness)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, os.Getenv(detourProcessRole)+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

// Only the parent compares the witnesses. Neither child reads the other's trace.
func runDetourProcess(t *testing.T, dir, role string) detourWitness {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	// Re-exec only this subtest, with an independent game cache and SQLite connection.
	pattern := "^" + strings.ReplaceAll(t.Name(), "/", "$/^") + "$"
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run="+pattern, "-test.v")
	cmd.Env = append(os.Environ(), detourProcessRole+"="+role, detourProcessDir+"="+dir)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("detour %s: %v\n%s", role, err, output)
	}
	t.Logf("%s exited:\n%s", role, output)
	raw, err := os.ReadFile(filepath.Join(dir, role+".json"))
	if err != nil {
		t.Fatal(err)
	}
	var witness detourWitness
	if err := json.Unmarshal(raw, &witness); err != nil {
		t.Fatal(err)
	}
	return witness
}

func checkPeerDetour(t *testing.T, published, loaded detourWitness) {
	t.Helper()
	if loaded.ResidentID == published.ResidentID || loaded.RouteID != published.RouteID || !slices.Equal(loaded.Trace, published.Trace) {
		t.Fatal("a different resident must recover the same route ID and witnessed walk")
	}
}

func restoreDetourForAdjacentGoal(t *testing.T, w *World, published detourWitness) (*entity, *activities.Script) {
	t.Helper()
	reader, walk := newSharedAssistWalk(t, w, 2, 1)
	// Keep the witnessed walk intact. Only the reader wants a different tile.
	end := published.Trace[len(published.Trace)-1].To
	peerGoal := aiWaypoint{x: end.X, y: end.Y}
	for _, offset := range MOVE {
		next := aiWaypoint{x: end.X + offset[0], y: end.Y + offset[1]}
		if slices.ContainsFunc(published.Trace, func(m assistRouteMove) bool { return next.reached(m.Through.X, m.Through.Y) }) {
			continue
		}
		path := w.searchAIResidentPath(reader, reader.x, reader.y, next, 3)
		if len(path) != 3 || helpWalkTrace(reader, path)[0] == published.Trace[0] {
			continue
		}
		walk.Contract.Produces.At.Anchor = activities.Point{next.x, next.y}
		walk.Code[len(walk.Code)-2] = []string{"walkpos", itoa(next.x), itoa(next.y)}
		script, goal := loadPeerWalk(t, w, reader, walk)
		checkPeerDetour(t, published, restoredPeerDetour(t, w, reader, peerGoal))
		if len(w.learnedAssistPath(reader, goal)) != 0 {
			t.Fatal("a registered peer walk matched an adjacent tile it never visited")
		}
		runDetourWorld(t, w)
		return reader, script
	}
	t.Fatal("no distinct three-step walk to an adjacent goal outside the peer trace")
	return nil, nil
}

func rejectDisconnectedDetour(t *testing.T, w *World, published detourWitness, keepOriginal bool) (*entity, *activities.Script) {
	t.Helper()
	reader, walk := newSharedAssistWalk(t, w, 2, 1)
	key := w.learnedAssistKey()
	book := w.readAssistRouteBook(key, "learned-")
	broken := book[published.RouteID]
	if reader.char.ID == published.ResidentID || len(book) != 1 || len(broken.Trace) != 4 || !slices.Equal(broken.Trace, published.Trace) {
		t.Fatal("expected a different reader and the four witnessed steps in storage")
	}
	if keepOriginal {
		// Use a synthetic storage ID so the damaged copy cannot overwrite the original.
		broken.ID = "learned-0000000000000000"
		broken.Trace = slices.Clone(broken.Trace)
	}
	// Keep every legal move and both endpoints, but break the joins in the middle.
	broken.Trace[1], broken.Trace[2] = broken.Trace[2], broken.Trace[1]
	book[broken.ID] = broken
	raw, err := json.Marshal(book)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.db.PutKV(t.Context(), key, string(raw)); err != nil {
		t.Fatal(err)
	}
	saved := w.readAssistRouteBook(key, "learned-")
	if !slices.Equal(saved[broken.ID].Trace, broken.Trace) || broken.Trace[0].To == broken.Trace[1].From {
		t.Fatal("expected the disconnected fragment to survive decoding")
	}
	if keepOriginal && (len(saved) != 2 || !slices.Equal(saved[published.RouteID].Trace, published.Trace)) {
		t.Fatal("expected both the original walk and a separate disconnected fragment")
	}
	script, goal := loadPeerWalk(t, w, reader, walk)
	if _, cached := w.learnedRoutes[broken.ID]; cached || w.aiActors.scripts[broken.ID] != nil {
		t.Fatal("disconnected fragment was cached or registered")
	}
	if keepOriginal {
		checkPeerDetour(t, published, restoredPeerDetour(t, w, reader, goal))
	} else if len(w.learnedRoutes) != 0 || len(w.learnedAssistPath(reader, goal)) != 0 {
		t.Fatal("expected no learned route after rejecting the only fragment")
	}
	runDetourWorld(t, w)
	return reader, script
}

func loadPeerWalk(t *testing.T, w *World, reader *entity, walk *activities.Script) (*activities.Script, aiWaypoint) {
	t.Helper()
	to := walk.Contract.Produces.At.Anchor
	goal := aiWaypoint{x: to[0], y: to[1]}
	if len(w.learnedRoutes) != 0 || len(w.learnedAssistPath(reader, goal)) != 0 {
		t.Fatal("expected no learned path before loading")
	}
	// As at startup, loading the catalog must also restore the published routes.
	raw, err := json.Marshal(map[string]any{"version": 1, "programs": []*activities.Script{walk}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "walk.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if n, err := w.LoadAIResidentScripts(path); err != nil || n != 1 {
		t.Fatalf("load resident walk: imported %d, error %v", n, err)
	}
	script := w.aiActors.scripts[walk.ID]
	if !w.residentSharedAssistProgram(script) || w.importedAssistRoutes[walk.ID].program != script ||
		script.Contract == nil || script.Contract.Produces.At == nil || script.Contract.Produces.At.Anchor != to {
		t.Fatal("expected the loaded walk and its original goal in the shared executor")
	}
	return script, goal
}

func restoreDetourInFreshWorld(t *testing.T, w *World) (*entity, *activities.Script, detourWitness) {
	t.Helper()
	reader, walk := newSharedAssistWalk(t, w, 2, 1)
	script, goal := loadPeerWalk(t, w, reader, walk)
	witness := restoredPeerDetour(t, w, reader, goal)
	runDetourWorld(t, w)
	return reader, script, witness
}

func restoredPeerDetour(t *testing.T, w *World, reader *entity, goal aiWaypoint) detourWitness {
	t.Helper()
	if len(w.learnedRoutes) != 1 {
		t.Fatalf("expected one restored route, got %d", len(w.learnedRoutes))
	}
	route := slices.Collect(maps.Values(w.learnedRoutes))[0]
	if w.aiActors.scripts[route.ID] == nil || route.Observations != 1 || len(route.Trace) < 4 ||
		!slices.Equal(helpWalkTrace(reader, w.learnedAssistPath(reader, goal)), route.Trace) {
		t.Fatal("fresh world did not recover the published walk")
	}
	return detourWitness{reader.char.ID, route.ID, slices.Clone(route.Trace)}
}

func runDetourWorld(t *testing.T, w *World) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.Run(ctx)
	}()
	t.Cleanup(func() { cancel(); <-done })
}

func walkAndReloadDetour(t *testing.T, w *World, publisher, next *aiActorProfile, script *activities.Script, radius int, retain []assistRouteMove) (*entity, learnedAssistRoute) {
	t.Helper()
	to := script.Contract.Produces.At.Anchor
	goal := aiWaypoint{x: to[0], y: to[1]}
	var reader *entity
	var trace []assistRouteMove
	w.Do(func() {
		atStart := func(p *aiActorProfile) *entity {
			// Never reset a reader already waiting on a model callback.
			if p.entity != nil {
				return p.entity
			}
			p.suspended = false
			e := w.placeAIActor(p, script.Floor, script.Anchor[0], script.Anchor[1])
			if e != nil {
				prepareSharedAssistResident(w, e)
			}
			return e
		}
		walker := atStart(publisher)
		if walker == nil {
			t.Error("could not place the publishing resident")
			return
		}
		trace = publishWalkDetour(t, w, walker, script, goal, radius)
		if trace == nil {
			return
		}
		walker.aiActor.suspended = next != walker.aiActor
		w.removeAIActor(walker.aiActor)
		reader = atStart(next)
		if reader == nil || len(w.learnedRoutes) != 1 {
			t.Error("expected a resident at the start and one published fragment")
			return
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("could not publish the first resident's walk")
	}
	flushSaves(w)
	var route learnedAssistRoute
	w.Do(func() {
		clear(w.learnedRoutes)
		if len(w.learnedAssistPath(reader, goal)) != 0 {
			t.Error("a route was available without reloading the fragment")
			return
		}
		w.loadLearnedAssistRoutes()
		if len(w.learnedRoutes) != 1 {
			t.Errorf("expected one saved fragment, got %d", len(w.learnedRoutes))
			return
		}
		for _, saved := range w.learnedRoutes {
			route = saved
		}
		want := trace
		if retain != nil {
			if len(retain) == 0 || len(trace) <= len(retain) || trace[0].From != retain[0].From || trace[len(trace)-1].To != retain[len(retain)-1].To {
				t.Errorf("expected a longer walk between the same endpoints: original %v, walked %v", retain, trace)
				return
			}
			want = retain
		}
		if !slices.Equal(route.Trace, want) || !slices.Equal(helpWalkTrace(reader, w.learnedAssistPath(reader, goal)), want) {
			t.Errorf("resident did not recover the shorter walk: saved %v, want %v", route.Trace, want)
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("could not reload the witnessed walk")
	}
	return reader, route
}

func helpWalkTrace(e *entity, path []int) []assistRouteMove {
	from := assistRoutePoint{e.floor, e.x, e.y}
	var trace []assistRouteMove
	for _, dir := range path {
		to := assistRoutePoint{e.floor, from.X + MOVE[dir][0], from.Y + MOVE[dir][1]}
		trace = append(trace, assistRouteMove{from, to, to})
		from = to
	}
	return trace
}

func ordinaryHelpWalkAround(t *testing.T, w *World, e *entity, goal aiWaypoint, blocked assistRoutePoint) []assistRouteMove {
	t.Helper()
	trace := helpWalkTrace(e, w.searchAIResidentPath(e, e.x, e.y, goal, 0))
	if len(w.learnedAssistPath(e, goal)) != 0 || len(trace) == 0 ||
		slices.ContainsFunc(trace, func(m assistRouteMove) bool { return m.Through == blocked }) {
		t.Errorf("expected only an ordinary route avoiding %v, got %v", blocked, trace)
		return nil
	}
	t.Logf("ordinary route after blockage: %d steps", len(trace))
	return trace
}

// Return the reference detour, even when it only becomes known during
// the wait. The caller polls for the actual request at the wake-up time.
func changeRouteDuringBudgetWait(t *testing.T, w *World, e *entity, task *playerAssistTask, blocker *entity, change string, detour []assistRouteMove, now *time.Time) []assistRouteMove {
	t.Helper()
	floor := w.floors[blocker.floor]
	initiallyOpen := change != "clear goal"
	if !initiallyOpen {
		floor[blocker.id] = blocker
	}
	plan := w.assistHelpPlan(e, task)
	initiallyLearned := initiallyOpen && change != "learn detour"
	if plan.LearnedPath != initiallyLearned || plan.PathReachableNow != initiallyOpen || slices.Contains(plan.Options, "retry") != initiallyOpen {
		t.Errorf("unexpected routes before waiting for %s: %+v", change, plan)
		return nil
	}
	b := w.aiActors.brain
	wake := now.Add(10 * time.Second)
	fillHelpBudget(b, *now, wake, aiModelPoolShared)
	personal, shared, reserved := e.aiActor.modelCalls, b.planningCalls, b.stallCalls
	want := ScriptHelpStatus{Routing: scriptHelpRouting{SharedChecks: 1, SharedBudgetWaits: 1}}
	waiting := func() bool {
		return w.stepResidentSharedAssist(e) && task.help.budgetAt.Equal(wake) && task.help.request == nil && task.help.calls == 0 &&
			e.aiActor.modelCalls == personal && b.planningCalls == shared && b.stallCalls == reserved &&
			len(b.decisions) == 0 && w.aiActors.scriptHelp == want
	}
	if !waiting() {
		t.Errorf("expected a budget wait without a call or reservation: %+v", w.aiActors.scriptHelp)
		return nil
	}
	switch change {
	case "learn detour":
		detour = learnHelpWalkDetour(t, w, e, task.goal)
		if detour == nil {
			return nil
		}
	case "clear goal":
		delete(floor, blocker.id)
	case "block goal":
		floor[blocker.id] = blocker
	case "block detour":
		first := detour[0].Through
		blocker.x, blocker.y = first.X, first.Y
		floor[blocker.id] = blocker
	default:
		t.Errorf("unknown route change %q", change)
		return nil
	}
	*now = wake.Add(-time.Second)
	if !waiting() {
		t.Errorf("route change %q disturbed the wait before the slot reopened: %+v", change, w.aiActors.scriptHelp)
		return nil
	}
	*now = wake
	return detour
}

// Close the remaining exits at the first landing, leaving the goal itself free.
func blockHelpWalkExits(t *testing.T, w *World, e *entity, goal aiWaypoint) []int {
	t.Helper()
	floor := w.floors[e.floor]
	var ids []int
	for i, delta := range MOVE {
		x, y := e.x+delta[0], e.y+delta[1]
		if !w.residentWalkable(e, x, y) {
			continue
		}
		id := -700 - i
		if floor[id] != nil {
			t.Errorf("exit blocker ID %d in use", id)
			return nil
		}
		floor[id] = &entity{id: id, kind: "npc", floor: e.floor, x: x, y: y}
		ids = append(ids, id)
	}
	if len(ids) == 0 || !w.residentWalkable(e, goal.x, goal.y) || len(w.aiResidentPath(e, goal)) != 0 {
		t.Error("expected no learned or ordinary path to the unoccupied goal")
		return nil
	}
	return ids
}

type walkRetryExpectation struct {
	offeredLearned                  bool
	firstLearned, blockAfterReroute bool
	obstacle                        *entity
	route                           []assistRouteMove
	noExit                          bool
	routing                         scriptHelpRouting
}

func checkResidentWalkRetry(t *testing.T, w *World, e *entity, task *playerAssistTask, request *assistHelpRequest, now *time.Time, gold int, retry walkRetryExpectation) {
	t.Helper()
	obstacle, wantWalk := retry.obstacle, retry.route
	program := task.training.destination.program
	checkpoint := request.plan.Checkpoint
	want := ScriptHelpStatus{
		Routing:       retry.routing,
		Resident:      ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1},
		ResidentPaths: sharedPathChoices{WithRetry: interpreterChoiceCounts{Requested: 1, ModelRetry: 1, Retry: 1, Executed: 1}},
	}
	source := &want.ResidentPaths.OrdinaryOffer
	if retry.offeredLearned {
		source = &want.ResidentPaths.LearnedHit
	}
	source.interpreterChoiceCounts = want.ResidentPaths.WithRetry
	r := e.aiActor.resident
	if e.assistTask != task || r.sharedAssist == nil || r.sharedAssist.task != task || task.state != "running" ||
		request.choice != "retry" || request.plan.LearnedPath != retry.offeredLearned ||
		task.help.progress != request || task.training.step != checkpoint.Step ||
		e.floor != checkpoint.Floor || (activities.Point{e.x, e.y}) != program.Anchor || e.char.Gold != gold ||
		!w.stepResidentSharedAssist(e) || w.aiActors.scriptHelp != want {
		t.Errorf("expected the original walk to resume without advance: %+v %+v", task.result(), w.aiActors.scriptHelp)
		return
	}
	// Observe the movement tick itself, before the interpreter can finish the script.
	blockGoal := obstacle != nil && (activities.Point{obstacle.x, obstacle.y}) == checkpoint.Target
	moved := false
	var exitBlockers []int
	var walked []assistRouteMove
	for range 60 {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		from := assistRoutePoint{e.floor, e.x, e.y}
		w.tickPlayerAssistTasks()
		if to := (assistRoutePoint{e.floor, e.x, e.y}); wantWalk != nil && from != to {
			walked = append(walked, assistRouteMove{from, to, to})
			if len(walked) == 2 && obstacle != nil && !blockGoal {
				source.Mixed = 1
				if retry.blockAfterReroute {
					// Move the NPC to the goal only after one ordinary step.
					obstacle.x, obstacle.y = checkpoint.Target[0], checkpoint.Target[1]
					wantWalk = wantWalk[:len(wantWalk)-1]
				}
			}
		}
		at := activities.Point{e.x, e.y}
		if !moved && at != program.Anchor {
			if retry.firstLearned {
				source.FirstLearned = 1
			} else {
				source.FirstOrdinary = 1
			}
		}
		if e.floor == checkpoint.Floor && at == checkpoint.Target || task.state != "running" {
			break
		}
		if e.assistTask != task || e.floor != checkpoint.Floor || task.training.step != checkpoint.Step ||
			task.help.progress != request || w.aiActors.scriptHelp != want {
			t.Errorf("lost the retry or advanced before arrival at %v: %+v", at, w.aiActors.scriptHelp)
			return
		}
		if !moved && at != program.Anchor {
			moved = true
			// Leave the cached path intact. Only the occupancy changes.
			if obstacle != nil {
				w.floors[obstacle.floor][obstacle.id] = obstacle
			}
			if obstacle != nil && !blockGoal {
				if len(walked) != 1 || walked[0] != wantWalk[0] || !slices.Equal(helpWalkTrace(e, task.path), wantWalk[1:]) {
					t.Error("expected the learned first step and its cached continuation")
					return
				}
				if retry.noExit {
					exitBlockers = blockHelpWalkExits(t, w, e, task.goal)
					if exitBlockers == nil {
						return
					}
					wantWalk = wantWalk[:1]
					continue
				}
				alternate := ordinaryHelpWalkAround(t, w, e, task.goal, wantWalk[1].Through)
				if alternate == nil {
					return
				}
				wantWalk = append(wantWalk[:1:1], alternate...)
			}
		}
	}
	if !slices.Equal(walked, wantWalk) {
		t.Errorf("retry walked %v, want route %v", walked, wantWalk)
	}
	if retry.noExit || retry.blockAfterReroute || (blockGoal && !isResident(obstacle)) {
		landing := assistRoutePoint{e.floor, e.x, e.y}
		if !moved || e.assistTask != task || task.state != "paused" || task.reason != assistReasonPath ||
			task.training.step != checkpoint.Step || task.help.checkpoint != checkpoint || task.help.attempts != 2 || task.help.progress != nil ||
			e.floor != checkpoint.Floor || (activities.Point{e.x, e.y}) == checkpoint.Target || w.aiActors.scriptHelp != want {
			t.Errorf("expected a second pause before %v, at (%d,%d): %+v %+v", checkpoint.Target, e.x, e.y, task.result(), w.aiActors.scriptHelp)
			return
		}
		want.Routing.SharedChecks++
		want.SharedSkips.Used++
		want.Resident.Handback++
		if w.stepResidentSharedAssist(e) || w.stepResidentSharedAssist(e) || e.assistTask != nil || r.sharedAssist != nil ||
			(assistRoutePoint{e.floor, e.x, e.y}) != landing ||
			r.sharedAssistHandback.id != program.ID || r.sharedAssistHandback.reason != assistReasonPath ||
			residentHistoryCount(e.aiActor, program.Title) != 1 || task.help.calls != 1 || e.char.Gold != gold || w.aiActors.scriptHelp != want {
			t.Errorf("expected a single handback of the retried walk: %+v %+v", task.result(), w.aiActors.scriptHelp)
			return
		}
		for _, id := range exitBlockers {
			delete(w.floors[checkpoint.Floor], id)
		}
		checkFreshResidentWalk(t, w, e, task, obstacle, now, gold, checkpoint, want)
		return
	}
	want.Resident.Advanced = 1
	want.ResidentPaths.WithRetry.Advanced = 1
	source.Advanced = 1
	switch {
	case obstacle != nil && !blockGoal:
		source.AdvancedMixed = 1
	case retry.firstLearned:
		source.AdvancedLearned = 1
	default:
		source.AdvancedOrdinary = 1
	}
	if !moved || e.floor != checkpoint.Floor || (activities.Point{e.x, e.y}) != checkpoint.Target || task.help.progress != nil || w.aiActors.scriptHelp != want {
		t.Errorf("expected one advance on arrival at %v: %+v", checkpoint.Target, w.aiActors.scriptHelp)
		return
	}
	tickHelpWalk(w, e, task, now)
	if task.result().State != assistTaskCompleted || w.stepResidentSharedAssist(e) || w.stepResidentSharedAssist(e) ||
		e.assistTask != nil || r.sharedAssist != nil || residentHistoryCount(e.aiActor, program.Title) != 1 ||
		task.help.calls != 1 || e.char.Gold != gold || w.aiActors.scriptHelp != want {
		t.Errorf("expected a single completion without handback or new charges: %+v %+v", task.result(), w.aiActors.scriptHelp)
	}
}

func TestScriptHelpResidentBuysOnceForRepeatedGap(t *testing.T) {
	testResidentHelpFill(t, "full")
}

func TestScriptHelpResidentReducedFillHandback(t *testing.T) {
	testResidentHelpFill(t, "reduced")
}

func TestScriptHelpResidentReducedFillAdvance(t *testing.T) {
	testResidentHelpFill(t, "reduced walk")
}

func TestScriptHelpResidentFillTimeoutHandback(t *testing.T) {
	testResidentHelpFill(t, "timeout")
}

func TestScriptHelpResidentPaidFillTimeout(t *testing.T) {
	for _, scenario := range []string{"full paid timeout", "reduced paid timeout"} {
		t.Run(scenario, func(t *testing.T) { testResidentHelpFill(t, scenario) })
	}
}

func TestScriptHelpResidentBlockedReturn(t *testing.T) {
	for _, scenario := range []string{"full blocked return", "reduced blocked return"} {
		t.Run(scenario, func(t *testing.T) { testResidentHelpFill(t, scenario) })
	}
}

func TestScriptHelpResidentReturnShortage(t *testing.T) {
	for _, scenario := range []string{"full return shortage", "reduced return shortage", "reduced counter shortage"} {
		t.Run(scenario, func(t *testing.T) { testResidentHelpFill(t, scenario) })
	}
}

func testResidentHelpFill(t *testing.T, scenario string) {
	w, client, id, program, now := gapPlayer(t, "resident-help-supply")
	reduced := strings.HasPrefix(scenario, "reduced")
	item := villageFeather
	shortReturn := strings.HasSuffix(scenario, "shortage")
	if reduced || shortReturn {
		item.Count = 2
	}
	<-w.Leave(id, client)
	var m scriptHelpModel
	var e *entity
	var task *playerAssistTask
	const startingGold = 100000
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.nextTick = now.Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit, p.resident.doorOffset = w.fishingResidentCircuit(), 0
		w.importedAssistRoutes[program.ID].script.TravelBudget = 10000
		e = w.placeAIActor(p, program.Floor, program.Anchor[0], program.Anchor[1])
		if e == nil {
			t.Fatal("could not place resident")
		}
		prepareSharedAssistResident(w, e)
		e.char.Gold = startingGold
		w.aiActors.workLedger = residentLedgerOn
		w.aiActors.adaptiveTraining = true
		w.EnableResidentLedgerModel()
		p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
		m = useTestScriptHelp(w, t.Context())
		if shortReturn {
			// Offer the fixture as a standalone walk, without a transport objective.
			program.Category = "练级"
			w.RecordAIHistory = true
			w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
			w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: program, anchor: program.Anchor, trial: residentScriptTrialReady(program)}}}
			if !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) || e.assistTask == nil {
				t.Error("resident script bid did not start the walk")
				return
			}
		} else if !w.startResidentSharedAssist(e, program.ID, program.Title) {
			t.Error("resident script did not start")
			return
		}
		task = e.assistTask
		w.pausePlayerAssistForItem(e, item, "first missing item")
		if !w.stepResidentSharedAssist(e) {
			t.Error("resident did not wait for its diagnosis")
		}
	})
	if t.Failed() {
		return
	}
	facts := nextScriptHelpFacts(t, m)
	if facts.FillGold <= 0 || facts.Need != item.Need() || facts.Have != 0 || !slices.Contains(facts.Options, "fill") {
		t.Fatalf("missing native supply quote: %+v", facts)
	}
	m.reply <- `{"goal":"fill"}`
	waitActorCondition(t, w, func() bool {
		fill := e.assistTask
		return fill != nil && fill.after != nil && fill.after.resume == task
	})
	w.Do(func() {
		want := sharedFillCounts{Requested: 1, ModelFill: 1, Fill: 1, Started: 1}
		if got := w.aiActors.scriptHelp.ResidentFills; got != want {
			t.Fatalf("expected one unpaid fill start, got %+v", got)
		}
		if scenario == "timeout" {
			*now = now.Add(residentSharedAssistPatience + time.Second)
			if w.stepResidentSharedAssist(e) || e.assistTask != nil || e.char.Gold != startingGold {
				t.Error("timed out fill must hand back without spending")
			}
			status := w.aiActors.scriptHelp
			if status.ResidentFills != want || status.Resident.Handback != 1 || status.Resident.Requested != 1 || status.SharedSkips != (scriptHelpSkips{}) {
				t.Errorf("same fill counted twice: %+v", status)
			}
			return
		}
		cost, tickets := facts.FillGold, 1
		if reduced {
			e.inv[data.EquipSlots] = w.newItem(w.game.Items[e.assistTask.after.help.plan.items[0]])
			cost, tickets = facts.FillGold/2, 2
		}
		if shortReturn {
			checkShortHelpReturn(t, w, e, task, now, facts, item, cost, scenario == "reduced counter shortage")
			return
		}
		blocked := strings.HasSuffix(scenario, "blocked return")
		if blocked || strings.HasSuffix(scenario, "paid timeout") {
			checkInterruptedHelpFill(t, w, e, task, now, facts, item, cost, blocked)
			return
		}
		for range 600 {
			if e.assistTask == task {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != task || task.state != "running" || e.char.Gold != startingGold-cost ||
			w.contractItemCount(e, item) != tickets || w.assistHelpCheckpoint(e, task) != facts.Checkpoint {
			t.Fatal("one native purchase should resume the same task")
		}
		want.Paid = 1
		if reduced {
			want.ReducedResumed = 1
		} else {
			want.Executed = 1
		}
		if got := w.aiActors.scriptHelp.ResidentFills; got != want {
			t.Fatalf("resumed fill %+v, want %+v", got, want)
		}
		if scenario == "reduced walk" {
			checkRequotedWalk(t, w, e, task, now, program, item, cost)
			want.ReducedAdvanced = 1
			status := w.aiActors.scriptHelp
			if status.ResidentFills != want || task.help.unresolved != nil ||
				status.Resident != (ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1}) {
				t.Errorf("resident advance must close only the reduced fill: %+v", status)
			}
			return
		}
		// Model a consumable used by the step before it fails again.
		*e.inv = inventory{}
		w.pausePlayerAssistForItem(e, item, "same missing item")
		want.ReducedPaused = want.ReducedResumed
		*now = now.Add(5 * time.Minute)
		if w.stepResidentSharedAssist(e) || e.assistTask != nil || e.aiActor.resident.sharedAssist != nil {
			t.Error("the repeated gap should return to the resident planner")
		}
		if got := w.aiActors.scriptHelp.Resident; got != (ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: want.Executed, Handback: 1}) {
			t.Errorf("fill handback %+v", got)
		}
		if got := w.aiActors.scriptHelp.ResidentFills; got != want {
			t.Errorf("repeated gap counted progress or another payment: %+v", got)
		}
		if task.help.calls != 1 || e.char.Gold != startingGold-cost {
			t.Error("the repeated gap should leave one diagnosis and one purchase")
		}
	})
	if shortReturn && !t.Failed() {
		checkResidentRedispatch(t, w, e, task, now, program, item, facts, m)
	}
}

func checkResidentRedispatch(t *testing.T, w *World, e *entity, old *playerAssistTask, now *time.Time,
	program *activities.Script, item activities.ContractItem, first assistHelpFacts, m scriptHelpModel) {
	t.Helper()
	var next *playerAssistTask
	var request *assistHelpRequest
	var gold int
	var before ScriptHelpStatus
	w.Do(func() {
		gold, before = e.char.Gold, w.aiActors.scriptHelp
		r := e.aiActor.resident
		bid := residentBid{Goal: "script", Script: program.ID}
		until := now.Add(residentSharedAssistCooldown)
		for _, at := range []time.Time{*now, until.Add(-time.Second)} {
			*now = at
			w.tickPlayerAssistTasks()
			if w.stepResidentSharedAssist(e) || w.runResidentScoredAction(e, bid) || e.assistTask != nil || r.sharedAssist != nil ||
				old.result().Reason != assistReasonStopped || residentHistoryCount(e.aiActor, program.Title) != 1 ||
				w.aiActors.scriptHelp != before || e.char.Gold != gold || w.contractItemCount(e, item) != 1 {
				t.Error("cooldown redispatch reopened the task or repeated a handback, diagnosis or payment")
				return
			}
		}
		*now = until
		if !w.runResidentScoredAction(e, bid) || r.sharedAssist == nil || e.assistTask == nil || e.assistTask == old ||
			e.assistTask != r.sharedAssist.task || e.assistTask.help.calls != 0 || w.assistHelpCheckpoint(e, e.assistTask) != first.Checkpoint {
			t.Error("expected a fresh task at the same checkpoint after cooldown")
			return
		}
		next = e.assistTask
		w.pausePlayerAssistForItem(e, item, "still missing one ticket")
		if !w.stepResidentSharedAssist(e) || e.assistTask != next || next.state != "paused" || next.help.request == nil || e.char.Gold != gold ||
			w.aiActors.scriptHelp.ResidentFills.Started != 1 {
			t.Error("fresh shortage must wait for another decision before ordering")
			return
		}
		request = next.help.request
	})
	if t.Failed() {
		return
	}
	facts := nextScriptHelpFacts(t, m)
	if facts.Checkpoint != first.Checkpoint || facts.Map != first.Map || facts.At != first.At ||
		facts.Failure != assistReasonMissingItem || facts.Item != first.Item || facts.Have != 1 || facts.Need != 2 ||
		facts.FillGold*2 != first.FillGold || !slices.Contains(facts.Options, "fill") {
		t.Fatalf("expected a fresh one-ticket quote: %+v", facts)
	}
	m.reply <- `{"goal":"fill"}`
	waitActorCondition(t, w, func() bool {
		fill := e.assistTask
		return fill != nil && fill.after != nil && fill.after.resume == next
	})
	w.Do(func() {
		fill := e.assistTask
		if fill.after.help != request || request.choice != "fill" {
			t.Error("second order must belong to the new fill decision")
			return
		}
		tickUntilFillEnds(w, e, fill, now)
		if fill.state != "done" || len(fill.care.supply.bought) != 1 || fill.care.supply.spent != facts.FillGold ||
			e.char.Gold != gold-facts.FillGold || w.contractItemCount(e, item) != 2 || e.assistTask != next ||
			next.state != "running" || w.assistHelpCheckpoint(e, next) != first.Checkpoint || next.help.progress != request ||
			e.floor != first.Map || (activities.Point{e.x, e.y}) != first.At || first.At == program.Contract.Produces.At.Anchor {
			t.Error("one new payment must resume only the new task at the original checkpoint")
			return
		}
		want := sharedFillCounts{Requested: 2, ModelFill: 2, Fill: 2, Started: 2, Paid: 2, Executed: before.ResidentFills.Executed + 1}
		stats := ScriptHelpStats{Requested: 2, Valid: 2, Selected: 2, Executed: want.Executed, Handback: 1}
		s := &w.aiActors.scriptHelp
		if s.ResidentFills != want || s.Resident != stats {
			t.Errorf("return counted as progress: %+v %+v", s.ResidentFills, s.Resident)
		}
		checkRequotedWalk(t, w, e, next, now, program, item, 100000-gold+facts.FillGold)
		want.Advanced, stats.Advanced = 1, 1
		if w.stepResidentSharedAssist(e) || e.aiActor.resident.sharedAssist != nil || old.result().Reason != assistReasonStopped ||
			old.help.calls != 1 || old.help.progress != nil || old.training.step != first.Checkpoint.Step ||
			s.ResidentFills != want || s.Resident != stats || residentHistoryCount(e.aiActor, program.Title) != 2 {
			t.Errorf("expected one handback and only the new walk to advance: %+v %+v", s.ResidentFills, s.Resident)
		}
	})
}

func TestScriptHelpResidentDoesNotBypassMissingItemsOrNPCConditions(t *testing.T) {
	for _, missing := range []bool{true, false} {
		name := "NPC condition"
		if missing {
			name = "no approved supply budget"
		}
		t.Run(name, func(t *testing.T) {
			w, _, _ := setup(t)
			var m scriptHelpModel
			var e *entity
			var task *playerAssistTask
			w.Do(func() {
				p, actor, program := sharedAssistResidentFixture(t, w)
				e = actor
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				if !w.startResidentSharedAssist(e, program.ID, program.Title) {
					t.Fatal("resident script did not start")
				}
				task = e.assistTask
				task.training.budget = 0
				if missing {
					w.pausePlayerAssistForItem(e, villageFeather, "private missing item detail")
				} else {
					w.pausePlayerAssistTaskFor(e, assistReasonNPC, "private NPC reply")
				}
				if !w.stepResidentSharedAssist(e) {
					t.Fatal("paused task did not request diagnosis")
				}
			})
			facts := nextScriptHelpFacts(t, m)
			want := assistReasonNPC
			if missing {
				want = assistReasonMissingItem
				if facts.Item == "" || facts.Need != 1 || facts.Have != 0 {
					t.Fatalf("expected the real shortage: %+v", facts)
				}
			}
			if facts.Failure != want || len(facts.Options) != 2 || facts.FillGold != 0 {
				t.Fatalf("only keep and check are legal here: %+v", facts)
			}
			m.reply <- `{"goal":"fill"}`
			waitActorCondition(t, w, func() bool {
				return task.help.request != nil && task.help.request.choice == "keep"
			})
			w.Do(func() {
				gold := e.char.Gold
				if w.aiActors.scriptHelp.ResidentFills != (sharedFillCounts{}) {
					t.Error("unoffered fill counted as a priced request")
				}
				if w.stepResidentSharedAssist(e) || e.assistTask != nil || e.char.Gold != gold {
					t.Fatal("an illegal candidate must hand the task back without buying or advancing")
				}
			})
		})
	}
}

func tickHelpWalk(w *World, e *entity, task *playerAssistTask, now *time.Time) {
	for range 60 {
		if e.assistTask != task {
			break
		}
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
}

func checkRequotedWalk(t *testing.T, w *World, e *entity, task *playerAssistTask, now *time.Time, program *activities.Script, item activities.ContractItem, cost int) {
	t.Helper()
	tickHelpWalk(w, e, task, now)
	dest := program.Contract.Produces.At
	if task.result().State != assistTaskCompleted || e.floor != dest.Floor || (activities.Point{e.x, e.y}) != dest.Anchor ||
		task.help.calls != 1 || e.char.Gold != 100000-cost || w.contractItemCount(e, item) != 2 {
		t.Fatalf("expected original destination without another purchase: %+v", task.result())
	}
}

// Stop ticking on the first debit, before the supply trip starts back.
func runHelpFillToPayment(t *testing.T, w *World, e *entity, task *playerAssistTask, now *time.Time, facts assistHelpFacts, item activities.ContractItem, cost int) *playerAssistTask {
	t.Helper()
	fill := e.assistTask
	if fill == nil || fill.after == nil || fill.after.resume != task || fill.after.returnTo == nil {
		t.Fatal("expected a return trip to the original task")
	}
	gold := e.char.Gold
	for range 600 {
		if e.char.Gold != gold || e.assistTask != fill {
			break
		}
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
	origin := assistRoutePoint{facts.Map, facts.At[0], facts.At[1]}
	if e.assistTask != fill || fill.state != "running" || *fill.after.returnTo != origin ||
		(assistRoutePoint{e.floor, e.x, e.y}) == origin || gold-e.char.Gold != cost ||
		fill.care.supply.spent != cost || w.contractItemCount(e, item) != facts.Need {
		t.Fatal("expected one purchase away from the original position")
	}
	status := &w.aiActors.scriptHelp
	counts := status.PlayerFills
	if isResident(e) {
		counts = status.ResidentFills
	}
	want := sharedFillCounts{Requested: 1, ModelFill: 1, Fill: 1, Started: 1, Paid: 1}
	if counts != want || task.help.progress != nil {
		t.Fatalf("first debit before return: %+v", counts)
	}
	return fill
}

func tickUntilFillEnds(w *World, e *entity, fill *playerAssistTask, now *time.Time) {
	for i := 0; i < 600 && e.assistTask == fill; i++ {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
}

// Remove one of two tickets after checkout. Returning with one distinguishes
// a fresh inventory check from both the initial gap and the paid order.
func checkShortHelpReturn(t *testing.T, w *World, e *entity, task *playerAssistTask, now *time.Time, facts assistHelpFacts, item activities.ContractItem, cost int, atCounter bool) {
	t.Helper()
	t.Cleanup(func() {
		if n := w.Panics(); n != 0 {
			t.Errorf("world caught %d panics", n)
		}
	})
	gold, budget := e.char.Gold, task.training.budget
	fill := runHelpFillToPayment(t, w, e, task, now, facts, item, cost)
	if !atCounter {
		counter := assistRoutePoint{e.floor, e.x, e.y}
		for range 600 {
			if e.assistTask != fill || (assistRoutePoint{e.floor, e.x, e.y}) != counter {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		at := assistRoutePoint{e.floor, e.x, e.y}
		if e.assistTask != fill || fill.state != "running" || at == counter || at == *fill.after.returnTo {
			t.Fatal("expected to be on the way back from the shop")
		}
	}
	id := fill.after.help.plan.items[0]
	if facts.Need != 2 || !w.takeItems(e, []itemNeed{{ID: id, N: 1}}, false) {
		t.Fatal("expected two tickets at checkout and one removed before return")
	}
	tickUntilFillEnds(w, e, fill, now)
	if len(fill.care.supply.bought) != 1 || e.char.Gold != gold-cost || fill.care.supply.spent != cost || w.contractItemCount(e, item) != 1 {
		t.Fatalf("expected one debit of %d, got debit=%d spent=%d purchases=%d held=%d", cost,
			gold-e.char.Gold, fill.care.supply.spent, len(fill.care.supply.bought), w.contractItemCount(e, item))
	}
	if fill.state != "done" || e.assistTask != task || task.state != "paused" || task.reason != assistReasonMissingItem ||
		e.floor != facts.Map || (activities.Point{e.x, e.y}) != facts.At || w.assistHelpCheckpoint(e, task) != facts.Checkpoint ||
		task.gap == nil || task.gap.Item != item || task.gap.Have != 1 || task.gap.Need != 2 || task.help.progress != nil {
		t.Fatalf("expected a fresh shortage at the original checkpoint: %+v gap=%+v", task.result(), task.gap)
	}
	status := &w.aiActors.scriptHelp
	counts, stats := &status.PlayerFills, &status.Player
	want := sharedFillCounts{Requested: 1, ModelFill: 1, Fill: 1, Started: 1, Paid: 1}
	wantStats := ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1}
	if cost == facts.FillGold {
		want.Executed, wantStats.Executed = 1, 1
	}
	if isResident(e) {
		counts, stats = &status.ResidentFills, &status.Resident
		r := e.aiActor.resident
		if w.stepResidentSharedAssist(e) || e.assistTask != nil || r.sharedAssist != nil || task.help.unresolved != nil ||
			r.sharedAssistHandback.id != facts.Checkpoint.Script || r.sharedAssistHandback.reason != assistReasonMissingItem ||
			task.training.budget != budget-cost {
			t.Fatalf("expected one missing-item handback charging only the bill: %+v", r.sharedAssistHandback)
		}
		wantStats.Handback = 1
	} else {
		view := task.gapView
		if len(view.gaps) != 1 || view.gaps[0].Have != 1 || view.gaps[0].Need != 2 ||
			!slices.Equal(view.fillItems, []int{id}) || view.fillGold*2 != facts.FillGold {
			t.Fatalf("expected a new offer for only the missing ticket: %+v", view)
		}
		*now = now.Add(time.Minute)
		w.tickPlayerAssistTasks()
		if e.assistTask != task || task.state != "paused" {
			t.Fatal("the new offer must wait for confirmation")
		}
	}
	if *counts != want || *stats != wantStats || task.help.calls != 1 || task.training.step != facts.Checkpoint.Step ||
		e.char.Gold != gold-cost || fill.care.supply.spent != cost || w.contractItemCount(e, item) != 1 {
		t.Fatalf("short return repeated the purchase or credited progress: %+v %+v", *counts, *stats)
	}
}

// Confirm the new one-ticket offer through the panel after replaying the old help preview.
func checkManualRefill(t *testing.T, w *World, id int, client *fakeClient, task *playerAssistTask, now *time.Time,
	program *activities.Script, facts assistHelpFacts, item activities.ContractItem, old proto.AssistHelp) {
	t.Helper()
	offer := lastAssistStatus(client)
	if offer == nil || offer.ID != program.ID || offer.State != "paused" || len(offer.FillItems) != 1 ||
		offer.FillGold*2 != facts.FillGold || old.PauseID == "" || old.PreviewID == "" {
		t.Fatalf("expected a new single-ticket offer after a confirmed preview: %+v", offer)
	}
	var gold int
	var counts sharedFillCounts
	var stats ScriptHelpStats
	w.Do(func() {
		gold = w.players[id].char.Gold
		counts, stats = w.aiActors.scriptHelp.PlayerFills, w.aiActors.scriptHelp.Player
	})
	w.AssistHelp(id, old)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != task || task.state != "paused" || task.help.request != nil || task.help.progress != nil ||
			w.aiActors.scriptHelp.PlayerFills != counts || w.aiActors.scriptHelp.Player != stats ||
			w.assistHelpCheckpoint(e, task) != facts.Checkpoint || e.char.Gold != gold || w.contractItemCount(e, item) != 1 {
			t.Error("replaying the old preview changed the new pause or assets")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", FillItems: offer.FillItems, FillGold: offer.FillGold})
	w.Do(func() {
		e := w.players[id]
		fill := e.assistTask
		if fill == nil || fill.after == nil || fill.after.resume != task || fill.after.help != nil {
			t.Error("expected a separate manual refill for the original task")
			return
		}
		tickUntilFillEnds(w, e, fill, now)
		if fill.state != "done" || len(fill.care.supply.bought) != 1 || fill.care.supply.spent != offer.FillGold ||
			e.char.Gold != gold-offer.FillGold || w.contractItemCount(e, item) != 2 {
			t.Errorf("expected one new debit of %d, got %d, held %d", offer.FillGold, gold-e.char.Gold, w.contractItemCount(e, item))
			return
		}
		status := &w.aiActors.scriptHelp
		if e.assistTask != task || task.state != "running" || task.gap != nil || task.help.progress != nil ||
			w.assistHelpCheckpoint(e, task) != facts.Checkpoint || status.PlayerFills != counts || status.Player != stats {
			t.Errorf("manual refill did not independently resume the checkpoint: %+v %+v %+v", task.result(), w.assistHelpCheckpoint(e, task), status.PlayerFills)
			return
		}
		if (activities.Point{e.x, e.y}) == program.Contract.Produces.At.Anchor {
			t.Error("manual refill already at the destination before the original walk")
			return
		}
		checkRequotedWalk(t, w, e, task, now, program, item, 100000-gold+offer.FillGold)
		if status.PlayerFills != counts || status.Player != stats {
			t.Errorf("manual progress credited to the previous help request: %+v %+v", status.PlayerFills, status.Player)
		}
	})
}

// Occupy the departure tile only after checkout. Let the return pathfinder
// encounter the obstacle, then clear it without moving the actor.
func blockHelpReturn(t *testing.T, w *World, e *entity, fill *playerAssistTask, now *time.Time, facts assistHelpFacts) {
	t.Helper()
	origin := *fill.after.returnTo
	const blocker = -600
	floor := w.floors[origin.Floor]
	if floor[blocker] != nil {
		t.Fatal("return blocker ID in use")
	}
	floor[blocker] = &entity{id: blocker, kind: "npc", floor: origin.Floor, x: origin.X, y: origin.Y}
	defer delete(floor, blocker)
	gold, status := e.char.Gold, w.aiActors.scriptHelp
	for range 600 {
		if e.assistTask != fill || fill.state != "running" {
			break
		}
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
	task := fill.after.resume
	if e.assistTask != fill || fill.state != "paused" || fill.reason != assistReasonPath ||
		e.floor != origin.Floor || fill.goal != (aiWaypoint{x: origin.X, y: origin.Y}) ||
		(e.x == origin.X && e.y == origin.Y) || task.training.step != facts.Checkpoint.Step ||
		task.help.progress != nil || e.char.Gold != gold || w.aiActors.scriptHelp != status {
		t.Fatalf("expected a blocked return without another payment or progress: %+v", fill.result())
	}
}

// Full-price settlement is independent of resuming or advancing the script.
func checkInterruptedHelpFill(t *testing.T, w *World, e *entity, task *playerAssistTask, now *time.Time, facts assistHelpFacts, item activities.ContractItem, cost int, blocked bool) {
	t.Helper()
	gold := e.char.Gold
	fill := runHelpFillToPayment(t, w, e, task, now, facts, item, cost)
	status := &w.aiActors.scriptHelp
	counts, stats := &status.PlayerFills, &status.Player
	want := sharedFillCounts{Requested: 1, ModelFill: 1, Fill: 1, Started: 1, Paid: 1}
	wantStats := ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1}
	if isResident(e) {
		counts, stats = &status.ResidentFills, &status.Resident
		r := e.aiActor.resident
		budget := task.training.budget
		deadline := fill.care.started.Add(residentSharedAssistPatience)
		if !now.Before(deadline) || !w.stepResidentSharedAssist(e) || e.assistTask != fill {
			t.Fatal("resident lost the paid trip before timeout")
		}
		if blocked {
			blockHelpReturn(t, w, e, fill, now, facts)
			if !now.Before(deadline) {
				t.Fatal("return blocked too late to distinguish it from timeout")
			}
		} else {
			*now = deadline
		}
		if w.stepResidentSharedAssist(e) || e.assistTask != nil || r.sharedAssist != nil ||
			task.training.step != facts.Checkpoint.Step ||
			r.sharedAssistHandback.id != facts.Checkpoint.Script || r.sharedAssistHandback.reason != assistReasonPath ||
			task.help.unresolved != nil || task.training.budget != budget-cost {
			t.Fatalf("expected one path handback charging only the bill: %+v", r.sharedAssistHandback)
		}
		wantStats.Handback = 1
	} else if !w.cancelAssistTask(e, fill) || e.assistTask != task || task.state != "paused" ||
		task.reason != assistReasonPath || task.gap != nil || task.training.step != facts.Checkpoint.Step {
		t.Fatal("player stop must leave the original step paused for return, without another item gap")
	}
	if cost == facts.FillGold {
		want.Executed, wantStats.Executed = 1, 1
	}
	if w.cancelAssistTask(e, fill) || *counts != want || *stats != wantStats || task.help.progress != nil ||
		task.help.calls != 1 || gold-e.char.Gold != cost || w.contractItemCount(e, item) != facts.Need {
		t.Fatalf("interrupted payment misattributed or repeated: %+v %+v", *counts, *stats)
	}
}

func checkPlayerHelpReturn(t *testing.T, w *World, id int, task *playerAssistTask, now *time.Time, program *activities.Script, facts assistHelpFacts, item activities.ContractItem, reduced bool) {
	t.Helper()
	cost := facts.FillGold
	var fill *playerAssistTask
	w.Do(func() {
		e := w.players[id]
		if reduced {
			e.inv[data.EquipSlots] = w.newItem(w.game.Items[e.assistTask.after.help.plan.items[0]])
			cost /= 2
		}
		fill = runHelpFillToPayment(t, w, e, task, now, facts, item, cost)
		blockHelpReturn(t, w, e, fill, now, facts)
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != fill || fill.state != "running" {
			t.Fatal("resume did not continue the paid return trip")
		}
		for range 600 {
			if e.assistTask != fill {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		want := sharedFillCounts{Requested: 1, ModelFill: 1, Fill: 1, Started: 1, Paid: 1}
		stats := ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1}
		if reduced {
			want.ReducedResumed = 1
		} else {
			want.Executed, stats.Executed = 1, 1
		}
		status := &w.aiActors.scriptHelp
		if e.assistTask != task || task.state != "running" || e.floor != facts.Map ||
			(activities.Point{e.x, e.y}) != facts.At || w.assistHelpCheckpoint(e, task) != facts.Checkpoint ||
			task.help.progress != fill.after.help || e.char.Gold != 100000-cost || fill.care.supply.spent != cost ||
			status.PlayerFills != want || status.Player != stats {
			t.Fatalf("expected the original position and checkpoint before progress: %+v %+v", task.result(), status.PlayerFills)
		}
		checkRequotedWalk(t, w, e, task, now, program, item, cost)
		if reduced {
			want.ReducedAdvanced = 1
		} else {
			want.Advanced, stats.Advanced = 1, 1
		}
		if task.help.progress != nil || status.PlayerFills != want || status.Player != stats {
			t.Errorf("expected one original step advance: %+v %+v", status.PlayerFills, status.Player)
		}
	})
}

func TestScriptHelpFillRequote(t *testing.T) {
	for _, stage := range []string{
		"before reply", "before confirmation", "after start", "after start then pause",
		"stop after full payment", "stop after reduced payment", "full blocked return", "reduced blocked return",
		"full return shortage", "reduced return shortage", "reduced counter shortage",
	} {
		t.Run(stage, func(t *testing.T) {
			w, client, id, program, now := gapPlayer(t, "fill-requote")
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
			var m scriptHelpModel
			var task *playerAssistTask
			var cmd proto.AssistHelp
			item := villageFeather
			item.Count = 2
			w.Do(func() {
				m = useTestScriptHelp(w, t.Context())
				e := w.players[id]
				task = e.assistTask
				w.pausePlayerAssistForItem(e, item, "missing")
				cmd.PauseID = task.help.pauseID
			})
			w.AssistHelp(id, cmd)
			facts := nextScriptHelpFacts(t, m)
			if facts.Need != 2 || facts.Have != 0 || facts.FillGold <= 0 || !slices.Contains(facts.Options, "fill") {
				t.Fatalf("expected a two-ticket quote, got %+v", facts)
			}
			supplyOne := func() {
				w.Do(func() {
					e := w.players[id]
					itemID := task.help.request.plan.items[0]
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[itemID])
					if fresh := w.assistHelpPlan(e, task); fresh.Have != 1 || fresh.FillGold*2 != facts.FillGold {
						t.Fatalf("expected a one-ticket quote, got %+v", fresh)
					}
				})
			}
			want := sharedFillCounts{Requested: 1, ModelFill: 1}
			if stage == "before reply" {
				supplyOne()
			}
			m.reply <- `{"goal":"fill"}`
			waitActorCondition(t, w, func() bool {
				q := task.help.request
				return q == nil || q.previewID != ""
			})
			if stage != "before reply" {
				want.Fill = 1
				w.Do(func() { cmd.PreviewID = task.help.request.previewID })
				if stage == "before confirmation" {
					supplyOne()
				}
				w.AssistHelp(id, cmd)
			}
			if strings.HasSuffix(stage, "blocked return") {
				checkPlayerHelpReturn(t, w, id, task, now, program, facts, item, stage == "reduced blocked return")
				return
			}
			w.Do(func() {
				e := w.players[id]
				if strings.HasPrefix(stage, "stop after") || strings.HasSuffix(stage, "shortage") {
					cost := facts.FillGold
					if strings.Contains(stage, "reduced") {
						e.inv[data.EquipSlots] = w.newItem(w.game.Items[e.assistTask.after.help.plan.items[0]])
						cost /= 2
					}
					if strings.HasSuffix(stage, "shortage") {
						client.take()
						checkShortHelpReturn(t, w, e, task, now, facts, item, cost, stage == "reduced counter shortage")
						return
					}
					checkInterruptedHelpFill(t, w, e, task, now, facts, item, cost, false)
					return
				}
				if strings.HasPrefix(stage, "after start") {
					want.Started = 1
					fill := e.assistTask
					if fill == task || fill.after.resume != task {
						t.Fatal("expected the approved fill")
					}
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[fill.after.help.plan.items[0]])
					for range 600 {
						if e.assistTask == task {
							break
						}
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.tickPlayerAssistTasks()
						if e.char.Gold < 100000 && e.assistTask != task {
							want.Paid = 1
							if got := w.aiActors.scriptHelp.PlayerFills; got != want {
								t.Fatalf("first debit must be visible before return: %+v", got)
							}
						}
					}
					want.Paid, want.ReducedResumed = 1, 1
					if e.assistTask != task || task.state != "running" || e.char.Gold != 100000-facts.FillGold/2 ||
						w.contractItemCount(e, item) != 2 || w.assistHelpCheckpoint(e, task) != facts.Checkpoint ||
						w.aiActors.scriptHelp.PlayerFills != want {
						t.Fatal("reduced bill must buy just the outstanding ticket without full-quote credit")
					}
					if stage == "after start then pause" {
						w.pausePlayerAssistTask(e, "same step blocked again")
						want.ReducedPaused = 1
						if task.state != "paused" || task.help.progress != nil || w.aiActors.scriptHelp.PlayerFills != want {
							t.Fatal("expected one pause at the original step")
						}
						// Later manual recovery cannot be attributed to the fill.
						w.resumePlayerAssistTask(e, task, "continue")
					} else {
						want.ReducedAdvanced = 1
					}
					checkRequotedWalk(t, w, e, task, now, program, item, facts.FillGold/2)
					if got := w.aiActors.scriptHelp.Player; got != (ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1}) {
						t.Errorf("reduced payment leaked into full-quote counts: %+v", got)
					}
				} else if e.assistTask != task || task.state != "paused" || task.help.request != nil || e.char.Gold != 100000 || w.contractItemCount(e, item) != 1 {
					t.Fatal("stale quote changed the original pause or spent gold")
				}
				if got := w.aiActors.scriptHelp; got.PlayerFills != want || got.ResidentFills != (sharedFillCounts{}) {
					t.Errorf("fill counts %+v, want %+v", got.PlayerFills, want)
				}
			})
			// A fatal assertion in the first phase can stop the world goroutine.
			// Do not send it another command after a failed check.
			if !t.Failed() && strings.HasSuffix(stage, "shortage") {
				checkManualRefill(t, w, id, client, task, now, program, facts, item, cmd)
			}
		})
	}
}

func TestScriptHelpStalePreviewCannotSpend(t *testing.T) {
	for _, scenario := range []string{"cancelled", "expired", "already supplied", "gold restored after rejection", "window closed after rejection"} {
		t.Run(scenario, func(t *testing.T) {
			w, client, id, program, now := gapPlayer(t, "stale-help")
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
			var m scriptHelpModel
			var cmd proto.AssistHelp
			w.Do(func() {
				m = useTestScriptHelp(w, t.Context())
				e := w.players[id]
				w.pausePlayerAssistForItem(e, villageFeather, "missing")
				cmd.PauseID = e.assistTask.help.pauseID
			})
			w.AssistHelp(id, cmd)
			nextScriptHelpFacts(t, m)
			m.reply <- `{"goal":"fill"}`
			waitActorCondition(t, w, func() bool {
				q := w.players[id].assistTask.help.request
				return q != nil && q.previewID != ""
			})
			var original *playerAssistTask
			wantHeld, wantStale, wantGold := 0, 1, 100000
			w.Do(func() {
				e := w.players[id]
				original = e.assistTask
				q := original.help.request
				cmd.PreviewID = q.previewID
				switch scenario {
				case "cancelled":
					w.cancelAssistTask(e, original)
					wantStale = 0
				case "window closed after rejection":
					e.window = &npcWindow{}
				case "expired":
					*now = q.deadline
				case "gold restored after rejection":
					wantGold = q.plan.FillGold
					e.char.Gold = wantGold - 1
				case "already supplied":
					if len(q.plan.items) != 1 {
						t.Errorf("expected one quoted feather, got %v", q.plan.items)
						return
					}
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[q.plan.items[0]])
					wantHeld = 1
				}
			})
			client.take()
			w.AssistHelp(id, cmd)
			if scenario == "window closed after rejection" {
				w.Do(func() {
					e := w.players[id]
					if e.window == nil || e.char.Gold != wantGold || e.assistTask != original || original.help.request != nil {
						t.Error("open NPC window must invalidate the quote without closing the window or starting a purchase")
					}
					e.window = nil
				})
			}
			if scenario == "gold restored after rejection" {
				w.Do(func() {
					e := w.players[id]
					if e.char.Gold != wantGold-1 || e.assistTask != original || original.help.request != nil {
						t.Error("insufficient funds must invalidate the quote without starting a purchase")
					}
					e.char.Gold = wantGold
				})
			}
			w.AssistHelp(id, cmd)
			w.Do(func() {
				e := w.players[id]
				if got := w.aiActors.scriptHelp.Player; got != (ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1}) || e.char.Gold != wantGold || w.contractItemCount(e, villageFeather) != wantHeld {
					t.Errorf("unexpected preview effects: stats=%+v gold=%d feathers=%d", got, e.char.Gold, w.contractItemCount(e, villageFeather))
				}
				if scenario == "cancelled" {
					if e.assistTask != nil {
						t.Error("cancelled task restarted")
					}
				} else if e.assistTask != original || original.state != "paused" || original.help.pauseID != cmd.PauseID || original.help.request != nil {
					t.Error("expected the original pause with the stale request cleared")
				}
			})
			stale := 0
			for _, msg := range client.take() {
				if status, ok := msg.(*proto.AssistHelpStatus); ok {
					if status.State != "stale" || status.PauseID != cmd.PauseID || status.PreviewID != "" {
						t.Errorf("unexpected help response: %+v", status)
					}
					stale++
				}
			}
			if stale != wantStale {
				t.Errorf("got %d help responses, want %d", stale, wantStale)
			}
		})
	}
}

func TestScriptHelpExternalArrivalDoesNotAdvance(t *testing.T) {
	w, _, id, program, _ := gapPlayer(t, "external-arrival")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		var stats ScriptHelpStats
		task.help.progress = &assistHelpRequest{stats: &stats, plan: w.assistHelpPlan(e, task)}
		task.help.progress.plan.Checkpoint = w.assistHelpCheckpoint(e, task)
		d := task.training.destination
		e.floor, e.x, e.y = d.floor, d.anchor.x, d.anchor.y
		w.stepPlayerAssistTraining(e, task)
		if task.state != "done" || stats.Advanced != 0 {
			t.Errorf("external arrival %s %+v", task.state, stats)
		}
	})
}

func TestScriptHelpActivityWalkMovesPastCheckpointOnce(t *testing.T) {
	testScriptHelpActivityWalk(t, false)
}

func TestScriptHelpPlayerMovedBeforeRetryReply(t *testing.T) {
	testScriptHelpActivityWalk(t, true)
}

func testScriptHelpActivityWalk(t *testing.T, moveBeforeReply bool) {
	t.Helper()
	w, _, id, program, now := gapPlayer(t, "activity-walk")
	var m scriptHelpModel
	var cmd proto.AssistHelp
	w.Do(func() {
		m = useTestScriptHelp(w, t.Context())
		e := w.players[id]
		to := program.Contract.Produces.At.Anchor
		route := activities.Route{Action: "walk", Floor: e.floor, At: to}
		goal := aiWaypoint{x: to[0], y: to[1]}
		task := &playerAssistTask{state: "running", hasRoute: true, route: route, goal: goal}
		task.plan.ID = "walk-test"
		e.assistTask = task
		w.pausePlayerAssistTaskFor(e, assistReasonPath, "blocked")
		cmd.PauseID = task.help.pauseID
		for _, mutate := range []func(*playerAssistTask){
			func(a *playerAssistTask) { a.route.To = 200 },
			func(a *playerAssistTask) { a.help.checkpoint.TargetFloor = 200 },
			func(a *playerAssistTask) { a.help.checkpoint.Action = "gate" },
			func(a *playerAssistTask) { a.goal.x-- },
			func(a *playerAssistTask) { a.goal.exitFloor = 200 },
		} {
			other := *task
			mutate(&other)
			if w.plainAssistWalk(e, &other, other.help.checkpoint) {
				t.Error("classified an indirect walk as direct")
			}
		}
		portal := &World{game: &data.Game{Warps: map[int]map[[2]int]data.Warp{e.floor: {to: {ToFloor: 200}}}}}
		if portal.plainAssistWalk(e, task, task.help.checkpoint) {
			t.Error("classified a warp as a plain walk")
		}
	})
	w.AssistHelp(id, cmd)
	if facts := nextScriptHelpFacts(t, m); facts.PathRecheck != plainWalkRecheck {
		t.Fatalf("player walk facts: %+v", facts)
	}
	if moveBeforeReply {
		w.Do(func() { w.players[id].x++ })
	}
	m.reply <- `{"goal":"retry"}`
	if moveBeforeReply {
		waitActorCondition(t, w, func() bool { return w.players[id].assistTask.help.request == nil })
		w.Do(func() {
			e := w.players[id]
			status := w.aiActors.scriptHelp
			if status.PlayerPaths.WithRetry != (interpreterChoiceCounts{Requested: 1, ModelRetry: 1}) ||
				status.PlayerPaths.OrdinaryOffer != (pathRetryCounts{interpreterChoiceCounts: status.PlayerPaths.WithRetry}) ||
				status.Player != (ScriptHelpStats{Requested: 1}) || e.assistTask.state != "paused" || e.char.Gold != 100000 {
				t.Errorf("stale retry changed player state or counters: %+v", status)
			}
		})
		return
	}
	waitActorCondition(t, w, func() bool {
		q := w.players[id].assistTask.help.request
		return q != nil && q.previewID != ""
	})
	w.Do(func() {
		cmd.PreviewID = w.players[id].assistTask.help.request.previewID
		paths := w.aiActors.scriptHelp.PlayerPaths
		got := paths.WithRetry
		if got != (interpreterChoiceCounts{Requested: 1, ModelRetry: 1, Retry: 1}) ||
			paths.OrdinaryOffer != (pathRetryCounts{interpreterChoiceCounts: got}) || paths.LearnedHit != (pathRetryCounts{}) {
			t.Errorf("preview %+v", got)
		}
		wire, err := json.Marshal(got)
		if err != nil || !strings.Contains(string(wire), `"model_retry":1`) || !strings.Contains(string(wire), `"executed":0`) || !strings.Contains(string(wire), `"advanced":0`) {
			t.Errorf("missing explicit preview counters: %s (%v)", wire, err)
		}
	})
	w.AssistHelp(id, cmd)
	w.AssistHelp(id, cmd)
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		goal, route := task.goal, task.route
		if got := w.aiActors.scriptHelp.PlayerPaths.WithRetry; got != (interpreterChoiceCounts{Requested: 1, ModelRetry: 1, Retry: 1, Executed: 1}) {
			t.Errorf("confirmed %+v", got)
		}
		for range 20 {
			if goal.reached(e.x, e.y) {
				break
			}
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.walkPlayerAssistRoute(e, task, route, goal)
		}
		stats := w.aiActors.scriptHelp.Player
		paths := w.aiActors.scriptHelp.PlayerPaths
		if paths.WithRetry != (interpreterChoiceCounts{Requested: 1, ModelRetry: 1, Retry: 1, Executed: 1, Advanced: 1}) ||
			paths.OrdinaryOffer != (pathRetryCounts{interpreterChoiceCounts: paths.WithRetry, FirstOrdinary: 1, AdvancedOrdinary: 1}) ||
			paths.LearnedHit != (pathRetryCounts{}) {
			t.Errorf("walk outcomes %+v", paths)
		}
		if !goal.reached(e.x, e.y) || stats.Executed != 1 || stats.Advanced != 1 || task.help.progress != nil {
			t.Errorf("walk %+v", stats)
		}
	})
}

func TestScriptHelpPathSourcesJSON(t *testing.T) {
	var status ScriptHelpStatus
	for _, learned := range []bool{true, false} {
		q := &assistHelpRequest{stats: &status.Resident}
		q.plan.Options = []string{"keep", "check", "retry"}
		q.plan.LearnedPath = learned
		status.trackPathChoices(&entity{aiActor: &aiActorProfile{}}, q)
		q.recordRequest()
		q.recordModelReply("retry")
		q.recordChoice("retry")
		q.recordExecution()
		if learned {
			q.walk.learned = true
			q.walk.moved(false)
			q.walk.learned = false
		}
		q.walk.moved(true)
		q.recordAdvance()
	}
	// A player check can become stale before it is accepted.
	q := &assistHelpRequest{stats: &status.Player}
	q.plan.Options = []string{"keep", "check", "retry"}
	status.trackPathChoices(&entity{}, q)
	q.recordRequest()
	q.recordModelReply("check")
	wire, err := json.Marshal(status)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Player map[string]map[string]uint64 `json:"player_paths"`
		Paths  map[string]map[string]uint64 `json:"resident_paths"`
	}
	if err := json.Unmarshal(wire, &got); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"with_retry", "ordinary_offer"} {
		g := got.Player[key]
		if n, ok := g["model_keep"]; !ok || n != 0 || g["model_check"] != 1 || g["check"] != 0 || g["executed"] != 0 || g["advanced"] != 0 {
			t.Errorf("unexpected player %s counts: %v", key, g)
		}
	}
	hit, ordinary := got.Paths["learned_hit"], got.Paths["ordinary_offer"]
	if len(got.Paths) != 3 || got.Paths["with_retry"]["advanced"] != 2 ||
		hit["requested"] != 1 || hit["first_learned"] != 1 || hit["mixed"] != 1 || hit["advanced_mixed"] != 1 ||
		ordinary["requested"] != 1 || ordinary["first_ordinary"] != 1 || ordinary["advanced_ordinary_only"] != 1 ||
		!strings.Contains(string(wire), `"advanced_learned_only":0`) {
		t.Errorf("unexpected path groups: %s", wire)
	}
}

func TestScriptHelpPathGoalBeforeWarpOrNPC(t *testing.T) {
	for _, action := range []string{"walk", "gate", "buy", "vehicle"} {
		t.Run(action, func(t *testing.T) {
			route := activities.Route{Floor: 100, Action: action, To: 200, At: activities.Point{30, 30}, Checkpoints: []activities.Point{{10, 10}}}
			goal := aiWaypoint{x: 10, y: 10}
			start := assistRoutePoint{100, 9, 10}
			var stats ScriptHelpStats
			task := &playerAssistTask{}
			task.help.checkpoint = assistHelpCheckpoint{Floor: 100, Action: action, Target: route.At, TargetFloor: route.To}
			q := &assistHelpRequest{stats: &stats, goal: goal, route: route, from: start}
			q.plan.Checkpoint = task.help.checkpoint
			q.plan.Failure = assistReasonPath
			task.help.progress = q
			e := &entity{floor: 100, x: 10, y: 10}
			task.helpMoved(e, route, goal, start, false)
			task.helpMoved(e, route, goal, start, false)
			if stats.Advanced != 1 {
				t.Errorf("path goal %+v", stats)
			}
		})
	}
}

func TestScriptHelpPathRetryNeedsMovementEvenWhenCursorAdvances(t *testing.T) {
	var stats ScriptHelpStats
	task := &playerAssistTask{}
	start := assistRoutePoint{817, 9, 10}
	route := activities.Route{Floor: 817, To: 817, Action: activities.RouteWarp, At: activities.Point{10, 10}}
	goal := aiWaypoint{x: 10, y: 10, exitFloor: 817}
	q := &assistHelpRequest{stats: &stats, route: route, goal: goal, from: start}
	q.plan.Failure = assistReasonPath
	q.plan.Checkpoint.Floor = 817
	task.help.checkpoint = q.plan.Checkpoint
	task.help.progress = q
	task.help.trainingAdvanced(q, activities.RouteCollect)
	if stats.Advanced != 0 {
		t.Fatal("external item credited to path retry")
	}
	e := &entity{floor: 817, x: 20, y: 30}
	task.helpMoved(e, route, goal, start, false)
	if stats.Advanced != 0 {
		t.Fatal("unverified landing credited")
	}
	q.from = start
	task.helpMoved(e, route, goal, start, true)
	if stats.Advanced != 1 {
		t.Fatal("verified same-floor warp missing")
	}
}

func TestScriptHelpResidentSharedHandbackSkips(t *testing.T) {
	for _, reason := range []string{"disabled", "ledger", "cooldown", "planning", "provider", "busy", "shared_budget", "actor_budget", "unsupported", "call_limit"} {
		t.Run(reason, func(t *testing.T) {
			w, _, _ := setup(t)
			checked := false
			w.Do(func() {
				p, e, program := sharedAssistResidentFixture(t, w)
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				useTestScriptHelp(w, t.Context())
				if !w.startResidentSharedAssist(e, program.ID, program.Title) {
					t.Error("script did not start")
					return
				}
				pause := assistReasonPath
				if reason == "unsupported" {
					e.assistTask.help.calls = assistHelpCallLimit
					pause = assistReasonConfirmation
				}
				if reason == "call_limit" {
					e.assistTask.help.calls = assistHelpCallLimit
				}
				w.pausePlayerAssistTaskFor(e, pause, "private route detail")
				brain := w.aiActors.brain
				now := w.now()
				switch reason {
				case "disabled":
					w.aiActors.ledgerPlanner = false
				case "ledger":
					p.resident.workLedger = nil
				case "cooldown":
					p.resident.nextScriptHelp = now.Add(time.Minute)
				case "planning":
					p.planning = true
				case "provider":
					w.aiActors.brain = nil
				case "busy":
					brain.decisions = make(chan struct{})
				case "shared_budget":
					for i := range brain.planningCalls {
						brain.planningCalls[i] = now
					}
					for i := range brain.stallCalls {
						brain.stallCalls[i] = now
					}
				case "actor_budget":
					for i := range p.modelCalls {
						p.modelCalls[i] = now
					}
				}
				if w.stepResidentSharedAssist(e) || e.assistTask != nil || p.resident.sharedAssistHandback.reason != pause {
					t.Error("missing planner handback")
				}
				status := w.aiActors.scriptHelp
				if status.Resident != (ScriptHelpStats{}) || status.Player != (ScriptHelpStats{}) {
					t.Error("skip counted as model activity")
				}
				data, err := json.Marshal(status)
				if err != nil {
					t.Error(err)
					return
				}
				var fields map[string]map[string]uint64
				if err := json.Unmarshal(data, &fields); err != nil {
					t.Error(err)
					return
				}
				var total uint64
				for _, n := range fields["shared_assist_skips"] {
					total += n
				}
				if len(fields) != 4 || fields["routing"]["shared_checks"] != 1 || len(fields["routing"]) != 1 || total != 1 || fields["shared_assist_skips"][reason] != 1 {
					t.Errorf("incorrect skip report %s", data)
				}
				checked = true
			})
			if !checked {
				t.Error("world callback incomplete")
			}
		})
	}
}

func TestScriptHelpPlayerUnavailableRouting(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "help-offline")
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: program.ID, Action: "start"})
	var pause string
	w.Do(func() {
		useTestScriptHelp(w, t.Context())
		w.aiActors.brain = nil
		e := w.players[id]
		w.pausePlayerAssistTaskFor(e, assistReasonNPC, "private")
		pause = e.assistTask.help.pauseID
	})
	client.take()
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause + "-old"})
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
	w.Do(func() {
		if got := w.aiActors.scriptHelp; got != (ScriptHelpStatus{Routing: scriptHelpRouting{PlayerOffers: 1, PlayerAttempts: 1}}) {
			t.Errorf("unexpected offline help %+v", got)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("recovered panic")
	}
	status, _ := find[*proto.AssistHelpStatus](client.take())
	if status == nil || status.State != "unavailable" {
		t.Fatalf("no unavailable response %+v", status)
	}
}

func TestScriptHelpQuestKnowledge(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "jade")
	w.Do(func() {
		e := w.players[id]
		task := &playerAssistTask{reason: assistReasonNPC}
		task.plan.ID = "adult-rite"
		p, _ := playerAssistPlan("quest:adult-rite")
		for _, s := range p.Stage {
			if s.Phase == "submit" {
				ref, ok := learnedActivityForStep(p, activities.Step{Phase: s.Phase, Task: s.Title, Target: s.Target})
				if !ok {
					t.Error("missing submission fixture")
					return
				}
				w.learnedJourneys = map[string]learnedAssistRoute{"only-submit": {Activity: &ref}}
			}
		}
		before := w.assistHelpPlan(e, task)
		if k := before.QuestKnowledge; k == nil || k.Phase != "accept" || k.PastExchange {
			t.Errorf("initial %+v", k)
		}
		e.setEventNow(4)
		collect := w.assistHelpPlan(e, task)
		if k := collect.QuestKnowledge; k == nil || k.Phase != "collect" || k.NeedFree != 15 || before.matches(collect) {
			t.Errorf("collection %+v", k)
		}
		e.inv[data.EquipSlots] = &Item{ID: 2417}
		partial := w.assistHelpPlan(e, task)
		if k := partial.QuestKnowledge; k == nil || k.Phase != "partial" || k.Jade != 1 || len(partial.Options) != 2 || collect.matches(partial) {
			t.Errorf("partial %+v", k)
		}
		e.clearEventNow(4)
		if k := w.questKnowledgeFor(e, "adult-rite"); k == nil || k.Phase != "unconfirmed" || k.PastExchange {
			t.Errorf("one jade without event %+v", k)
		}
		for i := range 15 {
			e.inv[data.EquipSlots+i] = &Item{ID: 2417}
		}
		if k := w.questKnowledgeFor(e, "adult-rite"); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.summary(), "接取记录") {
			t.Errorf("missing event %+v", k)
		}
		e.setEventNow(4)
		submit := w.assistHelpPlan(e, task)
		if k := submit.QuestKnowledge; k == nil || k.Phase != "submit" || !k.PastExchange {
			t.Fatalf("missing learned exchange %+v", k)
		}
		var stats ScriptHelpStats
		q := assistHelpRequest{stats: &stats, plan: submit}
		q.recordRequest()
		delete(w.learnedJourneys, "only-submit")
		current := w.assistHelpPlan(e, task)
		if current.QuestKnowledge == nil || current.QuestKnowledge.PastExchange || !submit.matches(current) {
			t.Fatal("history alone changed the recheck")
		}
		q.recordChoice("check")
		if stats.ExchangeGuide != (scriptHelpUsage{Requested: 1, Check: 1}) {
			t.Fatalf("lost original exchange context %+v", stats)
		}
		e.clearEventNow(4)
		e.setEventDone(4)
		if k := w.questKnowledgeFor(e, "quest:adult-rite"); k == nil || k.Phase != "done" {
			t.Errorf("done %+v", k)
		}
		if w.questKnowledgeFor(e, "other") != nil {
			t.Error("unrelated quest got advice")
		}
	})
}

func TestScriptHelpLongWalk(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "long-walk")
	w.Do(func() {
		e := w.players[id]
		task := &playerAssistTask{reason: assistReasonPath, hasRoute: true}
		task.help.attempts = 1
		task.route.Floor = e.floor
		for x := 10; x < 30; x += 3 {
			for y := 10; y < 130; y += 7 {
				goal := aiWaypoint{x: x, y: y}
				if len(w.aiResidentPath(e, goal)) <= 60 {
					continue
				}
				task.goal = goal
				p := w.assistHelpPlan(e, task)
				if !p.PathReachableNow || len(p.Options) != 3 {
					t.Errorf("no long retry %+v", p)
				}
				task.route.Floor++
				if stale := w.assistHelpPlan(e, task); stale.PathReachableNow || len(stale.Options) != 2 || p.matches(stale) {
					t.Errorf("wrong map %+v", stale)
				}
				return
			}
		}
		t.Error("fixture needs a reachable distant waypoint")
	})
}

func checkWalkDetail(t *testing.T, text string, target activities.Point) {
	t.Helper()
	if !strings.Contains(text, fmt.Sprintf("（%d，%d）", target[0], target[1])) || strings.Contains(text, "入口") || !strings.Contains(text, "已重新找到") {
		t.Errorf("wrong walk receipt %q", text)
	}
}

func checkWalkHistory(t *testing.T, e *entity, target activities.Point) {
	t.Helper()
	for _, h := range e.aiActor.history {
		if h.Kind == "脚本求助回执" {
			checkWalkDetail(t, h.Text, target)
			return
		}
	}
	t.Error("missing resident receipt")
}

func TestScriptHelpWalkReceipt(t *testing.T) {
	w, client, id, program, _ := gapPlayer(t, "walk-receipt")
	w.Do(func() {
		check := func(e *entity, to activities.Point) {
			task := &playerAssistTask{state: "running", hasRoute: true, route: activities.Route{Action: activities.RouteWalk, Floor: e.floor, At: to}, goal: aiWaypoint{x: to[0], y: to[1]}}
			task.plan.ID = "walk-receipt"
			e.assistTask = task
			w.pausePlayerAssistTaskFor(e, assistReasonPath, "blocked")
			q := &assistHelpRequest{plan: w.assistHelpPlan(e, task), deadline: w.now().Add(time.Second)}
			task.help.request = q
			w.settleAssistHelp(e, task, q, "check", false)
			if task.state != "paused" || q.previewID != "" {
				t.Error("diagnosis must not resume or authorize")
			}
		}
		to := program.Contract.Produces.At.Anchor
		check(w.players[id], to)
		var found bool
		for _, m := range client.take() {
			if s, ok := m.(*proto.AssistHelpStatus); ok && s.State == "kept" {
				found = true
				checkWalkDetail(t, s.Detail, to)
			}
		}
		if !found {
			t.Error("missing player receipt")
		}
		_, e, p := sharedAssistResidentFixture(t, w)
		target := p.Contract.Produces.At.Anchor
		check(e, target)
		checkWalkHistory(t, e, target)
		task := e.assistTask
		task.help.attempts = 2
		repeated := w.assistHelpPlan(e, task)
		if !repeated.plainWalk || repeated.PathReachableNow || len(repeated.Options) != 2 || !strings.Contains(repeated.walkCheckDetail(), "尚未确认") {
			t.Errorf("repeat should identify the walk without offering another retry: %+v", repeated)
		}
		changed := repeated
		changed.plainWalk = false
		if repeated.matches(changed) {
			t.Error("accepted a stale walk classification")
		}
	})
}

func TestScriptHelpGuideOutcomes(t *testing.T) {
	for _, action := range []string{"fill", "retry", "unoffered"} {
		t.Run(action, func(t *testing.T) {
			w, cl, id, _, now := gapPlayer(t, "guide-outcomes")
			var model scriptHelpModel
			var cmd proto.AssistHelp
			plan, _ := playerAssistPlan(playerQuestPrefix + "ruri-cave")
			task := &playerAssistTask{plan: plan, caveCampaign: true, confirmCaveFeather: true, state: "running"}
			w.Do(func() {
				model = useTestScriptHelp(w, t.Context())
				e := w.players[id]
				e.char.Level = 100
				e.setEventDone(4)
				e.setEventDone(42)
				e.assistTask = task
				w.stepPlayerNativeActivity(e, task, w.playerCaveCampaignStep(e, plan))
				cmd.PauseID = task.help.pauseID
				if action == "retry" {
					e.inv[data.EquipSlots] = w.newItem(w.game.Items[13046])
				}
			})
			w.AssistHelp(id, cmd)
			facts := nextScriptHelpFacts(t, model)
			if facts.QuestKnowledge == nil || facts.QuestKnowledge.Caves == nil ||
				facts.Checkpoint.TargetFloor != 3400 || slices.Contains(facts.Options, "retry") != (action == "retry") ||
				slices.Contains(facts.Options, "fill") != (action != "retry") {
				t.Fatalf("missing guide or offered action: %+v", facts)
			}
			if action == "unoffered" {
				cl.take()
				model.reply <- `{"goal":"retry"}`
				waitActorCondition(t, w, func() bool { return task.help.request == nil })
				w.Do(func() {
					status, ok := find[*proto.AssistHelpStatus](cl.take())
					got := w.aiActors.scriptHelp.Player.Guide.scriptHelpUsage
					if !ok || status.State != "unavailable" || got != (scriptHelpUsage{Requested: 1, FillOffered: 1}) ||
						task.state != "paused" || w.players[id].char.Gold != 100000 {
						t.Errorf("unoffered retry %+v, status %+v", got, status)
					}
				})
				return
			}
			model.reply <- fmt.Sprintf(`{"goal":"%s"}`, action)
			waitActorCondition(t, w, func() bool {
				q := task.help.request
				if q == nil || q.previewID == "" {
					return false
				}
				cmd.PreviewID = q.previewID
				return true
			})
			want := scriptHelpUsage{Requested: 1, RetryOffered: 1, ModelRetry: 1, Retry: 1}
			if action == "fill" {
				want = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}
			}
			w.Do(func() {
				if got := w.aiActors.scriptHelp.Player.Guide.scriptHelpUsage; got != want || w.players[id].char.Gold != 100000 {
					t.Fatalf("preview %+v", got)
				}
			})
			w.AssistHelp(id, cmd)
			w.Do(func() {
				e := w.players[id]
				for range 600 {
					if e.assistTask == task {
						break
					}
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					w.tickPlayerAssistTasks()
				}
				want.Executed = 1
				cost := 0
				if action == "fill" {
					want.FillExecuted, cost = 1, 7500
				} else {
					want.RetryExecuted = 1
				}
				g := &w.aiActors.scriptHelp.Player.Guide.scriptHelpUsage
				if *g != want || e.assistTask != task || task.state != "running" || e.floor != facts.Map ||
					e.char.Gold != 100000-cost || w.countItem(e, 13046) != 1 {
					t.Fatalf("before departure %+v gold=%d floor=%d", *g, e.char.Gold, e.floor)
				}
				w.stepPlayerNativeActivity(e, task, w.playerCaveCampaignStep(e, plan))
				want.Advanced = 1
				want.RetryAdvanced, want.FillAdvanced = want.RetryExecuted, want.FillExecuted
				if *g != want || e.floor != 3400 || w.countItem(e, 13046) != 0 || e.char.Gold != 100000-cost || task.help.progress != nil {
					t.Fatalf("after departure %+v gold=%d floor=%d", *g, e.char.Gold, e.floor)
				}
			})
		})
	}
}

func TestScriptHelpRuriSupplyReceipt(t *testing.T) {
	w, cl, id, _, _ := gapPlayer(t, "ruri-help")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 100
		e.setEventDone(4)
		e.setEventDone(42)
		for i := data.EquipSlots + 1; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[1568])
		}
		plan, _ := playerAssistPlan(playerQuestPrefix + "ruri-cave")
		task := &playerAssistTask{plan: plan, caveCampaign: true, state: "running"}
		e.assistTask = task
		step := w.playerCaveCampaignStep(e, plan)
		w.stepPlayerNativeActivity(e, task, step)
		if task.gap == nil {
			t.Error("no gap")
			return
		}
		for _, choice := range []string{"check", "fill", "ready"} {
			if choice == "ready" {
				e.inv[data.EquipSlots] = w.newItem(w.game.Items[13046])
			}
			cl.take()
			q := &assistHelpRequest{plan: w.assistHelpPlan(e, task), deadline: w.now().Add(time.Second)}
			q.stats = &ScriptHelpStats{}
			q.recordRequest()
			task.help.request = q
			if choice == "fill" {
				w.settleAssistHelp(e, task, q, "fill", false)
			} else {
				w.settleAssistHelp(e, task, q, "check", false)
			}
			want := scriptHelpUsage{Requested: 1, Check: 1}
			if choice == "fill" {
				want = scriptHelpUsage{Requested: 1, Fill: 1}
			} else if choice == "ready" {
				want.RetryOffered = 1
			}
			if q.stats.Guide.scriptHelpUsage != want {
				t.Errorf("%s before confirmation: %+v", choice, q.stats.Guide)
			}
			s, ok := find[*proto.AssistHelpStatus](cl.take())
			if !ok || task.state != "paused" || e.char.Gold != 100000 || (q.previewID != "") != (choice == "fill") {
				t.Errorf("%s changed task or authorization %+v", choice, s)
				continue
			}
			if choice == "ready" {
				if !strings.Contains(s.Detail, "已备齐") || strings.Contains(s.Detail, "购买") {
					t.Errorf("stale advice %q", s.Detail)
				}
			} else {
				for _, part := range []string{"奇喀喀", "还缺 1", "巫女", "7500", "预留 2 格"} {
					if !strings.Contains(s.Detail, part) {
						t.Errorf("%s missing %s in %q", choice, part, s.Detail)
						break
					}
				}
			}
		}
	})
}

func TestScriptHelpPlayerGuideReplies(t *testing.T) {
	for _, tc := range []struct {
		choice, state string
		want          scriptHelpUsage
	}{
		{"keep", "kept", scriptHelpUsage{Requested: 1, ModelKeep: 1, Keep: 1}},
		{"check", "kept", scriptHelpUsage{Requested: 1, ModelCheck: 1, Check: 1}},
		{"keep", "stale", scriptHelpUsage{Requested: 1, ModelKeep: 1}},
		{"check", "stale", scriptHelpUsage{Requested: 1, ModelCheck: 1}},
		{"retry", "unavailable", scriptHelpUsage{Requested: 1}},
	} {
		t.Run(tc.choice+"-"+tc.state, func(t *testing.T) {
			w, client, id, _, _ := gapPlayer(t, "guide-reply")
			var model scriptHelpModel
			var cmd proto.AssistHelp
			task := &playerAssistTask{state: "running"}
			task.plan.ID = "adult-rite"
			w.Do(func() {
				model = useTestScriptHelp(w, t.Context())
				e := w.players[id]
				e.assistTask = task
				w.pausePlayerAssistTaskFor(e, assistReasonAction, "private")
				cmd.PauseID = task.help.pauseID
			})
			w.AssistHelp(id, cmd)
			facts := nextScriptHelpFacts(t, model)
			if facts.QuestKnowledge == nil || facts.Checkpoint.Script != task.plan.ID ||
				facts.Failure != assistReasonAction || !slices.Equal(facts.Options, []string{"keep", "check"}) {
				t.Fatal("missing player guide or unexpected actions")
			}
			if pending, ok := find[*proto.AssistHelpStatus](client.take()); !ok || pending.State != "pending" || pending.PauseID != cmd.PauseID {
				t.Fatal("missing pending diagnosis for this pause")
			}
			if tc.state == "stale" {
				// Change the guide phase while the model still holds the original request.
				w.Do(func() { w.players[id].setEventNow(4) })
			}
			model.reply <- `{"goal":"` + tc.choice + `"}`
			waitActorCondition(t, w, func() bool { return task.help.request == nil })
			w.Do(func() {
				e := w.players[id]
				got, ok := find[*proto.AssistHelpStatus](client.take())
				if !ok || got.PauseID != cmd.PauseID || got.State != tc.state || got.PreviewID != "" {
					t.Fatalf("unexpected player reply: %+v", got)
				}
				if tc.choice == "check" && tc.state == "kept" && got.Detail != facts.QuestKnowledge.summary() {
					t.Error("check did not return the requested guide")
				}
				want := ScriptHelpStats{Requested: 1, Valid: tc.want.Keep + tc.want.Check, Guide: scriptGuideUsage{scriptHelpUsage: tc.want}}
				if s := w.aiActors.scriptHelp; s.Player != want || s.Resident != (ScriptHelpStats{}) {
					t.Errorf("unexpected diagnosis counters: player=%+v resident=%+v", s.Player, s.Resident)
				}
				if e.assistTask != task || task.state != "paused" || w.assistHelpCheckpoint(e, task) != facts.Checkpoint || e.char.Gold != 100000 {
					t.Error("diagnosis changed the paused task or balance")
				}
			})
		})
	}
}

func TestScriptHelpCheckStage(t *testing.T) {
	w, cl, id, program, _ := gapPlayer(t, "guide-check")
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 90
		e.inv = &inventory{}
		check := func(task *playerAssistTask, change func(), state string, want ...string) {
			e.assistTask = task
			task.state = "paused"
			q := &assistHelpRequest{plan: w.assistHelpPlan(e, task), deadline: w.now().Add(time.Second)}
			task.help.request = q
			if change != nil {
				change()
			}
			w.settleAssistHelp(e, task, q, "check", false)
			for _, m := range cl.take() {
				msg, ok := m.(*proto.AssistHelpStatus)
				if !ok {
					continue
				}
				if msg.State != state || msg.PreviewID != "" || task.state != "paused" || task.help.request != nil {
					t.Errorf("unexpected check result %+v", msg)
				}
				for _, s := range want {
					if !strings.Contains(msg.Detail, s) {
						t.Errorf("missing %s in %s", s, msg.Detail)
					}
				}
				return
			}
			t.Error("missing check receipt")
		}
		task := &playerAssistTask{reason: assistReasonAction}
		check(task, nil, "kept", "保留当前暂停")
		task.plan.ID = "adult-rite"
		e.inv[data.EquipSlots] = &Item{ID: 2417}
		check(task, nil, "kept", "接取记录", "保留仪玉")
		e.inv[data.EquipSlots] = nil
		e.setEventDone(4)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		walk := &playerAssistTask{reason: assistReasonPath, hasRoute: true, caveCampaign: true}
		to := program.Contract.Produces.At.Anchor
		walk.route = activities.Route{Floor: e.floor, Action: activities.RouteWalk, At: to}
		walk.goal = aiWaypoint{x: to[0], y: to[1]}
		walk.help.checkpoint = w.assistHelpCheckpoint(e, walk)
		walk.help.attempts = 2
		check(walk, nil, "kept", "5000", "单人或集体", fmt.Sprintf("（%d，%d）", to[0], to[1]))
		check(walk, func() { e.setEventDone(caveCampaignPlans[3].Event) }, "stale", "重新诊断")
	})
}

// Exhaust both eligible pools and let one slot reopen at wake.
func fillHelpBudget(b *AIActorBrain, now, wake time.Time, pool aiModelPool) {
	for i := range b.planningCalls {
		b.planningCalls[i] = now
	}
	for i := range b.stallCalls {
		b.stallCalls[i] = now
	}
	b.modelRing(pool)[0] = wake.Add(-aiModelWindow)
}

func TestScriptHelpBudgetWake(t *testing.T) {
	for _, tc := range []string{"stall", "shared", "personal", "lost", "ledger", "resume"} {
		t.Run(tc, func(t *testing.T) {
			w, _, _ := setup(t)
			var m scriptHelpModel
			sent := tc == "stall" || tc == "shared" || tc == "personal"
			w.Do(func() {
				p, e, program := sharedAssistResidentFixture(t, w)
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				w.EnableResidentLedgerModel()
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				clock := w.now
				defer func() { w.now = clock }()
				now := clock()
				w.now = func() time.Time { return now }
				if !w.startResidentSharedAssist(e, program.ID, program.Title) {
					t.Error("start")
					return
				}
				task := e.assistTask
				w.pausePlayerAssistTaskFor(e, assistReasonPath, "private")
				b := w.aiActors.brain
				pool := aiModelPoolStall
				if tc == "shared" {
					pool = aiModelPoolShared
				}
				delay := 10 * time.Second
				fillHelpBudget(b, now, now.Add(delay), pool)
				if tc == "personal" {
					delay = 20 * time.Second
					for i := range p.modelCalls {
						p.modelCalls[i] = now.Add(-aiModelWindow + delay)
					}
				}
				before := p.modelCalls
				if !w.stepResidentSharedAssist(e) || !task.help.budgetAt.Equal(now.Add(delay)) {
					t.Error("did not wait for correct pool")
					return
				}
				now = now.Add(delay - time.Second)
				if !w.stepResidentSharedAssist(e) || task.help.request != nil || task.help.calls != 0 || p.modelCalls != before || len(b.decisions) != 0 {
					t.Error("early call or reservation")
					return
				}
				now = now.Add(time.Second)
				switch tc {
				case "lost":
					b.stallCalls[0] = now.Add(-aiModelWindow + time.Second)
				case "ledger":
					p.resident.workLedger = nil
				case "resume":
					w.resumePlayerAssistTask(e, task, "ready")
					if !task.help.budgetAt.IsZero() || task.help.request != nil {
						t.Error("stale wait")
					}
					return
				}
				if w.stepResidentSharedAssist(e) != sent {
					t.Error("unexpected handback")
				}
				status := w.aiActors.scriptHelp
				if status.Routing.SharedChecks != 1 || status.Routing.SharedBudgetWaits != 1 || status.Routing.SharedBudgetSent != status.Resident.Requested || status.Resident.Requested > 1 || (status.Resident.Requested == 1) != sent {
					t.Errorf("counts %+v", status)
				}
				if !sent && (e.assistTask != nil || p.modelCalls != before || status.SharedSkips.SharedBudget+status.SharedSkips.Ledger != 1) {
					t.Error("stale wait consumed capacity or kept task")
				}
			})
			if sent {
				nextScriptHelpFacts(t, m)
				m.reply <- "keep"
			}
		})
	}
}

func TestScriptHelpPlayerForumIndependentUse(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, client, id, _, _ := gapPlayer(t, "peer-feather")
	var task *playerAssistTask
	var post *ResidentBBSPost
	var pause string
	var model scriptHelpModel
	w.Do(func() {
		author, clock, source := ledgerResident(t, w, "on")
		lesson := publishLedgerFlightUsing(t, w, author, clock, source, "feather:5000")
		e := w.players[id]
		post = seedForumFare(w, e, lesson)
		post.ID = 1
		post.Experience.MinCost = post.Experience.MaxCost
		post.Experience.Reliable = true
		post.Succeeded = 2
		witnesses := map[string]string{"private-a": ResidentBBSResultGood, "private-b": ResidentBBSResultGood}
		w.aiActors.bbs.experienceWitnesses = map[int]map[string]string{1: witnesses}
		model = useTestScriptHelp(w, t.Context())
		task = &playerAssistTask{state: "running", confirmTravelTicket: true, goldRemaining: 10000}
		task.plan.ID = "test-player-flight"
		e.assistTask = task
		w.stepPlayerNativeActivity(e, task, activities.Step{Task: "flight", Target: activities.Route{Action: "feather", Floor: fishingVillage, To: 5000}})
		pause = task.help.pauseID
		plan := w.assistHelpPlan(e, task)
		if plan.ForumFeatherUse != forumFeatherUseNote || strings.Contains(task.detail, forumFeatherUseNote) || plan.FillGold != lesson.spec.Price {
			t.Fatalf("expected only live help to include consumption: %+v", plan)
		}
		check := func(reason string) {
			fresh := w.assistHelpPlan(e, task)
			if fresh.ForumFeatherUse != "" || fresh.matches(plan) || fresh.FillGold != plan.FillGold || strings.Join(fresh.Options, ",") != strings.Join(plan.Options, ",") {
				t.Errorf("bad evidence filter: %s", reason)
			}
		}
		delete(witnesses, "private-b")
		check("lost witness")
		witnesses["private-b"] = ResidentBBSResultGood
		post.Experience.Reliable = false
		check("reload")
		post.Experience.Reliable = true
		post.Experience.Key.LevelBand++
		check("level")
		post.Experience.Key.LevelBand--
		post.Experience.Key.Step++
		check("different step")
		post.Experience.Key.Step--
		old := post.Created
		post.Created = w.now().Add(-residentBBSFresh).Unix()
		check("expired")
		post.Created = old
		alt := *post
		alt.ID = 2
		x := *post.Experience
		alt.Experience = &x
		posts := w.aiActors.bbs.posts
		for _, order := range [][]*ResidentBBSPost{{post, &alt}, {&alt, post}} {
			w.aiActors.bbs.posts = order
			x.MinCost--
			check("different price")
			x.MinCost++
			alt.Failed = 1
			check("disputed")
			alt.Failed = 0
		}
		w.aiActors.bbs.posts = posts
	})
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause})
	facts := nextScriptHelpFacts(t, model)
	encoded, err := json.Marshal(facts)
	if err != nil || facts.ForumFeatherUse != forumFeatherUseNote || strings.Contains(string(encoded), "private-") {
		t.Fatal("missing or private evidence")
	}
	model.reply <- `{"goal":"fill"}`
	waitActorCondition(t, w, func() bool { return task.help.request != nil && task.help.request.choice == "fill" })
	preview := ""
	for _, msg := range client.take() {
		if status, ok := msg.(*proto.AssistHelpStatus); ok && status.State == "preview" && status.PauseID == pause {
			if strings.Count(status.Detail, forumFeatherUseNote) != 1 || strings.Contains(status.Detail, "private-") || !strings.Contains(status.Detail, fmt.Sprintf("最多支付 %d 石币", facts.FillGold)) {
				t.Fatal("incomplete preview")
			}
			preview = status.PreviewID
		}
	}
	if preview == "" {
		t.Fatal("no preview")
	}
	checkPreview := func() {
		stats := w.aiActors.scriptHelp
		if stats.Player.ForumFeatherUse != (scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}) ||
			stats.Player.ForumFareWarning != (scriptHelpUsage{}) || stats.Resident.ForumFeatherUse != (scriptHelpUsage{}) {
			t.Errorf("unexpected preview counters: %+v", stats)
		}
	}
	w.Do(func() {
		checkPreview()
		post.Failed = 2
		post.Experience.Reliable = false
	})
	w.AssistHelp(id, proto.AssistHelp{PauseID: pause, PreviewID: preview})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != task || task.state != "paused" || task.help.request != nil || e.char.Gold != 100000 || w.assistHelpPlan(e, task).ForumFeatherUse != "" || w.aiActors.scriptHelp.Player.Executed != 0 {
			t.Fatal("withdrawn report authorized payment")
		}
		checkPreview()
	})
}

func TestScriptHelpForumFareStagesJSON(t *testing.T) {
	var stats ScriptHelpStats
	q := assistHelpRequest{stats: &stats}
	q.plan.ForumFareWarning = "warning"
	for _, choice := range []string{"keep", "check", "retry", "fill"} {
		q.plan.Options = []string{choice}
		q.recordRequest()
		q.recordModelReply(choice)
		q.recordChoice(choice)
	}
	q.recordExecution()
	q.recordAdvance()
	q.plan.ForumFareWarning = ""
	q.plan.ForumFeatherUse = forumFeatherUseNote
	q.fills = &sharedFillCounts{}
	q.recordRequest()
	q.recordModelFill()
	q.recordChoice("fill")
	q.recordExecution()
	q.recordAdvance()
	stats.Guide.Requested = 2
	stats.Guide.ExchangeRequested = 1
	raw, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Peer    map[string]uint64 `json:"forum_feather_use"`
		Warning map[string]uint64 `json:"forum_fare_warning"`
		Guide   map[string]uint64 `json:"guide"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if g := got.Guide; g["requested"] != 2 || g["exchange_requested"] != 1 || g["executed"] != 0 {
		t.Fatalf("guide changed: %s", raw)
	}
	if p := got.Peer; len(p) != 14 || p["model_keep"] != 0 || p["model_check"] != 0 || p["retry_offered"] != 0 || p["model_retry"] != 0 || p["fill_executed"] != 1 || p["fill_advanced"] != 1 || p["fill_offered"] != 1 || p["model_fill"] != 1 || p["requested"] != 1 || p["fill"] != 1 || p["executed"] != 1 || p["advanced"] != 1 {
		t.Fatalf("unexpected peer counters: %s", raw)
	}
	f := got.Warning
	if f["requested"] != 4 || len(f) != 17 || f["retry_offered"] != 1 || f["model_retry"] != 1 || f["retry_executed"] != 1 || f["retry_advanced"] != 1 || f["model_fill"] != 0 || f["fill_offered"] != 0 {
		t.Fatalf("unexpected warning counters: %s", raw)
	}
	for _, key := range []string{"model_keep", "model_check", "keep", "check", "retry", "fill", "executed", "advanced"} {
		if f[key] != 1 {
			t.Fatalf("wrong %s: %s", key, raw)
		}
	}
}

func TestScriptHelpFeatherProofStagesJSON(t *testing.T) {
	var stats ScriptHelpStats
	q := assistHelpRequest{stats: &stats}
	q.plan.PriorFeatherFlight = "历史记录"
	for _, choice := range []string{"keep", "check", "retry", "fill"} {
		q.plan.Options = []string{choice}
		q.recordRequest()
		q.recordModelReply(choice)
		q.recordChoice(choice)
	}
	q.recordExecution()
	q.recordAdvance()
	q.plan.PriorFeatherFlight = ""
	q.recordRequest()
	q.recordChoice("fill")
	q.recordExecution()
	q.recordAdvance()
	raw, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Requested uint64            `json:"with_feather_proof"`
		Advanced  uint64            `json:"advanced_with_feather_proof"`
		Proof     map[string]uint64 `json:"feather_proof"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if got.Requested != 4 || got.Advanced != 1 || got.Proof["requested"] != got.Requested || got.Proof["retry_offered"] != 1 || got.Proof["model_retry"] != 1 {
		t.Fatalf("unexpected proof totals: %s", raw)
	}
	for _, key := range []string{"model_keep", "model_check", "keep", "check", "retry", "fill", "executed", "advanced"} {
		if got.Proof[key] != 1 {
			t.Fatalf("wrong %s: %s", key, raw)
		}
	}
}

func TestScriptHelpExchangeGuideStages(t *testing.T) {
	var stats ScriptHelpStatus
	for _, side := range []*ScriptHelpStats{&stats.Player, &stats.Resident} {
		for _, choice := range []string{"keep", "check", "retry", "fill"} {
			q := &assistHelpRequest{stats: side}
			q.plan.QuestKnowledge = &questKnowledge{PastExchange: true}
			q.plan.Options = []string{"keep", "check", "retry"}
			if choice != "retry" {
				q.plan.Options[2] = "fill"
				q.fills = &sharedFillCounts{}
			}
			q.recordRequest()
			q.recordModelReply(choice)
			q.recordChoice(choice)
			if choice == "retry" || (choice == "fill" && side == &stats.Resident) {
				q.recordExecution()
			}
			if choice == "retry" {
				s := assistHelpState{progress: q}
				s.advance()
				s.advance()
			}
		}
		// A stale request has no validated choice. A plain guide can still advance.
		q := &assistHelpRequest{stats: side}
		q.plan.QuestKnowledge = &questKnowledge{PastExchange: true}
		q.fills = &sharedFillCounts{}
		q.recordRequest()
		q.recordModelFill()
		plain := &assistHelpRequest{stats: side}
		plain.plan.QuestKnowledge = &questKnowledge{}
		plain.plan.Options = []string{"retry"}
		plain.recordRequest()
		plain.recordModelRetry()
		plain.recordChoice("retry")
		plain.recordExecution()
		plain.recordAdvance()

		want := scriptHelpUsage{Requested: 5, ModelKeep: 1, ModelCheck: 1, RetryOffered: 1, ModelRetry: 1, FillOffered: 4, ModelFill: 2, Keep: 1, Check: 1, Retry: 1, Fill: 1, Executed: 1, Advanced: 1, RetryExecuted: 1, RetryAdvanced: 1}
		if side == &stats.Resident {
			want.Executed++ // Player fill stopped at preview.
			want.FillExecuted++
		}
		if side.ExchangeGuide != want || side.Guide.ExchangeRequested != want.Requested || side.Guide.ExchangeAdvanced != want.Advanced ||
			side.Guide.RetryOffered != 2 || side.Guide.ModelRetry != 2 || side.Guide.RetryExecuted != 2 || side.Guide.RetryAdvanced != 2 || side.Guide.FillExecuted != want.FillExecuted || side.Guide.FillAdvanced != 0 ||
			side.Guide.Requested != 6 || side.Guide.FillOffered != 4 || side.Guide.ModelFill != 2 || side.Guide.Executed != want.Executed+1 || side.Guide.Advanced != 2 {
			t.Fatalf("unexpected exchange stages: %+v", side)
		}
		raw, err := json.Marshal(side)
		if err != nil {
			t.Fatal(err)
		}
		var got struct {
			Guide    map[string]uint64 `json:"guide"`
			Exchange scriptHelpUsage   `json:"exchange_guide"`
		}
		if err := json.Unmarshal(raw, &got); err != nil || got.Exchange != want || got.Guide["exchange_requested"] != 5 || got.Guide["exchange_advanced"] != 1 {
			t.Fatalf("exchange JSON: %s (%v)", raw, err)
		}
	}
}
