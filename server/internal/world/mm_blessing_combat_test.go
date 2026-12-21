package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
)

func TestMMBlessingRecovery(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 32020, 20, 12, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			target := w.petFromEnemy(g.Battle.Enemies[1])
			e.pets.Pets[2], e.pets.Battle = target, 2
			e.aiActor.mmTarget = target
			e.aiActor.resident.script = &residentScriptRun{cavePets: battlePetBlessing(e, nil, target, m)}
			defer func() { e.aiActor.resident.script = nil }()
			ft := &fight{b: &battle.Battle{}, room: &battleRoom{npc: &entity{}, members: []*entity{e}}, pet: 2}
			if !w.mmBlessingFight(e, ft) {
				t.Fatal("cave guard not recognized")
			}
			e.char.HP, _ = w.maxHPMP(e)
			e.char.HP = e.char.HP * 84 / 100
			before := e.char.HP
			e.inv[11] = w.newItem(g.Items[1501])
			e.inv[11].QuestReward = true
			if w.mmGuardRation(e) {
				t.Error("protected dose")
			}
			e.inv[11].QuestReward = false
			if !w.mmGuardRation(e) || e.inv[11] != nil || e.char.HP >= 0 && e.char.HP <= before {
				t.Error("did not heal before challenge")
			}
			ft.room.pvp = true
			if w.mmBlessingFight(e, ft) {
				t.Error("PvP")
			}
			ft.room.pvp = false
			ft.room.npc = nil
			if w.mmBlessingFight(e, ft) {
				t.Error("random battle")
			}
			e.inv[data.SlotArm] = w.newItem(g.Items[24139])
			for _, slot := range []int{0, 10} {
				player := &battle.Fighter{Slot: slot, Player: true, HP: 630, MaxHP: 679, MP: 40}
				pet := &battle.Fighter{Slot: slot + 5, Pet: true, HP: 400, MaxHP: 1433}
				ft.b = battle.New(w.rnd)
				ft.slot = slot
				ft.b.Add(player)
				ft.b.Add(pet)
				cmd := w.mmBlessingHeal(e, ft, player, 10, true)
				if cmd == nil || cmd.Kind != battle.Magic || cmd.Target != 20+player.Side() || cmd.MP != 0 || !magicTargetValid(cmd.Magic, cmd.Target, slot) {
					t.Fatalf("invalid group target %#v", cmd)
				}
				if w.mmBlessingHeal(e, ft, player, 10, false) != nil || w.mmBlessingHeal(e, ft, player, 1, true) != nil {
					t.Error("healing outside group fight")
				}
				foe := (slot + battle.SideOffset) % 20
				ft.b.Add(&battle.Fighter{Slot: foe, HP: 100, MaxHP: 800})
				ft.b.Resolve(map[int]battle.Command{slot: *cmd, slot + 5: {Kind: battle.Guard}, foe: {Kind: battle.Guard}})
				if pet.HP <= 400 || player.HP <= 630 || player.MP != 40 || ft.b.F[foe].HP != 100 {
					t.Fatalf("actual recovery side %d hp %d/%d mana %d foe %d", slot, player.HP, pet.HP, player.MP, ft.b.F[foe].HP)
				}
				pet.HP = pet.MaxHP
				if !mmGuardBurst(player, pet, 7, 1) || !mmGuardBurst(player, pet, 3, player.HP) ||
					mmGuardBurst(player, pet, 6, 1) || mmGuardBurst(player, pet, 2, player.HP) {
					t.Fatal("boss volley estimate")
				}
				pet.HP = 0
				if mmGuardBurst(player, pet, 10, player.HP) {
					t.Fatal("guard with no attacking pet")
				}
				pet.HP = pet.MaxHP
				if w.mmBlessingHeal(e, ft, player, 10, true) != nil {
					t.Error("wasted attack")
				}
			}
		})
	})
}

func TestMMKelAfterScenery(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 1200, 48, 37, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			m.Level, m.LimitLevel = 20, 25
			m.HP = w.petMaxHP(m) / 2
			e.inv[10] = w.newItem(g.Items[1501])
			if w.prepareMMKelPractice(e, m) {
				t.Fatal("unbound resident used medicine")
			}
			e.aiActor.mmCareOnly = true
			e.inv[10].QuestReward = true
			if w.prepareMMKelPractice(e, m) {
				t.Fatal("used protected medicine")
			}
			e.inv[10].QuestReward = false
			before := m.HP
			if !w.prepareMMKelPractice(e, m) || m.HP <= before || e.pets.Battle != -1 {
				t.Fatal("did not heal parked trainee")
			}
			if w.prepareMMKelPractice(e, m) {
				t.Error("repeated treatment")
			}
		})
	})
}

func TestMMVillageSmallRation(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			for i := 10; i < len(e.inv); i++ {
				e.inv[i] = w.newItem(g.Items[1501])
			}
			e.inv[10], e.inv[11] = w.newItem(g.Items[1732]), w.newItem(g.Items[1732])
			e.inv[11].QuestReward = true
			if w.mmSupplyRoom(e) {
				t.Fatal("spent marked food")
			}
			e.inv[11].QuestReward = false
			if !w.mmSupplyRoom(e) || e.inv[11] != nil || e.inv[10] == nil || w.mmSupplyRoom(e) {
				t.Error("unexpected cleanup")
			}
		})
	})
}

func TestMMHuntReserve(t *testing.T) {
	for _, c := range []struct {
		doses, bottles int
		spirit         bool
		want           int
	}{
		{0, 0, true, 6}, {1, 0, true, 6}, {2, 0, true, 10}, {0, 1, true, 10}, {1, 2, false, 6}, {6, 0, false, 10},
	} {
		if got := mmHuntReserve(c.doses, c.bottles, c.spirit); got != c.want {
			t.Errorf("%+v got %d", c, got)
		}
	}
}

func TestMMFinalRation(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			w.EnableMMSurplusCleanup()
			e.aiActor.mmCareOnly = true
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			m.Level, m.LimitLevel, m.Alloc = 75, 79, [4]int{50, 50, 50, 50}
			for i := 10; i < len(e.inv); i++ {
				e.inv[i] = w.newItem(g.Items[1511])
			}
			for i := 10; i < 16; i++ {
				e.inv[i] = w.newItem(g.Items[1501])
			}
			e.inv[16] = nil
			// Use ordinary attributes so even the lowest recovery roll fills a 6% gap.
			e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 110, 140, 90, 100
			hp, _ := w.maxHPMP(e)
			e.char.HP, m.HP = hp*94/100, w.petMaxHP(m)*85/100
			before, petBefore := e.char.HP, m.HP
			e.aiActor.mmCareOnly = false
			if w.mmFinalRation(e, m) || e.char.HP != before || m.HP != petBefore || w.kelDoses(e) != 6 {
				t.Fatal("unbound campaign spent a ration")
			}
			e.aiActor.mmCareOnly = true
			if w.freeBagSlots(e) != 1 || !w.mmFinalRation(e, m) || e.char.HP != -1 || m.HP != petBefore || w.kelDoses(e) != 5 {
				t.Error("player ration", w.freeBagSlots(e), e.char.HP, m.HP, w.kelDoses(e))
				return
			}

			if !w.mmFinalRation(e, m) || m.HP <= petBefore || w.freeBagSlots(e) != 3 || w.kelDoses(e) != 4 {
				t.Error("MM ration", w.freeBagSlots(e), m.HP, w.kelDoses(e))
				return
			}
			for i := 10; i < len(e.inv); i++ {
				if e.inv[i] == nil {
					e.inv[i] = w.newItem(g.Items[1511])
				}
			}
			e.char.HP = before
			if w.mmFinalRation(e, m) || w.kelDoses(e) != 4 || e.char.HP != before {
				t.Error("reserve")
			}
		})
	})
}

func TestMMFirePair(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 30001, 10, 10, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			a := e.aiActor
			v := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
			v.Level, v.HP = MaxLevel, 1000
			e.char.Level = MaxLevel
			e.pets.Pets[2], e.pets.Battle = v, 2
			a.mmTarget, a.mmBinding = v, &mmVeteranBinding{Profile: a.key, Pet: mmVeteran(v)}
			e.inv[data.SlotArm] = w.newItem(g.Items[24139])
			ft := &fight{b: battle.New(w.rnd), room: &battleRoom{members: []*entity{e}, practiceArea: g.Battle.AreaAt(30001, 10, 10)}, pet: 2}
			e.fight = ft
			defer func() { e.fight = nil }()
			ft.b.Add(&battle.Fighter{Slot: 0, Player: true, HP: 600, MaxHP: 600})
			ft.b.Add(&battle.Fighter{Slot: 5, Pet: true, HP: 1000, MaxHP: 1000})
			for i := 10; i <= 12; i++ {
				ft.b.Add(&battle.Fighter{Slot: i, HP: 100, MaxHP: 100})
				if w.mmFirePair(e, ft) != (i == 11) {
					t.Errorf("wrong group size %d", i-9)
				}
				if i == 10 {
					m.Alloc = [4]int{25, 35, 25, 50}
					if w.mmStoneAid(e, ft, ft.b.F[0], true) != nil {
						t.Fatal("healed a healthy hunter")
					}
					ft.b.F[5].HP = 860
					if cmd := w.mmStoneAid(e, ft, ft.b.F[0], true); cmd == nil || cmd.Target != 20 || cmd.MP != 0 || cmd.Magic.ID != 23 {
						t.Fatal("missing free hunt heal", cmd)
					}
					a.mmBinding.Revoked = true
					if w.mmStoneAid(e, ft, ft.b.F[0], true) != nil {
						t.Fatal("unbound cast")
					}
					a.mmBinding.Revoked = false
					ft.b.F[5].HP = 1000
				}
				if i != 11 {
					continue
				}
				a.mmBinding.Revoked = true
				if w.mmFirePair(e, ft) {
					t.Error("revoked escort")
				}
				a.mmBinding.Revoked = false
				arm := e.inv[data.SlotArm]
				e.inv[data.SlotArm] = nil
				if w.mmFirePair(e, ft) {
					t.Error("missing free group heal")
				}
				e.inv[data.SlotArm] = arm
				ft.b.F[5].HP = 0
				if w.mmFirePair(e, ft) {
					t.Error("lost escort")
				}
				ft.b.F[5].HP = 1000
			}
		})
	})
}

func TestMMFireRefill(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 30001, 10, 10, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			a := e.aiActor
			v := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
			v.Level = MaxLevel
			v.HP = w.petMaxHP(v) / 2
			e.pets.Pets[2], e.pets.Battle = v, 2
			a.mmTarget, a.mmBinding = v, &mmVeteranBinding{Profile: a.key, Pet: mmVeteran(v)}
			var def *data.ItemDef
			for _, d := range g.Items {
				if d == nil {
					continue
				}
				magic := g.Battle.Magics[d.MagicID]
				if magic != nil && magic.Func == "MAGIC_OtherRecovery" && magic.Field == 0 && d.MagicMP >= 2 && d.MagicMP <= 10 && data.EquipSlot(d.Type) >= 0 && (def == nil || d.ID < def.ID) {
					def = d
				}
			}
			if def == nil {
				t.Fatal("missing pet heal")
			}
			e.inv[data.EquipSlot(def.Type)] = w.newItem(def)
			e.char.HP, e.char.MP = w.maxHPMP(e)
			top := e.char.MP
			e.char.MP = (top + 3) / 4
			care := basicResidentFieldRecovery()
			care.healHP, care.petHP = 85, 85
			hp, mp := v.HP, e.char.MP
			e.inv[10] = w.newItem(g.Items[1513])
			e.inv[10].QuestReward = true
			if w.refillFireEscort(e, care, top) || e.inv[10] == nil {
				t.Fatal("quest bottle consumed")
			}
			e.inv[10].QuestReward = false
			a.mmBinding.Revoked = true
			if w.refillFireEscort(e, care, top) {
				t.Fatal("unbound refill")
			}
			a.mmBinding.Revoked = false
			if w.recoverWithAssist(e, care) || !w.refillFireEscort(e, care, top) || e.char.MP <= mp || v.HP != hp || e.inv[10] != nil {
				t.Fatalf("gap not closed mp=%d/%d before=%d hp=%d/%d", e.char.MP, top, mp, v.HP, hp)
			}
			e.inv[11] = w.newItem(g.Items[1513])
			if w.refillFireEscort(e, care, top) || !w.recoverWithAssist(e, care) || v.HP <= hp || e.inv[11] == nil {
				t.Fatal("expected one cast and no more bottles")
			}
		})
	})
}

func TestMMBowPressure(t *testing.T) {
	b := battle.New(nil)
	p := &battle.Fighter{Slot: 0, Player: true, HP: 1000, MaxHP: 1000, Atk: 500, Weapon: data.ItemBow, AttackMin: 5, AttackMax: 5}
	pet := &battle.Fighter{Slot: 5, Pet: true, HP: 1000, MaxHP: 1000}
	var group []*battle.Fighter
	for i := 0; i < 5; i++ {
		group = append(group, &battle.Fighter{Slot: 10 + i, Atk: 40, HP: 100, MaxHP: 100})
	}
	// Five simultaneous shots. A serial plan instead counts 15 enemy actions.
	if worn, lethal := mmBowPracticePressure(b, p, pet, group); worn || lethal {
		t.Fatal("unnecessary serial fire")
	}
	p.AttackMin = 4
	if worn, _ := mmBowPracticePressure(b, p, pet, group); !worn {
		t.Fatal("counted a fifth shot that is not guaranteed")
	}
	p.AttackMin = 5
	pet.HP = 20
	if _, lethal := mmBowPracticePressure(b, p, pet, group); !lethal {
		t.Fatal("ignored risk to trainee")
	}
	pet.HP = 1000
	p.HP = 20
	if _, lethal := mmBowPracticePressure(b, p, pet, group); !lethal {
		t.Fatal("ignored opening volley")
	}
}

func TestMMGuardSpike(t *testing.T) {
	p := &battle.Fighter{HP: 430, MaxHP: 679}
	pet := &battle.Fighter{HP: 1100, MaxHP: 1431}
	if !mmGuardBurst(p, pet, 5, 539) || mmGuardBurst(p, pet, 5, 80) {
		t.Fatal("guard a burst, heal in a lull")
	}
	p.HP = 69
	if mmGuardBurst(p, pet, 10, 872) {
		t.Fatal("must allow recovery with a critically injured player")
	}
	p.Weapon, p.AttackMin, p.HP = data.ItemBow, 5, p.MaxHP
	if mmGuardBurst(p, pet, 10, 100) || !mmGuardBurst(p, pet, 10, 500) {
		t.Fatal("use a safe volley only between bursts")
	}
	pet.HP = 120
	if mmGuardBurst(p, pet, 5, 539) {
		t.Fatal("withheld critical escort care")
	}
}

func TestMMFinalPracticeAid(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, 30007, 15, 5, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			w.EnableFixedResidentLevelingCampaign()
			w.EnableMMTrainingCampaign()
			a := e.aiActor
			a.mmCareOnly = true
			m.Level, m.LimitLevel, m.Alloc = 77, 79, [4]int{50, 50, 50, 50}
			e.pets.Battle = 0
			e.inv[data.SlotArm] = w.newItem(g.Items[24139])
			ft := &fight{b: battle.New(w.rnd), room: &battleRoom{members: []*entity{e}, practiceArea: g.Battle.AreaAt(e.floor, e.x, e.y)}, pet: 0}
			e.fight = ft
			defer func() { e.fight = nil }()
			ft.b.Add(&battle.Fighter{Slot: 0, Player: true, HP: 490, MaxHP: 600})
			ft.b.Add(&battle.Fighter{Slot: 5, Pet: true, HP: 700, MaxHP: 700})
			if w.mmFinalPracticeAid(e, ft) {
				t.Error("not supervised")
			}
			a.resident.practicePet = m
			if cmd := w.mmBlessingHeal(e, ft, ft.b.F[0], 2, w.mmFinalPracticeAid(e, ft)); cmd == nil || cmd.MP != 0 || cmd.Target != 20 {
				t.Error("no free team heal")
			}
			ft.b.Turn = 1
			if !w.mmFinalPracticeAid(e, ft) {
				t.Error("missing opening follow-up")
			}
			ft.b.Turn = 2
			if w.mmFinalPracticeAid(e, ft) {
				t.Error("repeated heal")
			}
			ft.b.Turn = 1
			m.Alloc[3] = 49
			if w.mmFinalPracticeAid(e, ft) {
				t.Error("not full")
			}
		})
	})
}

func TestMMGuardFocus(t *testing.T) {
	b := &battle.Battle{}
	b.F[15] = &battle.Fighter{Slot: 15, HP: 1110, Atk: 536}
	b.F[16] = &battle.Fighter{Slot: 16, HP: 384, Atk: 224}
	b.F[11] = &battle.Fighter{Slot: 11, HP: 10, Atk: 700}
	if mmGuardFocus(b, 15) != 16 {
		t.Error("switched away from wounded opponent")
	}
	b.F[16].HP = 0
	if mmGuardFocus(b, 15) != 15 {
		t.Error("retargeted fallen opponent")
	}
}
