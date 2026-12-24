package world

import (
	"fmt"
	"slices"
	"time"

	"sa/server/internal/activities"
)

type residentSupportAssembly struct {
	peers  [2]*entity
	floor  int
	joined int
	until  time.Time
}

func (w *World) startResidentSupportAssembly(e, departure *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if now.Before(r.nextSocial) {
		return false
	}
	peers, ok := w.planResidentSupportAssembly(e, departure)
	if !ok {
		return false
	}
	r.supportAssembly = &residentSupportAssembly{peers: peers, floor: e.floor, until: now.Add(75 * time.Second)}
	r.nextSocial = now.Add(8 * time.Minute)
	return w.stepResidentSupportAssembly(e)
}

// planResidentSupportAssembly finds two available peers in view whose support
// covers the departure's training need, without committing to them.
func (w *World) planResidentSupportAssembly(e, departure *entity) (peers [2]*entity, ok bool) {
	r := e.aiActor.resident
	if noPartyFloor(e.floor) || (e.floor != r.circuit.villageFloor && e.floor != fishingOutskirts) {
		return peers, false
	}
	need := w.residentTrainingSupportNeed(departure)
	if need == nil {
		return peers, false
	}
	type candidate struct {
		peer             *entity
		attack, distance int
	}
	var candidates []candidate
	for _, peer := range w.floors[e.floor] {
		if !residentSupportPeerAvailable(e, peer) {
			continue
		}
		distance := chebyshev(e, peer)
		if distance > ViewRadius {
			continue
		}
		attack := w.residentTrainingSupportAttack(peer, *need)
		if attack <= 0 {
			continue
		}
		goal := aiWaypoint{x: peer.x, y: peer.y, radius: 1}
		if distance > 1 && len(w.searchAIResidentPath(e, e.x, e.y, goal, ViewRadius+4)) == 0 {
			continue
		}
		candidates = append(candidates, candidate{peer, attack, distance})
	}
	slices.SortFunc(candidates, func(a, b candidate) int {
		if a.attack != b.attack {
			return b.attack - a.attack
		}
		if a.distance != b.distance {
			return a.distance - b.distance
		}
		return a.peer.id - b.peer.id
	})
	if len(candidates) < 2 || candidates[0].attack >= need.requiredSupport() {
		return peers, false
	}
	for i, a := range candidates {
		for _, b := range candidates[i+1:] {
			if a.attack+b.attack < need.requiredSupport() {
				break
			}
			peers = [2]*entity{a.peer, b.peer}
			if _, ok := w.residentSupportAssemblyRoute(departure, peers); !ok {
				continue
			}
			if b.distance < a.distance {
				peers[0], peers[1] = peers[1], peers[0]
			}
			return peers, true
		}
	}
	return [2]*entity{}, false
}

func residentSupportPeerAvailable(leader, peer *entity) bool {
	if peer == leader || peer.aiActor == nil || peer.aiActor.resident == nil || peer.aiActor.owner != nil || peer.aiActor.sparring ||
		peer.aiActor.angelHandoff || peer.aiActor.angelJourney ||
		peer.floor != leader.floor || peer.hidden() || peer.busy() || peer.party != nil ||
		peer.fs&fsTell == 0 || residentHasFreight(peer) {
		return false
	}
	r := peer.aiActor.resident
	if r.returning || r.script != nil || r.supportAssembly != nil || r.supportGate != nil ||
		r.fordeGather != nil && r.fordeGather.leader != leader {
		return false
	}
	switch r.intent.Goal {
	case "quest", "market", "forage":
		return false
	case "train":
		return r.disposition.Sociability >= 2 || r.familiarity(leader.aiActor.key) != 0
	}
	return true
}

// Ask the ordinary route checks whether the proposed team could train from
// its departure point. The copies never move or join any live entity.
func (w *World) residentSupportAssemblyRoute(departure *entity, peers [2]*entity) (string, bool) {
	leader, profile, resident := *departure, *departure.aiActor, *departure.aiActor.resident
	leader.aiActor, profile.resident = &profile, &resident
	resident.residentTeamUntil = w.now().Add(time.Minute)
	team := &party{}
	leader.party, team.slots[0] = team, &leader
	for i, peer := range peers {
		member, memberProfile := *peer, *peer.aiActor
		member.aiActor, memberProfile.owner = &memberProfile, &leader
		member.party, member.floor, member.x, member.y = team, leader.floor, leader.x, leader.y
		team.slots[i+1] = &member
	}
	if destination, ok := w.residentNativeTrainingDestination(&leader); ok {
		for _, member := range team.slots[:3] {
			missing := 0
			for _, step := range destination.script.Steps {
				if step.Action == activities.RouteBuy && !w.hasItem(member, step.Item) {
					missing++
				}
			}
			if missing > 0 && (w.freeBagSlots(member) < missing ||
				w.residentDiscretionaryGold(member) < destination.script.TravelBudget) {
				return "", false
			}
		}
		return destination.script.ID, true
	}
	if route := w.residentWalkingTrainingRoute(&leader, false, false); route != nil {
		return "", true
	}
	_, nearby := w.residentNearbyTrainingAnchor(&leader)
	return "", nearby
}

func (w *World) stepResidentSupportAssembly(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	assembly := r.supportAssembly
	if assembly == nil {
		return false
	}
	partial := assembly.joined == 1 && e.isLeader() && e.party.slots[1] == assembly.peers[0]
	if partial {
		for _, member := range e.party.slots[2:] {
			if member != nil {
				partial = false
				break
			}
		}
	}
	cancel := func() bool {
		r.supportAssembly = nil
		if partial {
			w.leaveParty(e, true)
			r.residentTeamUntil, r.residentTeamTravelUntil = time.Time{}, time.Time{}
		}
		return false
	}
	if r.returning || r.script != nil || e.floor != assembly.floor || !now.Before(assembly.until) ||
		assembly.joined > 0 && !partial || assembly.joined == 0 && e.party != nil {
		return cancel()
	}
	for _, peer := range assembly.peers[assembly.joined:] {
		if w.players[peer.id] != peer || !residentSupportPeerAvailable(e, peer) {
			return cancel()
		}
	}
	peer := assembly.peers[assembly.joined]
	e.aiActor.goal = "正在集合，准备三人练级"
	if chebyshev(e, peer) > 1 {
		goal := aiWaypoint{x: peer.x, y: peer.y, radius: 1}
		if (r.destination != goal || len(r.path) == 0) && len(w.searchAIResidentPath(e, e.x, e.y, goal, ViewRadius*2)) == 0 {
			return cancel()
		}
		w.walkAIResident(e, goal)
		return true
	}
	routeID := ""
	if partial {
		probe := *e
		if e.floor == r.circuit.villageFloor {
			exit := r.circuit.leaveVillage[r.doorOffset]
			landing, ok := w.game.WarpAt(e.floor, exit.x, exit.y)
			if !ok || landing.ToFloor != fishingOutskirts {
				return cancel()
			}
			probe.floor, probe.x, probe.y = landing.ToFloor, landing.ToX, landing.ToY
		}
		var ok bool
		routeID, ok = w.residentSupportAssemblyRoute(&probe, assembly.peers)
		if !ok {
			return cancel()
		}
	}
	w.residentTell(e, peer, "我们凑三个人，一起去练会儿？")
	w.residentTell(peer, e, "行，等都到齐再走。")
	w.attachCompanion(e, peer.aiActor)
	r.residentTeamUntil = now.Add(5 * time.Minute)
	r.residentTeamTravelUntil = now.Add(30 * time.Minute)
	assembly.joined++
	if assembly.joined == len(assembly.peers) {
		r.supportAssembly = nil
		r.supportPeers, r.supportRoute = assembly.peers, routeID
		r.supportTravelStep = samugirNamidaApproachIndex - 1
		r.supportPracticeArea = nil
		r.training.gateLayover = false
		w.recordAIProfile(e.aiActor, "组队", "两名队友已到齐，按合计战力前往练级")
		w.postResidentBBSEvent(e, residentBBSBoardTeam, residentBBSPartyEvent(ResidentBBSEventAssembly, e, assembly.peers[:]...))
		w.saveAIActor(e)
	}
	return true
}

func (w *World) recordResidentSupportPractice(e *entity, room *battleRoom, xp int) {
	r := e.aiActor.resident
	if !w.RecordAIHistory || xp <= 0 || r.supportPracticeArea == nil || room.practiceArea != r.supportPracticeArea ||
		len(room.members) != 3 || room.members[0] != e ||
		!slices.Contains(room.members, r.supportPeers[0]) || !slices.Contains(room.members, r.supportPeers[1]) {
		return
	}
	r.supportPracticeArea = nil
	w.recordAIProfile(e.aiActor, "组队练级结算", fmt.Sprintf("原班三人队在目标遇敌区获胜，队长获得 %d 点经验", xp))
}
