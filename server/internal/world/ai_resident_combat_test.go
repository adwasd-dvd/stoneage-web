package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentUsesDamageAndProtectsPetsInCombat(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("starter pet missing")
			return
		}
		e.char.Charm, pet.VariableAI = 0, 3000
		tank := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 2, MaxHP: 100, Atk: 5, Def: 500}
		threat := &battle.Fighter{Slot: battle.EnemySlot(1), HP: 30, MaxHP: 100, Atk: 300, Def: 3}
		w.startBattleWith(e, []*battle.Fighter{tank, threat}, nil, nil)
		if e.fight == nil {
			t.Error("battle did not start")
			return
		}
		ft := e.fight
		player := ft.b.F[ft.slot]
		if slot, _, _, _, _ := w.residentCombatTarget(e, player, -1); slot != threat.Slot {
			t.Errorf("resident preferred low HP tank to its dangerous opponent: slot %d", slot)
		}
		for i := range e.inv {
			e.inv[i] = nil
		}
		player.HP = player.MaxHP
		fightingPet := ft.b.F[ft.slot+5]
		if fightingPet == nil {
			t.Error("combat pet did not enter")
			return
		}
		fightingPet.HP = 1
		savedPlayer := *player
		player.HP, player.MaxHP, player.MP = 7000, 10000, 100
		// Item 1002 heals 65 for 8 MP. Picking a random spirit can cost
		// 40 MP for only 28 missing HP, which the resident correctly declines.
		spirit := g.Items[1002]
		if spirit == nil || data.EquipSlot(spirit.Type) < 0 {
			t.Error("missing healing equipment 1002")
			return
		}
		e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
		if cmd := w.residentBattleSpirit(e, player); cmd == nil || cmd.Kind != battle.Magic || cmd.MP != 8 || cmd.Target != fightingPet.Slot {
			t.Errorf("safe rider at 70 percent should heal a threatened pet: %+v", cmd)
		}
		for i := range data.EquipSlots {
			e.inv[i] = nil
		}
		*player = savedPlayer
		for _, def := range g.Items {
			if def.UseFunc == "ITEM_useRecovery" && def.Field != 2 && argNum(def.Argument, "体", 0) > 0 {
				e.inv[data.EquipSlots] = w.newItem(def)
				break
			}
		}
		if cmd := w.residentBattleRecovery(e, player); cmd == nil || cmd.Target != fightingPet.Slot {
			t.Errorf("spare healing item was not aimed at the injured pet: %+v", cmd)
		}
		w.aiBattleCommands(e)
		if ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("injured pet should defend while being healed: %+v", ft.petCmd)
		}
		ft.cmd, ft.petCmd = nil, nil
		fightingPet.HP = fightingPet.MaxHP * 3 / 5
		if !residentBattlePetAtRisk(ft, fightingPet) {
			t.Error("estimated fatal hit should trigger early pet care")
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.UseItem || ft.cmd.Target != fightingPet.Slot ||
			ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("resident should heal and guard the threatened pet: player=%+v pet=%+v", ft.cmd, ft.petCmd)
		}
		ft.cmd, ft.petCmd = nil, nil
		e.inv[data.EquipSlots] = nil
		// A full-health pet can still be threatened by two enemies at
		// once. Neither attack is enough on its own.
		fightingPet.HP = fightingPet.MaxHP
		for atk := 1; atk < 2000; atk++ {
			tank.Atk, threat.Atk = atk, atk
			if hit := ft.b.EstimateNormalHit(tank, fightingPet); hit*3/2 >= fightingPet.HP {
				if hit >= fightingPet.HP {
					t.Fatal("the fixture must threaten the pet through focused attacks")
				}
				break
			}
		}
		w.aiBattleCommands(e)
		if ft.petCmd == nil || ft.petCmd.Kind != battle.Guard {
			t.Errorf("the pet should guard against lethal focus even when no item is available: %+v", ft.petCmd)
		}
		ft.cmd, ft.petCmd = nil, nil
		player.HP = 1
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Escape {
			t.Errorf("resident should retreat from a lethal ordinary encounter: %+v", ft.cmd)
		}
		pet.VariableAI = -10000
		w.restoreResidentPetHealth(e.char, e.pets)
		if pet.HP != w.petMaxHP(pet) || w.petLoyalty(e, pet) != 100 {
			t.Error("one-time recovery did not apply native pet health and loyalty")
		}
		p.resident.milestones = map[string]int{"quest:4": 0}
		if w.awardResidentMilestone(e, "quest:4", 25) {
			t.Error("an old achievement became claimable again after a score reset")
		}
	})
}

func TestResidentPetAttacksWhenPairCanRemoveTheThreatBeforeItActs(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 118, 663)
		e.char.Charm, e.char.Level = 100, 45
		w.petAt(e, e.pets.Battle).VariableAI = 10000
		*e.inv = inventory{}
		threat := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 120, MaxHP: 120, Atk: 230, Def: 10, Quick: 5}
		other := &battle.Fighter{Slot: battle.EnemySlot(1), HP: 250, MaxHP: 250, Atk: 5, Def: 10, Quick: 5}
		w.startBattleWith(e, []*battle.Fighter{threat, other}, nil, func(string, []*entity) {})
		ft := e.fight
		player, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		player.Atk, player.Quick, player.HP, player.MaxHP = 100, 100, 800, 800
		pet.Atk, pet.Def, pet.Quick, pet.HP, pet.MaxHP = 100, 30, 100, 100, 100
		if !residentBattlePetMayFall(ft, pet) {
			t.Fatal("fixture must require protecting the battle pet")
		}
		w.aiBattleCommands(e)
		if ft.cmd.Kind != battle.Attack || ft.petCmd.Kind != battle.Attack || ft.petCmd.Target != threat.Slot {
			t.Fatalf("expected player and pet to act against the threat together: player=%+v pet=%+v", ft.cmd, ft.petCmd)
		}
		threat.Quick = 200
		ft.cmd, ft.petCmd = nil, nil
		w.aiBattleCommands(e)
		if ft.petCmd.Kind != battle.Guard {
			t.Fatal("a faster threat should make the pet guard")
		}
		threat.Quick, other.Atk = 5, 180
		if residentPetCanAttackToRemoveThreat(ft, player, pet, threat.Slot) {
			t.Fatal("a dangerous remaining enemy should rule out the joint attack")
		}
	})
}

func TestResidentChecksFirstStrikeBeforeStayingInTraining(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 356, 178)
		e.char.Level, e.char.HP = 54, -1
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 52, HP: 45, MaxHP: 45, Atk: 200, Def: 2, Quick: 200}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		ft.room.practiceArea, ft.b.Surprised = game.Battle.AreaAt(e.floor, e.x, e.y), -1
		player := ft.b.F[ft.slot]
		player.Ride = nil
		player.Def, player.Atk, player.Quick, player.Weapon = 20, 180, 80, -1
		player.HP = ft.b.EstimateNormalHit(foe, player)
		player.MaxHP = player.HP
		p.goal = "train"
		candidate, incoming, fastest, canFinish, _ := w.residentCombatTarget(e, player, -1)
		if !canFinish || fastest > 1 || !w.residentTrainingNeedsWithdrawal(e, player, incoming, fastest, -1, candidate, canFinish) {
			t.Fatalf("a faster lethal opponent must not be treated as an easy kill: target=%d turns=%d finish=%t pressure=%d HP=%d initiative=%d/%d",
				candidate, fastest, canFinish, residentConcentratedPressure(ft, player, -1), player.HP, player.NormalInitiative(), foe.NormalInitiative())
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.withdrawalLoadout == nil {
			t.Fatal("the resident should use native escape before trading a lethal blow")
		}
		p.goal, p.resident.intent.Goal = "福尔德村外短练", "quest"
		practice := &residentFordePractice{door: aiWaypoint{exitFloor: e.floor}, encounter: ft.room.practiceArea.Index}
		p.resident.training.fordePractice = practice
		ft.cmd, ft.petCmd, ft.withdrawalLoadout = nil, nil, nil
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.withdrawalLoadout == nil {
			t.Fatal("the approved practice encounter needs the same pre-emptive withdrawal rule")
		}
		practice.walkingBack = true
		if w.residentTrainingNeedsWithdrawal(e, player, incoming, fastest, -1, candidate, canFinish) {
			t.Fatal("the return uses transit escape rather than treating the fight as practice")
		}
		p.goal, p.resident.intent.Goal, p.resident.training.fordePractice = "train", "train", nil
		foe.Quick = 5
		if w.residentTrainingNeedsWithdrawal(e, player, incoming, fastest, -1, candidate, canFinish) {
			t.Fatal("the resident can safely finish the slower foe first")
		}
		foe.Quick = 200
		player.Ride = &battle.Mount{HP: 300, MaxHP: 300, Def: 30}
		if w.residentTrainingNeedsWithdrawal(e, player, incoming, fastest, -1, candidate, canFinish) {
			t.Fatal("a healthy mount can absorb enough damage to keep fighting")
		}
	})
}

func TestResidentWithdrawsBeforeLosingAnOvermatchedTrainingFight(t *testing.T) {
	testOvermatchedTrainingFight(t, false)
}

func TestResidentMountCampWithdrawsBeforeLethalHit(t *testing.T) {
	testOvermatchedTrainingFight(t, true)
}

func testOvermatchedTrainingFight(t *testing.T, camp bool) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		w.rnd = rand.New(rand.NewPCG(1729, 33))
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 356, 178)
		e.char.Level, e.char.HP = 60, -1
		e.pets.Battle = -1
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("expected native Danna training area")
			return
		}
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Name: "训练用敌人", Level: 52, HP: 456, MaxHP: 456, Atk: 150, Def: 500, Quick: 1}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		ft.room.practiceArea, ft.b.Surprised = area, -1
		player := ft.b.F[ft.slot]
		player.Luck, player.Quick = 5, 999
		p.goal = "train"

		if camp {
			p.goal, p.resident.intent.Goal = "带练骑宠", "pet"
			p.resident.mountCampArea = area.Index + 1
			if w.residentTrainingNeedsWithdrawal(e, player, player.HP, 5, -1, foe.Slot, false) {
				t.Fatal("unrelated pet objective treated as camp")
			}
			p.resident.mountCampArea = area.Index
		}
		w.aiBattleCommands(e)
		if ft.cmd == nil || ft.cmd.Kind != battle.Escape || ft.withdrawalLoadout == nil || player.HP != player.MaxHP {
			t.Errorf("expected an early native escape command at full HP: %+v", ft.cmd)
			return
		}
		w.tryResolve(ft.room)
		if e.fight != nil || !player.Escaped {
			t.Error("the native escape should resolve before loss")
			return
		}
		sample := p.resident.training.known[area.Index]
		now = now.Add(3 * time.Hour)
		if sample.UnsafeLoadout == nil || !w.residentRecentTrainingDanger(e, sample) || w.residentTrainingSpotAllowed(e, area) {
			t.Fatal("time alone should not make the same loadout eligible again")
		}
		e.char.Level++
		if !w.residentRecentTrainingDanger(e, sample) {
			t.Error("a higher displayed level with unchanged combat stats must not reopen the failed route")
		}
		e.char.Level--
		e.char.Str += 30
		if w.residentRecentTrainingDanger(e, sample) {
			t.Error("a substantial improvement in combat power should permit a new evaluation")
		}
		e.char.Str -= 30
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 300, 355, 178)
		peer.char.Level, peer.char.HP = e.char.Level, -1
		peer.char.Vital, peer.char.Str, peer.char.Tgh, peer.char.Dex = e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex
		peer.pets.Battle = -1
		e.party = &party{slots: [partyMax]*entity{e, peer}}
		peer.party = e.party
		if !w.residentRecentTrainingDanger(e, sample) {
			t.Error("a single teammate who is equally underpowered should not unlock the area")
		}
		peer.char.Str += 90
		if w.residentRecentTrainingDanger(e, sample) {
			t.Error("a healthy teammate with enough attack should permit a group attempt")
		}
		peer.char.HP = 1
		if !w.residentRecentTrainingDanger(e, sample) {
			t.Error("an injured teammate unable to support should not unlock the area")
		}
	})
}

func TestResidentTrainingLoadoutRejectsMajorCombatTradeoffs(t *testing.T) {
	before := residentTrainingLoadout{Attack: 80, PetAttack: 50, Defense: 60, Health: 130, PetHealth: 120, Speed: 50}
	quicker := before
	quicker.Speed, quicker.Attack = 80, 35
	if quicker.improvesOn(before) {
		t.Error("more speed at the cost of a large share of total attack must not reopen a failed route")
	}
	quicker.Attack = 75
	if !quicker.improvesOn(before) {
		t.Error("a large improvement with a modest tradeoff may justify a fresh attempt")
	}
}

func TestResidentNativePartyDefeatRequiresStrongerSupportForRetry(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		a := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		b := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 300, 355, 178)
		for i, e := range []*entity{a, b} {
			e.char.Level, e.char.HP = 52, -1
			e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 60, 50+150*i, 60, 55
			e.pets.Battle, e.pets.Ride = -1, -1
		}
		team := &party{slots: [partyMax]*entity{a, b}}
		a.party, b.party = team, team
		area := game.Battle.AreaAt(a.floor, a.x, a.y)
		if area == nil {
			t.Fatal("missing the native group encounter")
		}
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Name: "训练用敌人", Level: 52, HP: 800, MaxHP: 800, Atk: 2500, Def: 500}
		w.startBattleEncounter(a, []*battle.Fighter{foe}, nil, nil, area)
		if a.fight == nil || b.fight == nil || a.fight.initialTrainingLoadout == nil ||
			a.fight.initialTrainingLoadout.Support < 100 || b.fight.initialTrainingLoadout == nil {
			t.Fatal("both residents should have a starting combat snapshot which includes ally support")
		}
		room := a.fight.room
		for _, e := range []*entity{a, b} {
			room.b.F[e.fight.slot].HP = 0
		}
		w.endBattle(room, 1)
		sample := a.aiActor.resident.training.known[area.Index]
		if sample.UnsafeLoadout == nil || sample.UnsafeParty != 2 || sample.UnsafeLoadout.Support <= 0 {
			t.Fatal("the actual group defeat must remember its initial support")
		}
		for i, e := range []*entity{a, b} {
			e.char.HP = -1
			w.placeOnFloor(e, 300, 356-i, 178, 0)
		}
		team = &party{slots: [partyMax]*entity{a, b}}
		a.party, b.party = team, team
		if !w.residentRecentTrainingDanger(a, sample) {
			t.Error("recovering with the same party and same build must not immediately retry")
		}
		b.char.Str += 100
		if w.residentRecentTrainingDanger(a, sample) {
			t.Errorf("stronger team should permit a fresh attempt, support %d of %d required",
				w.residentTrainingSupportAttack(b, *sample.UnsafeLoadout), sample.UnsafeLoadout.requiredSupport())
		}
	})
}

func TestResidentNativeDefeatRemembersTheStartingEquipment(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		e.char.Level, e.char.HP = 52, -1
		e.pets.Battle, e.pets.Ride = -1, -1
		clear(e.pets.Pets[:])
		gear := w.newItem(game.Items[140])
		e.inv[data.SlotArm] = gear
		before := w.residentTrainingLoadout(e)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Fatal("missing the native Danna encounter")
		}
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Name: "训练用敌人", Level: 52, HP: 800, MaxHP: 800, Atk: 2500, Def: 500}
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		if e.fight != nil {
			ft := e.fight
			e.inv[data.SlotArm] = nil // Simulate a broken weapon during the fight.
			ft.b.F[ft.slot].HP = 0
			w.endBattle(ft.room, 1)
		}
		sample := e.aiActor.resident.training.known[area.Index]
		if sample.UnsafeLoadout == nil || *sample.UnsafeLoadout != before {
			t.Fatalf("expected the character's pre-fight combat build in the defeat memory: %+v", sample.UnsafeLoadout)
		}
		e.inv[data.SlotArm], e.char.HP = gear, -1
		now = now.Add(3 * time.Hour)
		if !w.residentRecentTrainingDanger(e, sample) {
			t.Fatal("ordinary recovery and elapsed time must not qualify the failed build")
		}
		e.char.Tgh += 30
		if w.residentRecentTrainingDanger(e, sample) {
			t.Fatal("a meaningful defensive upgrade should permit a new evaluation")
		}
	})
}

func TestResidentUsesNativeEscapeWhenRetreatCrossesUnsafeArea(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		e.char.Level, e.char.HP, e.char.Charm = 52, -1, 100
		r := e.aiActor.resident
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil {
			t.Error("fixture requires a native encounter area")
			return
		}
		loadout := w.residentTrainingLoadout(e)
		w.markResidentTrainingRisk(e, area, 1, &loadout, residentTrainingPetLoss)
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 45, HP: 300, MaxHP: 300, Atk: 20}
		w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
		ft := e.fight
		if ft == nil || ft.pet < 0 {
			t.Error("fixture requires the original native battle and an active pet")
			return
		}
		w.aiBattleCommands(e)
		if ft.cmd.Kind != battle.Escape || ft.petCmd.Kind != battle.Guard || !r.returning {
			t.Errorf("withdrawal should use a native escape and guard the pet: player %+v, pet %+v", ft.cmd, ft.petCmd)
		}
		w.Rules.NoEscapeFloors = append(w.Rules.NoEscapeFloors, e.floor)
		if w.residentEscapesWildEncounter(e, ft) {
			t.Error("a dangerous retreat must still obey native no-escape rules")
		}
	})
}

func TestResidentRemembersRepeatedPetLossesEvenWhenWinning(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		e.char.Level, e.char.HP, e.char.Charm = 52, -1, 100
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if pet == nil || area == nil {
			t.Error("fixture requires a pet and the native Danna encounter")
			return
		}
		for fight := 1; fight <= 2; fight++ {
			pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
			e.pets.Battle = slot
			foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 20, HP: 100, MaxHP: 100, Atk: 1}
			w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, nil, area)
			ft := e.fight
			if ft == nil || !ft.b.F[ft.slot+5].Alive() {
				t.Error("fixture requires the pet in the native battle")
				return
			}
			foe.HP, ft.b.F[ft.slot+5].HP = 0, 0
			w.endBattle(ft.room, 0)
			sample := e.aiActor.resident.training.known[area.Index]
			if fight == 1 && (sample.PetDownAt.IsZero() || sample.UnsafeLoadout != nil) {
				t.Errorf("first loss should be recorded without blocking the area: %+v", sample)
			}
			now = now.Add(30 * time.Minute)
		}
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		e.pets.Battle = slot
		sample := e.aiActor.resident.training.known[area.Index]
		if sample.UnsafeLoadout == nil || !w.residentRecentTrainingDanger(e, sample) {
			t.Fatalf("repeat pet losses should make the recovered build avoid the area: %+v", sample)
		}
		e.char.Level++
		if !w.residentRecentTrainingDanger(e, sample) {
			t.Error("an extra level without meaningful improvements should not clear the pet danger")
		}
		e.char.Tgh += 30
		if w.residentRecentTrainingDanger(e, sample) {
			t.Error("a meaningful defensive upgrade should allow reassessment")
		}
	})
}

func TestResidentTrainingApproachEncounter(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		e.aiActor.goal, e.aiActor.resident.intent.Goal = "前往练级点 (31,89)", "train"
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 52, HP: 456, MaxHP: 456, Atk: 150, Def: 500, Quick: 1}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		ft.room.practiceArea = &data.EncountArea{Floor: e.floor, Index: 1}
		ft.trainingApproach = &data.EncountArea{Floor: e.floor, Index: 2}
		if !w.residentEscapesWildEncounter(e, ft) {
			t.Error("fought on the way to another area")
		}
		ft.room.pvp = true
		if w.residentEscapesWildEncounter(e, ft) {
			t.Error("applied travel policy to pvp")
		}
		ft.room.pvp = false
		ft.trainingApproach = ft.room.practiceArea
		player := ft.b.F[ft.slot]
		if w.residentEscapesWildEncounter(e, ft) || !w.residentTrainingNeedsWithdrawal(e, player, player.HP, 5, -1, foe.Slot, false) {
			t.Error("arrival step must assess danger like training, not automatically flee")
		}
		ft.trainingApproach = nil
		if w.residentEscapesWildEncounter(e, ft) || w.residentTrainingNeedsWithdrawal(e, player, player.HP, 5, -1, foe.Slot, false) {
			t.Error("stale display goal affected an unrelated battle")
		}
	})
}

func TestResidentTrainingApproachFirstStep(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.rnd = rand.New(rand.NewPCG(1729, 33))
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 300, 356, 178)
		w.Rules.EncounterRate, e.cep, e.stepTokens = 1000, 120, 2
		for _, move := range MOVE {
			goal := aiWaypoint{x: e.x + move[0], y: e.y + move[1]}
			area := g.Battle.AreaAt(e.floor, goal.x, goal.y)
			if area == nil || !w.residentWalkable(e, goal.x, goal.y) {
				continue
			}
			spot := residentLowerSpot{area: area.Index, floor: e.floor, anchor: goal}
			if !w.runResidentTrainingCandidate(e, &e.aiActor.resident.waitCap, spot, w.now()) {
				continue
			}
			if e.fight == nil || e.fight.trainingApproach != area {
				t.Errorf("first local step did not bind the encounter to area %d at %d,%d", area.Index, e.x, e.y)
			}
			return
		}
		t.Error("no reachable adjacent training tile")
	})
}
