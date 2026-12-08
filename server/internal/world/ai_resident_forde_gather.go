package world

import "time"

type residentFordeGather struct {
	leader, peer *entity
	until        time.Time
}

func (w *World) stepResidentFordeGather(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	gather := r.fordeGather
	if gather == nil {
		if e.floor != 5000 || e.party != nil || now.Before(r.nextSocial) || now.Before(r.training.nextFordePractice) ||
			!w.residentFordePracticeReady(e, nil) || w.residentTrainingSupportNeed(e) == nil {
			return false
		}
		switch r.intent.Goal {
		case "", "train", "explore", "team":
		default:
			return false
		}
		// Preserve an already approved solo route. A rendezvous is recovery
		// for an otherwise stalled configuration.
		if _, ok := w.residentNativeTrainingDestination(e); ok {
			return false
		}
		peer := w.residentSocialPeer(e)
		if peer == nil {
			return false
		}
		gather = &residentFordeGather{leader: e, peer: peer, until: now.Add(75 * time.Second)}
		r.fordeGather, peer.aiActor.resident.fordeGather = gather, gather
	}
	leader, peer := gather.leader, gather.peer
	leaderState, peerState := leader.aiActor.resident, peer.aiActor.resident
	clear := func() {
		if leaderState.fordeGather == gather {
			leaderState.fordeGather = nil
		}
		if peerState.fordeGather == gather {
			peerState.fordeGather = nil
		}
	}
	if !now.Before(gather.until) || w.players[leader.id] != leader || w.players[peer.id] != peer ||
		leader.floor != 5000 || peer.floor != 5000 || !w.residentFordePracticeReady(leader, nil) ||
		!residentSupportPeerAvailable(leader, peer) {
		clear()
		leaderState.nextSocial = now.Add(45 * time.Second)
		return false
	}
	if e == peer {
		e.aiActor.goal = "在福尔德村等短练队友"
		return true
	}
	e.aiActor.goal = "前往福尔德短练队友身边"
	if !w.residentSocialStep(leader) {
		clear()
		leaderState.nextSocial = now.Add(45 * time.Second)
		return false
	}
	if leader.party != nil {
		clear()
	}
	return true
}
