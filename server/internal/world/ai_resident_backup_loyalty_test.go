package world

import (
	"sa/server/internal/battle"
	"testing"
)

func TestResidentAbuKeepsOneUsableBackupWhileLoyaltyRecovers(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
		e.char.Level, e.char.Charm, e.char.HP = 55, 30, -1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 40, 62, 75, 95
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.inv = &inventory{}
		foe := enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0))
		provisional := petFromFighter(foe, e.char.ID)
		if w.petLoyalty(e, provisional) != 36 || !w.residentCanRecruitBackup(e) || !w.residentBackupProspectFits(e, provisional, 0) {
			t.Error("first usable recruit must remain eligible")
		}
		e.char.Charm = 15
		if w.residentBackupProspectFits(e, provisional, 0) {
			t.Error("unsafe first recruit")
		}
		e.char.Charm = 30
		e.pets.Pets[0], e.pets.Battle = provisional, 0
		if !w.residentNeedsReplacementPet(e) || w.residentCanRecruitBackup(e) {
			t.Error("loyalty gap remains, but this area cannot fill it")
		}
		foe.HP = 12
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet != 0 {
			t.Error("the provisional recruit should join")
			return
		}
		player := ft.b.F[ft.slot]
		if got := w.residentBackupCaptureTarget(e, player); got != -1 {
			t.Errorf("duplicate target %d", got)
		}
		if cmd := w.residentCaptureCommand(e, player); cmd != nil {
			t.Error("generic capture bypassed the loyalty gap")
		}
		// A new recruit at the same level can clear the cutoff now, but
		// the current one has lost loyalty. Keep the opportunity open.
		e.char.Charm = 38
		provisional.VariableAI = -1000
		if !w.residentNeedsReplacementPet(e) || !w.residentCanRecruitBackup(e) || w.residentBackupCaptureTarget(e, player) != foe.Slot {
			t.Errorf("missed reliable recruit: old %d new %d", w.petLoyalty(e, provisional), w.petLoyalty(e, petFromFighter(foe, e.char.ID)))
		}
		provisional.VariableAI = 0
		if w.residentNeedsReplacementPet(e) {
			t.Error("loyalty restored but still seeking a backup")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic in loyalty test")
	}
}
