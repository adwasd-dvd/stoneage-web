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

type pendingDialogueCall struct {
	ctx   context.Context
	reply chan string
}

type pendingDialogueModel chan pendingDialogueCall

func (m pendingDialogueModel) Reply(ctx context.Context, _, _ string) (string, error) {
	call := pendingDialogueCall{ctx: ctx, reply: make(chan string, 1)}
	m <- call
	// Simulate an upstream response arriving even though the player cancelled.
	return <-call.reply, nil
}

func TestAIDialogueCancelKeepsLateReplyOutOfNewConversation(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	n := &entity{id: 7900001, name: "路边向导", kind: "npc", floor: h.Floor, x: h.X, y: h.Y,
		npc: &data.NPC{Name: "路边向导", Function: "TownPeople"}}
	model := make(pendingDialogueModel, 2)
	d := NewAIDialogue(model, n.floor, n.name, "你熟悉村里的路。")
	w.Do(func() {
		w.UseAIDialogue(context.Background(), d)
		w.floors[h.Floor][n.id] = n
	})
	c := newChar(t, db, "aidialoguecancel", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	begin := func(question string) (*proto.NpcWindow, pendingDialogueCall) {
		t.Helper()
		cl.take()
		w.Talk(id, n.id)
		menu, ok := findWindow(cl.take(), "select")
		if !ok {
			t.Fatal("NPC menu did not open")
		}
		w.NpcWindowReply(id, n.id, menu.Seq, 0, "2")
		input, ok := findWindow(cl.take(), "wideinput")
		if !ok {
			t.Fatal("NPC dialogue input did not open")
		}
		w.NpcWindowReply(id, n.id, input.Seq, BtnOK, question)
		waiting, ok := findWindow(cl.take(), "select")
		if !ok || waiting.Buttons != BtnCancel || !strings.Contains(waiting.Text, "正在考虑") {
			t.Fatalf("expected a cancellable thinking window, got %#v", waiting)
		}
		select {
		case call := <-model:
			t.Cleanup(func() { close(call.reply) })
			return waiting, call
		case <-time.After(time.Second):
			t.Fatal("model did not begin")
			return nil, pendingDialogueCall{}
		}
	}
	oldWindow, old := begin("取消前的问题")
	w.NpcWindowReply(id, n.id, oldWindow.Seq, BtnCancel, "")
	select {
	case <-old.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("cancel did not reach the model request")
	}
	newWindow, fresh := begin("重新问的问题")
	if newWindow.Seq == oldWindow.Seq {
		t.Fatal("thinking windows reused a sequence")
	}
	w.NpcWindowReply(id, n.id, oldWindow.Seq, BtnCancel, "")
	old.reply <- "迟到的回答。"
	for deadline := time.Now().Add(time.Second); len(d.slots) > 1 && time.Now().Before(deadline); {
		time.Sleep(time.Millisecond)
	}
	w.Do(func() {
		p := w.players[id]
		if p.window == nil || p.window.seq != newWindow.Seq || p.aiPending == nil || len(p.aiTurns) != 0 || fresh.ctx.Err() != nil {
			t.Error("late response or outdated cancellation changed the newer conversation")
		}
	})
	fresh.reply <- "新的回答。"
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		if response, ok := findWindow(cl.take(), "widemessage"); ok {
			if !strings.Contains(response.Text, "新的回答") {
				t.Fatalf("unexpected reply: %s", response.Text)
			}
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("the newer conversation never received its answer")
}
