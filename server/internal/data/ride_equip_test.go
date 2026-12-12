package data

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// #668：四列精工骑乘（EquipageRideNoList）改指导入的骑乘套装后，每种人物造型选出各自的骑乘动画，网页资源里有这套图。
// 造型对应按骑乘人物的发型、服饰逐个与白虎（主人已确认）等已知顺序的套装比对得出，见 #668。
func TestEquipmentRideHasArtForEveryBaseModel(t *testing.T) {
	r := LoadRide(realData)
	if len(r.equipRideNo) == 0 {
		t.Skip("repository gamedata/ride is not checked out")
	}
	assets := filepath.Join(realData, "..", "assets")
	if _, err := os.Stat(filepath.Join(assets, "manifest.json")); err != nil {
		t.Skip("repository assets are not checked out")
	}
	seq := func(first, step int) map[int]int {
		m := map[int]int{}
		for model := 1; model <= 12; model++ {
			m[model] = first + step*(model-1)
		}
		return m
	}
	for _, col := range []struct {
		name string
		pet  int
		code string
		want map[int]int
	}{
		{"石猩猩", 100307, "Cb", seq(104037, -1)}, // 104026–104037，套装里的造型顺序是 12..1
		{"海主人", 100348, "Ca", map[int]int{1: 104049, 2: 104042, 3: 104047, 4: 104048, 5: 104039, 6: 104046,
			7: 104045, 8: 104044, 9: 104043, 10: 104041, 11: 104050, 12: 104040}},
		{"红飞", 100360, "Cc", seq(104065, 1)},
		{"蓝狗", 104052, "Cd", seq(104053, 1)},
	} {
		seen := map[int]bool{}
		for model := 1; model <= 12; model++ {
			for _, base := range []int{100000 + 20*(model-1), 100000 + 20*(model-1) + 15, 100700 + 10*(model-1), 100700 + 10*(model-1) + 5} {
				code, got := r.EquipmentRide(base, col.pet)
				if code != col.code || got != col.want[model] {
					t.Errorf("%s：造型 %d（%d）= %q %d, want %q %d", col.name, model, base, code, got, col.code, col.want[model])
					continue
				}
				if _, err := os.Stat(filepath.Join(assets, "anim", fmt.Sprintf("%d.json", got))); err != nil {
					t.Errorf("%s：造型 %d 的骑乘动画 %d 不在网页资源里", col.name, model, got)
				}
			}
			seen[col.want[model]] = true
		}
		if len(seen) != 12 {
			t.Errorf("%s：12 种造型应当各用一个不同的骑乘动画，实际 %d 个", col.name, len(seen))
		}
	}
	if !r.Rideable(104052) || r.Rideable(104124) {
		t.Error("蓝狗的宠物形象改为 104052 后，骑乘按钮应跟着它")
	}
}

// riderSets 是导入的骑乘套装（每套 12 个造型）的第一个编号，见 #668。
var riderSets = []int{104026, 104039, 104053, 104065, 104077, 104089, 104101, 104119, 104131, 104143, 104156, 104168}

// pendingPetSprites 是还指着骑乘动画、尚未找到对应宠物图的宠物模板形象（#668 待主人确认）。修好一个就从这里删掉。
var pendingPetSprites = map[int]string{
	104109: "闪光人龙", 104112: "朵尼迪特", 104121: "普格夏", 104132: "米夏贝卡", 104135: "普夏贝卡",
}

// 宠物模板（enemybase1.txt）的形象不能是 #668 导入的骑乘动画：否则宠物会画成人骑在坐骑上。
// 原版资料里有些敌人本来就用骑乘形象（如勇士团员、家族守护神用 1010xx–1013xx），不在此列。
func TestPetTemplatesDoNotUseRiderAnims(t *testing.T) {
	b, err := LoadBattle(realData)
	if err != nil || len(b.Temps) == 0 {
		t.Skip("repository gamedata is not checked out")
	}
	rider := map[int]bool{}
	for _, s := range riderSets {
		for id := s; id < s+12; id++ {
			rider[id] = true
		}
	}
	stillPending := map[int]bool{}
	for _, tp := range b.Temps {
		if !rider[tp.Image] {
			continue
		}
		if name, ok := pendingPetSprites[tp.Image]; ok && name == tp.Name {
			stillPending[tp.Image] = true
			continue
		}
		t.Errorf("宠物模板 %d %s 的形象 %d 是骑乘动画", tp.TempNo, tp.Name, tp.Image)
	}
	for id, name := range pendingPetSprites {
		if !stillPending[id] {
			t.Errorf("%s（%d）已不再指着骑乘动画，从 pendingPetSprites 删掉", name, id)
		}
	}
}
