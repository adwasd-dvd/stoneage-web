package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// 切换记录点 (#592; pet fusion #584 is the first caller) is a generic
// remedy step: the resident walks to a village's record-point totem
// (SavePoint NPC, npc_savepoint.c) and registers there through the same
// talk and window reply a player uses. Afterwards "return to the record
// point" lands in that village and the resident's daily circuit moves with
// it.
//
// API for plans (leveling, supply, fusion, …):
//   - residentRecordPointShortfall(e, village): the preconditions, nil when
//     the resident can switch now. The totem condition is the totem's own
//     check (registered before, or carrying one of its GetItem options); the
//     location is the village's totem; and the cooldown below.
//   - residentRecordPointContract(village): the same preconditions and the
//     output (the new record point) as a #571 contract.
//   - stepResidentRecordPoint(e, village, reason): one step of the switch.
//   - residentRecordPointCooling(e): the anti-flapping cooldown.
//
// Callers decide when a switch is worth it; the cooldown only stops a
// resident from moving back and forth.

// residentRecordPointCooldown is the shortest stay after a switch.
const residentRecordPointCooldown = 24 * time.Hour

var residentRecordPointScript = activities.Script{
	ID: "native-record-point", Title: "切换记录点", Category: activities.SegmentCategory,
	Purpose: "走到村里的记录点图腾，满足图腾的条件（登记过，或交出它要的东西）后登记；之后回记录点就回到这个村，居民的日常路线也跟着搬过去。",
	Code:    [][]string{{"record_point"}},
}

// residentRecordPoint is where a resident moved its record point, kept in
// its save so the circuit follows after a restart.
type residentRecordPoint struct {
	Village int       `json:"village,omitempty"`
	MovedAt time.Time `json:"movedAt,omitzero"`
}

func (p residentRecordPoint) saved() *residentRecordPoint {
	if p.Village == 0 {
		return nil
	}
	return &p
}

// residentRecordPointCircuit is the resident routine of a village, nil when
// residents have none there (they could not live in that village).
func (w *World) residentRecordPointCircuit(village int) *aiResidentCircuit {
	switch village {
	case fishingVillage:
		return w.fishingResidentCircuit()
	case samugirCircuit.villageFloor:
		return &samugirCircuit
	}
	return nil
}

// residentRecordPointTotem is the record-point totem in a village and its ID.
func (w *World) residentRecordPointTotem(village int) (*entity, int) {
	for _, n := range w.floors[village] {
		if n.npc != nil && n.npc.Function == "SavePoint" && !n.hidden() {
			if id, ok := savePointArg(n); ok {
				return n, id
			}
		}
	}
	return nil, 0
}

// residentRecordPointCooling: the resident switched recently and stays put
// until the returned time.
func (w *World) residentRecordPointCooling(e *entity) (time.Time, bool) {
	moved := e.aiActor.resident.recordPoint.MovedAt
	until := moved.Add(residentRecordPointCooldown)
	return until, !moved.IsZero() && w.now().Before(until)
}

// residentRecordPointContract is the step's contract for one village: be at
// the totem with what it asks for (the first GetItem option is listed; the
// totem accepts any), and get the record point it registers.
func (w *World) residentRecordPointContract(village int) *activities.ScriptContract {
	c := &activities.ScriptContract{Status: activities.ContractPending, Evidence: "npc_savepoint.c 与本服记录点图腾数据",
		Consumes: activities.ContractConsumes{Minutes: 2}}
	n, _ := w.residentRecordPointTotem(village)
	if n == nil {
		return c
	}
	c.Requires.At = &activities.ContractPlace{Floor: village, Anchor: activities.Point{n.x, n.y}}
	if spec, ok := data.ArgField(n.npc.Arg, "GetItem"); ok {
		if needs := parseNeeds(strings.Split(spec, ",")[0], "&", false); len(needs) > 0 {
			for _, need := range needs {
				c.Requires.Items = append(c.Requires.Items, activities.ContractItem{ID: need.ID, Count: need.N})
			}
			c.Consumes.Items = c.Requires.Items
		}
	}
	if born, ok := data.ArgField(n.npc.Arg, "Born"); ok {
		if f := strings.Split(born, ","); len(f) == 3 {
			c.Produces.At = &activities.ContractPlace{Floor: data.Atoi(f[0]), Anchor: activities.Point{data.Atoi(f[1]), data.Atoi(f[2])}}
		}
	}
	return c
}

// residentRecordPointShortfall checks the step's preconditions.
func (w *World) residentRecordPointShortfall(e *entity, village int) *scriptShortfall {
	r := e.aiActor.resident
	switch {
	case r.circuit.villageFloor == village:
		return &scriptShortfall{Kind: shortfallStart, Reason: assistReasonUnavailable, Detail: "记录点已经在这个村"}
	case w.residentRecordPointCircuit(village) == nil:
		return &scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable,
			Detail: fmt.Sprintf("地图 %d 还没有居民的日常路线，不能把记录点搬过去", village)}
	}
	if until, cooling := w.residentRecordPointCooling(e); cooling {
		return &scriptShortfall{Kind: shortfallStart, Reason: assistReasonBusy,
			Detail: "刚换过记录点，" + until.Format("01-02 15:04") + " 前不再换，避免来回搬"}
	}
	n, id := w.residentRecordPointTotem(village)
	if n == nil {
		return &scriptShortfall{Kind: shortfallGate, Reason: assistReasonUnavailable, Detail: fmt.Sprintf("地图 %d 没有记录点图腾", village)}
	}
	if !savePointFlag(e, id) {
		if _, ok := w.savePointItems(e, n.npc.Arg); !ok {
			msg, _ := data.ArgField(n.npc.Arg, "RequestMsg")
			return &scriptShortfall{Kind: shortfallItem, Reason: assistReasonMissingItem,
				Detail: n.name + "要的东西身上没有（" + strings.ReplaceAll(msg, "\\n", "") + "）"}
		}
	}
	return nil
}

// stepResidentRecordPoint carries out one step of the switch: walk to the
// totem in the village (the resident must already be there), then talk and
// answer "yes" like a player. acting means the step used the resident's
// turn; done means the record point moved. A shortfall is returned when the
// switch cannot happen; the caller records it and goes on with its plan.
func (w *World) stepResidentRecordPoint(e *entity, village int, reason string) (acting, done bool, short *scriptShortfall) {
	if s := w.residentRecordPointShortfall(e, village); s != nil {
		return false, false, s
	}
	if e.floor != village {
		return false, false, &scriptShortfall{Kind: shortfallStart, Reason: assistReasonPath, Detail: fmt.Sprintf("要先到地图 %d", village)}
	}
	r := e.aiActor.resident
	n, id := w.residentRecordPointTotem(village)
	// The totem answers within two tiles when faced in a straight line
	// (NPC_SavePointTalked), the same reach a player has.
	if dx, dy := n.x-e.x, n.y-e.y; chebyshev(e, n) > 2 || dx != 0 && dy != 0 && abs(dx) != abs(dy) {
		goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
		if r.destination != goal || len(r.path) == 0 {
			if len(w.aiResidentPath(e, goal)) == 0 {
				return false, false, &scriptShortfall{Kind: shortfallGate, Reason: assistReasonPath, Detail: "走不到" + n.name}
			}
		}
		e.aiActor.goal = "切换记录点 · 去记录点图腾"
		floor, x, y := e.floor, e.x, e.y
		w.walkAIResident(e, goal)
		// A refused step yields the turn; the next call looks again.
		return e.floor != floor || e.x != x || e.y != y, false, nil
	}
	from := w.elderPos(e)
	e.window = nil
	w.talkNPC(e, n)
	if win := e.window; win != nil && win.npc == n.id && win.seq == seqSavePoint {
		w.npcWindowReply(e.id, n.id, win.seq, BtnYes, "")
	}
	e.window = nil
	if e.char.Elder != id {
		return false, false, &scriptShortfall{Kind: shortfallGate, Reason: assistReasonAction, Detail: n.name + "没有登记记录点"}
	}
	r.recordPoint = residentRecordPoint{Village: village, MovedAt: w.now()}
	r.circuit = w.residentRecordPointCircuit(village)
	r.path = nil
	to := w.elderPos(e)
	w.recordAIProfile(e.aiActor, "切换记录点", fmt.Sprintf("%s · 在%s登记，记录点从地图 %d 改到地图 %d（%d,%d）",
		reason, n.name, from.Floor, to.Floor, to.X, to.Y))
	w.saveAIActor(e)
	return true, true, nil
}
