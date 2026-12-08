package world

import (
	"strings"
	"time"

	"sa/server/internal/data"
)

type residentSupportGate struct {
	members     [3]*entity // The leader crosses first and waits on the far side.
	gate        *entity
	destination int
	title       string
	next        int
	until       time.Time
}

// Only the resident-led party formed for this training trip shares the route.
// Ordinary parties and any party a human joins retain their existing behavior.
func residentSupportTrainingMembers(leader *entity) ([3]*entity, bool) {
	if leader.aiActor == nil || leader.aiActor.resident == nil {
		return [3]*entity{}, false
	}
	r := leader.aiActor.resident
	members := [3]*entity{leader, r.supportPeers[0], r.supportPeers[1]}
	if !residentOwnTeam(leader) || members[1] == nil || members[2] == nil {
		return members, false
	}
	for i, member := range members {
		if leader.party.slots[i] != member || member.floor != leader.floor {
			return members, false
		}
	}
	for _, member := range leader.party.slots[len(members):] {
		if member != nil {
			return members, false
		}
	}
	return members, true
}

func residentSupportTrainingPeer(leader *entity) *entity {
	if leader.aiActor == nil || leader.aiActor.resident == nil || !residentOwnTeam(leader) {
		return nil
	}
	r := leader.aiActor.resident
	peer := r.supportPeers[0]
	if peer == nil || r.supportPeers[1] != nil || leader.party.slots[1] != peer || peer.floor != leader.floor {
		return nil
	}
	for _, extra := range leader.party.slots[2:] {
		if extra != nil {
			return nil
		}
	}
	return peer
}

func (w *World) recoverResidentTrainingTeam(leader *entity) bool {
	members, ok := residentSupportTrainingMembers(leader)
	if !ok {
		return false
	}
	for _, member := range members[1:] {
		hp, _ := w.maxHPMP(member)
		before := member.char.HP
		if member.busy() || before <= 0 || before*4 >= hp*3 {
			continue
		}
		if !w.residentFieldSpirit(member, hp, true) {
			slot := w.residentRecoverySlot(member, true, false)
			if slot < 0 {
				continue
			}
			w.useRecoveryField(member, member, slot, w.itemDef(member.inv[slot]), nil)
		}
		if member.char.HP == before {
			continue
		}
		leader.aiActor.goal = "队员就地补给后重新核对练级路线"
		w.recordAIProfile(leader.aiActor, "队伍补给", leader.aiActor.goal)
		w.saveAIActor(member)
		return true
	}
	return false
}

func (w *World) residentNativeSupplyBuyer(leader *entity, item int) *entity {
	if members, ok := residentSupportTrainingMembers(leader); ok {
		for _, member := range members {
			if !w.hasItem(member, item) {
				return member
			}
		}
		return nil
	}
	if !w.hasItem(leader, item) {
		return leader
	}
	return nil
}

func (w *World) startResidentSupportGate(e, gate *entity, members [3]*entity, destination int, title string) bool {
	if noPartyFloor(destination) {
		return w.failResidentNativeRoute(e, title, "尚未找到全员可单独通行并重新集合的方案")
	}
	arg := gate.npc.Arg
	free, _ := data.ArgField(arg, "FREE")
	pay, offersPayment := data.ArgField(arg, "PayMsg")
	for _, member := range members {
		if member.busy() || chebyshev(member, gate) > ViewRadius {
			return w.failResidentNativeRoute(e, title, "队员未到齐，先在守卫附近集合")
		}
		if w.passCheck(member, free) || strings.Contains(free, "ALLFREE") {
			continue
		}
		_, price, payable := warpmanPayQuote(member, arg, pay)
		if !offersPayment || !payable || price < 0 || price > w.residentDiscretionaryGold(member) {
			return w.failResidentNativeRoute(e, title, "有队员未满足原生通行条件或付费后不足以补给")
		}
	}
	trip := &residentSupportGate{members: members, gate: gate, destination: destination, title: title, until: w.now().Add(90 * time.Second)}
	w.leaveParty(e, true)
	for _, member := range members[1:] {
		w.releaseCompanion(member.aiActor)
	}
	for _, member := range members {
		member.aiActor.resident.supportGate = trip
	}
	w.recordAIProfile(e.aiActor, "组队", "守卫要求单人通过，逐个出示通行证后再集合")
	return w.stepResidentSupportGate(e)
}

func (w *World) stepResidentSupportGate(e *entity) bool {
	r := e.aiActor.resident
	trip := r.supportGate
	if trip == nil {
		return false
	}
	if leader := trip.members[0]; leader != e {
		if w.now().Before(trip.until) && w.players[leader.id] == leader {
			return true
		}
		r.supportGate = nil
		return false
	}
	clearTrip := func() {
		for _, member := range trip.members {
			if member.aiActor.resident.supportGate == trip {
				member.aiActor.resident.supportGate = nil
			}
		}
	}
	fail := func(reason string) bool {
		clearTrip()
		r.supportPeers, r.supportRoute = [2]*entity{}, ""
		if r.returning {
			return true
		}
		return w.failResidentNativeRoute(e, trip.title, reason)
	}
	if !w.now().Before(trip.until) || trip.gate.hidden() || w.floors[trip.gate.floor][trip.gate.id] != trip.gate {
		return fail("守卫关卡的集合已超时或入口不可用")
	}
	for _, member := range trip.members {
		if w.players[member.id] != member || member.party != nil || member.aiActor.resident.supportGate != trip ||
			member.aiActor.resident.returning {
			return fail("队员状态变更，暂时无法在守卫另一侧集合")
		}
		if member.busy() {
			return true
		}
	}

	member := trip.members[trip.next]
	member.aiActor.goal = "单独向守卫出示通行证"
	if chebyshev(member, trip.gate) > 1 {
		goal := aiWaypoint{x: trip.gate.x, y: trip.gate.y, radius: 1}
		if member.floor != trip.gate.floor || len(w.searchAIResidentPath(member, member.x, member.y, goal, ViewRadius+4)) == 0 {
			return fail("队员无法沿原生道路走到守卫身边")
		}
		w.walkAIResident(member, goal)
		return true
	}
	floor, x, y := member.floor, member.x, member.y
	w.useResidentNativeRouteGate(member, trip.gate, trip.destination, trip.title)
	if member.floor != trip.destination || member.floor == floor && member.x == x && member.y == y {
		return fail("有队员未能按原生规则单独通过守卫")
	}
	trip.next++
	if trip.next != len(trip.members) {
		return true
	}
	for _, member := range trip.members[1:] {
		if chebyshev(e, member) > 1 {
			return fail("守卫把队员送到了不同位置，无法直接重新组队")
		}
	}
	clearTrip()
	for _, member := range trip.members[1:] {
		w.attachCompanion(e, member.aiActor)
	}
	now := w.now()
	r.residentTeamUntil, r.residentTeamTravelUntil = now.Add(5*time.Minute), now.Add(30*time.Minute)
	w.recordAIProfile(e.aiActor, "组队", "全员单独通过守卫，已在关卡另一侧重新组队")
	w.saveAIActor(e)
	return true
}
