package world

import (
	"math/rand/v2"
	"os"
	"strings"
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
	if id == abuToShop {
		checkAbuKnowledge(t, w, e)
		if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || !strings.Contains(k.Next, abuPassword) || !strings.Contains(k.Next, "100 石币") {
			t.Error("missing help", k)
		}
	}
	now := w.now()
	w.now = func() time.Time { return now }
	for i := 0; i < 3000 && task.state == "running"; i++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		w.advanceAssistTask(e, task)
		if e.fight != nil {
			if e.fight.room.npc != nil {
				t.Error("unexpected NPC challenge")
				return false
			}
			rexBattle(w, e)
		}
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

func checkAbuRetreat(t *testing.T, w *World, e *entity) {
	t.Helper()
	now := w.now()
	w.now = func() time.Time { return now }
	for i := 0; i < 60 && e.floor == 10007; i++ {
		now = now.Add(time.Second)
		e.stepTokens = 2
		w.stepAIResident(e)
		if e.fight != nil || e.assistTask != nil {
			t.Error("unexpected retry or trip")
			return
		}
	}
	if e.floor != 10006 || e.x != 14 || e.y != 91 || e.aiActor.resident.abuVisit != "" || !e.aiActor.resident.returning || w.hasItem(e, abuWater) {
		t.Error("retreat", e.floor, e.x, e.y, e.aiActor.resident.abuVisit, e.aiActor.resident.returning)
	}
}
func TestAbuVisitResident(t *testing.T) {
	for _, mode := range []string{"flower", "win", "reload", "loss", "unready", "hurt", "petHurt", "interrupted"} {
		t.Run(mode, func(t *testing.T) { testAbuVisitResident(t, mode) })
	}
}
func testAbuVisitResident(t *testing.T, mode string) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires catalog")
	}
	w, db, g := setup(t)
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
		_, mp := w.maxHPMP(e)
		index := w.addItem(e.inv, w.newItem(g.Items[2585]))
		if index < 0 || w.stepAbuVisit(e, mp) {
			t.Error("hijacked island tour")
			return
		}
		e.inv[index] = nil
		slot := e.pets.Battle
		e.pets.Battle = -1
		if w.stepAbuVisit(e, mp) {
			t.Error("no battle pet")
			return
		}
		e.pets.Battle = slot
		if mode == "flower" {
			e.char.Level, e.char.Hometown, e.char.Elder, e.char.SavePoints = 70, 1, -1, 3
			e.char.HP, _ = w.maxHPMP(e)
			for _, n := range []int{5, 9, 13, 38} {
				e.setEventDone(n)
			}
			e.setEventNow(2)
			for _, n := range []int{2414, 2448, 2474} {
				w.addItem(e.inv, w.newItem(g.Items[n]))
			}
			w.placeOnFloor(e, 1000, 56, 124, 0)
			if !w.startResidentActivityScript(e, &residentShellFlowerScript, shellFlowerPlan) {
				t.Error("exchange", w.shellFlowerBlock(e))
				return
			}
			now := w.now()
			w.now = func() time.Time { return now }
			r := e.aiActor.resident
			for i := 0; i < 100 && r.script != nil; i++ {
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepResidentScript(e)
			}
			if r.abuVisit != abuFromMarina {
				t.Error("offer", e.eventDone(2), w.hasItem(e, 2415), w.elderPos(e), w.residentSupplyWalkReady(e), w.needsAbuWater(e, mp), sotBattle.ready(w, e), r.lastScript)
				return
			}
			_, maxMP := w.maxHPMP(e)
			e.char.MP = maxMP
			if w.stepNorthAbu(e, maxMP) || e.floor != 1000 {
				t.Error("full MP detour")
				return
			}
			e.char.MP = 0
			for i, h := range g.Elders {
				if h.Floor == 7407 {
					e.char.Elder = i
					break
				}
			}
			ticket := w.addItem(e.inv, w.newItem(g.Items[13062]))
			if ticket < 0 || w.elderPos(e).Floor != 7407 || w.stepNorthAbu(e, maxMP) || !w.hasItem(e, 13062) || e.floor != 1000 {
				t.Error("paid detour")
				return
			}
			e.char.Elder = -1
			e.inv[ticket] = nil
			for i := 0; i < 100 && !(e.floor == 2000 && e.x == 65 && e.y == 58); i++ {
				now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepAIResident(e)
				if r.abuVisit == "" {
					break
				}
			}
			if !walkAbu(t, w, e, abuFromMarina) || e.floor != 10007 || !w.hasItem(e, 2415) || e.char.Gold != 5000 {
				t.Error("flower approach", e.floor, e.x, e.y, r.abuVisit)
				return
			}
			return
		}
		if mode == "win" {
			w.placeOnFloor(e, 10006, 25, 48, 0)
			for i := 0; i < 10 && !residentAbuSixthHunt.reached(e.x, e.y); i++ {
				e.stepTokens = 2
				w.stepAIResident(e)
			}
		}
		if !walkAbu(t, w, e, abuFromSixth) || e.floor != 10007 || e.x != 29 || e.y != 40 {
			t.Error("approach")
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("approach failed")
	}
	current := w
	e := w.aiActors.profiles[aiCompanionProfiles].entity
	reload := func() {
		t.Helper()
		if mode != "reload" {
			return
		}
		if !current.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		next := New(g, db, w.log, 1)
		t.Cleanup(func() { next.Flush(8 * time.Second); close(next.saves) })
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		next.EnableAIResidentExpeditions()
		p := next.aiActors.profiles[aiCompanionProfiles]
		e = next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if _, err := next.LoadAIResidentScripts(path); err != nil {
			t.Fatal(err)
		}
		next.Rules.EncounterRate = 0
		next.rnd = rand.New(rand.NewPCG(1695, 1))
		current = next
	}
	// setup's world is serialized by Do. Restored worlds have no ticker.
	w.Do(func() {
		if mode == "unready" {
			e.pets.Battle = -1
			checkAbuRetreat(t, w, e)
			return
		}
		if mode == "reload" {
			return
		}
		w.stepAIResident(e)
		if e.fight == nil || !sotGuardian(e.fight.room.npc) {
			t.Error("guard")
			return
		}
		if mode == "loss" {
			e.fight.b.F[e.fight.slot].HP = 0
			w.endBattle(e.fight.room, 1)
			if sotVictoryLanding(e) || w.hasItem(e, abuWater) {
				t.Error("advanced after loss")
				return
			}
			checkAbuRetreat(t, w, e)
			return
		}
		resolveSOTFight(w, e, true)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("guard failure")
	}
	if mode == "loss" || mode == "unready" {
		return
	}
	if mode == "reload" {
		reload()
		current.stepAIResident(e)
		if e.fight == nil || !sotGuardian(e.fight.room.npc) {
			t.Fatal("no guard after reload", e.floor, e.x, e.y, e.aiActor.resident.abuVisit, e.char.MP)
		}
		resolveSOTFight(current, e, true)
		reload()
	}
	if mode == "hurt" || mode == "petHurt" || mode == "interrupted" {
		w.Do(func() {
			if !sotVictoryLanding(e) {
				t.Error("victory")
				return
			}
			if mode == "interrupted" {
				w.stepAIResident(e)
				if e.assistTask == nil {
					t.Error("missing counter walk")
					return
				}
			}
			if mode == "petHurt" {
				w.petAt(e, e.pets.Battle).HP = 1
			} else {
				e.char.HP = 1
			}
			e.char.MP = 0
			gold := e.char.Gold
			now := w.now()
			w.now = func() time.Time { return now }
			for i := 0; i < 100 && e.floor == 10007; i++ {
				now = now.Add(time.Second)
				e.stepTokens = 2
				if e.assistTask != nil {
					w.advanceAssistTask(e, e.assistTask)
				}
				w.stepAIResident(e)
			}
			if e.floor != 100 || e.x != 191 || e.y != 425 || e.assistTask != nil || e.aiActor.resident.abuVisit != "" || e.char.Gold != gold || w.hasItem(e, abuWater) {
				t.Error("lost emergency exit", e.floor, e.x, e.y, e.aiActor.resident.abuVisit)
			}
		})
		if w.Panics() != 0 {
			t.Error("panic")
		}
		return
	}
	var gold int
	w.Do(func() {
		if !sotVictoryLanding(e) || !walkAbu(t, current, e, abuToShop) {
			t.Error("victory", e.floor, e.x, e.y)
			return
		}
		gold = e.char.Gold
		current.stepAIResident(e)
		if current.countItem(e, abuWater) != 1 || e.char.Gold != gold-100 {
			t.Error("water", e.char.Gold, gold, e.char.MP)
		}
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("counter failure")
	}
	reload()
	w.Do(func() {
		if current.countItem(e, abuWater) != 1 || e.char.Gold != gold-100 || e.aiActor.resident.abuVisit != abuPurchased {
			t.Error("counter save", current.countItem(e, abuWater), e.char.Gold, e.aiActor.resident.abuVisit)
			return
		}
		mpBefore := e.char.MP
		if !walkAbu(t, current, e, abuToMarina) || e.floor != 2000 || e.char.Gold != gold-100 || e.aiActor.resident.abuVisit != "" {
			t.Error("return", e.floor, e.x, e.y, e.aiActor.resident.abuVisit, e.char.Gold, gold)
		}
		if current.countItem(e, abuWater) != 0 || e.char.MP <= mpBefore {
			t.Error("did not use the water on the way back", mpBefore, e.char.MP)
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
	finishAbuPlayer(t, w, cl, id, reload, 2414)
}

func finishAbuPlayer(t *testing.T, w *World, cl *fakeClient, id int, reload func(), keep int) {
	t.Helper()
	reload()
	w.Do(func() {
		e := w.players[id]
		if e.floor != 10007 || e.x != 29 || e.y != 40 || e.fight != nil {
			t.Error("before guard")
			return
		}
		for _, skip := range []string{abuToShop, abuToMarina} {
			entry := w.playerTrainingEntry(e, w.importedAssistRoutes[skip])
			if entry.Reason == "" || entry.StartAnyway {
				t.Error("wrong departure on panel", skip)
			}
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
		if !walkAbu(t, w, e, abuToMarina) || e.floor != 2000 || e.x != 65 || e.y != 58 || w.countItem(e, abuWater) != 1 || w.countItem(e, keep) != 1 || e.char.Gold != gold-100 {
			t.Error("return or purchase")
		}
	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}
