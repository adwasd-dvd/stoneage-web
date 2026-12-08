package data

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
)

const tearSeaFisherPlacement = "sa60/newbie/newbie.create"
const tearSeaFisherArgument = "file:sa60/newbie/breath"

func (n NPC) IsTearSeaFisher() bool {
	return n.Floor == 200 && n.X == 100 && n.Y == 1018 && n.Name == "老渔民" &&
		n.Function == "ExChangeMan" && slices.Contains(n.Args, tearSeaFisherArgument)
}

// RestoreTearSeaFisher loads just the missing original NPC near the shore.
func (g *Game) RestoreTearSeaFisher(dir string) error {
	if slices.ContainsFunc(g.NPCs[200], NPC.IsTearSeaFisher) {
		return nil
	}
	npcDir := filepath.Join(dir, "npc")
	placement, err := os.ReadFile(filepath.Join(npcDir, tearSeaFisherPlacement))
	if err != nil {
		return err
	}
	for _, n := range parseCreate(GBK(placement), tearSeaFisherPlacement) {
		if n.Type != "changeevent" {
			continue
		}
		n.Function = "ExChangeMan"
		if !n.IsTearSeaFisher() {
			continue
		}
		floor := g.Floors[n.Floor]
		if floor == nil || !floor.In(n.X, n.Y) || n.Sprite <= 0 ||
			slices.ContainsFunc(g.NPCs[n.Floor], func(other NPC) bool { return other.X == n.X && other.Y == n.Y }) {
			return fmt.Errorf("老渔民原坐标不可用：%d (%d,%d)", n.Floor, n.X, n.Y)
		}
		n.Arg = argString(npcDir, n.Args)
		if n.Arg == "" {
			return fmt.Errorf("老渔民缺少原版补给对话")
		}
		g.NPCs[n.Floor] = append(g.NPCs[n.Floor], n)
		return nil
	}
	return fmt.Errorf("参考包缺少泪之海入口老渔民")
}
