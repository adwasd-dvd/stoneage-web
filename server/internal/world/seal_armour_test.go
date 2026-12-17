package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestSealArmourPlayer(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "armour", 30619, 14, 20)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	gold := 0
	w.Do(func() { e := w.players[id]; e.char.Level = 100; gold = e.char.Gold })
	hint := func(idKey, want string) {
		s := gapEntry(t, w, cl, id, idKey)
		if !s.Native || !strings.Contains(s.Purpose, want) {
			t.Fatalf("%s: %s", idKey, s.Purpose)
		}
	}
	hint(sealDescent, "1层地原石")
	walk := classicWalkReplay(t, w, id, gold)
	walk(sealDescent, 30611, 25, 22)
	for i, key := range sealClimbs {
		giveItem(w, id, 19633+i)
		hint(key, []string{"2层水原石", "3层火原石", "4层风原石"}[i])
		at := [][2]int{{25, 25}, {24, 23}, {28, 25}}[i]
		walk(key, 30612+i, at[0], at[1])
	}
	giveItem(w, id, 19636)
	hint(sealReturn, "换四色原石")
	walk(sealReturn, 30619, 34, 20)
	giveItem(w, id, sealStone)
	hint(sealReturn, "1层地之宝石")
	giveItem(w, id, sealArmour)
	hint(sealReturn, "剧情进度不符，先别挑战")
	w.Do(func() { e := w.players[id]; w.ItemMoveLocked(e, sealArmourSlot(e)) })
	hint(sealReturn, "剧情进度不符，先别挑战")
	w.Do(func() {
		e := w.players[id]
		for _, k := range []int{4, 69, 70} {
			e.setEventDone(k)
		}
		e.setEventNow(71)
	})
	hint(sealReturn, "已穿灵力护铠")
}

func TestSealArmourResident(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.rnd = rand.New(rand.NewPCG(1471, 71))
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 30619, 14, 20)
		e.pets = parsePets("")
		for range 26 {
			w.addItem(e.inv, w.newItem(w.game.Items[2187]))
		}
		e.char.Level = 100
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 1400, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, k := range []int{4, 69, 70} {
			e.setEventDone(k)
		}
		e.setEventNow(71)
		w.Rules.EncounterRate = 1
		battles := 0
		rest := 0
		stone := false
		for i := 0; i < 15000; i++ {
			now = now.Add(11 * time.Second)
			e.stepTokens = StepBurst
			if e.floor == 30691 {
				break
			}
			if slot := sealArmourSlot(e); slot >= 0 && slot < data.EquipSlots && e.fight == nil {
				t.Error("routine equipment scoring could replace armour before combat")
				return
			}
			if w.hasItem(e, sealStone) {
				stone = true
			}
			if e.fight != nil {
				battles++
				for n := 0; n < 100 && e.fight != nil; n++ {
					room := e.fight.room
					w.aiBattleCommands(e)
					w.resolveTurn(room)
				}
				if e.fight != nil {
					t.Error("unresolved battle")
					return
				}
				continue
			}
			if w.belowEncounterHP(e, 65) {
				if w.sealHuntReady(e) {
					t.Error("unsafe hunt while injured")
					return
				}
				if !w.prepareAIResident(e) {
					t.Errorf("field recovery unavailable after %d battles, %d rests", battles, rest)
					return
				}
				rest++
				continue
			}
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
				if task.state == "paused" {
					t.Errorf("paused %d %d,%d %+v", e.floor, e.x, e.y, task.result())
					return
				}
				w.stepResidentSharedAssist(e)
				continue
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Quest != sealHuntQuest || !w.stepResidentSelectedSkill(e) {
				_, missing := w.sealMissing(e)
				t.Logf("busy=%v window=%v returning=%v wait=%v encounterBlocked=%v goal=%s rest=%d", e.busy(), e.window != nil, p.resident.returning, p.resident.nextPetQuest.Sub(now), w.encounterBlocked(e), p.goal, rest)
				t.Errorf("step %d stop %d %d,%d ready=%v goal=%s/%s armour=%d missing=%s fights=%d stone=%v free=%d marina=%v boss=%v", i, e.floor, e.x, e.y, w.sealHuntReady(e), bid.Goal, bid.Quest, sealArmourSlot(e), missing, battles, stone, w.freeBagSlots(e), w.shinzoContactAt(30619, sealMarina) != nil, w.shinzoContactAt(30619, sealKing) != nil)
				return
			}
		}
		t.Logf("rests=%d battles=%d stone=%v floor=%d armour=%d flags=%v/%v", rest, battles, stone, e.floor, sealArmourSlot(e), e.eventDone(71), e.eventNow(72))
		if !stone || e.floor != 30691 || !e.eventDone(123) {
			t.Error("missing natural quest handoff")
		} else if id, k := w.sealGuide(e); id != "" || k.Phase != "island" || !strings.Contains(k.Next, "85,66") {
			t.Error("missing island arrival advice", id, k)
		}
	})
}

func TestSealArmourFullBag(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 30619, 18, 17)
		e.pets = parsePets("")
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, k := range []int{4, 69, 70} {
			e.setEventDone(k)
		}
		e.setEventNow(71)
		for i := 19633; i < 19636; i++ {
			w.addItem(e.inv, w.newItem(w.game.Items[i]))
		}
		for i := 0; i < len(e.inv) && w.freeBagSlots(e) > 0; i++ {
			w.addItem(e.inv, w.newItem(w.game.Items[2187]))
		}
		if w.freeBagSlots(e) != 0 || w.sealHuntReady(e) {
			t.Error("full bag must stop collection")
			return
		}
		e.inv[len(e.inv)-1] = w.newItem(w.game.Items[19636])
		if !w.sealHuntReady(e) || !w.advanceSealHunt(e) || !w.hasItem(e, sealStone) {
			t.Errorf("last drop filled bag, exchange should still work at %d,%d", e.x, e.y)
		}
	})
}
