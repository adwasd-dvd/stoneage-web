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
	ch, err := db.CreateCharacter(t.Context(), store.Character{AccountID: a.ID, Name: name, Sprite: 100000, Floor: 2000, X: x, Y: y, Dir: dir, Level: 21, Hometown: 1, Vital: 40, Str: 40, Tgh: 20, Dex: 20, Earth: 10, Gold: 321})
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
	// The real line includes the full published script catalogue.
	c.conn.SetReadLimit(1 << 20)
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
				c.send(&proto.AssistTaskControl{ID: id, Action: "stop"})
				c.expect("AssistTaskStatus", func(m map[string]any) bool { return m["state"] == "stopped" })
				t.Log("public catalog, native transfer, pause, resume, wild battle flags and stop verified")
				return
			}
		case <-timeout:
			t.Fatal("no wild encounter after resuming")
		}
	}
}
