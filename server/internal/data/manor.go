package data

import "strings"

// Complete the partial add80 family pack using the working NPC templates
// already present in this game. Do not shadow a supplied NPC.
func (g *Game) completeManorNPCs() {
	find := func(floor int, fn string) *NPC {
		for i := range g.NPCs[floor] {
			n := &g.NPCs[floor][i]
			if n.Function == fn {
				return n
			}
		}
		return nil
	}
	add := func(n NPC, floor, x, y int) {
		f := g.Floors[floor]
		if f == nil || !f.In(x, y) || find(floor, n.Function) != nil {
			return
		}
		n.Floor, n.X, n.Y = floor, x, y
		n.X1, n.X2, n.Y1, n.Y2 = x, x, y, y
		n.CreateNum = 1
		g.NPCs[floor] = append(g.NPCs[floor], n)
	}
	if secretary := find(1041, "FmLetter"); secretary != nil {
		// fmletter.create covers 5..9. The tenth home has a free central tile.
		for i, pt := range [][3]int{{5031, 17, 6}, {6031, 14, 10}, {7031, 10, 7}, {8031, 15, 16}, {9031, 19, 19}, {7531, 10, 10}} {
			n := *secretary
			n.Family = 5 + i
			add(n, pt[0], pt[1], pt[2])
		}
	}
	// The deployed guide names the old 10032 map. The paired fmpoint10
	// guide and attendant in the reference pack use the local 7532 arena.
	if g.Floors[7530] == nil || g.Floors[7532] == nil {
		return
	}
	guide := find(7530, "FMWarpMan")
	if guide != nil && g.Floors[10032] == nil && strings.Contains(guide.Arg, "WARP1:10032,28,14") && strings.Contains(guide.Arg, "WARP2:10032,13,26") {
		guide.Arg = strings.NewReplacer("WARP1:10032,28,14", "WARP1:7532,10,15", "WARP2:10032,13,26", "WARP2:7532,22,15").Replace(guide.Arg)
	}
	add(NPC{Type: "npcgen_fmpkman", Function: "FMPKMan", Sprite: 16989, Name: "家族对战服务员", Dir: 6,
		Arg: "ID:10|WARP:7530,53,52|MainMsg:需要什么服务？|ViewMsg:场内人数|LeavepkMsg:要离开对战场吗？"}, 7532, 18, 23)
	// 7531 (9,19) is blocked in this map. Land just inside the return tiles.
	if gate := find(5030, "WarpMan"); gate != nil && g.Floors[7531] != nil {
		for _, n := range g.NPCs[5030] {
			if n.Function != "WarpMan" || !strings.Contains(n.Arg, "MANOR=4") || !strings.Contains(n.Arg, "ITEM=20229") {
				continue
			}
			for _, old := range g.NPCs[7530] {
				if old.Function == "WarpMan" && strings.Contains(old.Arg, "WARP:7531,") {
					return
				}
			}
			n.Arg = strings.NewReplacer("MANOR=4", "MANOR=9", "20229", "20768", "5031,9,19", "7531,9,17").Replace(n.Arg)
			n.Floor, n.X, n.Y, n.X1, n.X2, n.Y1, n.Y2 = 7530, 55, 26, 55, 55, 26, 26
			n.Source, n.Args = "", nil
			g.NPCs[7530] = append(g.NPCs[7530], n)
			break
		}
	}
}
