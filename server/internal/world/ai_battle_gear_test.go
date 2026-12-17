package world

import (
	"encoding/json"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"testing"
	"time"
)

func TestResidentBattleGear(t *testing.T) {
	w, db, g := setup(t)
	const bag = data.EquipSlots
	def := g.Items[2111]
	slot := data.EquipSlot(def.Type)
	var key string
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		key = p.key
		e.char.Level, e.char.Trans = 95, 0
		e.pets = parsePets("")
		e.inv = &inventory{}
		spare := w.newItem(def)
		e.inv[bag] = spare
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), HP: 9999, MaxHP: 9999, Atk: 5, Def: 20, Tactics: "gu:1", Level: 50}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		player := ft.b.F[ft.slot]
		player.HP, player.MaxHP = 1000, 1000
		choose := func(label string, want bool) bool {
			ft.cmd = nil
			w.aiBattleCommands(e)
			if ft.cmd == nil || (ft.cmd.Kind == battle.UseItem && ft.cmd.EquipVacancy == 1<<slot && ft.cmd.ItemSlot == bag) != want {
				t.Errorf("%s cmd=%+v broken=%d mods=%v goal=%s", label, ft.cmd, ft.brokenGear, spare.Mods, p.resident.intent.Goal)
				return false
			}
			return true
		}
		breakShoes := func() {
			e.inv[slot] = w.newItem(def)
			e.inv[slot].Dur = 1
			w.wearItem(e, ft, e.inv[:], slot, 20, false, false)
			if e.inv[slot] != nil {
				t.Error("wear did not break")
			}
		}
		// A suit piece can clear cached bonuses from an earlier set.
		e.inv[bag] = w.newItem(g.Items[2123])
		e.equipmentSuit.maxHP = 500
		next := w.residentGearPreview(e, player, bag, data.SlotBody)
		if next.MaxHP != w.stats(e).MaxHP-500+e.inv[bag].Mods[data.ModHP] || e.equipmentSuit.maxHP != 500 || e.inv[data.SlotBody] != nil {
			t.Errorf("suit preview hp=%d before=%d attach=%s", next.MaxHP, w.stats(e).MaxHP, g.Items[2123].AttachFunc)
		}
		e.equipmentSuit = equipmentSuit{}
		e.inv[bag] = spare
		choose("always empty", false)
		breakShoes()
		ft.room.pvp = true
		choose("pvp", false)
		ft.room.pvp = false
		ft.room.onEnd = func(string, []*entity) {}
		choose("event", false)
		ft.room.onEnd = nil
		e.char.Level = 1
		choose("under level", false)
		e.char.Level = 95
		ft.rescuePending = true
		ft.cmd = nil
		w.aiBattleCommands(e)
		if ft.cmd != nil {
			t.Error("acted during rescue")
		}
		ft.rescuePending = false
		p.resident.intent.Goal = "quest"
		choose("quest", false)
		p.resident.intent.Goal = ""
		foe.Atk = 9999
		choose("lethal", false)
		foe.Atk = 5
		player.HP = 200
		choose("unsafe", false)
		player.HP = 1000
		foe.HP = 1
		choose("finish", false)
		foe.HP = 9999
		weak := *spare
		weak.Mods[data.ModDef] = -1
		e.inv[bag] = &weak
		choose("loses defense", false)
		e.inv[bag] = spare
		if !choose("safe", true) {
			return
		}
		c := *ft.cmd
		e.inv[bag] = w.newItem(g.Items[2109])
		if ft.b.OnEquip(player, c) {
			t.Error("changed item used")
		}
		e.inv[bag] = spare
		e.inv[slot] = w.newItem(def)
		if ft.b.OnEquip(player, c) {
			t.Error("occupied slot replaced")
		}
		e.inv[slot] = nil
		choose("no retry", false)
		breakShoes()
		if !choose("second break", true) {
			return
		}
		w.resolveTurn(ft.room)
		if e.inv[slot] != spare || e.inv[bag] != nil {
			t.Error("not equipped")
			return
		}
		choose("already equipped", false)
		w.endBattle(ft.room, 0)
	})
	if t.Failed() {
		return
	}
	if !w.Flush(5 * time.Second) {
		t.Fatal("save")
	}
	raw, err := db.GetKV(t.Context(), key)
	var state aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &state) != nil {
		t.Fatal("reload", err)
	}
	inv := parseInventory(state.Character.Items)
	if inv[slot] == nil || inv[slot].ID != 2111 || inv[bag] != nil {
		t.Fatal("wrong saved loadout")
	}
}
