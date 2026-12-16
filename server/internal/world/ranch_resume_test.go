package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Seed each durable inventory directly. The separate trip replay covers
// natural encounters, so this test can isolate loss of task identity.
func TestRanchResidentRestart(t *testing.T) {
	for _, state := range []string{"letter", "caught", "certificate", "paid"} {
		t.Run(state, func(t *testing.T) {
			w, db := setupQuestChains(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 201, 17, 24)
				e.char.Level = 50
				e.char.Gold = 100
				w.addItem(e.inv, w.newItem(w.game.Items[2593]))
				if state != "letter" {
					w.addItem(e.inv, w.newItem(w.game.Items[2596]))
				}
				switch state {
				case "caught":
					p := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[1077], 25, 15), e.char.ID)
					if w.addPet(e, p) < 0 {
						t.Error("cannot seed catch")
						return
					}
					w.petsChanged(e)
				case "certificate", "paid":
					w.addItem(e.inv, w.newItem(w.game.Items[2589]))
				}
				w.itemsChanged(e)
				if state == "paid" {
					w.EnableAIResidentExpeditions()
					if !w.startResidentSharedAssist(e, ranchID, ranchTitle) {
						t.Error("cannot start salary collection")
						return
					}
					task := e.assistTask
					w.advanceAssistTask(e, task)
					if task.state != "done" || e.char.Gold != 550 || w.hasItem(e, 2589) {
						t.Error("initial salary settlement failed")
						return
					}
				}
				w.saveAIActor(e)
			})
			if t.Failed() {
				return
			}
			flushSaves(w)
			next := New(w.game, db, w.log, 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			next.EnableAIResidentExpeditions()
			a := next.aiActors.profiles[aiCompanionProfiles]
			e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
			if e.floor != 201 || !next.hasItem(e, 2593) || e.assistTask != nil {
				t.Fatalf("wrong restored position or letter %d %v", e.floor, residentScriptItemCounts(e))
			}
			switch state {
			case "caught":
				for slot, p := range e.pets.Pets {
					if p != nil && p.TempNo == 558 {
						if next.residentRanchReady(e) || next.startResidentSharedAssist(e, ranchID, ranchTitle) || !next.residentPetSaleProtected(e, slot) || e.pets.Pets[slot] != p {
							t.Error("unverified pet reused")
						}
						return
					}
				}
				t.Error("catch disappeared")
			case "certificate":
				if !next.residentRanchReady(e) || !next.startResidentSharedAssist(e, ranchID, ranchTitle) {
					t.Fatalf("cannot collect salary %v", residentScriptItemCounts(e))
				}
				task := e.assistTask
				next.advanceAssistTask(e, task)
				if task.state != "done" || e.char.Gold != 550 || next.hasItem(e, 2589) {
					t.Errorf("settlement %v gold %d", task.result(), e.char.Gold)
				}
			case "letter":
				if !next.startResidentSharedAssist(e, ranchID, ranchTitle) {
					t.Fatal("could not resume")
				}
				next.advanceAssistTask(e, e.assistTask)
				if e.assistTask == nil || e.assistTask.goal.exitFloor != 200 || next.countItem(e, 2593) != 1 {
					t.Error("did not continue to cave")
				}
			case "paid":
				if e.char.Gold != 550 || next.hasItem(e, 2589) {
					t.Fatal("paid state lost")
				}
				var owner *entity
				for _, n := range next.floors[e.floor] {
					if ranchOwner.matches(n) {
						owner = n
						break
					}
				}
				if owner == nil {
					t.Fatal("missing owner")
				}
				next.face(e, owner)
				e.captureResidentNPC()
				next.talkNPC(e, owner)
				if e.window == nil || e.window.npc != owner.id {
					t.Fatal("no owner dialogue")
				}
				for range 6 {
					win := e.window
					if win == nil {
						break
					}
					if win.npc != owner.id {
						t.Fatal("unexpected dialogue")
					}
					button := BtnOK
					if win.buttons&BtnYes != 0 {
						button = BtnYes
					}
					next.npcWindowReply(e.id, owner.id, win.seq, button, "")
				}
				if e.window != nil || e.char.Gold != 550 || next.hasItem(e, 2589) {
					t.Fatal("revisit failed or salary duplicated")
				}
			}
		})
	}
}

func TestRanchManualConsolidation(t *testing.T) {
	w, db := setupQuestChains(t)
	issuer := npcAt(t, w, 201, 19, 15, "证明发行(蓝)")
	owner := npcAt(t, w, 201, 19, 24, "牧场主人")
	for _, state := range []string{"single", "four-plus-one", "five-pets"} {
		t.Run(state, func(t *testing.T) {
			c := newChar(t, db, "blue"+state, 201, 17, 15)
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			defer func() { <-w.Leave(id, cl) }()
			count, proof, salary := 1, 2589, 450
			if state != "single" {
				proof, salary = 2590, 2860
			}
			if state == "five-pets" {
				count = 5
			}
			for range count {
				givePet(t, w, id, w.game.Battle.Enemies[1077], 25)
			}
			w.Do(func() {
				e := w.players[id]
				e.char.Level = 50
				w.addItem(e.inv, w.newItem(w.game.Items[2596]))
				if state == "four-plus-one" {
					for range 4 {
						w.addItem(e.inv, w.newItem(w.game.Items[2589]))
					}
				}
				w.itemsChanged(e)
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}}); task != nil {
					t.Error("automatic task accepted a prior catch")
				}
			})
			moveBeside(w, cl, id, issuer)
			win, _ := exTalk(w, cl, id, issuer)
			if win == nil || strings.Count(win.Text, "栏  ") != count {
				t.Fatalf("preview %+v", win)
			}
			thanks, _ := exReply(w, cl, id, issuer, win, BtnYes)
			if thanks == nil || thanks.Seq == win.Seq {
				t.Fatal("confirmation page")
			}
			// Repeated replies to either wire sequence must never settle twice.
			exReply(w, cl, id, issuer, win, BtnYes)
			w.Do(func() {
				e := w.players[id]
				if e.pets.freeCount() != PetSlots-count || w.hasItem(e, proof) {
					t.Error("premature hand-in")
				}
			})
			exReply(w, cl, id, issuer, thanks, BtnOK)
			exReply(w, cl, id, issuer, thanks, BtnOK)
			w.Do(func() {
				e := w.players[id]
				if e.pets.freeCount() != PetSlots || w.countItem(e, proof) != 1 || !w.hasItem(e, 2596) || proof == 2590 && w.hasItem(e, 2589) {
					t.Errorf("certificate %v", residentScriptItemCounts(e))
				}
			})
			talkThrough(w, cl, id, owner)
			w.Do(func() {
				e := w.players[id]
				if e.char.Gold != salary || w.hasItem(e, proof) || !w.hasItem(e, 2596) {
					t.Errorf("pay %d bag %v", e.char.Gold, residentScriptItemCounts(e))
				}
			})
		})
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func TestRanchCapacity(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "ranch-full", 201, 11, 23)
	id := int(c.ID)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 30
		if why := w.ranchGap(e, &ranchTrip{}); why != "" {
			t.Errorf("level 30 rejected %s", why)
		}
		e.char.Level = 29
		if w.ranchGap(e, &ranchTrip{}) == "" {
			t.Error("level 29 accepted")
		}
		e.char.Level = 30
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[13071])
		}
		if w.ranchGap(e, &ranchTrip{}) == "" {
			t.Error("full bag")
		}
		for i := data.EquipSlots; i < data.EquipSlots+2; i++ {
			e.inv[i] = nil
		}
		if why := w.ranchGap(e, &ranchTrip{}); !strings.Contains(why, "空位") {
			t.Errorf("two slots: %q", why)
		}
		e.inv[data.EquipSlots+2] = nil
		if why := w.ranchGap(e, &ranchTrip{}); why != "" {
			t.Errorf("three slots: %q", why)
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = nil
		}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{TempNo: 292}
		}
		if w.ranchGap(e, &ranchTrip{}) == "" {
			t.Error("full roster")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
