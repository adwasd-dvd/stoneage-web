package world

import (
	"fmt"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 名字颜色按转生次数（#643）：GMSV _CHAR_makeObjectCString 的 namecolortbl（_TRANS_6），值是客户端 FONT_PAL 的下标。
func TestTransNameColorTable(t *testing.T) {
	const white, aqua, purple, yellow, green, red, blue2 = 0, 1, 2, 4, 5, 6, 8
	want := map[int]int{-1: white, 0: white, 1: yellow, 2: green, 3: aqua, 4: red, 5: purple, 6: blue2, 7: blue2, 99: blue2}
	for trans, color := range want {
		if got := transNameColor(trans); got != color {
			t.Errorf("transNameColor(%d) = %d, want %d", trans, got, color)
		}
	}
}

func TestObjInfoNameColor(t *testing.T) {
	player := &entity{kind: "player"}
	player.char.Trans = 3
	if got := player.info().NameColor; got != 1 {
		t.Fatalf("3-rebirth player name color = %d, want 1 (aqua)", got)
	}
	pet := &entity{kind: "pet", ground: &ground{pet: &Pet{Trans: 2}}}
	if got := pet.info().NameColor; got != 5 {
		t.Fatalf("2-rebirth ground pet name color = %d, want 5 (green)", got)
	}
	npc := &entity{kind: "npc"}
	if got := npc.info().NameColor; got != 0 {
		t.Fatalf("npc name color = %d, want 0 (white)", got)
	}
}

// 自己 Status 里的名字颜色、别人看到的名字颜色；GM /trans 改转生次数时周围的人马上看到新的颜色（CHAR_CHAT_DEBUG_setTrans 送 C）
func TestNameColorSentToSelfAndOthers(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	a := newChar(t, db, "nc_alice", h.Floor, h.X, h.Y)
	b := newChar(t, db, "nc_bob", h.Floor, h.X, h.Y)
	ca, cb := &fakeClient{}, &fakeClient{}
	w.Enter(a, ca)
	ca.take()
	w.Enter(b, cb)
	if ap, ok := find[*proto.ObjAppear](ca.take()); !ok || ap.Objs[0].Name != "nc_bob" || ap.Objs[0].NameColor != 0 {
		t.Fatalf("alice should see 0-rebirth bob in white: %+v", ap)
	}
	if st, ok := find[*proto.Status](cb.take()); !ok || st.NameColor != 0 {
		t.Fatalf("0-rebirth self status should carry white: %+v", st)
	}
	for _, tc := range []struct{ trans, color int }{{4, 6}, {6, 8}, {1, 4}} {
		w.Do(func() { w.gmCommand(w.players[int(b.ID)], fmt.Sprintf("/trans %d", tc.trans)) })
		if ap, ok := find[*proto.ObjAppear](ca.take()); !ok || ap.Objs[0].Name != "nc_bob" || ap.Objs[0].NameColor != tc.color {
			t.Fatalf("alice should see bob at %d rebirths with name color %d: %+v", tc.trans, tc.color, ap)
		}
		if st, ok := find[*proto.Status](cb.take()); !ok || st.Trans != tc.trans || st.NameColor != tc.color {
			t.Fatalf("bob status at %d rebirths should carry name color %d: %+v", tc.trans, tc.color, st)
		}
	}
}
