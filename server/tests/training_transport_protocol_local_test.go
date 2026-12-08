package tests

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func TestTrainingTransportProtocol(t *testing.T) {
	url := os.Getenv("STONEAGE_TRAINING_PROBE_WS")
	if url == "" {
		t.Skip("training transport fixture is disabled")
	}
	game, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	startX, startY, startDir := 0, 0, -1
	for dir, delta := range world.MOVE {
		x, y := 71-delta[0], 64-delta[1]
		floor := game.Floors[2000]
		if !game.Tiles.Walkable(floor, x, y) {
			continue
		}
		if _, warp := game.WarpAt(2000, x, y); warp {
			continue
		}
		occupied := false
		for _, npc := range game.NPCs[2000] {
			if npc.X == x && npc.Y == y {
				occupied = true
				break
			}
		}
		if !occupied {
			startX, startY, startDir = x, y, dir
			break
		}
	}
	if startDir < 0 {
		t.Fatal("no walkable approach to the training NPC")
	}
	db, err := store.OpenSQLite(os.Getenv("STONEAGE_TRAINING_PROBE_DB"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stops := []struct {
		name        string
		floor, area int
	}{
		{"渔村外草地", 100, 28}, {"萨伊那斯绿龟区", 100, 26}, {"柯奥山小洞窟", 11001, 232}, {"阿布洞窟一楼", 10001, 72},
		{"阿布洞窟六楼", 10006, 78}, {"奇努伊海底通路", 31401, 337}, {"福尔德南岸", 300, 306},
		{"达那外野", 300, 478}, {"加鲁卡泪之海中层", 817, 1025}, {"伊甸大陆南方原野", 703, 835}, {"福尔德外野", 300, 607}, {"蒙达村地下通路", 60300, 847},
		{"风洞低层", 60059, 969}, {"凯菈村外练级区", 7402, 855}, {"库塔伊洞窟一楼雷龙区", 60049, 878},
		{"库塔伊洞窟二楼雷龙区", 60050, 879}, {"库塔伊洞窟三楼雷龙区", 60051, 880},
	}
	indices := make([]int, len(stops))
	for i := range stops {
		indices[i] = i
	}
	// A level-140 player exposes the entire menu so every visible destination,
	// including the newly added 2F/3F 雷龙 zones, is checked end to end.
	level, events := 140, "4"
	if os.Getenv("STONEAGE_TRAINING_PROBE_SINGLE") == "1" {
		indices, level, events = []int{3}, 21, ""
	}
	for _, index := range indices {
		stop := stops[index]
		t.Run(stop.name, func(t *testing.T) {
			name := fmt.Sprintf("%s%02d", os.Getenv("STONEAGE_TRAINING_PROBE_NAME"), index)
			var secret [16]byte
			if _, err := rand.Read(secret[:]); err != nil {
				t.Fatal(err)
			}
			pw := hex.EncodeToString(secret[:])
			a, err := db.CreateAccount(t.Context(), name, pw, pw)
			if err != nil {
				t.Fatal(err)
			}
			ch, err := db.CreateCharacter(t.Context(), store.Character{AccountID: a.ID, Name: name, Sprite: 100000, Floor: 2000, X: startX, Y: startY, Dir: startDir, Level: level, Vital: 20, Earth: 10, Gold: 321, EndEvents: events})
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
			npcID := 0
			c.expect("ObjAppear", func(m map[string]any) bool {
				objs, _ := m["objs"].([]any)
				for _, raw := range objs {
					o := raw.(map[string]any)
					if num(o, "x") == 71 && num(o, "y") == 64 && o["name"] == "练级传送员" && num(o, "sprite") == 16067 {
						npcID = num(o, "id")
						return true
					}
				}
				return false
			})
			c.send(&proto.Talk{ID: npcID})
			menu := c.expect("NpcWindow", func(m map[string]any) bool { return num(m, "id") == npcID && m["kind"] == "select" })
			if !strings.Contains(menu["text"].(string), "选择练级地点") || strings.ContainsRune(menu["text"].(string), '\uFFFD') {
				t.Fatalf("menu contains invalid or missing text: %q", menu["text"])
			}
			row := 0
			for page := 0; page < 3; page++ {
				lines := strings.Split(menu["text"].(string), "\n")
				if len(lines) > 9 {
					t.Fatal("menu exceeds the number of visible H5 options")
				}
				for i, line := range lines[3:] {
					if strings.HasPrefix(line, stop.name+"（") {
						row = i + 1
						break
					}
				}
				if row != 0 || num(menu, "buttons")&32 == 0 {
					break
				}
				c.send(&proto.NpcWindowReply{ID: npcID, Seq: num(menu, "seq"), Button: 32})
				menu = c.expect("NpcWindow", func(m map[string]any) bool { return num(m, "id") == npcID && m["kind"] == "select" })
			}
			if row == 0 {
				t.Fatalf("stop absent: %s", stop.name)
			}
			c.send(&proto.NpcWindowReply{ID: npcID, Seq: num(menu, "seq"), Data: strconv.Itoa(row)})
			confirm := c.expect("NpcWindow", func(m map[string]any) bool {
				return num(m, "id") == npcID && m["kind"] == "message" && strings.Contains(m["text"].(string), stop.name)
			})
			c.send(&proto.NpcWindowReply{ID: npcID, Seq: num(confirm, "seq"), Button: 4})
			landing := c.expect("EnterFloor", func(m map[string]any) bool { return num(m, "floor") == stop.floor })
			x, y := num(landing, "x"), num(landing, "y")
			area := game.Battle.AreaAt(stop.floor, x, y)
			if area == nil || area.Index != stop.area || !game.Tiles.Walkable(game.Floors[stop.floor], x, y) {
				t.Fatalf("unexpected landing %+v", landing)
			}
			t.Logf("landed in encounter %d", area.Index)
		})
	}
}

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
