package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestProfessionBattleCommandSpendsMPAndGrows(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "chain student", 80, 60)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{23: {
			ID: 23, Class: professionFighter, Use: 1, MP: 7, Name: "连环攻击",
		}}
		w.game = &game
		p := w.players[id]
		p.char.Profession = professionFighter
		p.char.ProfessionLevel = 1
		p.char.ProfessionSkills = `[{"ID":23,"Proficiency":6999}]`
		p.char.MP = 50
		w.startBattleWith(p, []*battle.Fighter{target}, nil, nil)
		for seed := uint64(1); ; seed++ {
			rng := rand.New(rand.NewPCG(seed, 9))
			if rng.IntN(10001) > 6999 {
				w.rnd = rand.New(rand.NewPCG(seed, 9))
				break
			}
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0] != (proto.ProfessionBattleSkill{Slot: 0, Name: "连环攻击", Mp: 7}) {
		t.Fatalf("expected the player's learned skill as a battle option: %+v", start)
	}
	w.BattleCommand(id, string(battle.Profession), target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 43 {
		t.Fatal("accepted command did not resolve a turn")
	}
	found := false
	for _, e := range turn.Events {
		found = found || e.Skill == "连环攻击" && e.Target == target.Slot && e.ActorMp == 43
	}
	if !found {
		t.Fatalf("expected a named attack and 43 MP after the cast: %+v", turn.Events)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	var learned []learnedProfessionSkill
	if err != nil || json.Unmarshal([]byte(saved.ProfessionSkills), &learned) != nil ||
		len(learned) != 1 || learned[0].Proficiency != 7000 || saved.ProfessionLevel != 2 || saved.ProfessionPoints != 1 || saved.MP != 43 {
		t.Fatalf("unexpected progress on disk: classLv=%d points=%d MP=%d entries=%q err=%v",
			saved.ProfessionLevel, saved.ProfessionPoints, saved.MP, saved.ProfessionSkills, err)
	}
	w.Do(func() {
		p := w.players[id]
		f := p.fight.b.F[p.fight.slot]
		for _, attempt := range [][2]int{{1, target.Slot}, {0, f.Slot}} {
			if w.prepareProfessionCommand(p, attempt[0], attempt[1]).Kind != battle.None || f.MP != 43 {
				t.Error("invalid slot or friendly target spent MP")
			}
		}
		f.MP = 6
		if w.prepareProfessionCommand(p, 0, target.Slot).Kind != battle.None || f.MP != 6 {
			t.Error("unaffordable command spent MP")
		}
		f.MP = 7
	})
	cl.take()
	w.BattleCommand(id, string(battle.Profession), target.Slot, 0)
	turn, ok = find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 0 {
		t.Fatalf("spent-to-zero MP must be sent to the casting character: %+v", turn)
	}
}

func TestProfessionShieldRequiresWarShield(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "shield student", 80, 60)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{38: {
			ID: 38, Class: professionFighter, Use: 1, MP: 5, Name: "盾击",
		}}
		game.Items = map[int]*data.ItemDef{
			1: {Type: data.ItemShield},
			2: {Type: data.ItemWShield},
		}
		w.game = &game
		p := w.players[int(c.ID)]
		p.char.Profession, p.char.ProfessionLevel, p.char.MP = professionFighter, 1, 60
		p.char.ProfessionSkills = `[{"ID":38,"Proficiency":10000}]`
		target := &battle.Fighter{Slot: 10, HP: 1000, MaxHP: 1000}
		w.startBattleWith(p, []*battle.Fighter{target}, nil, nil)
		ordinary, warShield := &Item{ID: 1}, &Item{ID: 2}
		f := p.fight.b.F[p.fight.slot]
		for i, shield := range []*Item{nil, ordinary, warShield} {
			p.inv[data.SlotShield] = shield
			want := battle.None
			if shield == warShield {
				want = battle.Profession
			}
			if cmd := w.prepareProfessionCommand(p, 0, target.Slot); cmd.Kind != want || f.MP != 55-i*5 {
				t.Errorf("shield %d: got command %s, MP %d", i, cmd.Kind, f.MP)
			}
		}
	})
}

func TestProfessionEquipmentHitFromExistingInventory(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "hit bonus", 80, 60)
	w.Do(func() {
		game := *w.game
		game.Items = map[int]*data.ItemDef{
			1: {ID: 1, Type: data.ItemSpear, HitBonus: 5000},
			2: {ID: 2, Type: data.ItemWShield, HitBonus: 40, Parry: 500},
			3: {ID: 3, Type: data.ItemRing, HitBonus: 900, NeedProfession: professionWizard},
			4: {ID: 4, Type: data.ItemShield, HitBonus: 900, Parry: 800},
			5: {ID: 5, Type: data.ItemPetHead + data.PetItemSlots - 1, Parry: 100},
		}
		w.game = &game
		p := w.players[int(c.ID)]
		p.char.Profession = professionFighter
		p.inv = parseInventory("")
		p.inv[data.SlotArm], p.inv[data.SlotShield], p.inv[data.SlotDeco1] = &Item{ID: 1}, &Item{ID: 2}, &Item{ID: 3}
		p.inv = parseInventory(p.inv.String())
		if f := w.playerFighter(p, 0); f.HitBonus != 5040 || f.Parry != 500 {
			t.Errorf("existing equipped inventory supplied hit bonus %d and parry %d", f.HitBonus, f.Parry)
		}
		p.inv[data.SlotShield] = &Item{ID: 4}
		if f := w.playerFighter(p, 0); f.HitBonus != 5000 || f.Parry != 0 {
			t.Errorf("a non-war shield contributed to an equipment bonus: hit %d, parry %d", f.HitBonus, f.Parry)
		}
		p.pets.Pets[0] = &Pet{Level: 1, HP: 50, Vital: 800, Items: make([]*Item, data.PetItemSlots)}
		p.pets.Pets[0].Items[data.PetItemSlots-1] = &Item{ID: 5}
		if f := w.petFighter(p, 0, 5); f.Parry != 100 {
			t.Errorf("pet equipment is wrongly subject to the player's shield slot rule: %d", f.Parry)
		}
		w.startBattleWith(p, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000}}, nil, nil)
		p.inv[data.SlotArm], p.fight.itemsDirty = nil, true
		w.afterMemberTurn(p, nil)
		if got := p.fight.b.F[p.fight.slot].HitBonus; got != 0 {
			t.Errorf("broken weapon kept a hit bonus for the next round: %d", got)
		}
	})
}

func TestProfessionPassiveBonusesAndGrowth(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "passive student", 80, 60)
	other, _ := petOwner(t, w, db, "passive duel partner", 80, 60)
	w.Do(func() {
		game := *w.game
		game.Items = map[int]*data.ItemDef{1: {ID: 1, Type: data.ItemSpear}, 2: {ID: 2, Type: data.ItemClub}}
		game.ProfessionSkills = map[int]data.ProfessionSkill{
			25: {ID: 25, Class: professionFighter, Use: 1, Function: "PROFESSION_AVOID"},
			26: {ID: 26, Class: professionFighter, Use: 1, Function: "PROFESSION_WEAPON_FOCUS", Options: "枪"},
			28: {ID: 28, Class: professionFighter, Use: 1, Function: "PROFESSION_WEAPON_FOCUS", Options: "棍"},
			33: {ID: 33, Class: professionFighter, Use: 1, Function: "PROFESSION_REBACK"},
			53: {ID: 53, Class: professionFighter, Use: 1, Function: "PROFESSION_DEFLECT"},
		}
		w.game = &game
		e := w.players[int(c.ID)]
		e.char.Profession, e.char.ProfessionLevel = professionFighter, 9
		e.char.ProfessionSkills = `[{"ID":25,"Proficiency":6999},{"ID":26,"Proficiency":6999},{"ID":28,"Proficiency":6999},{"ID":53,"Proficiency":6999},{"ID":33,"Proficiency":7099}]`
		e.inv[data.SlotArm] = &Item{ID: 1}
		f := w.playerFighter(e, 0)
		if f.ProfessionDodge != 3 || f.ProfessionWeaponBonus != 13 || f.Atk != w.stats(e).Atk*113/100 || f.Parry != 0 ||
			f.ProfessionRecoveryRank != 7 {
			t.Errorf("incorrect native bonuses for rank six: %+v", f)
		}
		if options := w.professionBattleOptions(e); len(options) != 0 {
			t.Errorf("passives were offered as battle commands: %+v", options)
		}
		if !w.startDuel(e, w.players[int(other.ID)]) || e.fight.b.OnProfessionPractice == nil {
			t.Error("duel is missing the passive growth callback")
			return
		}
		for _, practice := range []battle.ProfessionPractice{battle.PracticeProfessionDodge, battle.PracticeProfessionWeapon, battle.PracticeProfessionParry, battle.PracticeProfessionStatusRecovery} {
			for seed := uint64(1); ; seed++ {
				rng := rand.New(rand.NewPCG(seed, 9))
				if rng.IntN(10001) > 7099 {
					w.rnd = rand.New(rand.NewPCG(seed, 9))
					break
				}
			}
			e.fight.b.OnProfessionPractice(e.fight.b.F[e.fight.slot], practice)
		}
		if got := e.fight.b.F[e.fight.slot].ProfessionRecoveryRank; got != 8 {
			t.Errorf("the new recovery rank must apply mid-battle: %d", got)
		}
		if f := w.playerFighter(e, 0); f.ProfessionWeaponBonus != 13 {
			t.Errorf("weapon focus changed incorrectly after growth: %d", f.ProfessionWeaponBonus)
		}
	})
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	var learned []learnedProfessionSkill
	if err != nil || json.Unmarshal([]byte(saved.ProfessionSkills), &learned) != nil || len(learned) != 5 ||
		learned[0].Proficiency != 7000 || learned[1].Proficiency != 7000 || learned[2].Proficiency != 6999 ||
		learned[3].Proficiency != 7000 || learned[4].Proficiency != 7100 {
		t.Fatalf("passive events must persist matching practice only: learned=%+v err=%v", learned, err)
	}
}

func TestProfessionSelfBattleCommand(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "transpose student", 80, 60)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{21: {
			ID: 21, Class: professionWizard, Use: 1, MP: 10, Name: "移形换位",
		}}
		w.game = &game
		p := w.players[id]
		p.char.Profession, p.char.ProfessionLevel, p.char.MP = professionWizard, 2, 60
		p.char.ProfessionSkills = `[{"ID":21,"Proficiency":9100}]`
		w.startBattleWith(p, []*battle.Fighter{target}, nil, nil)
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || !start.ProfessionSkills[0].SelfTarget || start.ProfessionSkills[0].Mp != 50 {
		t.Fatalf("expected self-target skill with proficiency-adjusted MP price: %+v", start)
	}
	w.BattleCommand(id, string(battle.Profession), target.Slot, 0)
	wrong, ok := find[*proto.BattleTurn](cl.take())
	if !ok || wrong.Self == nil || wrong.Self.Mp != 60 {
		t.Fatalf("enemy target should not spend MP: %+v", wrong)
	}
	w.BattleCommand(id, string(battle.Profession), start.MySlot, 0)
	right, ok := find[*proto.BattleTurn](cl.take())
	if !ok || right.Self == nil || right.Self.Mp != 10 {
		t.Fatalf("self cast must spend the advertised MP: %+v", right)
	}
	for _, event := range right.Events {
		if event.Stat == 37 && event.StatVal == 70 && event.Actor == start.MySlot {
			return
		}
	}
	t.Fatalf("self cast must publish its dodge bonus: %+v", right.Events)
}

func TestProfessionWizardAttackCommandUsesNativeMP(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "wizard attack", 80, 60)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{
			1:  {ID: 1, Class: professionWizard, Use: 1, MP: 10, Name: "火山泉", ReadySprite: 101697},
			18: {ID: 18, Class: professionWizard, Function: "PROFESSION_FIRE_PRACTICE"},
		}
		w.game = &game
		e := w.players[int(c.ID)]
		e.char.Profession, e.char.ProfessionLevel, e.char.MP = professionWizard, 3, 35
		e.char.ProfessionSkills = `[{"ID":1,"Proficiency":9100},{"ID":18,"Proficiency":6100}]`
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"}}, nil, nil)
		if got := e.fight.b.F[e.fight.slot].ProfessionMagicPractice[battle.ProfessionFire]; got != 16 {
			t.Errorf("fire proficiency at rank seven = %d, want 16", got)
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 35 {
		t.Fatalf("expected the rank-ten hostile spell option: %+v", start)
	}
	w.BattleCommand(int(c.ID), "profession", 10, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 0 {
		t.Fatalf("rank-ten spell did not spend all 35 MP: %+v", turn)
	}
	for _, e := range turn.Events {
		if e.Skill == "火山泉" && e.Target == 10 && e.Kind == "magic" && e.Damage > 0 {
			return
		}
	}
	t.Fatalf("no fire strike on the selected enemy: %+v", turn.Events)
}

func TestProfessionWizardAreaRejectsWrongGroupBeforeCharging(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "wizard area", 80, 60)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{
			8: {ID: 8, Class: professionWizard, Use: 1, Name: "电流术"},
			9: {ID: 9, Class: professionWizard, Use: 1, Name: "火星球"},
		}
		w.game = &game
		e := w.players[int(c.ID)]
		e.char.Profession, e.char.MP = professionWizard, 150
		e.char.ProfessionSkills = `[{"ID":8,"Proficiency":10000},{"ID":9,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000}}, nil, nil)
		f := e.fight.b.F[e.fight.slot]
		for _, wrong := range [][2]int{{0, 22}, {0, 23}, {0, 10}, {1, 21}, {1, 10}} {
			if cmd := w.prepareProfessionCommand(e, wrong[0], wrong[1]); cmd.Kind != battle.None || f.MP != 150 {
				t.Errorf("invalid group %v was accepted or consumed MP: %+v, MP %d", wrong, cmd, f.MP)
			}
		}
		if cmd := w.prepareProfessionCommand(e, 0, 21); cmd.Kind != battle.Profession || cmd.Target != 21 || f.MP != 50 {
			t.Errorf("enemy-side command did not consume 100 MP: %+v, MP %d", cmd, f.MP)
		}
		if cmd := w.prepareProfessionCommand(e, 1, 23); cmd.Kind != battle.Profession || cmd.Target != 23 || f.MP != 0 {
			t.Errorf("enemy-row command did not consume 50 MP: %+v, MP %d", cmd, f.MP)
		}
		// _PREVENT_TEAMATTACK is off in the reference build: the caster's own side and row are valid too (#567).
		f.MP = 150
		if cmd := w.prepareProfessionCommand(e, 0, 20); cmd.Kind != battle.Profession || cmd.Target != 20 || f.MP != 50 {
			t.Errorf("own-side command was refused: %+v, MP %d", cmd, f.MP)
		}
		if cmd := w.prepareProfessionCommand(e, 1, 26); cmd.Kind != battle.Profession || cmd.Target != 26 || f.MP != 0 {
			t.Errorf("own-row command was refused: %+v, MP %d", cmd, f.MP)
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 2 || start.ProfessionSkills[0].TargetMode != data.MagicTargetAllOtherSide ||
		start.ProfessionSkills[1].TargetMode != data.MagicTargetOneRow {
		t.Fatalf("H5 did not receive enemy-side and enemy-row options: %+v", start)
	}
}

func TestProfessionWizardBloodRequiresSelfAndUpdatesMP(t *testing.T) {
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "wizard blood", 80, 60)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = map[int]data.ProfessionSkill{
			11: {ID: 11, Class: professionWizard, Use: 1, Name: "嗜血成性"},
		}
		w.game = &game
		e := w.players[int(c.ID)]
		e.char.Profession, e.char.MP = professionWizard, 0
		e.char.ProfessionSkills = `[{"ID":11,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000, Tactics: "gu:1"}}, nil, nil)
		f := e.fight.b.F[e.fight.slot]
		f.HP, f.MaxHP, f.Luck = 100, 100, 0
		if cmd := w.prepareProfessionCommand(e, 0, 10); cmd.Kind != battle.None {
			t.Errorf("blood conversion should reject targeting an enemy: %+v", cmd)
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || !start.ProfessionSkills[0].SelfTarget || start.ProfessionSkills[0].Mp != 0 {
		t.Fatalf("missing free self-cast option: %+v", start)
	}
	w.BattleCommand(int(c.ID), "profession", start.MySlot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp < 34 || turn.Self.Mp > 36 {
		t.Fatalf("zero-MP cast should restore MP to the wizard: %+v", turn)
	}
}

func TestProfessionWizardChargeDoesNotRequireAnotherCast(t *testing.T) {
	for _, withPet := range []bool{false, true} {
		w, db, _ := setup(t)
		c, cl := petOwner(t, w, db, "wizard charge", 80, 60)
		w.Do(func() {
			game := *w.game
			game.ProfessionSkills = map[int]data.ProfessionSkill{
				13: {ID: 13, Class: professionWizard, Use: 1, Name: "火龙枪"},
			}
			w.game = &game
			e := w.players[int(c.ID)]
			e.char.Profession, e.char.MP = professionWizard, 100
			e.char.ProfessionSkills = `[{"ID":13,"Proficiency":10000}]`
			if withPet {
				e.pets.Pets[0] = &Pet{Level: 1, HP: 50, Vital: 800}
				e.pets.Battle = 0
			}
			w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 2000, MaxHP: 2000, Tactics: "gu:1"}}, nil, nil)
		})
		cl.take()
		w.BattleCommand(int(c.ID), "profession", 10, 0)
		if withPet {
			w.BattlePetCommand(int(c.ID), -1, -1)
		}
		turn, ok := find[*proto.BattleTurn](cl.take())
		if !ok || turn.Self == nil || !turn.Self.ProfessionCharging || turn.Self.Mp != 20 {
			t.Fatalf("expected the first of two turns to charge once: %+v", turn)
		}
		w.Do(func() {
			e := w.players[int(c.ID)]
			if e.fight.room.professionChargeOnly() == withPet {
				t.Error("only a room with no other input required should auto advance")
			}
		})
		w.BattleCommand(int(c.ID), "guard", -1, 0)
		if _, ok := find[*proto.BattleTurn](cl.take()); ok {
			t.Fatal("an unrelated command advanced a charging player")
		}
		w.BattleCommand(int(c.ID), "none", -1, 0)
		if withPet {
			if _, ok := find[*proto.BattleTurn](cl.take()); ok {
				t.Fatal("the wizard must still wait for the pet")
			}
			w.BattlePetCommand(int(c.ID), -1, -1)
		}
		turn, ok = find[*proto.BattleTurn](cl.take())
		if !ok || turn.Self == nil || turn.Self.ProfessionCharging || turn.Self.Mp != 20 {
			t.Fatalf("release should not spend a second 80 MP: %+v", turn)
		}
	}
}

func TestProfessionMagicEquipmentFromLiveData(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "wizard gear", 80, 60)
	w.Do(func() {
		p := w.players[int(c.ID)]
		for _, tc := range []struct{ id, element int }{
			{2917, battle.ProfessionFire},
			{2907, battle.ProfessionThunder},
			{2912, battle.ProfessionIce},
			{2922, battle.ProfessionThunder},
		} {
			if w.game.Items[tc.id] == nil {
				t.Errorf("live armor %d is missing", tc.id)
				continue
			}
			p.inv[data.SlotBody] = &Item{ID: tc.id}
			var want [3]int
			want[tc.element] = 10
			if got := w.playerFighter(p, 0).EquippedMagic.ProfessionResist; got != want {
				t.Errorf("live armor %d has resistance %v, want %v", tc.id, got, want)
			}
		}
		p.inv[data.SlotBody] = &Item{ID: 20184}
		p.inv = parseInventory(p.inv.String())
		w.startBattleWith(p, []*battle.Fighter{{Slot: 10, HP: 1000, MaxHP: 1000}}, nil, nil)
		f := p.fight.b.F[p.fight.slot]
		if f.EquippedMagic.Dodge != 40 || f.EquippedMagic.SpiritResist != ([4]int{40, 40, 40, 40}) {
			t.Errorf("old inventory should gain the live armor effects: %+v", f.EquippedMagic)
		}
		p.inv[data.SlotBody], p.fight.itemsDirty = nil, true
		w.afterMemberTurn(p, nil)
		if f.EquippedMagic != (battle.EquippedMagic{}) {
			t.Errorf("removed armor left working magic bonuses: %+v", f.EquippedMagic)
		}
	})
}

func TestProfessionWardBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "ward student", 80, 70)
	id, self := int(c.ID), -1
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 50
		e.char.ProfessionSkills = `[{"ID":59,"Proficiency":10000},{"ID":60,"Proficiency":10000},{"ID":61,"Proficiency":10000},{"ID":66,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 2000, MaxHP: 2000, Tactics: "gu:1"}}, nil, nil)
		self = e.fight.slot
		if cmd := w.prepareProfessionCommand(e, 0, 10); cmd.Kind != battle.None || e.char.MP != 50 {
			t.Error("invalid enemy target spent MP")
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 4 {
		t.Fatalf("expected all four learned wards: %+v", start)
	}
	for i, option := range start.ProfessionSkills {
		cost := 14
		if i == 3 {
			cost = 20
		}
		if option.Mp != cost || !option.SelfTarget || option.Name != skills[[]int{59, 60, 61, 66}[i]].Name {
			t.Fatalf("unexpected ward option: %+v", option)
		}
	}
	for i, tc := range []struct{ slot, id, mp int }{{0, 59, 36}, {3, 66, 16}} {
		w.BattleCommand(id, "profession", self, tc.slot)
		turn, ok := find[*proto.BattleTurn](cl.take())
		if !ok || turn.Self == nil || turn.Self.Mp != tc.mp {
			t.Fatalf("cast %d did not consume original MP: %+v", i, turn)
		}
		result := battle.MagicHit
		if i == 1 {
			result = battle.MagicFail
		}
		found := false
		for _, event := range turn.Events {
			found = found || event.Skill == skills[tc.id].Name && event.Target == self && event.Result == string(result)
		}
		if !found {
			t.Fatalf("cast %d should report %v: %+v", i, result, turn.Events)
		}
	}
}

func TestProfessionCallNatureBattleCommand(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "nature student", 80, 70)
	id := int(c.ID)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP, e.char.HP = professionHunter, 50, 1
		e.char.ProfessionSkills = `[{"ID":67,"Proficiency":5000}]`
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 30, MaxHP: 500, Tactics: "gu:1"}}, nil, func(string, []*entity) {})
		if cmd := w.prepareProfessionCommand(e, 0, 21); cmd.Kind != battle.None || e.char.MP != 50 {
			t.Error("wrong group should be rejected before spending MP")
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 {
		t.Fatalf("expected the learned ally heal in the menu: %+v", start)
	}
	option := start.ProfessionSkills[0]
	if option.Name != skills[67].Name || option.Mp != 50 || option.SelfTarget ||
		option.TargetMode != data.MagicTargetAllMySide {
		t.Fatalf("wrong ally-target choice: %+v", option)
	}
	w.BattleCommand(id, "profession", 20, option.Slot)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 0 {
		t.Fatalf("cast did not spend the advertised MP: %+v", turn)
	}
	for _, event := range turn.Events {
		if event.Skill == option.Name && event.Target == start.MySlot &&
			event.Result == string(battle.MagicHeal) && event.Damage > 0 {
			return
		}
	}
	t.Fatalf("client received no heal result: %+v", turn.Events)
}

func TestProfessionBoundaryBattleCommand(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "boundary student", 80, 70)
	id := int(c.ID)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 50
		e.char.ProfessionSkills = `[{"ID":68,"Proficiency":8000},{"ID":72,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{{Slot: 10, HP: 500, MaxHP: 500, Tactics: "gu:1"}}, nil, func(string, []*entity) {})
		if cmd := w.prepareProfessionCommand(e, 0, 21); cmd.Kind != battle.None || e.char.MP != 50 {
			t.Error("wrong group should be rejected before spending MP")
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 2 ||
		start.ProfessionSkills[0].TargetMode != data.MagicTargetAllMySide || start.ProfessionSkills[0].Mp != 15 ||
		start.ProfessionSkills[1].TargetMode != data.MagicTargetOther || start.ProfessionSkills[1].Mp != 20 {
		t.Fatalf("incorrect boundary options: %+v", start)
	}
	for _, tc := range []struct{ target, skill, mp, element int }{{20, 0, 35, 1}, {10, 1, 15, 0}} {
		w.BattleCommand(id, "profession", tc.target, tc.skill)
		turn, found := find[*proto.BattleTurn](cl.take())
		if !found || turn.Self == nil || turn.Self.Mp != tc.mp {
			t.Fatalf("wrong MP after casting: %+v", turn)
		}
		if !slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
			return e.Kind == "profession_boundary" && e.Target == start.MySlot && e.StatVal == tc.element
		}) {
			t.Fatalf("client missed boundary %d: %+v", tc.element, turn.Events)
		}
		w.Do(func() {
			e := w.players[id]
			if snap := w.fighterInfo(e.fight.room, e.fight.b.F[e.fight.slot]); snap.Boundary != tc.element {
				t.Errorf("late battle snapshot has wrong boundary %d, want %d", snap.Boundary, tc.element)
			}
		})
	}
}

func TestProfessionThroughBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "through student", 80, 70)
	id := int(c.ID)
	back := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	front := &battle.Fighter{Slot: 15, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionFighter, 30
		e.char.ProfessionSkills = `[{"ID":39,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{back, front}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		f := e.fight.b.F[e.fight.slot]
		f.FixAtk, f.FixQuick = 500, 100
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 21 ||
		start.ProfessionSkills[0].Slot != 0 || start.ProfessionSkills[0].TargetMode != 0 || start.ProfessionSkills[0].SelfTarget ||
		start.ProfessionSkills[0].Name != skills[39].Name {
		t.Fatalf("the original through attack should be selectable for 21 MP: %+v", start)
	}
	w.BattleCommand(id, "profession", back.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 9 {
		t.Fatalf("missing 21 MP charge: %+v", turn)
	}
	var strikes []proto.BattleEvent
	for _, event := range turn.Events {
		if event.Skill == skills[39].Name {
			strikes = append(strikes, event)
		}
	}
	if len(strikes) != 2 || strikes[0].Target != front.Slot || strikes[1].Target != back.Slot ||
		strikes[0].Kind != "magic" || strikes[1].Kind != "magic" || strikes[0].Damage <= strikes[1].Damage ||
		strikes[1].Damage <= 0 || strikes[0].Effect != 101674 || strikes[0].ActorMp != 9 {
		t.Fatalf("missing original two-target command settlement: %+v", strikes)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 9 {
		t.Fatalf("the battle cost did not persist: MP %d, error %v", saved.MP, err)
	}
}

func TestProfessionConvoluteBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "convolute student", 80, 70)
	id := int(c.ID)
	first := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	second := &battle.Fighter{Slot: 11, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionFighter, 30
		e.char.ProfessionSkills = `[{"ID":41,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{first, second}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		f := e.fight.b.F[e.fight.slot]
		f.FixAtk, f.FixQuick = 500, 100
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 28 ||
		start.ProfessionSkills[0].TargetMode != data.MagicTargetOneRow || start.ProfessionSkills[0].Name != skills[41].Name {
		t.Fatalf("the original row attack should be selectable for 28 MP: %+v", start)
	}
	w.BattleCommand(id, "profession", 23, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 2 {
		t.Fatalf("missing 28 MP charge: %+v", turn)
	}
	var strikes []proto.BattleEvent
	for _, event := range turn.Events {
		if event.Skill == skills[41].Name {
			strikes = append(strikes, event)
		}
	}
	if len(strikes) != 2 || strikes[0].Target != first.Slot || strikes[1].Target != second.Slot ||
		strikes[0].Kind != "magic" || strikes[1].Kind != "magic" || strikes[0].Damage <= strikes[1].Damage ||
		strikes[1].Damage <= 0 || strikes[0].Effect != 101656 || strikes[0].ActorMp != 2 {
		t.Fatalf("missing original row command settlement: %+v", strikes)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 2 {
		t.Fatalf("the battle cost did not persist: MP %d, error %v", saved.MP, err)
	}
}

func TestProfessionToxinBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "toxin student", 80, 70)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 10
		e.char.ProfessionSkills = `[{"ID":50,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		f := e.fight.b.F[e.fight.slot]
		f.FixAtk, f.FixQuick = 500, 100
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 5 ||
		start.ProfessionSkills[0].Name != skills[50].Name {
		t.Fatalf("the original toxin skill should be selectable for five MP: %+v", start)
	}
	w.BattleCommand(id, "profession", target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 5 ||
		!slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
			return e.Skill == skills[50].Name && e.Kind == "attack" && e.Target == target.Slot &&
				e.Damage > 0 && e.ActorMp == 5
		}) {
		t.Fatalf("missing original damage or MP settlement: %+v", turn)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 5 {
		t.Fatalf("the battle cost did not persist: MP %d, error %v", saved.MP, err)
	}
}

func TestProfessionOblivionUpdatesPetOwnerAndRejectsForgottenCommand(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	caster, casterClient := petOwner(t, w, db, "oblivion caster", 80, 70)
	owner, petClient := petOwner(t, w, db, "oblivion owner", 80, 70)
	casterID, ownerID := int(caster.ID), int(owner.ID)
	petSlot := givePet(t, w, ownerID, petEnemy(t, game, 1), 50)
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		a, b := w.players[casterID], w.players[ownerID]
		a.char.Profession, a.char.MP = professionHunter, 30
		a.char.ProfessionSkills = `[{"ID":62,"Proficiency":10000}]`
		a.pets.Battle, b.pets.Battle = -1, petSlot
		if !w.startDuel(a, b) {
			t.Error("could not start a duel with the reference skill")
			return
		}
		duel := a.fight.b
		duel.Rnd = rand.New(rand.NewPCG(1, 9))
		duel.F[a.fight.slot].FixQuick = 500
		pet := duel.F[b.fight.slot+5]
		pet.Skills = [7]*data.Skill{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}, {ID: 6}, {ID: 7}}
	})
	start, ok := find[*proto.BattleStart](casterClient.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 21 ||
		start.ProfessionSkills[0].TargetMode != battle.ProfessionTargetBattlePet {
		t.Fatalf("wrong reference targeting or MP: %+v", start)
	}
	petClient.take()
	w.BattleCommand(casterID, "profession", 15, 0)
	w.BattleCommand(ownerID, "guard", -1, 0)
	w.BattlePetCommand(ownerID, -1, -1)
	ownerTurn, ok := find[*proto.BattleTurn](petClient.take())
	if !ok || ownerTurn.Self == nil || ownerTurn.Self.PetForgotten == 0 || ownerTurn.Self.PetForgotten&1 != 0 {
		t.Fatalf("pet owner without a profession did not receive the live restriction: %+v", ownerTurn)
	}
	casterTurn, ok := find[*proto.BattleTurn](casterClient.take())
	if !ok || casterTurn.Self == nil || casterTurn.Self.Mp != 9 {
		t.Fatalf("wrong reference MP settlement: %+v", casterTurn)
	}
	slot := 1
	for ownerTurn.Self.PetForgotten&(1<<slot) == 0 {
		slot++
	}
	w.BattlePetCommand(ownerID, slot, 0)
	w.Do(func() {
		f := w.players[ownerID].fight
		if f.petCmd == nil || f.petCmd.Kind != battle.None {
			t.Error("forgotten command was accepted")
		}
		pet := f.b.F[f.slot+5]
		pet.Loyalty, pet.HP = 100, max(1, pet.MaxHP/4)
		pet.Skills[slot] = &data.Skill{ID: slot + 1, Func: "PETSKILL_SetMagicPet",
			Target: data.MagicTargetAllMySide, Option: "0|500|HP"}
		if cmd := w.residentPetHealingCommand(f, pet); cmd != nil {
			t.Error("resident selected a forgotten healing skill")
		}
	})
	for range 5 {
		w.BattleCommand(casterID, "guard", -1, 0)
		w.BattleCommand(ownerID, "guard", -1, 0)
		w.BattlePetCommand(ownerID, -1, -1)
	}
	packets := petClient.take()
	slices.Reverse(packets)
	if turn, ok := find[*proto.BattleTurn](packets); !ok || turn.Self == nil || turn.Self.PetForgotten != 0 {
		t.Fatalf("client did not receive the cleared skill mask: %+v", turn)
	}
	w.Do(func() {
		b := w.players[ownerID]
		pet := b.fight.b.F[b.fight.slot+5]
		if pet.ForgottenSkillMask() != 0 {
			t.Error("the skill locks did not expire")
		}
		if cmd := w.residentPetHealingCommand(b.fight, pet); cmd == nil || cmd.Skill != pet.Skills[slot] {
			t.Error("resident did not recover access to the healing skill")
		}
	})
}

func TestProfessionHunterAliasesWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		id        int
		mp        int
		mode      int
		selection string
	}{
		{"crafting catalog entry", 55, 25, 0, "enemy"},
		{"self-supply catalog entry", 58, 20, data.MagicTargetOther, "enemy"},
		{"self-supply selecting caster", 58, 20, data.MagicTargetOther, "caster"},
		{"self-supply selecting allied pet", 58, 20, data.MagicTargetOther, "pet"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			c, cl := petOwner(t, w, db, "hunter aliases", 80, 70)
			id := int(c.ID)
			target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
			var ownSlot int
			w.Do(func() {
				game := *w.game
				game.ProfessionSkills = skills
				w.game = &game
				e := w.players[id]
				e.char.Profession, e.char.MP = professionHunter, 30
				e.char.ProfessionSkills = fmt.Sprintf(`[{"ID":%d,"Proficiency":10000}]`, tc.id)
				if tc.selection == "pet" {
					e.pets.Pets[0] = &Pet{Level: 1, HP: 50, Vital: 800}
					e.pets.Battle = 0
				}
				w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
				ownSlot = e.fight.slot
				if tc.selection == "pet" && !e.fight.b.F[ownSlot+5].Alive() {
					t.Error("expected a live allied pet")
				}
			})
			start, ok := find[*proto.BattleStart](cl.take())
			if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != tc.mp ||
				start.ProfessionSkills[0].Name != skills[tc.id].Name || start.ProfessionSkills[0].TargetMode != tc.mode {
				t.Fatalf("the battle menu disagrees with the reference skill: %+v", start)
			}
			selected := target.Slot
			switch tc.selection {
			case "pet":
				selected = ownSlot + 5
			case "caster":
				selected = ownSlot
			}
			w.BattleCommand(id, "profession", selected, 0)
			if tc.selection == "pet" {
				w.BattlePetCommand(id, -1, -1)
			}
			turn, ok := find[*proto.BattleTurn](cl.take())
			if !ok || turn.Self == nil || turn.Self.Mp != 30-tc.mp {
				t.Fatalf("wrong original MP cost: %+v", turn)
			}
			if tc.id == 55 && !slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
				return e.Kind == "attack" && e.Target == target.Slot && e.Skill == skills[55].Name
			}) {
				t.Fatalf("original crafting entry should use a physical strike: %+v", turn.Events)
			}
			if tc.id == 58 {
				changes := map[int]int{}
				for _, e := range turn.Events {
					if e.Kind == "stat" && (e.Stat == 38 || e.Stat == 39) {
						if e.Target != ownSlot {
							t.Fatalf("self-supply changed another fighter: %+v", e)
						}
						changes[e.Stat] = e.StatVal
					}
				}
				if changes[38] != 40 || changes[39] != -30 {
					t.Fatalf("original self-supply entry should apply ENRAGE to the caster: %+v", turn.Events)
				}
			}
		})
	}
}

func TestProfessionEnragePetBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "enrage pet student", 80, 70)
	id := int(c.ID)
	pet := &battle.Fighter{Slot: 15, HP: 5000, MaxHP: 5000, Pet: true, Level: 1}
	enemy := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 20
		e.char.ProfessionSkills = `[{"ID":57,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{enemy, pet}, nil, func(string, []*entity) {})
		if cmd := w.prepareProfessionCommand(e, 0, enemy.Slot); cmd.Kind != battle.None || e.char.MP != 20 {
			t.Error("the server charged for an invalid non-pet target")
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].TargetMode != battle.ProfessionTargetBattlePet ||
		start.ProfessionSkills[0].Mp != 13 || !slices.ContainsFunc(start.Fighters, func(f proto.BattleFighter) bool {
		return f.Slot == pet.Slot && f.Pet
	}) {
		t.Fatalf("missing the native skill or live battle pet target: %+v", start)
	}
	w.BattleCommand(id, "profession", pet.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 7 || !slices.ContainsFunc(turn.Events, func(event proto.BattleEvent) bool {
		return event.Kind == "stat" && event.Target == pet.Slot && event.Stat == 38 && event.StatVal == 30
	}) {
		t.Fatalf("missing the original pet buff or MP settlement: %+v", turn)
	}
}

func TestProfessionScapegoatBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range []int{2, 12} {
		for _, mp := range []int{4, 5} {
			t.Run(fmt.Sprintf("slot%d/mp%d", slot, mp), func(t *testing.T) {
				w, db, _ := setup(t)
				c, cl := petOwner(t, w, db, "student", 80, 70)
				leader, _ := petOwner(t, w, db, "leader", 80, 70)
				ally, _ := petOwner(t, w, db, "ally", 80, 70)
				peer, _ := petOwner(t, w, db, "peer", 80, 70)
				id := int(c.ID)
				w.Do(func() {
					game := *w.game
					game.ProfessionSkills = skills
					w.game = &game
					e := w.players[id]
					e.char.Profession, e.char.MP = professionFighter, mp
					e.char.ProfessionSkills = `[{"ID":34,"Proficiency":10000}]`
					a, b, d := w.players[int(leader.ID)], w.players[int(ally.ID)], w.players[int(peer.ID)]
					team := &party{slots: [partyMax]*entity{a, b, e}}
					a.party, b.party, e.party = team, team, team
					if slot == 12 {
						a, d = d, a
					}
					if !w.startDuel(a, d) {
						t.Error("could not start duel")
					}
				})
				start, ok := find[*proto.BattleStart](cl.take())
				if !ok || start.MySlot != slot || len(start.ProfessionSkills) != 1 ||
					!start.ProfessionSkills[0].SelfTarget || start.ProfessionSkills[0].Mp != 5 ||
					start.ProfessionSkills[0].Name != skills[34].Name {
					t.Fatalf("unexpected skill or slot: %+v", start)
				}
				for _, other := range []int{int(leader.ID), int(ally.ID), int(peer.ID)} {
					w.BattleCommand(other, "guard", -1, -1)
				}
				w.BattleCommand(id, "profession", slot, 0)
				messages := cl.take()
				turn, ok := find[*proto.BattleTurn](messages)
				if !ok || turn.Self == nil {
					t.Fatal("missing duel turn")
				}
				wantMP, wantEvents := 0, 1
				if mp == 4 {
					wantMP, wantEvents = 4, 0
					if !slices.ContainsFunc(messages, func(m proto.Message) bool {
						msg, ok := m.(*proto.ChatMsg)
						return ok && msg.Text == "气力不足，无法使用职业技能。"
					}) {
						t.Error("missing insufficient MP warning")
					}
				}
				count := 0
				for _, event := range turn.Events {
					if event.Kind == "stat" && event.Stat == 39 {
						count++
						if event.Actor != slot || event.Target != slot || event.StatVal != -10 {
							t.Errorf("unexpected defense warning: %+v", event)
						}
					}
				}
				if count != wantEvents || turn.Self.Mp != wantMP {
					t.Fatalf("defense events=%d MP=%d, want %d and %d", count, turn.Self.Mp, wantEvents, wantMP)
				}
			})
		}
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "scapegoat student", 80, 70)
	id := int(c.ID)
	var ownSlot int
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionFighter, 10
		e.char.ProfessionSkills = `[{"ID":34,"Proficiency":10000}]`
		target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		ownSlot = e.fight.slot
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || !start.ProfessionSkills[0].SelfTarget ||
		start.ProfessionSkills[0].Mp != 5 || start.ProfessionSkills[0].Name != skills[34].Name {
		t.Fatalf("the original skill should be selectable on self for 5 MP: %+v", start)
	}
	w.BattleCommand(id, "profession", ownSlot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 5 || !slices.ContainsFunc(turn.Events, func(event proto.BattleEvent) bool {
		return event.Kind == "stat" && event.Target == ownSlot && event.Stat == 39 && event.StatVal == -10
	}) {
		t.Fatalf("missing the original defense warning or MP cost: %+v", turn)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 5 {
		t.Fatalf("the battle cost did not persist: MP %d, error %v", saved.MP, err)
	}
}

func TestProfessionChaosBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "chaos student", 80, 70)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionFighter, 30
		e.char.ProfessionSkills = `[{"ID":42,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		f := e.fight.b.F[e.fight.slot]
		f.FixAtk, f.FixQuick = 500, 100
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 28 ||
		start.ProfessionSkills[0].Name != skills[42].Name {
		t.Fatalf("the original chaos skill should be selectable for 28 MP: %+v", start)
	}
	w.BattleCommand(id, "profession", target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 2 {
		t.Fatalf("missing chaos attack or MP settlement: %+v", turn)
	}
	var strikes []proto.BattleEvent
	for _, event := range turn.Events {
		if event.Skill == skills[42].Name {
			strikes = append(strikes, event)
		}
	}
	if len(strikes) != 5 || strikes[0].Target != target.Slot || strikes[0].ActorMp != 2 ||
		strikes[0].Effect != 101684 || strikes[0].Kind != "attack" || strikes[4].Combo {
		t.Fatalf("missing the five native strikes or animation: %+v", strikes)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 2 {
		t.Fatalf("the battle cost did not persist: MP %d, error %v", saved.MP, err)
	}
}

func TestProfessionControlBattleCommandsWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "control student", 80, 70)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 30
		e.char.ProfessionSkills = `[{"ID":46,"Proficiency":10000},{"ID":48,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		if cmd := w.prepareProfessionCommand(e, 0, e.fight.slot); cmd.Kind != battle.None {
			t.Error("control must reject same-side targets")
		}
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 2 || start.ProfessionSkills[0].Mp != 13 ||
		start.ProfessionSkills[1].Mp != 11 {
		t.Fatalf("expected actual skills and prices in the battle menu: %+v", start)
	}
	for _, tc := range []struct{ slot, skill, mp int }{{0, 46, 17}, {1, 48, 6}} {
		w.BattleCommand(id, "profession", target.Slot, tc.slot)
		turn, ok := find[*proto.BattleTurn](cl.take())
		if !ok || turn.Self == nil || turn.Self.Mp != tc.mp ||
			!slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
				return e.Skill == skills[tc.skill].Name && e.Target == target.Slot &&
					e.Effect == skills[tc.skill].AttackSprite && e.ActorMp == tc.mp
			}) {
			t.Fatalf("missing original effect or MP settlement: %+v", turn)
		}
	}
}

func TestProfessionCavalryBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "cavalry student", 80, 70)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1",
		Ride: &battle.Mount{HP: 500, MaxHP: 500, Def: 10}}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionFighter, 30
		e.char.ProfessionSkills = `[{"ID":54,"Proficiency":10000}]`
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		f := e.fight.b.F[e.fight.slot]
		f.FixAtk, f.FixQuick = 800, 100
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 11 ||
		start.ProfessionSkills[0].Name != skills[54].Name {
		t.Fatalf("wrong native skill in the battle menu: %+v", start)
	}
	w.BattleCommand(id, "profession", target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 19 {
		t.Fatalf("expected 11 MP spent by the original command: %+v", turn)
	}
	if !slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
		return e.Skill == skills[54].Name && e.Target == target.Slot && e.Damage > 0 &&
			e.PetDamage == (e.Damage+e.PetDamage)*80/100 && e.ActorMp == 19
	}) {
		t.Fatalf("the client missed the native rider and mount damage: %+v", turn.Events)
	}
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.MP != 19 {
		t.Fatalf("the battle cost did not persist: MP %d, error %v", saved.MP, err)
	}
}

func TestProfessionDocileBattleCommandRespectsCaptureItem(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	nativeEnemy := game.Battle.Enemies[1912]
	if nativeEnemy == nil || nativeEnemy.TempNo != 962 || nativeEnemy.PetFlag != 1 {
		t.Fatal("native receipt-gated 讦谯龙 is missing")
	}
	c, cl := petOwner(t, w, db, "docile student", 80, 100)
	id := int(c.ID)
	w.Do(func() {
		catalog := *game
		catalog.ProfessionSkills = skills
		w.game = &catalog
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 20
		e.char.ProfessionSkills = `[{"ID":56,"Proficiency":10000}]`
		enemy := enemyFighter(w, nativeEnemy, nativeEnemy.LvMin, 10)
		enemy.HP, enemy.Tactics = 1, "gu:1"
		w.startBattleWith(e, []*battle.Fighter{enemy}, nil, func(string, []*entity) {})
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 {
		t.Fatalf("expected the learned capture buff: %+v", start)
	}
	option := start.ProfessionSkills[0]
	if option.Name != skills[56].Name || option.Mp != 10 ||
		option.TargetMode != data.MagicTargetOther || option.SelfTarget {
		t.Fatalf("incorrect docile menu: %+v", option)
	}
	w.BattleCommand(id, "profession", start.MySlot, option.Slot)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 10 || !slices.ContainsFunc(turn.Events, func(event proto.BattleEvent) bool {
		return event.Skill == option.Name && event.Target == start.MySlot && event.Result == string(battle.MagicHit)
	}) {
		t.Fatalf("client did not receive the skill and MP change: %+v", turn)
	}
	w.Do(func() {
		e := w.players[id]
		fighter, enemy := e.fight.b.F[e.fight.slot], e.fight.b.F[10]
		if fighter.CaptureUp < 27 || battle.CaptureRate(fighter, enemy) <= 0 || w.canCapture(e, enemy) {
			t.Error("the active bonus must improve the chance without granting item eligibility")
		}
	})
	w.BattleCommand(id, "capture", 10, -1)
	turn, ok = find[*proto.BattleTurn](cl.take())
	if !ok || !slices.ContainsFunc(turn.Events, func(event proto.BattleEvent) bool {
		return event.Kind == "capture" && !event.OK
	}) {
		t.Fatalf("a capture attempt without the receipt should fail: %+v", turn)
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight == nil || e.fight.b.F[e.fight.slot].CaptureUp != 0 || e.pets.free() != 0 {
			t.Error("the refused attempt must spend the boost and leave the pet in battle")
		}
	})
}

func TestEquipmentStatusProtectionFromLiveData(t *testing.T) {
	w, db, _ := setup(t)
	c, _ := petOwner(t, w, db, "protected hunter", 80, 60)
	w.Do(func() {
		p := w.players[int(c.ID)]
		for _, tc := range []struct {
			id   int
			want battle.EquippedMagic
		}{
			{2898, battle.EquippedMagic{Weakness: 30}},
			{2899, battle.EquippedMagic{Barrier: 30}},
			{2900, battle.EquippedMagic{Silence: 30}},
			{2901, battle.EquippedMagic{Dismount: 30}},
			{20643, battle.EquippedMagic{Silence: 15}},
		} {
			p.inv[data.SlotDeco1] = &Item{ID: tc.id}
			p.inv = parseInventory(p.inv.String())
			if got := w.playerFighter(p, 0).EquippedMagic; got != tc.want {
				t.Errorf("item %d protection = %+v, want %+v", tc.id, got, tc.want)
			}
			p.inv[data.SlotDeco1] = nil
			if got := w.playerFighter(p, 0).EquippedMagic; got != (battle.EquippedMagic{}) {
				t.Errorf("removed item %d retained protection %+v", tc.id, got)
			}
		}
	})
}

func TestProfessionInstigateBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "instigate student", 80, 70)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionHunter, 30
		e.char.ProfessionSkills = `[{"ID":52,"Proficiency":10000}]`
		e.pets.Battle = -1
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		e.fight.b.F[e.fight.slot].FixQuick = 500
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 17 ||
		start.ProfessionSkills[0].TargetMode != data.MagicTargetOther {
		t.Fatalf("missing the original skill and cost in the battle menu: %+v", start)
	}
	w.BattleCommand(id, "profession", target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 13 || !slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
		return e.Skill == skills[52].Name && e.Target == target.Slot && e.Status == battle.StInstigate &&
			e.Effect == skills[52].AttackSprite && e.ActorMp == 13
	}) {
		t.Fatalf("missing original monster targeting or MP settlement: %+v", turn)
	}
}

func TestProfessionIceMirrorBattleCommandWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	c, cl := petOwner(t, w, db, "ice mirror student", 80, 70)
	id := int(c.ID)
	target := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Def: 1600, Tactics: "gu:1"}
	w.Do(func() {
		game := *w.game
		game.ProfessionSkills = skills
		w.game = &game
		e := w.players[id]
		e.char.Profession, e.char.MP = professionWizard, 60
		e.char.ProfessionSkills = `[{"ID":14,"Proficiency":10000}]`
		e.pets.Battle = -1
		w.startBattleWith(e, []*battle.Fighter{target}, nil, func(string, []*entity) {})
		e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
		e.fight.b.F[e.fight.slot].FixQuick = 500
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 40 {
		t.Fatalf("expected the actual skill and rank-ten cost in the battle menu: %+v", start)
	}
	w.BattleCommand(id, "profession", target.Slot, 0)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok || turn.Self == nil || turn.Self.Mp != 20 || !slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
		return e.Skill == skills[14].Name && e.Target == target.Slot && e.Effect == skills[14].AttackSprite &&
			e.Damage == 800 && e.ActorMp == 20 && e.Att == "0|0|0|0|-50|101697"
	}) {
		t.Fatalf("wrong damage, animation or MP settlement for Ice Mirror: %+v", turn)
	}
}

func TestProfessionEncloseBattleCommandsWithReferenceCatalog(t *testing.T) {
	pack := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if pack == "" {
		t.Skip("set the reference data directory")
	}
	skills, err := data.LoadProfessionSkills(filepath.Join(pack, "profession.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, _ := setup(t)
	for _, tc := range []struct{ id, status, practice int }{
		{15, battle.StFireEnclose, 18}, {16, battle.StThunderEnclose, 20}, {17, battle.StIceEnclose, 19},
	} {
		skill := skills[tc.id]
		t.Run(skill.Name, func(t *testing.T) {
			c, cl := petOwner(t, w, db, fmt.Sprintf("enclose-%d", tc.id), 80, 70)
			id := int(c.ID)
			foe := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "gu:1"}
			w.Do(func() {
				game := *w.game
				game.ProfessionSkills = skills
				w.game = &game
				e := w.players[id]
				e.char.Profession, e.char.MP = professionWizard, 60
				e.char.ProfessionSkills = fmt.Sprintf(`[{"ID":%d,"Proficiency":10000},{"ID":%d,"Proficiency":101}]`, tc.id, tc.practice)
				e.pets.Battle = -1
				w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
				e.fight.b.Rnd = rand.New(rand.NewPCG(1, 9))
				e.fight.b.F[e.fight.slot].FixQuick = 500
			})
			start, ok := find[*proto.BattleStart](cl.take())
			if !ok || len(start.ProfessionSkills) != 1 || start.ProfessionSkills[0].Mp != 50 ||
				start.ProfessionSkills[0].TargetMode != data.MagicTargetOther {
				t.Fatalf("missing original enclose battle menu option: %+v", start)
			}
			w.BattleCommand(id, "profession", start.MySlot, 0)
			turn, ok := find[*proto.BattleTurn](cl.take())
			if !ok || turn.Self == nil || turn.Self.Mp != 10 || !slices.ContainsFunc(turn.Events, func(e proto.BattleEvent) bool {
				return e.Skill == skill.Name && e.Target == start.MySlot && e.Effect == skill.AttackSprite &&
					e.Status == tc.status && e.ActorMp == 10
			}) {
				t.Fatalf("wrong self-cast status, animation or MP: %+v", turn)
			}
		})
	}
}
