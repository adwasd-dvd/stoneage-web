package world

import (
	"strings"
	"testing"
	"time"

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
