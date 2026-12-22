package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSTWFieldOrder(t *testing.T) {
	w, db, game := setup(t)
	c, _ := petOwner(t, w, db, "stw-field", 30, 100)
	id := int(c.ID)
	w.ConfigureAssist(id, proto.AssistConfig{
		StwField: true, StwMP: 50, Medicine: true, Spirits: true,
		HealHP: 70, PetHP: 70, SeparateRideHP: true, RideHP: 60,
	})
	w.Do(func() {
		e := w.players[id]
		e.char.ProfessionBaseMP, e.char.MP, e.char.HP = 150, 49, 1
		battle, mount := w.petFromEnemy(game.Battle.Enemies[1481]), w.petFromEnemy(game.Battle.Enemies[1481])
		battle.HP, mount.HP = 1, 1
		e.pets.Battle, e.pets.Ride = 1, 0
		e.pets.Pets[1], e.pets.Pets[0] = battle, mount
		e.inv = &inventory{}
		e.inv[9], e.inv[10] = w.newItem(game.Items[1234]), w.newItem(game.Items[1500])
		e.inv[11], e.inv[12] = w.newItem(game.Items[1510]), w.newItem(game.Items[1511])
		for i := range 2 {
			e.inv[i] = w.newItem(game.Items[2997])
			e.inv[i].Magic = &[2]int{10 + i, 8 - i}
		}
		if !w.tickFieldRecovery(e) || e.char.MP <= 49 || e.inv[11] != nil || e.inv[12] == nil ||
			e.char.HP != 1 || battle.HP != 1 || mount.HP != 1 {
			t.Error("expected only the first MP item before any HP action")
			return
		}
		e.char.MP = 50 // exactly the absolute threshold, still below 50 percent
		if !w.tickFieldRecovery(e) || e.char.MP != 50 || e.inv[9] != nil || e.inv[10] == nil ||
			e.char.HP <= 1 || battle.HP != 1 || mount.HP != 1 {
			t.Error("expected the owner's first HP item before either pet or spirit")
			return
		}
		e.char.HP = -1
		if !w.tickFieldRecovery(e) || e.inv[10] != nil || e.char.MP != 50 || battle.HP <= 1 || mount.HP != 1 {
			t.Error("battle pet did not take priority over mount in lower slot")
			return
		}
		battle.HP = w.petMaxHP(battle)
		if !w.tickFieldRecovery(e) || mount.HP <= 1 || e.char.MP != 42 {
			t.Error("mount did not use the first legal equipped spirit after HP items ran out")
		}
	})
}

func TestSTWFieldLimits(t *testing.T) {
	w, db, game := setup(t)
	c, _ := petOwner(t, w, db, "stw-limit", 30, 100)
	id := int(c.ID)
	msg, err := proto.DecodeClient([]byte(`{"t":"AssistConfig","stwField":true,"stwMP":111,"limitMedicineHP":true,"medicineHP":50,"healHP":70,"pauseEncounterHP":60,"resumeEncounterHP":80}`))
	if err != nil {
		t.Fatal(err)
	}
	w.ConfigureAssist(id, *msg.(*proto.AssistConfig))
	w.Do(func() {
		e := w.players[id]
		a := e.assist.fieldRecovery
		if !a.stwField || a.stwMP != 100 || !a.needsHP(70, 100, 70) || a.needsHP(141, 200, 70) ||
			a.needsHP(0, 100, 70) || a.needsHP(-1, 100, 70) || a.needsHP(100, 100, 100) {
			t.Error("expected exact inclusive HP threshold, excluding full or fallen targets")
		}
		e.inv = &inventory{}
		e.inv[9] = w.newItem(game.Items[1500])
		maxHP, _ := w.maxHPMP(e)
		e.char.HP, e.char.MP = (maxHP+1)/2, 100
		if w.tickFieldRecovery(e) || !e.assist.encounterRecovery.paused || e.inv[9] == nil {
			t.Error("encounter hold must not authorize medicine at or above the strict medicine limit")
		}
		e.char.HP = 1
		a.hpKey = "missing"
		if w.recoverWithAssist(e, a) || e.inv[9] == nil {
			t.Error("unavailable selected item fell back to a different potion")
		}
		if !w.tickFieldRecovery(e) || e.inv[9] != nil {
			t.Error("allowed medicine did not recover owner below the limit")
		}
	})
	w.ConfigureAssist(id, proto.AssistConfig{StwMP: 100, Medicine: true, KeepMP: 25})
	w.Do(func() {
		e := w.players[id]
		e.inv[9] = w.newItem(game.Items[1510])
		e.char.MP = 50
		if e.assist.needsHP(70, 100, 70) || w.tickFieldRecovery(e) || e.inv[9] == nil {
			t.Error("legacy policy inherited STW equality or absolute MP")
		}
	})
}

func TestSTWFieldRetry(t *testing.T) {
	w, db, game := setup(t)
	c, _ := petOwner(t, w, db, "stw-retry", 30, 100)
	id := int(c.ID)
	w.ConfigureAssist(id, proto.AssistConfig{StwField: true, HealHP: 70, Medicine: true, Spirits: true})
	w.Do(func() {
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		e := w.players[id]
		e.inv = &inventory{}
		e.inv[0] = w.newItem(game.Items[2997])
		e.inv[0].Magic = &[2]int{10, 8}
		e.inv[9] = w.newItem(game.Items[1234])
		e.inv[9].Pile = 5
		e.char.HP, e.char.MP = 1, 50
		if !w.tickFieldRecovery(e) || e.inv[9].count() != 4 {
			t.Error("first dose missing")
			return
		}
		now = now.Add(1999 * time.Millisecond)
		e.char.HP = 1
		if w.tickFieldRecovery(e) || e.inv[9].count() != 4 || e.char.MP != 50 {
			t.Error("duplicate dose or fallback cast within two seconds")
		}
		now = now.Add(time.Millisecond)
		if !w.tickFieldRecovery(e) || e.inv[9].count() != 3 {
			t.Error("retry at two seconds refused")
		}
		e.char.HP = 2
		if !w.tickFieldRecovery(e) || e.inv[9].count() != 2 {
			t.Error("changed HP must allow immediate treatment")
		}
		e.char.HP = 2
		e.inv[10], e.inv[9] = e.inv[9], nil
		if w.tickFieldRecovery(e) || e.inv[10].count() != 2 {
			t.Error("moving the medicine bypassed the target delay")
		}
		e.inv[10] = nil
		if w.tickFieldRecovery(e) || e.char.MP != 50 {
			t.Error("switching to a spirit bypassed the target delay")
		}
		pet := w.petFromEnemy(game.Battle.Enemies[1481])
		pet.HP = 2
		e.assist.petHP = 70
		e.pets.Pets[0], e.pets.Battle = pet, 0
		if !w.tickFieldRecovery(e) || pet.HP <= 2 || e.char.HP != 2 || e.char.MP != 42 {
			t.Error("owner's delay leaked to the pet")
		}
		pet.HP = 2
		if w.tickFieldRecovery(e) || e.char.MP != 42 {
			t.Error("duplicate pet cast")
		}
		other := *pet
		e.pets.Pets[0] = &other
		if !w.tickFieldRecovery(e) || other.HP <= 2 || pet.HP != 2 || e.char.MP != 34 {
			t.Error("replacement pet inherited a delay from the same slot")
		}
	})
}
