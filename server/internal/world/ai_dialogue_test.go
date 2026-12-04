package world

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type recordingDialogue chan string

func (m recordingDialogue) Reply(_ context.Context, _, input string) (string, error) {
	m <- input
	return "路标旁边有饮水处。", nil
}

func TestAIDialogueNativeWindowAndMemory(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	model := make(recordingDialogue, 3)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	npc := &entity{id: 7900000, name: "巡路员", kind: "npc", floor: h.Floor, x: h.X, y: h.Y,
		npc: &data.NPC{Name: "巡路员", Function: "TownPeople", Text: "请沿路走。"}}
	w.Do(func() {
		w.UseAIDialogue(ctx, NewAIDialogue(model, h.Floor, npc.name, "巡路员知道附近的饮水处。"))
		w.floors[h.Floor][npc.id] = npc
	})
	character := newChar(t, db, "aidialogue1", h.Floor, h.X, h.Y)
	player := int(character.ID)
	client := &fakeClient{}
	w.Enter(character, client)
	client.take()

	w.Talk(player, npc.id)
	menu, ok := find[*proto.NpcWindow](client.take())
	if !ok || menu.Kind != "select" || !strings.Contains(menu.Text, "自由交谈") {
		t.Fatalf("expected native AI menu, got %#v", menu)
	}
	w.NpcWindowReply(player, npc.id, menu.Seq, 0, "1")
	if original, ok := find[*proto.NpcTalk](client.take()); !ok || original.Text != "请沿路走。" {
		t.Fatalf("ordinary option did not reach NPC interaction: %#v", original)
	}
	w.Talk(player, npc.id)
	w.NpcWindowReply(player, npc.id, menu.Seq, 0, "2")
	input, ok := findWindow(client.take(), "wideinput")
	if !ok {
		t.Fatal("did not open native text input")
	}
	w.NpcWindowReply(player, npc.id, input.Seq, BtnOK, "附近有水吗？")
	select {
	case request := <-model:
		if !strings.Contains(request, "附近有水吗") {
			t.Fatalf("input lost: %s", request)
		}
	case <-time.After(time.Second):
		t.Fatal("model was not called")
	}
	deadline := time.Now().Add(3 * time.Second)
	key := fmt.Sprintf("ai-dialogue:%q:%d:%q:%d", w.Name, h.Floor, npc.name, character.ID)
	var gotReply bool
	for time.Now().Before(deadline) {
		if reply, ok := findWindow(client.take(), "widemessage"); ok {
			gotReply = strings.Contains(reply.Text, "路标旁边")
		}
		saved, err := db.GetKV(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		if gotReply && strings.Contains(saved, "附近有水吗") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !gotReply {
		t.Fatal("missing native reply window")
	}
	w.Leave(player, client)
	w.Enter(character, client)
	w.Chat(player, "near", "/npc 再说一次", 0, 1)
	select {
	case request := <-model:
		if !strings.Contains(request, "附近有水吗") || !strings.Contains(request, "再说一次") {
			t.Fatalf("rejoin did not load the saved history: %s", request)
		}
	case <-time.After(time.Second):
		t.Fatal("model was not called after rejoin")
	}
}

func findWindow(messages []proto.Message, kind string) (*proto.NpcWindow, bool) {
	for _, message := range messages {
		if win, ok := message.(*proto.NpcWindow); ok && win.Kind == kind {
			return win, true
		}
	}
	return nil, false
}
