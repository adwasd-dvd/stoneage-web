package world

import (
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func airlineDeliveryPage(t *testing.T, w *World, cl *fakeClient, id int, n *entity) *proto.NpcWindow {
	t.Helper()
	cl.take()
	win, _ := exTalk(w, cl, id, n)
	if win == nil || win.Buttons != BtnYesNo || !strings.Contains(win.Text, "第1栏") || strings.Contains(win.Text, "第2栏") {
		t.Fatalf("expected only the first dragon in the preview: %+v", win)
	}
	win, _ = exReply(w, cl, id, n, win, BtnYes)
	if win == nil || win.Buttons != BtnNext {
		t.Fatalf("expected first page: %+v", win)
	}
	win, _ = exReply(w, cl, id, n, win, BtnNext)
	if win == nil || win.Buttons&BtnOK == 0 {
		t.Fatalf("expected confirmation page: %+v", win)
	}
	exChar(w, id, func(p *entity) {
		if w.countItem(p, 19697) != 1 || p.pets.Pets[0] == nil || p.eventNow(81) || p.eventDone(81) {
			t.Error("delivery changed before final confirmation")
		}
	})
	return win
}

func TestAirlineDelivery(t *testing.T) {
	w, db, g := setup(t)
	for temp := 271; temp <= 274; temp++ {
		t.Run(strconv.Itoa(temp), func(t *testing.T) {
			n := npcAt(t, w, 5577+temp%2, 30, 24, "霍特雷敦")
			c, cl := besideNPC(t, w, db, "dragon"+strconv.Itoa(temp), n)
			id := int(c.ID)
			en := enemyOfTemp(t, g, temp)
			giveItem(w, id, 19697)
			givePet(t, w, id, en, 10)
			givePet(t, w, id, en, 11)
			hadZero := temp == 274
			if hadZero {
				exChar(w, id, func(p *entity) { p.setEventDone(0) })
			}
			last := airlineDeliveryPage(t, w, cl, id, n)
			exReply(w, cl, id, n, last, BtnOK)
			exReply(w, cl, id, n, last, BtnOK) // stale replay
			check := func(p *entity) {
				if w.countItem(p, 19697) != 0 || p.pets.Pets[0] != nil || p.pets.Pets[1] == nil || p.pets.Pets[1].Level != 11 {
					t.Error("expected only the manual and first dragon to be consumed")
				}
				if !p.eventNow(81) || p.eventDone(81) || p.eventDone(0) != hadZero {
					t.Errorf("after confirmation: now81=%t done81=%t done0=%t", p.eventNow(81), p.eventDone(81), p.eventDone(0))
				}
			}
			exChar(w, id, check)
			if !w.Flush(5 * time.Second) {
				t.Fatal("delivery save timed out")
			}
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil || !hasFlag(row.NowEvents, 81) || hasFlag(row.EndEvents, 81) || hasFlag(row.EndEvents, 0) != hadZero {
				t.Fatalf("incorrect delivery save: %v", err)
			}
			<-w.Leave(id, cl)
			w.Flush(5 * time.Second)
			row, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(row, cl)
			exChar(w, id, check)
			if temp == 271 {
				checkAirlineLetter(t, w, cl, id, n)
				return
			}
			giveItem(w, id, 19697)
			talkThrough(w, cl, id, n)
			exChar(w, id, func(p *entity) {
				if w.countItem(p, 19697) != 1 || p.pets.Pets[1] == nil || !p.eventNow(81) {
					t.Error("second manual allowed a repeat delivery")
				}
			})
		})
	}
}

// Drive the actual victory callbacks from the reloaded delivery. Simulate
// wins and travel between NPCs, not the FREE checks or random landings.
func checkAirlineLetter(t *testing.T, w *World, cl *fakeClient, id int, clerk *entity) {
	exChar(w, id, func(p *entity) {
		w.rnd = rand.New(rand.NewPCG(81, 8))
		w.placeOnFloor(p, 5576, 24, 90, 5)
		for i := 0; i < 400 && p.floor == 5576; i++ {
			var guard *entity
			for _, n := range w.floors[p.floor] {
				if n.npc != nil && n.npc.Function == "NPCEnemy" && n.x == p.x+1 && n.y == p.y {
					guard = n
					break
				}
			}
			if guard == nil {
				t.Error("no guard at landing")
				return
			}
			w.npcEnemyDying(p, guard, nil)
		}
		if p.floor != 5582 || p.x != 33 || p.y != 87 {
			t.Errorf("wrong formation exit: %d (%d,%d)", p.floor, p.x, p.y)
		}
	})
	boss := npcAt(t, w, 5580, 58, 19, "PC团老大")
	talkThrough(w, cl, id, boss)
	wantItems(t, w, id, "letter", map[int]int{19698: 1, 19699: 0})
	var bag *inventory
	exChar(w, id, func(p *entity) {
		bag = cloneInventory(p.inv)
		for range w.freeBagSlots(p) {
			w.addItem(p.inv, w.newItem(w.game.Items[1507]))
		}
	})
	talkThrough(w, cl, id, clerk)
	exChar(w, id, func(p *entity) {
		if p.eventDone(81) || !p.eventNow(81) || !w.hasItem(p, 19698) || w.hasItem(p, 19699) {
			t.Error("full bag advanced the letter exchange")
		}
		p.inv = bag
	})
	talkThrough(w, cl, id, clerk)
	exChar(w, id, func(p *entity) {
		if !p.eventDone(81) || p.eventNow(81) || p.eventDone(0) {
			t.Error("letter did not complete the commission")
		}
	})
	// eden81_10 needs both the letter and the report.
	wantItems(t, w, id, "completed", map[int]int{19698: 1, 19699: 1})
	// Older saves can have both flags. 2745 bypasses the completed greeting.
	exChar(w, id, func(p *entity) { p.setEventNow(81) })
	giveItem(w, id, 2745)
	giveItem(w, id, 19697)
	talkThrough(w, cl, id, clerk)
	wantItems(t, w, id, "no second reward", map[int]int{19697: 1, 19698: 1, 19699: 1})
}

func TestAirlineDeliveryRefused(t *testing.T) {
	w, db, g := setup(t)
	n := npcAt(t, w, 5577, 30, 24, "霍特雷敦")
	for _, reason := range []string{"cancel", "replaced", "missing", "completed", "resident"} {
		t.Run(reason, func(t *testing.T) {
			c, cl := besideNPC(t, w, db, reason, n)
			id := int(c.ID)
			giveItem(w, id, 19697)
			givePet(t, w, id, enemyOfTemp(t, g, 271), 10)
			switch reason {
			case "cancel":
				win, _ := exTalk(w, cl, id, n)
				if win == nil || win.Buttons != BtnYesNo {
					t.Fatal("missing delivery offer")
				}
				exReply(w, cl, id, n, win, BtnNo)
			case "resident":
				exChar(w, id, func(p *entity) {
					p.aiActor = &aiActorProfile{resident: &aiResident{}}
					result := p.captureResidentNPC()
					w.exTypeCheck(p, n, "")
					p.aiActor, p.residentNPC = nil, nil
					if p.window != nil || result.refused == "" {
						t.Error("resident offered an unplanned hand-in")
					}
				})
			default:
				last := airlineDeliveryPage(t, w, cl, id, n)
				exChar(w, id, func(p *entity) {
					switch reason {
					case "replaced":
						other := *p.pets.Pets[0]
						p.pets.Pets[0] = &other
					case "missing":
						p.inv = &inventory{}
					case "completed":
						p.setEventDone(81)
					}
				})
				exReply(w, cl, id, n, last, BtnOK)
			}
			exChar(w, id, func(p *entity) {
				if p.pets.Pets[0] == nil || w.hasItem(p, 19697) != (reason != "missing") || p.eventNow(81) || p.eventDone(81) != (reason == "completed") || p.eventDone(0) {
					t.Error("refused delivery changed pet, manual or progress")
				}
			})
		})
	}
}
