package world

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestFieldRecoveryChoices(t *testing.T) {
	w, db, game := setup(t)
	c, cl := petOwner(t, w, db, "field-choice", 30, 100)
	id := int(c.ID)
	spirit := fieldAssistTestSpirit(game)
	if spirit == nil {
		t.Fatal("missing recovery magic")
	}
	cmd := []string{"自动恢复", "1", "80", "0", "25", "1", "1", "0", "0", "0", "回复药#小", "回复药#回气", game.Battle.Magics[spirit.MagicID].Name}
	raw, err := json.Marshal(map[string]any{"version": 2, "programs": []any{map[string]any{"id": "recover-choice", "steps": [][]string{append([]string{"policy.set"}, cmd...), {"flow.wait_time", "60000"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "choices.json")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	programs, err := activities.LoadScripts(path)
	if err != nil || len(programs) != 1 {
		t.Fatalf("load native script: %v", err)
	}
	var hp, mp, magic string
	fill := func(e *entity) {
		e.inv = &inventory{}
		e.inv[9] = w.newItem(game.Items[1500])
		e.inv[10] = w.newItem(game.Items[1234])
		e.inv[11] = w.newItem(game.Items[1510])
		e.inv[12] = w.newItem(game.Items[1511])
		for i := 9; i <= 12; i++ {
			e.inv[i].Name = "回复药"
		}
		e.inv[9].Memo = "大"
		e.inv[10].Memo = "小"
		e.inv[11].Memo = "回气"
		e.inv[12].Memo = "大回气"
		e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
		e.char.Level, e.char.Vital, e.char.HP, e.char.MP = 30, 50, 1, 0
	}
	w.Do(func() { e := w.players[id]; fill(e); cl.take(); w.sendInventory(e) })
	inv, ok := find[*proto.Inventory](cl.take())
	if !ok {
		t.Fatal("missing inventory")
	}
	for _, it := range inv.Items {
		switch it.Slot {
		case 10:
			hp = it.FieldHPKey
		case 11:
			mp = it.FieldMPKey
		case data.EquipSlot(spirit.Type):
			magic = it.FieldSpiritKey
		}
	}
	if hp == "" || mp == "" || magic == "" {
		t.Fatalf("no recovery keys: %q %q %q", hp, mp, magic)
	}
	w.ConfigureAssist(id, proto.AssistConfig{HealHP: 80, KeepMP: 25, FieldHPKey: hp, FieldMPKey: mp, FieldSpiritKey: magic})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		actor := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingOutskirts, 118, 663)
		if actor == nil {
			t.Error("no actor")
			return
		}
		fill(actor)
		run := &residentScriptRun{}
		cmd[10] = "回复药"
		if !w.residentScriptSetting(actor, run, cmd) || run.recovery != nil {
			t.Error("ambiguous item accepted")
		}
		w.startResidentScript(actor, programs[0])
		w.stepResidentScript(actor)
		for _, e := range []*entity{w.players[id], actor} {
			policy, _ := e.fieldRecoveryPolicy()
			if policy.hpKey != hp || policy.mpKey != mp || policy.spiritKey != magic {
				t.Errorf("wrong filters %+v", policy)
				continue
			}
			e.inv[10], e.inv[14] = nil, e.inv[10]
			if !w.tickFieldRecovery(e) || e.inv[14] != nil || e.inv[9] == nil || e.char.HP <= 1 {
				t.Error("wrong HP item after move")
			}
			if !w.tickFieldRecovery(e) || e.inv[11] != nil || e.inv[12] == nil || e.char.MP <= 0 {
				t.Error("wrong MP item")
			}
			e.char.MP = 0
			if w.tickFieldRecovery(e) || e.inv[9] == nil || e.inv[12] == nil {
				t.Error("used unselected item after depletion")
			}
			e.char.MP = 1000
			e.inv[data.EquipSlot(spirit.Type)] = nil
			if w.tickFieldRecovery(e) || e.inv[9] == nil {
				t.Error("missing spirit caused wrong fallback")
			}
			e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
			if !w.tickFieldRecovery(e) || e.char.MP >= 1000 || e.inv[9] == nil {
				t.Error("did not cast selected magic")
			}
		}
	})
}

func TestFieldRecoveryNamedSpiritSource(t *testing.T) {
	w, db, game := setup(t)
	c, _ := petOwner(t, w, db, "field-spirit", 30, 100)
	spirit := fieldAssistTestSpirit(game)
	if spirit == nil {
		t.Fatal("missing recovery magic")
	}
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.inv = &inventory{}
		e.inv[0], e.inv[1] = w.newItem(game.Items[2997]), w.newItem(spirit)
		e.inv[0].Magic = &[2]int{spirit.MagicID, 0}
		e.inv[1].Magic = &[2]int{spirit.MagicID, 5}
		name := game.Battle.Magics[spirit.MagicID].Name
		var ambiguous, selected fieldRecovery
		if w.bindRecoveryChoices(e, &ambiguous, []string{"*", "*", name}) {
			t.Error("ambiguous magic accepted")
		}
		if !w.bindRecoveryChoices(e, &selected, []string{"*", "*", "2997@" + name}) {
			t.Error("source ID rejected")
			return
		}
		if slot, cost, _ := w.healingSpiritChoice(e, 100, 100, false, false, false, selected.spiritKey); slot != 0 || cost != 0 {
			t.Errorf("wrong source %d cost %d", slot, cost)
		}
		e.inv[0].Magic[1] = 9
		if slot, _, _ := w.healingSpiritChoice(e, 100, 100, false, false, false, selected.spiritKey); slot != -1 {
			t.Error("used different cost after inlay changed")
		}
	})
}

func TestFieldRecoverySpiritFamilyDiscount(t *testing.T) {
	w, db, game := setup(t)
	c, _ := petOwner(t, w, db, "spirit-discount", 30, 100)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.inv = &inventory{}
		e.inv[0] = w.newItem(game.Items[2997])
		e.inv[0].Magic = &[2]int{10, 8}
		magic, mp := w.equipMagic(e, 0)
		key := w.fieldSpiritKey(e.inv[0], magic)
		if key == "" || mp != 8 {
			t.Error("missing original spirit")
			return
		}
		e.fm.Index, e.fm.Sprite = 1, 0
		if slot, cost, _ := w.healingSpiritChoice(e, 100, 5, false, false, false, key); slot != 0 || cost != 5 {
			t.Errorf("lost selected spirit after family discount: slot=%d cost=%d", slot, cost)
		}
		e.fm.Index = 0
		if slot, _, _ := w.healingSpiritChoice(e, 100, 5, false, false, false, key); slot != -1 {
			t.Error("cast without enough MP after leaving family")
		}
	})
}

func TestFieldRecoveryMedicineLimit(t *testing.T) {
	w, db, game := setup(t)
	c, _ := petOwner(t, w, db, "med-limit", 30, 100)
	id := int(c.ID)
	cfg := proto.AssistConfig{HealHP: 80, PetHP: 80, LimitMedicineHP: true, MedicineHP: 40, PetMedicineHP: 0, Spirits: true}
	w.ConfigureAssist(id, cfg)
	w.Do(func() {
		e := w.players[id]
		e.inv = &inventory{}
		e.inv[9] = w.newItem(game.Items[1500])
		spirit := fieldAssistTestSpirit(game)
		e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
		e.char.Vital, e.char.MP = 50, 0
		maxHP, _ := w.maxHPMP(e)
		e.char.HP = (maxHP*40 + 99) / 100
		a := e.assist.fieldRecovery
		if w.recoverWithAssist(e, a) || e.inv[9] == nil {
			t.Error("used medicine at or above limit without MP")
		}
		e.char.MP = 100
		if !w.recoverWithAssist(e, a) || e.inv[9] == nil {
			t.Error("limit blocked spirit")
		}
		e.char.MP = 0
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.HP = 1
		e.pets.Pets[0], e.pets.Battle = pet, 0
		e.char.HP = 1
		if !w.recoverWithAssist(e, a) || e.char.HP <= 1 || pet.HP != 1 {
			t.Error("expected medicine on owner only")
		}
		e.inv[9] = w.newItem(game.Items[1500])
		e.char.HP = maxHP
		a.petMedicineHP = 40
		if !w.recoverWithAssist(e, a) || pet.HP <= 1 {
			t.Error("expected medicine on pet")
		}
	})
}

func TestFieldRecoveryMixedMedicine(t *testing.T) {
	for _, effect := range []string{"全", "体100 气100"} {
		t.Run(effect, func(t *testing.T) {
			game := *testWorldGame(t)
			game.Items = maps.Clone(game.Items)
			mixed := *game.Items[1511]
			mixed.Argument = effect
			game.Items[mixed.ID] = &mixed
			w, db, _ := setupWithGame(t, &game)
			c, _ := petOwner(t, w, db, "mixed", 30, 100)
			w.Do(func() {
				e := w.players[int(c.ID)]
				e.inv = &inventory{}
				e.inv[9] = w.newItem(&mixed)
				e.inv[10] = w.newItem(game.Items[1510])
				e.char.HP, e.char.MP = 1, 0
				a := fieldRecovery{medicine: true, limitMedicineHP: true, mp: 50, mpKey: fieldMedicineKey(e.inv[9], &mixed, false)}
				if a.mpKey == "" || w.recoverWithAssist(e, a) {
					t.Error("selected mixed item bypassed zero HP limit")
				}
				a.mpKey = ""
				e.char.HP = 0
				if w.recoverWithAssist(e, a) || e.char.HP != 0 {
					t.Error("pure MP item revived fallen owner")
				}
				e.char.HP = 1
				if !w.recoverWithAssist(e, a) || e.char.MP == 0 || e.char.HP != 1 || e.inv[9] == nil {
					t.Error("expected pure MP fallback")
				}
				e.char.MP = 0
				a.medicineHP = 40
				a.mpKey = fieldMedicineKey(e.inv[9], &mixed, false)
				for _, hp := range []int{-1, 0, 1} {
					e.char.HP = hp
					if w.recoverWithAssist(e, a) {
						t.Errorf("mixed item bypass at HP %d", hp)
					}
				}
				e.char.HP = 1
				a.healHP = 80
				a.hpKey = fieldMedicineKey(e.inv[9], &mixed, true)
				if !w.recoverWithAssist(e, a) || (e.char.HP != -1 && e.char.HP <= 1) || e.char.MP == 0 {
					t.Error("allowed mixed item unavailable")
				}
			})
		})
	}
}
