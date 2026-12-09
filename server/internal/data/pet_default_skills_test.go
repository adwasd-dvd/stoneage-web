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
		659: "相栖共生", 664: "天旋地转", 682: "炙烈"}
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
