package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentPetGuide(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "petGuide", 500, 30, 30)
	other := newChar(t, db, "observer", 500, 31, 30)
	client, observer := &fakeClient{}, &fakeClient{}
	w.Enter(c, client)
	w.Enter(other, observer)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		player := w.players[int(c.ID)]
		w.placeOnFloor(player, 500, 30, 30, 0)
		w.placeOnFloor(w.players[int(other.ID)], 500, 31, 30, 0)
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 500, 30, 31)
		if resident == nil || !player.visible[resident.id] {
			t.Error("missing speaker")
			return
		}

		w.aiActorTell(player, resident, "二代玛蕾菲雅能再领吗？", colorWhite)
		var reply string
		for _, ev := range client.take() {
			if m, ok := ev.(*proto.ChatMsg); ok {
				reply += m.Text
			}
		}
		if !strings.Contains(reply, marefiaRepeat) || !strings.Contains(reply, marefiaBox) || strings.Contains(reply, petRebirthNext) {
			t.Error(reply)
		}
		for _, near := range []bool{false, true} {
			const q = "人物二转需要再领玛蕾菲雅吗"
			if near {
				w.chatLocked(player.id, "near", q, colorWhite, 10)
			} else {
				w.aiActorTell(player, resident, q, colorWhite)
			}
			var messages string
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok {
					messages += m.Text
				}
			}
			if !strings.Contains(messages, marefiaCharacter) {
				t.Error(messages)
			}
			player.nextResidentReply = time.Time{}
		}
		for _, near := range []bool{false, true} {
			client.take()
			observer.take()
			if near {
				w.chatLocked(player.id, "near", "有了79级玛蕾菲雅之后呢？", colorWhite, 10)
			} else {
				w.aiActorTell(player, resident, "想给宠物转生怎么办", colorWhite)
			}
			var got string
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok {
					got += m.Text
				}
			}
			if !strings.Contains(got, petRebirthNext) || !strings.Contains(got, petRebirthCost) || strings.Contains(got, petRebirthStart) == near {
				t.Error(got)
			}
			for _, ev := range observer.take() {
				if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "精灵王") {
					t.Error("broadcast")
				}
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentGuideMarefia(t *testing.T) {
	b := &AIActorBrain{}
	for _, q := range []string{"人物转生后怎么再拿二代玛蕾菲雅", "宠物二转怎么再拿二代玛蕾菲雅", "人物转生后怎么再领二代玛蕾菲雅", "宠物二转怎么再领二代玛蕾菲雅", "二代玛蕾菲雅怎么重复获取？", "MM宠物包", "能不做任务再拿玛雷菲雅吗"} {
		notes := b.residentGuideFor(actorObservation{Message: q})
		if len(notes) != 1 || notes[0].Text != marefiaBox+marefiaRepeat || petRebirthAnswer(q) != notes[0].Text {
			t.Error(q, notes)
		}
	}
	for _, q := range []string{"人物二转需要再领玛蕾菲雅吗", "角色五转需要再领玛蕾菲雅吗", "六转需要再领玛蕾菲雅吗"} {
		if notes := rebirthTopic(q); len(notes) == 0 || petRebirthAnswer(q) != marefiaCharacter {
			t.Error(q, notes)
		}
	}
	if petRebirthAnswer("四洞要再领玛蕾菲雅吗") != "" {
		t.Error("four caves")
	}
	for _, text := range []string{marefiaBox, marefiaRepeat, marefiaCharacter} {
		if len([]rune(text)) > MaxChatRunes {
			t.Error("too long")
		}
	}
}

func TestMarefiaBoxWithoutQuest(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "box", 500, 30, 30)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 80
		e.inv = &inventory{}
		for i, tc := range []struct{ box, temp int }{{24800, 718}, {24818, 401}, {24818, 401}} {
			e.inv[data.EquipSlots] = w.newItem(w.game.Items[tc.box])
			w.itemUse(e, data.EquipSlots, 0)
			m := e.pets.Pets[i]
			if m == nil || m.Level != 1 || m.TempNo != tc.temp || m.Owner != c.ID || e.inv[data.EquipSlots] != nil || e.eventDone(69) || e.eventDone(70) || e.eventDone(180) || w.petTransCheck(e) {
				t.Errorf("box %d failed at %d", tc.box, i)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
