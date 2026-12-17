package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPlayerAssistRebirthUsesNativeRequirementsAndConfirmation(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "assist-character-rebirth", spiritKingFloor, 29, 57)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var prompt string
	var guardian *Pet
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points = 80, 0
		if _, reason := w.characterRebirthReadiness(e); !strings.Contains(reason, "碧青洞窟") {
			t.Errorf("missing native cave prerequisites: %s", reason)
		}
		for _, ev := range transNeedEvents {
			e.setEventDone(ev)
		}
		guardian = w.petFromEnemy(game.Battle.Enemies[1373])
		w.addPet(e, guardian)
		e.char.Points = 2
		if entry := w.playerAssistRebirthEntry(e); entry.Rebirth != "" || !strings.Contains(entry.Reason, "属性点") {
			t.Errorf("point allocation should be required before requesting consent: %+v", entry)
		}
		e.char.Points = 0
		e.pets.Pets[1] = &Pet{TempNo: transPetRebel, Level: 80}
		if entry := w.playerAssistRebirthEntry(e); entry.Rebirth != "" || !strings.Contains(entry.Reason, "玛蕾菲雅") || !strings.Contains(entry.Reason, "普通寄放剩 5 格，每只 370 石币") {
			t.Errorf("character script must not trigger native pet rebirth or removal: %+v", entry)
		}
		e.pets.Pets[1] = nil
		prompt = w.playerAssistRebirthEntry(e).Rebirth
		if !strings.Contains(prompt, guardian.displayName()) || !strings.Contains(prompt, "1 级") {
			t.Errorf("missing explicit native consequences in prompt: %s", prompt)
		}
		if strings.Contains(prompt, "魔界之门碎片") {
			t.Errorf("prompt should mention shards only when carrying them: %s", prompt)
		}
		e.inv[data.EquipSlots] = w.newItem(game.Items[transShard])
		if shardPrompt := w.playerAssistRebirthEntry(e).Rebirth; !strings.Contains(shardPrompt, "魔界之门碎片") {
			t.Errorf("first rebirth also removes carried shards (#83): %s", shardPrompt)
		}
		e.inv[data.EquipSlots] = nil
	})
	if t.Failed() {
		return
	}
	for _, confirmation := range []string{"", "另一只宠物"} {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: confirmation})
		w.Do(func() {
			w.tickPlayerAssistTasks()
			e := w.players[id]
			if e.assistTask != nil || e.char.Trans != 0 || e.pets.Pets[0] != guardian {
				t.Error("missing or stale approval must leave the character and guardian unchanged")
			}
		})
	}
	// A differently named eligible pet after consent must not be handed over.
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: prompt})
	w.Do(func() {
		e := w.players[id]
		other := w.petFromEnemy(game.Battle.Enemies[1373])
		other.Name = "另一个守护兽"
		e.pets.Pets[0] = other
		w.tickPlayerAssistTasks()
		if e.assistTask != nil || e.char.Trans != 0 || e.pets.Pets[0] != other {
			t.Error("changing the selected guardian must invalidate the current run")
		}
		e.pets.Pets[0] = guardian
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: prompt})
	w.Do(func() {
		e := w.players[id]
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 90 {
			if e.assistTask == nil || e.assistTask.state != "running" {
				break
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		if e.assistTask != nil || e.char.Trans != 1 || e.char.Level != 1 || e.floor == spiritKingFloor ||
			transFindPet(e, func(pet *Pet) bool { return pet == guardian }) >= 0 {
			t.Errorf("expected native rebirth and village arrival, got level %d, rebirth %d, floor %d", e.char.Level, e.char.Trans, e.floor)
		}
	})
	if w.Panics() != 0 {
		t.Error("rebirth script panicked")
	}
}

func TestPlayerRebirthPartyRespectsNativeGates(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "rebirth-party-route", 32001, 29, 3)
	c.Level, c.Points = 80, 0
	w.Enter(c, &fakeClient{})
	id := int(c.ID)
	var companion *entity
	var confirmation string
	exChar(w, id, func(e *entity) {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.Rules.EncounterRate = 0
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		w.addPet(e, w.petFromEnemy(game.Battle.Enemies[1373]))
		companion = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
		w.joinPartyMain(companion, e)
		entry := w.playerAssistRebirthEntry(e)
		if entry.Reason != "" || entry.Rebirth == "" {
			t.Errorf("party leader could not start inside the cave: %+v", entry)
		}
		confirmation = entry.Rebirth
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: confirmation})
	clock, now := w.now, w.now()
	advance := func(e *entity, untilFloor int) {
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 3600 {
			if e.floor == untilFloor || e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
				return
			}
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
	}
	finishBoss := func(e *entity, boss, landing int) {
		if e.floor != boss || e.fight == nil || companion.fight == nil || e.fight.room != companion.fight.room {
			t.Errorf("party did not reach native boss %d together (leader on %d, companion on %d)", boss, e.floor, companion.floor)
			return
		}
		// Exercise the native post-win callback without depending on battle rolls.
		room := e.fight.room
		for _, fighter := range e.fight.b.F {
			if fighter != nil && fighter.Enemy() {
				fighter.HP = 0
			}
		}
		e.fight.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
		w.aiBattleCommands(companion)
		w.tryResolve(room)
		if e.floor != landing || companion.floor != landing || !e.isLeader() || companion.party != e.party {
			t.Errorf("native boss win did not move the party to %d together", landing)
		}
	}
	exChar(w, id, func(e *entity) {
		advance(e, 0)
		finishBoss(e, 32010, 32011)
		if t.Failed() {
			return
		}
		advance(e, 0)
		if e.floor != 32016 || companion.floor != 32016 || e.assistTask == nil ||
			e.assistTask.state != "paused" || !strings.Contains(e.assistTask.detail, "先离开队伍") {
			t.Errorf("native solo gate failed to pause the party on floor 32016")
			return
		}
		w.leaveParty(e, false)
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "resume"})
	exChar(w, id, func(e *entity) {
		advance(e, 32017)
		if e.floor != 32017 || e.assistTask == nil || e.assistTask.state != "running" {
			t.Error("the same script did not resume through the native solo gate")
			return
		}
		// Recreate a party whose other member already crossed the solo gate.
		w.placeOnFloor(companion, e.floor, e.x, e.y, e.dir)
		w.joinPartyMain(companion, e)
		advance(e, 0)
		finishBoss(e, 32020, spiritKingFloor)
		if t.Failed() {
			return
		}
		advance(e, 0)
		if e.assistTask == nil || e.assistTask.state != "paused" ||
			!strings.Contains(e.assistTask.detail, "精灵王房间守门人") || e.char.Trans != 0 {
			t.Error("expected the final solo gate to pause before rebirth")
		}
	})
}

func TestPlayerRebirthDepartsOtherHometownsWithNativeFeather(t *testing.T) {
	for _, village := range []struct {
		name            string
		floor, hometown int
	}{
		{"F1000", 1000, 0},
		{"F3000", 3000, 2},
		{"F4000", 4000, 3},
		{"Fishing", fishingVillage, 1},
	} {
		t.Run(village.name, func(t *testing.T) {
			w, db, game := setup(t)
			floor := game.Floors[village.floor]
			x, y := -1, -1
			for tile := range floor.Tiles {
				if tx, ty := tile%floor.W, tile/floor.W; game.Tiles.Walkable(floor, tx, ty) {
					x, y = tx, ty
					break
				}
			}
			if x < 0 {
				t.Fatal("missing a walkable village tile")
			}
			c := newChar(t, db, "rebirth-village-departure", village.floor, x, y)
			c.Level, c.Points, c.Hometown = 80, 0, village.hometown
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			exChar(w, id, func(e *entity) {
				if e.floor != village.floor {
					t.Errorf("character must enter the requested village, got %d", e.floor)
				}
				for _, event := range transNeedEvents {
					e.setEventDone(event)
				}
				w.addPet(e, w.petFromEnemy(game.Battle.Enemies[1373]))
				for _, item := range game.Items {
					if playerFeatherFits(e, item, 5000) {
						w.addItem(e.inv, w.newItem(item))
						break
					}
				}
				if w.residentQuestFeatherCount(e, "feather:5000") != 1 {
					t.Error("fixture must use one original Forde feather")
				}
				for _, protected := range []int{2609, 2704} {
					slot := w.addItem(e.inv, w.newItem(game.Items[protected]))
					if slot < 0 {
						t.Error("fixture ran out of bag space")
						return
					}
					if entry := w.playerAssistRebirthEntry(e); !strings.Contains(entry.Reason, "任务物品") || entry.Rebirth != "" {
						t.Errorf("automated feather must advise that it would remove item %d: %+v", protected, entry)
					}
					e.inv[slot] = nil
				}
			})
			w.AssistCatalog(id)
			catalog, _ := find[*proto.AssistCatalog](client.take())
			var approval string
			if catalog != nil {
				for _, script := range catalog.Scripts {
					if script.ID == residentRebirthScript.ID && script.Reason == "" && strings.Contains(script.Ticket, "福尔德") {
						approval = script.Rebirth
					}
				}
			}
			if approval == "" {
				t.Fatal("native catalog did not offer an eligible departure with a Forde feather")
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "start", ConfirmRebirth: approval})
			exChar(w, id, func(e *entity) {
				w.tickPlayerAssistTasks()
				if e.floor != village.floor || e.x != x || e.y != y || e.assistTask == nil || e.assistTask.state != "paused" ||
					w.residentQuestFeatherCount(e, "feather:5000") != 1 || e.char.Trans != 0 {
					t.Error("unconfirmed feather must leave the character and inventory unchanged")
				}
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: residentRebirthScript.ID, Action: "resume", ConfirmTicket: true})
			exChar(w, id, func(e *entity) {
				w.tickPlayerAssistTasks()
				_, next, reason := w.playerRebirthApproach(e)
				if e.floor != 5000 || e.assistTask == nil || e.assistTask.state != "running" ||
					w.residentQuestFeatherCount(e, "feather:5000") != 0 || reason != "" || next.Target.To != 300 {
					t.Errorf("confirmed feather must land at Forde and resume the overland route, floor=%d next=%+v reason=%s", e.floor, next, reason)
				}
			})
		})
	}
}

func TestResidentFifthRebirthHandsOverFourGuardians(t *testing.T) {
	w, db, game := setup(t)
	c := newChar(t, db, "fifth-rebirth", spiritKingFloor, 31, 28)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.Trans, e.char.Points = 100, 4, 0
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		horse := w.petFromEnemy(game.Battle.Enemies[1797])
		e.pets.Pets[0] = horse
		for i, kind := range transGuardians {
			if got := residentMissingRebirthGuardian(e); got != kind {
				t.Errorf("next guardian %d, want %d", got, kind)
				return
			}
			e.pets.Pets[4-i] = &Pet{TempNo: kind, Level: 50}
		}
		if residentMissingRebirthGuardian(e) != 0 {
			t.Error("four guardians should qualify")
			return
		}
		npc := w.residentRebirthNPC(e)
		if npc == nil || !w.runCharacterRebirthDialogue(e, npc) {
			t.Error("fifth rebirth dialogue failed")
			return
		}
		if e.char.Trans != 5 || e.char.Level != 1 || e.pets.Pets[0] != horse || e.floor == spiritKingFloor {
			t.Errorf("unexpected handover result: trans=%d level=%d floor=%d", e.char.Trans, e.char.Level, e.floor)
		}
		for _, kind := range transGuardians {
			if transFindPet(e, func(p *Pet) bool { return p.TempNo == kind }) >= 0 {
				t.Errorf("guardian %d was not handed over", kind)
			}
		}
	})
}

func TestResidentStoresIdleBanginoForThirdGuardian(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 60, 50)
		e.char.Level, e.char.Trans, e.char.Gold = 103, 2, 62668
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		for i, kind := range []int{244, 192, 272, 903, 94} {
			for _, enemy := range game.Battle.Enemies {
				if enemy.TempNo == kind {
					e.pets.Pets[i] = w.petFromEnemy(enemy)
					break
				}
			}
		}
		e.pets.Battle, e.pets.Ride = 3, 1
		pet := e.pets.Pets[4]
		pet.Owner = e.char.ID
		w.placeOnFloor(e, fishingOutskirts, 114, 662, 0)
		e.char.Gold = 62668
		if !w.prepareResidentGuardianSlot(e) || e.floor != w.elderPos(e).Floor || e.char.Gold != 62668 {
			t.Errorf("failed to recall for guardian space: floor=%d gold=%d", e.floor, e.char.Gold)
		}
		clerk := w.residentPetStorageClerk(e)
		w.placeOnFloor(e, clerk.floor, clerk.x+1, clerk.y, 0)
		e.pets.Standby = 1 << 4
		if w.prepareResidentGuardianSlot(e) {
			t.Error("standby pet selected for storage")
		}
		e.pets.Standby = 0
		if !w.prepareResidentGuardianSlot(e) || e.pets.Pets[4] != nil || poolFree(e) != 1 || e.pets.Pool[0].TempNo != 94 {
			t.Errorf("native deposit failed, free=%d stored=%d", e.pets.freeCount(), len(e.pets.Pool))
		}
	})
}

func TestFixedResidentReadyForRebirthSkipsHeroDetour(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		library := filepath.Join(t.TempDir(), "scripts.json")
		if err := os.WriteFile(library, []byte(`{"Version":1,"Programs":[]}`), 0600); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(library); err != nil {
			t.Error(err)
			return
		}
		w.EnableFixedResidentLevelingCampaign()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:shell"
		e := w.placeAIActor(p, fishingVillage, 56, 48)
		e.char.Level = 103
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		e.pets.Pets[3] = &Pet{TempNo: transGuardians[0]}
		if !w.fixedResidentReadyForRebirth(e) {
			t.Errorf("eligible resident missed: %s", w.characterRebirthQualification(e))
			return
		}
		for _, id := range []string{"hero-island-entry", "hero-water-stone"} {
			program := w.aiActors.activityScripts[id]
			if program == nil || !residentUnrelatedActivityScript(program) {
				t.Errorf("unexpected activity registration for %s", id)
				continue
			}
			for _, bid := range []residentBid{{Goal: "quest", Quest: id}, {Goal: "script", Script: program.ID}} {
				if w.runResidentScoredAction(e, bid) {
					t.Errorf("accepted obsolete bid %+v", bid)
				}
			}
		}
		if residentUnrelatedActivityScript(&residentFreightScript) || residentUnrelatedActivityScript(&residentDarkCaveEntryScript) {
			t.Error("freight or rebirth route classified as detour")
		}
		e.pets.Pets[3] = nil
		if w.fixedResidentReadyForRebirth(e) {
			t.Error("missing guardian still marked ready")
		}
	})
}

// The guardian-space recall from training shares the campaign recall interval
// (#681). A native refusal (a return-restricted item) must not use up the
// interval, a recall that happens must, and once the interval has run out the
// resident is recalled again and deposits the idle pet.
func TestResidentGuardianSlotRecallIsSpaced(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 60, 50)
		r := p.resident
		e.char.Level, e.char.Trans, e.char.Gold = 103, 2, 62668
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		for i, kind := range []int{244, 192, 272, 903, 94} {
			for _, enemy := range game.Battle.Enemies {
				if enemy.TempNo == kind {
					e.pets.Pets[i] = w.petFromEnemy(enemy)
					break
				}
			}
		}
		e.pets.Battle, e.pets.Ride = 3, 1
		e.pets.Pets[4].Owner = e.char.ID
		if e.pets.freeCount() != 0 || residentMissingRebirthGuardian(e) == 0 {
			t.Fatal("fixture needs a full pet bag and a missing guardian")
		}
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		home := w.elderPos(e).Floor

		// Native refusal: a return-restricted item keeps it in the field.
		def := game.Items[2517]
		if def == nil || !def.DropAtLogout {
			t.Fatal("fixture needs an original return-restricted item")
		}
		w.placeOnFloor(e, fishingOutskirts, 114, 662, 0)
		e.inv[data.EquipSlots] = w.newItem(def)
		if w.prepareResidentGuardianSlot(e) || e.floor != fishingOutskirts {
			t.Fatalf("recalled while carrying a return-restricted item: floor=%d", e.floor)
		}
		if !r.campaignRecallRetry.IsZero() {
			t.Fatal("a refused recall used up the recall interval")
		}
		e.inv[data.EquipSlots] = nil

		// Recall happens and starts the interval.
		if !w.prepareResidentGuardianSlot(e) || e.floor != home {
			t.Fatalf("no recall for guardian space: floor=%d", e.floor)
		}
		if !r.campaignRecallRetry.Equal(now.Add(residentCampaignRecallRetry)) {
			t.Fatalf("recall interval = %v, want %v", r.campaignRecallRetry.Sub(now), residentCampaignRecallRetry)
		}

		// Back in the field within the interval: no second recall.
		w.placeOnFloor(e, fishingOutskirts, 114, 662, 0)
		now = now.Add(residentCampaignRecallRetry - time.Second)
		if w.prepareResidentGuardianSlot(e) || e.floor != fishingOutskirts {
			t.Fatalf("recalled again within the interval: floor=%d", e.floor)
		}

		// Interval over: recalled, then deposits the idle Bangino natively.
		now = now.Add(time.Second)
		if !w.prepareResidentGuardianSlot(e) || e.floor != home {
			t.Fatalf("no recall after the interval: floor=%d", e.floor)
		}
		clerk := w.residentPetStorageClerk(e)
		w.placeOnFloor(e, clerk.floor, clerk.x+1, clerk.y, 0)
		if !w.prepareResidentGuardianSlot(e) || e.pets.Pets[4] != nil || poolFree(e) != 1 || e.pets.Pool[0].TempNo != 94 {
			t.Errorf("deposit after the interval failed: free=%d stored=%d", e.pets.freeCount(), len(e.pets.Pool))
		}
	})
}

func TestDarkChainTwelfthFloorGuardianSelection(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "dark-chain-handoff", 32012, 12, 12)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		for i, name := range []string{"地", "水", "火", "风"} {
			e.char.Trans = i
			if hint := guardianStop(e); !strings.Contains(hint, name+"守护兽") {
				t.Errorf("turn %d: %s", i+1, hint)
			}
		}
		e.char.Trans = 4
		e.pets.Pets[0] = &Pet{TempNo: 693}
		e.pets.Pets[1] = &Pet{TempNo: 694, Away: true}
		if hint := guardianStop(e); !strings.Contains(hint, "水、火、风") || !strings.Contains(hint, "需 3 个") {
			t.Error(hint)
		}
		e.pets.Pets[1].Away = false
		e.pets.Pets[2] = &Pet{TempNo: 695}
		e.pets.Pets[3] = &Pet{TempNo: 696}
		if hint := guardianStop(e); hint != "" {
			t.Error(hint)
		}
		e.char.Trans = 5
		e.pets.Pets[0] = nil
		if hint := guardianStop(e); hint != "" {
			t.Error("sixth rebirth has its own requirements", hint)
		}
	})
}

func TestSixthCatalogPreparation(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "six-prep", 1000, 86, 98)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	elder := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
	elder.Trans = 1
	w.Do(func() {
		e := w.players[id]
		e.char.Trans = 5
		e.setEventDone(175)
		w.addPet(e, elder)
		for i := 0; i < 14; i++ {
			e.inv[data.EquipSlots+i] = w.newItem(g.Items[transShard])
		}
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[transShard])})
	})
	check := func(link bool, want, avoid []string) {
		t.Helper()
		client.take()
		w.AssistCatalog(id)
		catalog, _ := find[*proto.AssistCatalog](client.take())
		if catalog == nil {
			t.Fatal("missing catalog")
		}
		seen := map[string]bool{}
		for _, a := range catalog.Scripts {
			if a.ID == "quest:hero-island-rescue" && a.Native {
				seen[a.ID] = true
			}
			if a.ID != darkChainID && a.ID != residentRebirthScript.ID {
				continue
			}
			seen[a.ID] = true
			for _, s := range want {
				if !strings.Contains(a.Purpose, s) {
					t.Errorf("missing %s: %s", s, a.Purpose)
				}
			}
			for _, s := range avoid {
				if strings.Contains(a.Purpose, s) {
					t.Errorf("unexpected %s: %s", s, a.Purpose)
				}
			}
		}
		found := false
		for _, h := range catalog.Handoffs {
			if h.Group == "sixth-rescue" && h.Script == "quest:hero-island-rescue" {
				found = true
			}
		}
		if found != link || len(seen) != 3 {
			t.Fatalf("link %t rows %v", found, seen)
		}
	}
	check(true, []string{"寻找失踪的孙女", "泪之石", "雷尔下段", "缺二转长老宠", "14/15", "还差 1 个", shardWarning}, []string{"雷尔上段"})
	w.Do(func() {
		e := w.players[id]
		elder.Trans = 2
		for _, ev := range transSixEvents {
			e.setEventDone(ev)
		}
		for i := 14; i < 16; i++ {
			e.inv[data.EquipSlots+i] = w.newItem(g.Items[transShard])
		}
	})
	check(false, []string{"四项前置任务已完成", "二转长老宠在宠物栏第 1 格", "16/15", shardWarning}, []string{"待完成", "还差", "缺二转"})
	w.Do(func() { e := w.players[id]; e.char.Trans = 4; setFlag(&e.char.EndEvents, 63, false) })
	check(false, []string{shardWarning}, []string{"六转准备", "16/15"})
}

func TestResidentFifthRebirthPreparesRemainingGuardianSlots(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 60, 50)
		e.char.Level, e.char.Trans, e.char.Gold = 103, 4, 62668
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		for i, kind := range []int{693, 694, 903, 94} {
			for _, enemy := range game.Battle.Enemies {
				if enemy.TempNo == kind {
					e.pets.Pets[i] = w.petFromEnemy(enemy)
					break
				}
			}
			if e.pets.Pets[i] == nil || e.pets.Pets[i].TempNo != kind {
				t.Errorf("missing pet %d", kind)
				return
			}
			e.pets.Pets[i].Owner = e.char.ID
		}
		e.pets.Pets[4] = nil
		e.pets.Battle, e.pets.Ride = 2, -1
		if !strings.Contains(w.darkChainEntry(e).Purpose, "请再腾出 1 个宠物空位") {
			t.Error("human guide missing remaining slot")
		}
		w.placeOnFloor(e, fishingOutskirts, 114, 662, 0)
		if w.prepareResidentGuardianSlot(e) || e.floor != fishingOutskirts {
			t.Error("unnecessary recall")
		}
		clerk := w.residentPetStorageClerk(e)
		w.placeOnFloor(e, clerk.floor, clerk.x+1, clerk.y, 0)
		e.pets.Standby = 1 << 3
		if w.prepareResidentGuardianSlot(e) {
			t.Error("standby pet selected")
		}
		e.pets.Standby = 0
		before := e.char.Gold
		if !w.prepareResidentGuardianSlot(e) || e.pets.freeCount() != 2 || e.pets.Pool[0] == nil || e.pets.Pool[0].TempNo != 94 || e.char.Gold >= before {
			t.Error("did not store only idle pet for remaining guardians")
			return
		}
		after := e.char.Gold
		if w.prepareResidentGuardianSlot(e) || e.char.Gold != after || residentMissingRebirthGuardian(e) != 695 || strings.Contains(w.darkChainEntry(e).Purpose, "请再腾出") {
			t.Error("incorrect remaining preparation")
		}
	})
}
