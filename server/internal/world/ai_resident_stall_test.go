package world

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type residentStallModel chan loreRequest

func (m residentStallModel) Reply(ctx context.Context, instructions, input string) (string, error) {
	ReportDialogueTokenUsage(ctx, 136, 26)
	m <- loreRequest{instructions, input}
	return `{"goal":"explore","diagnosis":"入口与落点在两个区域","proposal":{"kind":"knowledge","scope":"携带晶石","evidence":"附近已核实出口不可达","change":"记录已核实的村内公共道路绕行条件","acceptance":"穿过原生出口且保留晶石"}}`, nil
}

func TestResidentStallReviewsRealAttemptsAndStoresProposal(t *testing.T) {
	w, _, _ := setup(t)
	model := make(residentStallModel, 2)
	const failure = "找不到可达且适级的练级区"
	var actor, peer *entity
	var now time.Time
	local := residentStallAttempt{Direction: "就近找练级点", Result: "85 步搜索失败"}
	native := residentStallAttempt{Direction: "评估原生跨图路线", Result: "达那区域入口不连通"}
	w.Do(func() {
		ctx := t.Context()
		w.UseAIDialogue(ctx)
		if err := w.LoadAIActors(ctx, 1, 2); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
		w.RecordAIHistory = true
		now = w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		actor = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 498, 165)
		peer = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 300, 499, 165)
		actor.setEventNow(31)
		actor.inv[data.EquipSlots] = w.newItem(w.game.Items[2517])

		for range residentStallAttempts + 1 {
			now = now.Add(20 * time.Second)
			w.noteResidentStall(actor, failure, local)
			w.noteResidentStall(peer, failure, local, native)
			w.reviewResidentStall(actor, now)
		}
		for i := range residentStallAttempts {
			w.noteResidentStall(actor, failure, residentStallAttempt{Direction: local.Direction, Result: fmt.Sprintf("同一区域本次未通过条件%d", i)})
		}
		if w.aiActors.modelDecisions != 0 || actor.aiActor.resident.stall.count != 1 {
			t.Error("repeating one direction with different results must still count as one attempt")
			return
		}
		w.noteResidentStall(actor, failure, local)
		actor.x += 9
		w.noteResidentStall(actor, failure, native)
		if actor.aiActor.resident.stall.count != 2 {
			t.Fatal("walking without experience erased the failure history")
		}
		for i := 2; i < residentStallAttempts-1; i++ {
			w.noteResidentStall(actor, failure, residentStallAttempt{Direction: fmt.Sprintf("检查路线 %d", i), Result: "入口不可达"})
		}
		w.reviewResidentStall(actor, now)
		if w.aiActors.modelDecisions != 0 {
			t.Fatal("24 checks without an exhaustive sweep must keep the diagnosis local")
		}
		w.noteResidentStall(actor, failure, residentStallAttempt{Direction: "最后候选区域", Result: "入口不可达"})
		training := &actor.aiActor.resident.training
		training.fordePractice = &residentFordePractice{
			door: aiWaypoint{exitFloor: actor.floor}, until: now.Add(time.Minute),
		}
		w.reviewResidentStall(actor, now)
		if actor.aiActor.planning || w.aiActors.modelDecisions != 0 ||
			actor.aiActor.resident.stall.count != residentStallAttempts || trainingWaitStatus(actor, now) != nil {
			t.Fatal("the native recovery should hide stale waiting status and defer diagnosis without losing evidence")
		}
		training.fordePractice.until = now
		if trainingWaitStatus(actor, now) == nil {
			t.Fatal("an expired recovery must expose the same remaining stall")
		}
		peer.aiActor.resident.stall.exhausted = true
		if !w.residentStallFacts(peer, peer.aiActor.resident.stall).OptionsExhausted {
			t.Error("the model facts must preserve an exhaustive native check")
		}
		w.reviewResidentStall(actor, now)
		w.reviewResidentStall(actor, now)
		if w.aiActors.modelDecisions != 1 {
			t.Fatalf("expected one decision at the threshold, got %d", w.aiActors.modelDecisions)
		}
	})
	select {
	case request := <-model:
		if !strings.Contains(request.input, local.Result) || !strings.Contains(request.input, native.Result) ||
			!strings.Contains(request.input, "assistChecks") || !strings.Contains(request.input, "five-brothers") ||
			!strings.Contains(request.input, "recallBlockers") || !strings.Contains(request.input, `"optionsExhausted":false`) ||
			!strings.Contains(request.input, "preserve-quest-items") || !strings.Contains(request.input, "find-native-training") ||
			!strings.Contains(request.input, "trainingChecks") || !strings.Contains(request.input, "petAcquisition") || !strings.Contains(request.input, "battleRisk") ||
			!strings.Contains(request.instructions, "acceptance") {
			t.Fatal("missing observed failure and proposal criteria")
		}
		if strings.Contains(request.instructions, "库塔伊洞窟") ||
			!strings.Contains(request.instructions, "人物倒下会扣魅力") ||
			!strings.Contains(request.instructions, "忠诚修正值") ||
			!strings.Contains(request.instructions, "6 楼 28–30") ||
			!strings.Contains(request.instructions, "已有失败且条件未变时不要重试") {
			t.Fatal("stall review should retain the applicable game rules without the full training guide")
		}
		if len(request.instructions) >= len(AIActorPlanPrompt)/2 {
			t.Fatalf("stall instructions use %d bytes; general plan uses %d", len(request.instructions), len(AIActorPlanPrompt))
		}
		t.Logf("stall instructions use %d bytes; general plan uses %d before its stall-specific instructions", len(request.instructions), len(AIActorPlanPrompt))
	case <-time.After(2 * time.Second):
		t.Fatal("model did not receive the diagnosis request")
	}
	waitActorCondition(t, w, func() bool {
		return !actor.aiActor.planning && len(w.aiActors.brain.decisions) == 0
	})
	w.Do(func() {
		if w.aiActors.stallModelDecisions != 1 || w.aiActors.stallModelMetered != 1 ||
			w.aiActors.stallModelInput != 136 || w.aiActors.stallModelOutput != 26 {
			t.Fatal("provider usage was not counted once for the completed stall request")
		}
		var diagnosed, proposed bool
		for _, event := range actor.aiActor.history {
			diagnosed = diagnosed || event.Kind == "脱困排查"
			proposed = proposed || event.Kind == "脱困改进建议" && strings.Contains(event.Text, "knowledge") && strings.Contains(event.Text, "携带晶石") && strings.Contains(event.Text, "附近已核实出口不可达") && strings.Contains(event.Text, "穿过原生出口且保留晶石")
		}
		if !diagnosed || !proposed {
			t.Fatalf("missing model diagnosis and proposal: %v", actor.aiActor.history)
		}
		r := actor.aiActor.resident
		actor.char.Exp++
		w.reviewResidentStall(actor, now)
		if r.stall.count != 0 || w.aiActors.modelDecisions != 1 {
			t.Fatal("experience gain did not reset the stall")
		}
		w.reviewResidentStall(peer, now)
		if w.aiActors.modelDecisions != 1 ||
			!peer.aiActor.resident.stall.nextReview.Equal(now.Add(residentStallReviewGap)) {
			t.Fatal("the same cause in the same area must share the existing review")
		}
	})
}

func TestResidentFordeGatherKeepsPendingStallEvidence(t *testing.T) {
	now := time.Now()
	stall := residentStall{
		key:         residentStallKey{Kind: residentTrainingRouteStall, Floor: 5000},
		lastAttempt: now,
		attempts: [residentStallAttempts]residentStallAttempt{
			{Direction: "就近找练级点", Result: "现役战力无法通过"},
			{Direction: "核对现有安全替代", Result: "等待队友会合"},
		},
		count: 2,
	}
	resident := &aiResident{stall: stall, fordeGather: &residentFordeGather{until: now.Add(time.Second)}}
	actor := &entity{floor: 5000, aiActor: &aiActorProfile{resident: resident}}
	if trainingWaitStatus(actor, now) != nil || !residentTrainingRecoveryActive(actor, now) {
		t.Error("an accepted rendezvous should own the pending recovery window")
	}
	after := now.Add(time.Second)
	status := trainingWaitStatus(actor, after)
	if residentTrainingRecoveryActive(actor, after) || status == nil || !slices.Equal(status.Checks, stall.attempts[:stall.count]) {
		t.Error("failed attempts should become available again after the rendezvous deadline")
	}
}

func TestResidentLowYieldUsesOnlyStructuredStallReview(t *testing.T) {
	w, _, _ := setup(t)
	model := make(residentStallModel, 4)
	w.Do(func() {
		ctx := t.Context()
		w.UseAIDialogue(ctx)
		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 119, 660)
		r := p.resident
		r.training.latest = &residentTrainingScore{Elapsed: 3, Dry: true, Defeats: 2, PetDowns: 1}
		r.defeats = 2
		for range 6 {
			now = now.Add(40 * time.Second)
			r.intent, r.nextIntent, r.returning = residentIntent{}, time.Time{}, false
			w.chooseResidentIntent(e)
			if !r.nextIntent.After(now) {
				t.Error("the rule planner should run at each scheduled decision")
			}
		}
		if w.aiActors.ruleDecisions == 0 || w.aiActors.modelDecisions != 0 {
			t.Errorf("ranking should continue without replaying the same failed sample to the model: rules=%d models=%d",
				w.aiActors.ruleDecisions, w.aiActors.modelDecisions)
			return
		}
		nearby := residentStallAttempt{Direction: "就近找练级点", Result: "附近没有通过原生安全和收益检查的练级区"}
		further := residentStallAttempt{Direction: "评估原生跨图路线", Result: "没有可执行的原生续程"}
		w.noteResidentStall(e, residentTrainingRouteStall, nearby, further)
		w.reviewResidentStall(e, now)
		if w.aiActors.modelDecisions != 0 {
			t.Error("two unresolved directions should be kept in the native planner")
			return
		}
		for range 4 {
			now = now.Add(35 * time.Second)
			w.noteResidentStall(e, residentTrainingRouteStall, nearby)
		}
		r.stall.exhausted = true
		w.reviewResidentStall(e, now)
		w.reviewResidentStall(e, now)
		if w.aiActors.stallModelDecisions != 1 || w.aiActors.modelDecisions != 1 {
			t.Error("a confirmed exhausted case should receive one metered stall review")
		}
	})

	select {
	case request := <-model:
		if !strings.Contains(request.instructions, "recentTraining") ||
			!strings.Contains(request.input, `"recentTraining":{"minutes":3,"experience":0,"defeats":2,"petDowns":1,"noExperience":true}`) ||
			!strings.Contains(request.input, `"optionsExhausted":true`) {
			t.Fatal("the qualified request must carry the actual training evidence and exhaustion")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the confirmed stall did not reach the model")
	}
}

func TestResidentKeepsNativeRecoveryWhenStallReplyArrivesLate(t *testing.T) {
	w, _, _ := setup(t)
	model := make(pendingDialogueModel, 1)
	var actor *entity
	w.Do(func() {
		ctx := t.Context()
		w.UseAIDialogue(ctx)
		if err := w.LoadAIActors(ctx, 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
		w.aiActors.nextTick = w.now().Add(time.Hour)
		actor = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 498, 165)
		for i := range residentStallAttempts {
			w.noteResidentStall(actor, residentTrainingRouteStall,
				residentStallAttempt{Direction: fmt.Sprintf("检查方向 %d", i), Result: "无原生出口"})
		}
		w.reviewResidentStall(actor, w.now())
	})
	select {
	case call := <-model:
		w.Do(func() {
			actor.aiActor.resident.supportAssembly = &residentSupportAssembly{
				floor: actor.floor, until: w.now().Add(time.Minute),
			}
		})
		call.reply <- `{"goal":"rest","diagnosis":"尝试回村补给"}`
	case <-time.After(2 * time.Second):
		t.Fatal("the stall diagnosis was not requested")
	}
	waitActorCondition(t, w, func() bool { return !actor.aiActor.planning })
	w.Do(func() {
		r := actor.aiActor.resident
		if r.returning || r.intent.Goal == "rest" || w.aiActors.acceptedModelDecisions != 0 {
			t.Fatal("a reply about an old stall should not override the native recovery already underway")
		}
	})
}

func TestResidentStallIncludesEarlierNativeQuestStage(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 31702, 43, 42)
		e.char.Level, e.char.HP = 57, -1
		e.setEventNow(28)
		e.inv[data.EquipSlots] = w.newItem(game.Items[2507])

		const id = playerQuestPrefix + "five-brothers"
		findQuest := func() (proto.AssistScript, int) {
			facts := w.residentStallFacts(e, residentStall{})
			index := slices.IndexFunc(facts.AssistChecks, func(entry proto.AssistScript) bool {
				return entry.ID == id
			})
			if index < 0 {
				return proto.AssistScript{}, len(facts.AssistChecks)
			}
			return facts.AssistChecks[index], len(facts.AssistChecks)
		}
		quest, count := findQuest()
		if quest.ID != id || !strings.Contains(quest.Purpose, "第二题") || count > 3 {
			t.Errorf("expected the next native question in the bounded stall checks, got %+v (%d checks)", quest, count)
		}

		e.clearEventNow(28)
		if idle, _ := findQuest(); idle.ID != "" {
			t.Error("holding the first answer alone must not count as an active quest")
		}
		e.setEventNow(28)
		e.setEventDone(31)
		if complete, _ := findQuest(); complete.ID != "" {
			t.Error("completed native quest must not be proposed again")
		}
	})
}
