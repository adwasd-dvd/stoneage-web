package world

import (
	"strconv"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

func TestPlayerFiveBrothersRewardChoices(t *testing.T) {
	w, db, _ := setup(t)
	plan, _ := playerAssistPlan(playerQuestPrefix + "five-brothers")
	legacy := learnedAssistActivity{Plan: plan.ID, Phase: "submit", Task: "找浦鲁德用智慧晶石领取黄人龙",
		Floor: 31706, At: activities.Point{32, 4}, NPC: "giiru/event/ev28_ed5"}
	for i, reward := range fiveBrothersRewards {
		t.Run(reward.pet, func(t *testing.T) {
			route := reward.apply(activities.Step{Target: activities.Route{Floor: 31706}}).Target
			var npc *entity
			w.Do(func() { npc = w.residentActivityNPC(route) })
			if npc == nil {
				t.Fatal("missing native reward NPC")
			}
			char, client := besideNPC(t, w, db, "Dragon"+strconv.Itoa(i), npc)
			id := int(char.ID)
			giveItem(w, id, 2517)
			exChar(w, id, func(e *entity) {
				e.char.Level = 31
				e.setEventDone(28)
				e.setEventNow(31)
				e.assistTask = &playerAssistTask{plan: plan, state: "running"}
				switch i {
				case 0:
					e.assistTask.journey = &learnedAssistRoute{Activity: &legacy, Trace: []assistRouteMove{{To: assistRoutePoint{31706, 32, 5}}}}
				case 1:
					e.assistTask.journey = &learnedAssistRoute{Workflow: []learnedActivityLeg{{Action: legacy}}}
				}
				w.stepPlayerAssistTask(e, e.assistTask)
			})
			menu, ok := find[*proto.NpcWindow](client.take())
			if !ok || menu.Seq != fiveBrothersRewardSeq {
				t.Fatal("the assistant did not ask which reward to claim")
			}
			for _, option := range fiveBrothersRewards {
				if !strings.Contains(menu.Text, option.pet) {
					t.Fatalf("missing choice %s", option.pet)
				}
			}
			exChar(w, id, func(e *entity) {
				task := e.assistTask
				w.npcWindowReply(id, 0, menu.Seq, BtnCancel, "")
				if !w.hasItem(e, 2517) || e.eventDone(31) || task.state != "paused" {
					t.Error("cancel must preserve the unclaimed reward")
				}
				w.resumePlayerAssistTask(e, task, "")
				w.stepPlayerAssistTask(e, task)
				w.npcWindowReply(id, 0, menu.Seq, 0, strconv.Itoa(i+1))
				if e.window == nil || e.window.seq != fiveBrothersConfirmSeq || !w.hasItem(e, 2517) {
					t.Error("the selection must prompt for confirmation and preserve the crystal")
				}
				confirm, ok := find[*proto.NpcWindow](client.take())
				if !ok || confirm.Seq != fiveBrothersConfirmSeq || strings.Contains(confirm.Text, "主线无需交宠") != (reward.petTemplate == 95) {
					t.Error("wrong reward confirmation or optional trade hint")
				}
				w.npcWindowReply(id, 0, fiveBrothersConfirmSeq, BtnNo, "")
				if !w.hasItem(e, 2517) || e.window == nil || e.window.seq != fiveBrothersRewardSeq {
					t.Error("declining confirmation must reopen the choices and preserve the crystal")
				}
				w.npcWindowReply(id, 0, fiveBrothersRewardSeq, 0, strconv.Itoa(i+1))
				w.npcWindowReply(id, 0, fiveBrothersConfirmSeq, BtnYes, "")
				w.stepPlayerAssistTask(e, task)
				w.stepPlayerAssistTask(e, task)
				if !e.eventDone(31) || w.hasItem(e, 2517) || task.state != "done" {
					t.Errorf("claim did not finish event 31: %s", task.detail)
				}
				for j, option := range fiveBrothersRewards {
					want := 0
					if i == j {
						want = 1
					}
					if got := w.exBagEntries(e, option.item); got != want {
						t.Errorf("item %d count = %d, want %d", option.item, got, want)
					}
				}
				if pet := w.petAt(e, 0); pet == nil || pet.TempNo != reward.petTemplate || e.pets.freeCount() != len(e.pets.Pets)-1 {
					t.Error("expected exactly one selected native pet")
				}
			})
		})
	}
}

func TestResidentFiveBrothersRewardAvoidsOwnedPet(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, 31706, 32, 5)
		main := w.petAt(e, e.pets.Battle)
		if main == nil {
			t.Error("expected a current main pet")
			return
		}
		main.Attr = [4]int{0, 0, 100, 0}
		first := w.residentFiveBrothersReward(e)
		main.Attr = [4]int{0, 0, 0, 100}
		if alternate := w.residentFiveBrothersReward(e); alternate == first {
			t.Error("expected different choices for fire and wind main pets")
		}
		main.Attr = [4]int{0, 0, 100, 0}
		e.pets.Pool = append(e.pets.Pool, &Pet{TempNo: first.petTemplate})
		second := w.residentFiveBrothersReward(e)
		if second.petTemplate == first.petTemplate {
			t.Error("expected the resident to favor another pet after finding its first choice in storage")
		}
	})
}

func claimedFiveBrothersReward(w *World, e *entity) (fiveBrothersReward, bool) {
	var claimed fiveBrothersReward
	total := 0
	for _, reward := range fiveBrothersRewards {
		if count := w.exBagEntries(e, reward.item); count > 0 {
			total += count
			claimed = reward
		}
	}
	return claimed, total == 1
}

func TestFiveBrothersWindEnvoyNamesake(t *testing.T) {
	w, db, g := setup(t)
	envoy := qsNPC(t, w, "ExChangeMan", "sainasu/event/genou_2")
	giver := qsNPC(t, w, "ExChangeMan", "giiru/event/ev28_ed5")
	c, cl := besideNPC(t, w, db, "windnamesake", envoy)
	id := int(c.ID)
	qsLevel(w, id, 80)
	exChar(w, id, func(e *entity) {
		e.setEventDone(4)
		e.setEventDone(42)
		e.setEventDone(28)
		e.setEventNow(31)
	})
	other := givePet(t, w, id, g.Battle.Enemies[1403], 70)
	giveItem(w, id, 2758)
	qsTalk(t, w, cl, id, envoy, "五兄弟任务奖励")
	qsCount(t, w, id, 2758, 1)
	giveItem(w, id, 2517)
	win := qsTalk(t, w, cl, id, giver, "愿意接受我的洗礼吗")
	win, _ = qsReply(t, w, cl, id, giver, win, BtnYes, "赐给")
	qsReply(t, w, cl, id, giver, win, BtnOK, "")
	qsWant(t, w, id, 31, true, false)
	qsCount(t, w, id, 2517, 0)
	check := func(want int) {
		t.Helper()
		exChar(w, id, func(e *entity) {
			if p := w.petAt(e, other); p == nil || p.TempNo != 702 {
				t.Error("the other Bruton was lost")
			}
			count := 0
			for _, p := range e.pets.Pets {
				if p != nil && p.TempNo == 95 {
					count++
				}
			}
			if count != want {
				t.Errorf("reward pet count %d, want %d", count, want)
			}
		})
		qsCount(t, w, id, 2758, want)
		qsCount(t, w, id, 2525, 1)
	}
	check(1)
	win = qsTalk(t, w, cl, id, envoy, "奉献给风之神殿吗")
	qsReply(t, w, cl, id, envoy, win, BtnNo, "")
	check(1)
	win = qsTalk(t, w, cl, id, envoy, "奉献给风之神殿吗")
	win, _ = qsReply(t, w, cl, id, envoy, win, BtnYes, "确实收下")
	qsReply(t, w, cl, id, envoy, win, BtnOK, "")
	check(0)
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
