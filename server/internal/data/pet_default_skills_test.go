package data

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// #581: obtainable pet templates carry attack (1) and guard (2) and their
// original signature skills (matched with the reference pack by name and
// image); skills only this server has stay.
func TestPetTemplatesCarryDefaultSkills(t *testing.T) {
	dir := filepath.Join(realData, "battle")
	if _, err := os.Stat(filepath.Join(dir, "enemybase1.txt")); err != nil {
		t.Skip("repository gamedata/battle is not checked out")
	}
	list, err := LoadEnemyTemps(filepath.Join(dir, "enemybase1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	skills, err := LoadSkills(filepath.Join(dir, "petskill2.txt"))
	if err != nil {
		t.Fatal(err)
	}
	temps := map[int]*EnemyTemp{}
	for _, tp := range list {
		temps[tp.TempNo] = tp
	}
	names := map[int]string{1: "攻击", 2: "防御", 506: "MP攻击", 601: "大地铠甲", 602: "水灵滋润", 603: "火焰威能",
		604: "风之吹息", 609: "采光术", 610: "破镜重圆", 611: "穿透术", 618: "音波冲击", 637: "净化之舞", 646: "元气",
		659: "相栖共生", 664: "天旋地转", 682: "炙烈", 828: "剧毒", 829: "狂猫乱抓改"}
	for _, tc := range []struct {
		temp  int
		name  string
		skill []int
	}{
		// Commercial pets: the 魔兽 four, 年兽-style box pets and 凯恩 get their signature skill back.
		{985, "赫拉克勒斯", []int{1, 2, 601}},
		{986, "翟贝里恩", []int{1, 2, 603}},
		{1047, "洛奇斯德", []int{1, 2, 602}},
		{1048, "缪那", []int{1, 2, 604}},
		{123, "多芬", []int{1, 2, 646}},
		{124, "温多芬", []int{1, 2, 646}},
		{918, "凯恩", []int{1, 2, 506}},
		{1180, "巴雅", []int{1, 2, 637}},
		{1181, "巴特", []int{1, 2, 637}},
		// 剧毒 and 狂猫乱抓改 (577 and 650 in the reference pack) under new numbers.
		{35, "史卡皮诺", []int{1, 2, 828}},
		{38, "史卡皮顿", []int{1, 2, 828}},
		{1189, "卡萝丽", []int{1, 2, 829}},
		// Our own 659 stays next to the restored 618.
		{1221, "莱福", []int{1, 2, 659, 618}},
		{1222, "乐多", []int{1, 2, 659, 618}},
		// Templates 1190-1209 had no skills at all.
		{1190, "艾克夫", []int{1, 2, 609, 610, 611}},
		{1198, "布里斯卡", []int{1, 2}},
		{1209, "亚瑟力", []int{1, 2}},
		// Wild pets get guard; skills only this server has stay.
		{1, "乌力", []int{1, 2}},
		{61, "阿哥亚", []int{100, 30, 1, 2}},
		{1297, "夏基", []int{1, 2, 682}},
		{1298, "卡克亚斯", []int{1, 2, 664}},
	} {
		tp := temps[tc.temp]
		if tp == nil {
			t.Errorf("template %d missing", tc.temp)
			continue
		}
		if got := strings.TrimSpace(tp.Name); got != tc.name {
			t.Errorf("template %d = %q, want %q", tc.temp, got, tc.name)
		}
		var got []int
		for i, s := range tp.Skills {
			if s < 0 {
				continue
			}
			got = append(got, s)
			if i >= tp.Slot {
				t.Errorf("%s skill %d sits in field %d, beyond slot %d", tc.name, s, i, tp.Slot)
			}
		}
		if !slices.Equal(got, tc.skill) {
			t.Errorf("%s (%d) skills = %v, want %v", tc.name, tc.temp, got, tc.skill)
		}
		for _, s := range tc.skill {
			if def := skills[s]; def == nil || names[s] != "" && strings.TrimSpace(def.Name) != names[s] {
				t.Errorf("%s skill %d is %+v, want %s", tc.name, s, def, names[s])
			}
		}
	}
	for id := 1190; id <= 1209; id++ {
		if tp := temps[id]; tp == nil || !slices.Contains(tp.Skills[:], 1) || !slices.Contains(tp.Skills[:], 2) {
			t.Errorf("template %d lacks attack or guard: %+v", id, tp)
		}
	}
}

// #581: the reference pack's 剧毒 (577) and 狂猫乱抓改 (650) join our table under
// unused numbers; our own 577 虚弱 and 650 强化 keep theirs.
func TestReferencePetSkillsAddedUnderNewNumbers(t *testing.T) {
	path := filepath.Join(realData, "battle", "petskill2.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skip("repository gamedata/battle is not checked out")
	}
	skills, err := LoadSkills(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id                 int
		name, fn, option   string
		field, target, buy int
	}{
		{828, "剧毒", "PETSKILL_Deeppoison", "剧 turn 5 成 50", 1, 6, 0},
		{829, "狂猫乱抓改", "PETSKILL_BattleModel", "5|5|麻|1|30|攻%20|101885 101884", 1, 3, 10000},
	} {
		s := skills[tc.id]
		if s == nil || s.Name != tc.name || s.Func != tc.fn || s.Option != tc.option ||
			s.Field != tc.field || s.Target != tc.target || s.Price != tc.buy {
			t.Errorf("skill %d = %+v", tc.id, s)
		}
	}
	for id, name := range map[int]string{577: "虚弱", 650: "强化"} {
		if s := skills[id]; s == nil || s.Name != name {
			t.Errorf("skill %d = %+v, want %s", id, s, name)
		}
	}
}
