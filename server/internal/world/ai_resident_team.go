package world

import (
	"fmt"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

type residentBattleContribution struct {
	team                            bool
	rounds, attempts, hits, support int
	damage                          int
	peer                            string
	peerKey                         string
}

func (w *World) observeResidentTeamRound(room *battleRoom, events []battle.Event) {
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || (room.pvp && !room.familyWar) {
		return
	}
	for _, e := range room.members {
		if e.aiActor == nil || e.aiActor.resident == nil {
			continue
		}
		ft := e.fight
		c := &ft.contribution
		side := ft.slot / battle.SideOffset
		for _, ally := range room.members {
			if ally != e && ally.fight.slot/battle.SideOffset == side {
				c.team = true
				if c.peer == "" {
					c.peer = ally.name
					if ally.aiActor != nil {
						c.peerKey = ally.aiActor.key
					}
				}
			}
		}
		for _, event := range events {
			actor := room.member(event.Actor)
			target := room.member(event.Target)
			if actor == e && event.Target >= 0 {
				switch {
				case event.Target/battle.SideOffset != side && event.Result != battle.MagicHeal &&
					event.Result != battle.MagicRevive && (event.Damage > 0 || event.MPDamage > 0 || event.PetDamage > 0):
					c.hits++
					c.damage += max(0, event.Damage) + max(0, event.PetDamage)
				case target != nil && target != e && event.Target/battle.SideOffset == side &&
					((event.Result == battle.MagicHeal && (event.Damage > 0 || event.PetDamage > 0)) ||
						event.Result == battle.MagicRevive || event.Result == battle.MagicCure ||
						(event.Kind == battle.StatChange && event.StatVal > 0)):
					c.support++
				}
			}
			if (event.Guardian >= 0 && room.member(event.Guardian) == e && target != nil && target != e) ||
				(event.Guarded && target == e && event.Actor >= 0 && event.Actor/battle.SideOffset != side) {
				c.support++
			}
		}
	}
}

func (c residentBattleContribution) points(win, challenge, familyWar bool) int {
	if !c.team && !familyWar {
		return 0
	}
	if c.hits+c.support == 0 {
		if c.rounds >= 3 && c.attempts == 0 {
			return -2
		}
		return 0
	}
	switch {
	case familyWar:
		return 6
	case challenge && win:
		return 5
	case win:
		return 2
	case c.support > 0:
		return 1
	}
	return 0
}

func (w *World) settleResidentTeam(e *entity, ft *fight, win bool) {
	r := e.aiActor.resident
	now := w.now()
	points := ft.contribution.points(win, ft.room.npc != nil, ft.room.familyWar)
	if win && points > 0 && e.party != nil {
		// v2 (#552): a team win is +2 with residents, +3 with a human.
		team, peer := 2.0, ft.contribution.peerKey
		for _, member := range e.party.slots {
			if member != nil && member != e && member.aiActor == nil {
				team, peer = 3, residentHumanPeer(member)
				break
			}
		}
		w.scoreResident(e, residentScoreEvent{Kind: scoreTeam, Points: team, Peer: peer})
	}
	if points == 0 || now.Before(r.nextBattleReward) {
		return
	}
	r.nextBattleReward = now.Add(45 * time.Second)
	if points > 0 {
		r.rememberContact(ft.contribution.peerKey, "battle", now)
	}
	points = w.settleResidentAid(e, residentActionReceipt("参战", e.id, now), points)
	if points == 0 {
		return
	}
	text := fmt.Sprintf("本场有效攻击 %d，支援 %d · 互助 %+d 分", ft.contribution.hits, ft.contribution.support, points)
	if ft.room.familyWar {
		text = "家族战 · " + text
	}
	if w.RecordAIHistory {
		e.aiActor.history = appendAIMilestone(e.aiActor.history, aiActorMilestone{
			At: now.Unix(), Kind: "互助", Text: text, Peer: ft.contribution.peer, Points: points,
		})
	}
	w.sysMsg(e, "互助："+text, colorWhite)
}

func (w *World) noteResidentHelpCall(e *entity, message string) {
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || e.aiActor != nil {
		return
	}
	if e.fight == nil {
		if residentTrainingInvitation(message) {
			e.aiTeamCallUntil = w.now().Add(25 * time.Second)
		}
		return
	}
	if e.fight.room.pvp || !e.fight.room.help {
		return
	}
	if strings.Contains(message, "求救") || strings.Contains(message, "求援") || strings.Contains(message, "帮打") || strings.Contains(message, "来帮忙") {
		e.aiHelpCallUntil = w.now().Add(20 * time.Second)
	}
}

func residentTrainingInvitation(message string) bool {
	return strings.Contains(message, "求组") || strings.Contains(message, "一起练级") ||
		strings.Contains(message, "求带练") || strings.Contains(message, "组队吗") ||
		strings.Contains(message, "邀请你组队") || strings.Contains(message, "组队练级")
}

func (w *World) canRecruitResident(leader, e *entity) bool {
	r := e.aiActor.resident
	if r == nil || leader.kind != "player" || leader.floor != e.floor || leader.busy() ||
		leader.hidden() || leader.isFollower() || leader.fs&fsParty == 0 ||
		(leader.party != nil && leader.party.free() < 0) || noPartyFloor(e.floor) ||
		e.party != nil || e.busy() || e.hidden() || e.aiActor.owner != nil ||
		r.returning || r.script != nil || residentHasFreight(e) ||
		!w.sparringBindable(e.aiActor, leader) {
		return false
	}
	hp, _ := w.maxHPMP(e)
	return e.char.HP < 0 || e.char.HP*2 >= hp
}

func (w *World) recruitResident(leader, resident *entity) {
	w.attachCompanion(leader, resident.aiActor)
	w.recordAIProfile(resident.aiActor, "组队", "响应玩家邀请，加入练级队")
	w.saveAIActor(resident)
}

func (w *World) answerResidentTeamCall(e *entity) bool {
	var peer *entity
	for _, candidate := range w.floors[e.floor] {
		if candidate.aiActor != nil || !w.now().Before(candidate.aiTeamCallUntil) ||
			chebyshev(e, candidate) > 4 || !w.canRecruitResident(candidate, e) {
			continue
		}
		if peer == nil || chebyshev(e, candidate) < chebyshev(e, peer) ||
			(chebyshev(e, candidate) == chebyshev(e, peer) && candidate.id < peer.id) {
			peer = candidate
		}
	}
	if peer == nil {
		return false
	}
	if chebyshev(e, peer) <= 1 {
		w.recruitResident(peer, e)
		if peer.party != nil && peer.party.free() < 0 {
			peer.aiTeamCallUntil = time.Time{}
		}
		return true
	}
	goal := aiWaypoint{x: peer.x, y: peer.y, radius: 1}
	if len(w.searchAIResidentPath(e, e.x, e.y, goal, 5)) == 0 {
		return false
	}
	e.aiActor.goal = "help"
	w.walkAIResident(e, goal)
	return true
}

func (w *World) answerResidentHelpCall(e *entity) bool {
	if e.aiActor.resident.returning || w.noHelpFloor(e.floor) || w.watchOnlyFloor(e.floor) || e.party != nil {
		return false
	}
	hp, _ := w.maxHPMP(e)
	if e.char.HP >= 0 && e.char.HP*2 < hp {
		return false
	}
	var peer *entity
	for _, other := range w.floors[e.floor] {
		if other.fight == nil || other.fight.room.pvp || !other.fight.room.help || other.hidden() ||
			len(other.fight.room.members) >= partyMax ||
			!w.now().Before(other.aiHelpCallUntil) || chebyshev(e, other) > 4 {
			continue
		}
		if peer == nil || chebyshev(e, other) < chebyshev(e, peer) ||
			(chebyshev(e, other) == chebyshev(e, peer) && other.id < peer.id) {
			peer = other
		}
	}
	if peer == nil {
		return false
	}
	if chebyshev(e, peer) <= 1 {
		return w.joinResidentRescue(e, peer)
	}
	goal := aiWaypoint{x: peer.x, y: peer.y, radius: 1}
	if len(w.searchAIResidentPath(e, e.x, e.y, goal, 5)) == 0 {
		return false
	}
	e.aiActor.goal = "help"
	w.walkAIResident(e, goal)
	return true
}

func (w *World) joinResidentRescue(e, peer *entity) bool {
	if !rescueTarget(peer) || e.busy() ||
		e.party != nil || w.noHelpFloor(e.floor) || w.watchOnlyFloor(e.floor) || chebyshev(e, peer) > 1 {
		return false
	}
	w.face(e, peer)
	if !w.rescueEntry(e, peer) {
		return false
	}
	e.aiActor.goal = "help"
	w.recordAIProfile(e.aiActor, "战斗求援", fmt.Sprintf("响应%s的求救并通过原生参战加入", peer.name))
	return true
}

const residentBrudeMeetingRadius = 8

func (w *World) waitForResidentBrudeHelp(e, npc *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if r.brudeWaitUntil.IsZero() {
		helpers := w.residentBrudeHelpers(e, npc, residentBrudeMeetingRadius)
		if len(helpers) == 0 {
			return false
		}
		r.brudeWaitUntil = now.Add(20 * time.Second)
		for _, helper := range helpers {
			rh := helper.aiActor.resident
			rh.brudeHelpTarget = e.id
			rh.brudeHelpUntil = r.brudeWaitUntil
			w.residentTell(e, helper, "能到我身边帮打布鲁德吗？我开求救再参战。")
		}
		w.postResidentBBSEvent(e, residentBBSBoardHelp, &ResidentBBSEvent{Kind: ResidentBBSEventBossHelp, Floor: e.floor,
			X: e.x, Y: e.y, Target: strings.TrimSpace(npc.name), Until: r.brudeWaitUntil.Unix()})
	}
	if !now.Before(r.brudeWaitUntil) {
		return false
	}
	e.aiActor.goal = "在布鲁德门口等援手"
	e.aiActor.nextStep = now.Add(time.Second)
	return true
}

func (w *World) stepResidentBrudeRendezvous(e *entity) bool {
	r, now := e.aiActor.resident, w.now()
	if r.brudeHelpTarget == 0 {
		return false
	}
	caller := w.players[r.brudeHelpTarget]
	if caller == nil || caller.aiActor == nil || caller.aiActor.resident == nil ||
		!now.Before(r.brudeHelpUntil) || caller.floor != e.floor ||
		caller.aiActor.resident.brudeWaitUntil != r.brudeHelpUntil ||
		!w.residentBrudeHelpEligible(e, r.brudeHelpTarget) {
		r.brudeHelpTarget, r.brudeHelpUntil = 0, time.Time{}
		return false
	}
	goal := aiWaypoint{x: caller.x, y: caller.y, radius: 1}
	e.aiActor.goal = "去帮" + caller.name + "打布鲁德"
	if !goal.reached(e.x, e.y) {
		w.walkAIResident(e, goal)
	} else {
		e.aiActor.nextStep = now.Add(time.Second)
	}
	return true
}

// Account for already committed single-target recovery using the low end of
// the native roll. A live mount shares recovery in proportion to missing HP.
func residentBattleHealthAfterAid(room *battleRoom, target *battle.Fighter) (hp, mountHP, missing int) {
	hp = target.HP
	ownMissing, mountMissing := target.MaxHP-hp, 0
	if mount := target.Ride; mount != nil && !mount.Fell && mount.HP > 0 {
		mountHP = mount.HP
		mountMissing = mount.MaxHP - mountHP
	}
	missing = ownMissing + mountMissing
	for _, member := range room.members {
		ft := member.fight
		if ft == nil || ft.rescuePending || ft.cmd == nil {
			continue
		}
		caster := ft.b.F[ft.slot]
		if !caster.Alive() {
			continue
		}
		switch caster.Status() {
		case battle.StParalysis, battle.StSleep, battle.StStone, battle.StBarrier, battle.StConfusion:
			continue
		}
		cmd := ft.cmd
		to, amount := cmd.Target, 0
		switch {
		case cmd.Kind == battle.UseItem && cmd.ItemFunc == "ITEM_useRecovery" && strings.Contains(cmd.ItemArg, "体"):
			amount = argNum(cmd.ItemArg, "体", 1)
		case cmd.Kind == battle.Magic && caster.Status() != battle.StNocast && recoverySpirit(cmd.Magic):
			amount = argNum(" "+cmd.Magic.Option, " ", 0)
			if cmd.Magic.Target == data.MagicTargetMyself {
				to = ft.slot
			}
		}
		if to != target.Slot || amount == 0 {
			continue
		}
		if cmd.Kind == battle.UseItem && amount == -1 {
			ownMissing, mountMissing, missing = 0, 0, 0
			break
		}
		heal := min(missing, max(0, amount*9/10))
		own := heal * ownMissing / max(1, missing)
		ownMissing -= own
		mountMissing = max(0, mountMissing-(heal-own))
		missing = ownMissing + mountMissing
	}
	if mountHP > 0 {
		mountHP = target.Ride.MaxHP - mountMissing
	}
	return target.MaxHP - ownMissing, mountHP, missing
}

func (w *World) residentBattleAssist(e, preferred *entity) *battle.Command {
	ft := e.fight
	if w.aiActors == nil || !w.aiActors.adaptiveTraining || len(ft.room.members) < 2 {
		return nil
	}
	var target *battle.Fighter
	var targetHP, deficit int
	for _, member := range ft.room.members {
		other := member.fight.slot
		ally := ft.b.F[other]
		if member == e || member.fight.rescuePending || other/battle.SideOffset != ft.slot/battle.SideOffset ||
			!ally.Alive() {
			continue
		}
		hp, _, missing := residentBattleHealthAfterAid(ft.room, ally)
		if member == preferred && hp*4 < ally.MaxHP*3 {
			target, deficit = ally, missing
			break
		}
		if hp*2 < ally.MaxHP && (target == nil || hp*target.MaxHP < targetHP*ally.MaxHP) {
			target, targetHP, deficit = ally, hp, missing
		}
	}
	if target == nil {
		return nil
	}
	slot := w.residentRecoverySlotFor(e, true, true, deficit)
	if slot < 0 {
		return nil
	}
	def := w.itemDef(e.inv[slot])
	if !itemTargetValid(def, target.Slot, ft.slot) {
		return nil
	}
	return &battle.Command{Kind: battle.UseItem, Target: target.Slot, ItemSlot: slot,
		ItemFunc: def.UseFunc, ItemArg: def.Argument, ItemName: def.Name}
}
