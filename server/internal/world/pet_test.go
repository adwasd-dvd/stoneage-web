package world

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// petEnemy 找一种可以捕获、模板编号为 tempNo 的敌人（乌力是 1）。
func petEnemy(t *testing.T, g *data.Game, tempNo int) *data.Enemy {
	t.Helper()
	for _, e := range g.Battle.Enemies {
		if e.TempNo == tempNo && e.PetFlag != 0 {
			return e
		}
	}
	t.Skipf("没有模板 %d 的可捕获敌人", tempNo)
	return nil
}

func enemyFighter(w *World, e *data.Enemy, level, slot int) *battle.Fighter {
	s := battle.EnemySpec{Enemy: e, Temp: w.game.Battle.Temps[e.TempNo], Level: level}
	return battle.NewEnemy(s, slot, w.game.Battle.Skills, w.rnd)
}

// petOwner 建一个在村子里的角色并上线。
func petOwner(t *testing.T, w *World, db store.Store, name string, level, charm int) (store.Character, *fakeClient) {
	t.Helper()
	acc, _ := db.CreateAccount(context.Background(), name, "pw", "")
	c, err := db.CreateCharacter(context.Background(), store.Character{AccountID: acc.ID, Name: name, Sprite: 100000, Level: level,
		Floor: 1000, X: 47, Y: 82, Vital: 20, Str: 20, Tgh: 10, Dex: 10, Earth: 10, Charm: charm})
	if err != nil {
		t.Fatal(err)
	}
	cl := &fakeClient{}
	w.Enter(c, cl)
	cl.take()
	return c, cl
}

// givePet 直接把一只宠物放进宠物栏（照捕获的方式产生）。
func givePet(t *testing.T, w *World, charID int, e *data.Enemy, level int) int {
	slot := -1
	w.Do(func() {
		p := w.players[charID]
		pet := petFromFighter(enemyFighter(w, e, level, 15), p.char.ID)
		slot = w.addPet(p, pet)
		w.petsChanged(p)
	})
	if slot < 0 {
		t.Fatal("宠物栏满了")
	}
	return slot
}

func TestPlayerRoarWithdrawsPetAndKeepsItsOwnerInBattle(t *testing.T) {
	w, db, game := setup(t)
	caster, casterClient := petOwner(t, w, db, "roar caster", 60, 100)
	target, targetClient := petOwner(t, w, db, "roar target", 60, 100)
	casterID, targetID := int(caster.ID), int(target.ID)
	casterPet := givePet(t, w, casterID, petEnemy(t, game, 1), 50)
	targetPet := givePet(t, w, targetID, petByTemp(t, game, 901), 50)
	const petHP = 31
	w.Do(func() {
		a, d := w.players[casterID], w.players[targetID]
		a.pets.Battle, d.pets.Battle = casterPet, targetPet
		a.pets.Pets[casterPet].Skills[0] = 581
		a.pets.Pets[casterPet].VariableAI, d.pets.Pets[targetPet].VariableAI = 10000, 10000
		if !w.startDuel(a, d) {
			t.Error("could not start duel")
			return
		}
		d.fight.b.F[d.fight.slot+5].HP = petHP
	})
	start, ok := find[*proto.BattleStart](targetClient.take())
	if !ok {
		t.Fatal("no target in the arena")
	}
	casterClient.take()
	w.BattleCommand(casterID, "guard", -1, -1)
	w.BattlePetCommand(casterID, 0, start.MySlot+5)
	w.BattleCommand(targetID, "guard", -1, -1)
	w.BattlePetCommand(targetID, -1, -1)
	messages := targetClient.take()
	turn, ok := find[*proto.BattleTurn](messages)
	if !ok {
		t.Fatal("no duel turn after Roar")
	}
	roared, fled := false, false
	for _, event := range turn.Events {
		roared = roared || (event.Result == "roar" && event.Target == start.MySlot+5 && event.Damage == 0)
		fled = fled || (event.Kind == "flee" && event.Actor == start.MySlot+5 && event.HP == petHP)
	}
	notice, _ := find[*proto.ChatMsg](messages)
	if !roared || !fled || notice == nil || notice.Color != colorYellow || !strings.Contains(notice.Text, "被吼声吓跑了！") {
		t.Fatalf("missing native Roar hit, notice, or departure: %+v", turn.Events)
	}
	w.Do(func() {
		e := w.players[targetID]
		if e.fight == nil || e.fight.b.F[start.MySlot].Escaped || e.pets.Battle != -1 {
			t.Error("Roar must clear the default battle pet without withdrawing its owner")
		}
	})
	if !w.Flush(3 * time.Second) {
		t.Fatal("could not flush the pet withdrawal")
	}
	saved, err := db.GetCharacter(t.Context(), target.AccountID, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	pets := parsePets(saved.Pets)
	if p := pets.Pets[targetPet]; pets.Battle != -1 || p == nil || p.TempNo != 901 || p.HP != petHP ||
		saved.Exp != target.Exp {
		t.Fatalf("withdrawal changed ownership, pet HP, or experience: %+v", pets)
	}
}

func TestPlayerPetAntBurialBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	caster, casterClient := petOwner(t, w, db, "ant burial caster", 60, 100)
	target, targetClient := petOwner(t, w, db, "ant burial target", 60, 100)
	casterID, targetID := int(caster.ID), int(target.ID)
	casterPet := givePet(t, w, casterID, petEnemy(t, game, 1), 50)
	targetPet := givePet(t, w, targetID, petEnemy(t, game, 1), 50)
	spare := givePet(t, w, targetID, petEnemy(t, game, 1), 40)
	var head, claw *data.ItemDef
	for _, d := range game.Items {
		if d.Durability < 1 {
			continue
		}
		switch data.PetEquipSlot(d.Type) {
		case 0:
			if head == nil || d.ID < head.ID {
				head = d
			}
		case data.PetSlotClaw:
			if claw == nil || d.ID < claw.ID {
				claw = d
			}
		}
	}
	if head == nil || claw == nil {
		t.Fatal("missing original pet equipment for the durability check")
	}
	w.Do(func() {
		a, d := w.players[casterID], w.players[targetID]
		a.pets.Battle, d.pets.Battle = casterPet, targetPet
		d.pets.Standby = 1<<spare | 1<<targetPet
		a.pets.Pets[casterPet].Skills[0] = 639
		a.pets.Pets[casterPet].VariableAI, d.pets.Pets[targetPet].VariableAI = 10000, 10000
		a.pets.Pets[casterPet].setItem(data.PetSlotClaw, &Item{ID: claw.ID, Dur: 1})
		d.pets.Pets[targetPet].setItem(0, &Item{ID: head.ID, Dur: 1})
		if !w.startDuel(a, d) {
			t.Error("could not start duel")
			return
		}
		d.fight.b.F[d.fight.slot+5].HP = 0
	})
	start, ok := find[*proto.BattleStart](targetClient.take())
	if !ok {
		t.Fatal("no target in the arena")
	}
	casterClient.take()
	petSlot := start.MySlot + 5
	w.BattleCommand(casterID, "guard", -1, -1)
	w.BattlePetCommand(casterID, 0, petSlot)
	w.BattleCommand(targetID, "guard", -1, -1)
	turn, ok := find[*proto.BattleTurn](targetClient.take())
	if !ok {
		t.Fatal("no duel turn after Ant Burial")
	}
	var buried bool
	for _, event := range turn.Events {
		buried = buried || event.Result == "antBury" && event.Target == petSlot && event.Fly == 2 && event.Damage == 0
	}
	if !buried {
		t.Fatalf("missing native Ant Burial event: %+v", turn.Events)
	}
	if !w.Flush(3 * time.Second) {
		t.Fatal("could not flush the pet withdrawal")
	}
	saved, err := db.GetCharacter(t.Context(), target.AccountID, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	pets := parsePets(saved.Pets)
	if p := pets.Pets[targetPet]; pets.Battle != -1 || p == nil || p.HP != 1 || p.VariableAI != 10000 ||
		saved.Exp != target.Exp || p.item(0) != nil {
		t.Fatal("burial must clear the active slot while preserving the pet and saving its armor loss")
	}
	casterSave, err := db.GetCharacter(t.Context(), caster.AccountID, caster.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p := parsePets(casterSave.Pets).Pets[casterPet]; p == nil || p.item(data.PetSlotClaw) != nil {
		t.Fatal("the caster's claw did not wear out and stay removed in the save")
	}
	for _, slot := range []int{targetPet, spare} {
		w.BattleCommand(casterID, "guard", -1, -1)
		w.BattlePetCommand(casterID, -1, -1)
		w.BattleCommand(targetID, string(battle.PetSwap), -1, slot)
		w.Do(func() {
			e := w.players[targetID]
			want := -1
			if slot == spare {
				want = spare
			}
			if e.fight == nil || e.pets.Battle != want {
				t.Errorf("incorrect active pet after requesting slot %d: got %d, want %d", slot, e.pets.Battle, want)
			}
		})
	}

	// A leftover mirror redirects internal wear to the caster. The generic
	// ward reaction does not take the already downed target out of battle.
	w.Do(func() {
		a, d := w.players[casterID], w.players[targetID]
		w.endBattle(a.fight.room, 0)
		a.pets.Battle, d.pets.Battle = casterPet, targetPet
		a.pets.Pets[casterPet].setItem(data.PetSlotClaw, &Item{ID: claw.ID, Dur: 1})
		d.pets.Pets[targetPet].setItem(0, &Item{ID: head.ID, Dur: 1})
		w.petsChanged(a)
		w.petsChanged(d)
		if !w.startDuel(a, d) {
			t.Error("could not start ward duel")
			return
		}
		p := d.fight.b.F[d.fight.slot+5]
		p.HP, p.Reflect, p.FixDef = 0, 1, 20
		a.fight.b.F[a.fight.slot+5].FixAtk = 180
	})
	if t.Failed() {
		return
	}
	casterClient.take()
	targetClient.take()
	w.BattleCommand(casterID, "guard", -1, -1)
	w.BattlePetCommand(casterID, 0, petSlot)
	w.BattleCommand(targetID, "guard", -1, -1)
	turn, ok = find[*proto.BattleTurn](targetClient.take())
	if !ok || !slices.ContainsFunc(turn.Events, func(event proto.BattleEvent) bool {
		return event.Target == petSlot && event.Result == string(battle.Reflected) && event.Fly == 0
	}) {
		t.Fatalf("ward did not report the real reflected outcome: %+v", turn)
	}
	w.Do(func() {
		a, d := w.players[casterID], w.players[targetID]
		if d.fight == nil || d.pets.Battle != targetPet || d.fight.b.F[d.fight.slot+5].Escaped {
			t.Error("a mirror reaction took the target out of combat")
		}
		if a.fight == nil || a.pets.Pets[casterPet].item(data.PetSlotClaw) != nil {
			t.Error("redirected wear did not remove the caster's claw in combat")
			return
		}
		w.endBattle(a.fight.room, 0)
	})
	if !w.Flush(10 * time.Second) {
		t.Fatal("could not flush redirected pet wear")
	}
	saved, err = db.GetCharacter(t.Context(), target.AccountID, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	pets = parsePets(saved.Pets)
	if p := pets.Pets[targetPet]; pets.Battle != targetPet || p == nil || p.item(0) == nil || p.item(0).Dur != 1 {
		t.Fatal("a mirror reaction removed the target from battle or took durability from the wrong pet")
	}
	casterSave, err = db.GetCharacter(t.Context(), caster.AccountID, caster.ID)
	if err != nil {
		t.Fatal(err)
	}
	if p := parsePets(casterSave.Pets).Pets[casterPet]; p == nil || p.item(data.PetSlotClaw) != nil {
		t.Fatal("redirected durability loss did not persist")
	}
}

func TestRoarDepartureDoesNotSettleDefeatReward(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "roar wild target", 60, 100)
	id := int(c.ID)
	casterPet := givePet(t, w, id, petEnemy(t, game, 1), 50)
	enemy := petByTemp(t, game, 901)
	slot := battle.EnemySlot(0)
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = casterPet
		p := e.pets.Pets[casterPet]
		p.Skills[0], p.VariableAI = 581, 10000
		target := enemyFighter(w, enemy, 60, slot)
		target.Exp, target.Drops, target.Tactics = 5000, []int{0}, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
	})
	client.take()
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, slot)
	end, ok := find[*proto.BattleEnd](client.take())
	if !ok || end.Exp != 0 || len(end.Items) > 0 {
		t.Fatalf("a departure must end the encounter without defeat rewards: %+v", end)
	}
}

func TestPlayerPetSonicBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "sonic command", 50, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const ownerSlot, petSlot = battle.SideOffset, battle.SideOffset + 5
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, pet)
		p.Skills[0], p.VariableAI = 618, 10000
		e.pets.Battle = pet
		owner := &battle.Fighter{Slot: ownerSlot, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000}
		targetPet := &battle.Fighter{Slot: petSlot, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000}
		w.startBattleWith(e, []*battle.Fighter{owner, targetPet}, nil, func(string, []*entity) {})
	})
	start, ok := find[*proto.BattleStart](client.take())
	if !ok {
		t.Fatal("battle did not start")
	}
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, petSlot)
	turn, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("battle did not resolve")
	}
	var hits []proto.BattleEvent
	for _, hit := range turn.Events {
		if hit.Actor == start.MySlot+5 && hit.Kind == "attack" {
			hits = append(hits, hit)
		}
	}
	if len(hits) != 2 || hits[0].Target != petSlot || hits[0].Effect != 101703 || !hits[0].Combo ||
		hits[1].Target != ownerSlot || hits[1].Effect != 0 || hits[1].Guarded {
		t.Fatalf("incorrect Sonic battle events: %+v", hits)
	}
}

func TestPlayerPetRetraceBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "retrace command", 50, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const targetSlot = battle.SideOffset
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, pet)
		p.Skills[0], p.VariableAI = 621, 10000
		e.pets.Battle = pet
		target := &battle.Fighter{Slot: targetSlot, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000}
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
	})
	start, ok := find[*proto.BattleStart](client.take())
	if !ok {
		t.Fatal("battle did not start")
	}
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, targetSlot)
	turn, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("battle did not resolve")
	}
	var hits []proto.BattleEvent
	for _, hit := range turn.Events {
		if hit.Actor == start.MySlot+5 && hit.Kind == "attack" {
			hits = append(hits, hit)
		}
	}
	if len(hits) != 1 || hits[0].Target != targetSlot || hits[0].Skill != game.Battle.Skills[621].Name ||
		!hits[0].Guarded || hits[0].Combo {
		t.Fatalf("guarded first hit must preserve the skill name and not trigger a retry: %+v", hits)
	}
}

func TestPlayerPetSacrificeBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "sacrifice command", 50, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, game, 1), 50)
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, pet)
		p.Skills[0], p.VariableAI = 573, 10000
		e.pets.Battle = pet
		foe := &battle.Fighter{Slot: battle.SideOffset, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
		ft := e.fight
		ft.b.F[ft.slot].HP, ft.b.F[ft.slot].MaxHP = 30, 100
		ft.b.F[ft.slot+5].HP, ft.b.F[ft.slot+5].MaxHP = 41, 70
	})
	start, ok := find[*proto.BattleStart](client.take())
	if !ok {
		t.Fatal("battle did not start")
	}
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, start.MySlot)
	turn, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("battle did not resolve")
	}
	var events []proto.BattleEvent
	for _, event := range turn.Events {
		if event.Actor == start.MySlot+5 && event.Kind == "magic" {
			events = append(events, event)
		}
	}
	if len(events) != 2 || events[0].Result != "hpCost" || events[0].Target != start.MySlot+5 || events[0].HP != 20 ||
		!events[0].Combo || events[1].Result != "heal" || events[1].Target != start.MySlot || events[1].HP != 50 ||
		events[1].Skill != game.Battle.Skills[573].Name || events[1].Effect != 100602 {
		t.Fatalf("incorrect Sacrifice result: %+v", events)
	}
}

func TestPlayerPetChestnutBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "chestnut command", 50, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const firstSlot = battle.SideOffset + 9
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, pet)
		p.Skills[0], p.VariableAI = 647, 10000
		e.pets.Battle = pet
		target := &battle.Fighter{Slot: firstSlot, Level: 50, Tactics: "gu:1", HP: 1, MaxHP: 2000}
		other := &battle.Fighter{Slot: battle.SideOffset, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000}
		w.startBattleWith(e, []*battle.Fighter{other, target}, nil, func(string, []*entity) {})
	})
	start, ok := find[*proto.BattleStart](client.take())
	if !ok {
		t.Fatal("battle did not start")
	}
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, firstSlot)
	turn, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("battle did not resolve")
	}
	var hits []proto.BattleEvent
	for _, event := range turn.Events {
		if event.Actor == start.MySlot+5 && event.Kind == "attack" {
			hits = append(hits, event)
		}
	}
	if len(hits) < 6 || len(hits) > 8 || hits[0].Target != firstSlot || !hits[0].Dead {
		t.Fatalf("wrong shot count or first target: %+v", hits)
	}
	for i, hit := range hits {
		if i > 0 && hit.Target != battle.SideOffset || hit.Shoot != 1 ||
			hit.Combo != (i < len(hits)-1) || hit.Skill != game.Battle.Skills[647].Name {
			t.Fatalf("wrong Chestnut playback at shot %d: %+v", i+1, hit)
		}
	}
}

func TestPlayerPetHectorBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "hector command", 50, 100)
	id := int(c.ID)
	pet := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const slot = battle.SideOffset
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, pet)
		p.Skills[0], p.VariableAI = 704, 10000
		e.pets.Battle = pet
		target := &battle.Fighter{Slot: slot, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000, Vanish: 1}
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
	})
	start, ok := find[*proto.BattleStart](client.take())
	if !ok {
		t.Fatal("battle did not start")
	}
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, slot)
	turn, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("battle did not resolve")
	}
	for _, event := range turn.Events {
		if event.Actor == start.MySlot+5 && event.Kind == "attack" && event.Target == slot &&
			event.Result == "vanish" && event.Skill == game.Battle.Skills[704].Name {
			return
		}
	}
	t.Fatalf("missing original 704 pet command hit: %+v", turn.Events)
}

func TestPlayerPetAcupunctureBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	owner, ownerClient := petOwner(t, w, db, "needle owner", 60, 100)
	attacker, attackerClient := petOwner(t, w, db, "needle attacker", 60, 100)
	ownerID, attackerID := int(owner.ID), int(attacker.ID)
	petIndex := givePet(t, w, ownerID, petEnemy(t, game, 1), 50)
	const initialHP = 700
	w.Do(func() {
		a, d := w.players[attackerID], w.players[ownerID]
		d.pets.Battle = petIndex
		p := w.petAt(d, petIndex)
		p.Skills[0], p.VariableAI = 622, 10000
		if !w.startDuel(a, d) {
			t.Error("could not start duel")
			return
		}
		attackerF := a.fight.b.F[a.fight.slot]
		petF := d.fight.b.F[d.fight.slot+5]
		attackerF.HP, attackerF.MaxHP, attackerF.FixAtk = initialHP, 1000, 190
		petF.HP, petF.MaxHP, petF.FixQuick = 1000, 1000, 1000
	})
	start, ok := find[*proto.BattleStart](ownerClient.take())
	if !ok {
		t.Fatal("no duel entered")
	}
	attackerClient.take()
	petSlot := start.MySlot + 5
	w.BattleCommand(attackerID, "attack", petSlot, -1)
	w.BattleCommand(ownerID, "guard", -1, -1)
	w.BattlePetCommand(ownerID, 0, petSlot)
	turn, ok := find[*proto.BattleTurn](ownerClient.take())
	if !ok {
		t.Fatal("no turn after activating needle skin")
	}
	ready := false
	for _, hit := range turn.Events {
		if hit.Actor == petSlot && hit.Kind == "needleCoat" {
			ready = true
		}
		if hit.Target == petSlot && hit.Recoil != nil {
			if !ready || hit.Damage <= 0 || hit.Recoil.Damage*2 != hit.Damage ||
				hit.HP != 1000-hit.Damage || hit.ActorHp != initialHP-hit.Recoil.Damage {
				t.Fatalf("round's needle skin state disagrees with the native result: %+v", hit)
			}
			return
		}
	}
	t.Fatalf("missing simultaneous defender and attacker damage: %+v", turn.Events)
}

func TestPlayerPetBattlePropertyCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "battle property", 50, 100)
	id := int(c.ID)
	petIndex := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const targetSlot = battle.SideOffset
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, petIndex)
		p.Skills[0], p.Skills[1], p.VariableAI = 652, 1, 10000
		e.pets.Battle = petIndex
		foe := &battle.Fighter{Slot: targetSlot, Level: 50, Tactics: "gu:1", HP: 2000, MaxHP: 2000}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
	})
	start, ok := find[*proto.BattleStart](client.take())
	if !ok {
		t.Fatal("battle did not start")
	}
	slot := start.MySlot + 5
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 0, slot)
	first, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("no battle turn after casting")
	}
	activated := false
	for _, event := range first.Events {
		if event.Actor != slot {
			continue
		}
		if event.Kind != "none" || event.Damage != 0 {
			t.Fatalf("casting must wait without attacking: %+v", event)
		}
		activated = event.Skill == game.Battle.Skills[652].Name
	}
	if !activated {
		t.Fatalf("native skill did not activate: %+v", first.Events)
	}
	w.BattleCommand(id, "guard", -1, -1)
	w.BattlePetCommand(id, 1, targetSlot)
	second, ok := find[*proto.BattleTurn](client.take())
	if !ok {
		t.Fatal("no battle turn after selecting a normal attack")
	}
	for _, event := range second.Events {
		if event.Actor == slot && event.Kind == "attack" && event.Target == targetSlot {
			return
		}
	}
	t.Fatalf("the pet could not attack on the next turn: %+v", second.Events)
}

func TestPlayerPetDonationBattleCommand(t *testing.T) {
	for _, tc := range []struct {
		name string
		duel bool
	}{{"wild enemy", false}, {"opposing player", true}} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, game := setup(t)
			c, client := petOwner(t, w, db, "donation owner", 60, 100)
			id := int(c.ID)
			petIndex := givePet(t, w, id, petEnemy(t, game, 1), 50)
			var opponentID int
			var opponentClient *fakeClient
			if tc.duel {
				opponent, cl := petOwner(t, w, db, "donation opponent", 60, 100)
				opponentID = int(opponent.ID)
				opponentClient = cl
			}
			const target = battle.SideOffset
			limit := maxGold(c.Trans)
			w.Do(func() {
				e := w.players[id]
				e.char.Gold = limit - 3
				e.pets.Battle = petIndex
				p := w.petAt(e, petIndex)
				p.Skills[0], p.VariableAI = 211, 10000
				if tc.duel {
					opponent := w.players[opponentID]
					opponent.char.Gold = 10000
					if !w.startDuel(e, opponent) {
						t.Error("could not start duel")
					}
				} else {
					enemy := &battle.Fighter{Slot: target, Level: 60, HP: 9999, MaxHP: 9999, Tactics: "gu:1"}
					w.startBattleWith(e, []*battle.Fighter{enemy}, nil, func(string, []*entity) {})
				}
			})
			if _, ok := find[*proto.BattleStart](client.take()); !ok {
				t.Fatal("battle did not start")
			}
			if tc.duel {
				opponentClient.take()
			}
			for attempt := 0; attempt < 300; attempt++ {
				w.BattleCommand(id, "guard", -1, -1)
				w.BattlePetCommand(id, 0, target)
				if tc.duel {
					w.BattleCommand(opponentID, "guard", -1, -1)
				}
				msgs := client.take()
				turn, ok := find[*proto.BattleTurn](msgs)
				if !ok {
					t.Fatal("no turn after using donation")
				}
				gotDonation, withdrew := false, false
				for _, ev := range turn.Events {
					gotDonation = gotDonation || ev.Kind == "steal" && ev.Result == "donation" && ev.OK && ev.Actor == 5 && ev.Target == target
					withdrew = withdrew || ev.Kind == "flee" && ev.Actor == 5
				}
				checkWallet := func(side string, messages []proto.Message, want int) {
					t.Helper()
					inv, sent := find[*proto.Inventory](messages)
					if sent != gotDonation || sent && inv.Gold != want {
						t.Errorf("%s: success=%t, want balance %d on success, got inventory %+v", side, gotDonation, want, inv)
					}
				}
				checkWallet("owner", msgs, limit)
				if tc.duel {
					checkWallet("opponent", opponentClient.take(), 9997)
				}
				w.Do(func() {
					wantGold, wantSlot, wantTargetGold := limit-3, petIndex, 10000
					if gotDonation {
						wantGold, wantSlot, wantTargetGold = limit, -1, 9997
					}
					e := w.players[id]
					if e.char.Gold != wantGold || e.pets.Battle != wantSlot || e.pets.Pets[petIndex] == nil || e.char.Charm != c.Charm || withdrew != gotDonation {
						t.Errorf("wrong result after donation: success=%t withdrew=%t gold=%d pet slot=%d charm=%d", gotDonation, withdrew, e.char.Gold, e.pets.Battle, e.char.Charm)
					}
					if tc.duel && w.players[opponentID].char.Gold != wantTargetGold {
						t.Errorf("opponent wallet is %d, want %d", w.players[opponentID].char.Gold, wantTargetGold)
					}
				})
				if !gotDonation {
					continue
				}
				saved, err := db.AllCharacters(context.Background())
				if err != nil {
					t.Fatal(err)
				}
				for _, row := range saved {
					if row.ID == c.ID && (row.Gold != limit || parsePets(row.Pets).Battle != -1) {
						t.Fatalf("wallet and default pet were not committed together: gold=%d", row.Gold)
					}
					if tc.duel && int(row.ID) == opponentID && row.Gold != 9997 {
						t.Fatalf("opponent wallet was not committed with the transfer: gold=%d", row.Gold)
					}
				}
				return
			}
			t.Fatal("donation never succeeded")
		})
	}
}

func TestDonationRejectedWallet(t *testing.T) {
	w, db, _ := setup(t)
	owner, a := petOwner(t, w, db, "recipient", 60, 100)
	payer, b := petOwner(t, w, db, "payer", 60, 100)
	w.Do(func() {
		r, p := w.players[int(owner.ID)], w.players[int(payer.ID)]
		r.char.Gold, p.char.Gold = 20, 100
		// The second wallet is missing, so SQLite must reject the entire transfer.
		missing := *p
		missing.char.ID = -1
		if w.settleBattleDonation(r, &missing, 10) || r.char.Gold != 20 || missing.char.Gold != 100 {
			t.Error("rejected donation changed balances")
		}
	})
	for _, cl := range []*fakeClient{a, b} {
		if _, sent := find[*proto.Inventory](cl.take()); sent {
			t.Error("rejected donation published a balance")
		}
	}
}

func TestPlayerPetSarsBattleCommand(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "sars owner", 60, 100)
	id := int(c.ID)
	petIndex := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const target = battle.SideOffset
	w.Do(func() {
		e := w.players[id]
		p := w.petAt(e, petIndex)
		e.pets.Battle = petIndex
		p.Skills[0], p.VariableAI = 617, 10000
		foe := &battle.Fighter{Slot: target, Level: 1, HP: 30000, MaxHP: 30000, Tactics: "gu:1"}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
	})
	if _, ok := find[*proto.BattleStart](client.take()); !ok {
		t.Fatal("battle did not start")
	}
	applied := false
	for attempt := 0; attempt < 25; attempt++ {
		w.BattleCommand(id, "guard", -1, -1)
		skill := 0
		if applied {
			skill = -1
		}
		w.BattlePetCommand(id, skill, target)
		turn, ok := find[*proto.BattleTurn](client.take())
		if !ok {
			t.Fatal("no battle turn")
		}
		for _, e := range turn.Events {
			if e.Kind == "attack" && e.Actor == 5 && e.Target == target && e.Skill == game.Battle.Skills[617].Name && e.Status == battle.StSars {
				applied = true
			}
			if applied && e.Kind == "poison" && e.Actor == target && e.Skill == "毒煞" && e.Status == battle.StSars {
				if want := (e.HP + e.Damage) / 10; e.Damage != want || e.Damage == 0 {
					t.Fatalf("wanted poison to take a tenth of current HP: %+v", e)
				}
				return
			}
		}
	}
	t.Fatal("normal pet command never produced a native poison tick")
}

func TestSourceUnregisteredPetSkillsStayIdle(t *testing.T) {
	w, db, game := setup(t)
	c, client := petOwner(t, w, db, "unregistered pet skills", 60, 100)
	id := int(c.ID)
	petIndex := givePet(t, w, id, petEnemy(t, game, 1), 50)
	const target = battle.SideOffset
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = petIndex
		p := w.petAt(e, petIndex)
		p.Skills[0], p.Skills[1], p.Skills[2], p.Skills[3], p.VariableAI = 642, 643, 650, 1, 10000
		enemy := &battle.Fighter{Slot: target, Level: 1, HP: 30000, MaxHP: 30000, Tactics: "wa:1"}
		enemy.Skills[0] = game.Battle.Skills[502]
		w.startBattleWith(e, []*battle.Fighter{enemy}, nil, func(string, []*entity) {})
	})
	if _, ok := find[*proto.BattleStart](client.take()); !ok {
		t.Fatal("battle did not start")
	}
	for i := 0; i < 4; i++ {
		w.BattleCommand(id, "guard", -1, -1)
		w.BattlePetCommand(id, i, target)
		turn, ok := find[*proto.BattleTurn](client.take())
		if !ok {
			t.Fatal("an unsupported command must still let the turn resolve")
		}
		var normalAttack bool
		for _, ev := range turn.Events {
			if (ev.Actor == 5 && i < 3 || ev.Actor == target) && (ev.Kind != "none" || ev.Damage != 0) {
				t.Fatalf("turn %d: unregistered skill acted: %+v", i, ev)
			}
			normalAttack = normalAttack || ev.Actor == 5 && ev.Kind == "attack" && ev.Target == target
		}
		if i == 3 && !normalAttack {
			t.Fatalf("the following valid normal attack was lost: %+v", turn.Events)
		}
	}
}

func TestPlayerPetWaterHealingBattleCommand(t *testing.T) {
	w, db, g := setup(t)
	enemy := petEnemy(t, g, 1)
	for _, skillID := range []int{602, 699, 712} {
		skill := g.Battle.Skills[skillID]
		if skill == nil || skill.Func != "PETSKILL_SetMagicPet" {
			t.Fatalf("missing native 水灵滋润 skill %d", skillID)
		}
		t.Run(skill.Name, func(t *testing.T) {
			c, client := petOwner(t, w, db, "water"+strconv.Itoa(skillID), 30, 100)
			id := int(c.ID)
			battlePet := givePet(t, w, id, enemy, 1)
			const healingSlot = 2
			w.Do(func() {
				e := w.players[id]
				pet := w.petAt(e, battlePet)
				pet.Skills[healingSlot], pet.VariableAI = skillID, 10000
				e.pets.Battle = battlePet
				target := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
				target.Tactics = "gu:1"
				w.startBattleWith(e, []*battle.Fighter{target}, nil, nil)
				ft := e.fight
				ft.b.F[ft.slot].HP = 15
				ft.b.F[ft.slot+5].HP = 1
			})
			start, ok := find[*proto.BattleStart](client.take())
			if !ok {
				t.Fatal("native battle did not start")
			}
			w.BattleCommand(id, "guard", -1, -1)
			w.BattlePetCommand(id, healingSlot, start.MySlot+5)
			turn, ok := find[*proto.BattleTurn](client.take())
			if !ok {
				t.Fatal("native battle did not resolve")
			}
			healed := map[int]bool{}
			for _, event := range turn.Events {
				if event.Actor == start.MySlot+5 && event.Skill == skill.Name && event.Result == string(battle.MagicHeal) {
					healed[event.Target] = event.Damage > 0
				}
			}
			if !healed[start.MySlot] || !healed[start.MySlot+5] {
				t.Fatalf("skill %d did not heal the player and pet: %+v", skillID, turn.Events)
			}
			w.Leave(id, client)
		})
	}
}

func TestCapture(t *testing.T) {
	t.Run("manual", func(t *testing.T) { checkWildCatchReceipt(t, false) })
	t.Run("STW", func(t *testing.T) { checkWildCatchReceipt(t, true) })
}

func checkWildCatchReceipt(t *testing.T, automatic bool) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "catcher", 20, 100)
	id := int(c.ID)
	var target *battle.Fighter
	w.Do(func() {
		target = enemyFighter(w, ene, 1, battle.EnemySlot(0))
		target.HP = 1 // HP 越少越好抓
		w.startBattleWith(w.players[id], []*battle.Fighter{target}, nil, nil)
	})
	if _, ok := find[*proto.BattleStart](cl.take()); !ok {
		t.Fatal("应开始战斗")
	}
	var got *proto.Pets
	for turn := 0; turn < 30 && got == nil; turn++ {
		w.Do(func() {
			// 敌人不动、不会被打死，只看捕获
			w.players[id].fight.b.F[target.Slot].Tactics = "gu:1"
		})
		w.CheckedBattleCommand(id, proto.BattleCommand{Kind: "capture", Target: target.Slot, Item: -1, StwCapture: automatic})
		msgs := cl.take()
		tu, ok := find[*proto.BattleTurn](msgs)
		if !ok {
			t.Fatal("应收到 BattleTurn")
		}
		for _, ev := range tu.Events {
			if ev.Kind == "capture" && ev.OK {
				if p, ok := find[*proto.Pets](msgs); ok {
					got = p
				}
			}
		}
		if end, ok := find[*proto.BattleEnd](msgs); ok && got == nil {
			t.Fatalf("没抓到就结束了：%+v", end)
		}
	}
	if got == nil || len(got.Pets) != 1 {
		t.Fatalf("应抓到一只宠物：%+v", got)
	}
	pi := got.Pets[0]
	if pi.State != "rest" || (pi.ReleaseGuard != "") != automatic {
		t.Error("unexpected release eligibility for wild capture")
	}
	if pi.Name != target.Name || pi.Level != 1 || pi.HP != 1 || pi.Loyalty > battle.DefaultMaxAI || !pi.CanRename {
		t.Errorf("宠物应照抄敌人当时的数值、忠诚度最多 60：%+v", pi)
	}
	// 敌人被抓走了，战斗结束；宠物存进资料库
	w.Do(func() {
		if w.players[id].fight != nil {
			t.Error("唯一的敌人被抓走后战斗应结束")
		}
	})
	w.Leave(id, cl)
	flushSaves(w)
	saved, _ := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if b := parsePets(saved.Pets); b.Pets[0] == nil || b.Pets[0].TempNo != 1 || b.Pets[0].Owner != c.ID {
		t.Errorf("宠物应存档：%s", saved.Pets)
	}
}

func TestCaptureRules(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, _ := petOwner(t, w, db, "rules", 1, 60)
	id := int(c.ID)
	w.Do(func() {
		p := w.players[id]
		a := w.playerFighter(p, 0)
		d := enemyFighter(w, ene, 7, 15)
		if battle.CaptureRate(a, d) != 0 {
			t.Error("比自己高 5 级以上的抓不到")
		}
		d = enemyFighter(w, ene, 1, 15)
		if battle.CaptureRate(a, d) <= 0 {
			t.Error("同等级的可以抓")
		}
		// 需要道具的敌人（NeedEnemy 按模板编号）
		d.Seed.TempNo = 524
		if w.canCapture(p, d) {
			t.Error("没带 2456 时抓不到模板 524")
		}
		w.addItem(p.inv, w.newItem(w.game.Items[2456]))
		if !w.canCapture(p, d) {
			t.Error("带了 2456 就可以抓")
		}
		// 宠物栏满了抓不到
		d.Seed.TempNo = 1
		for i := 0; i < PetSlots; i++ {
			p.pets.Pets[i] = petFromFighter(enemyFighter(w, ene, 1, 15), p.char.ID)
		}
		if w.canCapture(p, d) {
			t.Error("宠物栏满了抓不到")
		}
	})
}

// TestPetBattle 用原版的经验分配（谁打倒谁拿）；TestPetBattleSharedExp 是预设的经验共享。
func TestPetBattle(t *testing.T)          { petBattle(t, false) }
func TestPetBattleSharedExp(t *testing.T) { petBattle(t, true) }

func petBattle(t *testing.T, share bool) {
	w, db, g := setup(t)
	w.Rules.ShareExp = share
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "tamer", 30, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 20)
	w.PetState(id, slot, "battle")
	if p, ok := find[*proto.Pets](lastOf(cl.take())); !ok || p.Battle != slot || p.Pets[0].State != "battle" {
		t.Fatalf("应改为出战：%+v", p)
	}
	before, rawExp := 0, 0
	w.Do(func() {
		p := w.players[id].pets.Pets[slot]
		p.VariableAI = 100 * 100 // 忠诚度满，一定听话
		before = p.Exp
		enemy := enemyFighter(w, ene, 1, battle.EnemySlot(0))
		rawExp = enemy.Exp
		w.startBattleWith(w.players[id], []*battle.Fighter{enemy}, nil, nil)
	})
	st, ok := find[*proto.BattleStart](cl.take())
	if !ok {
		t.Fatal("应开始战斗")
	}
	hasPet := false
	for _, f := range st.Fighters {
		hasPet = hasPet || f.Slot == 5
	}
	if !hasPet {
		t.Fatalf("宠物应站在 5 号位：%+v", st.Fighters)
	}
	// 人下了指令还要等宠物
	w.BattleCommand(id, "guard", -1, -1)
	if _, ok := find[*proto.BattleTurn](cl.take()); ok {
		t.Fatal("宠物还没下指令，不应结算")
	}
	attack := -1
	for i, s := range w.game.Battle.Temps[1].Skills {
		if sk := w.game.Battle.Skills[s]; s >= 0 && sk != nil && sk.Func == "PETSKILL_NormalAttack" {
			attack = i
		}
	}
	if attack < 0 {
		t.Skip("乌力没有攻击技能")
	}
	var end *proto.BattleEnd
	for turn := 0; turn < 40 && end == nil; turn++ {
		if turn > 0 {
			w.BattleCommand(id, "guard", -1, -1)
		}
		w.BattlePetCommand(id, attack, 15)
		msgs := cl.take()
		if _, ok := find[*proto.BattleTurn](msgs); !ok {
			t.Fatal("人和宠物都下了指令应结算")
		}
		end, _ = find[*proto.BattleEnd](msgs)
	}
	if end == nil || end.Result != "win" {
		t.Fatalf("宠物应打赢：%+v", end)
	}
	if share {
		if len(end.Pets) != 1 || end.Pets[0].Exp != battle.KillExp(rawExp, 20, 1) || end.Exp != battle.KillExp(rawExp, 30, 1) {
			t.Errorf("人与宠物应按各自等级取得经验：%+v", end)
		}
	} else if end.Exp != 0 || len(end.Pets) != 1 || end.Pets[0].Exp <= 0 {
		// 原版：敌人是宠物打倒的，经验给宠物，人没有
		t.Errorf("经验应给打倒敌人的宠物：%+v", end)
	}

	w.Do(func() {
		if p := w.players[id].pets.Pets[slot]; p.Exp != before+end.Pets[0].Exp {
			t.Errorf("宠物经验应为 %d，实际 %d", before+end.Pets[0].Exp, p.Exp)
		}
	})
}

func TestPetLevelUp(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, _ := petOwner(t, w, db, "grower", 30, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 1)
	w.Do(func() {
		p := w.players[id].pets.Pets[slot]
		old := *p
		need := 0 // 经验按级累计：1→5 级要四级各自所需的和
		for l := 1; l < 5; l++ {
			need += w.game.Battle.NextLevelExp(l)
		}
		ups := w.petGainExp(nil, p, need)
		if ups != 4 || p.Level != 5 {
			t.Fatalf("应升到 5 级：升了 %d 级，现在 %d 级", ups, p.Level)
		}
		if p.Vital <= old.Vital || p.Str <= old.Str || p.Tgh <= old.Tgh || p.Dex <= old.Dex {
			t.Errorf("升级应按成长率加四项：%+v → %+v", old, *p)
		}
		if p.VariableAI != old.VariableAI+4*battle.AIFixPetLevelUp {
			t.Errorf("每升一级忠诚度变动 +500：%d → %d", old.VariableAI, p.VariableAI)
		}
		// 成长：每级加 成长率 × 4.5..6.0（档次决定范围）
		rank := rankRand[p.Rank]
		lo := float64(old.Alloc[0]) * float64(rank[0]) / 100 * 4
		hi := (float64(old.Alloc[0]) + 10) * float64(rank[1]) / 100 * 4
		if gain := float64(p.Vital - old.Vital); gain < lo-4 || gain > hi {
			t.Errorf("体力成长 %v 不在 [%v, %v]", gain, lo, hi)
		}
	})
}

func TestPetLoyalty(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, _ := petOwner(t, w, db, "loyal", 10, 50)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 10)
	w.Do(func() {
		e := w.players[id]
		p := e.pets.Pets[slot]
		modai := p.ModAI
		if modai <= 0 {
			modai = 100
		}
		want := min(100, int(float64(10*w.stats(e).Charm)*1.1/float64(10*modai)*100))
		if got := w.petLoyalty(e, p); got != want {
			t.Errorf("忠诚度应为 %d，实际 %d", want, got)
		}
		p.VariableAI = -100 * 100
		if got := w.petLoyalty(e, p); got != 0 {
			t.Errorf("变动值很低时忠诚度为 0：%d", got)
		}
	})
}

func TestPetWindow(t *testing.T) {
	w, db, g := setup(t)
	ene := petEnemy(t, g, 1)
	c, cl := petOwner(t, w, db, "keeper", 10, 60)
	id := int(c.ID)
	var slots []int
	for i := 0; i < PetSlots; i++ {
		slots = append(slots, givePet(t, w, id, ene, 1))
	}
	cl.take()
	// 待命最多 4 只
	for _, s := range slots {
		w.PetState(id, s, "standby")
	}
	p, _ := find[*proto.Pets](lastOf(cl.take()))
	n := 0
	for _, pi := range p.Pets {
		if pi.State == "standby" {
			n++
		}
	}
	if n != maxStandby {
		t.Errorf("待命最多 %d 只，实际 %d", maxStandby, n)
	}
	// 倒下（HP 0）的不能出战
	w.Do(func() { w.players[id].pets.Pets[slots[0]].HP = 0 })
	w.PetState(id, slots[0], "battle")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p.Battle != -1 {
		t.Error("HP 0 的宠物不能出战")
	}
	// 改名：16 个字节以内；别人抓的不能改
	w.PetRename(id, slots[1], "小乌")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p.Pets[1].FreeName != "小乌" {
		t.Errorf("应改名：%+v", p.Pets[1])
	}
	w.PetRename(id, slots[1], "一二三四五六七八九")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p != nil {
		t.Error("超过 16 个字节的名字不改")
	}
	w.Do(func() { w.players[id].pets.Pets[slots[2]].Owner = 999999 })
	w.PetRename(id, slots[2], "abc")
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p != nil {
		t.Error("别人抓的宠物不能改名")
	}
	// 丢出（_PET_dropPet）：出战中的也能丢，丢了改为没有出战
	w.Do(func() { w.players[id].pets.Pets[slots[3]].HP = 10 })
	w.PetState(id, slots[3], "battle")
	w.PetDrop(id, slots[3])
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p.Battle != -1 || len(p.Pets) != PetSlots-1 {
		t.Error("出战中的宠物丢出后应改为没有出战")
	}
	w.PetDrop(id, slots[4])
	if p, _ := find[*proto.Pets](lastOf(cl.take())); len(p.Pets) != PetSlots-2 {
		t.Error("应再丢出一只")
	}
}

// lastOf 只留最后一则宠物栏讯息（连发时取最新的）。
func lastOf(msgs []proto.Message) []proto.Message {
	for i := len(msgs) - 1; i >= 0; i-- {
		if _, ok := msgs[i].(*proto.Pets); ok {
			return msgs[i:]
		}
	}
	return nil
}

// flushSaves 等存档队列把之前的存档写完。
func flushSaves(w *World) {
	done := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(done) } })
	<-done
}

// 护士的"宠物回复"（NPC_WindowHealerAllHeal）：宠物 HP 补满；宠物没受伤时说不必回复。
func TestNursePetHeal(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "WindowHealer", "")
	ene := petEnemy(t, g, 1)
	c, cl := besideNPC(t, w, db, "petnurse", n)
	id := int(c.ID)
	slot := givePet(t, w, id, ene, 5)
	w.Do(func() { w.players[id].pets.Pets[slot].HP = 1 })
	cl.take()
	w.Talk(id, n.id)
	win, _ := find[*proto.NpcWindow](cl.take())
	if win == nil {
		t.Fatal("应打开护士的选单")
	}
	w.NpcWindowReply(id, n.id, win.Seq, 0, "6")
	msgs := cl.take()
	p, _ := find[*proto.Pets](msgs)
	if done, _ := find[*proto.NpcWindow](msgs); p == nil || p.Pets[0].HP != p.Pets[0].MaxHp || done == nil || !strings.Contains(done.Text, "已经没问题了") {
		t.Fatalf("宠物应回复：%+v", msgs)
	}
}

// rules.petDeathLoss：宠物倒下扣掉相当于升几级的成长（每项 (成长率 + 2.5) × 档次倍率中间值 × 倍数，不低于 1）；0 不扣。
func TestPetDeathLoss(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "loser", 30, 100)
	id := int(c.ID)
	p := &Pet{Name: "小龙", Level: 20, Vital: 5000, Str: 4000, Tgh: 3000, Dex: 2, Alloc: [4]int{120, 100, 80, 60}, Rank: 2}
	w.Do(func() { w.petDeathLoss(w.players[id], p) })
	if p.Vital != 5000 || p.Str != 4000 {
		t.Fatalf("petDeathLoss 为 0 时不该扣：%+v", p)
	}
	w.Rules.PetDeathLoss = 2
	w.Do(func() { w.petDeathLoss(w.players[id], p) })
	f := float64(490+540) / 2 * 0.01
	want := func(v, grow int) int { return v - int((float64(grow)+2.5)*f*2) }
	if p.Vital != want(5000, 120) || p.Str != want(4000, 100) || p.Tgh != want(3000, 80) || p.Dex != 1 {
		t.Fatalf("扣的量不对：%+v（想要 体 %d 腕 %d 耐 %d 敏 1）", p, want(5000, 120), want(4000, 100), want(3000, 80))
	}
	got := false
	for _, m := range cl.take() {
		if c, ok := m.(*proto.ChatMsg); ok && strings.Contains(c.Text, "成长减少") {
			got = true
		}
	}
	if !got {
		t.Fatal("应提示成长减少")
	}
}

func TestPartyReceivesBattlePetChanges(t *testing.T) {
	w, db, g := setup(t)
	owner, _ := petOwner(t, w, db, "pet-roster-owner", 30, 100)
	peer, client := petOwner(t, w, db, "pet-roster-peer", 30, 100)
	id := int(owner.ID)
	slot := givePet(t, w, id, petEnemy(t, g, 1), 12)
	w.Do(func() { w.joinPartyMain(w.players[int(peer.ID)], w.players[id]) })
	client.take()
	w.PetState(id, slot, "battle")
	msg, ok := find[*proto.PartyMember](client.take())
	if !ok || msg.ID != id || msg.BattlePet == nil || msg.BattlePet.Level != 12 || msg.BattlePet.HP <= 0 || msg.BattlePet.MaxHp < msg.BattlePet.HP {
		t.Fatalf("teammate did not receive the selected pet's vitals: %+v", msg)
	}
	w.PetState(id, slot, "rest")
	msg, ok = find[*proto.PartyMember](client.take())
	if !ok || msg.ID != id || msg.BattlePet != nil {
		t.Fatalf("teammate retained the resting pet: %+v", msg)
	}
}
