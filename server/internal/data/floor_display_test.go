package data

import (
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

var mixedFloorDisplays = []struct {
	id      int
	path    string
	header  string
	name    string
	palette int
}{
	{110, "extra/110", "c1c4ccecabc77c30", "聊天室", 0},
	{113, "extra/113", "d0a1b7bfbce4a2b07c30", "小房间１", 0},
	{125, "extra/kariba", "acbcc1d4b3a17c30", "狩猎场", 0},
	{815, "greener/815", "d0c2cad6a7f8", "新手村", -1},
	{5000, "giiru/south/furuudo", "b8a3b6fbb5c2b4e5a7f8", "福尔德村", -1},
	{17005, "sa80/17005", "d3cec0d6b3a1d6aec4a7b7a8c5c6b3a1a6617c30", "游乐场之魔法牌场地", 0},
	{61115, "demon/61115", "d3aab5d8d5bdcef1abc77c30", "营地战务室", 0},
}

func TestMixedFloorDisplayHeaders(t *testing.T) {
	for _, tc := range mixedFloorDisplays {
		t.Run(tc.name, func(t *testing.T) {
			show, err := hex.DecodeString(tc.header)
			if err != nil {
				t.Fatal(err)
			}
			b := make([]byte, 48)
			copy(b, "LS2MAP")
			binary.BigEndian.PutUint16(b[6:], uint16(tc.id))
			copy(b[8:40], show)
			copy(b[40:], []byte{0, 1, 0, 1, 0, 42, 0, 7})
			f, err := ParseFloor(b)
			if err != nil {
				t.Fatal(err)
			}
			if f.ID != tc.id || f.Name != tc.name || f.Palette != tc.palette ||
				f.W != 1 || f.H != 1 || f.Tiles[0] != 42 || f.Objs[0] != 7 {
				t.Fatalf("parsed display and map: %+v", f)
			}
		})
	}
}

func TestMixedFloorDisplaysInShippedMaps(t *testing.T) {
	root := os.Getenv("STONEAGE_TEST_MAPS")
	if root == "" {
		t.Skip("set STONEAGE_TEST_MAPS to the original map directory")
	}
	for _, tc := range mixedFloorDisplays {
		t.Run(tc.name, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(root, tc.path))
			if err != nil {
				t.Fatal(err)
			}
			f, err := ParseFloor(b)
			if err != nil {
				t.Fatal(err)
			}
			if f.ID != tc.id || f.Name != tc.name || f.Palette != tc.palette {
				t.Fatalf("floor %d: title %q, palette %d", f.ID, f.Name, f.Palette)
			}
		})
	}
}
