package world

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 两店移除贝恩达斯摆设后，目标格应为空，附近两个柜台仍应提供原服务。
func TestPetShopLayouts(t *testing.T) {
	// setup 缓存的外部原版数据仍有摆设，独立加载本次修改的仓库数据。
	dir := filepath.Join("..", "..", "..", "gamedata")
	genout := filepath.Join(dir, "npc", "genout")
	if _, err := os.Stat(genout); os.IsNotExist(err) {
		t.Skip("repository gamedata/npc/genout is not checked out")
	}
	for _, name := range []string{"shop_m.create", "shop_m2.create"} {
		if _, err := os.Stat(filepath.Join(genout, name)); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("loading pet shop layouts from %s", genout)
	g, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		floor, x, y int
		skill, shop string
	}{
		{2003, 19, 12, "psks_2003_18_14", "ps_2003_18_17"},
		{3203, 18, 14, "psks_3203_13_13", "ps_3203_18_18"},
	} {
		t.Run(strconv.Itoa(tc.floor), func(t *testing.T) {
			w, db, _ := setupWithGame(t, g)
			w.Do(func() {
				for _, e := range w.floors[tc.floor] {
					if e.x == tc.x && e.y == tc.y {
						t.Errorf("unexpected entity %d at (%d,%d)", e.id, e.x, e.y)
					}
				}
			})
			for _, s := range []struct{ fn, key, kind string }{
				{"PetSkillShop", tc.skill, "petskillshop"},
				{"PetShop", tc.shop, "select"},
			} {
				var n *entity
				w.Do(func() {
					for _, e := range w.floors[tc.floor] {
						if e.npc != nil && e.npc.Function == s.fn && strings.Contains(strings.Join(e.npc.Args, "|"), s.key) {
							n = e
							break
						}
					}
				})
				if n == nil {
					t.Fatalf("missing %s", s.key)
				}
				c, cl := besideNPC(t, w, db, s.fn, n)
				w.Talk(int(c.ID), n.id)
				win, _ := find[*proto.NpcWindow](cl.take())
				if win == nil || win.Kind != s.kind {
					t.Errorf("%s: expected %s window, got %+v", s.key, s.kind, win)
				}
			}
		})
	}
}
