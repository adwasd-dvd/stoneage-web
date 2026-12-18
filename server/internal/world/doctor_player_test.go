package world

import (
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// The fixture starts after the first assignment with travel and healing
// supplies. All subsequent map changes, captures and levels are earned.
func TestDoctorPlayerJourney(t *testing.T) { testDoctorPlayerJourney(t, false) }
func TestDoctorContinue(t *testing.T)      { testDoctorPlayerJourney(t, true) }
func testDoctorPlayerJourney(t *testing.T, journey bool) {
	pack, path := os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA"), os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if pack == "" || path == "" {
		t.Skip("requires fishing and script packs")
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "haru.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	defer close(w.saves)
	defer w.Flush(8 * time.Second)
	// Run the actual command queue synchronously with the replay clock.
	// No concurrent real-time actor tick may advance the same task.
	done := make(chan struct{})
	go func() {
		defer close(done)
		for cmd := range w.cmds {
			cmd()
		}
	}()
	defer func() { close(w.cmds); <-done }()
	n := findNPC(t, w, "ExChangeMan", "sainasu/event/event15_1")
	c := newChar(t, db, "docTrip", 11006, 11, 12)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	now := w.now()
	var e *entity
	w.Do(func() {
		w.now = func() time.Time { return now }
		// A previously trained, eligible pet sits behind the free capture slot.
		if !journey {
			old := petFromFighter(enemyFighter(w, enemyOfTemp(t, g, 191), 31, 15), c.ID)
			old.FreeName = "旧贝"
			w.players[id].pets.Pets[PetSlots-1] = old
			w.petsChanged(w.players[id])
		}
		w.rnd = rand.New(rand.NewPCG(1304, 1))
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		e = w.players[id]
		w.face(e, n)
		if !journey {
			e.setEventDone(15)
		}
		e.char.Level, e.char.Charm = 120, 100
		e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.EncounterRate = 1
		w.Rules.ShareExp = true
		for _, item := range []int{13071, 13062, 13062} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
		for range 40 {
			w.addItem(e.inv, w.newItem(g.Items[1501]))
		}
		w.itemsChanged(e)
	})
	if t.Failed() || e == nil {
		t.Fatal("setup")
	}
	cl.take()
	reload := func() {
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("reload save")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		e = w.players[id]
		cl.take()
	}
	if journey {
		// The first capture is replayed by TestDoctorTrail. Carry that qualifying pet
		// through both real requests and hand-ins here, without granting event bits.
		first, _ := exTalk(w, cl, id, n)
		if first == nil || first.Seq != seqExReqMain {
			t.Fatal("missing first request")
		}
		exFinish(w, cl, id, n, first)
		if !e.eventNow(15) {
			t.Fatal("not accepted first")
		}
		givePet(t, w, id, g.Battle.Enemies[173], 15)
		offer, _ := exTalk(w, cl, id, n)
		if offer == nil || !strings.Contains(offer.Text, "鲁尼帖斯") {
			t.Fatal("missing first offer")
		}
		exFinish(w, cl, id, n, offer)
		reload()
		w.face(e, n)
		if k, msg := w.doctorJourney(e); !e.eventDone(15) || k != "" || !strings.Contains(msg, "接取贝鲁卡") {
			t.Fatal("second request", k, msg)
		}
	}
	req, _ := exTalk(w, cl, id, n)
	if req == nil || req.Seq != seqExReqMain {
		t.Fatal("missing request")
	}
	exFinish(w, cl, id, n, req)
	if !e.eventNow(16) {
		t.Fatal("not accepted")
	}
	battles, attempts := 0, 0
	fight := func(training bool) {
		if e.fight == nil {
			return
		}
		battles++
		for rounds := 0; e.fight != nil; rounds++ {
			if rounds >= 100 {
				t.Fatalf("fight stalled at %d %d,%d", e.floor, e.x, e.y)
			}
			ft := e.fight
			kind, target := battle.Escape, -1
			for _, f := range ft.b.F[battle.SideOffset:] {
				if !f.Alive() {
					continue
				}
				if training {
					kind, target = battle.Attack, f.Slot
					break
				}
				if e.assistTask != nil && e.assistTask.capture != nil && !e.assistTask.capture.caught && f.Seed != nil && f.Seed.TempNo == 191 && f.Level == 1 {
					kind, target = battle.Capture, f.Slot
					attempts++
					break
				}
			}
			now = now.Add(time.Second)
			withPet := ft.pet >= 0 && ft.b.F[ft.slot+5].Alive()
			w.BattleCommand(id, string(kind), target, 0)
			if withPet && e.fight == ft {
				w.BattlePetCommand(id, 0, target)
			}
			cl.take()
		}
		now = now.Add(20 * time.Second)
	}
	step := func() {
		now = now.Add(350 * time.Millisecond)
		e.stepTokens = StepBurst
		cl.take()
	}
	walk := func(floor, x, y, to int) {
		goal := aiWaypoint{x: x, y: y, exitFloor: to}
		if to == 0 {
			goal.radius = 1
		}
		for i := 0; i < 600; i++ {
			fight(false)
			if to != 0 && e.floor == to || to == 0 && e.floor == floor && goal.reached(e.x, e.y) {
				return
			}
			step()
			dirs := w.aiResidentPath(e, goal)
			if len(dirs) == 0 {
				break
			}
			w.Move(id, e.x, e.y, dirs[0])
		}
		t.Fatalf("blocked %d at %d,%d to %d,%d -> %d", e.floor, e.x, e.y, x, y, to)
	}
	run := func(key string) {
		cl.take()
		w.AssistCatalog(id)
		catalog, ok := findLast[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("missing catalog")
		}
		if journey {
			found := false
			for _, h := range catalog.Handoffs {
				if h.Group == "doctor" {
					found = true
					if h.Script != key {
						t.Fatalf("want %s got %+v", key, h)
					}
				}
			}
			if !found {
				t.Fatal("missing handoff")
			}
		}
		listed := false
		for _, row := range catalog.Scripts {
			if row.ID == key {
				if !row.Native || row.Reason != "" {
					t.Fatalf("unavailable %s: %s", key, row.Reason)
				}
				listed = true
			}
		}
		if !listed {
			t.Fatalf("missing %s in catalog", key)
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "start"})
		task := e.assistTask
		if task == nil {
			t.Fatalf("start %s at %d %d,%d", key, e.floor, e.x, e.y)
		}
		for i := 0; i < 5000 && task.state == "running"; i++ {
			step()
			w.advanceAssistTask(e, task)
			fight(false)
		}
		if task.state != "done" {
			t.Fatalf("%s at %d %d,%d attempts=%d battles=%d %+v", key, e.floor, e.x, e.y, attempts, battles, task.result())
		}
	}
	fly := func(item, floor int) {
		step()
		for i, it := range e.inv {
			if it != nil && it.ID == item {
				w.ItemUse(id, i, 0)
				break
			}
		}
		if e.floor != floor {
			t.Fatalf("flight %d at %d", item, e.floor)
		}
	}
	if journey {
		run(doctorExit)
	} else {
		for _, leg := range doctorExitTrail {
			walk(leg.floor, leg.x, leg.y, leg.to)
		}
	}
	fly(13071, 3300)
	slot := e.pets.free()
	run(doctorCapture)
	p := w.petAt(e, slot)
	if p == nil || p.TempNo != 191 || p.Level != 1 || p.GetLevel != 1 || p.Owner != c.ID || e.floor != 200 || attempts == 0 {
		t.Fatal("missing wild baby")
	}
	t.Log("caught", p.TempNo, p.Level, battles, attempts)
	if journey {
		reload()
		p = w.petAt(e, slot)
		if k, msg := w.doctorJourney(e); p == nil || p.TempNo != 191 || k != "" || !strings.Contains(msg, "回渔村") {
			t.Fatal("catch resume", k, msg)
		}
	}
	fly(13062, 2000)
	camp := 0
	for _, leg := range doctorTrail {
		if !journey {
			walk(leg.floor, leg.x, leg.y, leg.to)
		} else if leg.area != 0 {
			run(doctorCamps[camp].id)
			camp++
			if id, _ := w.doctorJourney(e); id != "" {
				t.Fatal("must wait at camp", id)
			}
		}
		if leg.area == 0 {
			continue
		}
		area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != leg.area {
			t.Fatalf("wrong camp at %d %d,%d", e.floor, e.x, e.y)
		}
		w.PetState(id, slot, "battle")
		var next time.Time
		for i := 0; i < 1500 && p.Level < leg.level; i++ {
			step()
			if !w.recoverWithAssist(e, fieldRecovery{medicine: true, healHP: 75, petHP: 75}) {
				now = now.Add(11 * time.Second)
				w.assistStationary(e, &next)
				fight(true)
			}
			if p.HP <= 0 || e.pets.Battle != slot {
				break
			}
		}
		t.Log("camp", leg.area, p.Level, battles, p.HP, w.countItem(e, 1501))
		if p.Level < leg.level {
			t.Fatal("failed to train")
		}
		w.PetState(id, slot, "rest")
		if journey && leg.level == 20 {
			reload()
			p = w.petAt(e, slot)
			if p == nil || p.Level < 20 {
				t.Fatal("lost trainee")
			}
		}
	}
	fly(13062, 2000)
	run(doctorReturn)
	if e.floor != 11006 || chebyshev(e, n) > 1 || !e.eventNow(16) || w.countItem(e, 13071) != 0 || w.countItem(e, 13062) != 0 {
		t.Fatal("return")
	}
	w.face(e, n)
	w.PetRename(id, slot, "小贝")
	cl.take()
	offer, _ := exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, "小贝") {
		t.Fatalf("preview %+v", offer)
	}
	thanks, _ := exReply(w, cl, id, n, offer, BtnYes)
	if thanks == nil {
		t.Fatal("thanks")
	}
	w.PetRename(id, slot, "新贝")
	exReply(w, cl, id, n, thanks, BtnOK)
	if w.petAt(e, slot) != p || !e.eventNow(16) || e.eventDone(16) {
		t.Fatal("stale acknowledgement")
	}
	offer, _ = exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, "新贝") {
		t.Fatal("refresh")
	}
	exReply(w, cl, id, n, offer, BtnNo)
	if w.petAt(e, slot) != p || !e.eventNow(16) {
		t.Fatal("cancel")
	}
	offer, _ = exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, "新贝") {
		t.Fatal("missing final preview")
	}
	exFinish(w, cl, id, n, offer)
	<-w.Leave(id, cl)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	e = w.players[id]
	if k, msg := w.doctorJourney(e); k != "" || !strings.Contains(msg, "完成") {
		t.Fatal("finished", k, msg)
	}
	old := w.petAt(e, PetSlots-1)
	if !journey && (old == nil || old.TempNo != 191 || old.Level != 31 || old.FreeName != "旧贝") {
		t.Fatal("lost pre-existing pet")
	}
	t.Log("round trip encounters including escapes", battles)
	reward := w.petAt(e, slot)
	if !e.eventDone(15) || !e.eventDone(16) || e.eventNow(16) || reward == nil || reward.EnemyID != 95 || reward.Level != 1 || w.Panics() != 0 {
		t.Fatal("reloaded reward")
	}
}
