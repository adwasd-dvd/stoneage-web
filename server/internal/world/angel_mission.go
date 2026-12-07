package world

import (
	"context"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

const (
	angelTokenID = 2884
	heroTokenID  = 2885
)

// angelMissionCondition mirrors NPC_ActionMissionAngelCheck and
// NPC_ActionMissionHeroCheck. Token instances refer to the persistent
// assignment, whose row binds both characters and the mission.
func (w *World) angelMissionCondition(e *entity, name string, mission int) bool {
	if _, exists := w.game.AngelMissions[mission]; !exists || e.aiActor != nil {
		return false
	}
	state := store.AngelMissionActive
	switch {
	case strings.HasSuffix(name, "_OVER"):
		state = store.AngelMissionHeroComplete
	case strings.HasSuffix(name, "_OUT"):
		state = store.AngelMissionExpired
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, e.char.ID)
	if err != nil {
		w.log.Warn("读取天使召唤归属失败", "err", err)
		return false
	}
	if m.State == store.AngelMissionActive && m.Deadline <= w.now().Unix() {
		m.State = store.AngelMissionExpired
	}
	if m.Mission != mission || m.State != state {
		return false
	}
	owner, item := m.AngelID, angelTokenID
	if strings.HasPrefix(name, "HERO_") {
		owner, item = m.HeroID, heroTokenID
	}
	if owner != e.char.ID {
		return false
	}
	if !strings.Contains(name, "_I_") {
		return true
	}
	for _, token := range e.inv[data.EquipSlots:] {
		if token != nil && token.ID == item && token.AngelMissionID == m.ID {
			return true
		}
	}
	return false
}
