package data

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// #668：白虎（佩露夏 100872，证书第 12 位）对每种人物造型都选出白虎骑乘动画，并且网页资源里有这套图。
// 造型对应按骑乘人物的像素与已知造型顺序的骑乘套装比对得出，见 #668。
func TestBaihuRideHasArtForEveryBaseModel(t *testing.T) {
	r := LoadRide(realData)
	if len(r.NewRideNo) == 0 {
		t.Skip("repository gamedata/ride is not checked out")
	}
	assets := filepath.Join(realData, "..", "assets")
	if _, err := os.Stat(filepath.Join(assets, "manifest.json")); err != nil {
		t.Skip("repository assets are not checked out")
	}
	const baihu, bit = 100872, 12
	want := map[int]int{1: 104160, 2: 104156, 3: 104157, 4: 104158, 5: 104166, 6: 104167,
		7: 104159, 8: 104161, 9: 104163, 10: 104162, 11: 104165, 12: 104164}
	if r.PetList[bit] != baihu {
		t.Fatalf("petlist[%d] = %d, want 白虎 %d", bit, r.PetList[bit], baihu)
	}
	if !r.Rideable(baihu) {
		t.Fatal("白虎不在 ridepet 里，宠物窗口没有骑乘按钮（FamilyRideCheck）")
	}
	seen := map[int]bool{}
	for model := 1; model <= 12; model++ {
		for _, base := range []int{100000 + 20*(model-1), 100000 + 20*(model-1) + 15, 100700 + 10*(model-1), 100700 + 10*(model-1) + 5} {
			got := r.Sprite(base, base, baihu, [3]uint32{1 << bit})
			if got != want[model] {
				t.Errorf("造型 %d（%d）骑白虎 = %d, want %d", model, base, got, want[model])
				continue
			}
			if r.Sprite(base, base, baihu, [3]uint32{}) != 0 {
				t.Errorf("造型 %d 没有证书也能骑白虎", model)
			}
			if _, err := os.Stat(filepath.Join(assets, "anim", fmt.Sprintf("%d.json", got))); err != nil {
				t.Errorf("造型 %d 的白虎骑乘动画 %d 不在网页资源里", model, got)
			}
		}
		seen[want[model]] = true
	}
	if len(seen) != 12 {
		t.Errorf("12 种造型应当各用一个不同的白虎骑乘动画，实际 %d 个", len(seen))
	}
}
