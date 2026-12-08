package world

import (
	"context"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func isAngelResident(e *entity) bool {
	return e.aiActor != nil && e.aiActor.resident != nil
}

func (w *World) resumeResidentAngelMission(e *entity) {
	if !isAngelResident(e) || len(w.game.AngelMissions) == 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, e.angelMissionActor())
	if err != nil {
		w.log.Warn("读取居民精灵召唤任务失败", "err", err)
		return
	}
	e.aiActor.angelJourney = m.State == store.AngelMissionHeroComplete ||
		m.State == store.AngelMissionActive && m.Mission == earthAngelMission && m.Hero() == e.angelMissionActor()
	if m.Angel() == e.angelMissionActor() {
		e.aiActor.angelHandoff = m.State == store.AngelMissionOffered ||
			m.State == store.AngelMissionActive && residentHeroTokenSlot(e, m.ID) >= 0
	}
}

// A generation change cannot carry the old resident's bound assignment.
func (w *World) residentAngelMissionPending(e *entity, now time.Time) bool {
	p := e.aiActor
	if !p.angelHandoff && !p.angelJourney {
		return false
	}
	actor := e.angelMissionActor()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, actor)
	if err != nil {
		w.log.Warn("读取居民精灵召唤的生计状态失败", "err", err)
		return true
	}
	if m.Deadline <= now.Unix() {
		return false
	}
	switch m.State {
	case store.AngelMissionOffered, store.AngelMissionActive:
		return m.Angel() == actor || m.Hero() == actor
	case store.AngelMissionHeroComplete:
		return m.Angel() == actor && !m.AngelClaimed || m.Hero() == actor && !m.HeroClaimed
	}
	return false
}

func (w *World) stepResidentAngelHandoff(e *entity) bool {
	p := e.aiActor
	now := w.now()
	if !p.angelHandoff || now.Before(p.nextAngelHandoff) || p.resident.script != nil ||
		e.busy() || e.party != nil || e.window != nil && e.window.seq != angelAskSeq {
		return false
	}
	p.nextAngelHandoff = now.Add(2 * time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, e.angelMissionActor())
	if err != nil {
		w.log.Warn("读取居民待转交信物失败", "err", err)
		return false
	}
	if m.Angel() != e.angelMissionActor() || m.State != store.AngelMissionOffered && m.State != store.AngelMissionActive {
		if e.window != nil && e.window.seq == angelAskSeq {
			e.window = nil
		}
		p.angelHandoff = false
		return false
	}
	switch m.State {
	case store.AngelMissionOffered:
		if e.window != nil && e.window.angelOfferID != m.ID {
			e.window = nil
		}
		if e.window == nil {
			w.showAngelOffer(e, m)
		}
		if win := e.window; win != nil && win.seq == angelAskSeq && win.angelOfferID == m.ID {
			// Leave room to receive both tokens before accepting.
			free := 0
			for _, item := range e.inv[data.EquipSlots:] {
				if item == nil {
					free++
				}
			}
			if free >= 2 {
				w.npcWindowReply(e.id, 0, win.seq, BtnYes, "")
				return true
			}
		}
	case store.AngelMissionActive:
		if e.window != nil && e.window.seq == angelAskSeq {
			e.window = nil
		}
		slot := residentHeroTokenSlot(e, m.ID)
		if slot < 0 {
			p.angelHandoff = false
			return false
		}
		hero := w.players[int(m.HeroID)]
		if hero == nil || hero.angelMissionActor() != m.Hero() || !isAngelResident(hero) ||
			hero.busy() || hero.party != nil || hero.hidden() || hero.fs&fsTrade == 0 {
			return false
		}
		if e.floor != hero.floor {
			before := e.floor
			w.useAngelMissionToken(e, e.inv[slot])
			return e.floor != before
		}
		if chebyshev(e, hero) == 1 {
			if w.handOffResidentAngelToken(e, hero, m, slot) {
				p.angelHandoff = false
				return true
			}
			return false
		}
		goal := aiWaypoint{x: hero.x, y: hero.y, radius: 1}
		if chebyshev(e, hero) == 0 {
			// The original token lands on the hero's tile. Step into an
			// adjacent tile before starting a face-to-face trade.
			for _, step := range MOVE {
				near := aiWaypoint{x: hero.x + step[0], y: hero.y + step[1]}
				if w.aiWalkable(e.floor, near.x, near.y) {
					w.walkAIResident(e, near)
					return true
				}
			}
			return false
		}
		beforeX, beforeY := e.x, e.y
		w.walkAIResident(e, goal)
		return e.x != beforeX || e.y != beforeY
	}
	return false
}

func residentHeroTokenSlot(e *entity, missionID int64) int {
	for i := data.EquipSlots; i < len(e.inv); i++ {
		if token := e.inv[i]; token != nil && token.ID == heroTokenID && token.AngelMissionID == missionID {
			return i
		}
	}
	return -1
}

func (w *World) handOffResidentAngelToken(angel, hero *entity, m store.AngelMission, slot int) bool {
	if !isAngelResident(angel) || !isAngelResident(hero) ||
		angel.floor != hero.floor || chebyshev(angel, hero) != 1 || angel.hidden() || hero.hidden() ||
		angel.busy() || hero.busy() || angel.party != nil || hero.party != nil ||
		angel.fs&fsTrade == 0 || hero.fs&fsTrade == 0 {
		return false
	}
	w.face(angel, hero)
	t := &trade{angelMission: &m, sides: [2]*tradeSide{{e: angel}, {e: hero}}}
	if !w.tradePut(t.sides[0], t.sides[1], "item", slot, 1) || !w.tradeSwap(t) {
		return false
	}
	w.recordAIProfile(angel.aiActor, "精灵召唤", "把勇者信物交给了"+hero.name+"。")
	w.recordAIProfile(hero.aiActor, "精灵召唤", "从"+angel.name+"收到专属勇者信物。")
	hero.aiActor.angelJourney = m.Mission == earthAngelMission
	w.itemsChanged(angel)
	w.itemsChanged(hero)
	return true
}

func (w *World) persistResidentAngelTrade(m store.AngelMission, from, to *tradeSide, angelBag, heroBag *inventory) bool {
	if from.e.angelMissionActor() != m.Angel() || to.e.angelMissionActor() != m.Hero() ||
		len(from.items) != 1 || from.items[0][1] != 1 || len(to.items) != 0 ||
		len(from.pets)+len(to.pets)+from.gold+to.gold != 0 ||
		residentHeroTokenSlot(from.e, m.ID) != from.items[0][0] ||
		residentHeroTokenSlot(to.e, m.ID) >= 0 || !w.Flush(time.Second) {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := w.db.CommitAngelMissionHandoff(ctx, m, angelBag.String(), heroBag.String()); err != nil {
		w.log.Warn("保存居民信物交接失败", "err", err)
		return false
	}
	return true
}
