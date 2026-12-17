package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

// Northern island menu M06. Haru accepts template 74 above level 14.
// Area 46 also has younger ones, so an encounter alone is insufficient.
var doctorKatanSpot = babyHuntSpot{floor: 100, x: 475, y: 178, temp: 74, area: 46}
var doctorKatanRoad = []activities.Point{{259, 179}, {291, 183}, {323, 187}, {349, 190}, {367, 188}, {378, 182}, {418, 182}, {452, 182}, {471, 181}, {475, 178}}

func (w *World) doctorKatanTicket(e *entity) int {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if it := e.inv[i]; it != nil && it.ID == 13070 {
			if def := w.itemDef(it); playerFeatherFits(e, def, 1400) && def.Argument == "0 1400 74 104" {
				return i
			}
		}
	}
	return -1
}

func (w *World) doctorKatanOpen(e *entity) bool {
	warp, ok := w.game.WarpAt(1400, 71, 116)
	return ok && warp.Free == "" && warp.ToFloor == 100 && warp.ToX == 259 && warp.ToY == 171 && w.doctorAreaReady(e, doctorKatanSpot)
}

func (w *World) doctorAreaReady(e *entity, s babyHuntSpot) bool {
	if w.game.Battle == nil {
		return false
	}
	preview := *e
	preview.floor, preview.x, preview.y = s.floor, s.x, s.y
	area := w.game.Battle.AreaAt(s.floor, s.x, s.y)
	return !w.encounterBlocked(&preview) && area != nil && area.Index == s.area && w.residentAreaOffersLevel(e, *area, 74, false, 15)
}

func (w *World) preferDoctorKatan(e *entity) bool {
	return e.floor == 1400 || w.doctorHotterTicket(e) < 0 && w.doctorKatanTicket(e) >= 0 && w.doctorKatanOpen(e)
}

func (t *doctorFirstTrip) huntArea() int {
	if t.katan {
		return 46
	}
	return 47
}

var doctorKatanTrail = func() []aiWaypoint {
	trail := []aiWaypoint{{x: 71, y: 116, exitFloor: 100}}
	for _, at := range doctorKatanRoad {
		trail = append(trail, aiWaypoint{x: at[0], y: at[1]})
	}
	return trail
}()

// An ordinary capture can retarget when the selected enemy leaves the
// field. A directed hunt must never spend the last pet slot that way.
func (w *World) lockDoctorCapture(e *entity, cmd *battle.Command, area int) {
	ft := e.fight
	if ft.room.practiceArea != nil && ft.room.practiceArea.Index == area && cmd.Target >= 0 && cmd.Target < len(ft.b.F) {
		f := ft.b.F[cmd.Target]
		if f.Alive() && f.Enemy() && f.Seed != nil && f.Seed.TempNo == 74 && f.Level >= 15 && (area != 46 || f.Level <= 16) && w.offerCapture(e, ft.b.F[ft.slot], f) {
			cmd.CaptureOnly = f
			return
		}
	}
	*cmd = battle.Command{Kind: battle.Guard, Target: -1}
}
