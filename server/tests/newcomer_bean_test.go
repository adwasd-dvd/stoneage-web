package tests

import (
	"os"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/world"
)

// A newly created human character carries exactly one 新手豆 (issue #531),
// and logging in again does not add a second one.
func TestNewCharacterGetsOneNewcomerBean(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("set STONEAGE_TEST_DATA")
	}
	url := startServerFrom(t, dir, nil)
	c := dial(t, url)
	defer c.conn.CloseNow()
	c.send(&proto.Register{Account: "beantest", Password: testPw, Secret: testSecret})
	if r := c.expect("AuthResult"); r["ok"] != true {
		t.Fatalf("register: %v", r)
	}
	c.expect("ServerList")
	c.send(&proto.SelectLine{ID: 1})
	c.expect("LineSelected")
	c.send(validCreate("豆子测试"))
	result := c.expect("CharCreateResult")
	if result["ok"] != true {
		t.Fatalf("create: %v", result)
	}
	c.expect("CharListResult")
	for login := range 2 {
		c.send(&proto.CharEnter{ID: num(result, "id")})
		inv := c.expect("Inventory")
		beans := 0
		items, _ := inv["items"].([]any)
		for _, raw := range items {
			if item := raw.(map[string]any); num(item, "id") == world.NewcomerBeanItem {
				beans += max(1, num(item, "pile"))
			}
		}
		if beans != 1 {
			t.Fatalf("login %d: %d newcomer beans, want 1 (%v)", login+1, beans, items)
		}
		c.send(&proto.Logout{})
		c.expect("CharListResult")
	}
}
