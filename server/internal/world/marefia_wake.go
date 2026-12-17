package world

import "time"

const sceneryCrowdLimit = 30
const sceneryLastObservation = 15 * time.Second
const sceneryTalkLimit = 6

// The same landing can be occupied on the next roster wake. Per-stop
// budgets never carry a cached pet from one village to another.
type sceneryStop struct {
	id, name string
	x, y     int
	talk     *sceneryTalk
}

func (r *aiResident) sceneryStop(floor int) sceneryStop {
	switch floor {
	case 1400:
		return sceneryStop{mmKatanFromCamp, "卡坦", 72, 107, &r.katanTalk}
	case 1200:
		return sceneryStop{mmKelFromCamp, "柯尔克", 48, 37, &r.kelTalk}
	}
	return sceneryStop{}
}

func (s sceneryStop) near(x, y int) bool { return max(abs(x-s.x), abs(y-s.y)) <= 3 }

// A logout can discard an in-flight walk after reaching the landing.
// Reconstruct only the local conversation from live pet and quest state.
func (w *World) resumeSceneryTalk(e *entity) bool {
	r := e.aiActor.resident
	stop := r.sceneryStop(e.floor)
	if !w.aiActors.expeditions || stop.talk == nil || !stop.near(e.x, e.y) || stop.talk.tries >= sceneryTalkLimit ||
		r.nativeRouteID != "" || r.trainingRoute != nil || r.returning || r.script != nil || r.sharedAssist != nil ||
		e.aiActor.owner != nil || e.follow != nil || e.party != nil || e.bus != nil || e.busy() || e.window != nil || e.assistTask != nil || e.char.HP == 0 ||
		residentHasFreight(e) || !e.eventDone(70) || !w.hasItem(e, 19624) {
		return false
	}
	d := w.importedAssistRoutes[stop.id]
	if d.program == nil || d.program.ID != stop.id || d.floor != e.floor || d.anchor.x != stop.x || d.anchor.y != stop.y {
		return false
	}
	m, _ := w.sceneryCandidate(e, sceneryLevel(stop.id), e.floor, false)
	if m == nil || (m.TempNo == transPetRebl2 && !e.eventDone(180)) || stop.talk.pet != nil && m != stop.talk.pet {
		return false
	}
	if e.x != stop.x || e.y != stop.y {
		return w.returnToSceneryLanding(e, stop, m)
	}
	r.sceneryWakeFloor = 0
	// Reopen a timed-out drop only when both native restrictions have cleared.
	// Health hints retain their own attempt limit.
	if stop.talk.crowded >= sceneryCrowdLimit {
		m, _ := w.residentSceneryPet(e, sceneryLevel(stop.id), e.floor)
		if m == nil || m != stop.talk.pet {
			return false
		}
		if _, _, ok := w.sceneryDropPosition(e); !ok {
			return false
		}
		stop.talk.crowded = 0
	}
	detail, raised, retry := w.trySceneryTalk(e, d.program, stop.talk)
	if !retry && !raised && (stop.talk.tries == sceneryTalkLimit || stop.talk.crowded == sceneryCrowdLimit) {
		w.recordAIProfile(e.aiActor, stop.name+"解限未完成", detail)
		w.saveAIActor(e)
	}
	if raised {
		w.saveAIActor(e)
	}
	return raised || retry
}

// A second wake can restore the nearby fallback coordinates.
// Re-plan one ordinary step at a time so a newly occupied tile never
// triggers a teleport, an encounter shortcut or the generic town recall.
func (w *World) returnToSceneryLanding(e *entity, stop sceneryStop, m *Pet) bool {
	r := e.aiActor.resident
	if r.sceneryWakeFloor != e.floor {
		return false
	}
	stop.talk.pet = m
	if w.aiWalkable(e.floor, stop.x, stop.y) {
		path := w.findAIPathWithin(e, e.x, e.y, aiWaypoint{x: stop.x, y: stop.y}, 6, true, nil, func(x, y int) bool {
			return stop.near(x, y) && w.aiWalkable(e.floor, x, y)
		})
		if len(path) > 0 {
			step := MOVE[path[0]]
			x, y := e.x+step[0], e.y+step[1]
			if stop.near(x, y) && w.aiWalkable(e.floor, x, y) {
				w.movePlayer(e, e.x, e.y, path[0])
				if e.x == x && e.y == y {
					if x == stop.x && y == stop.y {
						stop.talk.crowded = 0
						r.sceneryWakeFloor = 0
					}
					return true
				}
			}
		}
	}
	if stop.talk.crowded >= sceneryCrowdLimit {
		return false
	}
	stop.talk.crowded++
	if stop.talk.crowded == sceneryCrowdLimit {
		w.recordAIProfile(e.aiActor, stop.name+"解限未完成", "重登后景点仍被占用或无法到达")
		w.saveAIActor(e)
		return false
	}
	return true
}
