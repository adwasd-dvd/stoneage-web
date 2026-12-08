package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestResidentAnswersNearbyHumanOnce(t *testing.T) {
	w, db, _ := setup(t)
	player := newChar(t, db, "localhero", 1000, 47, 82)
	client := &fakeClient{}
	w.Enter(player, client)
	var named *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		// Keep the two fixtures in earshot while the world handles the chat.
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e := w.players[int(player.ID)]
		w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
		named = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], e.floor, e.x, e.y)
	})
	if named == nil {
		t.Fatal("second resident did not spawn")
	}
	client.take()
	w.Chat(int(player.ID), "near", named.name+"，你好！", 0, 3)
	w.Chat(int(player.ID), "near", "还有人吗？", 0, 3)
	var replies []*proto.ChatMsg
	for _, event := range client.take() {
		if msg, ok := event.(*proto.ChatMsg); ok && msg.Channel == "near" && msg.FromID != int(player.ID) {
			replies = append(replies, msg)
		}
	}
	if len(replies) != 1 || replies[0].FromID != named.id || !strings.Contains(replies[0].Text, "你好") {
		t.Fatalf("expected one public reply from the addressed resident, got %+v", replies)
	}
	model := make(actorBrainRecorder, 1)
	w.Do(func() {
		w.UseAIDialogue(t.Context())
		w.UseAIActorBrain(NewAIDialogue(model, named.floor, "", "").NewActorBrain())
		w.players[int(player.ID)].nextResidentReply = time.Time{}
	})
	w.Chat(int(player.ID), "near", "你打过哪些怪", 0, 3)
	select {
	case request := <-model:
		if !strings.Contains(request.input, "previousExchange") || !strings.Contains(request.input, "你打过哪些怪") {
			t.Errorf("the model did not receive the nearby follow-up and previous reply: %s", request.input)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("follow-up without an explicit name was not routed to the first resident")
	}
	waitActorCondition(t, w, func() bool {
		return w.players[int(player.ID)].residentConversation.reply == "我们一起打同一个目标。"
	})
}

func TestResidentCollectsPlayerDroppedItemsAndGold(t *testing.T) {
	w, db, game := setup(t)
	player := newChar(t, db, "localdropper", 1000, 47, 82)
	w.Enter(player, &fakeClient{})
	var resident *entity
	var itemID int
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		// Drive the resident explicitly below so a background tick cannot
		// consume the drop or start the loot polling cooldown first.
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e := w.players[int(player.ID)]
		resident = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
		for _, def := range game.Items {
			if residentMeat(def) {
				e.inv[data.EquipSlots] = w.newItem(def)
				itemID = def.ID
				break
			}
		}
		e.char.Gold = 50
	})
	if resident == nil || itemID == 0 {
		t.Fatal("missing resident or a legal ration")
	}
	w.ItemDrop(int(player.ID), data.EquipSlots)
	w.Do(func() {
		if !w.collectResidentLoot(resident) {
			t.Error("resident did not pick up the dropped ration")
		}
		for _, item := range resident.inv {
			if item != nil && item.ID == itemID {
				return
			}
		}
		t.Error("picked item did not reach the resident's inventory")
	})
	w.GoldDrop(int(player.ID), 25)
	w.Do(func() {
		resident.aiActor.resident.nextLootCheck = time.Time{}
		resident.char.Level, resident.char.HP, resident.char.Gold = 35, 1, 0
		resident.aiActor.resident.clinicVisited = true
		before := resident.char.Gold
		if !w.collectResidentLoot(resident) || resident.char.Gold != before+25 {
			t.Error("resident did not pick up the native pile of 25 stone")
		}
		if r := resident.aiActor.resident; !r.returning || r.clinicVisited {
			t.Error("a newly affordable clinic should be scheduled after picking up the stone")
		}
	})
}
