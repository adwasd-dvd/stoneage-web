package world

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Only place the player once. Every subsequent position, event and stone
// must come from native movement and the preceding NPC interaction.
func TestSOTFirstCrossing(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	t.Run("installed", func(t *testing.T) { checkSOTCrossing(t, path, false) })
	t.Run("alternate mine entrance", func(t *testing.T) { checkSOTCrossing(t, path, true) })
}

func checkSOTCrossing(t *testing.T, path string, alternate bool) {
	game := *testWorldGame(t)
	point := [2]int{237, 445}
	exit := game.Warps[100][point]
	if exit.ToFloor != 10901 || exit.ToY != 49 || (exit.ToX != 25 && exit.ToX != 26) {
		t.Fatalf("unexpected mine exit %+v", exit)
	}
	if alternate {
		// mapwarp.txt has two adjacent landings for this same entrance.
		game.Warps = maps.Clone(game.Warps)
		game.Warps[100] = maps.Clone(game.Warps[100])
		exit.ToX = 51 - exit.ToX
		game.Warps[100][point] = exit
	}
	w, db, _ := setupWithGame(t, &game)
	c := newChar(t, db, "sotfirst", 1000, 35, 56)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		road := w.importedAssistRoutes["s2-3bb8e4bc7e27"].program
		if road == nil {
			t.Error("missing original walk")
			return
		}
		changed := *road
		changed.Code = append([][]string{{"pause", "test"}}, road.Code...)
		if len(w.withSOTFirstWalk([]*activities.Script{&changed})) != 1 || len(w.withSOTFirstWalk(nil)) != 0 {
			t.Error("unverified source")
		}
		outdoor := w.importedAssistRoutes["s2-3bb8e4bc7e27-p570"].program
		if outdoor == nil {
			t.Error("missing C5 outdoor route")
			return
		}
		altered := *outdoor
		altered.Code = append([][]string{{"pause", "test"}}, outdoor.Code...)
		if len(w.withSOTMiddleWalks([]*activities.Script{&altered})) != 1 || len(w.withSOTMiddleWalks(nil)) != 0 {
			t.Error("unverified C5 source")
		}
		e := w.players[int(c.ID)]
		e.setEventDone(17)
		w.addItem(e.inv, w.newItem(w.game.Items[13061]))
		w.itemsChanged(e)
		w.rnd = rand.New(rand.NewPCG(1423, 1))
		e.char.Level = 90
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		stone := 2576
		run := func(id string, items ...int) bool {
			walk := !strings.HasPrefix(id, sotPrefix)
			if offer := w.sotEntry(e); walk && !strings.Contains(offer.Reason, "无需羽毛") && !(id == sotNinthWalk && offer.Reason == "" && sameIntSet(offer.MaterialIDs, []int{2583, 13061}) && strings.Contains(offer.Purpose, "无需羽毛")) {
				t.Errorf("missing route hint %s", id)
				return false
			}
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: id, ConfirmItems: items})
			if task == nil {
				t.Errorf("start %s %+v", id, res)
				return false
			}
			for i := 0; i < 4000 && task.state == "running"; i++ {
				floor := e.floor
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
				if id == sotNinthWalk && task.state == "paused" && task.detail == katanBattle.prompt {
					guard := w.blockingBridgeGuard(100, 472, 297)
					if guard == nil || e.fight != nil || e.x != 472 || e.y != 298 {
						t.Error("wrong challenge pause")
						return false
					}
					w.face(e, guard)
					w.npcEnemyTalk(e, guard)
					win := e.window
					if win == nil || win.seq != seqNpcEnemyStart {
						t.Error("no bridge challenge")
						return false
					}
					w.npcWindowReply(e.id, guard.id, win.seq, BtnYes, "")
					if !sotBridgeWin(t, w, e, false) {
						return false
					}
					w.resumePlayerAssistTask(e, task, "继续")
				}
				if walk {
					if !e.eventDone(17) || countItem(e, stone) != 1 || e.char.Gold != gold {
						t.Error("lost stone, branch or cash in transit")
						return false
					}
					if floor != e.floor {
						t.Logf("%d -> %d (%d,%d) branch C, stone %d", floor, e.floor, e.x, e.y, stone)
						if floor == 1400 && e.floor == 10402 && (e.x != 25 || e.y != 19) {
							t.Error("wrong well landing")
							return false
						}
						if floor == 100 && e.floor == 10901 && (e.x != exit.ToX || e.y != exit.ToY) {
							t.Error("wrong mine landing")
							return false
						}
						if floor == 1000 && (e.floor != 100 || e.x != 709 || e.y != 488) {
							t.Error("unexpected village exit")
							return false
						}
					}
				}
			}
			if task.state != "done" {
				t.Errorf("%s at %d (%d,%d) %+v", id, e.floor, e.x, e.y, task.result())
				return false
			}
			t.Logf("%s at %d (%d,%d)", id, e.floor, e.x, e.y)
			return true
		}
		if !run(sotPrefix+"C-0") || countItem(e, 2575) != 1 || !run(sotPrefix+"C-1", 2575) || countItem(e, 2576) != 1 {
			t.Error("C1 handoff")
			return
		}
		if !run(sotFirstWalk) {
			return
		}
		a := w.sotEntry(e)
		if e.floor != 1100 || e.x != 97 || e.y != 76 || a.ID != sotPrefix+"C-2" || a.Reason != "" {
			t.Errorf("C2 not ready %+v", a)
			return
		}
		if !run(a.ID, 2576) || !e.eventDone(17) || countItem(e, 2577) != 1 || countItem(e, 2576) != 0 || w.sotEntry(e).ID != sotPrefix+"C-3" || e.char.Gold != gold {
			t.Error("C2 exchange")
			return
		}
		for i, id := range []string{sotThirdWalk, sotFourthWalk, sotFifthWalk, sotSixthWalk, sotSeventhWalk, sotEighthWalk, sotNinthWalk, sotTenthWalk, sotEleventhWalk, sotTwelfthWalk} {
			stone = 2577 + i
			if !run(id) {
				return
			}
			if id == sotSixthWalk {
				guard := sotBattle.guard(w, e, sotBattle.point)
				if !sotGuardian(guard) || e.x != 29 || e.y != 40 || !strings.Contains(w.sotEntry(e).Reason, "查罕") {
					t.Errorf("manual challenge missing at %d %d: %v", e.x, e.y, guard != nil)
					return
				}
				if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "C-6", ConfirmItems: []int{2580}}); task != nil || e.fight != nil {
					t.Error("automatic player challenge")
					return
				}
				w.face(e, guard)
				w.npcEnemyTalk(e, guard)
				win := e.window
				if win == nil || win.seq != seqNpcEnemyStart {
					t.Error("no challenge offered")
					return
				}
				w.npcWindowReply(e.id, guard.id, win.seq, BtnYes, "")
				if !sotVictory(t, w, e, false) {
					return
				}
			}
			a = w.sotEntry(e)
			if a.ID != fmt.Sprintf("%sC-%d", sotPrefix, i+3) || a.Reason != "" {
				t.Errorf("not ready %+v", a)
				return
			}
			if !run(a.ID, stone) || !e.eventDone(17) || countItem(e, stone) != 0 || countItem(e, stone+1) != 1 || w.sotEntry(e).ID != fmt.Sprintf("%sC-%d", sotPrefix, i+4) || e.char.Gold != gold {
				t.Errorf("exchange %s", a.ID)
				return
			}
		}
	})
	if t.Failed() {
		return
	}
	<-w.Leave(int(c.ID), cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if !e.eventDone(17) || countItem(e, 2587) != 1 || countItem(e, 2586) != 0 || w.sotEntry(e).ID != sotPrefix+"C-13" {
			t.Error("C12 progress lost on reconnect")
			return
		}
		task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "C-13", ConfirmItems: []int{2587, 13061}})
		if task == nil {
			t.Errorf("start %+v", res)
			return
		}
		w.advanceAssistTask(e, task)
		if e.floor != 1000 || e.x != 92 || e.y != 99 || countItem(e, 13061) != 0 || countItem(e, 2587) != 1 || task.state != "running" {
			t.Error("flight failed")
		}
	})
	reconnect := func() {
		t.Helper()
		if t.Failed() || w.Panics() != 0 {
			t.Fatal("failed before reconnect")
		}
		<-w.Leave(int(c.ID), cl)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		flushSaves(w)
	}
	reconnect()
	var prize sotPrize
	w.Do(func() {
		e := w.players[int(c.ID)]
		cp := e.assistOffer
		if cp == nil || cp.Assist == nil || cp.Program != sotPrefix+"C-13" || !sameIntSet(cp.Assist.Command.ConfirmItems, []int{2587}) || countItem(e, 13061) != 0 {
			t.Error("bad landing checkpoint")
			return
		}
		w.resumeAssistCheckpoint(e)
		if e.assistTask == nil {
			t.Error("resume failed")
			return
		}
		prize = finishSOTPrize(t, w, e)
	})
	reconnect()
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.assistOffer != nil || w.sotEntry(e).ID != sotPrefix+"C-0" || countItem(e, 13061) != 0 || countItem(e, prize.item) != 1 || e.pets.Pets[prize.slot] == nil || e.pets.Pets[prize.slot].EnemyID != prize.enemy {
			t.Error("lost reward or stale checkpoint")
		}
		if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: sotPrefix + "C-13", ConfirmItems: []int{2587}}); task != nil {
			t.Error("duplicate claim")
		}

	})
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

// Start with the stone from C5 and assign only the walks. The
// resident chooses the guard challenge and the exchanges independently.
func TestSOTResidentWalksFromFifth(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db, g := setup(t)
	var prize sotPrize
	w.Do(func() {
		e := arrivalHunter(t, w, arrivalTarget{floor: 10703, x: 42, y: 45})
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.rnd = rand.New(rand.NewPCG(1423, 1))
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 600, 600, 600, 600
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(17)
		w.addItem(e.inv, w.newItem(w.game.Items[13061]))
		w.itemsChanged(e)
		w.addItem(e.inv, w.newItem(g.Items[2580]))
		w.itemsChanged(e)
		gold := e.char.Gold
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 0
		walk := func(id string, stone, floor, x, y int) bool {
			msg := w.assignResidentScript(e, id)
			r := e.aiActor.resident
			if id == sotEleventhWalk {
				task := e.assistTask
				if task == nil || r.sharedAssist == nil {
					t.Error(msg)
					return false
				}
				landed := false
				for i := 0; i < 4000 && task.state == "running"; i++ {
					now = now.Add(300 * time.Millisecond)
					e.stepTokens = StepBurst
					w.advanceAssistTask(e, task)
					w.stepResidentSharedAssist(e)
					if e.floor == 10402 && e.x == 25 && e.y == 19 {
						landed = true
					}
				}
				if !landed || task.state != "done" {
					t.Errorf("well at %d (%d,%d) %+v", e.floor, e.x, e.y, task.result())
					return false
				}
			} else if r.script == nil {
				t.Error(msg)
				return false
			}
			for i := 0; i < 4000 && r.script != nil; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.stepResidentScript(e)
				if e.fight != nil && (id != sotNinthWalk || !sotBridgeWin(t, w, e, true)) {
					return false
				}
			}
			if r.script != nil || e.floor != floor || e.x != x || e.y != y || countItem(e, stone) != 1 || e.char.Gold != gold {
				t.Errorf("assigned walk at %d (%d,%d) %s %s", e.floor, e.x, e.y, msg, e.aiActor.goal)
				return false
			}
			return true
		}
		if !walk(sotSixthWalk, 2580, 10007, 29, 40) {
			return
		}
		guard := sotBattle.guard(w, e, sotBattle.point)
		if guard == nil {
			t.Error("missing C6 guard")
			return
		}
		changed := *guard.npc
		changed.Arg = strings.Replace(changed.Arg, "warpy:37", "warpy:38", 1)
		other := *guard
		other.npc = &changed
		if sotBattle.validVictory(&other) {
			t.Error("changed gate accepted")
		}
		slot := e.pets.Battle
		e.pets.Battle = -1
		if _, v := w.residentSOT(e); v != 0 {
			t.Error("unprepared resident")
		}
		e.pets.Battle = slot
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != sotPrefix+"C-6" || !w.runResidentScoredAction(e, bid) {
			t.Errorf("choice %+v", bid)
			return
		}
		task := e.assistTask
		w.advanceAssistTask(e, task)
		if !sotVictory(t, w, e, true) {
			return
		}
		for i := 0; i < 300 && task.state == "running"; i++ {
			now = now.Add(300 * time.Millisecond)
			e.stepTokens = StepBurst
			w.advanceAssistTask(e, task)
			w.stepResidentSharedAssist(e)
		}
		if task.state != "done" || countItem(e, 2580) != 0 || countItem(e, 2581) != 1 || e.char.Gold != gold || w.sotEntry(e).ID != sotPrefix+"C-7" {
			t.Errorf("C6 handoff %+v", task.result())
			return
		}
		for _, leg := range []struct {
			id                   string
			station, floor, x, y int
		}{
			{sotSeventhWalk, 7, 10915, 53, 10},
			{sotEighthWalk, 8, 1200, 85, 96},
			{sotNinthWalk, 9, 1300, 65, 27},
			{sotTenthWalk, 10, 100, 442, 127},
			{sotEleventhWalk, 11, 10402, 36, 6},
			{sotTwelfthWalk, 12, 1400, 109, 81},
		} {
			stone := 2574 + leg.station
			if !walk(leg.id, stone, leg.floor, leg.x, leg.y) {
				return
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != fmt.Sprintf("%sC-%d", sotPrefix, leg.station) || !w.runResidentScoredAction(e, bid) {
				t.Errorf("C%d choice %+v", leg.station, bid)
				return
			}
			task := e.assistTask
			for i := 0; i < 1500 && task.state == "running"; i++ {
				now = now.Add(300 * time.Millisecond)
				e.stepTokens = StepBurst
				w.advanceAssistTask(e, task)
				w.stepResidentSharedAssist(e)
			}
			if task.state != "done" || countItem(e, stone) != 0 || countItem(e, stone+1) != 1 || e.char.Gold != gold || w.sotEntry(e).ID != fmt.Sprintf("%sC-%d", sotPrefix, leg.station+1) {
				t.Errorf("C%d handoff %+v", leg.station, task.result())
				return
			}
		}
		w.chooseResidentIntent(e)
		bid = residentSelectedBid(e.aiActor.resident.intent)
		if bid.Quest != sotPrefix+"C-13" || !w.stepResidentSelectedSkill(e) || e.assistTask == nil {
			t.Errorf("C13 choice %+v", bid)
			return
		}
		w.advanceAssistTask(e, e.assistTask)
		if e.floor != 1000 || e.x != 92 || e.y != 99 || countItem(e, 13061) != 0 || countItem(e, 2587) != 1 {
			t.Error("resident flight failed")
			return
		}
		prize = finishSOTPrize(t, w, e)
		w.saveAIActor(e)
	})
	if t.Failed() || w.Panics() != 0 {
		t.Fatal("resident claim failed")
	}
	flushSaves(w)
	next := New(w.game, db, w.log, 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	a := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
	if e.floor != 1000 || countItem(e, 13061) != 0 || countItem(e, 2587) != 0 || countItem(e, prize.item) != 1 || e.pets.Pets[prize.slot] == nil || e.pets.Pets[prize.slot].EnemyID != prize.enemy {
		t.Error("resident prize not persisted")
	}
	if w.Panics() != 0 {
		t.Error("panic")
	}
}

func sotVictory(t *testing.T, w *World, e *entity, resident bool) bool {
	t.Helper()
	if e.fight == nil || !sotGuardian(e.fight.room.npc) {
		t.Error("expected native guard battle")
		return false
	}
	resolveSOTFight(w, e, resident)
	if e.fight != nil || e.floor != 10007 || e.x != 29 || e.y != 37 || countItem(e, 2580) != 1 {
		t.Errorf("no victory warp at %d (%d,%d)", e.floor, e.x, e.y)
		return false
	}
	return true
}

func sotBridgeWin(t *testing.T, w *World, e *entity, resident bool) bool {
	t.Helper()
	if e.fight == nil || e.fight.room.npc != w.blockingBridgeGuard(100, 472, 297) {
		t.Error("no bridge fight")
		return false
	}
	stone := 2576
	if countItem(e, 2578) == 1 {
		stone = 2578
	}
	if e.eventDone(17) {
		stone = 2583
	}
	resolveSOTFight(w, e, resident)
	if e.fight != nil || w.blockingBridgeGuard(100, 472, 297) != nil || countItem(e, stone) != 1 {
		t.Error("bridge not cleared")
		return false
	}
	t.Log("won bridge challenge")
	return true
}
func resolveSOTFight(w *World, e *entity, resident bool) {
	for i := 0; i < 100 && e.fight != nil; i++ {
		f := e.fight
		if resident {
			w.aiBattleCommands(e)
		} else {
			for _, foe := range f.b.F[battle.SideOffset:] {
				if foe.Alive() {
					f.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					break
				}
			}
		}
		skipPlayerPetTurn(e)
		w.tryResolve(f.room)
	}
}

type sotPrize struct{ item, slot, enemy int }

func finishSOTPrize(t *testing.T, w *World, e *entity) sotPrize {
	t.Helper()
	return runSOTPrize(t, w, e, true)
}

func runSOTPrize(t *testing.T, w *World, e *entity, settle bool) sotPrize {
	t.Helper()
	task := e.assistTask
	now := w.now()
	w.now = func() time.Time { return now }
	bag, pets, gold := w.freeBagSlots(e), *e.pets, e.char.Gold
	before := map[int]int{}
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil {
			before[it.ID] = countItem(e, it.ID)
		}
	}
	for i := 0; i < 500 && task.state == "running"; i++ {
		now = now.Add(300 * time.Millisecond)
		e.stepTokens = StepBurst
		w.advanceAssistTask(e, task)
		if settle && isResident(e) {
			w.stepResidentSharedAssist(e)
		}
	}
	if task.state != "done" || w.freeBagSlots(e) != bag || e.pets.freeCount() != pets.freeCount()-1 || e.char.Gold != gold || countItem(e, 2587) != 0 {
		t.Errorf("claim %+v", task.result())
		return sotPrize{}
	}
	stop := sotStops[boolInt(!e.eventDone(17))][13]
	n := w.residentActivityNPC(activities.Route{Floor: stop.floor, At: activities.Point{stop.x, stop.y}, Action: "exchange", NPC: "sainasu/event/oev_" + stop.key})
	if n == nil {
		t.Error("missing prize NPC")
		return sotPrize{}
	}
	var got sotPrize
	for _, it := range e.inv[data.EquipSlots:] {
		if it != nil && before[it.ID]+1 == countItem(e, it.ID) {
			got.item = it.ID
		}
	}
	for i, p := range e.pets.Pets {
		if p != nil && pets.Pets[i] == nil {
			got.slot = i
			got.enemy = p.EnemyID
		}
	}
	for key, id := range map[string]int{"GetRandItem": got.item, "GetPet": got.enemy} {
		pool, ok := data.ArgField(n.npc.Arg, key)
		if !ok || id <= 0 || !strings.Contains(","+pool+",", ","+strconv.Itoa(id)+",") {
			t.Errorf("unexpected %s %d pool %q", key, id, pool)
		}
	}
	t.Logf("native claim %+v", got)
	return got
}
