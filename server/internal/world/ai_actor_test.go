package world

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestAIActorCompanionLifecycle(t *testing.T) {
	w, db, g := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "airecruit", h.Floor, h.X, h.Y)
	c.Level = 5
	player := &fakeClient{}
	w.Enter(c, player)
	player.take()
	id := int(c.ID)
	var loadErr error
	w.Do(func() {
		loadErr = w.LoadAIActors(context.Background(), 1, 2)
		if loadErr == nil {
			w.tickAIActors()
			w.aiActors.nextTick = time.Now().Add(time.Hour)
		}
	})
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	for _, msg := range player.take() {
		if appear, ok := msg.(*proto.ObjAppear); ok {
			for _, obj := range appear.Objs {
				if obj.ID >= aiActorIDBase {
					t.Fatalf("an autonomous actor spawned beside the player: %#v", obj)
				}
			}
		}
	}

	w.Chat(id, "near", "/companion", 0, 1)
	var p *aiActorProfile
	step, ok := walkableStep(g, g.Floors[h.Floor], h.X, h.Y)
	if !ok {
		t.Fatal("no walkable step")
	}
	w.Do(func() {
		leader := w.players[id]
		if leader.party == nil {
			return
		}
		actor := leader.party.slots[1]
		if actor != nil && actor.aiActor != nil {
			p = actor.aiActor
			if actor.pets.Battle != 0 || actor.inv[data.SlotArm] == nil {
				t.Error("companion missing starting pet or weapon")
			}
		}
	})
	if p == nil || p.char.Level != 5 {
		t.Fatalf("expected matching level-five profile, got %v", p)
	}
	var followerID int
	w.Do(func() {
		o := p.petFollower
		if o == nil || chebyshev(p.entity, o) > 1 || o.ground != nil || p.entity.pets.Pets[0] == nil {
			t.Error("companion did not display its active pet on the map")
			return
		}
		followerID = o.id
	})
	seenPet := false
	for _, msg := range player.take() {
		if appear, ok := msg.(*proto.ObjAppear); ok {
			for _, obj := range appear.Objs {
				seenPet = seenPet || obj.ID == followerID && obj.Kind == "pet"
			}
		}
	}
	if !seenPet {
		t.Fatal("the nearby client did not receive the pet sprite")
	}

	w.Move(id, h.X, h.Y, step)
	w.Do(func() {
		if p.entity.x != h.X || p.entity.y != h.Y {
			t.Error("companion did not follow the party leader")
		}
		bd := g.Battle
		e := bd.Enemies[1]
		spec := battle.EnemySpec{Enemy: e, Temp: bd.Temps[e.TempNo], Level: 5}
		foe := battle.NewEnemy(spec, battle.EnemySlot(0), bd.Skills, w.rnd)
		foe.HP, foe.MaxHP, foe.Exp, foe.Quick = 1, 1, 10000, 1
		foe.Def = 0
		p.entity.char.Exp = bd.NextLevelExp(5) - 1
		w.startBattleWith(w.players[id], []*battle.Fighter{foe}, nil, func(string, []*entity) {})
		if p.petFollower != nil || p.entity.fight.pet < 0 || w.floors[p.entity.floor][followerID] != nil {
			t.Error("the displayed pet did not move from the map into the battle")
		}
	})
	w.BattleCommand(id, "guard", -1, -1)
	w.Do(func() {
		for range 5 {
			if p.entity.fight == nil {
				break
			}
			ft := p.entity.fight
			w.aiBattleCommands(p.entity)
			if ft.cmd == nil || ft.petCmd == nil {
				t.Error("companion or pet failed to submit a command")
				break
			}
			w.tryResolve(ft.room)
			if leader := w.players[id]; leader.fight != nil {
				leader.fight.cmd = &battle.Command{Kind: battle.Guard}
			}
		}
		if p.entity.fight != nil || p.entity.char.Level <= 5 {
			t.Errorf("combat did not finish with native XP and leveling; level=%d", p.entity.char.Level)
		}
		if p.petFollower == nil {
			t.Error("the pet did not return to the map after the fight")
		}
	})
	w.Chat(id, "near", "/companion dismiss", 0, 1)
	w.Do(func() {
		if p.entity != nil || p.petFollower != nil || p.owner != nil || w.players[id].party != nil {
			t.Error("companion was not removed from party and map")
		}
	})
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		saved, err := db.GetKV(context.Background(), p.key)
		if err != nil {
			t.Fatal(err)
		}
		var stored store.Character
		if json.Unmarshal([]byte(saved), &stored) == nil && stored.ID == p.char.ID && stored.Level > 5 && stored.Pets != "" && stored.Items != "" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("missing persisted profile state after battle")
}

func TestLegacyAIResidentRidesAndItsOtherPetAttacks(t *testing.T) {
	w, db, game := setup(t)
	ctx := context.Background()
	const id = aiActorIDBase + 500008
	const key = "ai-player:v1:1:reef"
	var legacy string
	w.Do(func() {
		bag := w.StarterPetBag(1, id)
		raw, err := json.Marshal(aiActorSave{Character: store.Character{
			ID: id, Level: 3, Sprite: data.PlayerSprites[aiCompanionProfiles*4], HP: -1, MP: 100,
			Hometown: 1, Pets: bag, Vital: 9, Str: 8, Tgh: 10, Dex: 10,
		}})
		if err != nil {
			t.Error(err)
			return
		}
		legacy = string(raw)
	})
	if err := db.PutKV(ctx, key, legacy); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		if err := w.LoadAIActors(ctx, 1, DefaultAIResidents); err != nil {
			t.Error(err)
			return
		}
		for _, resident := range w.aiActors.profiles {
			if resident.key == "ai-player:v1:1:samugir-maple" {
				w.startAIResident(resident)
				if a := resident.entity; a == nil || a.pets.Battle < 0 || a.pets.Ride < 0 || a.pets.Battle == a.pets.Ride {
					t.Error("Samugir demonstration resident did not get separate battle and riding pets")
				}
			}
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.startAIResident(p)
		e := p.entity
		if e == nil || e.pets.Battle != 0 || e.pets.Ride <= 0 || e.char.Charm != data.InitialCharm {
			t.Error("legacy profile did not set up a battle pet and a separate valid mount")
			return
		}
		if e.pets.Pets[0].EnemyID != 1 || !p.petCareInitialized || w.petLoyalty(e, e.pets.Pets[0]) < 80 {
			t.Error("pet care upgrade did not train the original pet")
			return
		}
		bd := game.Battle
		enemy := bd.Enemies[1]
		foe := battle.NewEnemy(battle.EnemySpec{Enemy: enemy, Temp: bd.Temps[enemy.TempNo], Level: 1}, battle.EnemySlot(0), bd.Skills, w.rnd)
		foe.HP, foe.MaxHP, foe.Def = 1000, 1000, 0
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
		ft := e.fight
		if ft == nil || ft.b.F[ft.slot].Ride == nil || ft.b.F[ft.slot+5] == nil || ft.pet != e.pets.Battle {
			t.Error("battle did not include both the mount and the active pet")
			return
		}
		w.aiBattleCommands(e)
		events := ft.b.Resolve(map[int]battle.Command{ft.slot: {Kind: battle.Guard}, ft.slot + 5: *ft.petCmd})
		for _, event := range events {
			if event.Actor == ft.slot+5 && event.Kind == battle.Attack && event.Target == foe.Slot {
				return
			}
		}
		t.Errorf("the active pet did not perform its own attack: %+v", events)
	})
	if !w.Flush(time.Second) {
		t.Fatal("pet care changes did not reach the save queue")
	}
	raw, err := db.GetKV(ctx, key)
	var saved aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || !saved.PetCareInitialized || saved.Charm != data.InitialCharm {
		t.Errorf("pet care migration was not saved with the existing profile: %v", err)
	}
}

func TestAICompanionMatchesMedicalGapAndSupportsParty(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "aipartymedic", h.Floor, h.X, h.Y)
	c.Level = 11
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		guard, medic := w.aiActors.profiles[1], w.aiActors.profiles[2]
		guard.char.Level = c.Level
		leader := w.players[int(c.ID)]
		w.companionCommand(leader, false)
		actor := medic.entity
		if actor == nil || medic.owner != leader || actor.party != leader.party {
			t.Error("party without medicine did not get the nearby-level medic")
			return
		}
		arena := battle.New(w.rnd)
		arena.Add(&battle.Fighter{Slot: 0, HP: 30, MaxHP: 100})
		arena.Add(&battle.Fighter{Slot: 1, HP: 100, MaxHP: 100})
		arena.Add(&battle.Fighter{Slot: 10, HP: 50, MaxHP: 50})
		room := &battleRoom{b: arena}
		leader.fight = &fight{room: room, b: arena, slot: 0, pet: -1}
		actor.fight = &fight{room: room, b: arena, slot: 1, pet: -1}
		w.aiBattleCommands(actor)
		cmd := actor.fight.cmd
		leader.fight, actor.fight = nil, nil
		if cmd == nil || cmd.Kind != battle.UseItem || cmd.Target != 0 || actor.inv[cmd.ItemSlot] == nil {
			t.Errorf("expected native recovery command for the injured leader, got %#v", cmd)
			return
		}
		w.addItem(leader.inv, w.newItem(w.itemDef(actor.inv[cmd.ItemSlot])))
		w.companionCommand(leader, true)
		w.companionCommand(leader, false)
		if guard.owner != leader {
			t.Error("party with medicine did not get the equal-level companion")
		}
	})
}

func TestAICompanionAcceptsNativePartyRequest(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "nativeinvite", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	var actor *entity
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		leader := w.players[id]
		actor = w.spawnAIActor(w.aiActors.profiles[2], leader, 1)
		if actor != nil {
			w.face(leader, actor)
		}
	})
	if actor == nil {
		t.Fatal("could not place the selected companion")
	}
	cl.take()
	w.PartyRequest(id, 1)
	messages := cl.take()
	if result, ok := find[*proto.PartyResult](messages); !ok || !result.OK {
		t.Fatalf("native party request did not succeed: %#v", result)
	}
	var joined bool
	for _, msg := range messages {
		if member, ok := msg.(*proto.PartyMember); ok && member.Slot == 1 && member.ID == actor.id {
			joined = true
		}
	}
	if !joined {
		t.Fatal("the selected AI profile did not appear in the native party")
	}
	w.Do(func() {
		if actor.party == nil || actor.party.leader() != w.players[id] || actor.aiActor.owner != w.players[id] {
			t.Error("the recruiter did not become the AI companion's leader and owner")
		}
	})
}

func TestAIActorBuysAndKeepsWeaponFromNativeShop(t *testing.T) {
	w, db, _ := setup(t)
	shop := findNPC(t, w, "ItemShop", "ss_1001_17_13")
	c, _ := besideNPC(t, w, db, "aiwatchshop", shop)
	var profile *aiActorProfile
	var purchased, remaining int
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		profile = w.aiActors.profiles[0]
		profile.char.Level, profile.char.Gold = 24, 10000
		profile.char.Str, profile.char.Dex = 50, 50
		leader := w.players[int(c.ID)]
		a := w.spawnAIActor(profile, leader, 2)
		if a == nil || a.inv[data.SlotArm] == nil {
			t.Error("could not place an AI player with the starting weapon")
			return
		}
		w.placeOnFloor(a, shop.floor, shop.x, shop.y+1, 0)
		old := a.inv[data.SlotArm]
		w.roamAIActor(a)
		weapon := a.inv[data.SlotArm]
		purchased, remaining = weapon.ID, a.char.Gold
		if weapon == old || weapon.Mods[data.ModAtk] <= old.Mods[data.ModAtk] || a.inv[data.EquipSlots] != old {
			t.Error("AI did not equip an improvement and keep the old weapon")
		}
		for _, good := range w.shopGoods(shop.npc.Arg) {
			if good.def.ID == purchased && remaining == 10000-good.price {
				return
			}
		}
		t.Error("AI weapon was not purchased at the shop's listed price")
	})
	if t.Failed() {
		return
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		raw, err := db.GetKV(context.Background(), profile.key)
		if err != nil {
			t.Fatal(err)
		}
		var state aiActorSave
		if json.Unmarshal([]byte(raw), &state) == nil && state.Gold == remaining {
			inv := parseInventory(state.Items)
			if weapon := inv[data.SlotArm]; weapon != nil && weapon.ID == purchased && inv[data.EquipSlots] != nil {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("purchased weapon and gold did not persist in the profile")
}

func TestAIActorSellsBattleLootAtNativeShop(t *testing.T) {
	w, db, game := setup(t)
	shop := findNPC(t, w, "ItemShop", "ss_1001_17_13")
	c, _ := besideNPC(t, w, db, "aiwatchloot", shop)
	var profile *aiActorProfile
	var wantGold int
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		profile = w.aiActors.profiles[2]
		profile.char.Gold = 0
		observer := w.players[int(c.ID)]
		actor := w.spawnAIActor(profile, observer, 2)
		if actor == nil {
			t.Error("could not place an AI player beside the shop")
			return
		}
		w.placeOnFloor(actor, shop.floor, shop.x, shop.y+1, 0)
		const lootID = 0
		var accepted bool
		wantGold, accepted = w.sellPrice(shop.npc.Arg, game.Items[lootID])
		if !accepted || wantGold <= 0 {
			t.Error("the test shop does not buy the enemy's drop")
			return
		}
		if got := w.giveDrops(actor, []int{lootID}, nil); len(got) != 1 {
			t.Errorf("expected the native drop in the actor's bag, got %v", got)
			return
		}
		medicine := w.recoveryItemSlot(actor.inv)
		if medicine < 0 {
			t.Error("the medic profile did not have its starting medicine")
			return
		}
		kit := actor.inv[medicine]
		w.roamAIActor(actor)
		if actor.char.Gold != wantGold || w.countItem(actor, lootID) != 0 || actor.inv[medicine] != kit || actor.inv[data.SlotArm] == nil {
			t.Error("selling loot should pay the native price and keep the weapon and medicines")
		}
	})
	if t.Failed() {
		return
	}
	for deadline := time.Now().Add(time.Second); time.Now().Before(deadline); {
		raw, err := db.GetKV(context.Background(), profile.key)
		if err != nil {
			t.Fatal(err)
		}
		var state aiActorSave
		if json.Unmarshal([]byte(raw), &state) == nil && state.Gold == wantGold {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("proceeds of the sale were not persisted")
}

func TestAIMedicUsesAndReplenishesNativeBattleMedicine(t *testing.T) {
	w, db, game := setup(t)
	shop := findNPC(t, w, "ItemShop", "ss_1005_14_14")
	c, _ := besideNPC(t, w, db, "watchmedic", shop)
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		leader := w.players[int(c.ID)]
		profile := w.aiActors.profiles[2]
		actor := w.spawnAIActor(profile, leader, 1)
		if actor == nil {
			t.Error("could not place the medic near the pharmacy")
			return
		}
		w.placeOnFloor(actor, shop.floor, shop.x, shop.y+1, 0)
		for slot := w.recoveryItemSlot(actor.inv); slot >= 0; slot = w.recoveryItemSlot(actor.inv) {
			actor.inv[slot] = nil
		}
		const healingSupply = 1500
		initial := actor.char.Gold
		w.roamAIActor(actor)
		slot := w.recoveryItemSlot(actor.inv)
		if slot < 0 || actor.inv[slot].ID != healingSupply || actor.char.Gold != initial-game.Items[healingSupply].Cost {
			t.Error("empty medic did not buy the ordinary pharmacy supply at list price")
			return
		}
		gold := actor.char.Gold
		w.roamAIActor(actor)
		if actor.char.Gold != gold || w.countItem(actor, healingSupply) != 1 {
			t.Error("medic bought more supplies while still carrying medicine")
		}
		w.placeOnFloor(actor, shop.floor, shop.x, shop.y+1, 0)
		w.attachCompanion(leader, profile)
		arena := battle.New(w.rnd)
		arena.Add(&battle.Fighter{Slot: 0, HP: 30, MaxHP: 100, Player: true})
		arena.Add(&battle.Fighter{Slot: 1, HP: 100, MaxHP: 100, Player: true})
		arena.Add(&battle.Fighter{Slot: 10, HP: 50, MaxHP: 50})
		room := &battleRoom{b: arena}
		leader.fight = &fight{room: room, b: arena, slot: 0, pet: -1}
		actor.fight = &fight{room: room, b: arena, slot: 1, pet: -1}
		w.aiBattleCommands(actor)
		if actor.fight.cmd == nil || actor.fight.cmd.Kind != battle.UseItem {
			t.Error("medic did not attempt to recover the leader's HP")
			leader.fight, actor.fight = nil, nil
			return
		}
		turn := arena.Resolve(map[int]battle.Command{
			0:  {Kind: battle.Guard},
			1:  *actor.fight.cmd,
			10: {Kind: battle.Guard},
		})
		w.afterMemberTurn(actor, turn)
		leader.fight, actor.fight = nil, nil
		if arena.F[0].HP <= 30 || w.recoveryItemSlot(actor.inv) >= 0 {
			t.Error("native battle did not heal the leader and consume the bought medicine")
			return
		}
		w.companionCommand(leader, true)
		actor = w.spawnAIActor(profile, leader, 1)
		if actor == nil {
			t.Error("dismissed medic could not resume autonomous play")
			return
		}
		w.placeOnFloor(actor, shop.floor, shop.x, shop.y+1, 0)
		w.roamAIActor(actor)
		if actor.char.Gold != gold-game.Items[healingSupply].Cost || w.countItem(actor, healingSupply) != 1 {
			t.Error("the medic did not replenish the medicine consumed in combat")
		}
	})
}

func TestAIResidentsAppearOnlyToPlayersOnTheirMap(t *testing.T) {
	w, db, _ := setup(t)
	var clients [2]*fakeClient
	for i, h := range data.Hometowns[:2] {
		c := newChar(t, db, "aipresence"+string(rune('a'+i)), h.Floor, h.X, h.Y)
		clients[i] = &fakeClient{}
		w.Enter(c, clients[i])
		clients[i].take()
	}
	w.Do(func() {
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.tickAIActors()
		w.aiActors.nextTick = time.Time{}
		w.tickAIActors()
		w.aiActors.nextTick = time.Now().Add(time.Hour)
	})
	seen := [2]map[int]bool{{}, {}}
	for i, cl := range clients {
		for _, msg := range cl.take() {
			if appear, ok := msg.(*proto.ObjAppear); ok {
				for _, obj := range appear.Objs {
					if obj.ID >= aiActorIDBase {
						seen[i][obj.ID] = true
					}
				}
			}
		}
	}
	if len(seen[0]) != 0 || len(seen[1]) != 2 {
		t.Fatalf("only the fishing village client should see the two residents, got %v", seen)
	}
}

func TestAIActorTrainsThroughNativeEncountersWithoutModel(t *testing.T) {
	w, db, game := setup(t)
	const floor = 100
	area := game.Battle.AreaAt(floor, 650, 450)
	if area == nil {
		t.Fatal("the release's starter hunting area is missing")
	}
	var outside, inside [2]int
	var found bool
	w.Do(func() {
		for y := area.Y1; y <= area.Y2 && !found; y++ {
			for x := area.X1; x <= area.X2 && !found; x++ {
				if !w.aiWalkable(floor, x, y) {
					continue
				}
				for _, step := range MOVE {
					nx, ny := x+step[0], y+step[1]
					if game.Battle.AreaAt(floor, nx, ny) == area && w.aiWalkable(floor, nx, ny) {
						outside, inside, found = [2]int{x, y}, [2]int{nx, ny}, true
						break
					}
				}
			}
		}
	})
	if !found {
		t.Fatal("no walkable entry into the starter hunting area")
	}
	c := newChar(t, db, "aitrainwatch", floor, outside[0], outside[1])
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		// Narrow the real encounter data to one walkable tile so the training route is deterministic.
		fixture, battleData, hunting := *game, *game.Battle, *area
		hunting.X1, hunting.X2 = inside[0], inside[0]
		hunting.Y1, hunting.Y2 = inside[1], inside[1]
		battleData.Areas = []data.EncountArea{hunting}
		fixture.Battle = &battleData
		w.game = &fixture
		if err := w.LoadAIActors(context.Background(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = time.Now().Add(time.Hour)
		w.Rules.EncounterRate = EncounterDivisor
		profile := w.aiActors.profiles[0]
		profile.char.Str, profile.char.Dex, profile.char.Tgh = 80, 40, 60
		observer := w.players[int(c.ID)]
		actor := w.spawnAIActor(profile, observer, 1)
		if actor == nil {
			t.Error("AI did not appear near the observer")
			return
		}
		w.placeOnFloor(actor, floor, outside[0], outside[1], 0)
		actor.assist.regularEncounters = true // Exercise ordinary encounters without travel suppression.
		level, exp := actor.char.Level, actor.char.Exp
		w.roamAIActor(actor)
		if actor.fight == nil || [2]int{actor.x, actor.y} != inside {
			t.Errorf("native encounter: start=%v target=%v actual=(%d,%d) fight=%v prob=%d..%d hp=%d noenemy=%d", outside, inside, actor.x, actor.y, actor.fight != nil, hunting.ProbMin, hunting.ProbMax, actor.char.HP, actor.noenemy)
			return
		}
		for range 40 {
			if actor.fight == nil {
				break
			}
			w.aiBattleCommands(actor)
			w.tryResolve(actor.fight.room)
		}
		if actor.fight != nil || (actor.char.Level <= level && actor.char.Exp <= exp) {
			t.Error("autonomous native fight did not finish and award progression")
		}
	})
}
