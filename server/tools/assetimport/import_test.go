package main

import (
	"encoding/binary"
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writePack 写一个最小的原版素材包：两张图（第二张整张透明），一个动画两帧，外加一个空帧。
func writePack(t *testing.T, dir string) {
	t.Helper()
	le := binary.LittleEndian
	img1 := rdBlock(0, 3, 2, []byte{ // 自下而上：下面一行 0 7 0，上面一行 5 6 0
		0, 7, 0,
		5, 6, 0,
	})
	img2 := rdBlock(1, 2, 2, []byte{0xc4})
	real := append(append([]byte{}, img1...), img2...)
	var adrn []byte
	for _, r := range []struct {
		no, off, size uint32
		x, y          int32
	}{{900001, 0, uint32(len(img1)), -10, -20}, {900002, uint32(len(img1)), uint32(len(img2)), 1, 2}} {
		rec := make([]byte, adrnRecordSize)
		le.PutUint32(rec, r.no)
		le.PutUint32(rec[4:], r.off)
		le.PutUint32(rec[8:], r.size)
		le.PutUint32(rec[12:], uint32(r.x))
		le.PutUint32(rec[16:], uint32(r.y))
		le.PutUint32(rec[20:], 4)
		le.PutUint32(rec[24:], 2)
		adrn = append(adrn, rec...)
	}
	// 104999：两帧加一个原版空帧；104998：一帧正常、一个空帧、一帧引用包里没有的图 900077。
	var spr, sa []byte
	for _, an := range []struct {
		no     uint32
		frames []uint32
	}{{104999, []uint32{900001, 900002, emptyFrame}}, {104998, []uint32{900001, emptyFrame, 900077}}} {
		sa = le.AppendUint32(sa, an.no)
		sa = le.AppendUint32(sa, uint32(len(spr)))
		sa = le.AppendUint16(sa, 1)
		sa = append(sa, 0, 0)
		spr = le.AppendUint16(spr, 0)
		spr = le.AppendUint16(spr, 3)
		spr = le.AppendUint32(spr, 960)
		spr = le.AppendUint32(spr, uint32(len(an.frames)))
		for _, b := range an.frames {
			spr = le.AppendUint32(spr, b)
			spr = le.AppendUint16(spr, 1)
			spr = le.AppendUint16(spr, 2)
			spr = le.AppendUint16(spr, 0)
		}
	}
	for name, b := range map[string][]byte{"adrn_7.bin": adrn, "real_7.bin": real, "spr_7.bin": spr, "spradrn_7.bin": sa} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const testManifest = `{"format":1,"pageSize":1024,"chunkShift":12,"hiColorBase":1000000,"sets":["i8","rgba"],"pages":{"i8":5,"rgba":1},"palettes":16,"pageFormat":"webp","imageChunks":[0,1,244]}`

// testAssets 建一个最小的资源目录和原版素材包。
func testAssets(t *testing.T) (string, *pack) {
	t.Helper()
	src, assets := t.TempDir(), t.TempDir()
	writePack(t, src)
	for _, d := range []string{"anim", "images", "pages/i8"} {
		if err := os.MkdirAll(filepath.Join(assets, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(assets, "manifest.json"), []byte(testManifest), 0o644); err != nil {
		t.Fatal(err)
	}
	p, err := openPack("test", filepath.Join(src, "adrn_7.bin"), filepath.Join(src, "real_7.bin"), filepath.Join(src, "spr_7.bin"), filepath.Join(src, "spradrn_7.bin"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.real.Close() })
	return assets, p
}

// snapshot 记下目录里每个文件（含隐藏的临时文件）的内容。
func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		rel, _ := filepath.Rel(dir, path)
		got[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestImportMissingFrame(t *testing.T) {
	assets, p := testAssets(t)
	before := snapshot(t, assets)
	err := importAnims(assets, []*pack{p}, []uint32{104998}, 128<<12, false)
	if err == nil || !strings.Contains(err.Error(), "动画 104998 方向 0 动作 3 第 2 帧：图 900077") {
		t.Fatalf("缺图应当报出动画、动作和图号：%v", err)
	}
	if strings.Contains(err.Error(), "第 1 帧") {
		t.Errorf("原版显式空帧不应算缺图：%v", err)
	}
	if !maps.Equal(before, snapshot(t, assets)) {
		t.Error("缺图失败后目录有改动")
	}
}

func TestImportUnregisteredChunkThenRetry(t *testing.T) {
	assets, p := testAssets(t)
	stray := filepath.Join(assets, "images", "0128.json")
	os.WriteFile(stray, []byte("stray"), 0o644)
	before := snapshot(t, assets)
	if err := importAnims(assets, []*pack{p}, []uint32{104999}, 128<<12, false); err == nil {
		t.Fatal("没登记的分块文件也应当拒绝")
	}
	if !maps.Equal(before, snapshot(t, assets)) {
		t.Fatal("分块冲突后目录有改动（留了半成品）")
	}
	os.Remove(stray)
	if err := importAnims(assets, []*pack{p}, []uint32{104999}, 128<<12, false); err != nil {
		t.Fatalf("移走冲突后重试应当成功：%v", err)
	}
}

func TestImportWriteFailureRollsBack(t *testing.T) {
	assets, p := testAssets(t)
	before := snapshot(t, assets)
	defer func(f func(string) error) { beforeWrite = f }(beforeWrite)
	for _, failAt := range []string{"manifest.json", filepath.Join("anim", "104999.json"), filepath.Join("images", "0128.json")} {
		beforeWrite = func(rel string) error {
			if rel == failAt {
				return errors.New("模拟写盘失败")
			}
			return nil
		}
		if err := importAnims(assets, []*pack{p}, []uint32{104999}, 128<<12, false); err == nil {
			t.Fatalf("%s 写失败应当报错", failAt)
		}
		if after := snapshot(t, assets); !maps.Equal(before, after) {
			t.Fatalf("%s 写失败后目录有改动：%d 个文件", failAt, len(after))
		}
		if _, err := readManifest(assets); err != nil {
			t.Fatalf("旧 manifest 读不了：%v", err)
		}
	}
	beforeWrite = func(string) error { return nil }
	if err := importAnims(assets, []*pack{p}, []uint32{104999}, 128<<12, false); err != nil {
		t.Fatalf("恢复后重试应当成功：%v", err)
	}
}

func TestImportAnims(t *testing.T) {
	assets, p := testAssets(t)
	if err := importAnims(assets, []*pack{p}, []uint32{104999}, 128<<12, false); err != nil {
		t.Fatal(err)
	}
	read := func(rel string) string {
		b, err := os.ReadFile(filepath.Join(assets, rel))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got, want := read("anim/104999.json"), `{"id":104999,"actions":[{"dir":0,"type":3,"ticks":20,"frames":[[524288,1,2,0],[524289,1,2,0],[-1,1,2,0]]}],"pages":["i8/5"]}`; got != want {
		t.Errorf("anim\n got %s\nwant %s", got, want)
	}
	// 第一张：裁成 2×2，锚点右移 0、下移 0；原宽高 3×2。第二张整张透明。
	if got, want := read("images/0128.json"), `{"base":524288,"img":[[0,5,1,1,2,2,-10,-20,3,2],[0,-1,0,0,0,0,1,2,2,2]]}`; got != want {
		t.Errorf("images\n got %s\nwant %s", got, want)
	}
	if got := read("manifest.json"); !strings.Contains(got, `"pages":{"i8":6,"rgba":1}`) || !strings.Contains(got, `"imageChunks":[0,1,128,244]`) {
		t.Errorf("manifest %s", got)
	}
	pg, w, err := decodePage([]byte(read("pages/i8/00005.webp")))
	if err != nil || w != pageSize || len(pg) != 4*pageSize {
		t.Fatalf("page: %v w=%d len=%d", err, w, len(pg))
	}
	if got := []byte{pg[pageSize+1], pg[pageSize+2], pg[2*pageSize+1], pg[2*pageSize+2]}; !slices.Equal(got, []byte{5, 6, 0, 7}) {
		t.Errorf("page pixels %v", got)
	}
	// 再导一次同一个动画：已存在，不覆盖。
	if err := importAnims(assets, []*pack{p}, []uint32{104999}, 129<<12, false); err == nil {
		t.Error("已有的动画应当拒绝覆盖")
	}
	// 新图号落在已有分块：拒绝。
	if a2, p2 := testAssets(t); importAnims(a2, []*pack{p2}, []uint32{104999}, 1<<12, false) == nil {
		t.Error("已有分块应当拒绝")
	}
}
