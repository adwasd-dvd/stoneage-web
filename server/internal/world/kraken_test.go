package world

import (
	"fmt"
	"os"
	"sa/server/internal/proto"
	"testing"
	"time"
)

func TestKrakenSecondRoute(t *testing.T) {
	w, db, _ := setup(t)
	guard := findNPC(t, w, "NPCEnemy", "ev88_07.arg")
	buck := findNPC(t, w, "WarpMan", "kraken88_08")
	for _, name := range []string{"kraka", "krakb"} {
		c, cl := besideNPC(t, w, db, name, guard)
		id := int(c.ID)
		w.Do(func() { e := w.players[id]; e.char.Level = 91; e.setEventDone(81); e.setEventNow(88) })
		talkYes(t, w, id, cl, guard)
		end, ok := find[*proto.BattleEnd](npcEnemyWin(t, w, id, cl))
		if !ok || end.Seq <= 0 {
			t.Fatal("missing battle receipt")
		}
		w.BattleDone(id, end.Seq)
		w.Do(func() {
			e := w.players[id]
			if e.floor != 60212 || e.x != 7 || e.y != 12 {
				t.Errorf("wrong landing %d %d %d", e.floor, e.x, e.y)
			}
			if w.floors[60212][buck.id] != buck {
				t.Errorf("%s missing Buck, now on %d", name, buck.floor)
				return
			}
			w.face(e, buck)
		})
		if t.Failed() {
			return
		}
		cl.take()
		win, _ := exTalk(w, cl, id, buck)
		if win == nil || win.Buttons != BtnYesNo {
			t.Fatalf("no offer %+v", win)
		}
		exReply(w, cl, id, buck, win, BtnYes)
		w.Do(func() {
			e := w.players[id]
			if !e.eventNow(89) || !exPetCheck(e, "PET>0-908", "", false) {
				t.Error("no kraken")
			}
		})
	}
}

func TestKrakenReferenceVisitors(t *testing.T) {
	w, db := setupQuestChains(t)
	guard := findNPC(t, w, "NPCEnemy", "ev88_07.arg")
	buck := findNPC(t, w, "ExChangeMan", buckSource)
	for i := 1; i <= 5; i++ {
		c, cl := besideNPC(t, w, db, fmt.Sprintf("visitor%d", i), guard)
		id := int(c.ID)
		w.Do(func() { e := w.players[id]; e.char.Level = 91; e.setEventDone(81); e.setEventNow(88) })
		talkYes(t, w, id, cl, guard)
		end, ok := find[*proto.BattleEnd](npcEnemyWin(t, w, id, cl))
		if !ok || end.Seq <= 0 {
			t.Fatal("missing battle receipt")
		}
		w.BattleDone(id, end.Seq)
		w.Do(func() {
			e := w.players[id]
			if e.floor != 60212 || e.floor != buck.floor {
				t.Errorf("visitor %d landing %d keeper %d", i, e.floor, buck.floor)
				return
			}
			w.face(e, buck)
		})
		if t.Failed() {
			return
		}
		cl.take()
		if i == 1 {
			w.Do(func() {
				e := w.players[id]
				for j := range e.pets.Pets {
					e.pets.Pets[j] = &Pet{TempNo: 1}
				}
			})
			exTalk(w, cl, id, buck)
			w.Do(func() {
				e := w.players[id]
				if e.eventNow(89) || buck.evWarp > 1 {
					t.Error("full roster consumed turn")
				}
				for j := range e.pets.Pets {
					e.pets.Pets[j] = nil
				}
			})
		}
		if i == 2 {
			w.Do(func() {
				e := w.players[id]
				task, out := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + krakenPlan})
				if task == nil {
					t.Error(out.Detail)
					return
				}
				w.advanceAssistTask(e, task)
				if !e.eventNow(89) {
					t.Errorf("task state=%s reason=%s screen=%v window=%v", task.state, task.reason, w.battleScreenOpen(e), e.window != nil)
				}
			})
		} else {
			win, _ := exTalk(w, cl, id, buck)
			if win == nil || win.Buttons != BtnYes {
				t.Fatalf("visitor %d missing message %+v", i, win)
			}
		}
		w.Do(func() {
			e := w.players[id]
			if !e.eventNow(89) || !exPetCheck(e, "PET>0-908", "", false) {
				t.Errorf("visitor %d no grant", i)
			}
			if (i == 4) != (buck.floor == 100) {
				t.Errorf("visitor %d floor=%d", i, buck.floor)
			}
		})
		if t.Failed() {
			return
		}
		if i != 4 {
			exTalk(w, cl, id, buck)
		}
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		bag := parsePets(saved.Pets)
		count := 0
		for _, p := range bag.Pets {
			if p != nil && p.TempNo == 908 && !p.EventPet {
				count++
			}
		}
		if !hasFlag(saved.NowEvents, 89) || count != 1 {
			t.Fatalf("visitor %d saved %d", i, count)
		}
		again := &fakeClient{}
		w.Enter(saved, again)
		w.Do(func() {
			e := w.players[id]
			if e == nil || !e.eventNow(89) || !exPetCheck(e, "PET>0-908", "", false) {
				t.Errorf("visitor %d lost progress after login", i)
			}
			if i == 4 && buck.floor != 100 {
				t.Error("ineligible re-entry brought keeper back")
			}
		})
		<-w.Leave(id, again)
	}
}

func TestKrakenResident(t *testing.T) {
	w, _ := setupQuestChains(t)
	w.Do(func() {
		now := w.now()
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 60212, 7, 12)
		w.aiActors.nextTick = now.Add(10 * time.Hour)
		e.char.Level = 91
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(4)
		e.setEventDone(81)
		e.setEventNow(88)
		bid := w.rankResidentActions(e, w.residentDecisionState(e))[0]
		if bid.Quest != krakenPlan || !w.runResidentScoredAction(e, bid) {
			t.Errorf("choice %s %s %s", bid.Goal, bid.Quest, bid.Reason)
			return
		}
		for j := 0; j < 30 && e.aiActor.resident.script != nil; j++ {
			now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepResidentScript(e)
		}
		if !e.eventNow(89) || !exPetCheck(e, "PET>0-908", "", false) || exPetCheck(e, "PET>0-908*2", "", false) {
			t.Error("resident grant", e.aiActor.goal)
		}
	})
}

func TestKrakenWaitingVisitor(t *testing.T) {
	w, db := setupQuestChains(t)
	buck := findNPC(t, w, "ExChangeMan", buckSource)
	first, a := besideNPC(t, w, db, "firstbuck", buck)
	second, b := besideNPC(t, w, db, "nextbuck", buck)
	x, y := int(first.ID), int(second.ID)
	w.Do(func() {
		for _, id := range []int{x, y} {
			e := w.players[id]
			e.char.Level = 91
			e.setEventDone(81)
			e.setEventNow(88)
			w.face(e, buck)
		}
		buck.evWarp = 4
	})
	exTalk(w, a, x, buck)
	w.Do(func() {
		if !w.players[x].eventNow(89) || buck.evWarp != 5 || w.floors[60212][buck.id] != buck {
			t.Error("waiting visitor lost keeper")
		}
	})
	exTalk(w, b, y, buck)
	w.Do(func() {
		e := w.players[y]
		if !e.eventNow(89) || !exPetCheck(e, "PET>0-908", "", false) {
			t.Error("waiting visitor did not receive pet")
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: playerQuestPrefix + krakenPlan, StartAnyway: true}); task != nil {
			t.Error("repeated assist accepted")
		}
	})
}
