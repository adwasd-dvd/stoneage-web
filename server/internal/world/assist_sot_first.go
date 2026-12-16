package world

import (
	"fmt"
	"slices"

	"sa/server/internal/activities"
)

const sotFirstWalk = "sot-c1-to-c2"

// The no-feather branch of ⑥环岛SOT-C路线 starts at the first checker.
// The imported walk starts outside the village. Keep that entry for players
// already there, and give the longer route a separate checkpoint identity.
func (w *World) withSOTFirstWalk(programs []*activities.Script) []*activities.Script {
	var road *activities.Script
	for _, p := range programs {
		if p.ID == sotFirstWalk || slices.Contains(p.Aliases, sotFirstWalk) {
			return programs
		}
		if p.ID == "s2-3bb8e4bc7e27" {
			road = p
		}
	}
	if w.game == nil || road == nil || road.Unavailable != "" || fmt.Sprintf("%x", experienceSourceVersion(road)) != "ac2c5f56e82033bbcb523569bd723a53d5663da9ce225ec67b7abd11afa5db47" {
		return programs
	}
	from := activities.ContractPlace{Floor: 1000, Anchor: activities.Point{125, 99}}
	to := activities.ContractPlace{Floor: 1100, Anchor: activities.Point{97, 76}}
	p := &activities.Script{
		ID: sotFirstWalk, Title: "萨岛环岛 SOT-C · 第一站出村到第二站", Category: "任务", Folder: "版本任务 › 1.82",
		Purpose: "仅带路，从萨村第一站步行到柯奥村第二站。无需羽毛。先在第一站答题换石，到站后刷新，选第二站答题。",
		Floor:   from.Floor, Anchor: from.Anchor, Entries: []activities.ScriptEntry{{Floor: from.Floor, Anchor: from.Anchor}},
		Contract: &activities.ScriptContract{Status: activities.ContractPending, Evidence: "脚本2 环岛 SOT-C 无羽毛出村分支", Requires: activities.ContractRequires{At: &from}, Produces: activities.ContractProduces{At: &to}},
		Code:     [][]string{{"waitmap", "1000", "3"}, {"set", "自动逃跑", "1"}, {"walkpos", "123", "102"}, {"walkpos", "120", "106"}, {"chmap", "120", "112"}},
	}
	p.Code = append(p.Code, road.Code...)
	route, err := w.compileScript2Route(p, nil)
	if err != nil || route.Destination.Floor != to.Floor || route.Destination.At != to.Anchor || route.Destination.Encounter != 0 {
		return programs
	}
	return append(programs, p)
}
