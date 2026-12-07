package tests

import (
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/server"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func TestAngelMissionThroughWebSocket(t *testing.T) {
	dir, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_MISSION_PACK")
	if dir == "" || pack == "" {
		t.Skip("set the shipped game data and the reference mission pack")
	}
	ctx := t.Context()
	sandbox := t.TempDir()
	db, err := store.OpenSQLite(filepath.Join(sandbox, "angel-protocol.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	url := startAngelProtocolServer(t, sandbox, dir, pack, db)
	home := data.Hometowns[0]

	enter := func(account, name string) (*client, store.Character) {
		t.Helper()
		acct, err := db.CreateAccount(ctx, account, testPw, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		char, err := db.CreateCharacter(ctx, store.Character{
			AccountID: acct.ID, Name: name, Sprite: 100000, Level: 100, Floor: home.Floor,
			X: home.X, Y: home.Y, Vital: 10, Str: 10, EndEvents: "4,81,102",
		})
		if err != nil {
			t.Fatal(err)
		}
		c := dial(t, url)
		t.Cleanup(func() { c.conn.CloseNow() })
		c.send(&proto.Login{Account: account, Password: testPw})
		if auth := c.expect("AuthResult"); auth["ok"] != true {
			t.Fatalf("stage login failed: %v", auth)
		}
		c.expect("ServerList")
		c.send(&proto.SelectLine{ID: 1})
		c.expect("LineSelected")
		c.send(&proto.CharList{})
		c.expect("CharListResult")
		c.send(&proto.CharEnter{ID: int(char.ID)})
		c.expect("EnterFloor")
		c.expect("GmMenu")
		return c, char
	}
	angel, ac := enter("angelstage", "测试使者")
	hero, hc := enter("herostage", "测试勇者")
	angel.send(&proto.GmCommand{Text: "/angelcreate angelstage herostage 1"})
	prompt := angel.expect("NpcWindow")
	if num(prompt, "seq") != 520 || num(prompt, "buttons") != world.BtnYesNo {
		t.Fatalf("incorrect invitation payload: %v", prompt)
	}
	angel.send(&proto.NpcWindowReply{Seq: num(prompt, "seq"), Button: world.BtnYes})
	items := angel.expect("Inventory", func(m map[string]any) bool { return protocolItemSlot(m, 2885) >= 0 })
	if protocolItemSlot(items, 2884) < 0 {
		t.Fatalf("the angel should receive both bound tokens: %v", items)
	}
	hero.send(&proto.GmCommand{Text: fmt.Sprintf("/warp %d %d %d", home.Floor, home.X+1, home.Y)})
	hero.expect("EnterFloor")
	hero.send(&proto.SetFlags{Flags: 1 << 4}) // fsTrade
	hero.expect("Flags", func(m map[string]any) bool { return num(m, "flags")&(1<<4) != 0 })
	angel.send(&proto.Turn{Dir: 5}) // face east, toward the hero
	angel.send(&proto.Trade{Cmd: "request"})
	hero.expect("TradeOpen", func(m map[string]any) bool { return num(m, "id") == int(ac.ID) })
	angel.expect("TradeOpen", func(m map[string]any) bool { return num(m, "id") == int(hc.ID) })
	angel.send(&proto.Trade{Cmd: "item", Slot: protocolItemSlot(items, 2885), Amount: 1})
	hero.expect("TradeItem")
	angel.send(&proto.Trade{Cmd: "lock"})
	hero.expect("TradeState", func(m map[string]any) bool { return m["state"] == "locked" })
	hero.send(&proto.Trade{Cmd: "lock"})
	angel.expect("TradeState", func(m map[string]any) bool { return m["state"] == "locked" })
	angel.send(&proto.Trade{Cmd: "ok"})
	hero.send(&proto.Trade{Cmd: "ok"})
	hero.expect("TradeClose")
	hero.expect("Inventory", func(m map[string]any) bool { return protocolItemSlot(m, 2885) >= 0 })
	hero.send(&proto.Logout{})
	hero.expect("CharListResult")
	hero.send(&proto.CharEnter{ID: int(hc.ID)})
	hero.expect("Inventory", func(m map[string]any) bool { return protocolItemSlot(m, 2885) >= 0 })
	hero.expect("EnterFloor")

	// The world replay covers the previous quests and battle. Here GM commands
	// prepare the earthen trophy and the dialogue flags for protocol verification.
	for _, command := range []string{"/event 224 done", "/event 225 done", "/event 226 now", "/item 2894"} {
		hero.send(&proto.GmCommand{Text: command})
		hero.expect("ChatMsg", func(m map[string]any) bool { return m["from"] == "GM" })
	}
	carf := protocolNPC(t, hero, "卡尔夫", 7129, 35, 21)
	hero.send(&proto.Talk{ID: carf})
	accept := hero.expect("NpcWindow")
	if num(accept, "buttons")&world.BtnYes == 0 {
		t.Fatalf("Carf did not accept the bound hero's trophy: %v", accept)
	}
	hero.send(&proto.NpcWindowReply{ID: carf, Seq: num(accept, "seq"), Button: world.BtnYes})
	thanks := hero.expect("NpcWindow")
	hero.send(&proto.NpcWindowReply{ID: carf, Seq: num(thanks, "seq"), Button: world.BtnOK})
	hero.expect("Inventory", func(m map[string]any) bool { return protocolItemSlot(m, 2894) < 0 })

	for _, role := range []struct {
		client  *client
		token   int
		rewards []int
	}{
		{hero, 2885, []int{2903, 2904, 2905, 2906, 2907}},
		{angel, 2884, []int{2386, 20130, 20128, 18548, 19692, 19549}},
	} {
		rewardNPC := protocolNPC(t, role.client, "流浪旅人", 1000, 73, 72)
		role.client.send(&proto.Talk{ID: rewardNPC})
		reward := role.client.expect("Inventory", func(m map[string]any) bool {
			return protocolItemSlot(m, role.token) < 0
		})
		got := 0
		for _, id := range role.rewards {
			if protocolItemSlot(reward, id) >= 0 {
				got++
			}
		}
		if got != 1 {
			t.Fatalf("expected one original reward for token %d: %v", role.token, reward)
		}
		window := role.client.expect("NpcWindow")
		if !strings.Contains(fmt.Sprint(window["text"]), "除去魔兽") {
			t.Fatalf("incorrect reward dialogue: %v", window)
		}
	}
	m, err := db.FindAngelMission(ctx, store.AngelMissionActor{ID: hc.ID})
	if err != nil || m.State != store.AngelMissionHeroComplete || !m.AngelClaimed || !m.HeroClaimed {
		t.Fatalf("WebSocket settlement did not persist both claims: %+v, %v", m, err)
	}
}

func startAngelProtocolServer(t *testing.T, sandbox, dir, pack string, db store.Store) string {
	t.Helper()
	if binary := os.Getenv("STONEAGE_TEST_SERVER_BINARY"); binary != "" {
		for _, path := range []*string{&dir, &pack, &binary} {
			full, err := filepath.Abs(*path)
			if err != nil {
				t.Fatal(err)
			}
			*path = full
		}
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		if err := l.Close(); err != nil {
			t.Fatal(err)
		}
		config := fmt.Sprintf("addr: %q\ndata: %q\nfishingAreaData: %q\ndb: angel-protocol.db\n"+
			"gms: [angelstage, herostage]\ngroups: [{name: Test, lines: [Line]}]\n", addr, dir, pack)
		if err := os.WriteFile(filepath.Join(sandbox, "config.yaml"), []byte(config), 0600); err != nil {
			t.Fatal(err)
		}
		var logs bytes.Buffer
		cmd := exec.CommandContext(t.Context(), binary)
		cmd.Dir = sandbox
		cmd.Env = append(os.Environ(), "STONEAGE_AI_PLAYERS=0", "STONEAGE_AI_UNIFIED_WORLD=0")
		cmd.Stdout, cmd.Stderr = &logs, &logs
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- cmd.Wait(); close(done) }()
		t.Cleanup(func() {
			cmd.Process.Kill()
			<-done
		})
		timeout := time.NewTimer(10 * time.Second)
		defer timeout.Stop()
		for {
			if conn, err := net.DialTimeout("tcp", addr, 100*time.Millisecond); err == nil {
				conn.Close()
				return "ws://" + addr + "/ws"
			}
			select {
			case err := <-done:
				t.Fatalf("candidate did not start: %v\n%s", err, logs.String())
			case <-timeout.C:
				t.Fatal("candidate did not listen within ten seconds")
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	game, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyAngelMissionData(pack); err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := world.New(game, db, log, 1)
	w.GMs = map[string]bool{"angelstage": true, "herostage": true}
	go w.Run(t.Context())
	srv := httptest.NewServer(&server.Server{
		Lines: []*server.Line{{ID: 1, Group: "测试区", Name: "一线", World: w}},
		Store: db, Log: log, GMs: w.GMs,
	})
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http")
}

func protocolItemSlot(msg map[string]any, id int) int {
	items, _ := msg["items"].([]any)
	for _, item := range items {
		row := item.(map[string]any)
		if num(row, "id") == id {
			return num(row, "slot")
		}
	}
	return -1
}

func protocolNPC(t *testing.T, c *client, name string, floor, x, y int) int {
	t.Helper()
	c.send(&proto.GmCommand{Text: fmt.Sprintf("/warp %d %d %d", floor, x+1, y)})
	c.expect("EnterFloor", func(m map[string]any) bool {
		return num(m, "floor") == floor && num(m, "x") == x+1 && num(m, "y") == y
	})
	var id int
	c.expect("ObjAppear", func(m map[string]any) bool {
		objs, _ := m["objs"].([]any)
		for _, obj := range objs {
			row := obj.(map[string]any)
			if row["name"] == name && num(row, "x") == x && num(row, "y") == y {
				id = num(row, "id")
				return id > 0
			}
		}
		return false
	})
	return id
}
