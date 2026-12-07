package world

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

type actorBrainRecorder chan loreRequest

func (m actorBrainRecorder) Reply(_ context.Context, instructions, input string) (string, error) {
	m <- loreRequest{instructions, input}
	if instructions == AIActorPlanPrompt {
		return `{"goal":"train"}`, nil
	}
	return `{"reply":"我们一起打同一个目标。","tactic":"focus"}`, nil
}

func waitActorCondition(t *testing.T, w *World, condition func() bool) {
	t.Helper()
	for until := time.Now().Add(2 * time.Second); time.Now().Before(until); {
		var done bool
		w.Do(func() { done = condition() })
		if done {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("actor state did not update")
}

func TestAIActorModelGoalAndOwnerTactics(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	ownerChar := newChar(t, db, "brainowner", h.Floor, h.X, h.Y)
	guestChar := newChar(t, db, "brainguest", h.Floor, h.X, h.Y)
	ownerClient, guestClient := &fakeClient{}, &fakeClient{}
	w.Enter(ownerChar, ownerClient)
	w.Enter(guestChar, guestClient)
	model := make(actorBrainRecorder, 4)
	var profile *aiActorProfile
	var initErr error
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w.Do(func() {
		w.UseAIDialogue(ctx)
		initErr = w.LoadAIActors(ctx, 1, 2)
		if initErr != nil {
			return
		}
		w.UseAIActorBrain(NewAIDialogue(model, h.Floor, "probe", "").NewActorBrain())
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		profile = w.aiActors.profiles[0]
		actor := w.spawnAIActor(profile, w.players[int(ownerChar.ID)], 1)
		if actor != nil {
			w.planAIActor(actor, "练级异常")
		}
	})
	if initErr != nil || profile == nil {
		t.Fatalf("failed to load AI actors: %v", initErr)
	}
	readRequest := func() loreRequest {
		t.Helper()
		select {
		case req := <-model:
			return req
		case <-time.After(2 * time.Second):
			t.Fatal("missing model request")
			return loreRequest{}
		}
	}
	req := readRequest()
	if !strings.Contains(req.input, "trainingAreaNearby") || !strings.Contains(req.input, profile.char.Name) {
		t.Fatalf("model missing world observation: %s", req.input)
	}
	if !strings.Contains(req.instructions, "柯奥山的小洞窟（龟洞）") || !strings.Contains(req.instructions, "涛之圣石") {
		t.Fatal("model did not receive the shared training guide")
	}
	waitActorCondition(t, w, func() bool { return profile.goal == "train" })

	name := profile.char.Name
	ownerID, guestID := int(ownerChar.ID), int(guestChar.ID)
	w.Chat(ownerID, "near", "/companion", 0, 1)
	w.Chat(guestID, "near", "/tell "+name+" 以后都集火", 0, 1)
	if req := readRequest(); strings.Contains(req.instructions, "这是你的队长") {
		t.Fatal("guest gained companion command authority")
	}
	waitActorCondition(t, w, func() bool { return !profile.chatting })
	w.Do(func() {
		if profile.tactic != "balanced" || profile.owner != w.players[ownerID] {
			t.Error("guest changed the companion tactic")
		}
		profile.nextChat = time.Time{}
	})
	w.Chat(ownerID, "near", "/tell "+name+" 集火我攻击的目标", 0, 1)
	if req := readRequest(); !strings.Contains(req.instructions, "这是你的队长") {
		t.Fatal("owner could not instruct the companion")
	}
	waitActorCondition(t, w, func() bool { return profile.tactic == "focus" })

	w.Do(func() {
		a, p := profile.entity, w.players[ownerID]
		arena := battle.New(w.rnd)
		for _, f := range []*battle.Fighter{
			{Slot: 0, HP: 100}, {Slot: 1, HP: 100}, {Slot: 6, HP: 50},
			{Slot: 10, HP: 50}, {Slot: 11, HP: 20},
		} {
			arena.Add(f)
		}
		room := &battleRoom{b: arena}
		p.fight = &fight{room: room, b: arena, slot: 0}
		a.fight = &fight{room: room, b: arena, slot: 1, pet: 0}
		defer func() { p.fight, a.fight = nil, nil }()
		w.aiBattleCommands(a)
		if a.fight.cmd == nil || a.fight.cmd.Target != 11 {
			t.Error("expected initial attack on the lower health enemy")
			return
		}
		p.fight.cmd = &battle.Command{Kind: battle.Attack, Target: 10}
		w.aiBattleCommands(a)
		if a.fight.cmd.Target != 10 || a.fight.petCmd == nil || a.fight.petCmd.Target != 10 {
			t.Error("companion and pet did not follow the owner's attack target")
		}
	})
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		raw, err := db.GetKV(ctx, profile.key)
		var saved aiActorSave
		if err == nil && json.Unmarshal([]byte(raw), &saved) == nil && saved.Goal == "train" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("actor goal was not persisted")
}
