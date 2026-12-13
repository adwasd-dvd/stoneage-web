package world

import "time"

// ResidentExperienceGuide contains only game rules, route metadata and aggregate
// outcomes. The player page never receives resident names or reader identifiers.
type ResidentExperienceGuide struct {
	Program, Title, Floor, ShopFloor, Item, Status                       string
	Step, MinLevel, MaxLevel, Count, MinCost, MaxCost, Succeeded, Failed int
}

// ResidentExperienceGuides copies the public part of the forum on the world loop.
func (w *World) ResidentExperienceGuides() (guides []ResidentExperienceGuide) {
	w.Do(func() {
		if !w.residentSupplySharingEnabled() {
			return
		}
		now := w.now()
		revisions := make(map[string]string)
		titles := make(map[string]string)
		for i := len(w.aiActors.bbs.posts) - 1; i >= 0; i-- {
			post := w.aiActors.bbs.posts[i]
			exp := post.Experience
			if exp == nil {
				continue
			}
			k := exp.Key
			revision, known := revisions[k.Program]
			if !known {
				if program := w.aiActors.scripts[k.Program]; program != nil {
					revision = residentSupplyRevision(program)
					titles[k.Program] = program.Title
				}
				revisions[k.Program] = revision
			}
			status := "单次实绩，需独立复验"
			switch {
			case revision == "" || revision != k.Revision || k.Version != residentSupplyExperienceVersion:
				status = "脚本或规则已更新"
			case !now.Before(time.Unix(post.Created, 0).Add(residentBBSFresh)):
				status = "经验已过期"
			case post.Failed >= 2:
				status = "多次复验失败"
			case exp.Reliable:
				status = "两名以上居民独立验证"
			case post.Failed > 0:
				status = "已有复验失败，需重新核对"
			case post.Succeeded > 1:
				status = "有推进实绩，待独立复验"
			}
			guides = append(guides, ResidentExperienceGuide{
				Program: k.Program, Title: titles[k.Program], Floor: exp.FloorName, ShopFloor: exp.ShopFloorName, Item: exp.ItemName, Status: status,
				Step: k.Step, MinLevel: 5*k.LevelBand + 1, MaxLevel: 5*k.LevelBand + 5, Count: k.Count,
				MinCost: exp.MinCost, MaxCost: exp.MaxCost, Succeeded: post.Succeeded, Failed: post.Failed,
			})
		}
	})
	return guides
}
