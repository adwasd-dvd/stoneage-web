package world

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Exercise a native flight on the same resident hold before and after the
// supply detour. Resuming alone cannot prove that the flight happened.
func TestScriptHelpResidentMissingFeatherFlight(t *testing.T) {
	for _, mode := range []string{"ok", "peer", "peer-withdrawn", "proof", "fare-expired", "proof-revised", "mixed", "mixed-revised", "mixed-after-revision", "price-conflict", "unverified", "blocked", "expired", "ledger-replaced", "model-off", "off-before-reply",
		"guide", "guide-check", "guide-removed"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
			withGuide := strings.HasPrefix(mode, "guide") || mode == "model-off"
			var published *experienceScript
			w, client, id, program, now := gapPlayer(t, "resident-help-flight")
			<-w.Leave(id, client)
			mixed := mode == "mixed" || mode == "mixed-revised" || mode == "mixed-after-revision"
			peer := mode == "peer" || mode == "peer-withdrawn"
			withFare := mode == "proof" || mode == "fare-expired"
			withProof := peer || withFare || mode == "proof-revised" || mode == "mixed" || mode == "mixed-revised"
			withHistory := withProof || mixed || mode == "price-conflict" || mode == "unverified"
			var source *activities.Script
			var price int
			var m scriptHelpModel
			var e *entity
			var task *playerAssistTask
			const startingGold = 100000
			step := activities.Step{Task: "flight", Target: activities.Route{Action: "feather", Floor: fishingVillage, To: 3000}}
			item := activities.ContractItem{Name: "feather:3000", Count: 1}
			w.Do(func() {
				residents := 1
				if withHistory {
					residents++
					w.UseAIDialogue(t.Context())
				}
				if err := w.LoadAIActors(t.Context(), 1, residents); err != nil {
					t.Error(err)
					return
				}
				p := w.aiActors.profiles[aiCompanionProfiles+residents-1]
				if withHistory {
					// Publishing steps the whole roster. Keep the recipient offline
					// until the author has finished the source script.
					p.suspended = true
					w.RecordAIHistory = true
					w.Rules.EncounterRate = 12
					w.EnableAIResidentExpeditions()
					w.aiActors.workLedger = residentLedgerOn
					w.aiActors.nextTick = now.Add(24 * time.Hour)
					author := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 91, 90)
					author.char.Level, author.char.HP = 50, -1
					source = &activities.Script{ID: "ledger-test", Title: "测试练级", Category: "练级"}
					w.aiActors.scripts = map[string]*activities.Script{source.ID: source}
					lesson := publishLedgerFlight(t, w, author, now, source)
					p.suspended = false
					published = lesson
					price = lesson.spec.Price
					switch mode {
					case "mixed", "mixed-revised", "mixed-after-revision":
						addAlternativeFeatherRecords(w, lesson)
						if mode == "mixed-after-revision" {
							source.Code = append(source.Code, []string{"end"})
						}
					case "price-conflict":
						lesson.spec.Price++
					case "unverified":
						lesson.verified = w.now().Add(-experienceScriptLifetime)
					}
					// Restore the requesting resident's controllable clock.
					*now = w.now()
					w.now = func() time.Time { return *now }
				}
				w.aiActors.nextTick = now.Add(time.Hour)
				w.RecordAIHistory = true
				p.resident.circuit, p.resident.doorOffset = w.fishingResidentCircuit(), 0
				e = w.placeAIActor(p, program.Floor, program.Anchor[0], program.Anchor[1])
				if e == nil {
					t.Error("recipient was already online before the flight")
					return
				}
				prepareSharedAssistResident(w, e)
				e.char.Gold = startingGold
				if withFare || peer {
					post := seedForumFare(w, e, published)
					if peer {
						post.ID = 1
						post.Experience.MinCost = post.Experience.MaxCost
						post.Experience.Reliable = true
						post.Succeeded = 2
						w.aiActors.bbs.experienceWitnesses = map[int]map[string]string{1: {"a": ResidentBBSResultGood, "b": ResidentBBSResultGood}}
					}
					if mode == "fare-expired" {
						post.Created = now.Add(time.Second - residentBBSFresh).Unix()
					}
				}
				w.aiActors.workLedger = residentLedgerOn
				w.aiActors.adaptiveTraining = true
				if mode != "model-off" {
					w.EnableResidentLedgerModel()
				}
				p.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				m = useTestScriptHelp(w, t.Context())
				if withGuide {
					loadTravelNotes(t, w.aiActors.brain, false)
				}
				task = &playerAssistTask{state: "running", goldRemaining: 10000, confirmTravelTicket: true}
				task.plan.ID = "test-feather-flight"
				e.assistTask = task
				p.resident.sharedAssist = &residentSharedAssist{entity: e, task: task, id: task.plan.ID, startedAt: *now}
				w.stepPlayerNativeActivity(e, task, step)
				if task.reason != assistReasonMissingItem || task.gap == nil {
					t.Errorf("no native missing feather pause: %+v", task.result())
					return
				}
				held := w.stepResidentSharedAssist(e)
				if mode == "model-off" {
					if held || task.help.calls != 0 || w.aiActors.scriptHelp.Resident.TravelReference != (scriptHelpUsage{}) {
						t.Errorf("planner model OFF but held=%t calls=%d", held, task.help.calls)
					}
					return
				}
				if !held {
					t.Error("diagnosis not requested")
				}
			})
			if t.Failed() || mode == "model-off" {
				return
			}
			facts := nextScriptHelpFacts(t, m)
			if facts.Reference == nil || (len(facts.Reference.Sections) > 0) != withGuide {
				t.Fatalf("unexpected travel reference %+v", facts.Reference)
			}
			if withGuide && facts.Reference.Sections[0].Text != travelBudgetNote {
				t.Fatal("missing purchase guidance in request")
			}
			if (facts.ForumFeatherUse != "") != peer || (facts.ForumFareWarning != "") != withFare {
				t.Fatal("wrong forum evidence")
			}
			if q := facts.TravelQuote; q == nil || q.Source != "current-quote" || q.Destination != 3000 || q.ItemID <= 0 || q.UnitGold != facts.FillGold || q.ShopFloor != fishingVillage {
				t.Fatalf("travel facts %+v", q)
			}
			if (facts.FeatherPriceConflict != "") != (mixed || mode == "price-conflict") ||
				(facts.FeatherNeedsRecheck != "") != (mixed || mode == "unverified") {
				t.Fatalf("misclassified history %+v", facts)
			}
			if withHistory && (facts.FillGold != price || !slices.Equal(facts.Options, []string{"keep", "check", "fill"})) {
				t.Fatalf("history changed current quote or options %+v", facts)
			}
			if withProof {
				if !strings.Contains(facts.PriorFeatherFlight, "历史记录") {
					t.Fatalf("missing matching purchase in model input %+v", facts)
				}
			} else if facts.PriorFeatherFlight != "" {
				t.Fatal("unexpected evidence without a verified matching price")
			}
			if facts.FillGold <= 0 || !slices.Contains(facts.Options, "fill") || facts.Checkpoint.TargetFloor != 3000 || facts.Have != 0 || facts.Need != 1 {
				t.Fatalf("bad facts %+v", facts)
			}
			w.Do(func() {
				q := task.help.request
				if q.ledger != e.aiActor.resident.workLedger || !w.now().Before(q.deadline) {
					t.Error("invalid request")
				}
				switch mode {
				case "proof-revised", "mixed-revised":
					source.Code = append(source.Code, []string{"end"})
					fresh := w.assistHelpPlan(e, task)
					if mixed && (fresh.FeatherPriceConflict != facts.FeatherPriceConflict || fresh.FeatherNeedsRecheck != facts.FeatherNeedsRecheck) {
						t.Error("revision removed independent history")
					}
					if fresh.PriorFeatherFlight != "" || !slices.Equal(fresh.Options, facts.Options) || fresh.FillGold != price {
						t.Error("revision should invalidate only the evidence")
					}
				case "fare-expired":
					*now = now.Add(time.Second)
					fresh := w.assistHelpPlan(e, task)
					if !now.Before(q.deadline) || fresh.ForumFareWarning != "" {
						t.Error("only the forum report should have expired")
					}
					fresh.ForumFareWarning = facts.ForumFareWarning
					if !q.plan.matches(fresh) {
						t.Error("unrelated flight conditions changed")
					}
				case "guide-removed":
					w.aiActors.brain.travelGuideIndex = travelGuideIndex{}
					fresh := w.assistHelpPlan(e, task)
					if fresh.Reference == nil || len(fresh.Reference.Sections) != 0 {
						t.Error("expected empty lookup after removal")
					}
					fresh.Reference = q.plan.Reference
					if !q.plan.matches(fresh) {
						t.Error("other flight conditions changed")
					}
				case "expired":
					*now = now.Add(assistHelpDeadline)
				case "ledger-replaced":
					e.aiActor.resident.workLedger = &residentWorkLedger{Life: e.char.ID}
				case "off-before-reply":
					w.aiActors.ledgerPlanner = false
				}
			})
			if mode == "guide-check" {
				m.reply <- `{"goal":"check"}`
			} else {
				m.reply <- `{"goal":"fill"}`
			}
			waitActorCondition(t, w, func() bool { return !e.aiActor.planning })
			w.Do(func() {
				fill := e.assistTask
				switch mode {
				case "guide-check", "guide-removed", "fare-expired", "expired", "ledger-replaced", "off-before-reply", "proof-revised", "mixed-revised":
					if fill != task || e.char.Gold != startingGold || w.stepResidentSharedAssist(e) || e.assistTask != nil {
						t.Errorf("%s allowed fill or retained hold; fill started=%t", mode, fill != task)
					}
					want := ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Handback: 1}
					if mode == "fare-expired" || mode == "proof-revised" || mode == "mixed-revised" {
						want = ScriptHelpStats{Requested: 1, WithFeatherProof: 1, Handback: 1}
						want.FeatherProof = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1}
					}
					if mode == "mixed-revised" {
						want.FeatherPriceConflict = want.FeatherProof
						want.FeatherNeedsRecheck = want.FeatherProof
					}
					if withFare {
						want.ForumFareWarning = scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1}
					}
					if mode == "guide-check" {
						want = ScriptHelpStats{Requested: 1, Valid: 1, Handback: 1,
							TravelReference: scriptHelpUsage{Requested: 1, FillOffered: 1, ModelCheck: 1, Check: 1}}
					}
					if mode == "guide-removed" {
						want = ScriptHelpStats{Requested: 1, Handback: 1,
							TravelReference: scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1}}
					}
					if mode == "expired" {
						want = ScriptHelpStats{Requested: 1, Timeout: 1, Handback: 1}
					}
					if got := w.aiActors.scriptHelp.Resident; got != want {
						t.Errorf("got %+v want %+v", got, want)
					}
					return
				}
				if fill == nil || fill.after == nil || fill.after.resume != task {
					t.Error("no dispatch")
					return
				}
				var receipt bool
				for _, h := range e.aiActor.history {
					if h.Kind == "脚本求助回执" && strings.Contains(h.Text, "已安排补给") && !strings.Contains(h.Text, "确认") {
						receipt = true
					}
				}
				if !receipt {
					t.Error("missing dispatch receipt")
				}
				if withGuide && w.aiActors.scriptHelp.Resident.TravelReference != (scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}) {
					t.Error("dispatch should not count as settlement")
				}
				if mode == "peer-withdrawn" {
					delete(w.aiActors.bbs.experienceWitnesses[1], "b")
				}
				for range 180 {
					if e.assistTask == task {
						break
					}
					*now = now.Add(time.Second)
					e.stepTokens = StepBurst
					if !w.stepResidentSharedAssist(e) {
						t.Error("unexpected handback during fill")
						return
					}
					w.tickPlayerAssistTasks()
				}
				if mode == "peer-withdrawn" {
					if e.assistTask != task || task.state != "paused" || e.char.Gold != startingGold || w.contractItemCount(e, item) != 0 || w.aiActors.scriptHelp.Resident.Executed != 0 {
						t.Error("withdrawn evidence did not stop checkout")
					}
					if got := w.aiActors.scriptHelp.Resident.ForumFeatherUse; got != (scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1}) {
						t.Errorf("withdrawn evidence credited: %+v", got)
					}
					return
				}
				if e.assistTask != task || task.state != "running" || e.char.Gold != startingGold-facts.FillGold || w.contractItemCount(e, item) != 1 || e.floor != fishingVillage || e.x != program.Anchor[0] || e.y != program.Anchor[1] {
					t.Errorf("did not return to native checkpoint: %+v gold %d at %d/%d/%d", task.result(), e.char.Gold, e.floor, e.x, e.y)
					return
				}
				want := ScriptHelpStats{Requested: 1, Valid: 1, Selected: 1, Executed: 1}
				paid := scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1, Fill: 1, Executed: 1, FillExecuted: 1}
				if withGuide {
					want.TravelReference = paid
				}
				if withFare {
					want.ForumFareWarning = paid
				}
				if peer {
					want.ForumFeatherUse = paid
				}
				if withProof {
					want.WithFeatherProof = 1
					want.FeatherProof = paid
				}
				if mixed || mode == "price-conflict" {
					want.FeatherPriceConflict = paid
				}
				if mixed || mode == "unverified" {
					want.FeatherNeedsRecheck = paid
				}
				if got := w.aiActors.scriptHelp.Resident; got != want {
					t.Errorf("before flight %+v", got)
				}
				if mode == "blocked" {
					task.confirmTravelTicket = false
				}
				w.stepPlayerNativeActivity(e, task, step)
				if mode == "blocked" {
					if task.state != "paused" || task.help.progress != nil || w.aiActors.scriptHelp.Resident != want {
						t.Error("blocked flight credited")
					}
					return
				}
				want.Advanced++
				if withGuide {
					want.TravelReference.FillAdvanced = 1
					want.TravelReference.Advanced = 1
				}
				if withFare {
					want.ForumFareWarning.FillAdvanced = 1
					want.ForumFareWarning.Advanced++
				}
				if peer {
					want.ForumFeatherUse.FillAdvanced = 1
					want.ForumFeatherUse.Advanced++
				}
				if withProof {
					want.AdvancedWithFeatherProof = 1
					want.FeatherProof.FillAdvanced = 1
					want.FeatherProof.Advanced = 1
				}
				if mixed || mode == "price-conflict" {
					want.FeatherPriceConflict.FillAdvanced = 1
					want.FeatherPriceConflict.Advanced = 1
				}
				if mixed || mode == "unverified" {
					want.FeatherNeedsRecheck.FillAdvanced = 1
					want.FeatherNeedsRecheck.Advanced = 1
				}
				if w.aiActors.scriptHelp.Resident != want || task.help.progress != nil {
					t.Errorf("flight %+v", w.aiActors.scriptHelp)
				}
				if e.floor != 3000 || w.contractItemCount(e, item) != 0 || e.char.Gold != startingGold-facts.FillGold || task.help.calls != 1 {
					t.Errorf("flight not verified floor=%d gold=%d item=%d", e.floor, e.char.Gold, w.contractItemCount(e, item))
					return
				}
				t.Logf("options=%v calls=%d gold=%d destination=%d consumed=1", facts.Options, task.help.calls, startingGold-e.char.Gold, e.floor)
			})
		})
	}
}

func seedForumFare(w *World, e *entity, lesson *experienceScript) *ResidentBBSPost {
	s := lesson.spec
	p := w.aiActors.scripts[s.Source]
	key := residentSupplyExperienceKey{Version: residentSupplyExperienceVersion, Program: p.ID, Revision: residentSupplyRevision(p), Step: 1, LevelBand: (e.char.Level - 1) / 5, Floor: e.floor, ShopFloor: s.Floor, Item: s.Item, Count: 1}
	post := &ResidentBBSPost{Board: residentExperienceBoard, AuthorName: "private-author", Created: w.now().Unix(), Succeeded: 1, Experience: &residentSupplyExperiencePost{Key: key, MinCost: s.Price - 1, MaxCost: s.Price, ItemName: "private-item"}}
	w.aiActors.bbs = &residentBBS{posts: []*ResidentBBSPost{post}}
	return post
}

func TestScriptHelpForumFareScope(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, id, _, _ := gapPlayer(t, "fare-scope")
	w.Do(func() {
		author, clock, source := ledgerResident(t, w, "on")
		lesson := publishLedgerFlightUsing(t, w, author, clock, source, "feather:5000")
		e := w.players[id]
		post := seedForumFare(w, e, lesson)
		task := &playerAssistTask{state: "running", confirmTravelTicket: true, goldRemaining: 10000}
		task.plan.ID = "test-fare"
		e.assistTask = task
		w.stepPlayerNativeActivity(e, task, activities.Step{Task: "flight", Target: activities.Route{Action: "feather", Floor: fishingVillage, To: 5000}})
		plan := w.assistHelpPlan(e, task)
		if plan.ForumFareWarning == "" || !strings.Contains(task.detail, plan.ForumFareWarning) {
			t.Fatal("missing forum caution")
		}
		original := *post.Experience
		for label, change := range map[string]func(*residentSupplyExperiencePost){
			"wrong item":      func(x *residentSupplyExperiencePost) { x.Key.Item++ },
			"different level": func(x *residentSupplyExperiencePost) { x.Key.LevelBand++ },
			"shop":            func(x *residentSupplyExperiencePost) { x.Key.ShopFloor++ },
			"same price":      func(x *residentSupplyExperiencePost) { x.MinCost = x.MaxCost },
			"step":            func(x *residentSupplyExperiencePost) { x.Key.Step++ },
			"version":         func(x *residentSupplyExperiencePost) { x.Key.Revision = "old" },
		} {
			*post.Experience = original
			change(post.Experience)
			fresh := w.assistHelpPlan(e, task)
			if fresh.ForumFareWarning != "" || plan.matches(fresh) || fresh.FillGold != plan.FillGold || !slices.Equal(fresh.Options, plan.Options) {
				t.Errorf("unsafe change: %s", label)
			}
		}
		*post.Experience = original
		post.Created = w.now().Add(-residentBBSFresh).Unix()
		if w.assistHelpPlan(e, task).ForumFareWarning != "" {
			t.Error("expired report")
		}
	})
}

func TestScriptHelpFeatherWarningsJSON(t *testing.T) {
	var stats ScriptHelpStats
	q := assistHelpRequest{stats: &stats, fills: &sharedFillCounts{}}
	q.plan.FeatherPriceConflict = "private-price"
	q.plan.FeatherNeedsRecheck = "private-history"
	q.recordRequest()
	q.recordModelFill()
	raw, err := json.Marshal(stats)
	if err != nil {
		t.Fatal(err)
	}
	// Read just the two nested groups. Totals are scalar counters.
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "private") || fields["feather_proof"] != nil {
		t.Fatalf("unexpected evidence in %s", raw)
	}
	for _, key := range []string{"feather_price_conflict", "feather_needs_recheck"} {
		var got scriptHelpUsage
		if err := json.Unmarshal(fields[key], &got); err != nil || got != (scriptHelpUsage{Requested: 1, FillOffered: 1, ModelFill: 1}) {
			t.Fatalf("unexpected %s in %s", key, raw)
		}
	}
}
