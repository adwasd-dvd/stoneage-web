package tests

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func commissionWireEndpoint(t *testing.T) string {
	t.Helper()
	addr := os.Getenv("STONEAGE_COMMISSION_TEST_ADDR")
	if addr == "" {
		addr = "127.0.0.1:19271"
	}
	host, port, err := net.SplitHostPort(addr)
	n, portErr := strconv.Atoi(port)
	if err != nil || portErr != nil || host != "127.0.0.1" || n <= 0 || n > 65535 || n == 8801 {
		t.Fatalf("commission protocol fixture must use an isolated loopback address")
	}
	return "ws://" + addr + "/ws"
}

// This probe creates a player only in the issue-specific local isolation directory.
func TestCommissionNearbyQuoteWire(t *testing.T) {
	dir := os.Getenv("STONEAGE_COMMISSION_ISOLATION")
	if dir == "" {
		t.Skip("commission isolation not configured")
	}
	if !strings.HasPrefix(filepath.Base(dir), "commission-171.") {
		t.Fatal("expected commission isolation directory")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Lines []struct {
			Residents []struct {
				Name        string
				Floor, X, Y int
			}
		}
	}
	if err = json.Unmarshal(raw, &state); err != nil || len(state.Lines) != 1 || len(state.Lines[0].Residents) == 0 {
		t.Fatal("missing isolated resident")
	}
	r := state.Lines[0].Residents[0]
	db, err := store.OpenSQLite(filepath.Join(dir, "isolated.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	name := time.Now().Format("q150405")
	var secret [16]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	pw := hex.EncodeToString(secret[:])
	a, err := db.CreateAccount(t.Context(), name, pw, pw)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := db.CreateCharacter(t.Context(), store.Character{Name: name, AccountID: a.ID, Floor: r.Floor, X: r.X, Y: r.Y, Sprite: 100000, Level: 30, Gold: 500, Vital: 30, HP: 50})
	if err != nil {
		t.Fatal(err)
	}
	c := dial(t, commissionWireEndpoint(t))
	defer c.conn.CloseNow()
	c.conn.SetReadLimit(1 << 21)
	c.send(&proto.Login{Account: name, Password: pw})
	if c.expect("AuthResult")["ok"] != true {
		t.Fatal("login failed")
	}
	c.expect("ServerList")
	c.send(&proto.SelectLine{ID: 1})
	c.expect("LineSelected")
	c.send(&proto.CharEnter{ID: int(ch.ID)})
	c.expect("EnterFloor")
	c.send(&proto.Chat{Channel: "near", Text: "帮我抓一只乌力", Area: 4})
	c.expect("ChatMsg", func(m map[string]any) bool { s, _ := m["text"].(string); return strings.Contains(s, "250石币") })
	for _, turn := range [][2]string{{"便宜点", "200石币"}, {"成交", "说定了"}} {
		time.Sleep(3200 * time.Millisecond)
		c.send(&proto.Chat{Channel: "near", Text: turn[0], Area: 4})
		c.expect("ChatMsg", func(m map[string]any) bool {
			s, _ := m["text"].(string)
			t.Logf("turn %s received %s", turn[0], s)
			return strings.Contains(s, turn[1])
		})
	}
	var roster struct {
		Lines []struct{ Residents []struct{ Profile string } }
	}
	if err := json.Unmarshal(raw, &roster); err != nil {
		t.Fatal(err)
	}
	for _, resident := range roster.Lines[0].Residents {
		order, err := db.ActiveCommission(t.Context(), resident.Profile)
		if err != nil {
			t.Fatal(err)
		}
		if order.Player == ch.ID && order.Target == 1 && order.Gold == 200 {
			return
		}
	}
	t.Fatal("confirmed order missing or wrong price")

}

// Resume the disposable buyer at the resident to exercise the live trade protocol
// after autonomous hunting. The movement to the meeting is checked separately.
func TestCommissionReadyPickupWire(t *testing.T) {
	dir := os.Getenv("STONEAGE_COMMISSION_ISOLATION")
	if dir == "" {
		t.Skip("commission isolation not configured")
	}
	if !strings.HasPrefix(filepath.Base(dir), "commission-171.") {
		t.Fatal("expected isolated fixture")
	}
	path := filepath.Join(dir, "isolated.db")
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	var account, profile string
	var player, gold, price int
	err = sqlDB.QueryRow("SELECT a.name,o.resident,o.player,c.gold,o.gold FROM resident_commissions o JOIN characters c ON c.id=o.player JOIN accounts a ON a.id=c.account_id WHERE o.state='ready' AND o.kind='capture' AND a.name=c.name AND a.name GLOB 'q[0-9][0-9][0-9][0-9][0-9][0-9]'").Scan(&account, &profile, &player, &gold, &price)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var secret [16]byte
	if _, err = rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	pw := hex.EncodeToString(secret[:])
	if err = db.SetPassword(t.Context(), account, pw); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Lines []struct {
			Residents []struct {
				Profile, Name string
				Floor, X, Y   int
			}
		}
	}
	if err = json.Unmarshal(raw, &state); err != nil {
		t.Fatal(err)
	}
	name := ""
	for _, r := range state.Lines[0].Residents {
		if r.Profile == profile {
			name = r.Name
			if err = db.SavePosition(t.Context(), int64(player), r.Floor, r.X, r.Y, 0); err != nil {
				t.Fatal(err)
			}
		}
	}
	if name == "" {
		t.Fatal("missing resident")
	}
	c := dial(t, commissionWireEndpoint(t))
	defer c.conn.CloseNow()
	c.conn.SetReadLimit(1 << 21)
	c.send(&proto.Login{Account: account, Password: pw})
	if c.expect("AuthResult")["ok"] != true {
		t.Fatal("login failed")
	}
	c.expect("ServerList")
	c.send(&proto.SelectLine{ID: 1})
	c.expect("LineSelected")
	c.send(&proto.CharEnter{ID: player})
	c.expect("EnterFloor")
	c.send(&proto.SetFlags{Flags: 24})
	c.expect("Flags", func(m map[string]any) bool { return num(m, "flags") == 24 })
	c.send(&proto.Chat{Channel: "near", Text: "交货", Area: 4})
	c.expect("TradeOpen", func(m map[string]any) bool { return m["name"] == name })
	c.expect("TradePet")
	c.send(&proto.Trade{Cmd: "gold", Amount: price})
	c.send(&proto.Trade{Cmd: "lock"})
	c.expect("TradeState", func(m map[string]any) bool { return m["state"] == "locked" })
	c.send(&proto.Trade{Cmd: "ok"})
	c.expect("TradeClose")
	var finalGold int
	var pets, stateName string
	err = sqlDB.QueryRow("SELECT c.gold,c.pets,o.state FROM characters c JOIN resident_commissions o ON o.player=c.id WHERE c.id=? AND o.resident=? ORDER BY o.id DESC LIMIT 1", player, profile).Scan(&finalGold, &pets, &stateName)
	if err != nil || finalGold != gold-price || !strings.Contains(pets, "乌力") || stateName != "completed" {
		t.Fatalf("settlement gold=%d state=%s err=%v", finalGold, stateName, err)
	}
}

func TestCommissionBarterWire(t *testing.T) {
	dir := os.Getenv("STONEAGE_COMMISSION_ISOLATION")
	if dir == "" {
		t.Skip("commission isolation not configured")
	}
	if !strings.HasPrefix(filepath.Base(dir), "commission-171.") {
		t.Fatal("expected isolated fixture")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "world.json"))
	if err != nil {
		t.Fatal(err)
	}
	var world struct {
		Lines []struct {
			Residents []struct {
				Profile     string
				Floor, X, Y int
			}
		}
	}
	if err := json.Unmarshal(raw, &world); err != nil {
		t.Fatal(err)
	}
	var profile string
	var floor, x, y int
	for _, r := range world.Lines[0].Residents {
		if strings.HasSuffix(r.Profile, ":tide") {
			profile, floor, x, y = r.Profile, r.Floor, r.X, r.Y
		}
	}
	if profile == "" {
		t.Fatal("missing resident fixture")
	}
	db, err := store.OpenSQLite(filepath.Join(dir, "isolated.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	account := time.Now().Format("b150405")
	var secret [16]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatal(err)
	}
	pw := hex.EncodeToString(secret[:])
	a, err := db.CreateAccount(t.Context(), account, pw, pw)
	if err != nil {
		t.Fatal(err)
	}
	const paymentSlot, paymentID = 12, 1111
	items := make([]any, paymentSlot+1)
	items[paymentSlot] = map[string]int{"id": paymentID}
	itemJSON, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	ch, err := db.CreateCharacter(t.Context(), store.Character{AccountID: a.ID, Name: account, Level: 35, Gold: 500, Sprite: 100000, Floor: floor, X: x, Y: y, HP: -1, Items: string(itemJSON)})
	if err != nil {
		t.Fatal(err)
	}
	login := func() *client {
		c := dial(t, commissionWireEndpoint(t))
		t.Cleanup(func() { c.conn.CloseNow() })
		c.conn.SetReadLimit(1 << 21)
		c.send(&proto.Login{Account: account, Password: pw})
		if c.expect("AuthResult")["ok"] != true {
			t.Fatal("login failed")
		}
		c.expect("ServerList")
		c.send(&proto.SelectLine{ID: 1})
		c.expect("LineSelected")
		c.send(&proto.CharEnter{ID: int(ch.ID)})
		c.expect("EnterFloor")
		c.send(&proto.SetFlags{Flags: 24})
		c.expect("Flags", func(m map[string]any) bool { return num(m, "flags") == 24 })
		return c
	}
	chat := func(c *client, message, reply string) {
		c.send(&proto.Chat{Channel: "near", Text: message, Area: 4})
		c.expect("ChatMsg", func(m map[string]any) bool {
			text, _ := m["text"].(string)
			t.Log(text)
			return strings.Contains(text, reply)
		})
	}
	c := login()
	chat(c, "有活干吗", "接下委托")
	time.Sleep(500 * time.Millisecond)
	chat(c, "接下委托", "留给你")
	c.send(&proto.Logout{})
	c.expect("CharListResult")
	c.conn.CloseNow()
	order, err := db.ActiveCommission(t.Context(), profile)
	if err != nil || order.Kind != "request" || order.Player != ch.ID {
		t.Fatalf("wrong barter order: %+v %v", order, err)
	}
	if order.Target != paymentID {
		t.Fatalf("expected fixture equipment %d, got %d", paymentID, order.Target)
	}
	c = login()
	c.send(&proto.MailSend{Index: 0, Text: "约见"})
	appointment := c.expect("MailRecv", func(m map[string]any) bool {
		msg, _ := m["text"].(string)
		return strings.Contains(msg, "十分钟")
	})
	t.Log(appointment["text"])
	timer := time.NewTimer(20 * time.Second)
	defer timer.Stop()
waitingForTrade:
	for {
		select {
		case message, open := <-c.in:
			if !open {
				t.Fatal("connection closed waiting for the resident to open trade")
			}
			if message["t"] == "TradeOpen" {
				break waitingForTrade
			}
		case <-timer.C:
			t.Fatal("resident did not open trade at the appointment")
		}
	}
	c.expect("TradePet")
	c.send(&proto.Trade{Cmd: "item", Slot: paymentSlot})
	c.send(&proto.Trade{Cmd: "lock"})
	c.expect("TradeState", func(m map[string]any) bool { return m["state"] == "locked" })
	c.send(&proto.Trade{Cmd: "ok"})
	c.expect("TradeClose")
	saved, err := db.GetCharacter(t.Context(), a.ID, ch.ID)
	if err != nil || saved.Gold != 500 || !strings.Contains(saved.Pets, "乌力") || strings.Contains(saved.Items, fmt.Sprintf(`"id":%d`, order.Target)) {
		t.Fatalf("barter settlement mismatch: %v", err)
	}
	active, err := db.ActiveCommission(t.Context(), profile)
	if err != nil || active.ID != 0 {
		t.Fatalf("barter remains active: %+v %v", active, err)
	}
}
