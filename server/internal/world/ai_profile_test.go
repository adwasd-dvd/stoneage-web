package world

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

type loreRequest struct{ instructions, input string }
type loreRecorder chan loreRequest

func (m loreRecorder) Reply(_ context.Context, instructions, input string) (string, error) {
	m <- loreRequest{instructions, input}
	return "等到天亮再进洞。", nil
}

func TestAINPCProfileLoreAndMemoryIsolation(t *testing.T) {
	w, db, g := setup(t)
	h := data.Hometowns[0]
	const event = 39
	a := &data.NPC{Floor: h.Floor, X: h.X + 1, Y: h.Y, Name: "山路向导", Function: "TownPeople"}
	b := &data.NPC{Floor: h.Floor, X: h.X - 1, Y: h.Y, Name: "山路向导", Function: "TownPeople"}
	local := &data.Game{NPCs: map[int][]data.NPC{h.Floor: {*a, *b}}, Floors: g.Floors, Items: g.Items}
	a, b = &local.NPCs[h.Floor][0], &local.NPCs[h.Floor][1]
	ea := &entity{id: 7300000, name: a.Name, kind: "npc", floor: a.Floor, x: a.X, y: a.Y, npc: a}
	eb := &entity{id: 7300001, name: b.Name, kind: "npc", floor: b.Floor, x: b.X, y: b.Y, npc: b}
	model := make(loreRecorder, 4)
	stage := AILoreFact{Event: event, Phase: "active", RequiresItems: []int{2699}, Text: "事件专用线索：北侧石台。"}
	missing := AILoreFact{Event: event, Phase: "active", MissingItems: []int{2699}, Text: "请先找回信物。"}
	cards := []AINPCProfile{
		{ID: "east", Floor: h.Floor, Name: a.Name, At: &[2]int{a.X, a.Y}, Role: "东边向导", Facts: []string{"只熟悉东边。"}, Lore: []AILoreFact{stage, missing}},
		{ID: "west", Floor: h.Floor, Name: b.Name, At: &[2]int{b.X, b.Y}, Role: "西边向导", Facts: []string{"只熟悉西边。"}},
	}
	ambiguous := cards[0]
	ambiguous.At = nil
	if _, err := NewAICatalog(model, local, []AINPCProfile{ambiguous}); err == nil {
		t.Fatal("same-name NPC should require its placement")
	}
	profiles, err := NewAICatalog(model, local, cards)
	if err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		w.UseAIDialogue(context.Background(), profiles...)
		w.floors[h.Floor][ea.id], w.floors[h.Floor][eb.id] = ea, eb
		w.now = func() time.Time { return time.Unix(saEra+500*saDay/1024+1, 0) }
	})
	c := newChar(t, db, "loretest", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	ask := func(n *entity, text string) loreRequest {
		t.Helper()
		cl.take()
		w.Talk(id, n.id)
		menu, ok := findWindow(cl.take(), "select")
		if !ok {
			t.Fatal("missing NPC menu")
		}
		w.NpcWindowReply(id, n.id, menu.Seq, 0, "2")
		input, ok := findWindow(cl.take(), "wideinput")
		if !ok {
			t.Fatal("missing NPC text input")
		}
		w.NpcWindowReply(id, n.id, input.Seq, BtnOK, text)
		select {
		case req := <-model:
			for end := time.Now().Add(time.Second); time.Now().Before(end); {
				if _, ok := findWindow(cl.take(), "widemessage"); ok {
					return req
				}
				time.Sleep(time.Millisecond)
			}
			t.Fatal("missing model reply")
		case <-time.After(time.Second):
			t.Fatal("missing model request")
		}
		return loreRequest{}
	}

	initial := ask(ea, "第一次见面")
	if strings.Contains(initial.instructions, stage.Text) || !strings.Contains(initial.instructions, "东边向导") ||
		!strings.Contains(initial.instructions, "游戏里的夜间，旅人等级 1") ||
		!strings.Contains(initial.instructions, "没有设置出战宠物") {
		t.Fatalf("unexpected initial context: %s", initial.instructions)
	}
	w.Do(func() {
		w.players[id].setEventNow(event)
		w.addItem(w.players[id].inv, w.newItem(g.Items[2699]))
		w.now = func() time.Time { return time.Unix(saEra+800*saDay/1024+1, 0) }
	})
	active := ask(ea, "进行任务时的私人问题")
	if !strings.Contains(active.instructions, stage.Text) || strings.Contains(active.instructions, missing.Text) || !strings.Contains(active.input, "第一次见面") ||
		!strings.Contains(active.instructions, "游戏里的早晨") {
		t.Fatal("active hint or prior dialogue unavailable")
	}
	other := ask(eb, "另一位向导")
	if strings.Contains(other.instructions, stage.Text) || !strings.Contains(other.instructions, "西边向导") ||
		strings.Contains(other.input, "第一次见面") || strings.Contains(other.input, "私人问题") {
		t.Fatal("NPC profiles or memories crossed")
	}
	w.Do(func() { w.takeItems(w.players[id], []itemNeed{{ID: 2699, N: 1}}, false) })
	lost := ask(ea, "道具不小心丢了")
	if !strings.Contains(lost.instructions, missing.Text) || strings.Contains(lost.instructions, stage.Text) || strings.Contains(lost.input, "私人问题") {
		t.Fatal("history exposed a hint after the player lost the required item")
	}
	w.Do(func() { w.players[id].clearEventNow(event) })
	revoked := ask(ea, "回到东边")
	if strings.Contains(revoked.instructions, stage.Text) || strings.Contains(revoked.input, "私人问题") ||
		!strings.Contains(revoked.input, "第一次见面") {
		t.Fatal("history exposed a hint after its quest stage ended")
	}
}

func TestAIGuardObservesNativeChallengeConditions(t *testing.T) {
	w, db, _ := setup(t)
	guard := findNPC(t, w, "NPCEnemy", "sb_dbt.arg")
	c, _ := besideNPC(t, w, db, "aiguardfacts", guard)
	w.Do(func() {
		p := w.players[int(c.ID)]
		if status := w.aiGuardStatus(p, guard); !strings.Contains(status, "相邻一格") {
			t.Errorf("the Ruri guard did not describe its actual entry point: %s", status)
		}
		guardWithQuest := *guard
		npc := *guard.npc
		npc.Arg += "\nB_evnow:39\n"
		guardWithQuest.npc = &npc
		if status := w.aiGuardStatus(p, &guardWithQuest); !strings.Contains(status, "没有满足") || strings.Contains(status, "39") {
			t.Errorf("condition should be visible without exposing hidden quest requirements: %s", status)
		}
		p.setEventNow(39)
		if status := w.aiGuardStatus(p, &guardWithQuest); !strings.Contains(status, "相邻一格") {
			t.Errorf("the challenge did not become available after fulfilling the native condition: %s", status)
		}
	})
}
