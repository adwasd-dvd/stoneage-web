package tests

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/coder/websocket"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/server"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

// Test connections keep the real HTTP upgrade and WebSocket frame handling in memory.
type gamePipeListener struct {
	connections chan net.Conn
	closed      chan struct{}
	once        sync.Once
}

func (l *gamePipeListener) Accept() (net.Conn, error) {
	select {
	case conn := <-l.connections:
		return conn, nil
	case <-l.closed:
		return nil, net.ErrClosed
	}
}

func (l *gamePipeListener) Close() error {
	l.once.Do(func() { close(l.closed) })
	return nil
}

func (*gamePipeListener) Addr() net.Addr { return &net.TCPAddr{} }

func (l *gamePipeListener) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	var err error
	select {
	case l.connections <- server:
		return client, nil
	case <-l.closed:
		err = net.ErrClosed
	case <-ctx.Done():
		err = ctx.Err()
	}
	client.Close()
	server.Close()
	return nil, err
}

type trailDialogueFixture struct{}

const testTrailQuestion = "我能用补给换通行吗？"
const testAidQuestion = "我刚来，能送我点补给吗？"

func (trailDialogueFixture) Reply(_ context.Context, instructions, input string) (string, error) {
	if strings.Contains(input, `"question":"`+testAidQuestion+`"`) {
		if !strings.Contains(instructions, "运气") || !strings.Contains(instructions, "giftAid 的 itemId=1510") {
			return "", errors.New("model did not receive the player's gameplay status and current aid options")
		}
		return `{"reply":"这瓶给你路上备用。","action":"giftAid","itemId":1510}`, nil
	}
	if !strings.Contains(input, testTrailQuestion) || !strings.Contains(instructions, "itemId=1500") || !strings.Contains(instructions, "itemId=1510") {
		return "", errors.New("model did not receive the player's question and current barter option")
	}
	return `{"reply":"可以用补给换取通行。","action":"passItem","itemId":1500}`, nil
}

func TestAIOverGameWebSocket(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../gamedata"
		if _, err := os.Stat(dir); os.IsNotExist(err) {
			t.Skip("没有原版数据")
		}
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ai-world.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	w := world.New(game, db, log, 1)
	w.UseAIDialogue(ctx, world.NewAIDialogue(trailDialogueFixture{}, 0, "", ""))
	if err := w.InstallAITrail(); err != nil {
		t.Fatal(err)
	}
	if err := w.LoadAIActors(ctx, 1); err != nil {
		t.Fatal(err)
	}
	go w.Run(ctx)
	handler := &server.Server{Lines: []*server.Line{{ID: 1, Name: "测试线", Group: "测试区", World: w}}, Store: db, Log: log}
	listener := &gamePipeListener{connections: make(chan net.Conn), closed: make(chan struct{})}
	httpServer := &http.Server{Handler: handler}
	go httpServer.Serve(listener)
	t.Cleanup(func() { httpServer.Close() })
	options := &websocket.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{DialContext: listener.dial}}}
	first := dialWithOptions(t, "ws://game.test/ws", options)
	t.Cleanup(func() { first.conn.CloseNow() })
	second := dialWithOptions(t, "ws://game.test/ws", options)
	t.Cleanup(func() { second.conn.CloseNow() })
	first.login("trailguide", "石路旅客", 1)
	second.login("trailbuddy", "结伴旅客", 1)

	var npcID, actorID int
	seen := func(m map[string]any) bool {
		for _, obj := range m["objs"].([]any) {
			o := obj.(map[string]any)
			name, _ := o["name"].(string)
			if name == "巡路员阿砾" {
				npcID = num(o, "id")
			}
			if strings.HasSuffix(name, "·AI") && o["kind"] == "player" {
				actorID = num(o, "id")
			}
		}
		return npcID != 0 && actorID != 0
	}
	first.expect("ObjAppear", seen)
	second.expect("ObjAppear", func(m map[string]any) bool {
		for _, obj := range m["objs"].([]any) {
			if num(obj.(map[string]any), "id") == actorID {
				return true
			}
		}
		return false
	})
	awaitWindow := func(c *client, kind string) map[string]any {
		return c.expect("NpcWindow", func(m map[string]any) bool { return m["kind"] == kind && num(m, "id") == npcID })
	}
	reply := func(c *client, win map[string]any, button int, input string) {
		c.send(&proto.NpcWindowReply{ID: npcID, Seq: num(win, "seq"), Button: button, Data: input})
	}

	first.send(&proto.Talk{ID: npcID})
	reply(first, awaitWindow(first, "select"), 0, "2")
	reply(first, awaitWindow(first, "wideinput"), world.BtnOK, testAidQuestion)
	aid := awaitWindow(first, "widemessage")
	if text, _ := aid["text"].(string); num(aid, "buttons") != world.BtnYesNo || !strings.Contains(text, "这瓶给你路上备用") || !strings.Contains(text, "免费领取 1 件气力回复药") {
		t.Fatalf("expected a native aid confirmation with the character's reply, got %v", aid)
	}
	reply(first, aid, world.BtnYes, "")
	first.expect("Inventory", func(m map[string]any) bool {
		items, _ := m["items"].([]any)
		for _, item := range items {
			if num(item.(map[string]any), "id") == 1510 {
				return true
			}
		}
		return false
	})
	if result := awaitWindow(first, "widemessage"); !strings.Contains(result["text"].(string), "已免费领取") {
		t.Fatalf("expected aid fulfillment, got %v", result)
	}

	first.send(&proto.Talk{ID: npcID})
	reply(first, awaitWindow(first, "select"), 0, "1")
	reply(first, awaitWindow(first, "message"), world.BtnYes, "")
	reply(first, awaitWindow(first, "select"), 0, "4")
	reply(first, awaitWindow(first, "wideinput"), world.BtnOK, testTrailQuestion)
	quote := awaitWindow(first, "widemessage")
	if num(quote, "buttons") != world.BtnYesNo || !strings.Contains(quote["text"].(string), "免战通行") {
		t.Fatalf("expected a native offer confirmation, got %v", quote)
	}
	reply(first, quote, world.BtnNo, "")
	declined := awaitWindow(first, "widemessage")
	if !strings.Contains(declined["text"].(string), "已取消") {
		t.Fatalf("expected to stay in the conversation after declining, got %v", declined)
	}
	reply(first, declined, world.BtnOK, "")
	reply(first, awaitWindow(first, "wideinput"), world.BtnOK, testTrailQuestion)
	retry := awaitWindow(first, "widemessage")
	if num(retry, "seq") == num(quote, "seq") || num(retry, "buttons") != world.BtnYesNo {
		t.Fatalf("expected a fresh confirmation after renegotiating, got %v", retry)
	}
	reply(first, retry, world.BtnYes, "")
	if next := first.expect("EnterFloor"); num(next, "floor") == data.Hometowns[0].Floor {
		t.Fatalf("the trade did not lead into the village: %v", next)
	}

	second.send(&proto.Talk{ID: npcID})
	menu := awaitWindow(second, "select")
	if !strings.Contains(menu["text"].(string), "接下巡路委托") {
		t.Fatalf("another player inherited the first player's permit: %v", menu)
	}
	reply(second, menu, 0, "1")
	reply(second, awaitWindow(second, "message"), world.BtnYes, "")
	const healingSupply = 1500
	var supplySlot int
	second.expect("Inventory", func(m map[string]any) bool {
		items, _ := m["items"].([]any)
		for _, item := range items {
			if o := item.(map[string]any); num(o, "id") == healingSupply {
				supplySlot = num(o, "slot")
				return true
			}
		}
		return false
	})
	awaitWindow(second, "select")
	second.send(&proto.Chat{Channel: "near", Text: "/companion"})
	member := second.expect("PartyMember", func(m map[string]any) bool { return num(m, "slot") == 1 && m["used"] == true })
	if !strings.HasSuffix(member["name"].(string), "·AI") || num(member, "level") <= 0 {
		t.Fatalf("expected an AI profile in the native party, got %v", member)
	}
	second.send(&proto.Chat{Channel: "near", Text: "/companion trade"})
	if trade := second.expect("TradeOpen"); num(trade, "id") != num(member, "id") {
		t.Fatalf("the party leader opened trade with the wrong actor: %v", trade)
	}
	second.send(&proto.Trade{Cmd: "item", Slot: supplySlot})
	price := max(1, game.Items[healingSupply].Cost/3)
	if quote := second.expect("TradeGold"); num(quote, "amount") != price {
		t.Fatalf("companion did not offer the correct trade price: %v", quote)
	}
	second.send(&proto.Trade{Cmd: "lock"})
	second.expect("TradeState", func(m map[string]any) bool { return m["state"] == "locked" })
	second.send(&proto.Trade{Cmd: "ok"})
	second.expect("TradeClose")
	update := second.expect("Inventory")
	if num(update, "gold") != price {
		t.Fatalf("trade proceeds were not credited: %v", update)
	}
	if items, _ := update["items"].([]any); len(items) != 0 {
		t.Fatalf("sold supplies remained in the player's bag: %v", items)
	}
	for _, c := range []*client{first, second} {
		c.send(&proto.Logout{})
		c.expect("CharListResult")
	}
}
