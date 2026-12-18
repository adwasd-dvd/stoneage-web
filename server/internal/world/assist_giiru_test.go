package world

import (
	"math/rand/v2"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func giiruThroughBrothers(t *testing.T, w *World, e *entity) (int, fiveBrothersReward) {
	t.Helper()
	clock := w.now
	now := clock()
	w.now = func() time.Time { return now }

	w.rnd = rand.New(rand.NewPCG(1565, 1))
	ai := isResident(e)
	if ai {
		replayCompassResident(t, w, e, &now)
	} else {
		replayCompassPlayer(t, w, e, &now)
	}
	var prize int
	for _, id := range compassPrizes {
		if countItem(e, id) == 1 {
			prize = id
		}
	}
	if t.Failed() || prize == 0 || e.floor != 31610 {
		t.Errorf("tower at %d prize %d", e.floor, prize)
		return 0, fiveBrothersReward{}
	}
	checkGiiru(t, w, e, giiruBrothers)
	if !ai {
		task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: "quest:five-brothers", ConfirmTicket: true})
		if task == nil {
			t.Error(out)
			return 0, fiveBrothersReward{}
		}
	}
	guard, selected := false, false
	for range 8000 {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		if ai {
			if e.assistTask != nil {
				w.advanceAssistTask(e, e.assistTask)
				w.stepResidentSharedAssist(e)
			} else {
				w.maintainAIActorMount(e)
				w.improveResidentBattlePet(e)
				w.stepAIResident(e)

			}
			selected = selected || residentSelectedBid(e.aiActor.resident.intent).Quest == "five-brothers"
		} else {
			if e.window != nil && e.window.seq == fiveBrothersRewardSeq {
				w.npcWindowReply(e.id, 0, fiveBrothersRewardSeq, 0, "3")
				w.npcWindowReply(e.id, 0, fiveBrothersConfirmSeq, BtnYes, "")
			}
			w.tickPlayerAssistTasks()
		}
		if e.fight != nil {
			guard = guard || e.floor == 31706 && (e.fight.room.npc != nil || e.fight.room.onEnd != nil)
			rexBattle(w, e)
		}
		if e.eventDone(31) && (ai || e.assistTask == nil) {
			break
		}
	}
	got, ok := residentBrothersProof(e)
	if !ok || !guard || ai && !selected || e.floor != 31706 || !e.eventDone(28) || !e.eventDone(31) || w.countItem(e, 13067) != 3 || !ai && got.item != 2520 {
		t.Errorf("brothers at %d %d,%d selected=%t guard=%t item=%d hp=%d", e.floor, e.x, e.y, selected, guard, got.item, e.char.HP)
		if ai {
			t.Log(e.aiActor.goal, e.aiActor.resident.intent.Reason)
		}
		if e.assistTask != nil {
			t.Log(e.assistTask.result())
		}
	}
	t.Log("brothers", got.pet, w.countItem(e, 1507), w.freeBagSlots(e))
	return prize, got
}
