package world

import (
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

func loadSealLibrary(t *testing.T, w *World, resident bool) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires script library")
	}
	w.Do(func() {
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.aiActors.profiles[aiCompanionProfiles].suspended = true
			w.EnableAIResidentExpeditions()
		}
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		for _, key := range []string{sealTunnel, sealFord, sealEntrance} {
			d := w.importedAssistRoutes[key]
			if d.script == nil {
				t.Errorf("missing %s", key)
				return
			}
			t.Log(key, d.floor, d.anchor.x, d.anchor.y)
		}
		w.Rules.EncounterRate = 0
	})
	if t.Failed() {
		t.FailNow()
	}
}

func TestSealPlayer(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "sealplayer", 5000, 45, 41)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	gold := 0
	w.Do(func() {
		e := w.players[id]
		e.char.Level = 100
		gold = e.char.Gold
	})
	row := gapEntry(t, w, cl, id, sealFord)
	if !row.Native || !strings.Contains(row.Purpose, sealPhrase) || !strings.Contains(row.Purpose, "宠物转生") {
		t.Fatalf("entry %s %s", row.Title, row.Purpose)
	}
	w.Do(func() {
		e := w.players[id]
		for _, k := range []int{4, 69, 70} {
			e.setEventDone(k)
		}
		e.setEventNow(71)
	})
	walk := classicWalkReplay(t, w, id, gold)
	walk(sealFord, 40, 9, 10)
	w.Do(func() { w.face(w.players[id], w.shinzoContactAt(40, sealContacts[40])) })
	w.Chat(id, "near", sealPhrase, 0, 3)
	w.Do(func() {
		if e := w.players[id]; e.floor != 30621 {
			t.Errorf("pool %d", e.floor)
		}
	})
	walk(sealEntrance, 30620, 34, 20)
	w.Do(func() { e := w.players[id]; e.setEventNow(72) })
	if entry := gapEntry(t, w, cl, id, sealEntrance); !strings.Contains(entry.Purpose, "天空之岛") {
		t.Error(entry.Purpose)
	}
}

func TestResidentSealApproach(t *testing.T) {
	for _, tc := range []struct {
		name    string
		f, x, y int
	}{
		{"ford", 5000, 45, 41}, {"tunnel", 31301, 10, 10}, {"firstPortal", 30621, 8, 4}, {"middlePortal", 30624, 7, 42}, {"lastPortal", 30628, 7, 42},
	} {
		t.Run(tc.name, func(t *testing.T) { checkSealApproach(t, tc.f, tc.x, tc.y) })
	}
}

func checkSealApproach(t *testing.T, f, x, y int) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		now := w.now()
		clock := w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		p.char.Floor, p.char.X, p.char.Y = f, x, y
		if f != 5000 {
			setFlag(&p.char.NowEvents, 71, true)
		}
		w.startAIResident(p)
		e := p.entity
		if e == nil || e.floor != f {
			t.Error("failed to spawn on saved floor")
			return
		}
		e.char.Level = 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		gold := e.char.Gold
		for _, k := range []int{4, 69, 70} {
			e.setEventDone(k)
		}
		if f == 5000 && w.sealApproachReady(e) {
			t.Error("before pet rebirth")
		}
		e.setEventNow(71)
		for f, c := range sealContacts {
			if w.shinzoContactAt(f, c) == nil {
				for _, n := range w.floors[f] {
					if n.npc != nil && n.x == c.x && n.y == c.y {
						t.Errorf("npc %q %s %v", n.name, n.npc.Function, n.npc.Args)
					}
				}
				t.Errorf("missing contact %d", f)
				return
			}
		}
		rejoined := false
		for range 4000 {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if task := e.assistTask; task != nil {
				w.advanceAssistTask(e, task)
				w.stepResidentSharedAssist(e)
				if !rejoined && f == 5000 && e.floor == 30624 && e.x == 7 && e.y == 42 {
					profile := e.aiActor
					w.removeAIActor(profile)
					w.startAIResident(profile)
					e = profile.entity
					if e == nil || e.floor != 30624 || e.x == 7 && e.y == 42 || e.assistTask != nil {
						t.Error("rejoin did not move off the portal on the same floor")
						return
					}
					rejoined = true
				}
				continue
			}
			if e.floor == 30619 {
				break
			}
			if e.floor == 30620 {
				e.setEventNow(72)
				if w.sealApproachReady(e) {
					t.Error("would take sky branch")
				}
				setFlag(&e.char.NowEvents, 72, false)
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(e.aiActor.resident.intent)
			if bid.Quest != sealQuest || !w.stepResidentSelectedSkill(e) {
				t.Errorf("stopped %d (%d,%d) ready=%v bid=%s/%s", e.floor, e.x, e.y, w.sealApproachReady(e), bid.Goal, bid.Quest)
				return
			}
		}
		if f == 5000 && !rejoined {
			t.Error("did not exercise rejoin")
		}
		if e.floor != 30619 || e.x != 14 || e.y != 20 || e.char.Gold != gold || !e.eventNow(71) || e.eventDone(71) || w.sealApproachReady(e) {
			t.Errorf("wrong stop %d %d,%d", e.floor, e.x, e.y)
		}
	})
}

func TestSealPoolRevisit(t *testing.T) {
	for _, state := range []string{"active", "done", "missing72", "missing70"} {
		t.Run(state, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "sealvisit", 40, 9, 10)
			cl := &fakeClient{}
			id := int(c.ID)
			w.Enter(c, cl)
			w.Do(func() {
				e := w.players[id]
				for _, k := range []int{4, 69, 71} {
					e.setEventDone(k)
				}
				if state != "missing70" {
					e.setEventDone(70)
				}
				if state == "done" {
					e.setEventDone(72)
				} else if state != "missing72" {
					e.setEventNow(72)
				}
				w.face(e, w.shinzoContactAt(40, sealContacts[40]))
			})
			w.Chat(id, "near", sealPhrase, 0, 3)
			w.Do(func() {
				e := w.players[id]
				if state == "active" || state == "done" {
					if e.floor != 30621 || e.x != 25 || e.y != 22 {
						t.Errorf("revisit stopped %d (%d,%d)", e.floor, e.x, e.y)
					}
				} else if e.floor != 40 {
					t.Errorf("missing requirements accepted")
				}
			})
		})
	}
}

func TestSealSavedLanding(t *testing.T) {
	w, db, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 30624, 7, 42)
		for _, k := range []int{4, 69, 70} {
			e.setEventDone(k)
		}
		e.setEventNow(71)
		w.removeAIActor(p)
	})
	if !w.Flush(8 * time.Second) {
		t.Fatal("save did not flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	p := next.aiActors.profiles[aiCompanionProfiles]
	c := p.char
	if c.Floor != 30624 || c.X != 7 || c.Y != 42 || !hasFlag(c.NowEvents, 71) {
		t.Fatal("wrong saved state")
	}
	next.blockingGround = make(map[[3]int]int)
	for _, move := range MOVE {
		next.blockingGround[[3]int{c.Floor, c.X + move[0], c.Y + move[1]}] = 1
	}
	next.startAIResident(p)
	if p.entity != nil {
		t.Fatal("crossed a blocked neighbor")
	}
	clear(next.blockingGround)
	next.startAIResident(p)
	e := p.entity
	if e == nil || e.floor != c.Floor || max(abs(e.x-c.X), abs(e.y-c.Y)) != 1 {
		t.Fatal("not adjacent after reopening")
	}
	x, y := e.x, e.y
	next.removeAIActor(p)
	next.blockingGround[[3]int{c.Floor, x, y}] = 1
	next.startAIResident(p)
	e = p.entity
	if e == nil || e.floor != c.Floor || max(abs(e.x-x), abs(e.y-y)) != 1 {
		t.Fatal("occupied ordinary tile did not resume nearby")
	}
}
