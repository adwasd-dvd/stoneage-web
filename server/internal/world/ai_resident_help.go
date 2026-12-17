package world

import (
	"fmt"
	"time"

	"sa/server/internal/data"
)

const residentHelpCooldown = 5 * time.Minute

func (w *World) residentAidOffer(e *entity) (peer *entity, peerMax, slot, points int) {
	r := e.aiActor.resident
	now := w.now()
	if r.returning || e.party != nil || now.Before(r.nextHelpGive) || now.Before(r.nextHelpCheck) || noPartyFloor(e.floor) {
		return nil, 0, -1, 0
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*10 < hp*7 {
		return nil, 0, -1, 0
	}
	var recovery [data.ItemSlots]int
	stock := 0
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		item := e.inv[i]
		// Reserved pieces must not count toward the donor's spare stock.
		if item == nil || item.QuestReward || item.Merged {
			continue
		}
		if d := w.itemDef(item); residentMeat(d) {
			stock += item.count()
			recovery[i] = argNum(d.Argument, "体", 1)
		}
	}
	if stock < 2 {
		return nil, 0, -1, 0
	}
	for _, candidate := range w.floors[e.floor] {
		if candidate == e || candidate.aiActor == nil || candidate.aiActor.resident == nil || candidate.party != nil ||
			now.Before(candidate.aiActor.resident.nextHelpReceive) || candidate.aiActor.owner != nil ||
			candidate.busy() || candidate.hidden() || chebyshev(e, candidate) > 4 || candidate.char.HP <= 0 {
			continue
		}
		candidateMax, _ := w.maxHPMP(candidate)
		if candidate.char.HP*2 >= candidateMax {
			continue
		}
		if stock == 2 && (candidate.char.HP*4 >= candidateMax || (e.char.HP >= 0 && e.char.HP*20 < hp*17)) {
			continue
		}
		if peer == nil || candidate.char.HP*peerMax < peer.char.HP*candidateMax ||
			(candidate.char.HP*peerMax == peer.char.HP*candidateMax && candidate.id < peer.id) {
			peer, peerMax = candidate, candidateMax
		}
	}
	if peer == nil {
		return nil, 0, -1, 0
	}
	// Choose after locating the patient. Prefer useful healing, then
	// the smallest ration that covers the deficit. Keep slot order on ties.
	missing, expected := peerMax-peer.char.HP, 0
	slot = -1
	for i, amount := range recovery {
		if amount <= 0 {
			continue
		}
		useful := min(missing, amount)
		if slot < 0 || useful > expected || useful == expected && amount < recovery[slot] {
			slot, expected = i, useful
		}
	}
	if slot < 0 {
		return nil, 0, -1, 0
	}
	return peer, peerMax, slot, residentAidPoints(expected, peerMax)
}

// Share a spare ration through the ordinary party and item-use rules.
func (w *World) helpNearbyResident(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if now.Before(r.nextHelpCheck) {
		return false
	}
	peer, peerMax, slot, forecast := w.residentAidOffer(e)
	r.nextHelpCheck = now.Add(15 * time.Second)
	if peer == nil || forecast == 0 {
		r.helpApproachUntil = time.Time{}
		return false
	}
	def := w.itemDef(e.inv[slot])
	if chebyshev(e, peer) > 1 {
		if r.helpApproachUntil.IsZero() {
			r.helpApproachUntil = now.Add(8 * time.Second)
		}
		goal := aiWaypoint{x: peer.x, y: peer.y, radius: 1}
		if now.Before(r.helpApproachUntil) && len(w.searchAIResidentPath(e, e.x, e.y, goal, 5)) > 0 {
			r.nextHelpCheck = now
			e.aiActor.goal = "help"
			wait := now.Add(2200 * time.Millisecond)
			if peer.aiActor.nextStep.Before(wait) {
				peer.aiActor.nextStep = wait
			}
			w.walkAIResident(e, goal)
			return true
		}
		r.helpApproachUntil = time.Time{}
		return false
	}
	r.helpApproachUntil = time.Time{}
	if w.partyCandidate(e, peer) != peer {
		return false
	}
	w.joinPartyMain(e, peer)
	before := peer.char.HP
	w.useRecoveryField(e, peer, slot, def, nil)
	w.leaveParty(e, false)
	actual := peer.char.HP
	if actual < 0 {
		actual = peerMax
	}
	points := residentAidPoints(actual-before, peerMax)
	if points > 0 {
		r.rememberContact(peer.aiActor.key, "help", now)
		peer.aiActor.resident.rememberContact(e.aiActor.key, "help", now)
		points = w.settleResidentAid(e, residentActionReceipt("补给", peer.id, now), points)
		w.scoreResident(e, residentScoreEvent{Kind: scoreHelp, Points: 2, Peer: peer.aiActor.key})
		r.nextHelpGive = now.Add(residentHelpCooldown)
		peer.aiActor.resident.nextHelpReceive = now.Add(residentHelpCooldown)
		text := fmt.Sprintf("用%s为%s实际回复 %d 耐久，互助 +%d 分", def.Name, peer.name, actual-before, points)
		if w.RecordAIHistory {
			e.aiActor.history = appendAIMilestone(e.aiActor.history, aiActorMilestone{
				At: now.Unix(), Kind: "互助", Text: text, Peer: peer.name, Points: points})
			w.recordAIProfile(peer.aiActor, "互助", fmt.Sprintf("收到%s的补给，回复 %d 耐久", e.name, actual-before))
		}
		w.sysMsg(e, "互助："+text, colorWhite)
		w.saveAIActor(e)
		w.saveAIActor(peer)
	}
	return true
}

func residentAidPoints(recovered, maxHP int) int {
	if recovered <= 0 || maxHP <= 0 || recovered*10 < maxHP {
		return 0
	}
	return min(6, 2+recovered*8/maxHP)
}
