package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

type doctorClient struct {
	fakeClient
	onReward func()
}

func (c *doctorClient) Send(m proto.Message) {
	c.fakeClient.Send(m)
	if msg, ok := m.(*proto.ChatMsg); ok && strings.HasPrefix(msg.Text, "拿到") && c.onReward != nil {
		check := c.onReward
		c.onReward = nil
		check()
	}
}

func TestDoctorExchangeSave(t *testing.T) {
	for _, scenario := range []string{"full", "missing-reward"} {
		t.Run(scenario, func(t *testing.T) {
			w, db, g := setup(t)
			n := findNPC(t, w, "ExChangeMan", "sainasu/event/event15_1")
			c := newChar(t, db, "doctor", n.floor, n.x+1, n.y)
			client := &doctorClient{}
			w.Enter(c, client)
			id := int(c.ID)
			w.Do(func() {
				p := w.players[id]
				w.placeOnFloor(p, n.floor, n.x+1, n.y, 2)
				p.setEventDone(15)
				p.setEventNow(16)
				if scenario == "missing-reward" {
					def := *n.npc
					def.Arg = strings.Replace(def.Arg, "GetPet:95", "GetPet:99999999", 1)
					n.npc = &def
				}
			})
			en := enemyOfTemp(t, g, 191)
			for i := range PetSlots {
				givePet(t, w, id, en, 30+i)
			}
			read := func() store.Character {
				if !w.Flush(8 * time.Second) {
					t.Error("flush")
					return store.Character{}
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Error(err)
				}
				return saved
			}
			before := read()
			cl := &client.fakeClient
			cl.take()
			offer, _ := exTalk(w, cl, id, n)
			if offer == nil || !strings.Contains(offer.Text, "交出以下 1 只") {
				t.Fatal("missing offer")
			}
			thanks, _ := exReply(w, cl, id, n, offer, BtnYes)
			if thanks == nil {
				t.Fatal("missing acknowledgement")
			}
			// Drain queued saves at the reward notification, after removal but
			// before the NPC has closed event 16. Readers must still see the old party.
			client.onReward = func() {
				mid := read()
				if mid.Pets != before.Pets || mid.NowEvents != before.NowEvents || mid.EndEvents != before.EndEvents {
					t.Error("stored partial hand-in before reward")
				}
			}
			exReply(w, cl, id, n, thanks, BtnOK)
			after := read()
			w.Do(func() {
				p := w.players[id]
				if scenario == "missing-reward" {
					if !p.eventNow(16) || p.eventDone(16) || client.onReward == nil || after.Pets != before.Pets || p.pets.String() != before.Pets {
						t.Error("invalid reward cost a pet or advanced event")
					}
					return
				}
				if client.onReward != nil || p.eventNow(16) || !p.eventDone(16) || after.Fame != before.Fame+120 || after.EndEvents != p.char.EndEvents || after.NowEvents != p.char.NowEvents || after.Pets != p.pets.String() {
					t.Error("incomplete exchange snapshot")
				}
				roster := parsePets(after.Pets)
				for i, pet := range roster.Pets {
					if pet == nil || i == 0 && pet.EnemyID != 95 || i != 0 && (pet.TempNo != 191 || pet.Level != 30+i) {
						t.Errorf("unexpected pet in slot %d", i)
					}
				}
			})
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func TestExchangePetDraw(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		for id, want := range map[string]int{"95": 95, "95*1": 95, "2515*1": 2515} {
			pet := w.exDrawPet(id)
			if pet == nil || pet.EnemyID != want {
				t.Errorf("GetPet %q must select %d", id, want)
			}
		}
		for _, id := range []string{"", "unknown", "99999999"} {
			if w.exDrawPet(id) != nil {
				t.Errorf("bad GetPet %q gave a reward", id)
			}
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// An intermediate save here could leave the player with the new pet and
// fame but neither the active nor the completed event. Drain the real writer
// before exAccDone would submit its final character snapshot.
func TestDoctorFameWaitsForFlags(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "fame", 11006, 11, 12)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		p := w.players[int(c.ID)]
		read := func() store.Character {
			if !w.Flush(8 * time.Second) {
				t.Error("flush")
				return store.Character{}
			}
			got, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Error(err)
			}
			return got
		}
		p.setEventDone(15)
		p.setEventNow(16)
		w.saveProgress(p)
		before := read()
		w.exEndFlags(p, "EndSetFlg:16", 16)
		mid := read()
		if mid.Fame != before.Fame || mid.NowEvents != before.NowEvents || mid.EndEvents != before.EndEvents {
			t.Error("fame saved the unfinished exchange")
		}
		w.exEndFlags(p, "EndSetFlg:16", 16)
		w.saveProgress(p)
		after := read()
		if after.Fame != before.Fame+120 || after.NowEvents != p.char.NowEvents || after.EndEvents != p.char.EndEvents || !p.eventDone(16) || p.eventNow(16) {
			t.Error("completion flags or one-time fame missing")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
