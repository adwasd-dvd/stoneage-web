package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentTransferQuest(t *testing.T) {
	t.Run("arrival", func(t *testing.T) { testResidentTransfer(t, "") })
	t.Run("first leg loss", func(t *testing.T) { testResidentTransfer(t, assistReasonBattleLost) })
	t.Run("gate closed", func(t *testing.T) { testResidentTransfer(t, assistReasonWarpTime) })
}
func testResidentTransfer(t *testing.T, pause assistTaskReason) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, _ := setupQuestChains(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 3000, 90, 95)
		e.char.Level, e.char.MP, e.char.Gold = 42, 100, 15000
		e.noenemy = 1 << 30
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 42, 10000
		prepareNamidaTeam(w, e, pet)
		item := w.newItem(w.game.Items[18546])
		e.inv[data.EquipSlots] = item
		if g, _ := w.residentTransferOffer(e, w.residentDecisionState(e)); g != nil {
			t.Error("transfer without active objective")
		}
		e.setEventNow(6)
		state := w.residentDecisionState(e)
		grant, rate := w.residentTransferOffer(e, state)
		if grant == nil || grant.objective != "goaya" || rate <= 0 {
			t.Error("missing goaya transfer")
			return
		}
		t.Log(grant.first.Title, grant.last.Title, grant.objective, rate)
		plan := w.previewAssistScriptParts(e, []string{grant.first.ID, grant.last.ID})
		if plan.Gap != "" || !w.transferEntriesReachable(e, plan) {
			t.Errorf("unreachable transfer %s, segments=%v", plan.Gap, plan.segments)
			return
		}
		ranking := w.rankResidentActions(e, state)
		var chosen residentBid
		for _, b := range ranking {
			if b.Goal == "script" {
				chosen = b
				break
			}
		}
		if chosen.transfer == nil {
			t.Errorf("ranking: %+v", chosen)
			return
		}
		reject := func(label string) {
			if w.runResidentScoredAction(e, chosen) || e.assistTask != nil || e.aiActor.resident.sharedAssist != nil || e.inv[data.EquipSlots] != item || e.char.Gold != 15000 || e.floor != 3000 {
				t.Errorf("accepted %s", label)
			}
		}
		expiry := chosen.transfer.until
		chosen.transfer.until = w.now()
		reject("expired")
		chosen.transfer.until = expiry
		saved := e.char.EndEvents
		e.setEventDone(6)
		reject("completed quest")
		e.char.EndEvents = saved
		route := w.importedAssistRoutes[grant.last.ID]
		route.verifiedWalk = false
		w.importedAssistRoutes[grant.last.ID] = route
		reject("revoked leg")
		route.verifiedWalk = true
		route.script.TravelBudget = 100
		w.importedAssistRoutes[grant.last.ID] = route
		reject("paid leg")
		route.script.TravelBudget = 0
		w.setResidentIntentRanking(e, "script", chosen.Reason, ranking, &state)
		if !w.stepResidentSelectedSkill(e) || e.aiActor.resident.sharedAssist == nil {
			t.Error("dispatch failed")
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		r := e.aiActor.resident
		run := r.sharedAssist
		if run.id != chosen.Script || residentSavedInventory(e)[data.EquipSlots] != item || w.residentCurrentWork(e).Key != "quest:goaya" {
			t.Error("wrong owner, equipment or work key")
		}

		w.observeResidentWorkLedger(e)
		w.observeResidentWorkLedger(e)
		if pause != "" {
			w.EnableResidentLedgerModel()
			r.workLedger.planner.assist = run
			if pause == assistReasonBattleLost {
				r.defeats = 2
				r.returning = true
			}
			if pause == assistReasonBattleLost {
				var loss residentTrainingScore
				loss.battle(0, 0, 0, "win", true)
				w.chargeResidentBattleLoss(e, loss)
			} else {
				w.pausePlayerAssistTaskFor(e, pause, "中断")
			}
			w.stepResidentSharedAssist(e)
			w.observeResidentWorkLedger(e)
			x := r.workLedger.find(residentTierShort, "quest:goaya")
			if pause == assistReasonWarpTime {
				if r.workLedger.planner.assist != nil || r.workLedger.planner.recentFailure != "" || w.aiActors.workLedgerStats.Model.AssistFailed != 0 || x == nil || x.Failures != 0 || x.Status != residentWorkPaused || r.sharedAssist != nil || e.inv[data.EquipSlots] != item {
					t.Errorf("unsettled gate pause %+v", x)
				}
				return
			}
			if r.workLedger.planner.assist != nil || r.workLedger.planner.recentFailure == "" || w.aiActors.workLedgerStats.Model.AssistFailed != 1 || x == nil || x.Failures != 1 || x.Status != residentWorkWaiting || r.workLedger.block("quest:goaya") == nil || r.lastScript != grant.first.ID || r.sharedAssist != nil || e.inv[data.EquipSlots] != item || e.eventDone(6) {
				t.Errorf("loss not handed back: entry=%+v last=%s", x, r.lastScript)
			}
			return
		}
		for range 10000 {
			if r.sharedAssist == nil {
				break
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if e.fight != nil {
				stepNamidaTrip(w, e)
				continue
			}
			w.tickPlayerAssistTasks()
			w.stepResidentSharedAssist(e)
		}
		if e.floor != 4000 || r.sharedAssist != nil || e.char.Gold != 15000 || e.inv[data.EquipSlots] != item || residentSelectedBid(r.intent).Quest != "goaya" || e.eventDone(6) || !w.stepResidentSelectedSkill(e) {
			t.Errorf("floor=%d at=%d,%d state=%+v selected=%+v", e.floor, e.x, e.y, run.task.result(), residentSelectedBid(r.intent))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
