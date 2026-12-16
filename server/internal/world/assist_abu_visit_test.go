package world

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func walkAbu(t *testing.T, w *World, e *entity, id string) bool {
	t.Helper()
	if isResident(e) {
		w.stepAIResident(e)
	} else {
		if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: id}); task == nil {
			t.Error(id, res)
			return false
		}
	}
	task := e.assistTask
	if task == nil || task.start.ID != id {
		t.Errorf("wanted %s at %d (%d,%d) MP %d, window=%v", id, e.floor, e.x, e.y, e.char.MP, e.window)
		return false
	}
	now := w.now()
	w.now = func() time.Time { return now }
	for i := 0; i < 3000 && task.state == "running"; i++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		w.advanceAssistTask(e, task)
		if isResident(e) {
			w.stepResidentSharedAssist(e)
		}
	}
	if task.state != "done" {
		t.Error(id, task.result().Detail)
		return false
	}
	return true
}

func TestAbuVisitResident(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires catalog")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: fishingVillage, x: 91, y: 90})
		w.aiActors.nextTick = w.now().Add(time.Hour)
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(1695, 1))
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold, e.char.Vital = 32, 4000, 50
		offer := w.residentSupplyAt(e, fishingCircuit.gearShopFloor, false)
		if offer.shop == nil {
			t.Error("spirit vendor")
			return
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		if !w.startResidentSupplyScript(e) {
			t.Error("spirit")
			return
		}
		runResidentSupply(t, w, e)
		w.placeOnFloor(e, 10006, 25, 50, 0)
		e.char.Level = 90
		e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
		e.char.HP, _ = w.maxHPMP(e)
		e.char.MP, e.char.Gold = 0, 5000
		if !walkAbu(t, w, e, abuFromSixth) {
			t.Log(w.abuAvailable(e), w.needsAbuWater(e, 500), sotBattle.ready(w, e), e.aiActor.resident.lastScript, w.residentTripCommitment(e))
			return
		}
		w.stepAIResident(e)
		if e.fight == nil || !sotGuardian(e.fight.room.npc) {
			t.Error("guard", e.floor, e.x, e.y, e.aiActor.resident.abuVisit)
			return
		}
		resolveSOTFight(w, e, true)
		if !sotVictoryLanding(e) {
			t.Error("victory")
			return
		}
		if !walkAbu(t, w, e, abuToShop) {
			return
		}
		gold := e.char.Gold
		w.stepAIResident(e)
		if w.countItem(e, abuWater) != 1 || e.char.Gold != gold-100 {
			t.Error("water", e.char.Gold, gold, e.char.MP, e.aiActor.resident.abuVisit)
			return
		}
		if !walkAbu(t, w, e, abuToMarina) || e.floor != 2000 || e.char.Gold != gold-100 {
			t.Error("return")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func TestAbuVisitPlayer(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires catalog")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "spring", 2000, 65, 58)
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	reload := func() {
		t.Helper()
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("journey failed")
		}
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	w.Do(func() {
		e := w.players[id]
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(1695, 2))
		w.Rules.EncounterRate = 0
		e.char.Level, e.char.Gold = 90, 5000
		e.char.Str, e.char.Tgh, e.char.Dex, e.char.Vital = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.addItem(e.inv, w.newItem(g.Items[2414]))
		w.itemsChanged(e)
		if !walkAbu(t, w, e, abuFromMarina) || e.fight != nil || e.char.Gold != 5000 {
			t.Error("approach")
		}
	})
	reload()
	w.Do(func() {
		e := w.players[id]
		if e.floor != 10007 || e.x != 29 || e.y != 40 || e.fight != nil {
			t.Error("before guard")
			return
		}
		for _, skip := range []string{abuToShop, abuToMarina} {
			if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: skip, StartAnyway: true}); task != nil {
				t.Error("bypass", skip)
				return
			}
		}
		guard := sotBattle.guard(w, e, sotBattle.point)
		if !sotGuardian(guard) {
			t.Error("guard")
			return
		}
		w.face(e, guard)
		w.npcEnemyTalk(e, guard)
		if e.window == nil || e.window.seq != seqNpcEnemyStart {
			t.Error("prompt")
			return
		}
		w.npcWindowReply(e.id, guard.id, e.window.seq, BtnYes, "")
		if e.fight == nil {
			t.Error("fight")
			return
		}
		resolveSOTFight(w, e, false)
		if !sotVictoryLanding(e) {
			t.Error("victory")
		}
	})
	reload()
	n := findNPC(t, w, "ItemShop", "ss_10007_38_24")
	gold := 0
	w.Do(func() {
		e := w.players[id]
		if !sotVictoryLanding(e) || !walkAbu(t, w, e, abuToShop) || e.x != 37 || e.y != 24 || w.hasItem(e, abuWater) || e.window != nil {
			t.Error("counter")
			return
		}
		gold = e.char.Gold
		w.face(e, n)
	})
	cl.take()
	w.Chat(id, "near", "给我力量吧神圣之水啊发出耀眼的光芒吧", 0, 3)
	menu, ok := find[*proto.ShopWindow](cl.take())
	if !ok || menu.Mode != "buy" || len(menu.Items) != 1 || menu.Items[0].Price != 100 {
		t.Fatal("menu")
	}
	w.NpcWindowReply(id, n.id, menu.Seq, 0, "1|1")
	reload()
	w.Do(func() {
		e := w.players[id]
		if !walkAbu(t, w, e, abuToMarina) || e.floor != 2000 || e.x != 65 || e.y != 58 || w.countItem(e, abuWater) != 1 || w.countItem(e, 2414) != 1 || e.char.Gold != gold-100 {
			t.Error("return or purchase")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
