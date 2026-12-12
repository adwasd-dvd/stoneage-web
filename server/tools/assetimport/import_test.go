package main

import (
	"encoding/binary"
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
	var spr []byte
	spr = le.AppendUint16(spr, 0)
	spr = le.AppendUint16(spr, 3)
	spr = le.AppendUint32(spr, 960)
	spr = le.AppendUint32(spr, 3)
	for _, b := range []uint32{900001, 900002, emptyFrame} {
		spr = le.AppendUint32(spr, b)
		spr = le.AppendUint16(spr, 1)
		spr = le.AppendUint16(spr, 2)
		spr = le.AppendUint16(spr, 0)
	}
	var sa []byte
	sa = le.AppendUint32(sa, 104999)
	sa = le.AppendUint32(sa, 0)
	sa = le.AppendUint16(sa, 1)
	sa = append(sa, 0, 0)
	for name, b := range map[string][]byte{"adrn_7.bin": adrn, "real_7.bin": real, "spr_7.bin": spr, "spradrn_7.bin": sa} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestImportAnims(t *testing.T) {
	src, assets := t.TempDir(), t.TempDir()
	writePack(t, src)
	for _, d := range []string{"anim", "images", "pages/i8"} {
		os.MkdirAll(filepath.Join(assets, d), 0o755)
	}
	manifest := `{"format":1,"pageSize":1024,"chunkShift":12,"hiColorBase":1000000,"sets":["i8","rgba"],"pages":{"i8":5,"rgba":1},"palettes":16,"pageFormat":"webp","imageChunks":[0,1,244]}`
	os.WriteFile(filepath.Join(assets, "manifest.json"), []byte(manifest), 0o644)
	p, err := openPack("test", filepath.Join(src, "adrn_7.bin"), filepath.Join(src, "real_7.bin"), filepath.Join(src, "spr_7.bin"), filepath.Join(src, "spradrn_7.bin"))
	if err != nil {
		t.Fatal(err)
	}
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
	if err := importAnims(assets, []*pack{p}, []uint32{104998}, 1<<12, false); err == nil {
		t.Error("已有分块应当拒绝")
	}
}
