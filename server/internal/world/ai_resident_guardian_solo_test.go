package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
)

func TestResidentGuardianSoloOnFoot(t *testing.T) {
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
		e := w.placeAIActor(p, 32004, 12, 12)
		e.char.Level, e.char.Trans, e.char.Charm, e.char.HP = MaxLevel, 0, 75, -1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 76, 145, 150, 80
		e.char.Earth, e.char.Water, e.char.Fire, e.char.Wind = 10, 0, 0, 0
		e.inv = &inventory{}
		e.pets = &petBag{Battle: 1, Ride: 0}
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		for i, id := range []int{2482, 2131} {
			pet := w.petFromEnemy(g.Battle.Enemies[id])
			pet.Level, pet.VariableAI = MaxLevel, 10000
			pet.Vital, pet.Str, pet.Tgh, pet.Dex = 13359, 16628, 10310, 23206
			if i == 1 {
				pet.Vital, pet.Str, pet.Tgh, pet.Dex = 18862, 28492, 20871, 18317
			}
			pet.HP = w.petMaxHP(pet)
			e.pets.Pets[i] = pet
		}
		mounted := w.playerFighter(e, 0)
		if !w.approachResidentRebirth(e) || p.goal != guardianHuntGoal {
			t.Error("hunt did not start")
			return
		}
		w.maintainAIActorMount(e)
		if e.pets.Ride != -1 || e.pets.Battle != 1 {
			t.Error("on-foot hunt did not persist between encounter rolls")
			return
		}
		w.rnd = rand.New(rand.NewPCG(2570, 1))
		d := g.Battle.Enemies[1373]
		foe := enemyFighter(w, d, d.LvMin, battle.EnemySlot(0))
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, g.Battle.AreaAt(e.floor, e.x, e.y))
		ft := e.fight
		player := ft.b.F[ft.slot]
		if foe.HP != foe.MaxHP || battle.CaptureRate(player, foe) > 1 || ft.b.EstimateNormalHit(mounted, foe) < foe.HP {
			t.Errorf("expected a full-health guardian vulnerable to mounted attack, HP=%d mounted hit=%d", foe.HP, ft.b.EstimateNormalHit(mounted, foe))
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != foe.Slot || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("expected only the unmounted player to weaken the guardian, got %+v %+v", ft.cmd, ft.petCmd)
			return
		}
		w.tryResolve(ft.room)
		if e.fight != ft || !foe.Alive() || foe.HP >= foe.MaxHP || battle.CaptureRate(player, foe) <= 1 {
			t.Errorf("guardian not in capture range: HP=%d/%d escaped=%t rate=%f", foe.HP, foe.MaxHP, foe.Escaped, battle.CaptureRate(player, foe))
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Capture || ft.cmd.Target != foe.Slot || ft.cmd.CaptureOnly != foe || ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("expected directed capture after a single hit, got %+v %+v", ft.cmd, ft.petCmd)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete solo guardian checks")
	}
}
