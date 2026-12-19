package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentBBSQuestHelp(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		es, now := bbsResidents(t, w, 3, true)
		w.Rules.EncounterRate = 0
		plan := activityPlanByID(t, "hero-island-entry")
		for i, e := range es {
			w.placeOnFloor(e, 2000, 54+i, 92, 0)
			e.char.Level, e.char.HP = 85+i, -1
			e.inv = &inventory{}
			w.addItem(e.inv, w.newItem(game.Items[2414]))
		}
		author, peer, other := es[0], es[1], es[2]
		step, ok := w.residentActivityStep(author, plan)
		if !ok || step.Lack == nil || step.Lack.Name != "feather:1000" {
			t.Fatalf("missing native shortage: %+v", step)
		}
		w.residentActivityBlocked(author, step, "private diagnostic")
		posts := w.aiActors.bbs.posts
		if len(posts) != 1 || posts[0].Event.QuestHelp == nil || posts[0].AuthorName != "匿名居民" {
			t.Fatalf("expected one anonymous question, got %d posts", len(posts))
		}
		p := posts[0]
		h := p.Event.QuestHelp
		if h.Reason != "feather" || h.Item != w.assistFloorName(1000) || h.Need != 1 || p.Event.Until != p.Created+21600 {
			t.Fatalf("bad quest facts %+v", h)
		}
		raw, err := json.Marshal(p.Event)
		if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), author.name) || strings.Contains(string(raw), author.aiActor.key) {
			t.Error("unexpected private field in forum event")
		}
		*now = now.Add(3 * time.Hour)
		w.residentActivityBlocked(author, step, step.Blocked)
		if len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("the same unanswered request must stay on its original thread")
		}
		offer := step
		offer.Blocked, offer.Lack = "", nil
		offer.Task = "different step"
		if w.watchResidentQuestHelp(peer, plan, offer) != nil {
			t.Error("unrelated task could answer")
		}
		offer.Task = step.Task
		// Failed movement and a reentrant duplicate receipt cannot create replies.
		w.executeResidentActivity(peer, plan, offer)
		if h.Proof != "" || h.Resolved {
			t.Fatal("failed flight answered the question")
		}
		fly := func(e *entity) {
			w.addItem(e.inv, w.newItem(samugirTestFeather(t, game)))
			step, ok := w.residentActivityStep(e, plan)
			if !ok || step.Blocked != "" || !w.executeResidentActivity(e, plan, step) || e.floor != 1000 {
				t.Fatalf("failed native flight %+v", step)
			}
		}
		fly(peer)
		if h.Proof != "flight" || h.WitnessLevel != peer.char.Level || h.Resolved {
			t.Fatalf("flight is evidence, not resolution %+v", h)
		}
		fly(other)
		if h.WitnessLevel != peer.char.Level || len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("duplicate reply, repost or reply loop")
		}
		fly(author)
		if h.Resolved {
			t.Fatal("author flight did not yet complete the quest")
		}
		w.placeOnFloor(author, 1000, 70, 48, 0)
		gate, ok := w.residentActivityStep(author, plan)
		if !ok || !w.executeResidentActivity(author, plan, gate) || author.floor != 500 || !h.Resolved || h.WitnessLevel != peer.char.Level || p.Adopted != 0 || p.Scored {
			t.Fatalf("native completion should only close the original request %+v", h)
		}
	})
}

func TestResidentBBSQuestHelpPetSlot(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		es, now := bbsResidents(t, w, 2, true)
		author, peer := es[0], es[1]
		plan := activityPlanByID(t, heroIslandRescuePlan)
		stage := plan.Stage[1]
		step := activities.Step{PlanID: plan.ID, Plan: plan.Title, Phase: stage.Phase, Task: stage.Title, Target: stage.Target, Blocked: "private review"}
		author.pets.Pets = [5]*Pet{}
		w.askResidentQuestHelp(author, step)
		if len(w.aiActors.bbs.posts) != 0 {
			t.Fatal("unverified shortage")
		}
		for i := range author.pets.Pets {
			author.pets.Pets[i] = &Pet{}
		}
		w.askResidentQuestHelp(author, step)
		if len(w.aiActors.bbs.posts) != 1 {
			t.Fatal("no pet slot request")
		}
		p := w.aiActors.bbs.posts[0]
		h := p.Event.QuestHelp
		if h.Reason != "pet" || h.Need != 1 {
			t.Fatalf("bad fact %+v", h)
		}
		step.Blocked = ""
		peer.pets.Pets = [5]*Pet{}
		finish := w.watchResidentQuestHelp(peer, plan, step)
		if finish == nil {
			t.Fatal("missing eligible witness")
		}
		finish()
		if h.Proof != "" {
			t.Fatal("free space alone cannot prove progress")
		}
		peer.setEventDone(plan.Event)
		finish()
		if h.Proof != "pass" || h.Resolved {
			t.Fatal("independent receipt incorrectly recorded")
		}
		author.char.Trans++
		if w.watchResidentQuestHelp(author, plan, step) != nil {
			t.Fatal("new life should not react to old request")
		}
		author.char.Trans--
		closeThread := w.watchResidentQuestHelp(author, plan, step)
		if closeThread == nil {
			t.Fatal("missing owner")
		}
		*now = now.Add(residentBBSFresh)
		author.setEventDone(plan.Event)
		closeThread()
		if h.Resolved {
			t.Fatal("late receipt closed an expired thread")
		}
	})
}
