package world

import (
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"testing"
	"time"
)

// Replay the real exchanges and capture. Walking between NPCs is separate.
func TestRanchBlueCaptureAndPay(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "ranch-blue", 201, 11, 23)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	owner := npcAt(t, w, 201, 19, 24, "牧场主人")
	manager := npcAt(t, w, 20901, 14, 8, "洞窟管理者")
	issuer := npcAt(t, w, 201, 19, 15, "证明发行(蓝)")
	var mercy *data.Skill
	for _, skill := range w.game.Battle.Skills {
		if skill.Func == "PETSKILL_ShowMercy" && skill.Field != 2 && (mercy == nil || skill.ID < mercy.ID) {
			mercy = skill
		}
	}
	if mercy == nil {
		t.Fatal("missing mercy")
	}
	helper := givePet(t, w, id, petEnemy(t, w.game, 1), 100)
	sameName := givePet(t, w, id, petEnemy(t, w.game, 292), 25)
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Charm = 120, 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 250
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets.Battle = helper
		pet := w.petAt(e, helper)
		pet.Skills[0], pet.VariableAI = mercy.ID, 10000
	})
	talkThrough(w, cl, id, owner)
	talkThrough(w, cl, id, manager)
	talkThrough(w, cl, id, issuer)
	w.Do(func() {
		e := w.players[id]
		if !w.hasItem(e, 2593) || !w.hasItem(e, 2596) || w.hasItem(e, 2589) || w.petAt(e, sameName) == nil {
			t.Errorf("letter, wristband or wrong template %+v", residentScriptItemCounts(e))
			return
		}
		w.placeOnFloor(e, 20903, 27, 20, 0)
		a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if a == nil || a.Index != 401 {
			t.Error("missing area 401")
			return
		}
		clock, now := w.now, w.now()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		caught := func() bool {
			for _, p := range e.pets.Pets {
				if p != nil && p.TempNo == 558 {
					return true
				}
			}
			return false
		}
		attempts := 0
		for i := 0; i < 300; i++ {
			now = now.Add(15 * time.Second)
			if e.fight == nil {
				if caught() {
					t.Logf("caught 558 after %d attempts, %d turns", attempts, i)
					return
				}
				w.startWildBattle(e, a, wildEncounterWalking)
			}
			ft := e.fight
			if ft == nil {
				continue
			}
			ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
			ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
			if !caught() {
				for _, f := range ft.b.F {
					if !f.Alive() || !f.Enemy() || f.Seed == nil || f.Seed.TempNo != 558 {
						continue
					}
					if f.HP > 1 {
						ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
						ft.petCmd = &battle.Command{Kind: battle.Attack, Target: f.Slot, Skill: mercy}
					} else {
						ft.cmd = &battle.Command{Kind: battle.Capture, Target: f.Slot}
						attempts++
					}
					break
				}
			}
			w.resolveTurn(ft.room)
		}
		t.Errorf("no capture after %d attempts", attempts)
	})
	if t.Failed() {
		return
	}
	var gold int
	talkThrough(w, cl, id, issuer)
	w.Do(func() {
		e := w.players[id]
		gold = e.char.Gold
		if w.countItem(e, 2589) != 1 || w.petAt(e, sameName) == nil || w.petAt(e, helper) == nil || e.pets.freeCount() != PetSlots-2 {
			t.Errorf("exchange inv %v free %d", residentScriptItemCounts(e), e.pets.freeCount())
		}
		e.char.Gold = maxGold(e.char.Trans) - 450
	})
	talkThrough(w, cl, id, owner)
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 2589) != 1 || e.char.Gold != maxGold(e.char.Trans)-450 {
			t.Error("full wallet consumed certificate")
		}
		e.char.Gold = gold
	})
	talkThrough(w, cl, id, owner)
	w.Do(func() {
		e := w.players[id]
		if w.countItem(e, 2589) != 0 || e.char.Gold != gold+450 || !w.hasItem(e, 2596) || !w.hasItem(e, 2593) {
			t.Errorf("pay %+v delta %d", residentScriptItemCounts(e), e.char.Gold-gold)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
