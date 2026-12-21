package world

import (
	"crypto/rand"
	"slices"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// A session-local offer is tied to one paused cursor, bank, NPC and team.
// No timer runs on the server. A panel that does not opt in stays manual.
type assistBridgeOffer struct {
	token          string
	offered        time.Time
	battle         *sceneryBattle
	guard          *entity
	step           int
	bank           activities.Point
	arrival        uint64
	fighter, mount *Pet
	check          *activities.EquippedItemCheck
	won            bool
}

func (w *World) offerBridge(e *entity, task *playerAssistTask, b *sceneryBattle, check *activities.EquippedItemCheck) {
	t := task.training
	if !humanAssistWalk(e, task) || t == nil || t.guardAttempted || task.resumed != nil || (b != kinzoBattle && b != katanBattle) || t.destination.script == nil || e.pets == nil {
		return
	}
	// Only specific native crossings can offer a fight. Never infer
	// one from an ordinary blocked walk.
	if check == nil && t.sceneryBattle() != b {
		s := t.destination.script
		if b != kinzoBattle || t.step < 0 || t.step >= len(s.Steps) || !namidaBridgeWalk(e, s, s.Steps[t.step]) {
			return
		}
	}
	o := &assistBridgeOffer{
		battle: b, guard: b.guard(w, e, b.point), step: t.step, bank: activities.Point{e.x, e.y}, arrival: e.tileArrival, check: check,
		fighter: w.petAt(e, e.pets.Battle), mount: w.petAt(e, e.pets.Ride),
	}
	if !o.ready(w, e) {
		return
	}
	o.token, o.offered = rand.Text(), w.now()
	task.bridge = o
}

func (o *assistBridgeOffer) atBank(e *entity) bool {
	return e.floor == o.battle.floor && o.bank == (activities.Point{e.x, e.y}) && e.tileArrival == o.arrival &&
		e.assistTask.training != nil && e.assistTask.training.step == o.step
}

func (o *assistBridgeOffer) ready(w *World, e *entity) bool {
	b, n := o.battle, o.guard
	if !o.atBank(e) || e.x != b.point[0] || abs(e.y-b.point[1]) != 1 || (o.check == nil && o.bank != b.approach) ||
		e.aiActor != nil || e.party != nil || e.window != nil || e.busy() || e.stay || e.assist.hunt != "" || w.battleScreenOpen(e) ||
		e.hasAngelEncounterProtection() || n == nil || b.guard(w, e, b.point) != n || w.npcEnemyBusy(n) || !w.npcEnemyValid(n) ||
		(o.check != nil && !w.assistPauseSatisfied(e, o.check)) {
		return false
	}
	arg := n.npc.Arg
	if !b.validVictory(n) || !slices.Equal(enemyNo(arg, 64), b.foes) || npcEnemyType(arg) != 2 || npcArgNum(arg, "gym") > 0 || !w.npcEnemyCheck(e, arg) {
		return false
	}
	if _, ok := data.ArgField(arg, "steal"); ok {
		return false
	}
	if _, ok := data.ArgField(arg, "askbattlemsg1"); !ok {
		return false
	}
	// Use the human's actual fighter after normal opt-in field recovery and
	// pet rotation. Do not repurpose a quest pet, standby slot or mount.
	p := o.fighter
	if p == nil || w.petAt(e, e.pets.Battle) != p || p.EventPet || p.LimitLevel > 0 || p.KatanCatch || p.KugaRecipient != 0 ||
		p == e.assist.lockedRide || w.petAt(e, e.pets.Ride) != o.mount || e.char.HP <= 0 || w.game.Battle == nil {
		return false
	}
	if m := o.mount; m != nil && (m.HP*10 < w.petMaxHP(m)*9 || m.EventPet || m.KatanCatch || m.LimitLevel > 0) {
		return false
	}
	return b.ready(w, e) && (b == kinzoBattle || w.bridgeFightReady(e, b.foes))
}

func (e *entity) cancelBridgeOffer() {
	if t := e.assistTask; t != nil && t.bridge != nil {
		t.bridge = nil
		t.sendStatus(e, t.state, t.detail, true)
	}
}

func (w *World) controlBridge(e *entity, t *playerAssistTask, c proto.AssistTaskControl) {
	if t == nil || t.state != "paused" || t.reason != assistReasonUser || t.bridge == nil || c.GuardToken == "" || c.GuardToken != t.bridge.token {
		return
	}
	if id, _ := t.identity(); id != c.ID {
		return
	}
	o := t.bridge
	elapsed := w.now().Sub(o.offered)
	if c.Action != "guard" || elapsed < 30*time.Second || elapsed >= time.Minute || !o.ready(w, e) {
		e.cancelBridgeOffer()
		return
	}
	// The native interaction is synchronous. Redeem before it can emit
	// BattleStart. No command can authorize a second attempt on this route.
	o.token = ""
	t.training.guardAttempted = true
	w.face(e, o.guard)
	w.npcEnemyTalk(e, o.guard)
	if win := e.window; win != nil && win.npc == o.guard.id && win.seq == seqNpcEnemyStart && win.buttons == BtnYesNo {
		e.window = nil
		w.npcEnemyReply(e, o.guard, win, BtnYes, "")
	}
	if e.fight == nil || e.fight.room.npc != o.guard {
		e.cancelBridgeOffer()
		return
	}
	t.sendStatus(e, "paused", t.detail, true)
}

// The NPC's native victory callback runs after personal settlement. Wait
// for both a personal win and a cleared, traversable tile before resuming.
func (w *World) tickBridgeOffer(e *entity, t *playerAssistTask) {
	o := t.bridge
	if o.token != "" {
		if w.now().Sub(o.offered) >= time.Minute || !o.atBank(e) || e.busy() || e.window != nil || e.party != nil || o.guard.hidden() {
			e.cancelBridgeOffer()
		}
		return
	}
	if e.fight != nil || w.battleScreenOpen(e) {
		return
	}
	t.bridge = nil
	if !o.won || !o.atBank(e) || !o.guard.hidden() || e.party != nil || e.busy() || e.window != nil || e.char.HP <= 0 {
		return
	}
	point := o.battle.point
	if occupied, eligible := w.assistWalkOccupancy(e, aiWaypoint{x: point[0], y: point[1]}); occupied || !eligible {
		return
	}
	w.resumePlayerAssistTask(e, t, "守桥挑战胜利，桥面已开放，继续原路线")
}
