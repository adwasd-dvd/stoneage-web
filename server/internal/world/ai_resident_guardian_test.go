package world

import (
	"strconv"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestResidentGuardianEncounter(t *testing.T) {
	for _, floor := range []int{32004, 32006, 32008, 32012} {
		t.Run(strconv.Itoa(floor), func(t *testing.T) {
			w, _, g := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableFixedResidentLevelingCampaign()
				w.aiActors.nextTick = w.now().Add(time.Hour)
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.key = "ai-player:v1:1:reef"
				e := w.placeAIActor(p, floor, 12, 12)
				if e == nil {
					t.Error("resident missing")
					return
				}
				e.char.Level, e.char.Charm, e.char.HP = 105, 75, -1
				e.char.Vital, e.char.Dex = 160, 160
				e.inv = &inventory{}
				e.pets = &petBag{Battle: -1, Ride: -1}
				for _, event := range transNeedEvents {
					e.setEventDone(event)
				}
				for i := range transGuardians {
					e.char.Trans = i
					if !w.guardianAvailableHere(e) {
						t.Errorf("native spawn missing for %d", i+1)
						return
					}
				}
				e.char.Trans = 0
				var f *battle.Fighter
				for _, id := range g.Battle.Groups[754].Enemies {
					if d := g.Battle.Enemies[id]; d != nil && d.TempNo == transGuardians[0] {
						f = enemyFighter(w, d, d.LvMin, battle.EnemySlot(0))
						break
					}
				}
				if f == nil {
					t.Error("no native earth guardian")
					return
				}
				f.HP = 1
				w.startBattleEncounter(e, []*battle.Fighter{f}, nil, nil, g.Battle.AreaAt(floor, 12, 12))
				ft := e.fight
				if ft == nil {
					t.Error("no battle")
					return
				}
				p.goal = "前往转生守护兽出没处 · 走迷宫"
				if w.residentGuardianTarget(e, ft) != f.Slot || w.residentEscapesWildEncounter(e, ft) {
					t.Error("escaped target on arrival")
					return
				}
				p.goal = guardianHuntGoal
				e.char.Trans = 1
				if w.residentGuardianTarget(e, ft) != -1 || !w.residentEscapesWildEncounter(e, ft) {
					t.Error("wrong guardian")
				}
				e.char.Trans = 0
				ft.room.pvp = true
				if w.residentGuardianTarget(e, ft) != -1 || w.residentEscapesWildEncounter(e, ft) {
					t.Error("pvp intercepted")
				}
				ft.room.pvp = false
				e.clearEvent(46)
				if w.residentGuardianTarget(e, ft) != -1 {
					t.Error("incomplete caves")
				}
				e.setEventDone(46)
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != f.Slot {
					t.Errorf("expected capture, got %+v rate %v", ft.cmd, battle.CaptureRate(ft.b.F[ft.slot], f))
				}
			})
		})
	}
}
