package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestAssistWildReductionUsesLeaderAndSuspendsDuringHunt(t *testing.T) {
	w := &World{}
	leader := &entity{kind: "player"}
	member := &entity{kind: "player"}
	p := &party{}
	p.slots[0], p.slots[1] = leader, member
	leader.party, member.party = p, p
	if !w.assistReducesWild(leader) || !w.assistReducesWild(member) {
		t.Fatal("ordinary wild encounters should be reduced by default")
	}
	leader.assist.hunt = "stationary"
	if w.assistReducesWild(member) {
		t.Fatal("a hunt should bypass the team's reduction")
	}
	leader.assist.stopStationary()
	if !w.assistReducesWild(member) {
		t.Fatal("walking away should restore the team's reduction")
	}
	leader.assist.regularEncounters = true
	if w.assistReducesWild(member) {
		t.Fatal("only the leader controls the group's reduction")
	}

	leader.assist.regularEncounters = false
	leader.aiActor = &aiActorProfile{resident: newAIResident(0)}
	run := &residentScriptRun{}
	leader.aiActor.resident.script = run
	if w.residentScriptSetting(leader, run, []string{"减少野怪", "0"}) || w.assistReducesWild(member) {
		t.Fatal("a resident leading the group could not select normal encounters")
	}
	if w.residentScriptSetting(leader, run, []string{"减少野怪", "1"}) || !w.assistReducesWild(member) {
		t.Fatal("the resident leader could not restore reduction")
	}
	leader.aiActor.goal = "train"
	if w.assistReducesWild(member) {
		t.Fatal("a resident training hunt should keep native encounters")
	}
}

func TestAssistStationaryPreservesNativeProtection(t *testing.T) {
	w, db, g := setup(t)
	x, y := walkableAt(t, g, 2000)
	c := newChar(t, db, "assisthunt", 2000, x, y)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		next := time.Time{}
		w.assistStationary(e, &next)
		if next.Sub(w.now()) < 9*time.Second {
			t.Fatal("stationary hunt should wait about 10 seconds before rolling")
		}
		e.noenemy = 10
		next = w.now().Add(-time.Second)
		w.assistStationary(e, &next)
		if !next.Before(w.now()) || e.fight != nil {
			t.Fatal("native protection should block the stationary hunt")
		}
	})
}

func TestAssistRecoversThroughNativeFieldSpirit(t *testing.T) {
	w, db, g := setup(t)
	x, y := walkableAt(t, g, 2000)
	c := newChar(t, db, "assistheal", 2000, x, y)
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	def := fieldAssistTestSpirit(g)
	if def == nil {
		t.Fatal("missing field recovery spirit")
	}
	w.ConfigureAssist(id, proto.AssistConfig{HealHP: 80, Spirits: true})
	w.Do(func() {
		e := w.players[id]
		e.char.Vital = 20
		e.char.HP, e.char.MP = 1, 100
		e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
		if !w.tickAssistRecovery(e) || e.char.HP <= 1 || e.char.MP != 100-def.MagicMP {
			t.Errorf("field heal %s failed: HP=%d MP=%d (cost %d)", def.Name, e.char.HP, e.char.MP, def.MagicMP)
		}
	})
}

func TestWildEncounterGivesConfiguredFieldRecoveryTimeAndPrioritizesBattlePet(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingOutskirts)
	char := newChar(t, db, "assist-pet-recovery-gate", fishingOutskirts, x, y)
	w.Enter(char, &fakeClient{})
	id := int(char.ID)
	spirit := fieldAssistTestSpirit(game)
	if spirit == nil {
		t.Fatal("missing field recovery spirit")
	}
	w.ConfigureAssist(id, proto.AssistConfig{HealHP: 80, PetHP: 80, Spirits: true})
	w.Do(func() {
		e := w.players[id]
		e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
		e.char.Vital = 20
		e.char.HP, e.char.MP = 1, 100
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.Level, pet.HP = 30, 1
		slot := e.pets.free()
		e.pets.Pets[slot], e.pets.Battle = pet, slot
		area := game.Battle.AreaAt(fishingOutskirts, x, y)
		if area == nil {
			t.Error("native encounter area missing")
			return
		}

		w.startWildBattle(e, area, wildEncounterWalking)
		if e.fight != nil || pet.HP <= 1 || e.char.HP != 1 || e.char.MP != 100-spirit.MagicMP {
			t.Errorf("wild encounter should give the injured battle pet the configured recovery action first: fight=%v petHP=%d charHP=%d MP=%d", e.fight != nil, pet.HP, e.char.HP, e.char.MP)
		}
	})
}

func fieldAssistTestSpirit(game *data.Game) *data.ItemDef {
	var def *data.ItemDef
	for _, candidate := range game.Items {
		if m := game.Battle.Magics[candidate.MagicID]; m != nil && m.Field != 1 &&
			m.Func == "MAGIC_OtherRecovery" && candidate.MagicMP > 0 && candidate.MagicMP <= 100 &&
			argNum(" "+m.Option, " ", 0) > 2 && data.EquipSlot(candidate.Type) >= 0 {
			def = candidate
			break
		}
	}
	return def
}

func TestResidentScriptUsesSameFieldRecoveryAsPlayer(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, "field-assist-parity", fishingVillage, x, y)
	w.Enter(char, &fakeClient{})
	w.ConfigureAssist(int(char.ID), proto.AssistConfig{HealHP: 80, PetHP: 70, KeepMP: 25, Medicine: true})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingOutskirts, 118, 663)
		if e == nil {
			t.Error("could not place the resident")
			return
		}
		player := w.players[int(char.ID)]
		def := game.Items[12531]
		if def == nil || def.UseFunc != "ITEM_useRecovery" || def.Field == 1 {
			t.Error("expected a native medicine usable outside battle")
			return
		}
		program := &activities.Script{ID: "field-assist-parity", Code: [][]string{
			{"set", "自动恢复", "1", "80", "70", "25", "1", "0"}, {"delay", "60000"},
		}}
		w.startResidentScript(e, program)
		w.stepResidentScript(e)
		if profile.resident.script == nil || profile.resident.script.recovery == nil {
			t.Error("resident script did not select the shared field assistance")
			return
		}
		for _, actor := range []*entity{player, e} {
			actor.char.Level, actor.char.Vital, actor.char.Str, actor.char.Tgh, actor.char.Dex = 30, 40, 20, 20, 20
			hp, mp := w.maxHPMP(actor)
			actor.char.HP, actor.char.MP, actor.char.Gold = hp*7/10, mp, 0
			actor.inv = &inventory{}
			actor.inv[data.EquipSlots] = w.newItem(def)
		}
		if !w.tickAssistRecovery(player) || !w.prepareAIResident(e) || player.char.HP != e.char.HP ||
			w.countItem(e, def.ID) != 0 || w.countItem(player, def.ID) != 0 {
			t.Errorf("different native medicine outcome: player=%d, resident=%d", player.char.HP, e.char.HP)
			return
		}

		spirit := fieldAssistTestSpirit(game)
		battlePet := w.petAt(e, e.pets.Battle)
		if spirit == nil || battlePet == nil {
			t.Error("missing a native pet or recovery spirit")
			return
		}
		petHP := w.petMaxHP(battlePet) * 3 / 5
		playerPet := *battlePet
		player.pets.Battle, player.pets.Pets[0] = 0, &playerPet
		for _, actor := range []*entity{player, e} {
			actor.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
			actor.char.HP, actor.char.MP = -1, 100
			w.petAt(actor, actor.pets.Battle).HP = petHP
		}
		run := profile.resident.script
		player.assist.fieldRecovery = fieldRecovery{petHP: 70, mp: 25, spirits: true}
		if w.residentScriptSetting(e, run, []string{"自动恢复", "1", "0", "70", "25", "0", "1"}) ||
			!w.tickAssistRecovery(player) || !w.prepareAIResident(e) || battlePet.HP <= petHP ||
			playerPet.HP != battlePet.HP || player.char.MP != e.char.MP || e.char.MP != 100-spirit.MagicMP {
			t.Error("player and resident did not apply the same spirit healing and MP cost to their battle pets")
			return
		}

		// With no battle pet, only the explicit mount setting may trigger care.
		if w.residentScriptSetting(e, run, []string{"自动恢复", "1", "0", "0", "0", "0", "1", "0", "0", "70"}) {
			t.Error("resident mount threshold rejected")
			return
		}
		player.assist.fieldRecovery = fieldRecovery{separateRideHP: true, rideHP: 70, spirits: true}
		for _, actor := range []*entity{player, e} {
			oldBattle, oldRide := actor.pets.Battle, actor.pets.Ride
			actor.pets.Battle, actor.pets.Ride = -1, oldBattle
			p := w.petAt(actor, oldBattle)
			p.HP, actor.char.MP = petHP, 100
			if !w.tickFieldRecovery(actor) || p.HP <= petHP || actor.char.MP != 100-spirit.MagicMP {
				t.Errorf("mount did not receive one recovery: hp=%d mp=%d", p.HP, actor.char.MP)
			}
			actor.pets.Battle, actor.pets.Ride = oldBattle, oldRide
		}

		// With the scripted policy disabled, auto-healing waits until the
		// script exits and the ordinary resident policy is applicable again.
		e.inv[data.EquipSlot(spirit.Type)] = nil
		e.char.HP = 1
		e.inv[data.EquipSlots] = w.newItem(def)
		if w.residentScriptSetting(e, run, []string{"自动恢复", "0"}) {
			t.Error("script rejected disabling automatic recovery")
			return
		}
		w.prepareAIResident(e)
		if e.char.HP != 1 || w.countItem(e, def.ID) != 1 {
			t.Error("disabled recovery used medicine")
			return
		}
		w.finishResidentScript(e, "结束测试脚本", true)
		if !w.prepareAIResident(e) || e.char.HP == 1 || w.countItem(e, def.ID) != 0 {
			t.Error("ordinary resident recovery did not resume")
		}
	})
}

func TestResidentScriptStationaryEncounterKeepsNativeItem(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(profile, fishingOutskirts, 119, 660)
		if e == nil {
			t.Error("could not place the resident")
			return
		}
		def := game.Items[18558]
		if def == nil || def.UseFunc != "ITEM_useEncounter" || def.Field == 1 {
			t.Error("missing a native stationary encounter item")
			return
		}
		slot := data.EquipSlots
		e.inv[slot] = w.newItem(def)
		w.Rules.EncounterRate = 1
		run := &residentScriptRun{}
		if w.residentScriptSetting(e, run, []string{"原地遇敌", "1"}) {
			t.Error("script rejected the stationary assist command")
			return
		}
		w.residentScriptPatrol(e, run)
		if e.stay || e.inv[slot] == nil || run.assistNext.Sub(w.now()) < 9*time.Second ||
			e.x != 119 || e.y != 660 {
			t.Error("stationary assist should wait on the shared timer without using the carried item")
		}
	})
}

func TestWaterBreathAssistUsesNativeStockOnlyUnderwater(t *testing.T) {
	w, db, game := setup(t)
	const sea = 8015
	if game.Floors[sea] == nil || game.Items[waterBreathHerb] == nil {
		t.Fatal("missing the native Tear Sea floor or herb")
	}
	player, _ := petOwner(t, w, db, "water-assist-player", 25, 100)
	id := int(player.ID)
	giveItem(w, id, waterBreathHerb)
	giveItem(w, id, waterBreathHerb)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, sea, 20, 20, e.dir)
		if e.water != 0 || w.countItem(e, waterBreathHerb) != 2 {
			t.Error("an opted-out visitor used an herb")
		}
		w.placeOnFloor(e, fishingVillage, 91, 90, e.dir)
	})
	w.ConfigureAssist(id, proto.AssistConfig{WaterBreath: true})
	w.Do(func() {
		e := w.players[id]
		if e.water != 0 || w.countItem(e, waterBreathHerb) != 2 {
			t.Error("the assistant used an herb on land")
		}
		w.placeOnFloor(e, sea, 20, 20, e.dir)
		if e.water != 60 || w.countItem(e, waterBreathHerb) != 1 {
			t.Error("entering the water should consume one native herb")
		}
		w.tickAssistRecovery(e)
		if e.water != 60 || w.countItem(e, waterBreathHerb) != 1 {
			t.Error("active breathing should prevent a repeat")
		}
		e.water = 1
		e.char.HP, _ = w.maxHPMP(e)
		before := e.char.HP
		w.tickWater(e)
		if e.water != 60 || w.countItem(e, waterBreathHerb) != 0 || e.char.HP != before {
			t.Error("the remaining herb should replace expiring breathing before suffocation")
		}
		e.water = 1
		w.tickWater(e)
		if e.water != 0 || e.char.HP >= before {
			t.Error("an empty bag must still allow native suffocation damage")
		}
	})
}

func TestResidentWaterBreathAssistUsesBattleDrops(t *testing.T) {
	w, _, game := setup(t)
	const sea = 8015
	if game.Floors[sea] == nil || game.Items[waterBreathHerb] == nil {
		t.Fatal("missing the native Tear Sea floor or herb")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], sea, 20, 20)
		if e == nil {
			t.Error("failed to place the resident")
			return
		}
		if got := w.giveDrops(e, []int{waterBreathHerb}, nil); len(got) != 1 {
			t.Errorf("failed to loot a native herb: %v", got)
			return
		}
		e.water = -1
		if w.useWaterBreathAssist(e) || w.countItem(e, waterBreathHerb) != 1 {
			t.Error("the water suit should protect the herb")
		}
		e.water = 0
		run := &residentScriptRun{}
		e.aiActor.resident.script = run
		w.residentScriptSetting(e, run, []string{"吃鱼鳃草", "0"})
		if w.useWaterBreathAssist(e) || w.countItem(e, waterBreathHerb) != 1 {
			t.Error("the resident script disabled automatic use")
		}
		w.residentScriptSetting(e, run, []string{"吃鱼鳃草", "1"})
		if e.water != 60 || w.countItem(e, waterBreathHerb) != 0 {
			t.Error("the resident did not use the looted herb through the shared native action")
		}
	})
}

func TestFieldRecoveryMountThresholds(t *testing.T) {
	w, _, game := setup(t)
	id, battle, _, ride, _, _ := petSwapOwner(t, w, "mount-heal", proto.AssistConfig{})
	spirit := fieldAssistTestSpirit(game)
	if spirit == nil {
		t.Fatal("missing spirit")
	}
	for _, tc := range []struct {
		name                string
		split, same, paused bool
		battleHP, rideHP    int
		heal                bool
	}{
		{"legacy", false, false, false, 70, 0, true},
		{"ride off", true, false, false, 70, 0, false},
		{"ride only", true, false, false, 0, 70, true},
		{"lower mount", true, false, false, 70, 25, false},
		{"dual higher mount", true, true, false, 25, 70, true},
		{"dual higher battle", true, true, false, 70, 25, true},
		{"dual below both", true, true, false, 20, 25, false},
		{"pause override", true, false, true, 0, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := proto.AssistConfig{Spirits: true, PetHP: tc.battleHP, SeparateRideHP: tc.split, RideHP: tc.rideHP}
			if tc.paused {
				cfg.PauseEncounterHP, cfg.ResumeEncounterHP = 65, 85
			}
			w.ConfigureAssist(id, cfg)
			w.Do(func() {
				e := w.players[id]
				e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
				e.char.MP = 100
				e.pets.Battle = battle
				if tc.same {
					e.pets.Battle = ride
				}
				setPetHP(w, e.pets.Pets[battle], 100)
				p := e.pets.Pets[ride]
				setPetHP(w, p, 50)
				before := p.HP
				wantMP := 100
				if tc.heal {
					wantMP -= spirit.MagicMP
				}
				if got := w.tickFieldRecovery(e); got != tc.heal || (p.HP > before) != tc.heal || e.char.MP != wantMP {
					t.Errorf("healed=%v hp=%d->%d MP=%d want %d", got, before, p.HP, e.char.MP, wantMP)
				}
			})
		})
	}
}

func TestResidentScriptRecoveryRideHP(t *testing.T) {
	base := []string{"1", "65", "70", "25", "1", "1", "0", "0"}
	for _, arg := range []string{"-1", "96", "abc"} {
		if _, ok := residentScriptRecovery(append(base, arg)); ok {
			t.Errorf("accepted %q", arg)
		}
	}
	for _, args := range [][]string{base[:6], base, append(base, "0"), append(base, "95")} {
		r, ok := residentScriptRecovery(args)
		if !ok || r.separateRideHP != (len(args) == 9) || r.petHP != 70 || (len(args) == 9 && r.rideHP != data.Atoi(args[8])) {
			t.Errorf("%v: %+v", args, r)
		}
	}
}

func TestPlayerTrainingCampaignMountUsesSeparateRecoveryThreshold(t *testing.T) {
	w, _, _ := setup(t)
	id, battle, _, ride, _, _ := petSwapOwner(t, w, "ridecampaign", proto.AssistConfig{})
	w.ConfigureAssist(id, proto.AssistConfig{PetHP: 80, SeparateRideHP: true, RideHP: 40})
	w.Do(func() {
		e := w.players[id]
		e.char.HP, _ = w.maxHPMP(e)
		setPetHP(w, e.pets.Pets[battle], 100)
		setPetHP(w, e.pets.Pets[ride], 60)
		if w.checkPlayerTrainingVitals(e, true) {
			t.Error("healthy mount paused by battle pet threshold")
		}
		e.assist.petHP, e.assist.rideHP = 40, 80
		if !w.checkPlayerTrainingVitals(e, true) {
			t.Error("campaign ignored injured mount")
		}
		e.assist.rideHP = 0
		setPetHP(w, e.pets.Pets[ride], 15)
		if !w.checkPlayerTrainingVitals(e, true) {
			t.Error("campaign lost its safety threshold")
		}
	})
}

func TestPlayerTrainingMountPauseRecovery(t *testing.T) {
	w, _, game := setup(t)
	id, _, _, ride, _, _ := petSwapOwner(t, w, "ride-resume", proto.AssistConfig{})
	spirit := fieldAssistTestSpirit(game)
	if spirit == nil {
		t.Fatal("missing spirit")
	}
	w.ConfigureAssist(id, proto.AssistConfig{PetHP: 25, SeparateRideHP: true, RideHP: 60, Spirits: true})
	w.Do(func() {
		e := w.players[id]
		e.char.HP, _ = w.maxHPMP(e)
		e.char.MP = 0
		task := &playerAssistTask{plan: activities.Plan{ID: "mount-resume", Title: "测试"}, state: "running"}
		e.assistTask = task
		e.pets.Battle = ride
		p := e.pets.Pets[ride]
		setPetHP(w, p, 50)
		if w.checkPlayerTrainingVitals(e, false) {
			t.Error("non-campaign used the mount pause line")
			task.state = "running"
		}
		if !w.checkPlayerTrainingVitals(e, true) || task.resume.rideHP != 80 || task.resume.petHP != 0 {
			t.Errorf("wrong resume condition: %+v", task.resume)
		}
		task.state = "running"
		e.assist.petHP = 0
		setPetHP(w, p, 20)
		if !w.checkPlayerTrainingVitals(e, true) || task.resume.rideHP != 80 || task.resume.petHP != 0 {
			t.Errorf("dual pet lost enabled mount threshold: %+v", task.resume)
		}
		e.pets.Ride = -1
		if !w.assistResumeMet(e, task.resume) {
			t.Error("dismount did not clear mount pause")
		}
		e.pets.Ride = ride
		setPetHP(w, p, 65)
		before := p.HP
		e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
		e.char.MP = 100
		if !w.tickFieldRecovery(e) || p.HP <= before {
			t.Error("mount recovery stopped between trigger and resume thresholds")
		}
		setPetHP(w, p, 85)
		if !w.assistResumeMet(e, task.resume) || w.tickFieldRecovery(e) {
			t.Error("mount recovery did not stop when ready")
		}
		setPetHP(w, p, 65)
		e.assist.rideHP = 0
		if w.tickFieldRecovery(e) {
			t.Error("disabled mount care spent MP")
		}
	})
}

func TestPlayerTrainingPartialMountRecovery(t *testing.T) {
	for _, dual := range []bool{false, true} {
		w, _, game := setup(t)
		id, battle, _, ride, _, _ := petSwapOwner(t, w, "ride-partial", proto.AssistConfig{})
		w.ConfigureAssist(id, proto.AssistConfig{PetHP: 25, SeparateRideHP: true, RideHP: 60, Medicine: true})
		w.Do(func() {
			e := w.players[id]
			e.char.HP, _ = w.maxHPMP(e)
			task := &playerAssistTask{plan: activities.Plan{ID: "mount-partial", Title: "测试"}, state: "running"}
			e.assistTask = task
			setPetHP(w, e.pets.Pets[battle], 100)
			p := e.pets.Pets[ride]
			maxHP := w.petMaxHP(p)
			if dual {
				e.pets.Battle = ride
				e.assist.petHP, e.assist.rideHP = 60, 25
			}
			p.HP = (maxHP*60 - 1) / 100
			for i := range 12 {
				e.inv[data.EquipSlots+i] = w.newItem(game.Items[1234])
			}
			if !w.checkPlayerTrainingVitals(e, true) || p.HP*100 < 60*maxHP || p.HP*100 >= 80*maxHP ||
				task.state != "paused" || (dual && task.resume.petHP != 80) || (!dual && task.resume.rideHP != 80) || w.countItem(e, 1234) != 11 {
				t.Errorf("after first heal hp=%d/%d state=%s resume=%+v", p.HP, maxHP, task.state, task.resume)
				return
			}
			for range 11 {
				if w.assistResumeMet(e, task.resume) {
					break
				}
				if !w.tickFieldRecovery(e) {
					t.Error("stopped before resume")
					return
				}
			}
			if p.HP*100 < 80*maxHP || w.tickFieldRecovery(e) {
				t.Error("wrong recovery boundary")
				return
			}
			w.advanceAssistTask(e, task)
			if task.state != "running" {
				t.Errorf("state after recovery: %s", task.state)
			}
		})
	}

}
func TestPlayerTrainingExplicitEncounterHoldOverridesMountPause(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	char := newChar(t, db, "ride-policy", 100, 459, 490)
	char.Hometown, char.Elder, char.Level, char.Vital = 1, -1, 8, 20
	w.Enter(char, &fakeClient{})
	id := int(char.ID)
	w.ConfigureAssist(id, proto.AssistConfig{SeparateRideHP: true, RideHP: 60, PauseEncounterHP: 30, ResumeEncounterHP: 50})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trainingCampaignID, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		e.char.HP, _ = w.maxHPMP(e)
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		slot := e.pets.free()
		e.pets.Pets[slot], e.pets.Ride = pet, slot
		setPetHP(w, pet, 20)
		w.tickPlayerAssistTasks()
		if !e.assist.encounterRecovery.paused || e.floor != 100 {
			t.Error("did not hold at 20%")
		}
		setPetHP(w, pet, 55)
		w.tickPlayerAssistTasks()
		if e.assist.encounterRecovery.paused || e.floor != fishingElderHouse {
			t.Error("explicit 50% resume must override campaign default")
		}
	})
}

func TestPlayerTrainingRecoveryConfigChange(t *testing.T) {
	w, _, _ := setup(t)
	id, _, _, ride, _, _ := petSwapOwner(t, w, "ride-update", proto.AssistConfig{})
	cfg := proto.AssistConfig{SeparateRideHP: true, RideHP: 60}
	w.ConfigureAssist(id, cfg)
	w.Do(func() {
		e := w.players[id]
		e.char.HP, _ = w.maxHPMP(e)
		setPetHP(w, e.pets.Pets[ride], 55)
		e.assistTask = &playerAssistTask{plan: activities.Plan{ID: "ride-update", Title: "测试"}, training: &playerAssistTraining{}, state: "running"}
		w.checkPlayerTrainingVitals(e, true)
		if e.assistTask.resume.rideHP != 80 {
			t.Error("missing initial mount hold")
		}
	})
	cfg.PauseEncounterHP, cfg.ResumeEncounterHP = 30, 70
	w.ConfigureAssist(id, cfg)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask.state != "running" || e.assist.encounterRecovery.paused {
			t.Error("still waiting for old mount threshold")
		}
		w.pausePlayerAssistTaskFor(e, assistReasonUser, "手动暂停")
	})
	cfg.PauseEncounterHP = 0
	w.ConfigureAssist(id, cfg)
	w.Do(func() {
		if w.players[id].assistTask.state != "paused" {
			t.Error("manual pause cleared")
		}
	})
}

func TestPlayerTrainingRecoveryRechecksReplacement(t *testing.T) {
	w, _, _ := setup(t)
	id, battle, next, _, _, _ := petSwapOwner(t, w, "ride-replace", proto.AssistConfig{})
	w.ConfigureAssist(id, proto.AssistConfig{PetHP: 60, SeparateRideHP: true, PetSwap: true, PetSwapHP: 55})
	w.Do(func() {
		e := w.players[id]
		e.char.HP, _ = w.maxHPMP(e)
		task := &playerAssistTask{plan: activities.Plan{ID: "ride-replace", Title: "测试"}, state: "running"}
		e.assistTask = task
		setPetHP(w, e.pets.Pets[battle], 50)
		setPetHP(w, e.pets.Pets[next], 78)
		if !w.checkPlayerTrainingVitals(e, true) || e.pets.Battle != next || task.state != "running" || w.checkPlayerTrainingVitals(e, true) {
			t.Error("new battle pet inherited old pet's resume line")
		}
		setPetHP(w, e.pets.Pets[next], 50)
		if !w.checkPlayerTrainingVitals(e, true) || task.state != "paused" {
			t.Error("low replacement should pause")
			return
		}
		setPetHP(w, e.pets.Pets[battle], 78)
		e.pets.Battle = battle
		if !w.assistResumeMet(e, task.resume) {
			t.Error("manual replacement did not clear old hold")
		}
	})
}
