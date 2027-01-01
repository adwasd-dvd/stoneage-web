package data

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

var fishingAreaFloors = []int{2000, 2001, 2002, 2003, 2004, 2005, 2006, 2007, 2008, 2009, 2011, 2012, 2014, 2020}

func IsFishingArea(floor int) bool { return slices.Contains(fishingAreaFloors, floor) }

// Only the fishing-area overlay places this board under the item-shop roof (#2777).
// Load keeps the base pack's normal board; board storage and other loaders are unchanged.
func isMarinaShopRoofRumorBoard(n NPC) bool {
	return n.Floor == 2000 && n.Source == "genout/2000npc_m.create" &&
		n.X1 == 73 && n.Y1 == 69 && n.X2 == 73 && n.Y2 == 69 &&
		n.Type == "npcgen_dengon" && n.Function == "Dengon" && n.Sprite == 10062 && n.Name == "玛丽娜丝的传言板"
}

type FishingMarket struct {
	Prices   map[int]int // Pack item ID to base price.
	Training *PetTraining
}

// Use the matching village maps, NPCs, shops and both ends of boundary warps.
// The live item and combat catalog remains the authority for existing saves.
func (g *Game) ApplyFishingArea(dir string) error {
	floors, _, err := LoadFloors(filepath.Join(dir, "map"))
	if err != nil {
		return err
	}
	tiles, err := LoadMapSet(filepath.Join(dir, "map", "mapset.txt"))
	if err != nil {
		return err
	}
	warps, err := LoadMapWarps(filepath.Join(dir, "map", "mapwarp.txt"))
	if err != nil {
		return err
	}
	npcs, err := LoadNPCs(filepath.Join(dir, "npc"))
	if err != nil {
		return err
	}
	items, err := loadItemTable(filepath.Join(dir, "itemset6.txt"))
	if err != nil {
		return err
	}
	market := &FishingMarket{Prices: make(map[int]int)}
	if g.Battle != nil {
		market.Training, err = loadRegionalPetTraining(dir, g.Battle.Skills)
		if err != nil {
			return fmt.Errorf("读取渔村宠物特殊训练：%w", err)
		}
	}
	if tr := market.Training; tr != nil {
		tr.Codes, err = g.matchTrainingSpecies(dir, tr.Codes)
		if err != nil {
			return fmt.Errorf("核对渔村特训物种：%w", err)
		}
		ref, err := LoadSkills(filepath.Join(dir, "petskill2.txt"))
		if err != nil {
			return err
		}
		// Keep the live 614 variant on existing pets. Only expose the exact
		// reference move at this counter when its distinct ID is installed.
		if a, b := ref[614], g.Battle.Skills[830]; a != nil && b != nil && b.ID == 830 && b.TrainingCode == "Pa" && !b.Unlisted && b.Price > 0 {
			want := *a
			want.ID = b.ID
			if want == *b {
				tr.Skills[b.ID] = b
			}
		}
	}
	for id, def := range items {
		if sameCatalogItem(g.Items[id], def) {
			market.Prices[id] = def.Cost
		}
	}
	for _, id := range fishingAreaFloors {
		f := floors[id]
		if f == nil {
			return fmt.Errorf("渔村楼层 %d 缺失", id)
		}
		for _, plane := range [][]uint16{f.Tiles, f.Objs} {
			for _, tile := range plane {
				if g.Tiles[int(tile)] != tiles[int(tile)] {
					return fmt.Errorf("渔村楼层 %d 图块 %d 通行属性冲突", id, tile)
				}
			}
		}
	}
	lookup := func(id int) *Floor {
		if IsFishingArea(id) {
			return floors[id]
		}
		return g.Floors[id]
	}
	bound := func(w Warp) bool { return IsFishingArea(w.Floor) || IsFishingArea(w.ToFloor) }
	selected := make(map[int]map[[2]int]Warp)
	walling := make(map[int][]NPC)
	var warnings []string
	for _, n := range npcs {
		if !IsFishingArea(n.Floor) || !showMapNPC(n) || isMarinaShopRoofRumorBoard(n) {
			continue
		}
		if !floors[n.Floor].In(n.X, n.Y) {
			warnings = append(warnings, fmt.Sprintf("忽略渔村楼层 %d 的越界 NPC %s", n.Floor, n.Name))
			continue
		}
		if n.Floor == 2000 && n.X == 71 && n.Y == 64 && n.Name == "羽毛店商人" &&
			n.Source == "scipt_plus/test2nd/test2nd.create" {
			n.Name, n.Sprite, n.Function = "练级传送员", 16067, "TrainingTransport"
			n.Type, n.Args, n.Arg, n.Text = "training_transport", nil, "", ""
		}
		if n.IsVillageTrainer() && market.Training != nil && market.Training.Skills[830] != nil {
			list, _ := ArgField(n.Arg, "pet_skill")
			offers := strings.Split(list, ",")
			if i := slices.Index(offers, "614"); i >= 0 {
				offers[i] = "830"
				n.Arg = strings.Replace(n.Arg, "pet_skill:"+list, "pet_skill:"+strings.Join(offers, ","), 1)
			}
		}
		keepMarinaCookingRequests(&n, g.NPCs[n.Floor])
		walling[n.Floor] = append(walling[n.Floor], n)
	}
	for _, w := range append(warps, NPCWarps(npcs)...) {
		if !bound(w) {
			continue
		}
		at, dest := lookup(w.Floor), lookup(w.ToFloor)
		if at == nil || dest == nil || !at.In(w.X, w.Y) || !dest.In(w.ToX, w.ToY) {
			warnings = append(warnings, fmt.Sprintf("忽略渔村越界传送 %d (%d,%d) → %d (%d,%d)", w.Floor, w.X, w.Y, w.ToFloor, w.ToX, w.ToY))
			continue
		}
		pos := [2]int{w.X, w.Y}
		if old, ok := g.Warps[w.Floor][pos]; ok && !bound(old) {
			return fmt.Errorf("渔村边界传送与 %d (%d,%d) 的现役入口冲突", w.Floor, w.X, w.Y)
		}
		if selected[w.Floor] == nil {
			selected[w.Floor] = make(map[[2]int]Warp)
		}
		selected[w.Floor][pos] = w
	}
	for _, pair := range [][2]int{{2000, 2005}, {2005, 2000}, {100, 2000}, {2000, 100}, {2006, 2000}, {2000, 2006}} {
		found := false
		for _, w := range selected[pair[0]] {
			if w.ToFloor == pair[1] && g.Tiles.Walkable(lookup(w.ToFloor), w.ToX, w.ToY) {
				found = true
				break
			}
		}
		if !found {
			return fmt.Errorf("渔村缺少可用传送 %d → %d", pair[0], pair[1])
		}
	}
	elders := loadElders(npcs)
	for _, id := range fishingAreaFloors {
		g.Floors[id], g.NPCs[id] = floors[id], walling[id]
	}
	for floor, entries := range g.Warps {
		for pos, w := range entries {
			if bound(w) {
				delete(g.Warps[floor], pos)
			}
		}
	}
	for floor, entries := range selected {
		if g.Warps[floor] == nil {
			g.Warps[floor] = make(map[[2]int]Warp)
		}
		for pos, w := range entries {
			g.Warps[floor][pos] = w
		}
	}
	for id, old := range g.Elders {
		if IsFishingArea(old.Floor) {
			delete(g.Elders, id)
		}
	}
	for id, elder := range elders {
		if IsFishingArea(elder.Floor) {
			g.Elders[id] = elder
		}
	}
	g.FishingMarket = market
	g.Warnings = append(g.Warnings, warnings...)
	return nil
}

func (m *FishingMarket) BasePrice(id, current int) int {
	if m != nil {
		if price, ok := m.Prices[id]; ok {
			return price
		}
	}
	return current
}
