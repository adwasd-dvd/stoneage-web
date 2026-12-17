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
				pet := w.petFromEnemy(g.Battle.Enemies[1481])
				pet.Level, pet.VariableAI = 100, 10000
				pet.HP = w.petMaxHP(pet)
				e.pets.Pets[0], e.pets.Battle = pet, 0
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
				// A second attack on the defeated escort could redirect to the guardian.
				var escort *battle.Fighter
				for _, id := range g.Battle.Groups[754].Enemies {
					if d := g.Battle.Enemies[id]; d != nil && d.TempNo == transGuardians[1] {
						escort = enemyFighter(w, d, d.LvMin, battle.EnemySlot(1))
						break
					}
				}
				if escort == nil {
					t.Error("no native water guardian")
					return
				}
				escort.HP, escort.Tactics = 2, "gu:1"
				f.Tactics = "gu:1"
				ft.b.F[escort.Slot] = escort
				if floor == 32008 || floor == 32012 {
					third := enemyFighter(w, g.Battle.Enemies[1375], 50, battle.EnemySlot(2))
					third.Tactics = "gu:1"
					ft.b.F[third.Slot] = third
				}
				f.HP = f.MaxHP
				old := w.Rules.NoEscapeFloors
				w.Rules.NoEscapeFloors = []int{floor}
				w.aiBattleCommands(e)
				if w.residentGuardianTarget(e, ft) >= 0 || ft.cmd == nil || ft.cmd.Kind == battle.Escape {
					t.Error("no-escape floor intercepted")
					return
				}
				w.Rules.NoEscapeFloors = old
				ft.cmd, ft.petCmd = nil, nil
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
					t.Errorf("unsafe pack player=%+v pet=%+v", ft.cmd, ft.petCmd)
					return
				}
				f.HP = 1
				partner := ft.b.F[ft.slot+5]
				partner.Loyalty = 39
				ft.cmd, ft.petCmd = nil, nil
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
					t.Error("unreliable pet allowed capture")
					return
				}
				partner.Loyalty = 40
				if floor >= 32008 {
					partner.Loyalty = 70
				}
				ft.cmd, ft.petCmd = nil, nil
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != f.Slot || ft.cmd.CaptureOnly != f || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
					t.Errorf("mixed pack player=%+v pet=%+v", ft.cmd, ft.petCmd)
					return
				}
				if floor == 32006 || floor == 32012 {
					f.Escaped = true
				}
				w.tryResolve(ft.room)
				if escort.Captured || f.HP != 1 || escort.HP != 2 {
					t.Error("mixed encounter caused unintended damage")
				}
			})
		})
	}
}

func TestResidentGuardianFifthCaptureProgress(t *testing.T) {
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
		e := w.placeAIActor(p, 32012, 12, 12)
		if e == nil {
			t.Error("no resident")
			return
		}
		e.char.Level, e.char.Trans, e.char.Points, e.char.Charm, e.char.HP = 120, 4, 0, 80, -1
		e.char.Vital, e.char.Dex = 200, 200
		e.inv = &inventory{}
		e.pets = &petBag{Battle: -1, Ride: -1}
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		p.goal = guardianHuntGoal
		for i, want := range transGuardians {
			if residentMissingRebirthGuardian(e) != want {
				t.Errorf("expected guardian index %d", i)
				return
			}
			if i > 0 {
				w.maintainAIActorMount(e)
				e.pets.Battle = 0
				p.goal = "前往转生守护兽出没处 · 走迷宫"
			}
			for tries := 0; tries < 12 && residentMissingRebirthGuardian(e) == want; tries++ {
				var f *battle.Fighter
				for _, id := range g.Battle.Groups[754].Enemies {
					if d := g.Battle.Enemies[id]; d != nil && d.TempNo == want {
						f = enemyFighter(w, d, d.LvMin, battle.EnemySlot(0))
						break
					}
				}
				if f == nil {
					t.Error("no guardian")
					return
				}
				f.HP, f.Tactics = 1, "gu:1"
				w.startBattleEncounter(e, []*battle.Fighter{f}, nil, nil, g.Battle.AreaAt(e.floor, e.x, e.y))
				if e.fight == nil {
					t.Error("battle did not start")
					return
				}
				if e.fight.pet >= 0 {
					t.Error("offering selected as battle pet")
					return
				}
				for range 30 {
					if e.fight == nil {
						break
					}
					w.aiBattleCommands(e)
					w.tryResolve(e.fight.room)
				}
				if e.fight != nil {
					t.Error("battle did not end")
					return
				}
			}
			k := w.questKnowledgeFor(e, darkChainID)
			if e.pets.Pets[i] == nil || e.pets.Pets[i].TempNo != want || len(k.Dark.Missing) != 3-i || k.Dark.FreePets != 4-i {
				t.Errorf("capture %d inventory did not match knowledge: %+v", i, k.Dark)
				return
			}
		}
		if w.residentSeeksRebirthGuardian(e) || e.char.Trans != 4 || w.guardianAvailableHere(e) {
			t.Error("did not stop after four captures")
		}
	})
}

func TestResidentGuardianStationaryAfterSelection(t *testing.T) {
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
		e := w.placeAIActor(p, 32008, 12, 12)
		if e == nil {
			t.Error("resident missing")
			return
		}
		e.char.Level, e.char.Trans, e.char.HP, e.char.Charm = 105, 4, 100, 80
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.inv = &inventory{}
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		pet := w.petFromEnemy(g.Battle.Enemies[1481])
		pet.Level, pet.VariableAI = 105, 10000
		pet.HP = w.petMaxHP(pet)
		e.pets.Pets[4] = pet
		e.pets.Pets[0] = w.petFromEnemy(g.Battle.Enemies[1373])
		w.maintainAIActorMount(e)
		e.pets.Battle = 0
		if !w.approachResidentRebirth(e) || p.goal != guardianHuntGoal || e.pets.Battle == 0 || e.assist.nextEncounter.IsZero() {
			t.Errorf("hunt did not resume: battle=%d travel=%d", e.pets.Battle, w.residentQuestTravelPet(e))
		}
	})
}
