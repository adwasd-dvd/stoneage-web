package tests

import (
	"os"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/server"
	"sa/server/internal/store"
)

func TestWarArenaSavedPositionThroughWebSocket(t *testing.T) {
	var id int
	url := startServerFrom(t, os.Getenv("STONEAGE_TEST_DATA"), func(s *server.Server) {
		a, err := s.Store.CreateAccount(t.Context(), "oldarena", testPw, testSecret)
		if err != nil {
			t.Fatal(err)
		}
		c, err := s.Store.CreateCharacter(t.Context(), store.Character{AccountID: a.ID, Name: "旧战场", Sprite: 100000, Level: 30, Floor: 142, X: 15, Y: 2})
		if err != nil {
			t.Fatal(err)
		}
		id = int(c.ID)
	})
	for _, line := range []int{1, 2} {
		c := dial(t, url)
		t.Cleanup(func() { c.conn.CloseNow() })
		c.send(&proto.Login{Account: "oldarena", Password: testPw})
		c.expect("AuthResult")
		c.expect("ServerList")
		c.send(&proto.SelectLine{ID: line})
		c.expect("LineSelected")
		c.send(&proto.CharEnter{ID: id})
		loc := c.expect("EnterFloor")
		if num(loc, "floor") != 141 || num(loc, "x") != 45 || num(loc, "y") != 16 {
			t.Fatalf("incorrect exit on line %d", line)
		}
		c.send(&proto.MapReq{Floor: 141, X1: 44, Y1: 15, X2: 47, Y2: 18})
		md := c.expect("MapData")
		walk, _ := md["walk"].(string)
		if len(walk) != 9 || walk[4] != '1' {
			t.Fatal("exit is not walkable")
		}
		c.send(&proto.Logout{})
		c.expect("CharListResult")
		c.conn.CloseNow()
	}
}
