package tests

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

// Run against an isolated server using its WebSocket URL and its disposable SQLite database.
func TestTrainingCampaignPublicProtocol(t *testing.T) {
	url := os.Getenv("STONEAGE_TRAINING_PROBE_WS")
	if url == "" {
		t.Skip("training fixture disabled")
	}
	game, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	x, y, dir := 0, 0, -1
	for d, offset := range world.MOVE {
		px, py := 71-offset[0], 64-offset[1]
		if !game.Tiles.Walkable(game.Floors[2000], px, py) {
			continue
		}
		if _, warp := game.WarpAt(2000, px, py); warp {
			continue
		}
		taken := false
		for _, npc := range game.NPCs[2000] {
			if npc.X == px && npc.Y == py {
				taken = true
				break
			}
		}
		if !taken {
			x, y, dir = px, py, d
			break
		}
	}
	if dir < 0 {
		t.Fatal("no walkable start tile")
	}
	db, err := store.OpenSQLite(os.Getenv("STONEAGE_TRAINING_PROBE_DB"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	name := os.Getenv("STONEAGE_TRAINING_PROBE_NAME") + "cv"
	var secret [16]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	pw := hex.EncodeToString(secret[:])
	a, err := db.CreateAccount(t.Context(), name, pw, pw)
	if err != nil {
		t.Fatal(err)
	}
	// This strengthened isolation fixture measures settlement and save continuity.
	ch, err := db.CreateCharacter(t.Context(), store.Character{AccountID: a.ID, Name: name, Sprite: 100000, Floor: 2000, X: x, Y: y, Dir: dir, Level: 21, Hometown: 1, Vital: 120, Str: 220, Tgh: 150, Dex: 120, Earth: 10, Gold: 321})
	if err != nil {
		t.Fatal(err)
	}
	c := dial(t, url)
	t.Cleanup(func() { c.conn.CloseNow() })
	c.send(&proto.Login{Account: name, Password: pw})
	if c.expect("AuthResult")["ok"] != true {
		t.Fatal("probe login failed")
	}
	c.expect("ServerList")
	c.send(&proto.SelectLine{ID: 1})
	c.expect("LineSelected")
	c.send(&proto.CharEnter{ID: int(ch.ID)})
	c.expect("EnterFloor", func(m map[string]any) bool { return num(m, "floor") == 2000 })
	// The full published AssistCatalog is about 2.8 MiB in one WebSocket message.
	c.conn.SetReadLimit(4 << 20)
	c.send(&proto.AssistCatalogReq{})
	const id = "fishing-training-140"
	c.expect("AssistCatalog", func(m map[string]any) bool {
		entries, _ := m["scripts"].([]any)
		for _, raw := range entries {
			entry := raw.(map[string]any)
			if entry["id"] == id {
				reason, _ := entry["reason"].(string)
				if reason != "" {
					t.Fatal(reason)
				}
				return entry["native"] == true
			}
		}
		return false
	})
	c.send(&proto.AssistTaskControl{ID: id, Action: "start"})
	c.expect("AssistTaskStatus", func(m map[string]any) bool { return m["id"] == id && m["state"] == "running" })
	c.expect("EnterFloor", func(m map[string]any) bool { return num(m, "floor") == 10001 })
	c.send(&proto.AssistTaskControl{ID: id, Action: "pause"})
	c.expect("AssistTaskStatus", func(m map[string]any) bool { return m["state"] == "paused" })
	c.send(&proto.AssistTaskControl{ID: id, Action: "resume"})
	c.expect("AssistTaskStatus", func(m map[string]any) bool { return m["state"] == "running" })
	start := waitForTrainingEncounter(t, c)
	c.send(&proto.AssistTaskControl{ID: id, Action: "stop"})
	c.expect("AssistTaskStatus", func(m map[string]any) bool { return m["state"] == "stopped" })
	xp := winTrainingEncounter(t, c, start)
	c.send(&proto.Logout{})
	c.expect("CharListResult")
	stored, err := db.GetCharacter(t.Context(), a.ID, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Level == ch.Level && stored.Exp != ch.Exp+xp || stored.Level < ch.Level {
		t.Fatalf("settlement %d XP, stored level %d XP %d", xp, stored.Level, stored.Exp)
	}
	fresh := dial(t, url)
	defer fresh.conn.CloseNow()
	fresh.send(&proto.Login{Account: name, Password: pw})
	if fresh.expect("AuthResult")["ok"] != true {
		t.Fatal("second login failed")
	}
	fresh.expect("ServerList")
	fresh.send(&proto.SelectLine{ID: 1})
	fresh.expect("LineSelected")
	fresh.send(&proto.CharEnter{ID: int(ch.ID)})
	status := fresh.expect("Status")
	if num(status, "exp") != stored.Exp || num(status, "level") != stored.Level {
		t.Fatal("re-login status differs from saved progression")
	}
	t.Logf("native win +%d XP; persisted and reloaded level %d XP %d", xp, stored.Level, stored.Exp)
}

func waitForTrainingEncounter(t *testing.T, c *client) map[string]any {
	t.Helper()
	timeout := time.After(25 * time.Second)
	for {
		select {
		case m, ok := <-c.in:
			if !ok {
				t.Fatal("connection closed")
			}
			if m["t"] == "BattleStart" {
				if m["assistTraining"] != true || m["wild"] != true {
					t.Fatal("native training flags absent")
				}
				return m
			}
		case <-timeout:
			t.Fatal("no wild encounter after resuming")
		}
	}
}

func winTrainingEncounter(t *testing.T, c *client, m map[string]any) int {
	t.Helper()
	foes := make(map[int]bool)
	for _, raw := range m["fighters"].([]any) {
		f := raw.(map[string]any)
		if slot := num(f, "slot"); slot >= 10 && num(f, "hp") > 0 {
			foes[slot] = true
		}
	}
	battleDeadline := time.After(90 * time.Second)
	attack := func() {
		for slot := 10; slot < 20; slot++ {
			if foes[slot] {
				c.send(&proto.BattleCommand{Kind: "attack", Target: slot})
				return
			}
		}
	}
	attack()
	for {
		select {
		case frame, open := <-c.in:
			if !open {
				t.Fatal("disconnected before battle settlement")
			}
			switch frame["t"] {
			case "BattleTurn":
				events, _ := frame["events"].([]any)
				for _, raw := range events {
					event := raw.(map[string]any)
					if event["dead"] == true {
						delete(foes, num(event, "target"))
					}
				}
				attack()
			case "BattleEnd":
				xp := num(frame, "exp")
				if frame["result"] != "win" || xp <= 0 {
					t.Fatalf("battle result %v, XP %d", frame["result"], xp)
				}
				return xp
			}
		case <-battleDeadline:
			t.Fatal("battle did not settle")
		}
	}
}
