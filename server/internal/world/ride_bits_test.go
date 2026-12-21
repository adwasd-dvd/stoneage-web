package world

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 旧存档的骑宠证书照旧读进来：存档格式没变（licence 一直是 3 组 32 位），第 0–31 位原样不动。
func TestRideLicenceOldSaveRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want [3]uint32
	}{
		{`{"pets":[],"battle":-1,"standby":0,"ride":-1,"licence":[4097,0,0]}`, [3]uint32{4097, 0, 0}},
		{`{"pets":[],"battle":-1,"standby":0,"ride":-1,"licence":[4097]}`, [3]uint32{4097, 0, 0}},
		{`{"pets":[],"battle":-1,"standby":0,"ride":-1}`, [3]uint32{}},
	} {
		b := parsePets(tc.raw)
		if b.Licence != tc.want {
			t.Fatalf("%s：licence = %v, want %v", tc.raw, b.Licence, tc.want)
		}
		out, err := json.Marshal(b)
		if err != nil {
			t.Fatal(err)
		}
		if again := parsePets(string(out)); again.Licence != tc.want {
			t.Fatalf("存回去再读：%v, want %v", again.Licence, tc.want)
		}
	}
}

var repoGame struct {
	sync.Once
	g   *data.Game
	err error
}

// setupRepo 和 setup 一样，但用仓库里的 gamedata（本服的骑乘表），不用 STONEAGE_TEST_DATA 的原版资料。
func setupRepo(t *testing.T) (*World, store.Store, *data.Game) {
	t.Helper()
	dir := "../../../gamedata"
	for _, f := range []string{"ride/familyridefunction.lua", "battle/enemy1.txt", "item/itemset6.txt", "map/battlemap.txt"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Skip("仓库 gamedata 没有完整检出")
		}
	}
	repoGame.Do(func() { repoGame.g, repoGame.err = data.Load(dir) })
	if repoGame.err != nil {
		t.Fatal(repoGame.err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "w.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(repoGame.g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(context.Background())
	go w.Run(ctx)
	t.Cleanup(func() { cancel(); db.Close() })
	return w, db, repoGame.g
}

// #687：阿尼朵（白豹 104118）的骑乘书在证书第 72 位（第三组）。没学不能骑；用书学会后能骑，形象是白豹骑乘；能下马；
// 存档重登后证书还在。
func TestRideLicenceAniduoIndependent(t *testing.T) {
	w, db, g := setupRepo(t)
	const book, bit, aniduo = 27002, 72, 104118
	if def := g.Items[book]; def == nil || def.Argument != "RIDE_PET72|阿尼朵" {
		t.Fatalf("骑乘书 %d：%+v", book, def)
	}
	for _, id := range []int{24904, 24930, 24959, 24988, 25017} {
		if def := g.Items[id]; def == nil || def.Argument != "RIDE_PET32|黄人龙|0" {
			t.Fatalf("yellow dragon book %d changed: %+v", id, def)
		}
	}
	if g.Ride.LicenceIndex(aniduo) != bit {
		t.Fatal("Aniduo licence/table mismatch")
	}
	pet := petEnemy(t, g, 1428)
	if g.Battle.Temps[1428].Image != aniduo {
		t.Fatalf("阿尼朵模板形象 %d", g.Battle.Temps[1428].Image)
	}
	c, cl := petOwner(t, w, db, "aniduo rider", 80, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, pet, 1)
	w.Do(func() {
		e := w.players[id]
		e.pets.Licence = [3]uint32{1 << 12, 0, 0}
		e.pets.Pets[slot].VariableAI = 100 * 100
	})
	giveItem(w, id, 24904)
	yellow := -1
	w.Do(func() {
		for i, it := range w.players[id].inv {
			if it != nil && it.ID == 24904 {
				yellow = i
			}
		}
	})
	if yellow < data.EquipSlots {
		t.Fatal("黄人龙书未进背包")
	}
	w.ItemUse(id, yellow, 0)
	w.Do(func() {
		e := w.players[id]
		if e.inv[yellow] != nil || e.pets.Licence != [3]uint32{1 << 12, 1, 0} {
			t.Errorf("黄人龙书应只打开第 32 位，得到 %v", e.pets.Licence)
		}
	})
	cl.take()

	w.PetRide(id, slot)
	w.Do(func() {
		if e := w.players[id]; e.pets.Ride >= 0 {
			t.Error("没学第 72 位的骑乘书不应能骑阿尼朵")
		}
	})
	cl.take()

	giveItem(w, id, book)
	bag := -1
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] != nil && e.inv[i].ID == book {
				bag = i
			}
		}
	})
	if bag < 0 {
		t.Fatal("骑乘书没进背包")
	}
	w.ItemUse(id, bag, 0)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Licence != [3]uint32{1 << 12, 1, 1 << (bit % 32)} {
			t.Errorf("学会后证书 = %v，应打开第 72 位且第 0–31 位不变", e.pets.Licence)
		}
	})
	cl.take()

	w.PetRide(id, slot)
	sp, _ := find[*proto.ObjSprite](cl.take())
	if sp == nil || sp.Sprite != 104204 {
		t.Fatalf("1 号造型骑阿尼朵应是 104204：%+v", sp)
	}
	w.PetRide(id, -1)
	w.Do(func() {
		if e := w.players[id]; e.pets.Ride >= 0 || e.sprite != 100000 {
			t.Errorf("下马后应回到人物形象：ride=%d sprite=%d", e.pets.Ride, e.sprite)
		}
	})

	w.Leave(id, cl)
	if !w.Flush(2 * time.Second) {
		t.Fatal("没存档")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	re := &fakeClient{}
	w.Enter(saved, re)
	w.Do(func() {
		if e := w.players[id]; e.pets.Licence != [3]uint32{1 << 12, 1, 1 << (bit % 32)} {
			t.Errorf("重登后证书 = %v", e.pets.Licence)
		}
	})

	re.take()
	w.PetRide(id, slot)
	sp, _ = find[*proto.ObjSprite](re.take())
	if sp == nil || sp.Sprite != 104204 {
		t.Fatalf("reloaded mount: %+v", sp)
	}
}
