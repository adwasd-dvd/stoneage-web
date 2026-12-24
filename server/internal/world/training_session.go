package world

import (
	"fmt"
	"time"

	"sa/server/internal/proto"
)

// Session accounting uses settled awards, not inventory deltas (which can
// include sales) or the advertised reward when the purse is already full.
type trainingSession struct {
	started                                 time.Time
	earned, fees, escapes, losses, falls    int
	freeVisits, paidVisits, capped, petDown int
	xp                                      [3]int64 // character, mount, active pet
}

func (e *entity) trainingBattle(ft *fight) *playerAssistTask {
	task := e.assistTask
	if task == nil || task.state != "running" || task.training == nil || !task.training.destination.campaign ||
		ft.room.pvp || ft.b.DuelPointBattle || ft.room.npc != nil || ft.room.onEnd != nil ||
		ft.room.practiceArea == nil || ft.room.practiceArea.Index != task.training.area || task.training.area == 0 {
		return nil
	}
	return task
}

func (w *World) noteTrainingResult(e *entity, t *playerAssistTraining, ft *fight, res *proto.BattleEnd, credit int) {
	s := &t.session
	s.earned += credit
	if res.Result == "win" && !ft.b.DuelPointBattle && ft.b.F[ft.slot].Alive() && credit < w.Rules.BattleGold {
		s.capped += w.Rules.BattleGold - credit
	}
	if pet := ft.b.F[ft.slot+5]; ft.pet >= 0 && pet != nil && pet.HP <= 0 {
		s.petDown++
	}
	s.xp[0] += int64(res.Exp)
	switch res.Result {
	case "win":
		t.wins++
		t.retreats = 0
	case "escape":
		s.escapes++
	case "lose":
		s.losses++
	}
	if ride := ft.b.F[ft.slot].Ride; ride != nil && ride.Fell {
		s.falls++
	}
	for _, p := range res.Pets {
		if p.Slot == e.pets.Ride {
			s.xp[1] += int64(p.Exp)
		} else if p.Slot == ft.pet {
			s.xp[2] += int64(p.Exp)
		}
	}
}

func (w *World) trainingReport(e *entity, t *playerAssistTraining) string {
	s := t.session
	line := fmt.Sprintf("%d胜 %d逃 %d败 · 回诊%d次 · 战斗入账%d 诊费%d", t.wins, s.escapes, s.losses, t.visits, s.earned, s.fees)
	if seconds := int64(w.now().Sub(s.started) / time.Second); !s.started.IsZero() && seconds >= 60 {
		if t.destination.petPair {
			line += fmt.Sprintf(" · 人/骑/战每分经验 %d/%d/%d", s.xp[0]*60/seconds, s.xp[1]*60/seconds, s.xp[2]*60/seconds)
		} else {
			line += fmt.Sprintf(" · 人物每分经验 %d", s.xp[0]*60/seconds)
		}
	}
	return line
}
