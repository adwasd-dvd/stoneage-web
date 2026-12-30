package world

import (
	"encoding/json"
	"maps"
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestResidentGenouRetry2703(t *testing.T) {
	t.Run("expiry_clears_protection_not_same_build_and_reload_keeps_scope", func(t *testing.T) {
		w, _, _ := setup(t)
		completed := false
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			start := *clock
			plan := activityPlanByID(t, genouQuestID)
			var guard *entity
			for _, stage := range plan.Stage {
				if stage.Target.Floor == 11208 && stage.Target.Action == "battle" {
					guard = w.residentActivityGuard(stage.Target, true)
					break
				}
			}
			if genouRetryGuard(guard) != 11208 {
				t.Fatal("real guard data missing")
			}
			before := w.residentTrainingLoadout(e)
			ft := &fight{room: &battleRoom{npc: guard, members: []*entity{e}}, initialTrainingLoadout: &before}
			w.noteGenouGuardOutcome(e, ft, "escape")
			if len(r.genouGuardLosses) != 0 {
				t.Fatal("escape is not a recorded defeat")
			}
			w.noteGenouGuardOutcome(e, ft, "lose")
			cash, bag := e.char.Gold, e.inv.String()
			raw, err := json.Marshal(aiActorSave{GenouGuardLosses: validGenouLosses(r.genouGuardLosses, e.char.ID, e.char.Trans, start)})
			if err != nil {
				t.Fatal(err)
			}
			saved := aiActorSave{}
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			if len(saved.GenouGuardLosses) != 1 || len(validGenouLosses(saved.GenouGuardLosses, e.char.ID+1, e.char.Trans, start)) != 0 {
				t.Fatal("negative evidence must survive same life only")
			}
			r.genouGuardLosses = validGenouLosses(saved.GenouGuardLosses, e.char.ID, e.char.Trans, start)
			for _, sec := range []int{1499, 1500, 1501} {
				*clock = start.Add(time.Duration(sec) * time.Second)
				if why := w.genouPaidRetryBlock(e); why == "" {
					t.Fatalf("same formation admitted after %d seconds", sec)
				}
				if w.genouResumeCooling(e, residentBid{Quest: genouQuestID}, *clock) != (sec < 1500) {
					t.Fatalf("wrong protection boundary at %d", sec)
				}
			}
			// Change identity without improving derived combat stats; do not
			// conflate same pet/slot/level with the actual opening build.
			slot := e.pets.Battle
			oldPet := w.petAt(e, slot)
			if oldPet == nil {
				t.Fatal("fixture requires a selected battle pet")
			}
			other := *oldPet
			other.FreeName = "new-name-same-power"
			e.pets.Pets[slot] = &other
			if w.genouPaidRetryBlock(e) == "" {
				t.Fatal("identity alone unlocked payment")
			}
			e.pets.Pets[slot] = oldPet
			if w.genouPaidRetryBlock(e) == "" {
				t.Fatal("putting the original pet back unlocked payment")
			}
			*clock = start.Add(residentScriptFailMemory)
			if w.genouPaidRetryBlock(e) != "" || len(validGenouLosses(saved.GenouGuardLosses, e.char.ID, e.char.Trans, *clock)) != 0 || cash != e.char.Gold || bag != e.inv.String() {
				t.Fatal("expired evidence changed assets or still blocked the new decision")
			}
			completed = true
		})
		if !completed || w.Panics() != 0 {
			t.Fatalf("World.Do did not complete: panics=%d", w.Panics())
		}
	})

	t.Run("learned_tactic_requires_a_real_safe_extra_knockout", func(t *testing.T) {
		skill := &data.Skill{ID: 541, Field: 1, Func: "PETSKILL_WildViolentAttack", Option: "攻%+100 防%-35 回避30", Target: data.MagicTargetOtherWithoutMyself}
		b := battle.New(rand.New(rand.NewPCG(3, 9)))
		owner := &battle.Fighter{Player: true, Slot: 0, Quick: 150, Atk: 85, Def: 80, HP: 600, MaxHP: 600, Weapon: -1}
		pet := &battle.Fighter{Pet: true, Slot: 5, Quick: 155, Atk: 140, Def: 90, HP: 500, MaxHP: 500, Weapon: -1, Loyalty: 100}
		// EstimateNormalHit requires a living defender, before the calculated HP is set.
		foe := &battle.Fighter{Slot: 15, Quick: 10, Atk: 20, Def: 75, HP: 1, MaxHP: 1, Weapon: -1}
		for _, f := range []*battle.Fighter{owner, pet, foe} {
			b.Add(f)
		}
		for slot := battle.SideOffset; slot < len(b.F); slot++ {
			if slot != foe.Slot {
				b.Add(&battle.Fighter{Slot: slot, Quick: 10, Atk: 22, HP: 800, MaxHP: 800})
			}
		}
		ft := &fight{b: b}
		stance := pet.EstimatePhysicalStance(skill)
		normal := b.EstimateNormalHit(owner, foe) + b.EstimateNormalHit(pet, foe)
		withSkill := b.EstimateNormalHit(owner, foe) + b.EstimateNormalHit(&stance, foe)/10*7
		foe.HP, foe.MaxHP = normal+1, normal+1
		if withSkill < foe.HP {
			t.Fatalf("fixture had no genuine damage margin: normal=%d skill=%d HP=%d", normal, withSkill, foe.HP)
		}
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("unlearned tactic used")
		}
		pet.Skills[0] = skill
		if genouFinishingSkill(ft, pet, foe.Slot) != skill {
			t.Fatal("the faster safe knockout was ignored")
		}
		foe.HP = normal
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("overkill counted as improvement")
		}
		foe.HP = normal + 1
		pet.Loyalty = 69
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("unreliable tactic accepted")
		}
		pet.Loyalty = 100
		foe.Quick = 200
		if genouFinishingSkill(ft, pet, foe.Slot) != nil {
			t.Fatal("tactic cannot guarantee acting before a faster enemy")
		}
		foe.Quick = 10

		w, _, _ := setup(t)
		completed := false
		w.Do(func() {
			e, now, _ := ledgerResident(t, w, "on")
			w.aiActors.adaptiveTraining = true
			for _, s := range activityPlanByID(t, genouQuestID).Stage {
				if s.Target.Action == "battle" && s.Target.Floor == 11208 {
					ft.room = &battleRoom{b: b, npc: w.residentActivityGuard(s.Target, true), members: []*entity{e}}
					break
				}
			}
			if ft.room == nil || genouRetryGuard(ft.room.npc) != 11208 || b.AutoAttackTarget(0) != foe.Slot {
				t.Fatal("fixture requires the Genou guard encounter and intended opening target")
			}
			e.fight, e.floor, ft.pet = ft, 11208, e.pets.Battle
			e.aiActor.resident.genouGuardLosses = map[int]genouGuardLoss{11208: {Life: e.char.ID, Rebirth: e.char.Trans, At: *now}}
			for _, tc := range []struct{ learned, fastEnough, sameLoss, want bool }{
				{false, true, false, false}, {true, true, false, true},
				{true, false, false, false}, {true, true, true, false},
			} {
				pet.Skills[0] = nil
				if tc.learned {
					pet.Skills[0] = skill
				}
				foe.Quick = 10
				if !tc.fastEnough {
					foe.Quick = 200
				}
				loss := e.aiActor.resident.genouGuardLosses[11208]
				loss.Skill = 0
				if tc.sameLoss {
					loss.Skill = 541
				}
				e.aiActor.resident.genouGuardLosses[11208] = loss
				ft.cmd, ft.petCmd = nil, nil
				w.aiBattleCommands(e)
				if ft.cmd == nil || ft.cmd.Kind != battle.Attack || ft.cmd.Target != foe.Slot ||
					ft.petCmd == nil || ft.petCmd.Kind != battle.Attack || ft.petCmd.Target != foe.Slot ||
					(ft.petCmd.Skill == skill) != tc.want {
					t.Fatalf("opening %+v: owner=%+v pet=%+v", tc, ft.cmd, ft.petCmd)
				}
			}
			e.fight = nil
			completed = true
		})
		if !completed || w.Panics() != 0 {
			t.Fatalf("World.Do did not complete: panics=%d", w.Panics())
		}
	})

	for _, tc := range []struct {
		name             string
		supply, oldSkill bool
	}{
		{name: "paid_at_native_counter_no_541_then_loss_blocks_repeat"},
		{name: "paid_at_supply_counter_no_541_then_loss_blocks_repeat", supply: true},
		{name: "old_541_held_ticket_no_541_then_loss_blocks_repeat", oldSkill: true},
	} {
		t.Run(tc.name, func(t *testing.T) { checkGenouTacticFare2703(t, tc.supply, tc.oldSkill) })
	}

	for _, tc := range []struct {
		name                          string
		floor                         int
		held, supply, oldSkill, spent bool
	}{
		{name: "held_ticket_weaker_pet_does_not_lower_loss_baseline", floor: 11208, held: true},
		{name: "native_paid_main_pet_then_weaker_opener_blocks_repeat", floor: 11208},
		{name: "shared_paid_stronger_build_keeps_old_541_after_weaker_opener", floor: 11214, supply: true, oldSkill: true},
		{name: "truly_stronger_than_paid_build_charges_once_after_weaker_opener", floor: 11214, supply: true, spent: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkGenouTwoPetFare2703(t, tc.floor, tc.held, tc.supply, tc.oldSkill, tc.spent, "")
		})
	}

	for _, name := range []string{
		"native_first", "shared_first", "cross_floor_after_win", "paused_resume_after_guard_hold",
		"injured_main_native_checkout", "injured_main_shared_checkout",
		"injured_mount_native_checkout", "injured_mount_shared_checkout",
		"mount_temporarily_fights_at_checkout", "injured_pair_third_pet_at_checkout",
		"wounded_mount_replaced_at_checkout", "wounded_pair_replaced_at_checkout",
		"former_fighter_rides_then_falls", "former_fighter_rides_then_reviews",
		"mount_wounded_before_fighter", "fighter_wounded_before_mount",
		"mount_wounded_before_fighter_then_fall", "fighter_wounded_before_mount_then_fall",
		"same_battle_wounds_ration_heals_fighter", "mount_first_wounds_ration_heals_fighter",
		"partial_mount_treatment_invalidates_only_mount_wound",
	} {
		t.Run(name, func(t *testing.T) {
			checkGenouTwoPetFare2703(t, 11208, false, false, false, false, name)
		})
	}
	t.Run("protected_resume_keeps_attempt_step_and_deadline_untouched", func(t *testing.T) {
		w, _, _ := setup(t)
		completed := false
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			program := &activities.Script{ID: "2703-genou", Category: "任务", Title: "玄黄洞窟", Code: [][]string{{"activity", genouQuestID}}}
			w.aiActors.activityScripts = map[string]*activities.Script{genouQuestID: program}
			w.aiActors.scripts[program.ID] = program
			bid := residentBid{Goal: "quest", Quest: genouQuestID, Script: program.ID}
			l := w.ensureResidentWorkLedger(e)
			res := &residentWorkResume{Bid: bid, Key: residentBidWorkKey(bid), Deadline: clock.Add(time.Hour), Tries: 1}
			l.Resume = res
			until := clock.Add(time.Duration(1500) * time.Second)
			r.nativeRouteFees = map[string]time.Time{genouDeathHoldKey: until}
			cp := w.newScriptCheckpoint(e, program.ID, program.Title, 7)
			cp.Resident = &residentScriptResume{ActivityID: genouQuestID, EntryRebirth: e.char.Trans,
				GenouStep: &genouStepCheckpoint{Life: e.char.ID, Stage: 2, Flags: genouStepFlags(e)}, Frames: []scriptCheckpointFrame{{Script: program.ID, PC: 0}}}
			r.scriptCheckpoint = cp
			cash, inv, deadline := e.char.Gold, e.inv.String(), res.Deadline
			*clock = until.Add(-time.Second)
			if why, wait := w.residentCheckpointProblem(e, cp); why != "" || !wait {
				t.Fatalf("the original checkpoint should wait, got %q wait=%t", why, wait)
			}
			w.applyResidentWorkResume(e, l, *clock)
			if l.Resume != res || r.scriptCheckpoint != cp || cp.Step != 7 || res.Tries != 1 || !res.NextTry.IsZero() ||
				!res.Deadline.Equal(deadline) || cash != e.char.Gold || inv != e.inv.String() || w.residentWorkResumePending(e) {
				t.Fatal("protection changed the checkpoint, attempts, deadline, or holdings")
			}
			cp.Resident.GenouStep.Life++
			if why, wait := w.residentCheckpointProblem(e, cp); why == "" || wait {
				t.Fatal("other-life checkpoint must be recognized as stale even during protection")
			}
			completed = true
		})
		if !completed || w.Panics() != 0 {
			t.Fatalf("World.Do did not complete: panics=%d", w.Panics())
		}
	})
}

// Keep the real ten-slot NPC and ticket shop. Pin the combat inputs so the
// ordinary opening leaves a live target but the discounted 541 opening does not.
// The preceding subtest separately checks the native command safety criteria.
func checkGenouTacticFare2703(t *testing.T, supply, oldSkill bool) {
	base := testWorldGame(t)
	g, bd := *base, *base.Battle
	g.Battle = &bd
	bd.Enemies, bd.Temps = maps.Clone(bd.Enemies), maps.Clone(bd.Temps)
	w, _, _ := setupWithGame(t, &g)
	completed := false
	w.Do(func() {
		e, clock, _ := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		w.aiActors.adaptiveTraining = true
		e.char.Level, e.char.Hometown, e.char.Elder = 104, 1, -1
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 45, 85, 160, 110
		e.char.Earth, e.char.Water, e.char.Fire, e.char.Wind = 0, 0, 0, 0
		e.char.Gold = 100000
		e.setEventDone(4)
		e.inv = &inventory{}
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil || !villagePhysicalSkill(bd.Skills[541]) {
			t.Fatal("fixture requires a selected pet and the original 541")
		}
		pet.Level, pet.VariableAI = 104, 10000
		pet.Vital, pet.Str, pet.Tgh, pet.Dex = 18000, 9000, 12000, 11500
		pet.Attr, pet.Items = [4]int{}, nil
		e.pets.Ride = -1
		for slot := range e.pets.Pets {
			if slot != e.pets.Battle {
				e.pets.Pets[slot] = nil
			}
		}
		for i := range pet.Skills {
			pet.Skills[i] = -1
		}
		pet.Skills[0] = 541
		recover := func() {
			e.char.HP, e.char.MP = w.maxHPMP(e)
			pet.HP = w.petMaxHP(pet)
			r.returning = false
			r.nextPetQuest = time.Time{}
		}
		recover()
		plan := activityPlanByID(t, genouQuestID)
		const floor = 11208
		const ticket = "feather:1400"
		var guard *entity
		for _, stage := range plan.Stage {
			if stage.Target.Floor == floor && stage.Target.Action == "battle" {
				guard = w.residentActivityGuard(stage.Target, true)
				break
			}
		}
		if genouRetryGuard(guard) != floor {
			t.Fatal("fixture requires the native guard")
		}
		ids := enemyNo(guard.npc.Arg, 64)
		if len(ids) != 10 {
			t.Fatalf("fixture requires the original ten slots, found %d", len(ids))
		}
		const testTemp = -541
		// NewEnemy adds jitter to Base before multiplying by InitNum. Keep
		// that real path but make the HP band narrow and below the safe 541
		// total. With the old elemental starters the normal hit already killed
		// the chosen foe at the sweep's *minimum* pet strength.
		bd.Temps[testTemp] = &data.EnemyTemp{TempNo: testTemp, Name: "retry opponent", InitNum: 10, Base: [4]int{780, 4, 4, 4}}
		for _, id := range ids {
			n := data.Atoi(id)
			bd.Enemies[n] = &data.Enemy{ID: n, TempNo: testTemp, LvMin: 1, LvMax: 1}
		}
		foesFor := func(view *World) []*battle.Fighter {
			foes := view.npcEnemies(guard.npc.Arg)
			if len(foes) != 10 {
				t.Fatalf("fixture loaded %d enemies, want 10", len(foes))
			}
			for _, foe := range foes {
				if foe.Seed == nil || foe.Seed.TempNo != testTemp || foe.Level != 1 || foe.HP <= 0 || foe.HP != foe.MaxHP {
					t.Fatalf("fixture did not load the live controlled template at slot %d: HP=%d/%d level=%d", foe.Slot, foe.HP, foe.MaxHP, foe.Level)
				}
			}
			return foes
		}
		for seed := uint64(1); seed <= 3; seed++ {
			rng := rand.New(rand.NewPCG(floor, seed))
			view := &World{game: w.game, rnd: rng, Rules: w.Rules}
			b := battle.New(rng)
			owner := w.playerFighter(e, 0)
			petF := w.petFighter(e, e.pets.Battle, 5)
			b.Add(owner)
			b.Add(petF)
			for _, foe := range foesFor(view) {
				b.Add(foe)
			}
			target := b.AutoAttackTarget(0)
			if target < 0 {
				t.Fatal("fixture has no live opening target")
			}
			foe, skill := b.F[target], bd.Skills[541]
			ownerHit := b.EstimateNormalHit(owner, foe)
			normal := ownerHit + b.EstimateNormalHit(petF, foe)
			stance := petF.EstimatePhysicalStance(skill)
			withSkill := ownerHit + (b.EstimateNormalHit(&stance, foe)/10)*7
			if normal >= foe.HP || withSkill < foe.HP || genouFinishingSkill(&fight{b: b}, petF, target) != skill {
				t.Fatalf("fixture never established a genuine safe skill margin: seed=%d target=%d normal=%d skill=%d HP=%d initiative=%d/%d/%d petHP=%d/%d loyalty=%d", seed, target, normal, withSkill, foe.HP, owner.NormalInitiative(), petF.NormalInitiative(), foe.NormalInitiative(), petF.HP, petF.MaxHP, petF.Loyalty)
			}
		}
		if !w.genouImprovedSkillRetry(e, floor, 0) {
			t.Fatal("fixture never established a genuine safe skill margin in the live projection")
		}
		offer := w.residentFeatherOffer(e, e.floor, ticket, e.char.Gold)
		if offer.shop == nil || offer.good.price != 7500 {
			t.Fatal("fixture requires the actual counter and fare")
		}
		goal := residentCounter(offer.shop)
		x, y := e.x, e.y
		for _, dir := range w.aiResidentPath(e, goal) {
			x += MOVE[dir][0]
			y += MOVE[dir][1]
		}
		if !goal.reached(x, y) {
			t.Fatal("fixture could not reach the counter")
		}
		atCounter := func() { w.placeOnFloor(e, fishingVillage, x, y, 0) }
		lose := func(withPriorUse bool) {
			w.placeOnFloor(e, floor, guard.x, guard.y, 0)
			// The pet was fit at the counter but not on arrival. Let the real
			// command chooser decline 541, then force a deterministic defeat.
			pet.HP = w.petMaxHP(pet) / 2
			w.startBattleEncounter(e, foesFor(w), guard, func(string, []*entity) {}, nil)
			ft := e.fight
			if ft == nil || ft.b.Turn != 0 || ft.initialTrainingLoadout == nil || ft.b.F[5] == nil {
				t.Fatal("fixture needs a live opening state")
			}
			w.aiBattleCommands(e)
			if ft.petCmd == nil || ft.petCmd.Skill != nil && ft.petCmd.Skill.ID == 541 {
				t.Fatal("unfit pet must choose a real command other than 541")
			}
			if withPriorUse {
				ft.genouUsedSkill = 541 // seed an earlier observed use, not this opener
			}
			ft.b.F[ft.slot].HP, ft.b.F[5].HP = 0, 0
			w.endBattle(ft.room, 1)
			*clock = clock.Add(1500 * time.Second)
			recover()
			atCounter()
		}
		checkout := func(budget int) int {
			task := &playerAssistTask{goldRemaining: budget, care: &playerAssistCare{kind: careSupply, circuit: r.circuit,
				supply: &playerAssistSupply{lines: []supplyLine{{category: supplyItem, shop: offer.shop,
					good: offer.good, count: 1, item: activities.ContractItem{Name: ticket}, need: 2, genouRetryFare: true}}}}}
			e.assistTask = task
			w.stepCareSupply(e, task)
			e.assistTask = nil
			return task.care.supply.spent
		}

		lose(oldSkill)
		w.addItem(e.inv, w.newItem(offer.good.def))
		cash := e.char.Gold
		if oldSkill {
			if r.genouGuardLosses[floor].Skill != 541 || w.genouPaidRetryBlock(e) == "" {
				t.Fatal("fixture requires recorded prior 541 and a blocked paid fare")
			}
			w.addItem(e.inv, w.newItem(offer.good.def)) // existing ticket, not a new debit
		} else {
			why, fare := w.genouPaidRetryQuote(e)
			mask := fare.tacticFloors
			if why != "" || mask != 1 || r.genouGuardLosses[floor].TacticFarePaid {
				t.Fatalf("qualification must be projected but read-only: why=%q mask=%d", why, mask)
			}
			if checkout(offer.good.price-1) != 0 || e.char.Gold != cash || w.residentQuestFeatherCount(e, ticket) != 1 || r.genouGuardLosses[floor].TacticFarePaid {
				t.Fatal("unfunded checkout spent a fare, created a ticket, or marked paid")
			}
			if supply {
				if spent := checkout(offer.good.price); spent != offer.good.price {
					t.Fatalf("shared checkout spent %d", spent)
				}
			} else if !w.stepResidentQuestTravel(e, plan) {
				t.Fatal("native counter rejected the qualified tactic")
			}
			loss := r.genouGuardLosses[floor]
			if cash-e.char.Gold != offer.good.price || !loss.TacticFarePaid || loss.Skill != 0 || loss.TacticSpent {
				t.Fatalf("one real fare, not a skill use, must be recorded: %+v", loss)
			}
		}
		if w.residentQuestFeatherCount(e, ticket) != 2 || !w.residentScriptUseItem(e, []string{ticket}) ||
			e.floor != plan.StartFeather || w.residentQuestFeatherCount(e, ticket) != 1 {
			t.Fatal("held ticket must fund exactly one actual departure")
		}
		lose(false)
		loss := r.genouGuardLosses[floor]
		if oldSkill && loss.Skill != 541 || !oldSkill && (loss.Skill != 0 || !loss.TacticSpent || loss.TacticFarePaid) {
			t.Fatalf("same-build loss reopened or fabricated a skill opportunity: %+v", loss)
		}
		// Verify the existing save payload keeps the evidence scoped by life,
		// rebirth and floor. This is serialization, not an offline-world replay.
		raw, err := json.Marshal(w.aiActorSnapshot(e, e.char))
		if err != nil {
			t.Fatal(err)
		}
		var saved aiActorSave
		if err := json.Unmarshal(raw, &saved); err != nil {
			t.Fatal(err)
		}
		r.genouGuardLosses = validGenouLosses(saved.GenouGuardLosses, e.char.ID, e.char.Trans, *clock)
		if len(r.genouGuardLosses) != 1 || len(validGenouLosses(saved.GenouGuardLosses, e.char.ID, e.char.Trans+1, *clock)) != 0 {
			t.Fatal("evidence must survive save only for the same life and rebirth")
		}
		cash, bag := e.char.Gold, e.inv.String()
		for _, elapsed := range []time.Duration{0, time.Second} {
			*clock = clock.Add(elapsed)
			if clock.Before(r.nativeRouteFees[genouDeathHoldKey]) || !w.genouImprovedSkillRetry(e, floor, 0) ||
				w.genouPaidRetryBlock(e) == "" || w.stepResidentQuestTravel(e, plan) ||
				checkout(offer.good.price) != 0 || e.char.Gold != cash || e.inv.String() != bag {
				t.Fatalf("still-projectable 541 enabled another purchase at protection expiry + %s", elapsed)
			}
		}
		e.char.Str += 300
		pet.Str += 12000
		recover()
		if !w.residentTrainingLoadout(e).saferForPaidRetry(loss.Build) || w.genouPaidRetryBlock(e) != "" ||
			!w.stepResidentQuestTravel(e, plan) || cash-e.char.Gold != offer.good.price || w.residentQuestFeatherCount(e, ticket) != 2 {
			t.Fatal("real improvement did not open exactly one new payment")
		}
		completed = true
	})
	if !completed || w.Panics() != 0 {
		t.Fatalf("tactic fare regression did not complete: panics=%d", w.Panics())
	}
}

// Counter -> held ticket -> real solo opening and pet choice -> deterministic
// defeat. Restore health between trips without changing the resident's stats.
func checkGenouTwoPetFare2703(t *testing.T, floor int, held, supply, oldSkill, oldSpent bool, paidCase string) {
	t.Helper()
	checkGenouTwoPetFareWithRestart2703(t, floor, held, supply, oldSkill, oldSpent, paidCase, nil)
}

func checkGenouTwoPetFareWithRestart2703(t *testing.T, floor int, held, supply, oldSkill, oldSpent bool, paidCase string, restart *genouGuardRestartCase2703) {
	t.Helper()
	injuredAtCheckout := paidCase == "injured_main_native_checkout" || paidCase == "injured_main_shared_checkout"
	injuredMountAtCheckout := paidCase == "injured_mount_native_checkout" || paidCase == "injured_mount_shared_checkout"
	doubleInjury := paidCase == "injured_pair_third_pet_at_checkout"
	restoredPair := paidCase == "mount_temporarily_fights_at_checkout" || doubleInjury
	mountedPairReplaced := paidCase == "wounded_pair_replaced_at_checkout"
	formerFalls := paidCase == "former_fighter_rides_then_falls"
	roleSwap := formerFalls || paidCase == "former_fighter_rides_then_reviews"
	mountFirstFalls, fighterFirstFalls := paidCase == "mount_wounded_before_fighter_then_fall", paidCase == "fighter_wounded_before_mount_then_fall"
	falls := formerFalls || mountFirstFalls || fighterFirstFalls
	rationSplit := paidCase == "mount_first_wounds_ration_heals_fighter"
	rationFighter := rationSplit || paidCase == "same_battle_wounds_ration_heals_fighter"
	rationMount := paidCase == "partial_mount_treatment_invalidates_only_mount_wound"
	mountFirst := mountFirstFalls || paidCase == "mount_wounded_before_fighter" || rationSplit
	fighterFirst := fighterFirstFalls || paidCase == "fighter_wounded_before_mount"
	splitInjury := mountFirst || fighterFirst
	replaceFighter := mountedPairReplaced || splitInjury && !rationFighter
	mountedSubstitute := paidCase == "wounded_mount_replaced_at_checkout" || mountedPairReplaced || roleSwap || splitInjury || rationFighter || rationMount
	sharedFirst := paidCase == "shared_first" || paidCase == "injured_main_shared_checkout" || paidCase == "injured_mount_shared_checkout" ||
		doubleInjury || mountedPairReplaced || paidCase == "former_fighter_rides_then_reviews" || fighterFirst || rationSplit
	w, _, _ := setup(t)
	completed := false
	var snapshot genouGuardRestartSnapshot2703
	w.Do(func() {
		e, clock, _ := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		w.aiActors.adaptiveTraining = true
		e.char.Level, e.char.Hometown, e.char.Elder, e.char.Gold = 104, 1, -1, 100000
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 45, 85, 160, 110
		e.setEventDone(4)
		e.inv = &inventory{}
		main := w.petAt(e, e.pets.Battle)
		if main == nil {
			t.Fatal("fixture needs the resident's battle pet")
		}
		if restoredPair || mountedSubstitute {
			// Use the real starter rather than editing its species to deny riding.
			main = w.petFromEnemy(w.game.Battle.Enemies[1])
			main.Owner = e.char.ID
		}
		main.Level, main.VariableAI = 104, 10000
		main.Vital, main.Str, main.Tgh, main.Dex = 22000, 18800, 18000, 11000
		main.Items = nil
		for i := range main.Skills {
			main.Skills[i] = -1
		}
		reserve := *main
		reserve.FreeName = "weaker reserve"
		// A living main at 1 HP still has 25% of its score. The
		// reserve must clear 115% of that score even after two
		// upgrades, while remaining weaker than the healed main.
		reserve.Vital, reserve.Str, reserve.Tgh, reserve.Dex = 12000, 10500, 10000, 6500
		for i := range e.pets.Pets {
			e.pets.Pets[i] = nil
		}
		e.pets.Pets[0], e.pets.Pets[1] = main, &reserve
		e.pets.Battle, e.pets.Ride, e.pets.Standby = 0, -1, 0

		plan := activityPlanByID(t, genouQuestID)
		const ticket = "feather:1400"
		offer := w.residentFeatherOffer(e, e.floor, ticket, e.char.Gold)
		if offer.shop == nil || offer.good.price != 7500 {
			t.Fatal("fixture needs the actual Genou departure ticket and price")
		}
		goal := residentCounter(offer.shop)
		x, y := e.x, e.y
		for _, dir := range w.aiResidentPath(e, goal) {
			x += MOVE[dir][0]
			y += MOVE[dir][1]
		}
		if !goal.reached(x, y) {
			t.Fatal("fixture cannot reach the actual counter")
		}
		guardAt := func(floor int) *entity {
			for _, stage := range plan.Stage {
				if stage.Target.Floor == floor && stage.Target.Action == "battle" {
					guard := w.residentActivityGuard(stage.Target, true)
					if genouRetryGuard(guard) == floor {
						return guard
					}
				}
			}
			t.Fatalf("fixture needs the actual guard at floor %d", floor)
			return nil
		}
		count := func() int { return w.residentQuestFeatherCount(e, ticket) }
		paidBattleSlot, paidRideSlot := 0, 3
		recover := func() {
			w.placeOnFloor(e, fishingVillage, x, y, 0)
			e.char.HP, e.char.MP = w.maxHPMP(e)
			if injuredAtCheckout || injuredMountAtCheckout || restoredPair || mountedSubstitute {
				w.healPets(e)
			} else {
				main.HP, reserve.HP = w.petMaxHP(main), w.petMaxHP(&reserve)
			}
			r.returning, r.nextPetQuest = false, time.Time{}
			reviewSubstitute := mountedSubstitute && !falls && !r.genouGuardLosses[floor].At.IsZero()
			reselectOnFoot := falls && !r.genouGuardLosses[floor].At.IsZero()
			reviewAt := r.nextMountReview
			if reselectOnFoot && e.pets.Ride != -1 {
				t.Fatal("the fall must already have removed the mount before the native selector runs")
			}
			if reviewSubstitute && (e.pets.Ride != paidRideSlot || clock.Before(r.nextMountReview) || w.deferHeroBagClinicLineupReview(e)) {
				t.Fatal("post-treatment review must compare with a still-mounted healthy substitute")
			}
			if paidBattleSlot != 0 || reviewSubstitute {
				w.maintainAIActorMount(e) // normal scheduler order
			}
			if reviewSubstitute && !r.nextMountReview.Equal(clock.Add(30*time.Second)) {
				t.Fatal("the replacement must use the real timed mount review, not auto-mount from on foot")
			}
			if reselectOnFoot && !r.nextMountReview.Equal(reviewAt) {
				t.Fatal("remounting after a fall must not go through the timed review")
			}
			w.improveResidentBattlePet(e)
			if w.petAt(e, e.pets.Battle) != main {
				t.Fatal("recovered main pet was not chosen by the native selector")
			}
			if injuredMountAtCheckout {
				w.maintainAIActorMount(e)
			}
		}
		settle := func(floor int, weak, win bool) residentTrainingLoadout {
			guard := guardAt(floor)
			w.placeOnFloor(e, floor, guard.x, guard.y, 0)
			wantSlot := paidBattleSlot
			if weak {
				main.HP, wantSlot = 1, 1
			}
			foes := w.npcEnemies(guard.npc.Arg)
			if len(foes) != 10 {
				t.Fatalf("real guard formation has %d enemies; want 10", len(foes))
			}
			w.startBattleEncounter(e, foes, guard, func(string, []*entity) {}, nil)
			ft := e.fight
			if ft == nil || ft.pet != wantSlot || e.pets.Battle != wantSlot ||
				ft.b.F[5] == nil || !ft.b.F[5].Alive() || ft.initialTrainingLoadout == nil ||
				weak && (main.HP != 1 || reserve.HP*4 < 3*w.petMaxHP(&reserve)) {
				t.Fatal("real solo opening did not use the expected healthy battle pet")
			}
			build := *ft.initialTrainingLoadout
			if build != w.residentTrainingLoadout(e) || build.PetAttack == 0 || ft.genouUsedSkill != 0 {
				t.Fatalf("opening did not snapshot the actual selected pet: %+v", build)
			}
			if (injuredMountAtCheckout || restoredPair) && ft.b.F[ft.slot].Ride != nil {
				t.Fatal("the real guard opening must be on foot with the injured mount unused")
			}
			if mountedSubstitute {
				rider := ft.b.F[ft.slot].Ride
				if e.pets.Ride != paidRideSlot || rider == nil || rider.HP != w.petMaxHP(e.pets.Pets[paidRideSlot]) {
					t.Fatal("the guard must open with the healthy substitute actually mounted")
				}
			}
			cash, tickets := e.char.Gold, count()
			if win {
				// Drive settlement deterministically without assigning XP to a
				// last hit or changing the paid pet's stats. Leave it at 1 HP.
				w.Rules.BattleGold = 0
				for _, foe := range ft.b.F[battle.SideOffset:] {
					if foe != nil {
						foe.HP = 0
					}
				}
				ft.b.F[5].HP = 1
				w.endBattle(ft.room, 0)
				if _, exists := r.genouGuardLosses[floor]; exists || e.fight != nil || main.HP != 1 {
					t.Fatal("real win did not clear the guard loss and leave the paid main injured")
				}
			} else {
				ft.b.F[ft.slot].HP, ft.b.F[5].HP = 0, 0
				paidRider := w.petAt(e, paidRideSlot)
				if falls {
					rider := ft.b.F[ft.slot].Ride
					rider.HP, rider.Fell = 0, true // inject battle outcome, not the dismount or role change
				}
				w.endBattle(ft.room, 1)
				if falls && (e.pets.Ride != -1 || paidRider.HP != 1) {
					t.Fatal("guard settlement did not write the fall and the actual substitute rider's injury back")
				}
				if loss := r.genouGuardLosses[floor]; loss.At != *clock || e.fight != nil {
					t.Fatal("real battle settlement did not record this defeat")
				}
				if restart == nil {
					if paidCase != "paused_resume_after_guard_hold" {
						*clock = clock.Add(residentScriptDeathHold)
					}
					recover()
				}
			}
			if cash != e.char.Gold || tickets != count() {
				t.Fatal("guard settlement changed the fare accounting")
			}
			return build
		}
		lose := func(weak bool) residentTrainingLoadout { return settle(floor, weak, false) }
		shared := func(budget int) int {
			task := &playerAssistTask{goldRemaining: budget, care: &playerAssistCare{kind: careSupply, circuit: r.circuit,
				supply: &playerAssistSupply{lines: []supplyLine{{category: supplyItem, shop: offer.shop,
					good: offer.good, count: 1, item: activities.ContractItem{Name: ticket}, need: 2, genouRetryFare: true}}}}}
			e.assistTask = task
			w.stepCareSupply(e, task)
			e.assistTask = nil
			return task.care.supply.spent
		}
		depart := func() {
			cash := e.char.Gold
			if count() != 2 || !w.residentScriptUseItem(e, []string{ticket}) || e.floor != plan.StartFeather ||
				count() != 1 || cash != e.char.Gold {
				t.Fatal("held ticket did not fund one real departure without a new debit")
			}
		}
		upgrade := func() {
			main.Str += 6000
			main.Tgh += 5500
			main.Vital += 6500
			recover()
		}
		pay := func(useShared bool) residentTrainingLoadout {
			cash, bag, before := e.char.Gold, e.inv.String(), r.genouGuardLosses[floor]
			current := w.residentTrainingLoadout(e)
			why, fare := w.genouPaidRetryQuote(e)
			if why != "" || count() != 1 || fare.improvedFloors == 0 || fare.tacticFloors != 0 ||
				!current.saferForPaidRetry(before.Build) || before != r.genouGuardLosses[floor] {
				t.Fatalf("expected a read-only quote based on real improvement: reason=%q basis=%+v", why, fare)
			}
			if shared(offer.good.price-1) != 0 || cash != e.char.Gold || bag != e.inv.String() || before != r.genouGuardLosses[floor] {
				t.Fatal("failed checkout changed cash, tickets or the paid build")
			}
			if useShared {
				if spent := shared(offer.good.price); spent != offer.good.price {
					t.Fatalf("shared counter spent %d, want %d", spent, offer.good.price)
				}
			} else if !w.stepResidentQuestTravel(e, plan) {
				t.Fatal("native counter failed to check out an improved build")
			}
			loss := r.genouGuardLosses[floor]
			if cash-e.char.Gold != offer.good.price || count() != 2 || loss.PaidBuild == nil || *loss.PaidBuild != current ||
				loss.Build != before.Build || loss.At != before.At || loss.Skill != before.Skill || loss.TacticSpent != before.TacticSpent || loss.TacticFarePaid {
				t.Fatalf("checkout did not record one real fare without rewriting loss or skill: %+v", loss)
			}
			return current
		}
		blockedAt := func(floor int, want residentTrainingLoadout, skill int) {
			cash, bag, loss := e.char.Gold, e.inv.String(), r.genouGuardLosses[floor]
			cooling := w.genouResumeCooling(e, residentBid{Quest: genouQuestID}, *clock)
			why := w.genouPaidRetryBlock(e)
			checkIntact := func(counter string) {
				if cash != e.char.Gold || bag != e.inv.String() || count() != 1 || loss != r.genouGuardLosses[floor] {
					t.Fatalf("%s: refused repeat changed cash, tickets or guard evidence", counter)
				}
			}
			if sharedFirst {
				if spent := shared(offer.good.price); spent != 0 {
					t.Fatalf("shared counter charged %d for the restored build", spent)
				}
				checkIntact("shared counter")
			}
			if w.stepResidentQuestTravel(e, plan) {
				t.Fatal("native counter accepted the restored build")
			}
			checkIntact("native counter")
			if !sharedFirst {
				if spent := shared(offer.good.price); spent != 0 {
					t.Fatalf("shared counter charged %d for the restored build", spent)
				}
				checkIntact("shared counter")
			}
			if cooling || why == "" || loss.Build != want || loss.PaidBuild != nil || loss.Skill != skill || loss.TacticSpent != oldSpent {
				t.Fatalf("bad retry evidence after protection: loss=%+v expected=%+v reason=%q", loss, want, why)
			}
		}

		recover()
		if paidCase == "paused_resume_after_guard_hold" {
			program := &activities.Script{ID: "2703-genou-resume", Title: plan.Title, Category: "任务", Code: [][]string{{"activity", genouQuestID}}}
			w.aiActors.scripts[program.ID] = program
			w.aiActors.activityScripts = map[string]*activities.Script{genouQuestID: program}
			w.startResidentScript(e, program)
			lose(false)
			if r.script == nil || r.script.deaths == 0 || w.suspendResidentScript(e, "真实战败不应存档") || r.scriptCheckpoint != nil {
				t.Fatal("an active run that really lost a guard battle must not create a checkpoint")
			}
			w.stepResidentScript(e) // ordinary death exit, not the script to be resumed
			until := r.nativeRouteFees[genouDeathHoldKey]
			if r.script != nil || r.scriptCheckpoint != nil || until != clock.Add(residentScriptDeathHold) {
				t.Fatal("the lost run must end and leave only the real guard hold")
			}
			recover()
			// Stage fixture for a separate, safe pause: the next native leg
			// needs the held second feather. Never invent a checkpoint from loss.
			e.setEventNow(plan.RepeatTripAfter)
			w.addItem(e.inv, w.newItem(offer.good.def))
			step, ok := w.residentActivityStep(e, plan)
			if !ok || step.Blocked != "" || step.Target.Action != "feather" || step.Target.To != plan.StartFeather {
				t.Fatalf("fixture requires the native second flight, got %+v", step)
			}
			stamp := genouCheckpointStep(e, plan, step)
			w.startResidentScript(e, program)
			paused := r.script
			if paused == nil || !w.suspendResidentScript(e, "保留可继续的原步") {
				t.Fatal("fixture did not pause a real running native script")
			}
			cp := r.scriptCheckpoint
			if cp == nil || r.script != nil || cp.Resident == nil || cp.Resident.GenouStep == nil || *cp.Resident.GenouStep != stamp ||
				len(cp.Resident.Frames) != 1 || cp.Resident.Frames[0].Script != program.ID || cp.Resident.Frames[0].PC != paused.pc {
				t.Fatal("pause did not capture the same interpreter frame and full native step")
			}
			cash, bag := e.char.Gold, e.inv.String()
			*clock = until.Add(-time.Second)
			if w.resumeResidentScript(e) || r.script != nil || r.scriptCheckpoint != cp || e.char.Gold != cash || e.inv.String() != bag {
				t.Fatal("protection must keep the real checkpoint and assets untouched")
			}
			*clock = until
			if why, wait := w.residentCheckpointProblem(e, cp); why != "" || wait {
				t.Fatalf("same native step should be valid at expiry, got %q wait=%t", why, wait)
			}
			if !w.resumeResidentScript(e) || r.script == nil || r.script.resumed != cp || r.script.pc != paused.pc ||
				r.script.entryID != program.ID || r.scriptCheckpoint != nil || e.char.Gold != cash || e.inv.String() != bag {
				t.Fatal("expiry must resume the exact frame without purchasing")
			}
			if !w.stepResidentScript(e) || e.floor != plan.StartFeather || count() != 0 || e.char.Gold != cash {
				t.Fatal("resumed native step must actually land using the held ticket, with no new charge")
			}
			completed = true
			return
		}
		if mountedSubstitute {
			if w.game.Ride == nil {
				t.Fatal("fixture needs the actual riding catalogue")
			}
			e.char.Sprite, e.char.Charm = 100005, 100
			e.pets.LearnRide = RidePetLevel
			enemy := w.aiActorMountEnemy(e)
			if enemy == 0 || w.rideInfo(e, main) == "ok" {
				t.Fatal("fixture needs two real rideable individuals and a non-rideable fighter")
			}
			original := w.petFromEnemy(w.game.Battle.Enemies[enemy])
			original.Owner, original.Level, original.VariableAI = e.char.ID, 104, 10000
			original.Vital, original.Str, original.Tgh, original.Dex = 15000, 14500, 15500, 11000
			original.Items = nil
			for i := range original.Skills {
				original.Skills[i] = -1
			}
			substitute := *original
			substitute.Vital, substitute.Str, substitute.Tgh, substitute.Dex = 6500, 6600, 6200, 6000
			irrelevant := *original // an injured same-species reserve is not the original rider
			irrelevant.HP = 1
			if replaceFighter {
				irrelevant = substitute // even a healthy compatible reserve is not evidence
			} else if !roleSwap {
				e.pets.Pets[1] = nil
			}
			e.pets.Pets[2], e.pets.Pets[3], e.pets.Pets[4] = original, &substitute, &irrelevant
			if rationFighter || rationMount {
				e.pets.Pets[4] = nil // only A, B and C; no healthy fourth escort
			}
			if roleSwap {
				// A and B are the only rideable pets. With B injured, the
				// native backup branch can mount A only by letting D fight.
				fighter := *original
				main = &fighter
				e.pets.Pets[0], e.pets.Pets[3], e.pets.Pets[4] = main, nil, nil
				paidRideSlot = 0
				original.Vital, original.Str, original.Tgh, original.Dex = 22000, 18800, 18000, 13000
				if falls {
					original.Dex = 8500 // better than A from on foot, below the optional 108% review
				}
			}
			main.HP, reserve.HP = w.petMaxHP(main), w.petMaxHP(&reserve)
			original.HP, substitute.HP = w.petMaxHP(original), w.petMaxHP(&substitute)
			if replaceFighter {
				irrelevant.HP = w.petMaxHP(&irrelevant)
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			w.maintainAIActorMount(e)
			if e.pets.Battle != 0 || e.pets.Ride != 2 || w.rideInfo(e, &substitute) != "ok" ||
				roleSwap && (w.rideInfo(e, main) != "ok" || w.rideInfo(e, &reserve) == "ok") {
				t.Fatal("native selector must first choose A fighting and B riding")
			}
			originalBuild, firstWoundAt := w.residentTrainingLoadout(e), *clock
			feed := func(id int, target, untouched *Pet) {
				before, other, cash := target.HP, untouched.HP, e.char.Gold
				item := w.game.Items[id]
				if item == nil || e.inv[data.EquipSlots] != nil {
					t.Fatalf("fixture needs one native recovery item %d in the empty bag", id)
				}
				e.inv[data.EquipSlots] = w.newItem(item)
				if !w.recoverResidentFieldPet(e) || e.inv[data.EquipSlots] != nil || target.HP <= before ||
					untouched.HP != other || e.char.Gold != cash || count() != 0 {
					t.Fatalf("recovery item %d must be consumed on just the expected pet without a fare", id)
				}
			}
			injuredFighterHP := 1
			if rationFighter || rationMount {
				injuredFighterHP = w.petMaxHP(main) * 45 / 100
			}
			// Inject deterministic end-of-round HP, then let ordinary battle
			// settlement write it back. No fabricated old role in paid state.
			wound := func(fightSlot, rideSlot int, injuryFighter, injuryMount bool) {
				foe := enemyFighter(w, petByTemp(t, w.game, 193), 1, battle.EnemySlot(0))
				w.startBattleEncounter(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {}, nil)
				ft := e.fight
				if ft == nil || ft.pet != fightSlot || e.pets.Ride != rideSlot || ft.b.F[ft.slot].Ride == nil ||
					ft.b.F[ft.slot+5] == nil || !ft.b.F[ft.slot+5].Alive() {
					t.Fatal("ordinary solo opener did not field the expected distinct, healthy pair")
				}
				player := ft.b.F[ft.slot]
				player.Escaped = true
				if injuryMount {
					player.Ride.HP = 1
				}
				if injuryFighter {
					ft.b.F[ft.slot+5].HP = injuredFighterHP
				}
				w.endBattle(ft.room, -1)
				if e.fight != nil || injuryMount && e.pets.Pets[rideSlot].HP != 1 || injuryFighter && e.pets.Pets[fightSlot].HP != injuredFighterHP ||
					r.genouPaid.recent(e, *clock) || len(r.genouGuardLosses) != 0 || count() != 0 {
					t.Fatal("pre-checkout injuries must settle without creating a paid fare or a guard loss")
				}
				if rationMount {
					// B is still mounted until normal maintenance. A is hurt
					// too, but B has the larger deficit and gets the food.
					feed(1612, original, main)
				}
				w.maintainAIActorMount(e)
				w.improveResidentBattlePet(e)
			}
			wound(0, 2, fighterFirst || mountedPairReplaced || rationFighter && !rationSplit || rationMount, !fighterFirst)
			if splitInjury {
				*clock = clock.Add(time.Minute)
				if mountFirst {
					if e.pets.Battle != 0 || e.pets.Ride != 3 || original.HP != 1 || main.HP != w.petMaxHP(main) {
						t.Fatal("first battle must replace only B; A is still healthy and actually fights in battle two")
					}
					wound(0, 3, true, false)
				} else {
					if e.pets.Battle != 1 || e.pets.Ride != 2 || main.HP != 1 || original.HP != w.petMaxHP(original) {
						t.Fatal("first battle must replace only A; B is still healthy and actually ridden in battle two")
					}
					wound(1, 2, false, true)
				}
			}
			if rationFighter || rationMount {
				if r.genouPaid == nil || e.pets.Battle != 0 || e.pets.Ride != 3 || w.residentQuestTravelPet(e) >= 0 {
					t.Fatal("A must still fight and C must be mounted; the injured originals cannot yet furnish an eligible escort")
				}
				if rationMount {
					wound := r.genouPaid.wounds[0][2].remaining(*clock)
					if original.HP <= 1 || original.HP*10 >= w.petMaxHP(original)*3 ||
						wound.fighter != main || wound.mount != original || wound.fighterHP != injuredFighterHP || wound.mountHP != 0 ||
						!wound.at.Equal(firstWoundAt) || w.genouMountedRestoration(e, r.genouPaid, main, original, *clock) {
						t.Fatal("partially treating B must retire only B's wound; A cannot vouch for a replaced mount")
					}
					completed = true
					return
				}
				feed(1612, main, original)
				partlyHealed := r.genouPaid.wounds[0][2].remaining(*clock)
				if main.HP*2 >= w.petMaxHP(main) || partlyHealed.fighter != main || partlyHealed.mount != original ||
					partlyHealed.fighterHP != 0 || partlyHealed.mountHP != 1 || !partlyHealed.at.Equal(firstWoundAt) {
					t.Fatal("a changed HP retires A's precise wound even below half; B and the original deadline still stand")
				}
				feed(1507, main, original)
				if rationSplit {
					if main.HP*4 < w.petMaxHP(main)*3 {
						t.Fatal("first real treatment must restore the qualifying fighter before it can be wounded again")
					}
					*clock = clock.Add(time.Minute)
					injuredFighterHP--
					wound(0, 3, true, false)
					witness := r.genouPaid.wounds[0][2]
					if witness.fighter != main || witness.mount != original || witness.fighterHP != injuredFighterHP ||
						witness.mountHP != 1 || !witness.at.Equal(firstWoundAt) {
						t.Fatal("later settlement may add A's fresh wound to the still-wounded original pair, never renew it")
					}
					feed(1507, main, original)
				}
				if main.HP*4 < w.petMaxHP(main)*3 || original.HP != 1 {
					t.Fatal("only A's real recovery should make A+C eligible at the counter")
				}
			}
			if replaceFighter || roleSwap {
				paidBattleSlot = 1
			}
			if e.pets.Battle != paidBattleSlot || e.pets.Ride != paidRideSlot || w.residentQuestTravelPet(e) != paidBattleSlot ||
				w.residentNeedsTrainingPetClinic(e) || w.residentQuestDepartureBlock(e) != "" {
				t.Fatal("native selection must accept the mounted substitute and admit departure before healing")
			}
			w.maintainAIActorMount(e)
			if e.pets.Ride != paidRideSlot || !r.nextMountReview.Equal(clock.Add(30*time.Second)) {
				t.Fatal("the normal timed review must keep the substitute while the original is still injured")
			}
			paidBuild, cash := w.residentTrainingLoadout(e), e.char.Gold
			ready := *original
			ready.HP = w.petMaxHP(original)
			riderNow := e.pets.Pets[paidRideSlot]
			value, reviewBase := w.residentMountValue(e, &ready), w.residentMountValue(e, riderNow)
			if (value*100 < reviewBase*108) != formerFalls || value <= w.residentMountValue(e, nil) || !originalBuild.saferForPaidRetry(paidBuild) {
				t.Fatalf("fixture must separate walking/108%% review from the 112%% paid test: mount=%d review=%d; original=%+v paid=%+v", value, reviewBase, originalBuild, paidBuild)
			}
			var beforeExpiry, atExpiry genouPaidPair
			if roleSwap || splitInjury || rationFighter {
				boundary := firstWoundAt.Add(residentScriptFailMemory)
				beforeExpiry = w.genouCheckoutRestoredPairs(e, r.genouPaid, boundary.Add(-time.Nanosecond))[0][2]
				atExpiry = w.genouCheckoutRestoredPairs(e, r.genouPaid, boundary)[0][2]
			}
			for before := 0; before < 2; before++ {
				quote, ok := w.residentQuestTravelQuote(e, plan)
				if !ok || quote.offer != offer || e.pets.Battle != paidBattleSlot || e.pets.Ride != paidRideSlot || original.HP != 1 {
					t.Fatalf("checkout %d must reach the real quote with the substitute still mounted", before+1)
				}
				if sharedFirst == (before == 0) {
					if spent := shared(offer.good.price); spent != 7500 {
						t.Fatalf("shared checkout %d debited %d, want 7500", before+1, spent)
					}
				} else if !w.stepResidentQuestTravel(e, plan) {
					t.Fatalf("native checkout %d did not occur", before+1)
				}
				if e.char.Gold != cash-(before+1)*7500 || count() != before+1 || !r.genouPaid.recent(e, *clock) ||
					r.genouPaid.build != paidBuild || len(r.genouGuardLosses) != 0 {
					t.Fatalf("checkout %d did not debit exactly 7500 for one ticket", before+1)
				}
				if rationFighter {
					witness := r.genouPaid.wounds[0][2]
					if witness.fighter != main || witness.mount != original || witness.fighterHP != 0 || witness.mountHP != 1 || !witness.at.Equal(firstWoundAt) {
						t.Fatalf("checkout %d failed to retain only the still-wounded original mount", before+1)
					}
				}
				if before == 0 && restart != nil && restart.preLoss {
					pair := r.genouPaid.restoredPair(e, main, original, *clock)
					if pair.build != originalBuild || !pair.at.Equal(*clock) || pair.order != 1 {
						t.Fatal("first real debit must capture the whole original pair")
					}
					// No explicit save here: the counter itself must persist money,
					// the granted ticket and the paid basis in the first snapshot.
					snapshot = genouGuardRestartSnapshot2703{key: e.aiActor.key, paidAt: pair.at, restored: originalBuild,
						paidBuild: paidBuild, paidFighterHP: main.HP, paidBattle: paidBattleSlot, paidRide: paidRideSlot,
						gold: cash - 7500, floor: floor, x: x, y: y}
					completed = true
					return
				}
			}
			depart()
			*clock = clock.Add(time.Second)
			lost := lose(false)
			if restart != nil {
				loss := r.genouGuardLosses[floor]
				pair := r.genouPaid.restoredPair(e, main, original, *clock)
				hold := r.nativeRouteFees[genouDeathHoldKey]
				if lost != paidBuild || loss.Build != lost || loss.PaidBuild != nil || loss.Skill != 0 ||
					!hold.Equal(clock.Add(residentScriptDeathHold)) || !originalBuild.saferForPaidRetry(lost) ||
					pair.build != originalBuild || !pair.at.Equal(r.genouPaid.at) || !pair.at.Before(loss.At) ||
					main.HP != 1 || original.HP != 1 || e.char.Gold != cash-15000 || count() != 1 {
					t.Fatal("restart needs the witnessed paid pair, a real weaker loss, two unrecovered injuries and one paid ticket")
				}
				w.saveAIActor(e)
				snapshot = genouGuardRestartSnapshot2703{key: e.aiActor.key, loss: loss, paidAt: pair.at, hold: hold,
					restored: originalBuild, gold: e.char.Gold, floor: floor, x: x, y: y}
				completed = true
				return
			}
			current := w.residentTrainingLoadout(e)
			injured := r.genouPaid.injuredPet(e, main, *clock)
			if lost != paidBuild || e.pets.Battle != 0 || w.petAt(e, e.pets.Ride) != original || current != originalBuild ||
				!current.saferForPaidRetry(lost) || (injured.pet != nil && !current.saferForPaidRetry(injured.build)) ||
				r.genouPaid.injuredMount(e, original, *clock).pet != nil || w.genouImprovedSkillRetry(e, floor, 0) {
				t.Fatal("only healing and native reselection should restore A+B and pass the old paid checks")
			}
			checkout := *r.genouPaid
			blockedAt(floor, lost, 0)
			pair := checkout.restoredPair(e, main, original, *clock)
			if *r.genouPaid != checkout || pair.build != originalBuild || !pair.at.Equal(checkout.at) ||
				checkout.restoredPair(e, main, &irrelevant, *clock).mount != nil {
				t.Fatal("only the witnessed pair at the same checkout may bind a later refusal")
			}
			if (roleSwap || splitInjury || rationFighter) && (beforeExpiry.fighter != main || beforeExpiry.mount != original ||
				beforeExpiry.build != originalBuild || atExpiry.mount != nil) {
				t.Fatal("the witnessed pair must expire at the first injury deadline, even after a later wound")
			}
			if mountedPairReplaced || roleSwap || splitInjury || rationFighter {
				original.Str += 15000
				original.Tgh += 15000
				original.Vital += 15000
				w.healPets(e)
				if !w.residentTrainingLoadout(e).saferForPaidRetry(originalBuild) {
					t.Fatal("real growth must exceed the healed checkout pair")
				}
			} else {
				// The other carried individual is now healthy too. Its
				// identical stats must not be mistaken for recovery of B.
				w.dismount(e)
				e.pets.Pets[2] = nil
				w.maintainAIActorMount(e)
				why, fare := w.genouPaidRetryQuote(e)
				if w.petAt(e, e.pets.Ride) != &irrelevant || w.residentTrainingLoadout(e) != originalBuild || why != "" ||
					fare.improvedFloors == 0 || e.char.Gold != cash-15000 || count() != 1 {
					t.Fatal("a healthy reserve not witnessed in the old pair must now qualify without paying for the quote")
				}
				fresh := *original
				w.dismount(e)
				e.pets.Pets[2] = &fresh
				w.maintainAIActorMount(e)
				if w.petAt(e, e.pets.Ride) != &fresh || w.residentTrainingLoadout(e) != originalBuild {
					t.Fatal("a genuinely different individual must not inherit the old identity")
				}
			}
			pay(sharedFirst)
			completed = true
			return
		}
		if restoredPair {
			if w.game.Ride == nil {
				t.Fatal("fixture needs the real riding catalogue")
			}
			e.char.Sprite, e.char.Charm = 100005, 100
			e.pets.LearnRide = RidePetLevel
			enemy := w.aiActorMountEnemy(e)
			if enemy == 0 || w.rideInfo(e, main) == "ok" {
				t.Fatal("fixture needs a native rideable B and a non-rideable A")
			}
			mount := w.petFromEnemy(w.game.Battle.Enemies[enemy])
			mount.Owner, mount.Level, mount.VariableAI = e.char.ID, 104, 10000
			mount.Vital, mount.Str, mount.Tgh, mount.Dex = 15000, 14500, 15500, 11000
			mount.Items = nil
			for i := range mount.Skills {
				mount.Skills[i] = -1
			}
			mount.HP = w.petMaxHP(mount)
			e.pets.Pets[2] = mount
			if !doubleInjury {
				e.pets.Pets[1] = nil
			}
			mainOnFoot := w.residentTrainingLoadout(e)
			w.maintainAIActorMount(e)
			if e.pets.Battle != 0 || e.pets.Ride != 2 || w.rideInfo(e, mount) != "ok" {
				t.Fatal("native selector must start with A fighting and B mounted")
			}
			mounted := w.residentTrainingLoadout(e)
			main.HP = 1
			if doubleInjury {
				mount.HP, paidBattleSlot = 1, 1
				w.maintainAIActorMount(e) // low HP forces B off; neither A nor B can replace C
			} else {
				// A supported resident instruction, not a write to Ride or Battle.
				// The selector can use B only after this explicit dismount.
				program := &activities.Script{ID: "2703-native-dismount", Title: "下骑", Code: [][]string{{"chpet", "0", "骑宠"}}}
				w.aiActors.scripts[program.ID] = program
				w.startResidentScript(e, program)
				if !w.stepResidentScript(e) || r.script == nil || !r.script.mountChosen || e.pets.Ride != -1 {
					t.Fatal("native dismount instruction did not execute")
				}
				w.improveResidentBattlePet(e)
				w.stepResidentScript(e) // finish the dismount script before checkout
				if r.script != nil {
					t.Fatal("dismount script did not finish normally")
				}
				paidBattleSlot = 2
			}
			w.maintainAIActorMount(e)
			w.improveResidentBattlePet(e)
			if e.pets.Battle != paidBattleSlot || e.pets.Ride != -1 || w.residentQuestTravelPet(e) != paidBattleSlot ||
				w.residentNeedsTrainingPetClinic(e) || w.residentQuestDepartureBlock(e) != "" {
				t.Fatal("native scheduler and departure must admit the healthy on-foot substitute before healing")
			}
			onFoot, cash := w.residentTrainingLoadout(e), e.char.Gold
			if !mounted.saferForPaidRetry(onFoot) || !mounted.saferForPaidRetry(mainOnFoot) {
				t.Fatal("restoring A+B must exceed both old, incomplete comparison bases")
			}
			for before := 0; before < 2; before++ {
				quote, ok := w.residentQuestTravelQuote(e, plan)
				if !ok || quote.offer != offer || e.pets.Battle != paidBattleSlot || e.pets.Ride != -1 {
					t.Fatalf("checkout %d cannot reach the real fare quote with its substitute", before+1)
				}
				if sharedFirst == (before == 0) {
					if spent := shared(7500); spent != 7500 {
						t.Fatalf("shared checkout %d spent %d, want 7500", before+1, spent)
					}
				} else if !w.stepResidentQuestTravel(e, plan) {
					t.Fatalf("native checkout %d did not occur", before+1)
				}
				if e.char.Gold != cash-(before+1)*7500 || count() != before+1 || !r.genouPaid.recent(e, *clock) ||
					r.genouPaid.build != onFoot || len(r.genouGuardLosses) != 0 || main.HP != 1 || doubleInjury && mount.HP != 1 {
					t.Fatalf("checkout %d must debit 7500 and add a ticket before healing", before+1)
				}
			}
			paid := r.genouPaid
			oldFighter, oldMount := paid.injuredPet(e, main, *clock), paid.injuredMount(e, mount, *clock)
			if oldFighter.pet != main || oldFighter.build != mainOnFoot ||
				doubleInjury && (oldMount.pet != mount || !mounted.saferForPaidRetry(oldMount.build)) || !doubleInjury && oldMount.pet != nil {
				t.Fatal("the original separate records must not already block this regression")
			}
			depart()
			*clock = clock.Add(time.Second)
			lost := lose(false)
			if lost != onFoot || e.pets.Battle != 0 || w.petAt(e, e.pets.Ride) != mount ||
				w.residentTrainingLoadout(e) != mounted || w.genouImprovedSkillRetry(e, floor, 0) {
				t.Fatal("the only later improvement must be restoring A fighting and B riding")
			}
			checkout := *r.genouPaid
			blockedAt(floor, lost, 0)
			if r.genouPaid == nil || *r.genouPaid != checkout {
				t.Fatal("refused role restoration must not update paid evidence")
			}
			if doubleInjury {
				newMount := *mount
				w.dismount(e)
				e.pets.Pets[2] = &newMount
				w.maintainAIActorMount(e)
				if w.petAt(e, e.pets.Ride) != &newMount || w.residentTrainingLoadout(e) != mounted {
					t.Fatal("a different mount must actually be selected, not equal the old checkout identity")
				}
			} else {
				mount.Str += 15000
				mount.Tgh += 15000
				mount.Vital += 15000
				mount.Dex += 15000
				w.healPets(e)
				if !w.residentTrainingLoadout(e).saferForPaidRetry(mounted) {
					t.Fatal("real growth must exceed the original complete lineup")
				}
			}
			pay(sharedFirst)
			completed = true
			return
		}
		if injuredMountAtCheckout {
			e.pets.Pets[1] = nil // only the independent fighter and the original mount
			e.char.Sprite, e.char.Charm = 100005, 100
			e.pets.LearnRide = RidePetLevel
			if w.game.Ride == nil {
				t.Fatal("fixture needs the real riding catalogue")
			}
			enemy := w.aiActorMountEnemy(e)
			if enemy == 0 {
				t.Fatal("fixture needs a native common mount for this character sprite")
			}
			mount := w.petFromEnemy(w.game.Battle.Enemies[enemy])
			mount.Owner, mount.Level, mount.VariableAI = e.char.ID, 104, 10000
			mount.Vital, mount.Str, mount.Tgh, mount.Dex = 15000, 14500, 15500, 11000
			mount.HP = w.petMaxHP(mount)
			e.pets.Pets[2] = mount
			w.maintainAIActorMount(e)
			if e.pets.Ride != 2 || e.pets.Battle != 0 {
				t.Fatal("the native selector must ride this pet without replacing the main fighter")
			}
			mounted := w.residentTrainingLoadout(e)
			mount.HP = 1
			w.maintainAIActorMount(e)
			if e.pets.Ride != -1 || e.pets.Battle != 0 || w.rideInfo(e, mount) != "ok" || mount.HP*10 >= w.petMaxHP(mount)*3 ||
				w.residentQuestTravelPet(e) != 0 || w.residentNeedsTrainingPetClinic(e) || w.residentQuestDepartureBlock(e) != "" {
				t.Fatal("only the mount injury should force walking; native departure must still be possible")
			}
			onFoot, cash := w.residentTrainingLoadout(e), e.char.Gold
			if !mounted.saferForPaidRetry(onFoot) || mounted.PetAttack != onFoot.PetAttack || mounted.PetDefense != onFoot.PetDefense || mounted.PetHealth != onFoot.PetHealth {
				t.Fatal("the restored mount alone must cross the old threshold without counting the same pet twice")
			}
			for before := 0; before < 2; before++ {
				quote, ok := w.residentQuestTravelQuote(e, plan)
				if !ok || quote.offer != offer || e.pets.Ride >= 0 || mount.HP != 1 {
					t.Fatal("native counter must offer the ticket while the original mount is still injured")
				}
				if sharedFirst == (before == 0) {
					if spent := shared(7500); spent != 7500 {
						t.Fatalf("shared checkout %d spent %d, want 7500", before+1, spent)
					}
				} else if !w.stepResidentQuestTravel(e, plan) {
					t.Fatalf("native checkout %d did not occur", before+1)
				}
				if e.char.Gold != cash-(before+1)*7500 || count() != before+1 || !r.genouPaid.recent(e, *clock) ||
					r.genouPaid.build != onFoot || len(r.genouGuardLosses) != 0 || mount.HP != 1 || e.pets.Ride >= 0 {
					t.Fatalf("checkout %d must charge once and record only the real on-foot purchase", before+1)
				}
			}
			depart()
			*clock = clock.Add(time.Second)
			lost := lose(false)
			if restart != nil {
				loss := r.genouGuardLosses[floor]
				entry := r.genouPaid.injuredMount(e, mount, *clock)
				if entry.pet == nil || entry.build != mounted || !entry.at.Before(loss.At) || e.char.Gold != cash-15000 || count() != 1 {
					t.Fatal("only the actual pre-loss paid injured individual may survive this restart")
				}
				snapshot = genouGuardRestartSnapshot2703{key: e.aiActor.key, loss: loss, paidAt: entry.at,
					hold: r.nativeRouteFees[genouDeathHoldKey], restored: mounted, gold: cash - 15000, floor: floor, x: x, y: y}
				completed = true
				return
			}
			if lost != onFoot || e.pets.Ride != 2 || e.pets.Pets[2] != mount || mount.HP != w.petMaxHP(mount) ||
				w.residentTrainingLoadout(e) != mounted || w.genouImprovedSkillRetry(e, floor, 0) {
				t.Fatal("the real loss must be on foot; the only later change is healing and remounting the original individual")
			}
			checkout := *r.genouPaid
			blockedAt(floor, lost, 0)
			if r.genouPaid == nil || *r.genouPaid != checkout {
				t.Fatal("a refused remount purchase must not update checkout evidence")
			}
			if sharedFirst {
				// A truly new individual may be the real upgrade even with
				// the same species, name and stats. Do not match them by slot.
				newMount := *mount
				w.dismount(e)
				e.pets.Pets[2] = &newMount
				w.maintainAIActorMount(e)
				if e.pets.Ride != 2 || w.residentTrainingLoadout(e) != mounted {
					t.Fatal("new individual must actually be selected with the same mounted stats")
				}
			} else {
				mount.Vital += 15000
				mount.Str += 15000
				mount.Tgh += 15000
				mount.Dex += 15000
				w.healPets(e)
				if e.pets.Ride != 2 || !w.residentTrainingLoadout(e).saferForPaidRetry(mounted) {
					t.Fatal("real mount growth must exceed the original mounted-capable build")
				}
			}
			pay(sharedFirst)
			completed = true
			return
		}
		if injuredAtCheckout {
			fullMain := w.residentTrainingLoadout(e)
			main.HP = 1
			w.improveResidentBattlePet(e)
			if w.petAt(e, e.pets.Battle) != &reserve || w.residentQuestTravelPet(e) != e.pets.Battle ||
				w.residentNeedsTrainingPetClinic(e) || w.residentQuestDepartureBlock(e) != "" {
				t.Fatal("native selection and departure must allow the healthy reserve without treating the main first")
			}
			paid := w.residentTrainingLoadout(e)
			cash := e.char.Gold
			for before := 0; before < 2; before++ {
				quote, ok := w.residentQuestTravelQuote(e, plan)
				if !ok || quote.offer != offer || main.HP != 1 || w.petAt(e, e.pets.Battle) != &reserve {
					t.Fatal("fixture requires the actual Genou counter quote with the main still injured")
				}
				if sharedFirst {
					if spent := shared(7500); spent != 7500 {
						t.Fatalf("shared checkout %d spent %d, want 7500", before+1, spent)
					}
				} else if !w.stepResidentQuestTravel(e, plan) {
					t.Fatalf("native checkout %d did not occur", before+1)
				}
				if e.char.Gold != cash-(before+1)*7500 || count() != before+1 || !r.genouPaid.recent(e, *clock) ||
					r.genouPaid.build != paid || len(r.genouGuardLosses) != 0 || main.HP != 1 {
					t.Fatalf("checkout %d must debit 7500 and add one ticket with the injured main still on the roster", before+1)
				}
			}
			depart()
			*clock = clock.Add(time.Second) // the guard defeat must follow both actual payments
			weak := lose(true)
			if restart != nil {
				loss := r.genouGuardLosses[floor]
				entry := r.genouPaid.injuredPet(e, main, *clock)
				if entry.pet == nil || entry.build != fullMain || !entry.at.Before(loss.At) || e.char.Gold != cash-15000 || count() != 1 {
					t.Fatal("only the actual pre-loss paid injured individual may survive this restart")
				}
				snapshot = genouGuardRestartSnapshot2703{key: e.aiActor.key, loss: loss, paidAt: entry.at,
					hold: r.nativeRouteFees[genouDeathHoldKey], restored: fullMain, gold: cash - 15000, floor: floor, x: x, y: y}
				completed = true
				return
			}
			if weak != paid || w.residentTrainingLoadout(e) != fullMain || main.HP != w.petMaxHP(main) ||
				!fullMain.saferForPaidRetry(weak) || w.genouImprovedSkillRetry(e, floor, 0) {
				t.Fatal("the old rule must see an apparent upgrade after only healing the original main")
			}
			checkout := *r.genouPaid
			blockedAt(floor, weak, 0)
			if r.genouPaid == nil || *r.genouPaid != checkout {
				t.Fatal("a refused checkout must not update the paid history")
			}
			upgrade()
			if !w.residentTrainingLoadout(e).saferForPaidRetry(fullMain) {
				t.Fatal("positive control must genuinely improve the same main beyond its checkout stats")
			}
			pay(sharedFirst) // exactly one legitimate debit, 1 -> 2; no tactic required
			completed = true
			return
		}
		if paidCase != "" {
			var paid residentTrainingLoadout
			failedFloor := floor
			if paidCase == "cross_floor_after_win" {
				// Establish an old loss and only then pay with a genuine upgrade.
				for range 2 {
					w.addItem(e.inv, w.newItem(offer.good.def))
				}
				depart()
				lose(false)
				if r.genouPaid != nil {
					t.Fatal("a gifted departure invented paid history")
				}
				upgrade()
				paid = pay(true)
				depart()
				if won := settle(11208, false, true); won != paid || r.genouPaid == nil || r.genouPaid.build != paid {
					t.Fatal("the 11208 win must use the unchanged paid build and retain the checkout evidence")
				}
				failedFloor = 11214
			} else {
				paid = w.residentTrainingLoadout(e)
				cash, bag := e.char.Gold, e.inv.String()
				if shared(offer.good.price-1) != 0 || e.char.Gold != cash || e.inv.String() != bag || r.genouPaid != nil {
					t.Fatal("unsuccessful first checkout wrote paid evidence or assets")
				}
				for before := 0; before < 2; before++ {
					useShared := (paidCase == "shared_first") == (before == 0)
					if useShared {
						if spent := shared(offer.good.price); spent != 7500 {
							t.Fatalf("shared checkout %d spent %d, want 7500", before+1, spent)
						}
					} else if !w.stepResidentQuestTravel(e, plan) {
						t.Fatalf("native checkout %d did not occur", before+1)
					}
					if e.char.Gold != cash-(before+1)*7500 || count() != before+1 || len(r.genouGuardLosses) != 0 ||
						!r.genouPaid.recent(e, *clock) || r.genouPaid.build != paid {
						t.Fatalf("checkout %d must debit 7500, add one ticket and record payment, not a defeat", before+1)
					}
				}
				depart()
			}
			checkout := r.genouPaid
			other := *e
			other.char.ID++
			if !checkout.recent(e, *clock) || checkout.recent(&other, *clock) || checkout.recent(e, checkout.at.Add(-time.Second)) ||
				checkout.recent(e, checkout.at.Add(residentScriptFailMemory)) {
				t.Fatal("paid history must stay in its life and validity window")
			}
			other = *e
			other.char.Trans++
			if checkout.recent(&other, *clock) {
				t.Fatal("paid history survived a rebirth")
			}
			if _, exists := r.genouGuardLosses[failedFloor]; exists {
				t.Fatal("the next defeat must be the first recorded loss on its floor")
			}
			weak := settle(failedFloor, true, false)
			if !paid.saferForPaidRetry(weak) || w.residentTrainingLoadout(e) != paid {
				t.Fatal("the fixture must restore exactly the paid main after the weaker opener")
			}
			blockedAt(failedFloor, paid, 0)
			completed = true
			return
		}
		first := lose(!held && !oldSkill && !oldSpent)
		skill := 0
		if oldSkill || oldSpent {
			// Import older evidence on top of the real prior loss, without
			// pretending the reserve used a skill in the battles below.
			loss := r.genouGuardLosses[floor]
			if oldSkill {
				skill, loss.Skill = 541, 541
			}
			loss.TacticSpent = oldSpent
			r.genouGuardLosses[floor] = loss
			upgrade()
		}
		w.addItem(e.inv, w.newItem(offer.good.def))
		baseline := first
		if r.genouPaid != nil {
			t.Fatal("a gifted ticket or previous defeat alone recorded paid history")
		}
		if held {
			w.addItem(e.inv, w.newItem(offer.good.def))
		} else {
			baseline = pay(supply)
			raw, err := json.Marshal(w.aiActorSnapshot(e, e.char))
			if err != nil {
				t.Fatal(err)
			}
			var saved aiActorSave
			if err := json.Unmarshal(raw, &saved); err != nil {
				t.Fatal(err)
			}
			r.genouGuardLosses = validGenouLosses(saved.GenouGuardLosses, e.char.ID, e.char.Trans, *clock)
			if loss := r.genouGuardLosses[floor]; loss.PaidBuild == nil || *loss.PaidBuild != baseline ||
				len(validGenouLosses(saved.GenouGuardLosses, e.char.ID, e.char.Trans+1, *clock)) != 0 {
				t.Fatal("paid build did not survive same-rebirth save or leaked to another life")
			}
		}
		depart()
		weak := lose(true)
		if !baseline.saferForPaidRetry(weak) || w.residentTrainingLoadout(e) != baseline {
			t.Fatal("fixture did not return from a meaningfully weaker opening to the same main build")
		}
		blockedAt(floor, baseline, skill)
		if oldSpent {
			upgrade()
			stronger := pay(false)
			depart()
			lose(true)
			blockedAt(floor, stronger, skill)
		}
		completed = true
	})
	if !completed || w.Panics() != 0 {
		t.Fatalf("two-pet regression did not complete: panics=%d", w.Panics())
	}
	if restart != nil {
		checkGenouGuardRestart2703(t, w, snapshot, *restart)
	}
}
