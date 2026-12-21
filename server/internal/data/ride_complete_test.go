package data

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// importedRiders 是 #668 导入的骑乘套装（每套 12 个造型）里，已经确认坐骑、宠物、骑乘书都对得上、可以接进骑乘表的几套：
// 宠物原形象 → 套装的第一个编号。其余导入的套装缺宠物资料或宠物图，只是占位，不能接（见 #668 的坐骑对照表）。
var importedRiders = map[int]int{
	100872: 104156, // 白虎 佩露夏，证书第 12 位
	100871: 104168, // 蓝虎 普鲁夏，第 15 位
	104052: 104053, // 蓝狗 拉鲁拉哥（蓝色迅猛龙），第 22 位与精工宝石 Cd
	104115: 104077, // 拉鲁鲁（蓝鸟），第 31 位
	104118: 104204, // 阿尼朵（白豹），第 72 位（本服延伸的第三组证书位，#687）
}

// 骑乘表里每一条能用上的骑乘（宠物在骑乘按钮名单、庄园或精工名单里），都必须是“完整”的一行：
// 骑乘图、宠物图都在网页资源里，有用这张宠物图的宠物模板，证书骑宠还要有对应的骑乘书。
func TestRideTablesOnlyWireCompleteMounts(t *testing.T) {
	r := LoadRide(realData)
	if len(r.NewRideNo) == 0 {
		t.Skip("repository gamedata/ride is not checked out")
	}
	assets := filepath.Join(realData, "..", "assets")
	if _, err := os.Stat(filepath.Join(assets, "manifest.json")); err != nil {
		t.Skip("repository assets are not checked out")
	}
	b, err := LoadBattle(realData)
	if err != nil {
		t.Fatal(err)
	}
	items, err := LoadItems(realData)
	if err != nil {
		t.Fatal(err)
	}
	hasAnim := func(id int) bool {
		_, err := os.Stat(filepath.Join(assets, "anim", fmt.Sprintf("%d.json", id)))
		return err == nil
	}
	template := map[int]bool{}
	for _, tp := range b.Temps {
		template[tp.Image] = true
	}
	book := map[int]bool{}
	for _, it := range items {
		if it.UseFunc == "ITEM_useLearnRideCode" {
			if code, ok := strings.CutPrefix(strings.Split(it.Argument, "|")[0], "RIDE_PET"); ok {
				book[Atoi(code)] = true
			}
		}
	}
	inImported := func(id int) bool { return id >= 104026 && id < 104216 }
	check := func(what string, pet int, rides []int, bit int) {
		if !hasAnim(pet) {
			t.Errorf("%s：宠物 %d 没有宠物图", what, pet)
		}
		if !template[pet] {
			t.Errorf("%s：没有用宠物图 %d 的宠物模板", what, pet)
		}
		if bit >= 0 && !book[bit] {
			t.Errorf("%s：证书第 %d 位没有骑乘书", what, bit)
		}
		for _, s := range rides {
			if s <= 0 {
				t.Errorf("%s：有人物造型没有骑乘图号", what)
				continue
			}
			if !hasAnim(s) {
				t.Errorf("%s：骑乘图 %d 不在网页资源里", what, s)
			}
			if inImported(s) {
				first, ok := importedRiders[pet]
				if !ok || s < first || s >= first+12 {
					t.Errorf("%s：骑乘图 %d 是导入的套装，但不是宠物 %d 那一套", what, s, pet)
				}
			}
		}
	}
	col := func(rows [][]int, i int) []int {
		var out []int
		for _, row := range rows {
			if i < len(row) {
				out = append(out, row[i])
			}
		}
		return out
	}
	ridePet := map[int]bool{}
	for _, p := range r.RidePets {
		ridePet[p] = true
	}
	for i, pet := range r.PetList {
		if pet > 0 && ridePet[pet] && i < 3*32 {
			check(fmt.Sprintf("证书第 %d 位", i), pet, col(r.NewRideNo, i), i)
		}
	}
	for i, pet := range r.CommonPets {
		check(fmt.Sprintf("人物颜色骑宠 %d", pet), pet, col(r.CommonRideNo, i), -1)
	}
	for _, c := range r.Common1 {
		if len(c) >= 3 {
			check(fmt.Sprintf("指定人物骑宠 %d", c[2]), c[2], []int{c[0]}, -1)
		}
	}
	for i, pet := range r.ManorPets {
		check(fmt.Sprintf("庄园骑宠 %d", pet), pet, col(r.ManorRideNo, i), -1)
	}
	for pet, e := range r.equipment {
		check(fmt.Sprintf("精工骑乘 %d", pet), pet, col(r.equipRideNo, e.column), -1)
	}
	for pet, first := range importedRiders {
		if !ridePet[pet] {
			t.Errorf("完整的坐骑 %d 不在骑乘按钮名单（ridepet）里", pet)
		}
		seen := map[int]bool{}
		for model := 1; model <= 12; model++ {
			s := r.Sprite(100000+20*(model-1), 0, pet, [3]uint32{^uint32(0), ^uint32(0), ^uint32(0)})
			if s < first || s >= first+12 {
				t.Errorf("宠物 %d：造型 %d 选出 %d，不在 %d–%d", pet, model, s, first, first+11)
			}
			seen[s] = true
		}
		if len(seen) != 12 {
			t.Errorf("宠物 %d：12 种造型应当各用一个骑乘图，实际 %d 个", pet, len(seen))
		}
	}
	// 不管能不能用上：表里任何一格都不能指着别的宠物那套导入的骑乘图（停用的一律填 -1）。
	owner := func(id int) int {
		for pet, first := range importedRiders {
			if id >= first && id < first+12 {
				return pet
			}
		}
		return 0
	}
	equipPet := map[int]int{}
	for pet, e := range r.equipment {
		equipPet[e.column] = pet
	}
	for name, tbl := range map[string]struct {
		rows [][]int
		pet  func(int) int
	}{
		"NewRideNoList":      {r.NewRideNo, func(i int) int { return at(r.PetList, i) }},
		"CommonRideNoList":   {r.CommonRideNo, func(i int) int { return at(r.CommonPets, i) }},
		"PointRideNoList":    {r.ManorRideNo, func(i int) int { return at(r.ManorPets, i) }},
		"EquipageRideNoList": {r.equipRideNo, func(i int) int { return equipPet[i] }},
	} {
		for _, row := range tbl.rows {
			for i, id := range row {
				if inImported(id) && owner(id) != tbl.pet(i) {
					t.Errorf("%s 第 %d 列的 %d 是别的宠物那套导入骑乘图（这一列的宠物是 %d）", name, i, id, tbl.pet(i))
				}
			}
		}
	}
	for _, pet := range []int{100307, 100348, 100360} {
		if r.Rideable(pet) {
			t.Errorf("宠物 %d 没有自己的骑乘图，已停用，不应有骑乘按钮", pet)
		}
		if _, s := r.EquipmentRide(100000, pet); s != 0 {
			t.Errorf("宠物 %d 已停用精工骑乘，却选出 %d", pet, s)
		}
	}
	if !r.Rideable(104052) || r.Rideable(104124) {
		t.Error("蓝狗的宠物形象改为 104052 后，骑乘按钮应跟着它")
	}
}

// 本服保留原宠物模板和旧蓝狗形象号，将三套冲突的新增骑乘动画
// 从 104101、104119、104131 分别移到空段 104180、104192、104204。
// 宠物模板（enemybase1.txt）的形象不能是 #668 导入的骑乘图，否则宠物会画成人骑在坐骑上。
// 原版资料里有些敌人本来就用骑乘形象（勇士团员、家族守护神等用 1010xx–1013xx），不在此列。
func TestPetTemplatesDoNotUseRiderAnims(t *testing.T) {
	b, err := LoadBattle(realData)
	if err != nil || len(b.Temps) == 0 {
		t.Skip("repository gamedata is not checked out")
	}
	riderFirst := []int{104026, 104039, 104053, 104065, 104077, 104089, 104180, 104192, 104204, 104143, 104156, 104168}
	isRider := func(id int) bool {
		for _, f := range riderFirst {
			if id >= f && id < f+12 {
				return true
			}
		}
		return false
	}
	// These five base templates lacked standalone art before this import
	// (#687). Do not enable them via a rider image or remap combat IDs.
	r := LoadRide(realData)
	for temp, id := range map[int]int{1583: 104109, 1426: 104112, 1429: 104121, 1431: 104132, 1432: 104135} {
		if pet := b.Temps[temp]; pet == nil || pet.Image != id || r.Rideable(id) {
			t.Errorf("待认宠物 %d 的原形象 %d 不应被替换或开放骑乘", temp, id)
		}
	}
	for _, tp := range b.Temps {
		if !isRider(tp.Image) {
			continue
		}
		t.Errorf("宠物模板 %d %s 的形象 %d 是骑乘图", tp.TempNo, tp.Name, tp.Image)
	}
}

func at(s []int, i int) int {
	if i < len(s) {
		return s[i]
	}
	return 0
}
