package world

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentSupplyExperienceSharesOriginalStep(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		w.EnableAIResidentExpeditions()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		a, b := residents[0], residents[1]
		aProfile, bProfile := a.aiActor, b.aiActor
		bProfile.suspended = true
		w.removeAIActor(bProfile)
		w.warpForAny(a, fishingVillage, 91, 90, false)
		program := &activities.Script{ID: "ledger-share-test", Title: "补给脚本", RunMinutes: 5}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		w.EnableExperienceScripts()
		// Verified progress remains publishable even during an unrelated burst.
		const prior = 12
		for i := range prior {
			bbsTrainingPost(w, fishingOutskirts, i+1, 150, 620, 20, 1)
		}
		runResidentLedgerFlight(t, w, a, now, program, true, false)
		finishExperienceIntegrationFlight(w, a, now)
		if len(w.experienceScripts) != 1 {
			t.Fatal("the same source flight did not publish the M catalogue version")
		}
		// Keep the source version valid while an independent resident adopts.
		*now = now.Add(time.Second)
		if len(w.aiActors.bbs.posts) != prior+1 {
			t.Fatalf("expected one additional guide, got %d total posts; tried=%d passed=%d failed=%d", len(w.aiActors.bbs.posts), w.aiActors.spotDiag["experience:trial:exploration"], w.aiActors.spotDiag["experience:exploration:good"], w.aiActors.spotDiag["experience:exploration:fail"])
		}
		post := w.aiActors.bbs.posts[prior]
		if post.Experience == nil || post.Experience.Reliable || post.Succeeded != 1 ||
			w.aiActors.spotDiag["experience:exploration:good"] != 1 {
			t.Fatal("one actual step should publish a single, unverified result")
		}
		raw, err := json.Marshal(post)
		if err != nil || strings.Contains(string(raw), aProfile.key) || strings.Contains(string(raw), a.name) {
			t.Fatal("stored guide exposed author information")
		}
		key := post.Experience.Key
		stale := key
		stale.Revision = "previous script version"
		if w.residentSupplyExperiencePost(stale, *now) != nil ||
			w.residentSupplyExperiencePost(key, now.Add(residentBBSFresh)) != nil {
			t.Fatal("stale version or expired experience could be matched")
		}
		aProfile.suspended = true
		w.removeAIActor(aProfile)
		bProfile.suspended = false
		b = w.placeAIActor(bProfile, fishingVillage, 91, 90)
		if b == nil {
			t.Error("second resident could not enter the fixture")
			return
		}
		b.char.Level = a.char.Level
		w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
		runResidentLedgerFlight(t, w, b, now, program, true, false)
		finishExperienceIntegrationFlight(w, b, now)
		if len(w.experienceScripts) != 1 {
			t.Fatal("independent adoption should not duplicate the generated version")
		}
		for _, lesson := range w.experienceScripts {
			if lesson.purchases != 1 {
				t.Fatal("BBS adoption did not run the shared M script version")
			}
		}
		if len(w.aiActors.bbs.posts) != prior+1 || post.Succeeded != 2 || !post.Experience.Reliable ||
			w.aiActors.spotDiag["experience:shared:good"] != 1 {
			t.Fatalf("expected an independent adoption and no duplicate guide: good=%d shared=%d",
				post.Succeeded, w.aiActors.spotDiag["experience:shared:good"])
		}
		w.recordResidentSupplyWitness(b, post, ResidentBBSResultGood, 1)
		if post.Succeeded != 2 {
			t.Fatal("duplicate feedback counted twice")
		}
		w.recordResidentSupplyWitness(b, post, ResidentBBSResultFail, 0)
		if post.Experience.Reliable || post.Succeeded != 1 || post.Failed != 1 {
			t.Fatal("failure should replace the previous result and downgrade the guide")
		}
	})
}

func TestResidentSupplyExperienceRequiresCurrentAffordableMissingItem(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		p.Code = [][]string{{"useitem", "feather:3000"}}
		def, price := w.residentScriptFeatherQuote(e, 3000)
		e.char.Gold = 0
		remedy := residentScriptRemedy{kind: remedyBuy, count: 1, npc: e, good: shopGood{def: def, price: price}}
		if got := w.planResidentSupplyExperience(e, p, remedy); got != nil {
			t.Fatal("experience bypassed current budget")
		}
		e.char.Gold = 100000
		if got := w.planResidentSupplyExperience(e, p, remedy); got != nil {
			t.Fatal("experience bypassed original checkpoint eligibility")
		}
		if len(w.aiActors.bbs.posts) != 0 || w.aiActors.spotDiag["experience:trial:exploration"] != 0 {
			t.Fatalf("ineligible attempt at simulated tick %d", now.Unix())
		}
	})
}

func TestResidentSupplyWithdrawalSurvivesReload(t *testing.T) {
	w, _, _ := setup(t)
	var residents []*entity
	w.Do(func() {
		var now *time.Time
		residents, now = bbsResidents(t, w, 2, true)
		w.publishResidentBBS(&ResidentBBSPost{Board: residentExperienceBoard, Created: now.Unix(), Succeeded: 3, Failed: 2, Experience: &residentSupplyExperiencePost{}})
	})
	if !w.Flush(time.Minute) {
		t.Fatal("post was not saved")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		post := w.aiActors.bbs.posts[0]
		for _, e := range residents {
			w.recordResidentSupplyWitness(e, post, ResidentBBSResultGood, 1)
			if post.Failed != 2 || post.Succeeded != 3 || post.Experience.Reliable {
				t.Fatalf("withdrawn guide changed after reload: good=%d failed=%d reliable=%t", post.Succeeded, post.Failed, post.Experience.Reliable)
			}
		}
	})
}

func TestResidentSupplyExperienceRefusalAndNegativeReceipt(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	for _, mode := range []string{"personal", "old", "other_step", "direct", "batch", "fare", "interrupted", "expired", "bought_without_step",
		"run_deadline", "window_end", "consumed_at_end", "consumed_deadline", "consumed_late", "late_receipt", "version_changed", "replaced_script",
		"consumed_replaced_script", "zero_before", "wrong_item", "unconfirmed_purchase", "supply_incomplete"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			settled := false
			w.Do(func() {
				residents, now := bbsResidents(t, w, 1, true)
				e := residents[0]
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				w.warpForAny(e, fishingVillage, 91, 90, false)
				e.inv, e.char.Gold = &inventory{}, 100000
				item := activities.ContractItem{Name: "feather:3000", Count: 1}
				def, price := w.residentScriptFeatherQuote(e, 3000)
				p := contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}})
				p.ID, p.Code = "negative-receipt", [][]string{{"useitem", item.Name}}
				expectNegative := mode == "direct" || mode == "window_end"
				if expectNegative {
					p.Code = append(p.Code, []string{"useitem", item.Name})
				}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				w.observeResidentWorkLedger(e)
				r := e.aiActor.resident
				run := &residentScriptRun{script: p, expires: now.Add(time.Minute)}
				key := "script:" + p.ID
				r.workLedger.Blocked = []residentWorkBlock{{
					Key: key, Reason: residentBlockItem, NeedItem: item, NeedCount: 1,
					Filler:     &residentWorkFiller{Key: key, Until: now.Add(time.Minute)},
					checkpoint: &residentItemCheckpoint{run: run, floor: e.floor},
				}}
				remedy := residentScriptRemedy{kind: remedyBuy, count: 1, npc: e, good: shopGood{def: def, price: price}}
				bank := r.decision.experienceFor(e)
				plan := w.planResidentSupplyExperience(e, p, remedy)
				if plan == nil {
					t.Error("missing eligible trial")
					return
				}
				post := &ResidentBBSPost{ID: 1, Board: residentExperienceBoard, Created: now.Unix(),
					Experience: &residentSupplyExperiencePost{Key: plan.key, MinCost: price, MaxCost: price}}
				w.aiActors.bbs.posts = []*ResidentBBSPost{post}
				// Even an eligible first line cannot prove a single useitem
				// step when bought in bulk or as a cross-village fare (#683).
				if mode == "batch" || mode == "fare" {
					lines := []residentScriptRemedy{remedy}
					if mode == "batch" {
						lines = append(lines, remedy)
					}
					if !w.prepareResidentSupply(e, p, lines, mode == "batch") {
						t.Error("expected the supply order to start")
						return
					}
					if bank.supply != nil || bank.supplyTries != 0 || post.Failed != 0 || post.Succeeded != 0 {
						t.Error("unrelated purchase registered a single-step trial")
						return
					}
					settled = true
					return
				}
				e.assistTask = &playerAssistTask{}
				if w.prepareResidentScript(e, p, remedy) || !r.nextSupplyRetry.After(*now) {
					t.Error("expected the executor to refuse the order")
					return
				}
				if w.aiActors.spotDiag["experience:unverified:not_started"] != 1 ||
					post.Failed != 0 || post.Succeeded != 0 || bank.supply != nil ||
					bank.supplyTries != 0 || len(bank.supplyMemory) != 0 || !bank.supplyRetry.IsZero() {
					t.Error("refused order changed experience")
					return
				}
				e.assistTask, r.nextSupplyRetry = nil, time.Time{}
				if mode == "supply_incomplete" {
					if !w.prepareResidentScript(e, p, remedy) || bank.supply == nil {
						t.Error("expected accepted order")
						return
					}
					fail := r.sharedAssist.task.care.supply.onFail
					fail(w, e, "interrupted")
					fail(w, e, "duplicate")
					if bank.supply != nil || post.Failed != 0 || post.Succeeded != 0 || len(bank.supplyMemory) != 0 || !bank.supplyRetry.IsZero() ||
						w.aiActors.spotDiag["experience:unverified:supply_incomplete"] != 1 {
						t.Error("missing or duplicate incomplete outcome")
						return
					}
					settled = true
					return
				}
				a := w.planResidentSupplyExperience(e, p, remedy)
				if a == nil {
					t.Error("missing eligible trial")
					return
				}
				w.registerResidentSupplyExperience(a, true)
				if mode != "interrupted" && mode != "expired" && mode != "unconfirmed_purchase" {
					w.noteResidentSupplyExperiencePurchase(e, a, remedy.supplyLine(), price)
					w.addItem(e.inv, w.newItem(def))
				}
				consumeFeather := func() bool {
					return w.countItem(e, def.ID) == 1 && w.takeItems(e, []itemNeed{{ID: def.ID, N: 1}}, false) && w.countItem(e, def.ID) == 0
				}
				var reason string
				switch mode {
				case "personal", "old", "other_step":
					a.source, a.post = "personal", 0
					w.recordResidentSupplyWitness(e, post, ResidentBBSResultGood, price)
					if mode == "old" {
						post.Created = now.Add(-residentBBSFresh).Unix()
					}
					if mode == "other_step" {
						post.Experience.Key.Step++
					}
					w.settleResidentSupplyStep(e, run, def.ID, 1)
					if mode == "personal" {
						if post.Failed != 1 || post.Succeeded != 0 || w.aiActors.spotDiag["experience:personal:fail"] != 1 {
							t.Error("personal counterexample missing or credited to forum")
						}
					} else if post.Failed != 0 || post.Succeeded != 1 {
						t.Error("counterexample attached to unrelated guide")
					}
					settled = true
					return
				case "interrupted", "bought_without_step":
					w.failResidentSupplyRun(e, run)
				case "expired":
					*now = run.expires
					w.expireResidentSupplyExperience(e)
				case "run_deadline":
					reason = "expired"
					*now = run.expires
					w.settleResidentSupplyStep(e, run, def.ID, 1)
				case "window_end", "consumed_at_end", "consumed_deadline", "consumed_late", "late_receipt":
					// The receipt window includes its endpoint, but the run deadline does not.
					*now = a.at.Add(residentLedgerResumeWindow)
					run.expires = now.Add(time.Minute)
					if (mode == "consumed_at_end" || mode == "consumed_deadline" || mode == "consumed_late") && !consumeFeather() {
						t.Error("expected to consume exactly one purchased feather")
						return
					}
					if mode == "consumed_deadline" {
						run.expires = *now
						reason = "expired"
						w.settleResidentSupplyStep(e, run, def.ID, 1)
					}
					if mode == "consumed_at_end" {
						w.settleResidentSupplyStep(e, run, def.ID, 1)
						w.settleResidentSupplyStep(e, run, def.ID, 1)
						memory := bank.supplyMemory[a.key]
						if bank.supply != nil || !memory.purchased || !memory.progressed || !bank.supplyRetry.IsZero() ||
							post.Succeeded != 1 || post.Failed != 0 || post.Experience.Reliable ||
							w.aiActors.spotDiag["experience:lead:good"] != 1 || w.aiActors.spotDiag["experience:unverified:expired"] != 0 {
							t.Error("expected one successful witness at the inclusive deadline")
						}
						settled = true
						return
					}
					if mode == "late_receipt" || mode == "consumed_late" {
						reason = "expired"
						*now = now.Add(time.Nanosecond)
						w.settleResidentSupplyStep(e, run, def.ID, 1)
					}
				case "version_changed":
					p.Code[0][1] = "feather:2000"
					w.settleResidentSupplyStep(e, run, def.ID, 1)
				case "replaced_script", "consumed_replaced_script":
					if mode == "consumed_replaced_script" && !consumeFeather() {
						t.Error("expected to consume exactly one purchased feather before reload")
						return
					}
					// Reloading identical code preserves the revision but retires the run's script.
					reason = "changed_script"
					reloaded := *p
					w.aiActors.scripts[p.ID] = &reloaded
					w.settleResidentSupplyStep(e, run, def.ID, 1)
				case "zero_before":
					reason = "unmatched_item"
					w.settleResidentSupplyStep(e, run, def.ID, 0)
				case "wrong_item":
					w.settleResidentSupplyStep(e, run, def.ID+1, 1)
				case "unconfirmed_purchase":
					w.settleResidentSupplyStep(e, run, def.ID, 1)
				}
				if !expectNegative {
					if bank.supply != nil {
						t.Error("unverified receipt did not release its attempt")
						return
					}
					w.failResidentSupplyRun(e, run)
					w.settleResidentSupplyStep(e, run, def.ID, 1)
					if reason != "" && w.aiActors.spotDiag["experience:unverified:"+reason] != 1 {
						t.Errorf("expected exactly one unverified receipt for %s", reason)
					}
					if bank.supply != nil || bank.supplyTries != 1 || len(bank.supplyMemory) != 0 || !bank.supplyRetry.IsZero() ||
						post.Failed != 0 || post.Succeeded != 0 || post.Experience.Reliable ||
						w.aiActors.spotDiag["experience:lead:fail"] != 0 || w.aiActors.spotDiag["experience:lead:good"] != 0 {
						t.Errorf("unverified trial affected the guide: failed=%d good=%d", post.Failed, post.Succeeded)
						return
					}
					settled = true
					return
				}
				// Neither another run of the same script nor another use of
				// the same item in this run owns the pending receipt.
				other := *run
				w.settleResidentSupplyStep(e, &other, def.ID, 1)
				run.pc++
				w.settleResidentSupplyStep(e, run, def.ID, 1)
				run.pc--
				if bank.supply != a || !a.bought || len(bank.supplyMemory) != 0 || !bank.supplyRetry.IsZero() ||
					post.Failed != 0 || post.Succeeded != 0 {
					t.Error("unrelated receipt changed the pending trial or guide")
					return
				}
				// The original step returned without consuming the purchased item.
				w.settleResidentSupplyStep(e, run, def.ID, 1)
				w.settleResidentSupplyStep(e, run, def.ID, 1)
				if !a.bought || bank.supply != nil || post.Failed != 1 || post.Succeeded != 0 ||
					w.aiActors.spotDiag["experience:lead:fail"] != 1 || !bank.supplyRetry.After(*now) ||
					w.aiActors.spotDiag["experience:unverified:expired"] != 0 {
					t.Error("expected exactly one negative receipt")
					return
				}
				settled = true
			})
			if !settled || w.Panics() != 0 {
				t.Fatal("receipt check did not finish cleanly")
			}
		})
	}
}

func TestResidentSupplyOverflowPriceSurvivesReload(t *testing.T) {
	checkOverflowReload(t, ResidentBBSResultGood, 9, 0, "异价")
}

func TestResidentSupplyOverflowCautionSurvivesReload(t *testing.T) {
	checkOverflowReload(t, ResidentBBSResultFail, 10, 1, "数量未减少")
}

func checkOverflowReload(t *testing.T, result string, paid, failures int, caution string) {
	t.Helper()
	w, _, _ := setup(t)
	var residents []*entity
	var post *ResidentBBSPost
	key := residentSupplyExperienceKey{Version: residentSupplyExperienceVersion, Program: "overflow", Step: 1}
	w.Do(func() {
		var now *time.Time
		residents, now = bbsResidents(t, w, 2, true)
		post = &ResidentBBSPost{Board: residentExperienceBoard, Created: now.Unix(),
			Experience: &residentSupplyExperiencePost{Key: key, MinCost: 10, MaxCost: 10}}
		w.publishResidentBBS(post)
		for i := 0; i < residentBBSRing; i++ {
			e := &entity{aiActor: &aiActorProfile{key: strconv.Itoa(i)}}
			w.recordResidentSupplyWitness(e, post, ResidentBBSResultGood, 10)
		}
	})
	// Drain earlier writes so only the anonymous receipt can persist the new evidence.
	if w.Panics() != 0 || !w.Flush(time.Minute) {
		t.Fatal("failed to save the full guide")
	}
	w.Do(func() {
		w.recordResidentSupplyWitness(residents[0], post, result, paid)
	})
	if w.Panics() != 0 || !w.Flush(time.Minute) {
		t.Fatal("failed to flush the anonymous receipt")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		loaded := w.residentSupplyExperiencePost(key, w.now())
		if loaded == nil || loaded.ID != post.ID || loaded.Succeeded != residentBBSRing || loaded.Failed != failures ||
			loaded.Experience.MinCost != paid || loaded.Experience.MaxCost != 10 || loaded.Experience.Reliable ||
			len(w.aiActors.bbs.experienceWitnesses[post.ID]) != 0 {
			t.Error("reload lost the evidence or restored votes as current witnesses")
			return
		}
		for i, e := range residents {
			w.recordResidentSupplyWitness(e, loaded, ResidentBBSResultGood, 10)
			if loaded.Experience.Reliable != (i == 1) || loaded.Failed != failures || loaded.Succeeded != residentBBSRing {
				t.Errorf("unexpected trust or total after %d fresh witnesses", i+1)
			}
		}
		// Even fresh independent confirmations cannot erase the counterexample.
		q := residentLedgerSupplyQuote{attempt: &residentSupplyExperienceAttempt{
			key: key, bank: &residentDecisionExperience{}, at: w.now(), source: "shared", post: loaded.ID, quote: 10,
		}}
		w.addLedgerSupplyEvidence(&q)
		if !strings.Contains(q.fact.ForumCaution, caution) || q.fact.PriorStep != "" ||
			q.attempt.post != 0 || q.attempt.source != "exploration" {
			t.Error("reverified guide was credited despite the persisted counterexample")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panicked during reload verification")
	}
}

func TestResidentSupplyReliabilityAfterReload(t *testing.T) {
	w, _, _ := setup(t)
	var residents []*entity
	var id int
	w.Do(func() {
		var now *time.Time
		residents, now = bbsResidents(t, w, 4, true)
		post := &ResidentBBSPost{Board: residentExperienceBoard, Created: now.Unix(), Experience: &residentSupplyExperiencePost{}}
		w.publishResidentBBS(post)
		id = post.ID
		for _, e := range residents[:2] {
			w.recordResidentSupplyWitness(e, post, ResidentBBSResultGood, 1)
		}
		if !post.Experience.Reliable || post.Succeeded != 2 {
			t.Error("two independent successes should establish trust before reload")
		}
	})
	checkWorld := func(stage string) {
		t.Helper()
		if n := w.Panics(); n != 0 || t.Failed() {
			t.Fatalf("%s: supply guide verification stopped (%d world panics)", stage, n)
		}
	}
	checkWorld("initial witnesses")
	if !w.Flush(time.Minute) {
		t.Fatal("guide was not saved")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		post := w.residentBBSPost(id)
		if post == nil || post.Experience == nil {
			t.Error("missing reloaded guide")
			return
		}
		// Historical totals survive, but anonymous votes cannot prove independence.
		check := func(stage string, failed int, reliable bool) {
			t.Helper()
			if post.Succeeded != 2 || post.Failed != failed || post.Experience.Reliable != reliable {
				t.Errorf("%s: good=%d failed=%d reliable=%t", stage, post.Succeeded, post.Failed, post.Experience.Reliable)
			}
		}
		check("reload", 0, false)
		w.recordResidentSupplyWitness(residents[0], post, ResidentBBSResultGood, 1)
		check("first witness", 0, false)
		w.recordResidentSupplyWitness(residents[0], post, ResidentBBSResultGood, 1)
		check("duplicate", 0, false)
		w.recordResidentSupplyWitness(residents[1], post, ResidentBBSResultGood, 1)
		check("independent success", 0, true)
		w.recordResidentSupplyWitness(residents[1], post, ResidentBBSResultFail, 0)
		check("revised verdict", 1, false)
		w.recordResidentSupplyWitness(residents[2], post, ResidentBBSResultGood, 1)
		check("two current successes, one failure", 1, true)
		w.recordResidentSupplyWitness(residents[3], post, ResidentBBSResultFail, 0)
		check("two current successes, two failures", 2, false)
	})
	checkWorld("revised witnesses")
	if !w.Flush(time.Minute) {
		t.Fatal("revised guide was not saved")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		post := w.residentBBSPost(id)
		if post == nil || post.Experience == nil || post.Succeeded != 2 || post.Failed != 2 || post.Experience.Reliable {
			t.Error("reloading must preserve both failures without restoring trust")
		}
	})
	checkWorld("second reload")
}

func TestResidentSupplyExperiencePlannerAdoption(t *testing.T) {
	t.Run("ordinary", func(t *testing.T) { checkPlannerAdoption(t, 3000, false) })
	t.Run("forde", func(t *testing.T) { checkPlannerAdoption(t, 5000, false) })
	t.Run("shared-flight", func(t *testing.T) { checkPlannerAdoption(t, 5000, true) })
}

func withSharedFlightGuide(t *testing.T, level, destination int, history bool, check func(*World, *entity, *entity, *time.Time, *activities.Script)) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		residents, now := bbsResidents(t, w, 2, true)
		w.EnableAIResidentExpeditions()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		a, b := residents[0], residents[1]
		a.char.Level = level
		aProfile, bProfile := a.aiActor, b.aiActor
		bProfile.suspended = true
		w.removeAIActor(bProfile)
		w.warpForAny(a, fishingVillage, 91, 90, false)
		program := &activities.Script{ID: "ledger-share-test", Title: "补给脚本", RunMinutes: 5}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}

		if history {
			w.EnableExperienceScripts()
		}
		runResidentLedgerFlightTo(t, w, a, now, program, destination, true, false, nil)
		finishExperienceIntegrationFlight(w, a, now)

		if len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("planner purchase and resumed use did not publish one guide")
		}
		*now = now.Add(time.Second)
		aProfile.suspended = true
		w.removeAIActor(aProfile)
		bProfile.suspended = false
		b = w.placeAIActor(bProfile, fishingVillage, 91, 90)
		if b == nil {
			t.Error("second resident could not enter the fixture")
			return
		}
		b.char.Level = a.char.Level
		w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
		check(w, a, b, now, program)
	})
}

func TestResidentSharedFlightFirstConflictAtCheckout(t *testing.T) {
	const destination = 5000
	var checkout *playerAssistTask
	withSharedFlightGuide(t, 20, destination, true, func(w *World, _, b *entity, now *time.Time, program *activities.Script) {
		post := w.aiActors.bbs.posts[0]
		if len(w.experienceScripts) != 1 || post.Succeeded != 1 || post.Experience.Reliable {
			t.Fatal("expected one unconfirmed guide and one flight")
		}
		for _, lesson := range w.experienceScripts {
			// The flight initially belongs to another counter. The shared
			// forum guide stays applicable throughout the purchase.
			lesson.spec.X++
			model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/supply/script:ledger-share-test"}`}
			runResidentFlightChoice(t, w, b, now, program, destination, true, false, "", func(run *residentScriptRun) {
				checkout = b.aiActor.resident.sharedAssist.task
				line := checkout.care.supply.lines[0]
				order := line.ledgerOrder
				if order == nil || order.run != run || order.originFloor != b.floor || !w.validLedgerCheckout(b, line) {
					t.Fatal("expected a payable local order bound to the interruption")
				}
				r := b.aiActor.resident
				id, until := r.lastScript, r.lastScriptUntil
				r.lastScript = "another-script"
				if w.validLedgerCheckout(b, line) {
					t.Error("cashier accepted an older script")
				}
				r.lastScript, r.lastScriptUntil = id, *now
				if w.validLedgerCheckout(b, line) {
					t.Error("cashier accepted expired resume window")
				}
				r.lastScriptUntil = until
				lesson.spec.X--
				lesson.spec.Price++
				if w.featherHistoryFor(b, line).FeatherPriceConflict == "" {
					t.Fatal("missing first local fare conflict")
				}
			}, model, func(q residentLedgerSupplyQuote) {
				if q.attempt == nil || q.attempt.source != "shared" || q.fact.PriorStep == "" || q.fact.featherHistory != (featherHistory{}) {
					t.Fatal("expected shared advice without local flight evidence")
				}
			})
		}
		// The executor accepted the trial but never got a useitem receipt.
		// A failed checkout is not evidence against the shared guide.
		bank := b.aiActor.resident.decision.experience
		diag := w.aiActors.spotDiag
		if bank.supplyTries != 1 || diag["experience:trial:shared"] != 1 || diag["experience:unverified:supply_incomplete"] != 1 {
			t.Errorf("shared checkout: tries=%d shared=%d incomplete=%d", bank.supplyTries, diag["experience:trial:shared"], diag["experience:unverified:supply_incomplete"])
		}
		if post.Failed != 0 || diag["experience:shared:fail"] != 0 || len(bank.supplyMemory) != 0 || !bank.supplyRetry.IsZero() {
			t.Error("unpaid order left negative feedback, personal evidence or failure backoff")
		}
		stats := w.aiActors.workLedgerStats
		if stats.Model.SupplyFailed != 1 {
			t.Errorf("expected one failed supply, got %d", stats.Model.SupplyFailed)
		}
		if stats.Model.Dispatched != 1 || stats.Model.SuppliesBought != 0 || stats.Model.SupplyGold != 0 ||
			stats.Resumed != 0 || stats.Model.FlightsPaid != 0 || stats.Model.FlightsAdvanced != 0 || stats.Model.ForumFlights != (ledgerForumFlights{Requests: 1, Replies: 1, Dispatched: 1}) ||
			post.Succeeded != 1 || post.Experience.Reliable {
			t.Error("expected a single dispatch without payment, progress or guide confirmation")
		}
	})
	if checkout == nil {
		t.Fatal("checkout not reached")
	}
	if checkout.state != "stopped" || checkout.detail != "原步骤或补给条件已变化，停止购买" {
		t.Errorf("unexpected checkout result: state=%q detail=%q", checkout.state, checkout.detail)
	}
}

func checkPlannerAdoption(t *testing.T, destination int, history bool) {
	withSharedFlightGuide(t, 20, destination, history, func(w *World, a, b *entity, now *time.Time, program *activities.Script) {
		post := w.aiActors.bbs.posts[0]
		runResidentLedgerFlightTo(t, w, b, now, program, destination, true, false, func(q residentLedgerSupplyQuote) {
			if q.attempt == nil || q.attempt.source != "shared" || !strings.Contains(q.fact.PriorStep, "待独立复验") {
				t.Fatalf("missing or overstated step evidence: %+v", q.fact)
			}
			travel := q.fact.TravelQuote
			if travel.Source != "current-quote" || travel.Destination != destination || travel.ItemID != q.fact.ItemID || travel.ShopFloor != fishingVillage || travel.UnitGold != q.fact.Gold || q.fact.Count != 1 {
				t.Fatalf("wrong travel quote: %+v", q.fact)
			}
			_, order := w.playerGaps(b, []scriptShortfall{itemShortfall(q.fact.Item, 0)}, nil)
			if len(order) != 1 || order[0].travelQuote() == nil || *order[0].travelQuote() != travel {
				t.Fatal("player gap and resident plan disagree on the same shop offer")
			}
			t.Logf("route check %+v", travel)
			l := b.aiActor.resident.workLedger
			stale := q
			stale.fact.TravelQuote.Group = !travel.Group
			before := w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote
			snapshot := w.residentDecisionState(b)
			if w.applyResidentLedgerSupply(b, l, stale, w.residentLedgerPlanRanking(b, snapshot)[0], snapshot) || w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+1 {
				t.Fatal("changed group semantics accepted")
			}
			block := l.block(q.fact.Work)
			if destination == 3000 {
				// Fill the witness table, then let an uncounted resident
				// invalidate a pending choice without gaining a vote.
				table := w.aiActors.bbs.experienceWitnesses
				original := table[post.ID]
				full := make(map[string]string)
				for i := 0; i < residentBBSRing; i++ {
					full[strconv.Itoa(i)] = ResidentBBSResultGood
				}
				table[post.ID] = full
				post.Succeeded, post.Experience.Reliable = residentBBSRing, true
				offer := w.ledgerSupplyQuote(b, block, true)
				extra := &entity{aiActor: &aiActorProfile{key: "extra"}}
				w.recordResidentSupplyWitness(extra, post, ResidentBBSResultGood, travel.UnitGold)
				if !w.revisitableSupply(offer) || !offer.sameGuide(w.ledgerSupplyQuote(b, block, true)) {
					t.Fatal("same price invalidated a full guide")
				}
				for range 2 {
					w.recordResidentSupplyWitness(extra, post, ResidentBBSResultFail, travel.UnitGold)
				}
				warned := w.ledgerSupplyQuote(b, block, true)
				if post.Failed != 1 || post.Succeeded != residentBBSRing || len(full) != residentBBSRing ||
					full["extra"] != "" || warned.fact.PriorStep != "" || w.revisitableSupply(warned) ||
					!strings.Contains(warned.fact.ForumCaution, "数量未减少") {
					t.Fatal("anonymous non-consumption lost or counted as independent retries")
				}
				if w.applyResidentLedgerSupply(b, l, offer, w.residentLedgerPlanRanking(b, snapshot)[0], snapshot) ||
					w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+2 || q.attempt.bank.supplyTries != 0 {
					t.Fatal("anonymous non-consumption did not invalidate pending guide")
				}
				before++
				known := &entity{aiActor: &aiActorProfile{key: "0"}}
				w.recordResidentSupplyWitness(known, post, ResidentBBSResultFail, travel.UnitGold)
				w.recordResidentSupplyWitness(known, post, ResidentBBSResultGood, travel.UnitGold)
				if post.Failed != 1 {
					t.Fatal("known witness correction erased anonymous caution")
				}
				// Restore the clean guide for the independent price check.
				post.Failed, post.Experience.failedFloor = 0, 0
				w.recordResidentSupplyWitness(extra, post, ResidentBBSResultGood, travel.UnitGold+1)
				fresh := w.ledgerSupplyQuote(b, block, true)
				if len(full) != residentBBSRing || full["extra"] != "" || post.Succeeded != residentBBSRing ||
					post.Experience.MaxCost != travel.UnitGold+1 || fresh.fact.PriorStep != "" ||
					!strings.Contains(fresh.fact.ForumCaution, "异价") || w.revisitableSupply(fresh) {
					t.Fatal("overflow receipt lost its price or gained a vote")
				}
				if w.applyResidentLedgerSupply(b, l, offer, w.residentLedgerPlanRanking(b, snapshot)[0], snapshot) ||
					w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+2 || q.attempt.bank.supplyTries != 0 {
					t.Fatal("stale full guide authorized a trial")
				}
				before++
				// A wider range can invalidate a decision even when both
				// warnings shown to the planner remain word-for-word identical.
				w.recordResidentSupplyWitness(extra, post, ResidentBBSResultFail, travel.UnitGold)
				mixed := w.ledgerSupplyQuote(b, block, true)
				if !strings.Contains(mixed.fact.ForumCaution, "数量未减少") || !strings.Contains(mixed.fact.ForumCaution, "异价") ||
					mixed.fact.PriorStep != "" || mixed.attempt == nil || mixed.attempt.post != 0 || w.revisitableSupply(mixed) {
					t.Fatal("combined warnings lost or credited as a recommendation")
				}
				w.recordResidentSupplyWitness(extra, post, ResidentBBSResultGood, travel.UnitGold+2)
				wider := w.ledgerSupplyQuote(b, block, true)
				if mixed.fact != wider.fact || mixed.sameGuide(wider) || post.Failed != 1 || post.Succeeded != residentBBSRing {
					t.Fatal("range change should alter evidence alone, without gaining votes")
				}
				if w.applyResidentLedgerSupply(b, l, mixed, w.residentLedgerPlanRanking(b, snapshot)[0], snapshot) ||
					w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+2 || q.attempt.bank.supplyTries != 0 {
					t.Fatal("unchanged warnings authorized a stale trial")
				}
				before++
				post.Failed, post.Experience.failedFloor = 0, 0
				table[post.ID] = original
				post.Succeeded, post.Experience.Reliable, post.Experience.MaxCost = 1, false, travel.UnitGold
			}
			if history {
				if len(w.experienceScripts) != 1 || q.fact.PriorFeatherFlight == "" || q.fact.featherHistory != w.featherHistoryFor(b, order[0]) {
					t.Fatal("player and planner flight history diverged")
				}
				for _, lesson := range w.experienceScripts {
					// A different script can reuse the same trip even before it starts.
					saved := block.checkpoint
					block.checkpoint = nil
					original := lesson.spec
					other := *program
					other.ID = "other-source"
					w.aiActors.scripts[other.ID] = &other
					lesson.spec.Source, lesson.spec.SourceVersion = other.ID, flightLessonVersion(&other)
					pre := w.ledgerSupplyQuote(b, block, true)
					line := pre.checkoutLine(b.floor)
					if pre.fact.PriorFeatherFlight == "" || pre.fact.PriorStep != "" || !w.validLedgerCheckout(b, line) {
						t.Fatal("pre-start flight from another source unavailable")
					}
					lesson.residentFailures = 2
					if w.validLedgerCheckout(b, line) {
						t.Fatal("withdrawn pre-start evidence accepted at checkout")
					}
					lesson.residentFailures = 0
					lesson.spec.X++
					blank := w.ledgerSupplyQuote(b, block, true)
					pending := blank.checkoutLine(b.floor)
					if blank.fact.featherHistory != (featherHistory{}) || !w.validLedgerCheckout(b, pending) || blank.checkoutLine(b.floor+1).ledgerOrder != nil {
						t.Fatal("empty pre-start snapshot not bound to the local counter")
					}
					lesson.spec.X--
					lesson.spec.Price++
					if w.validLedgerCheckout(b, pending) {
						t.Fatal("first conflicting fare did not invalidate pre-start checkout")
					}
					lesson.spec.Price--
					delete(w.aiActors.scripts, other.ID)
					lesson.spec = original
					block.checkpoint = saved
					// Model the registered trial while checking the counter, then
					// restore the pre-dispatch state for the real planner call.
					checkout := func(q residentLedgerSupplyQuote) bool {
						line := q.checkoutLine(b.floor)
						bank := q.attempt.bank
						prior := bank.supply
						bank.supply = q.attempt
						defer func() { bank.supply = prior }()
						return w.validLedgerCheckout(b, line)
					}
					if !checkout(q) {
						t.Fatal("valid interrupted order rejected")
					}
					lesson.spec.X++
					empty := w.ledgerSupplyQuote(b, block, true)
					if empty.fact.featherHistory != (featherHistory{}) || !checkout(empty) {
						t.Fatal("unrelated shop cited")
					}
					lesson.spec.X--
					lesson.spec.Price++
					conflict := w.ledgerSupplyQuote(b, block, true).fact
					if conflict.FeatherPriceConflict == "" || conflict.PriorFeatherFlight != "" || conflict.Gold != q.fact.Gold || conflict.PriorStep != q.fact.PriorStep {
						t.Fatal("price disagreement changed the current quote or forum evidence")
					}
					if checkout(empty) {
						t.Error("first conflicting fare did not invalidate the old order")
					}
					lesson.spec.Price--
					verified := lesson.verified
					lesson.verified = w.now().Add(-experienceScriptLifetime)
					if checkout(empty) {
						t.Error("first unverified flight did not invalidate the old order")
					}
					if checkout(q) {
						t.Fatal("expired interrupted evidence accepted at checkout")
					}
					expired := w.ledgerSupplyQuote(b, block, true).fact
					if expired.FeatherNeedsRecheck == "" || expired.PriorFeatherFlight != "" {
						t.Fatal("expired record cited")
					}
					if w.applyResidentLedgerSupply(b, l, q, w.residentLedgerPlanRanking(b, snapshot)[0], snapshot) || w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+2 {
						t.Fatal("expired flight still authorized a purchase")
					}
					before++
					lesson.verified = verified
				}
			}
			blocked := w.ledgerSupplyQuote(b, block, false)
			raw, err := json.Marshal(blocked.fact)
			if err != nil || strings.Contains(string(raw), "travelQuote") || blocked.fact.Option != "" {
				t.Fatal("ineligible quote leaked into model facts")
			}
			if q.attempt.bank.supplyTries != 0 {
				t.Fatal("quote counted as a trial")
			}
			w.recordResidentSupplyWitness(a, post, ResidentBBSResultGood, q.fact.Gold+1)
			if post.Succeeded != 1 || post.Experience.Reliable || post.Experience.MaxCost != q.fact.Gold+1 {
				t.Error("same witness price change lost or counted twice")
			}
			checkDirect := func() {
				direct := w.supplyExperienceAt(b, program, q.remedy, block.checkpoint)
				if direct == nil || direct.post != 0 || direct.source != "exploration" {
					t.Error("direct supply attributed disputed advice to the forum")
				}
			}
			checkDirect()
			disputed := w.ledgerSupplyQuote(b, block, true)
			if !strings.Contains(disputed.fact.ForumCaution, "异价") || disputed.fact.PriorStep != "" || disputed.attempt == nil || disputed.attempt.source != "exploration" {
				t.Fatal("changed price cited")
			}
			if destination == 5000 {
				recorder := make(actorBrainRecorder, 1)
				brain := &AIActorBrain{model: recorder}
				loadTravelNotes(t, brain, false)
				previous := w.aiActors.brain
				w.aiActors.brain = brain
				facts, _ := w.residentLedgerPlanFacts(b, l, w.residentLedgerPlanRanking(b, snapshot), snapshot)
				w.aiActors.brain = previous
				w.askAIActor(t.Context(), brain, residentLedgerPlannerPrompt, actorObservation{Goal: "交通补给", LedgerPlanFacts: facts})
				request := (<-recorder).input
				var got actorObservation
				if json.Unmarshal([]byte(request), &got) != nil || got.LedgerPlanFacts == nil || len(got.LedgerPlanFacts.Supply) != 1 || strings.Contains(request, "旧价") {
					t.Fatalf("unexpected model input %s", request)
				}
				offer := got.LedgerPlanFacts.Supply[0]
				if (offer.PriorFeatherFlight != "") != history {
					t.Error("model missing flight history or showed it while disabled")
				}
				if offer.Reference == nil || len(offer.Reference.Sections) != 2 || offer.Resume == nil || offer.Resume.Program != program.ID || offer.Resume.Step != q.attempt.key.Step || offer.TravelQuote != travel || offer.PriorStep != "" || !strings.Contains(offer.ForumCaution, "异价") || offer.Option != q.fact.Option {
					t.Fatalf("incomplete model input %s", request)
				}
			}
			w.recordResidentSupplyWitness(a, post, ResidentBBSResultGood, q.fact.Gold+1)
			if !disputed.sameGuide(w.ledgerSupplyQuote(b, block, true)) {
				t.Fatal("repeat price invalidated unchanged evidence")
			}
			w.recordResidentSupplyWitness(a, post, ResidentBBSResultGood, q.fact.Gold-1)
			if fresh := w.ledgerSupplyQuote(b, block, true); fresh.fact != disputed.fact || post.Experience.MinCost != q.fact.Gold-1 {
				t.Fatal("expected a wider price range with identical public facts")
			}
			if w.applyResidentLedgerSupply(b, l, disputed, w.residentLedgerPlanRanking(b, snapshot)[0], snapshot) || w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+2 || q.attempt.bank.supplyTries != 0 {
				t.Fatal("changed forum minimum authorized an old order")
			}
			checkForumPriceRefresh(t, w, b, l, block, post, now)
			before++
			post.Experience.MinCost = q.fact.Gold
			post.Experience.MaxCost--
			post.Failed = 1
			checkDirect()
			post.Failed = 0
			post.Experience.Reliable = true
			if !strings.Contains(w.ledgerSupplyQuote(b, block, true).fact.PriorStep, "多名居民") {
				t.Fatal("verified evidence not distinguished")
			}
			post.Experience.Reliable = false
			post.Failed = 2
			state := w.residentDecisionState(b)
			if w.applyResidentLedgerSupply(b, l, q, w.residentLedgerPlanRanking(b, state)[0], state) || w.aiActors.workLedgerStats.Model.StaleAfterCallback.SupplyQuote != before+2 || q.attempt.bank.supplyTries != 0 {
				t.Fatal("withdrawn evidence led to an order")
			}
			post.Failed = 0
		})
		finishExperienceIntegrationFlight(w, b, now)
		wantLessons := 0
		if history {
			wantLessons = 1
		}
		if len(w.experienceScripts) != wantLessons || len(w.aiActors.bbs.posts) != 1 || post.Succeeded != 2 || !post.Experience.Reliable || w.aiActors.spotDiag["experience:shared:good"] != 1 || w.aiActors.workLedgerStats.Model.SuppliesBought != 1 {
			t.Fatal("independent planner adoption did not confirm the original guide")
		}
	})
}

func withPersonalFlightReceipt(t *testing.T, check func(*World, *entity, *time.Time, *activities.Script)) {
	t.Helper()
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		p.RunMinutes = 5
		runResidentLedgerFlight(t, w, e, now, p, true, false, nil)
		finishExperienceIntegrationFlight(w, e, now)
		if len(w.aiActors.bbs.posts) != 1 {
			t.Error("missing native witness")
			return
		}
		*now = now.Add(20 * time.Minute)
		w.warpForAny(e, fishingVillage, 91, 90, false)
		w.aiActors.workLedgerStats = ResidentWorkLedgerStats{Mode: "on"}
		check(w, e, now, p)
	})
}

func TestResidentSupplyExperiencePersonalReceipt(t *testing.T) {
	withPersonalFlightReceipt(t, func(w *World, e *entity, now *time.Time, p *activities.Script) {
		post := w.aiActors.bbs.posts[0]
		model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/supply/script:ledger-test"}`}
		runResidentFlightChoice(t, w, e, now, p, 3000, true, false, "", nil, model, func(q residentLedgerSupplyQuote) {
			a := q.attempt
			if a == nil || a.source != "personal" || q.fact.PriorStep != "" || !strings.Contains(q.fact.PersonalStep, "并消耗") || q.memory.paid != q.fact.Gold || !q.memory.progressed {
				t.Errorf("previous receipt not matched: %+v", q.fact)
				return
			}
			l := e.aiActor.resident.workLedger
			block := l.block(q.fact.Work)
			quote := func() residentLedgerSupplyQuote { return w.ledgerSupplyQuote(e, block, true) }
			// A new life can still consult the board, never the old personal receipt.
			dp := &e.aiActor.resident.decision
			e.char.Trans++
			fresh := quote()
			e.char.Trans--
			dp.experience = a.bank
			if fresh.fact.PersonalStep != "" || fresh.attempt == nil || fresh.attempt.bank == a.bank || q.sameGuide(fresh) {
				t.Error("prior life supplied personal evidence")
			}
			post.Failed = 2
			conflict := quote()
			if fact := conflict.modelOption(block, w.residentDiscretionaryGold(e)).Resume; fact == nil || fact.Unchanged != 2 {
				t.Error("missing forum counterexamples")
			}
			if conflict.personalFlight() || conflict.fact.PersonalStep != q.fact.PersonalStep || !strings.Contains(conflict.fact.ForumCaution, "暂不采信") || conflict.fact.PriorStep != "" || conflict.attempt.post != 0 {
				t.Errorf("missing contrary evidence: %+v", conflict.fact)
			}
			post.Failed = 0
			for _, at := range []time.Time{now.Add(-residentBBSFresh), now.Add(time.Second)} {
				m := q.memory
				m.at = at
				a.bank.supplyMemory[a.key] = m
				if fresh := quote(); fresh.personalFlight() || fresh.fact.PersonalStep != "" || fresh.fact.PriorStep != "" {
					t.Error("expired or future self evidence reused")
				}
			}
			m := q.memory
			m.paid++
			a.bank.supplyMemory[a.key] = m
			if changed := quote(); changed.personalFlight() {
				t.Error("different price counted as matching personal evidence")
			}
			m = q.memory
			m.progressed = false
			a.bank.supplyMemory[a.key] = m
			if unchanged := quote(); unchanged.personalFlight() {
				t.Error("unconsumed ticket counted as matching personal evidence")
			}
			m.paid++
			a.bank.supplyMemory[a.key] = m
			negative := quote()
			if !strings.Contains(negative.fact.PersonalStep, "数量未减少") || !strings.Contains(negative.fact.PersonalStep, "不同") || negative.fact.Gold != q.fact.Gold || negative.fact.PriorStep != "" {
				t.Errorf("wrong private receipt: %+v", negative.fact)
			}
			m = q.memory
			m.at = m.at.Add(time.Second)
			a.bank.supplyMemory[a.key] = m
			state := w.residentDecisionState(e)
			if fresh := quote(); fresh.fact != q.fact || q.sameGuide(fresh) || w.applyResidentLedgerSupply(e, l, q, w.residentLedgerPlanRanking(e, state)[0], state) || a.bank.supply != nil {
				t.Error("replacement receipt reused stale model choice")
			}
			a.bank.supplyMemory[a.key] = q.memory
		})
		select {
		case input := <-model.input:
			if facts := input.LedgerPlanFacts; facts == nil || len(facts.Supply) != 1 ||
				facts.Supply[0].PersonalStep == "" || facts.Supply[0].PriorStep != "" {
				t.Error("model did not receive the personal receipt")
			}
		default:
			t.Error("flight bypassed the model")
		}
		stats := w.aiActors.workLedgerStats.Model
		want := ledgerPersonalFlights{Requests: 1, Replies: 1, Dispatched: 1, Paid: 1, Advanced: 1}
		if stats.PersonalFlights != want || stats.ForumFlights != (ledgerForumFlights{}) {
			t.Errorf("unexpected attribution: personal=%+v forum=%+v", stats.PersonalFlights, stats.ForumFlights)
		}
		if post.Succeeded != 1 || post.Experience.Reliable || w.aiActors.spotDiag["experience:personal:good"] != 1 {
			t.Error("repeat by one resident must not create independent verification")
		}
	})
}

func prepareBlockedFlightChoice(t *testing.T, w *World, e *entity, now *time.Time, p *activities.Script, destination int) (blockedLedgerFlight, string) {
	t.Helper()
	f := interruptLedgerFlight(t, w, e, now, p, destination, true, func() {
		*now = now.Add(time.Second)
		w.stepAIActors(*now, true, true, false)
	})
	block := e.aiActor.resident.workLedger.block("script:" + p.ID)
	if block.Filler != nil {
		block.Filler.Until = *now
	}
	block.Fill = true
	e.char.Points = 0
	w.EnableResidentLedgerModel()
	return f, "action/supply/" + block.Key
}

func TestResidentPersonalFlightWithoutDispatch(t *testing.T) {
	for _, mode := range []string{"keep", "replaced_after_reply"} {
		t.Run(mode, func(t *testing.T) {
			withPersonalFlightReceipt(t, func(w *World, e *entity, now *time.Time, p *activities.Script) {
				f, option := prepareBlockedFlightChoice(t, w, e, now, p, 3000)
				l := e.aiActor.resident.workLedger
				choice := option
				want := ledgerPersonalFlights{Requests: 1, Replies: 1}
				if mode == "keep" {
					choice, want.Replies = "keep", 0
				}
				model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + choice + `"}`}
				m := &w.aiActors.workLedgerStats.Model
				acted := dispatchLedgerChoice(t, w, e, l, model, choice, func(q *residentLedgerPlanRequest) {
					offer := q.supply[option]
					if !offer.personalFlight() || m.PersonalFlights != want {
						t.Fatalf("unexpected personal evidence before recheck: %+v", m.PersonalFlights)
					}
					if mode == "replaced_after_reply" {
						receipt := offer.memory
						receipt.at = receipt.at.Add(time.Second)
						offer.attempt.bank.supplyMemory[offer.attempt.key] = receipt
					}
				})
				if acted || m.PersonalFlights != want || m.Dispatched != 0 || m.FlightsPaid != 0 ||
					e.char.Gold != f.gold || f.run.pc != 2 || m.Kept != 1-want.Replies || m.StaleAfterCallback.SupplyQuote != want.Replies {
					t.Errorf("unexpected outcome: personal=%+v keep=%d stale=%d", m.PersonalFlights, m.Kept, m.StaleAfterCallback.SupplyQuote)
				}
			})
		})
	}
}

func TestResidentPersonalFlightReplacedAfterPayment(t *testing.T) {
	withPersonalFlightReceipt(t, func(w *World, e *entity, now *time.Time, p *activities.Script) {
		post := w.aiActors.bbs.posts[0]
		f, option := prepareBlockedFlightChoice(t, w, e, now, p, 3000)
		r := e.aiActor.resident
		model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + option + `"}`}
		if !dispatchSharedFlight(t, w, e, r.workLedger, model, option) {
			t.Fatal("personal flight was not dispatched")
		}
		select {
		case input := <-model.input:
			if facts := input.LedgerPlanFacts; facts == nil || len(facts.Supply) != 1 ||
				facts.Supply[0].Option != option || facts.Supply[0].PersonalStep == "" || facts.Supply[0].PriorStep != "" {
				t.Fatal("selected offer did not carry the personal receipt")
			}
		default:
			t.Fatal("flight bypassed the model")
		}
		step := func() {
			*now = now.Add(time.Second)
			w.stepAIActors(*now, true, true, false)
		}
		for i := 0; i < 120 && r.workLedger.Resume == nil; i++ {
			step()
		}
		slot, paid := w.residentScriptNamedItem(e, f.missing.Name)
		a := r.decision.experience.supply
		if paid == nil || f.run.flight == nil || !f.run.flight.personal || f.run.flight.ticket != paid ||
			a == nil || a.ticket != paid || f.run.pc != 2 || e.char.Gold != f.gold-f.price {
			t.Fatal("missing paid ticket bound to the interrupted personal flight")
		}
		previous := a.bank.supplyMemory[a.key]
		// Change only the instance, preserving the purchased ID and all attributes.
		replacement := *paid
		e.inv[slot] = &replacement
		for i := 0; i < 120 && f.run.pc == 2; i++ {
			step()
		}
		stats := w.aiActors.workLedgerStats
		if r.script != f.run || f.run.pc != 3 || e.floor != 3000 || w.countItem(e, paid.ID) != 0 ||
			e.char.Gold != f.gold-f.price || stats.Resumed != 1 {
			t.Fatal("replacement did not resume and advance the same flight with one debit")
		}
		want := ledgerPersonalFlights{Requests: 1, Replies: 1, Dispatched: 1, Paid: 1}
		m := stats.Model
		if f.run.flight != nil || m.FlightsPaid != 1 || m.FlightsAdvanced != 0 ||
			m.PersonalFlights != want || m.ForumFlights != (ledgerForumFlights{}) {
			t.Errorf("unexpected credit: paid=%d advanced=%d personal=%+v forum=%+v", m.FlightsPaid, m.FlightsAdvanced, m.PersonalFlights, m.ForumFlights)
		}
		if a.bank.supply != nil || a.bank.supplyMemory[a.key] != previous || w.aiActors.spotDiag["experience:unverified:unmatched_item"] != 1 ||
			len(w.aiActors.bbs.posts) != 1 || w.aiActors.bbs.posts[0] != post || post.Succeeded != 1 || post.Failed != 0 || post.Experience.Reliable {
			t.Error("replacement should leave the personal receipt and single witness unchanged")
		}
	})
}

func TestResidentSupplyFirstTrialFacts(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	checked := false
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		p.RunMinutes = 5
		runResidentLedgerFlightTo(t, w, e, now, p, 5000, true, false, func(q residentLedgerSupplyQuote) {
			l := e.aiActor.resident.workLedger
			b := l.block(q.fact.Work)
			if q.attempt == nil || q.fact.PersonalStep != "" || q.fact.PriorStep != "" || q.fact.ForumCaution != "" {
				t.Error("not a first trial")
				return
			}
			state := w.residentDecisionState(e)
			ranking := w.residentLedgerPlanRanking(e, state)
			facts, _ := w.residentLedgerPlanFacts(e, l, ranking, state)
			raw, err := json.Marshal(facts)
			if err != nil || len(facts.Supply) != 1 {
				t.Error("missing quote")
				return
			}
			f := facts.Supply[0].Resume
			if f == nil || f.Step != 3 || f.Floor != fishingVillage || f.Seconds <= 0 || f.Remaining != w.residentDiscretionaryGold(e)-q.fact.Gold || !strings.Contains(string(raw), "resumeCandidate") || !strings.Contains(string(raw), q.fact.Option) {
				t.Errorf("wrong model facts %s", raw)
				return
			}
			t.Logf("first trial %s", raw)
			if w.ledgerSupplyQuote(e, b, false).modelOption(b, 0).Resume != nil {
				t.Error("unsafe gap carried a resume candidate")
			}
			r := e.aiActor.resident
			id, until := r.lastScript, r.lastScriptUntil
			for _, other := range []bool{true, false} {
				if other {
					r.lastScript = "another-script"
				} else {
					r.lastScriptUntil = *now
				}
				facts, offers := w.residentLedgerPlanFacts(e, l, ranking, state)
				if len(facts.Supply) != 1 || facts.Supply[0].Failure != "stale_checkpoint" || facts.Supply[0].Resume != nil || len(offers) != 0 {
					t.Error("offered a purchase with no eligible return", other)
				}
				if w.applyResidentLedgerSupply(e, l, q, ranking[0], state) || r.sharedAssist != nil || q.attempt.bank.supply != nil {
					t.Error("old model reply launched a purchase", other)
				}
				r.lastScript, r.lastScriptUntil = id, until
			}
			run := b.checkpoint.run
			saved := run.expires
			run.expires = *now
			stale := w.ledgerSupplyQuote(e, b, true)
			if stale.attempt != nil || stale.fact.Option != "" || stale.fact.Failure != "stale_checkpoint" || stale.modelOption(b, 0).Resume != nil || q.sameGuide(stale) || w.applyResidentLedgerSupply(e, l, q, ranking[0], state) {
				t.Error("expired trial kept its credentials")
			}
			run.expires = saved
			replacement := *run
			b.checkpoint.run = &replacement
			if q.sameGuide(w.ledgerSupplyQuote(e, b, true)) || w.applyResidentLedgerSupply(e, l, q, ranking[0], state) {
				t.Error("replacement inherited reply")
			}
			b.checkpoint.run = run
			r.lastScriptUntil = now.Add(7 * time.Second)
			narrow := w.ledgerSupplyQuote(e, b, true)
			if hint := narrow.modelOption(b, w.residentDiscretionaryGold(e)).Resume; hint == nil || hint.Seconds != 7 || !q.sameGuide(narrow) {
				t.Error("cooldown missing from checkout window")
			}
			r.lastScriptUntil = until
			retry := b.RetryAfter
			b.RetryAfter = now.Add(12 * time.Second)
			current := w.ledgerSupplyQuote(e, b, true)
			if !q.sameGuide(current) || current.modelOption(b, w.residentDiscretionaryGold(e)).Resume.Seconds != 12 {
				t.Error("wrong block deadline")
			}
			b.RetryAfter = retry
			checked = true
		})
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("first trial incomplete")
	}
}

// Replay the scheduler at the cooldown boundary with the original block
// already observed. No quoted order may be executed by the observer.
func checkForumPriceRefresh(t *testing.T, w *World, e *entity, l *residentWorkLedger, b *residentWorkBlock, post *ResidentBBSPost, now *time.Time) {
	t.Helper()
	saved, since, initial, failed, gold := l.planner, b.Since, *now, post.Failed, e.char.Gold
	defer func() { l.planner = saved; b.Since = since; *now = initial; post.Failed = failed }()
	if b.forumRefresh == nil {
		t.Fatal("no refresh after disputed range widened")
	}
	b.Since = now.Add(-time.Minute)
	l.planner = residentLedgerPlanState{next: now.Add(residentLedgerPlanGap)}
	w.observeResidentLedgerPlanner(e, l, *now)
	if l.planner.events&ledgerPlanBlocked == 0 {
		t.Fatal("fixture missing first block")
	}
	l.planner.clearQueuedPlan()
	w.observeResidentLedgerPlanner(e, l, *now)
	if l.planner.events != 0 || b.forumRefresh.checked {
		t.Fatal("refresh before cooldown")
	}
	*now = l.planner.next
	// Exercise both the live report and a withdrawal before the retry.
	if !w.experienceLearningEnabled() {
		post.Failed = 2
	}
	w.observeResidentLedgerPlanner(e, l, *now)
	if !b.forumRefresh.checked || (l.planner.events == ledgerPlanForumRefresh) != (post.Failed == 0) {
		t.Fatalf("refresh events=%d failures=%d", l.planner.events, post.Failed)
	}
	if post.Failed == 0 {
		if w.ledgerDispatchEvents(e, l) != ledgerPlanBlocked {
			t.Fatal("fresh request lost")
		}
		// The forum is the only trigger. Withdrawal during the short
		// budget wait must suppress the request even when a slot opens.
		original, brain, at := l.planner, w.aiActors.brain, *now
		held := NewAIDialogue(ledgerPlannerTestModel{input: make(chan actorObservation, 1)}, 0, "", "").NewActorBrain()
		w.aiActors.brain = held
		for _, ring := range [][]time.Time{held.stallCalls[:], held.planningCalls[:]} {
			for i := range ring {
				ring[i] = now.Add(time.Second - aiModelWindow)
			}
		}
		w.stepResidentLedgerPlanner(e)
		if l.planner.gapRetry == nil || len(l.planner.gapRetry.gaps) != 0 {
			t.Fatal("expected forum-only budget wait")
		}
		post.Failed = 2
		*now = now.Add(time.Second)
		w.stepResidentLedgerPlanner(e)
		if l.planner.pending != nil || l.planner.events != 0 || held.stallCalls[len(held.stallCalls)-1].Equal(*now) {
			t.Fatal("withdrawn forum consumed slot")
		}
		l.planner, w.aiActors.brain, *now = original, brain, at
		l.planner.events |= ledgerPlanReview
		if w.ledgerDispatchEvents(e, l) != ledgerPlanReview || l.planner.events != ledgerPlanReview {
			t.Fatal("withdrawal did not preserve ordinary event")
		}
		l.planner.events = ledgerPlanForumRefresh
		l.planner.refresh = b.forumRefresh
		prior := w.aiActors.workLedgerStats.Model.Calls
		oldBrain := w.aiActors.brain
		w.aiActors.brain = NewAIDialogue(ledgerPlannerTestModel{input: make(chan actorObservation, 1)}, 0, "", "").NewActorBrain()
		w.stepResidentLedgerPlanner(e)
		w.aiActors.brain = oldBrain
		if l.planner.events != 0 || l.planner.pending != nil || w.aiActors.workLedgerStats.Model.Calls != prior {
			t.Fatal("withdrawn request consumed model call")
		}
	}
	l.planner.events = 0
	w.observeResidentLedgerPlanner(e, l, *now)
	if l.planner.events != 0 || e.char.Gold != gold || e.aiActor.resident.sharedAssist != nil {
		t.Fatal("repeated refresh or dispatched a stale order")
	}
}

func TestResidentSharedFlightWithoutDispatch(t *testing.T) {
	for _, mode := range []string{"keep", "withdrawn_after_reply"} {
		t.Run(mode, func(t *testing.T) {
			withSharedFlightGuide(t, 50, 5000, false, func(w *World, _, e *entity, now *time.Time, program *activities.Script) {
				f, option := prepareBlockedFlightChoice(t, w, e, now, program, 5000)
				l := e.aiActor.resident.workLedger
				choice := option
				want := ledgerForumFlights{Requests: 1, Replies: 1}
				if mode == "keep" {
					choice, want.Replies = "keep", 0
				}
				model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"` + choice + `"}`}
				m := &w.aiActors.workLedgerStats.Model
				acted := dispatchLedgerChoice(t, w, e, l, model, choice, func(q *residentLedgerPlanRequest) {
					if q.supply[option].fact.PriorStep == "" || m.ForumFlights != want {
						t.Fatalf("unexpected forum evidence or counters before recheck: %+v", m.ForumFlights)
					}
					if mode == "withdrawn_after_reply" {
						w.aiActors.bbs.posts[0].Failed = 2
					}
				})
				if acted || m.ForumFlights != want || m.Dispatched != 0 || m.FlightsPaid != 0 ||
					e.char.Gold != f.gold || f.run.pc != 2 || m.Kept != 1-want.Replies || m.StaleAfterCallback.SupplyQuote != want.Replies {
					t.Fatalf("unexpected outcome: forum=%+v keep=%d stale=%d", m.ForumFlights, m.Kept, m.StaleAfterCallback.SupplyQuote)
				}
			})
		})
	}
}

func TestResidentSharedFlightModelChoice(t *testing.T) {
	model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/supply/script:ledger-share-test"}`}
	checkSharedFlightModelChoice(t, model)
	select {
	case input := <-model.input:
		if input.LedgerPlanFacts == nil || len(input.LedgerPlanFacts.Supply) != 1 {
			t.Fatal("missing flight offer in model request")
		}
		f := input.LedgerPlanFacts.Supply[0]
		if f.Resume == nil || f.Resume.Overrun != nil || f.Resume.DeferredQuestSeconds <= f.Resume.Seconds {
			t.Fatalf("missing deferred quest estimate: %+v, options=%v", f.Resume, input.Options)
		}
		if !slices.Equal(input.Options, []string{"keep", f.Option}) || input.ScoredOptions != nil || len(input.LedgerPlanGaps) == 0 ||
			f.Resume == nil || f.Resume.Program != "ledger-share-test" || f.Resume.Step != 3 ||
			!strings.Contains(f.PriorStep, "待独立复验") || f.ForumCaution != "" ||
			f.TravelQuote.Destination != 5000 || f.TravelQuote.UnitGold != f.Gold || f.Count != 1 {
			t.Fatal("request lost the original step, witness status or current quote")
		}
	default:
		t.Fatal("flight bypassed the model")
	}
}

func checkSharedFlightModelChoice(t *testing.T, model DialogueModel) {
	t.Helper()
	withSharedFlightGuide(t, 50, 5000, false, func(w *World, a, b *entity, now *time.Time, program *activities.Script) {
		post := w.aiActors.bbs.posts[0]
		runResidentFlightChoice(t, w, b, now, program, 5000, true, false, "", nil, model, func(q residentLedgerSupplyQuote) {
			if q.attempt == nil || q.attempt.source != "shared" || q.attempt.post != post.ID || post.Succeeded != 1 || post.Experience.Reliable {
				t.Fatal("expected the first resident's unconfirmed guide")
			}
		})
		finishExperienceIntegrationFlight(w, b, now)
		if got := w.aiActors.workLedgerStats.Model.ForumFlights; got != (ledgerForumFlights{Requests: 1, Replies: 1, Dispatched: 1, Paid: 1, Advanced: 1, Promoted: 1}) {
			t.Errorf("shared flight did not promote its own guide exactly once: %+v", got)
		}
		if len(w.aiActors.bbs.posts) != 1 || post.Succeeded != 2 || !post.Experience.Reliable ||
			w.aiActors.spotDiag["experience:shared:good"] != 1 || w.aiActors.workLedgerStats.Model.SuppliesBought != 1 {
			t.Fatal("second resident did not confirm the shared guide exactly once")
		}
	})
}

func dispatchSharedFlight(t *testing.T, w *World, e *entity, l *residentWorkLedger, model DialogueModel, option string) bool {
	t.Helper()
	return dispatchLedgerChoice(t, w, e, l, model, option, nil)
}

// The fixture runs inside World.Do. Wait for the planner to post its
// callback before draining the inbox on the world goroutine.
func dispatchLedgerChoice(t *testing.T, w *World, e *entity, l *residentWorkLedger, model DialogueModel, option string, beforeApply func(*residentLedgerPlanRequest)) bool {
	t.Helper()
	// The first resident enabled planning without a brain. Start this
	// controlled request after the simulated retry gate opens.
	l.planner.next = w.now()
	l.planner.queue(ledgerPlanBlocked, w.now())
	if key, ok := strings.CutPrefix(option, "action/supply/"); ok {
		if b := l.block(key); b != nil && b.checkpoint != nil {
			// This controlled request explicitly simulates the selected block,
			// not a life event that happens to see an older interruption.
			l.planner.triggers = map[string]ledgerGapIdentity{key: ledgerGapOf(b)}
		}
	}
	return dispatchQueuedLedgerChoice(t, w, e, l, model, option, beforeApply)
}

func dispatchQueuedLedgerChoice(t *testing.T, w *World, e *entity, l *residentWorkLedger, model DialogueModel, option string, beforeApply func(*residentLedgerPlanRequest)) bool {
	t.Helper()
	brain := NewAIDialogue(model, fishingVillage, "", "").NewActorBrain()
	previous := w.aiActors.brain
	w.UseAIActorBrain(brain)
	defer w.UseAIActorBrain(previous)

	gold := e.char.Gold
	stats := &w.aiActors.workLedgerStats.Model
	calls, blocked, dispatched := stats.Calls, stats.Blocked, stats.Dispatched
	if w.stepResidentLedgerPlanner(e) || l.planner.pending == nil || stats.Calls != calls+1 || stats.Blocked != blocked+1 {
		t.Errorf("expected one pending blocked planner request, calls=%d blocked=%d budget=%d pending=%t", stats.Calls, stats.Blocked, stats.Budget, l.planner.pending != nil)
		return false
	}
	q := l.planner.pending
	select {
	case brain.decisions <- struct{}{}:
		<-brain.decisions
	case <-time.After(10 * time.Second):
		t.Error("planner did not release the decision slot")
		return false
	}
	if q.replied || stats.Dispatched != dispatched || e.char.Gold != gold {
		t.Error("planner acted before the world callback")
		return false
	}
	w.drain()
	if !q.replied || q.reply != option || e.char.Gold != gold || stats.Dispatched != dispatched {
		t.Error("callback did not return the selected offer for revalidation")
		return false
	}
	if beforeApply != nil {
		beforeApply(q)
	}
	acted := w.stepResidentLedgerPlanner(e)
	want := dispatched
	if acted {
		want++
	}
	if l.planner.pending != nil || stats.Dispatched != want {
		t.Error("planner did not settle the reply with the expected dispatch count")
	}
	return acted
}

func TestResidentSupplyCommonForumFare(t *testing.T) {
	t.Setenv("STONEAGE_AI_LEDGER_MODEL", "on")
	w, _, _ := setup(t)
	checked := false
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		p.RunMinutes = 5
		runResidentLedgerFlightTo(t, w, e, now, p, 5000, true, false, func(q residentLedgerSupplyQuote) {
			if q.attempt == nil || q.fact.ForumFareWarning != "" {
				t.Error("expected fresh supply")
				return
			}
			b := e.aiActor.resident.workLedger.block(q.fact.Work)
			other := *p
			other.ID += "-other"
			w.aiActors.scripts[other.ID] = &other
			defer delete(w.aiActors.scripts, other.ID)
			k := q.attempt.key
			k.Program, k.Revision = other.ID, residentSupplyRevision(&other)
			price := q.fact.Gold
			post := &ResidentBBSPost{ID: 17, Board: residentExperienceBoard, AuthorName: "private-author", Created: now.Unix(), Succeeded: 1, Experience: &residentSupplyExperiencePost{Key: k, MinCost: price - 1, MaxCost: price}}
			board := w.aiActors.bbs
			saved := board.posts
			defer func() { board.posts = saved }()
			board.posts = []*ResidentBBSPost{post}
			quote := func() residentLedgerSupplyQuote { return w.ledgerSupplyQuote(e, b, true) }
			fresh := quote()
			var native assistHelpFacts
			w.nativeTravelKnowledge(&native, e, q.remedy.supplyLine(), 1, 0)
			raw, err := json.Marshal(fresh.modelOption(b, w.residentDiscretionaryGold(e)))
			if err != nil || native.ForumFareWarning == "" || fresh.fact.ForumFareWarning != native.ForumFareWarning || !strings.Contains(string(raw), native.ForumFareWarning) || strings.Contains(string(raw), "private-author") {
				t.Errorf("inconsistent fare notice %s", raw)
			}
			baseline := fresh.fact
			baseline.ForumFareWarning = ""
			if baseline != q.fact || fresh.attempt == nil || fresh.attempt.post != 0 {
				t.Error("cross-script warning changed decision facts or earned credit")
			}
			valid := func(order residentLedgerSupplyQuote) bool {
				a := order.attempt
				previous := a.bank.supply
				a.bank.supply = a
				defer func() { a.bank.supply = previous }()
				return w.validLedgerCheckout(e, order.checkoutLine(e.floor))
			}
			if valid(q) || !valid(fresh) {
				t.Error("new warning not bound to checkout")
			}
			post.Created = now.Add(-residentBBSFresh).Unix()
			if quote().fact != q.fact || valid(fresh) {
				t.Error("expired warning retained")
			}
			post.Created = now.Unix()
			post.Experience.MinCost = price
			post.Experience.Reliable = true
			post.Succeeded = 2
			previous := board.experienceWitnesses
			defer func() { board.experienceWitnesses = previous }()
			witnesses := map[string]string{"private-a": ResidentBBSResultGood, e.aiActor.key: ResidentBBSResultGood}
			board.experienceWitnesses = map[int]map[string]string{post.ID: witnesses}
			if quote().fact != q.fact {
				t.Error("resident counted own receipt as independent")
			}
			witnesses["private-b"] = ResidentBBSResultGood
			peer := quote()
			raw, err = json.Marshal(peer.modelOption(b, w.residentDiscretionaryGold(e)))
			if err != nil || !strings.Contains(string(raw), forumFeatherUseNote) || strings.Contains(string(raw), "private-") || !w.nativeTravelKnowledge(&native, e, q.remedy.supplyLine(), 1, 0) {
				t.Error("missing shared consumption evidence or leaked identity")
			}
			clean := peer.fact
			clean.ForumFeatherUse = ""
			if clean != q.fact || peer.attempt == nil || peer.attempt.post != 0 || peer.attempt.source != "exploration" || w.revisitableSupply(peer) || valid(q) || !valid(peer) {
				t.Error("cross-script evidence affected authorization, attribution or checkout")
			}
			post.Failed = 1
			if quote().fact != q.fact || valid(peer) {
				t.Error("disputed evidence retained")
			}
			post.Failed = 0
			delete(witnesses, "private-b")
			if quote().fact != q.fact || valid(peer) {
				t.Error("lost independent witness")
			}
			witnesses["private-b"] = ResidentBBSResultGood
			board.posts = saved
			if valid(peer) {
				t.Error("withdrawn evidence accepted at checkout")
			}
			if quote().fact != q.fact {
				t.Error("withdrawn warning retained")
			}
			checked = true
		})
	})
	if !checked {
		t.Fatal("missing planner observation")
	}
}

func TestResidentSharedFlightAttribution(t *testing.T) {
	for _, mode := range []string{"corroborated", "different-price", "withdrawn"} {
		t.Run(mode, func(t *testing.T) {
			withSharedFlightGuide(t, 50, 5000, false, func(w *World, _, b *entity, now *time.Time, program *activities.Script) {
				post := w.aiActors.bbs.posts[0]
				var want ledgerForumFlights
				switch mode {
				case "corroborated":
					w.aiActors.bbs.experienceWitnesses[post.ID]["another-witness"] = ResidentBBSResultGood
					post.Succeeded, post.Experience.Reliable = 2, true
					want = ledgerForumFlights{Requests: 1, Replies: 1, Dispatched: 1, Paid: 1, Advanced: 1}
				case "different-price":
					post.Experience.MaxCost++
				case "withdrawn":
					post.Failed = 2
				}
				model := ledgerPlannerTestModel{input: make(chan actorObservation, 1), reply: `{"goal":"action/supply/script:ledger-share-test"}`}
				runResidentFlightChoice(t, w, b, now, program, 5000, true, false, "", nil, model, func(q residentLedgerSupplyQuote) {
					if (q.fact.PriorStep != "") != (want.Paid == 1) || (q.fact.ForumCaution != "") != (want.Paid == 0) {
						t.Fatal("unexpected guide status")
					}
				})
				stats := w.aiActors.workLedgerStats.Model
				if stats.FlightsAdvanced != 1 || stats.ForumFlights != want || stats.PersonalFlights != (ledgerPersonalFlights{}) {
					t.Errorf("advanced=%d shared=%+v want=%+v personal=%+v", stats.FlightsAdvanced, stats.ForumFlights, want, stats.PersonalFlights)
				}
			})
		})
	}
}

func TestResidentLedgerQuestWindow(t *testing.T) {
	facts := residentLedgerPlanningFacts{Supply: []residentSupplyOption{
		{residentLedgerSupplyFact: residentLedgerSupplyFact{Option: "pay"}, Resume: &residentSupplyResumeFact{Seconds: 60}},
		{residentLedgerSupplyFact: residentLedgerSupplyFact{Option: "other"}, Resume: &residentSupplyResumeFact{Seconds: 90}},
		{Resume: &residentSupplyResumeFact{Seconds: 5}},
		{},
	}}
	for _, bid := range []residentBid{
		{Goal: "quest", Quest: "short", questSeconds: 59},
		{Goal: "quest", Quest: "unknown"},
		{Goal: "script", Quest: "not-a-quest", questSeconds: 120},
	} {
		facts.compareQuestWindow(bid)
		if facts.Supply[0].Resume.Overrun != nil {
			t.Fatal("spurious overrun")
		}
	}
	facts.compareQuestWindow(residentBid{Goal: "quest", Quest: "timed", questSeconds: 60})
	got := facts.Supply[0].Resume.Overrun
	if got == nil || got.Option != "action/quest/timed/" || got.Seconds != 60 || facts.Supply[1].Resume.Overrun != nil || facts.Supply[2].Resume.Overrun != nil {
		t.Fatal("estimate not scoped to the matching window")
	}
}

func TestResidentLedgerFlightFocus(t *testing.T) {
	withSharedFlightGuide(t, 50, 5000, false, func(w *World, _, b *entity, now *time.Time, program *activities.Script) {
		runResidentLedgerFlightPlan(t, w, b, now, program, 5000, true, false, "", nil, func(offer residentLedgerSupplyQuote) {
			l := b.aiActor.resident.workLedger
			post := w.aiActors.bbs.posts[0]
			for _, mode := range []string{"review", "short", "other-shop", "price", "reliable", "extra", "other-gap", "no-window", "no-trial", "focused"} {
				f := offer.modelOption(l.block(offer.fact.Work), w.residentDiscretionaryGold(b))
				q := residentLedgerPlanRequest{blocked: true, floor: b.floor, options: []string{"keep", f.Option, "action/quest/adult-rite/"}}
				facts := &residentLedgerPlanningFacts{Supply: []residentSupplyOption{f}}
				input := actorObservation{LedgerPlanFacts: facts, ScoredOptions: new([13]residentBid)}
				bid := residentBid{Goal: "quest", Quest: "adult-rite", questSeconds: 686}
				testOffer := offer
				switch mode {
				case "review":
					q.blocked = false
				case "short":
					bid.questSeconds = 10
				case "other-shop":
					q.floor++
				case "price":
					facts.Supply[0].ForumFareWarning = "异价"
				case "reliable":
					post.Experience.Reliable = true
				case "extra":
					q.options = append(q.options, "wish/test")
				case "other-gap":
					facts.Supply = append(facts.Supply, residentSupplyOption{})
				case "no-window":
					f.Resume.Seconds = 0
				case "no-trial":
					testOffer.attempt = nil
				}
				q.supply = map[string]residentLedgerSupplyQuote{f.Option: testOffer}
				facts.compareQuestWindow(bid)
				w.focusLedgerFlight(&q, &input)
				post.Experience.Reliable = false
				if mode != "focused" {
					if len(q.options) < 3 || input.ScoredOptions == nil || f.Resume.DeferredQuestSeconds != 0 {
						t.Errorf("suppressed alternative: %s", mode)
					}
					continue
				}
				if len(q.options) != 2 || f.Resume.DeferredQuestSeconds != 686 {
					t.Fatal("missing focused decision")
				}
				gold := b.char.Gold
				for _, q.reply = range []string{"keep", "action/quest/adult-rite/"} {
					if w.applyResidentLedgerPlan(b, l, &q) || b.char.Gold != gold || b.aiActor.resident.sharedAssist != nil || offer.attempt.bank.supply != nil {
						t.Fatal("decline or unavailable action started payment")
					}
				}
			}
		})
	})
}
