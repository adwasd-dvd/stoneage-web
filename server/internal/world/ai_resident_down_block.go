package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"
)

// A resident that keeps going down at the same place must not just heal and
// go back (#523, #315): a Lv.53 resident fresh on Jiru Island went down there
// 14 times in a row, healing at the Danna clinic in between. Danger reports
// did not stop it: losses on the way have no practice area, and the clinic
// resets the defeat count. Character downs are therefore counted per
// encounter area, and per native route destination when the down happened
// on the route; enough of them within the window block the area for the
// resident for a cooldown. Spot choice, native routes, the decision point's
// diagnosis and its danger retry all respect the block, so the resident has
// to choose something else: a lower-tier spot, its pet or gear, or a party.
const (
	residentDownBlockCount    = 3
	residentDownBlockWindow   = 2 * time.Hour
	residentDownBlockCooldown = 2 * time.Hour
	residentDownBlockReason   = "近两小时在此倒下多次，暂停前往，先换地方或补强"
)

type residentDownGuard struct {
	downs   map[int][]time.Time // encounter area -> recent character downs
	blocked map[int]time.Time   // encounter area -> blocked until
}

// noteResidentCharacterDown records a character down at an area, and at the
// destination of the native route the resident was on.
func (w *World) noteResidentCharacterDown(e *entity, area *data.EncountArea) {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return
	}
	r := e.aiActor.resident
	areas := []int{}
	if area != nil {
		areas = append(areas, area.Index)
	}
	if route := residentNativeRouteByID(r.nativeRouteID); route != nil && (area == nil || route.Destination.Encounter != area.Index) {
		areas = append(areas, route.Destination.Encounter)
	}
	now := w.now()
	g := &r.downGuard
	if g.downs == nil {
		g.downs, g.blocked = make(map[int][]time.Time), make(map[int]time.Time)
	}
	for _, index := range areas {
		kept := g.downs[index][:0]
		for _, at := range g.downs[index] {
			if now.Sub(at) < residentDownBlockWindow {
				kept = append(kept, at)
			}
		}
		kept = append(kept, now)
		g.downs[index] = kept
		if len(kept) < residentDownBlockCount || now.Before(g.blocked[index]) {
			continue
		}
		g.blocked[index] = now.Add(residentDownBlockCooldown)
		g.downs[index] = nil
		if w.aiActors != nil {
			w.aiActors.decisions.DownBlocks++
		}
		r.training.assigned = false
		r.nativeRouteID, r.trainingRoute = "", nil
		name := fmt.Sprintf("%s遇敌区 %d", w.floorName(e.floor), index)
		if a := w.residentEncounterArea(index); a != nil {
			name = fmt.Sprintf("%s遇敌区 %d", w.floorName(a.Floor), index)
		}
		w.recordAIProfile(e.aiActor, "连续倒下", fmt.Sprintf("%s · %d 小时内倒下 %d 次，%d 小时内不再前往，改选低一档、补强宠物装备或组队",
			name, int(residentDownBlockWindow.Hours()), len(kept), int(residentDownBlockCooldown.Hours())))
	}
}

// residentDownBlocked reports that repeated downs closed an area for now.
func (w *World) residentDownBlocked(e *entity, area int) bool {
	if e.aiActor == nil || e.aiActor.resident == nil {
		return false
	}
	return w.now().Before(e.aiActor.resident.downGuard.blocked[area])
}

func (w *World) residentEncounterArea(index int) *data.EncountArea {
	if w.game.Battle == nil {
		return nil
	}
	for i := range w.game.Battle.Areas {
		if w.game.Battle.Areas[i].Index == index {
			return &w.game.Battle.Areas[i]
		}
	}
	return nil
}
