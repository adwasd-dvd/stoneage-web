package world

import (
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestMountedFormationUsesActualWeaponAndSpeed(t *testing.T) {
	f := battle.Fighter{Weapon: data.ItemClub, Atk: 100, Def: 100, Quick: 100,
		Ride: &battle.Mount{HP: 100, Atk: 50, Def: 50, Quick: 50}}
	if stats := f.EffectivePhysicalStats(); stats.Atk != 120 || stats.Def != 105 || stats.Quick != 60 ||
		f.NormalInitiative() != 80 || !f.NormalMelee() {
		t.Errorf("mounted melee inputs do not match the battle formula: %+v", stats)
	}
	f.Weapon = data.ItemBow
	if stats := f.EffectivePhysicalStats(); stats.Atk != 120 || stats.Quick != 90 || f.NormalMelee() {
		t.Errorf("mounted ranged inputs do not match the battle formula: %+v", stats)
	}
	if rider, total := f.RiderDamageShare(); rider != 50 || total != 150 {
		t.Errorf("native direct hit should split one third to the rider: %d/%d", rider, total)
	}
}

func TestResidentComparesNativeMountWithFightingOnFoot(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.Charm, e.char.HP = 60, 100, -1
		e.char.Str, e.char.Tgh, e.char.Dex = 50, 50, 50
		e.pets.LearnRide = 100
		e.pets.Ride = -1
		for slot := range e.pets.Pets {
			if slot != e.pets.Battle {
				e.pets.Pets[slot] = nil
			}
		}
		mount := w.petFromEnemy(game.Battle.Enemies[w.aiActorMountEnemy(e)])
		if mount == nil {
			t.Fatal("no native mount for this rider")
		}
		mount.Owner, mount.VariableAI = e.char.ID, 10000
		mount.Level, mount.Str, mount.Tgh, mount.Dex = 10, 100, 100, 100
		mount.HP = w.petMaxHP(mount)
		slot := e.pets.free()
		e.pets.Pets[slot] = mount
		if rating, onFoot := w.residentMountValue(e, mount), w.residentMountValue(e, nil); rating >= onFoot {
			t.Fatalf("fixture mount should have lower native combat value: mount %d, on foot %d", rating, onFoot)
		}
		w.maintainAIActorMount(e)
		if e.pets.Ride >= 0 {
			t.Fatal("a weak but compatible mount should stay in the bag when it worsens the build")
		}
		mount.Level, mount.Str, mount.Tgh, mount.Dex = 50, 15_000, 15_000, 15_000
		mount.Trans = 1 // Rebirth must not exclude a qualified mount from the resident formation.
		mount.HP = 1
		if chosen := w.residentRecoveryPetSlots(e); chosen[1] != slot || chosen[0] != e.pets.Battle {
			t.Fatalf("dismounted injured mount should be available for field treatment: %v", chosen)
		}
		for _, def := range game.Items {
			m := game.Battle.Magics[def.MagicID]
			if m != nil && m.Func == "MAGIC_OtherRecovery" && m.Field == 0 && def.MagicMP > 0 && data.EquipSlot(def.Type) >= 0 {
				e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
				break
			}
		}
		hp, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = hp, 10000
		for heals := 0; heals < 50 && w.residentFieldSpirit(e, hp, false); heals++ {
			if mount.HP >= w.petMaxHP(mount)*2/3 {
				break
			}
			if e.char.MP <= 0 {
				t.Fatal("recovery ran out of MP")
			}
		}
		if mount.HP <= 1 {
			t.Fatal("field spirit did not heal the dismounted mount")
		}
		w.maintainAIActorMount(e)
		if e.pets.Ride != slot || e.pets.Battle < 0 || e.pets.Battle == slot {
			t.Fatal("the stronger mount should be ridden while retaining a separate battle pet")
		}
		if len(p.history) == 0 || p.history[len(p.history)-1].Kind != "骑乘" {
			t.Error("the resident should record the physical changes it chose")
		}
		mount.HP = w.petMaxHP(mount)
		state := w.actorObservation(e).ResidentState
		fighter := w.residentBattleBuild(e, w.stats(e))
		rider, total := fighter.RiderDamageShare()
		if state == nil || !state.Mounted || state.MountHPPercent != 100 ||
			state.RiderDamagePercent != 100*rider/total || state.CombatDefense != fighter.EffectivePhysicalStats().Def {
			t.Fatalf("the resident should see the actual effective defense and damage split: %+v", state)
		}
		fullProtection := protectionDecisionFactor(*state)
		mount.HP = w.petMaxHP(mount) / 2
		if injured := protectionDecisionFactor(w.residentDecisionState(e)); injured <= 0 || injured > fullProtection {
			t.Errorf("partial health should reduce the estimated protection: full %.3f, injured %.3f", fullProtection, injured)
		}
		mount.HP = 1
		if exhausted := protectionDecisionFactor(w.residentDecisionState(e)); exhausted != 0 {
			t.Errorf("an exhausted mount should not encourage more training: %.3f", exhausted)
		}
		mount.HP = w.petMaxHP(mount)
		battleSlot := e.pets.Battle
		upgrade := *mount
		spare := e.pets.free()
		e.pets.Pets[spare] = &upgrade
		w.maintainAIActorMount(e)
		if e.pets.Ride != slot {
			t.Fatal("an equally strong reserve should leave the current rider in place")
		}
		upgrade.Str, upgrade.Tgh = 30000, 30000
		upgrade.HP = w.petMaxHP(&upgrade)
		p.resident.nextMountReview = time.Time{}
		w.maintainAIActorMount(e)
		if e.pets.Ride != spare || e.pets.Battle != battleSlot {
			t.Fatal("a clear mount upgrade should replace the current ride and keep the battle pet")
		}
	})
}

func TestResidentMountAbsorptionIsLimitedByBothHealthPools(t *testing.T) {
	f := battle.Fighter{Def: 100, Ride: &battle.Mount{HP: 120, Def: 50}}
	if got := residentMountAbsorption(&f, 40); got != 80 {
		t.Errorf("at one-third rider share, the mount can absorb up to 80 before the rider falls, got %d", got)
	}
	f.Ride.HP = 20
	if got := residentMountAbsorption(&f, 40); got != 20 {
		t.Errorf("the mount cannot absorb more than its remaining HP, got %d", got)
	}
}

func protectionDecisionFactor(state residentDecisionState) float64 {
	for _, factor := range state.factors("train", "") {
		if factor.Label == "按原生分摊估算骑乘防护" {
			return factor.Delta
		}
	}
	return 0
}

func TestResidentComparesIndividualBattlePetsOfSameSpeciesAndLevel(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 118, 663)
		e.char.Level, e.char.Charm, e.char.HP = 30, 100, -1
		e.pets.Ride, e.pets.Standby = -1, 0
		old := w.petAt(e, e.pets.Battle)
		if old == nil {
			t.Fatal("fixture has no starter pet")
		}
		old.Level, old.GetLevel, old.VariableAI = 20, 1, 10000
		old.Born = &[4]int{100, 100, 100, 100}
		old.HP = w.petMaxHP(old)
		strong := *old
		strong.Vital, strong.Str, strong.Tgh = old.Vital+10000, old.Str+10000, old.Tgh+10000
		strong.HP = w.petMaxHP(&strong)
		slot := e.pets.free()
		e.pets.Pets[slot] = &strong

		before := w.residentDecisionState(e)
		w.improveResidentBattlePet(e)
		after := w.residentDecisionState(e)
		if e.pets.Battle != slot || after.PetLevel != before.PetLevel || after.PetFit <= before.PetFit ||
			after.PetAttack <= before.PetAttack || after.PetDefense <= before.PetDefense || after.PetMaxHP <= before.PetMaxHP ||
			len(after.PetMeasuredGrowth) != 4 || len(before.PetMeasuredGrowth) != 4 ||
			after.PetMeasuredGrowth[0] <= before.PetMeasuredGrowth[0] {
			t.Errorf("individual combat stats and measured growth should be visible after switching: before %+v, after %+v", before, after)
		}
	})
}

func TestResidentTrainingPrefersNearbyMatchingTempo(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		a := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingElderHouse, 20, 16)
		b := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingElderHouse, 21, 16)
		c := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+2], fishingElderHouse, 20, 17)
		for _, e := range []*entity{a, b, c} {
			e.char.Level, e.char.Dex = 30, 60
			e.pets.Battle, e.pets.Ride = -1, -1
			*e.inv = inventory{}
		}
		b.char.Dex = 160
		if got := w.residentSocialPeer(a); got != c {
			t.Errorf("expected a teammate with closer ordinary attack speed, got %+v", got)
		}
	})
}

func TestResidentMountHonorsScriptBattleChoice(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		e.char.Level, e.char.Charm = 60, 100
		e.char.Str, e.char.Tgh, e.char.Dex = 50, 50, 50
		e.pets.LearnRide = 50
		e.pets.Ride, e.pets.Battle, e.pets.Standby = -1, 1, 0
		mount := w.petFromEnemy(game.Battle.Enemies[w.aiActorMountEnemy(e)])
		if mount == nil {
			t.Error("missing mount")
			return
		}
		mount.Owner, mount.VariableAI = e.char.ID, 10000
		mount.Level, mount.Str, mount.Tgh, mount.Dex = 50, 15000, 15000, 15000
		mount.HP = w.petMaxHP(mount)
		backup := *mount
		backup.Level = 51
		backup.HP = w.petMaxHP(&backup)
		e.pets.Pets = [PetSlots]*Pet{mount, &backup}
		run := &residentScriptRun{}
		e.aiActor.resident.script = run
		if w.residentScriptSetting(e, run, []string{"锁定战宠", "1"}) || !run.battleChosen || run.mountChosen || e.pets.Battle != 0 {
			t.Error("lock failed")
			return
		}
		w.maintainAIActorMount(e)
		if e.pets.Battle != 0 || e.pets.Ride != -1 {
			t.Errorf("locked battle pet repurposed: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
			return
		}
		other := *mount
		e.pets.Pets[2] = &other
		w.maintainAIActorMount(e)
		if e.pets.Battle != 0 || e.pets.Ride != 2 {
			t.Error("independent mount was blocked")
			return
		}
		w.dismount(e)
		e.pets.Pets[2] = nil
		w.residentScriptSetting(e, run, []string{"锁定战宠", "0"})
		w.maintainAIActorMount(e)
		if run.battleChosen || e.pets.Battle != 1 || e.pets.Ride != 0 {
			t.Errorf("unlocked formation: battle=%d ride=%d", e.pets.Battle, e.pets.Ride)
		}
		w.aiActors.adaptiveTraining = false
		if !w.residentScriptChangePet(e, run, []string{"0", "战宠"}) || !run.battleChosen {
			t.Error("script did not recall the battle pet")
			return
		}
		w.maintainAIActorMount(e)
		if e.pets.Battle != -1 {
			t.Error("mount maintenance undid the script recall")
		}
	})
}
