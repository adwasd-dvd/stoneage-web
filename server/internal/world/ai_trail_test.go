package world

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestAITrailFromNativeMenuToPersistedPass(t *testing.T) {
	for _, action := range []string{"item", "alternate", "legacy", "gold", "combat", "companion", "model"} {
		t.Run(action, func(t *testing.T) {
			w, db, _ := setup(t)
			h := data.Hometowns[0]
			var installErr error
			w.Do(func() {
				if action == "model" {
					model := fixedOfferModel(fmt.Sprintf(`{"reply":"带上一件补给就行。","action":"passItem","itemId":%d}`, trailHealingSupply))
					w.UseAIDialogue(context.Background(), NewAIDialogue(model, h.Floor, "unused", ""))
				}
				installErr = w.InstallAITrail()
			})
			if installErr != nil {
				t.Fatal(installErr)
			}
			trail := w.aiTrail
			n := trail.guard
			c := newChar(t, db, "trail"+action, h.Floor, h.X, h.Y)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			if appear, ok := find[*proto.ObjAppear](cl.take()); !ok ||
				!strings.Contains(namesInView(appear), n.name) {
				t.Fatal("trial NPC is not visible from the starting position")
			}
			menu := func(choice string) {
				t.Helper()
				cl.take()
				w.Talk(id, n.id)
				win, ok := findWindow(cl.take(), "select")
				if !ok || !strings.Contains(win.Text, "巡路试行") {
					t.Fatalf("native trial menu missing: %#v", win)
				}
				w.NpcWindowReply(id, n.id, win.Seq, 0, choice)
			}
			menu("1")
			accept, ok := findWindow(cl.take(), "message")
			if !ok || accept.Seq != trailAcceptSeq {
				t.Fatal("no native quest acceptance window")
			}
			w.NpcWindowReply(id, n.id, accept.Seq, BtnYes, "")
			w.NpcWindowReply(id, n.id, accept.Seq, BtnYes, "")
			w.Do(func() {
				p := w.players[id]
				p.char.Gold = 30
				if p.char.TrailPermit != trailActive || w.countItem(p, trail.policy.ItemID) != 1 {
					t.Error("acceptance did not grant exactly one supply")
				}
			})
			barterChoice := "1"
			var extraItem int
			switch action {
			case "alternate":
				barterChoice, extraItem = "2", trailEnergySupply
			case "legacy":
				barterChoice, extraItem = "3", 2456
			}
			if extraItem > 0 {
				w.Do(func() { w.addItem(w.players[id].inv, w.newItem(w.game.Items[extraItem])) })
			}
			selectBarter := func() {
				t.Helper()
				choices, ok := findWindow(cl.take(), "select")
				if !ok || choices.Seq != trailBarterSeq {
					t.Fatal("missing the native list of item alternatives")
				}
				w.NpcWindowReply(id, n.id, choices.Seq, 0, barterChoice)
			}
			switch action {
			case "combat", "companion":
				if action == "companion" {
					w.Do(func() {
						if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
							t.Error(err)
							return
						}
						w.aiActors.nextTick = time.Now().Add(time.Hour)
						w.companionCommand(w.players[id], false)
					})
				}
				menu("1")
				ask, ok := findWindow(cl.take(), "message")
				if !ok || ask.Seq != trailChallengeSeq {
					t.Fatal("no challenge confirmation")
				}
				w.NpcWindowReply(id, n.id, ask.Seq, BtnYes, "")
				if battle, ok := find[*proto.BattleStart](cl.take()); !ok || !battle.Event {
					t.Fatal("did not start a native battle")
				}
				if action == "companion" {
					w.Do(func() {
						p := w.players[id]
						if p.party == nil || p.party.slots[1] == nil || p.party.slots[1].fight == nil {
							t.Error("summoned companion did not join the trial fight")
							return
						}
						w.aiBattleCommands(p.party.slots[1])
					})
				}
				npcEnemyWin(t, w, id, cl)
			default:
				var pay *proto.NpcWindow
				if action == "model" {
					menu("4")
					input, ok := findWindow(cl.take(), "wideinput")
					if !ok {
						t.Fatal("missing trial dialogue input")
					}
					w.NpcWindowReply(id, n.id, input.Seq, BtnOK, "可以用补给换通行吗？")
					for end := time.Now().Add(time.Second); time.Now().Before(end); {
						if reply, ok := findWindow(cl.take(), "widemessage"); ok {
							pay = reply
							break
						}
						time.Sleep(5 * time.Millisecond)
					}
					if pay == nil || pay.Buttons != BtnYesNo {
						t.Fatal("model did not produce the native barter confirmation")
					}
				} else {
					choice := "3"
					if action == "gold" {
						choice = "2"
					}
					menu(choice)
					if choice == "3" {
						selectBarter()
					}
					pay, ok = findWindow(cl.take(), "widemessage")
					if !ok || pay.Buttons != BtnYesNo {
						t.Fatal("missing native payment confirmation")
					}
					w.NpcWindowReply(id, n.id, pay.Seq, BtnNo, "")
					result, ok := findWindow(cl.take(), "widemessage")
					if !ok || result.Seq != aiTrailReturnSeq {
						t.Fatal("native decline did not offer a return to the trial menu")
					}
					w.NpcWindowReply(id, n.id, result.Seq, BtnOK, "")
					trial, ok := findWindow(cl.take(), "select")
					if !ok || trial.Seq != trailMenuSeq {
						t.Fatal("native payment decline did not return to the trial menu")
					}
					w.NpcWindowReply(id, n.id, trial.Seq, 0, choice)
					if choice == "3" {
						selectBarter()
					}
					pay, ok = findWindow(cl.take(), "widemessage")
					if !ok || pay.Buttons != BtnYesNo {
						t.Fatal("native payment could not be retried")
					}
				}
				w.NpcWindowReply(id, n.id, pay.Seq, BtnYes, "")
				w.NpcWindowReply(id, n.id, pay.Seq, BtnYes, "")
			}
			wantGold, wantItems := 30, 1
			if action == "gold" {
				wantGold -= trail.policy.Gold
			}
			if action == "item" || action == "model" {
				wantItems--
			}
			w.Do(func() {
				p := w.players[id]
				if [3]int{p.floor, p.x, p.y} != trail.policy.To ||
					p.char.TrailPermit != trailComplete || p.char.Gold != wantGold ||
					w.countItem(p, trail.policy.ItemID) != wantItems || (extraItem > 0 && w.countItem(p, extraItem) != 0) ||
					p.char.EndEvents != c.EndEvents {
					t.Errorf("unexpected trail completion: %+v", p.char)
				}
			})
			w.Leave(id, cl)
			var saved store.Character
			for end := time.Now().Add(time.Second); time.Now().Before(end); {
				var err error
				saved, err = db.GetCharacter(context.Background(), c.AccountID, c.ID)
				if err == nil && saved.TrailPermit == trailComplete && saved.Floor == trail.policy.To[0] {
					break
				}
				time.Sleep(5 * time.Millisecond)
			}
			if saved.TrailPermit != trailComplete || saved.Gold != wantGold || saved.Floor != trail.policy.To[0] {
				t.Fatal("permit, payment or destination was not saved")
			}

			w.Enter(saved, cl)
			w.Do(func() { w.placeOnFloor(w.players[id], h.Floor, h.X, h.Y, 0) })
			menu("1")
			w.Do(func() {
				if p := w.players[id]; p.floor != trail.policy.To[0] || p.char.Gold != wantGold {
					t.Error("saved permit did not allow free passage")
				}
			})
		})
	}
}

func namesInView(appear *proto.ObjAppear) string {
	var names strings.Builder
	for _, obj := range appear.Objs {
		names.WriteString(obj.Name)
		names.WriteByte('\n')
	}
	return names.String()
}
