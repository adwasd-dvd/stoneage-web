package world

import "sa/server/internal/activities"

// Only a successful, booked gathering trip can lend its cooldown to the
// blocked parent. A later script or another life invalidates this handoff.
func (w *World) materialResume(e *entity, p *activities.Script) bool {
	r := e.aiActor.resident
	l := r.workLedger
	if w.residentLedgerMode() != residentLedgerOn || l == nil || l.Resume == nil || l.fromPreviousLife(e) {
		return false
	}
	res, now := l.Resume, w.now()
	return res.materialTrip != "" && res.materialTrip == r.lastScript && res.Key == "script:"+p.ID && res.Bid.Script == p.ID &&
		res.gapCooldown.Equal(r.lastScriptUntil) && res.gapTrial.Equal(r.nextScriptTrial) && now.Before(res.Deadline) && !w.residentWorkBlocked(e, res.Bid)
}

// Use the same return point and public doors as a player. Verify the
// onward walk before leaving the gathering area. Never alter the save point.
func (w *World) returnFromMaterialTrip(e *entity, p *activities.Script) bool {
	if !w.materialResume(e, p) || e.busy() || e.window != nil || e.party != nil || e.bus != nil || e.assistTask != nil || e.aiActor.owner != nil || residentHasFreight(e) || e.aiActor.resident.script != nil || e.aiActor.resident.returning || p.Starts(e.floor) {
		return false
	}
	h, block := w.checkReturnHome(e)
	if block != returnHomeAllowed {
		return false
	}
	t, ok := arrivalTargets[e.aiActor.resident.lastScript]
	if !ok || t.item == 0 || e.floor != h.Floor && !t.at(e) {
		return false
	}
	probe := *e
	at := func(f, x, y int) bool {
		probe.floor, probe.x, probe.y = f, x, y
		_, ok := w.residentScriptStart(&probe, p)
		return ok && len(w.scriptShortfalls(&probe, p)) == 0
	}
	if !at(h.Floor, h.X, h.Y) {
		for _, door := range w.warpTiles(h.Floor, p.Floor) {
			warp, ok := w.game.WarpAt(h.Floor, door.x, door.y)
			// A remembered path can end at a warp now blocked by a ground item.
			if !ok || w.blockedByGround(h.Floor, door.x, door.y) || !at(warp.ToFloor, warp.ToX, warp.ToY) {
				continue
			}
			if e.floor == h.Floor {
				if w.walkPublicResidentExitWithin(e, door, "带材料返回 · "+p.Title, 50) {
					return true
				}
				continue
			}
			probe.floor, probe.x, probe.y = h.Floor, h.X, h.Y
			if !door.reached(h.X, h.Y) && len(w.searchAIResidentPath(&probe, h.X, h.Y, door, 50)) == 0 {
				continue
			}
			return w.returnHome(e)
		}
		return false
	}
	return e.floor != h.Floor && w.returnHome(e)
}
