package world

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/proto"
)

const partyLeaderSeq = 2352

// FreeSaMenu(30) lists occupied seats in order, not raw party slots.
func (w *World) PartyLeader(id int) {
	w.Do(func() {
		e := w.players[id]
		if e == nil || e.party == nil {
			return
		}
		p := e.party
		if p.delegator == e {
			if w.leadChangeReady(p) {
				w.rotateLeader(p, e, false)
			} else {
				w.sysMsg(e, "请等全队结束战斗、交易或自动行动后再收回队长。", colorYellow)
			}
			return
		}
		if !e.isLeader() {
			w.sysMsg(e, "该功能需要队长权限。", colorYellow)
			return
		}
		if !w.leadChangeReady(p) {
			w.sysMsg(e, "请在允许组队的地图集合，结束战斗、交易和自动行动后再交接。", colorYellow)
			return
		}
		var text strings.Builder
		text.WriteString("1\n请选择新队长（接任后原地遇敌）\n")
		var ids []int
		for _, m := range p.slots[1:] {
			if m != nil {
				ids = append(ids, m.id)
				fmt.Fprintln(&text, strings.Join(strings.Fields(m.name), " "))
			}
		}
		if len(ids) == 0 {
			return
		}
		p.leadOffer = w.nextWindowSeq()
		e.window = &npcWindow{seq: partyLeaderSeq, wireSeq: p.leadOffer, kind: "select", buttons: BtnCancel, ids: ids}
		e.client.Send(&proto.NpcWindow{Kind: "select", Buttons: BtnCancel, Seq: p.leadOffer, Text: text.String()})
	})
}

func (w *World) leadChangeReady(p *party) bool {
	l := p.leader()
	if l == nil || noPartyFloor(l.floor) || w.battleScreenOpen(l) {
		return false
	}
	for _, m := range p.slots {
		if m == nil {
			continue
		}
		_, walking := w.assistWalks[m]
		if m.kind != "player" || w.players[m.id] != m || m.party != p || m.floor != l.floor || m.busy() || walking || m.inTransmigration || m.assistTask != nil && m.assistTask.state == "running" {
			return false
		}
	}
	return true
}

func (w *World) answerPartyLeader(e *entity, win *npcWindow, button int, arg string) {
	if button != 0 || !e.isLeader() {
		return
	}
	p := e.party
	index, err := strconv.Atoi(arg)
	if err != nil || index < 1 || index > len(win.ids) || win.wireSeq == 0 || p.leadOffer != win.wireSeq || !w.leadChangeReady(p) {
		return
	}
	p.leadOffer = 0
	next := w.players[win.ids[index-1]]
	if next == nil || next.party != p || next == e || next.hasAngelEncounterProtection() {
		w.sysMsg(e, "这位队员目前无法接任。", colorYellow)
		return
	}
	if next.aiActor != nil && (next.aiActor.owner != e || !w.residentCanLeadHere(next)) {
		w.sysMsg(e, "请选择自己邀请的居民，在有野怪且队伍状态良好时交接。", colorYellow)
		return
	}
	w.rotateLeader(p, next, true)
}

// Rebuild the original Lua order atomically. Going through leaveParty
// would run unrelated transport and companion cleanup during the swap.
func (w *World) rotateLeader(p *party, next *entity, encounter bool) {
	old := p.leader()
	slots := [partyMax]*entity{next, old}
	i := 2
	for _, m := range p.slots[1:] {
		if m != nil && m != next {
			slots[i] = m
			i++
		}
	}
	p.slots = slots
	p.leadOffer = 0
	p.delegator = nil
	// A client with three or more members does not reset its entire
	// roster on an empty leader slot. Explicitly replace all five seats.
	for i, m := range slots {
		if m != nil {
			w.clearStayEncounter(m)
		}
		member := w.partyMember(p, i)
		for _, viewer := range slots {
			if viewer != nil {
				viewer.client.Send(member)
			}
		}
	}
	w.broadcastMark(old)
	w.broadcastMark(next)
	w.sysMsg(next, "队友【"+old.name+"】将队长交给了你。", colorYellow)
	w.sysMsg(old, "已将队长交给【"+next.name+"】。", colorYellow)
	if !encounter {
		return
	}
	if next.aiActor == nil {
		w.startStayEncounter(next)
		w.sysMsg(next, "已开启原地遇敌，移动或按 Esc 可停止。", colorYellow)
		return
	}
	p.delegator = old
	next.stayAt = w.now().Add(stayEncounterInterval)
	w.recordAIProfile(next.aiActor, "组队", "接任队长，在当前地点带队练级")
	w.sysMsg(old, "居民带队原地遇敌中，再点「换队长」可收回。", colorYellow)
}

// Use the same health threshold as resident recruitment. A resident
// leading a human party must still respect its own recent defeats.
func (w *World) residentCanLeadHere(e *entity) bool {
	r := e.aiActor.resident
	if r == nil || r.returning || r.script != nil || residentHasFreight(e) || w.game.Battle == nil {
		return false
	}
	a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if a == nil || w.residentDownBlocked(e, a.Index) {
		return false
	}
	for _, m := range e.party.slots {
		if m != nil && m.char.HP >= 0 {
			hp, _ := w.maxHPMP(m)
			if m.char.HP*2 < hp {
				return false
			}
		}
	}
	return true
}

func (w *World) tickResidentLeader(e *entity, now time.Time) {
	p := e.party
	if now.Before(e.stayAt) || w.battleScreenOpen(e) {
		return
	}
	e.stayAt = now.Add(stayEncounterInterval)
	owner := p.delegator
	if owner.party != p || e.aiActor == nil || e.aiActor.owner != owner {
		if !e.busy() {
			w.leaveParty(e, true)
		}
		return
	}
	if !w.leadChangeReady(p) {
		return
	}
	if !w.residentCanLeadHere(e) {
		w.recordAIProfile(e.aiActor, "组队", "当前不宜继续遇敌，交还队长")
		w.rotateLeader(p, owner, false)
		return
	}
	w.tryHumanStayEncounter(e)
}
