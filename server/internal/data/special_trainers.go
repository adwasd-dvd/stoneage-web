package data

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Only these five reference shops are absent from the base pack. The village
// and gem trainers already have their own overlays. Keep the manor gates intact.
var specialTrainers = []struct {
	floor, x, y  int
	file, offers string
}{
	{4035, 7, 6, "01", "151,152,211,12,13,41,52"},
	{3036, 7, 6, "02", "210"},
	{1003, 19, 20, "04", "575,503"},
	{5103, 21, 13, "06", "615,616,617,618,631,635,636,638"},
	{4000, 92, 49, "08", "543,583,614,625,627,629,632,637,639,640,641"},
}

// 614, 638, 640 and 641 differ in effect or have no active skill. Never
// substitute the ability at the same number or modify existing pet skills.
var specialLessonIDs = map[int]int{614: 830, 638: 831, 640: 832, 641: 833}

// RestoreSpecialTrainers validates the whole batch before changing the world.
func (g *Game) RestoreSpecialTrainers(dir string) (int, error) {
	if g.Battle == nil {
		return 0, fmt.Errorf("缺少宠技数据")
	}
	npcDir := filepath.Join(dir, "npc")
	raw, err := os.ReadFile(filepath.Join(npcDir, gemTrainerPlacement))
	if err != nil {
		return 0, err
	}
	placements := parseCreate(GBK(raw), gemTrainerPlacement)
	regional, err := loadRegionalPetTraining(dir, g.Battle.Skills)
	if err != nil {
		return 0, err
	}
	if regional == nil {
		return 0, fmt.Errorf("缺少特殊宠技资格表")
	}
	skills, err := LoadSkills(filepath.Join(dir, "petskill2.txt"))
	if err != nil {
		return 0, err
	}
	codes, err := g.matchTrainingSpecies(dir, regional.Codes)
	if err != nil {
		return 0, err
	}
	var add []NPC
	rules := map[int]*PetTraining{}
	for _, spec := range specialTrainers {
		path := "file:freeshop/freeshop" + spec.file + ".arg"
		i := slices.IndexFunc(placements, func(n NPC) bool {
			return n.Type == "FreePetSkill" && n.Floor == spec.floor && n.X == spec.x && n.Y == spec.y && len(n.Args) == 1 && n.Args[0] == path
		})
		if i < 0 {
			return 0, fmt.Errorf("训练师配置缺失 %s", path)
		}
		n := placements[i]
		n.Function = "NPC_FreePetSkill"
		n.Arg = argString(npcDir, n.Args)
		if !plainSpecialShop(n.Arg) {
			return 0, fmt.Errorf("训练师参数变化 %s", path)
		}
		list, _ := ArgField(n.Arg, "pet_skill")
		if list != spec.offers {
			return 0, fmt.Errorf("训练师菜单变化 %s", path)
		}
		offers := strings.Split(list, ",")
		training := &PetTraining{Skills: map[int]*Skill{}, Codes: codes}
		for row, token := range offers {
			id, _ := strconv.Atoi(token)
			a, b := skills[id], regional.Skills[id]
			// Only redirect these rows. Old pets still resolve their original IDs.
			if mapped := specialLessonIDs[id]; mapped != 0 {
				b = g.Battle.Skills[mapped]
				if a == nil || b == nil || b.ID != mapped || a.Name != b.Name || a.Func != b.Func ||
					a.Price != b.Price || a.TrainingCode != b.TrainingCode || a.TrainingCondition != b.TrainingCondition || a.Unlisted != b.Unlisted {
					return 0, fmt.Errorf("训练师 %s 技能 %d 与本服 %d 不匹配", path, id, mapped)
				}
				offers[row] = strconv.Itoa(mapped)
			}
			if a == nil || b == nil ||
				a.Option != b.Option || a.Field != b.Field || a.Target != b.Target ||
				b.Price <= 0 || b.Unlisted || b.TrainingCode == "" || b.TrainingCondition != "" {
				return 0, fmt.Errorf("训练师 %s 技能 %d 不匹配", path, id)
			}
			found := false
			for _, code := range codes {
				if strings.Contains(code, b.TrainingCode) {
					found = true
					break
				}
			}
			if !found {
				return 0, fmt.Errorf("技能 %d 未找到符合条件的宠物", id)
			}
			training.Skills[b.ID] = b
		}
		n.Arg = strings.Replace(n.Arg, "pet_skill:"+list, "pet_skill:"+strings.Join(offers, ","), 1)
		f := g.Floors[n.Floor]
		if f == nil || !f.In(n.X, n.Y) || !g.Tiles.Walkable(f, n.X, n.Y) || n.Sprite <= 0 || n.CreateNum != 1 {
			return 0, fmt.Errorf("训练师位置无效 %s", path)
		}
		if _, warp := g.WarpAt(n.Floor, n.X, n.Y); warp {
			return 0, fmt.Errorf("训练师位置与传送点冲突 %s", path)
		}
		exists := false
		for _, other := range g.NPCs[n.Floor] {
			if other.Function == n.Function && other.X == n.X && other.Y == n.Y && other.Arg == n.Arg && g.TrainingFloors[n.Floor] != nil {
				exists = true
				continue
			}
			if other.Function == n.Function || other.X == n.X && other.Y == n.Y {
				return 0, fmt.Errorf("训练师位置或楼层规则冲突 %s", path)
			}
		}
		if exists {
			continue
		}
		if g.TrainingFloors[n.Floor] != nil || IsFishingArea(n.Floor) {
			return 0, fmt.Errorf("训练规则已存在 %s", path)
		}
		add = append(add, n)
		rules[n.Floor] = training
	}
	if g.TrainingFloors == nil {
		g.TrainingFloors = make(map[int]*PetTraining)
	}
	for _, n := range add {
		g.NPCs[n.Floor] = append(g.NPCs[n.Floor], n)
		g.TrainingFloors[n.Floor] = rules[n.Floor]
	}
	return len(add), nil
}

// The reference lessons do not charge event costs, move pets or warp players.
// Do not opt in to new event actions via a changed menu file.
func plainSpecialShop(arg string) bool {
	// ArgField is a substring search, including inside a message.
	for _, key := range []string{"PROFESSION", "FREE", "WARP", "NPC_POINT", "AddGold", "DelGold", "AddItem", "DelItem", "AddPet", "DelPet", "EvEnd", "EvNow", "Event_End", "Event_Now", "EvClr"} {
		if strings.Contains(arg, key) {
			return false
		}
	}
	seen := map[string]bool{}
	for _, s := range strings.Split(arg, "|") {
		if s == "" || s == "{" || s == "}" {
			continue
		}
		key, value, ok := strings.Cut(s, ":")
		if !ok || seen[key] || value == "" {
			return false
		}
		switch key {
		case "start_msg", "main_msg", "nothing_msg", "err_msg", "pet_skill":
		case "skill_rate":
			if value != "1.0" {
				return false
			}
		default:
			return false
		}
		seen[key] = true
	}
	return len(seen) == 6
}

// IsSpecialTrainer identifies the restored menus, without changing the
// village or gem trainers that have separate rules.
func (n NPC) IsSpecialTrainer() bool {
	if n.Function != "NPC_FreePetSkill" || n.Source != gemTrainerPlacement {
		return false
	}
	for _, s := range specialTrainers {
		if n.Floor == s.floor && n.X == s.x && n.Y == s.y {
			return true
		}
	}
	return false
}

func (g *Game) matchTrainingSpecies(dir string, raw map[int]string) (map[int]string, error) {
	temps, err := LoadEnemyTemps(filepath.Join(dir, "enemybase1.txt"))
	if err != nil {
		return nil, err
	}
	// skillcode.txt contains alternate spellings. Compare species in the two
	// actual battle tables, not the descriptive label (1132 is a different pet).
	codes := map[int]string{}
	for _, t := range temps {
		live := g.Battle.Temps[t.TempNo]
		if live != nil && t.Name == live.Name && t.Image == live.Image && t.Image > 0 && raw[t.TempNo] != "" {
			codes[t.TempNo] = raw[t.TempNo]
		}
	}
	return codes, nil
}

func (n NPC) IsVillageTrainer() bool {
	return n.Floor == 2000 && n.X == 72 && n.Y == 38 && n.Function == "NPC_FreePetSkill" && n.Source == gemTrainerPlacement && len(n.Args) == 1 && n.Args[0] == "file:freeshop/freeshop05.arg"
}
