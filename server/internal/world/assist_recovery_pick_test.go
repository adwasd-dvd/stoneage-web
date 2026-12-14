package world

import (
	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"testing"
)

func TestFieldRecoveryChoices(t *testing.T) {
	w, db, game := setup(t)
	c, cl := petOwner(t, w, db, "field-choice", 30, 100)
	id := int(c.ID)
	spirit := fieldAssistTestSpirit(game)
	if spirit == nil {
		t.Fatal("missing recovery magic")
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
		cmd := []string{"自动恢复", "1", "80", "0", "25", "1", "1", "0", "0", "0", "回复药", "回复药#回气", game.Battle.Magics[spirit.MagicID].Name}
		if !w.residentScriptSetting(actor, run, cmd) || run.recovery != nil {
			t.Error("ambiguous item accepted")
		}
		cmd[10] = "回复药#小"
		program := &activities.Script{ID: "recover-choice", Code: [][]string{append([]string{"set"}, cmd...), {"delay", "60000"}}}
		w.startResidentScript(actor, program)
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
