package world

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestMilestoneCareer(t *testing.T) {
	dir := os.Getenv("STONEAGE_MILESTONE_CONTROLS")
	if dir == "" || os.Getenv("STONEAGE_MILESTONE_OUTPUT") == "" {
		t.Skip("isolated synthetic saves only")
	}
	for _, source := range []string{"baseline", "checkpoint"} {
		t.Run(source, func(t *testing.T) {
			for stage := 1; stage <= 3; stage++ {
				t.Run(fmt.Sprint(stage), func(t *testing.T) {
					raw, err := os.ReadFile(filepath.Join(dir, source+".json"))
					if err != nil {
						t.Fatal(err)
					}
					var saved aiActorSave
					if json.Unmarshal(raw, &saved) != nil || saved.Trans != 0 || saved.Level != 140 {
						t.Fatal("invalid control")
					}
					g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
					if err != nil {
						t.Fatal(err)
					}
					if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
						t.Fatal(err)
					}
					out := filepath.Join(os.Getenv("STONEAGE_MILESTONE_OUTPUT"), fmt.Sprintf("%s-%d", source, stage))
					if err = os.Mkdir(out, 0700); err != nil {
						t.Fatal(err)
					}
					if err = os.WriteFile(filepath.Join(out, "origin.json"), raw, 0600); err != nil {
						t.Fatal(err)
					}
					synctest.Test(t, func(t *testing.T) { runMilestone(t, g, source, stage, raw, out) })
				})
			}
		})
	}
}

func runMilestone(t *testing.T, g *data.Game, source string, stage int, raw []byte, out string) {
	const key = "ai-player:v1:1:reef"
	db, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = db.PutKV(t.Context(), key, string(raw)); err != nil {
		t.Fatal(err)
	}
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	defer close(w.saves)
	defer close(w.fam.saves)
	start := time.Now()
	elapsed := 9518535
	if source == "checkpoint" {
		elapsed = 10112970
	}
	w.now = func() time.Time { return time.Unix(1800000000+int64(elapsed), 0).UTC().Add(time.Since(start)) }
	w.started = w.now()
	w.rnd = rand.New(rand.NewPCG(2570, 1))
	w.Rules.ExpRate = 3
	w.Rules.BattleGold = 100
	w.UseAIDialogue(t.Context())
	w.RecordAIHistory = true
	if err = w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.EnableFixedResidentLevelingCampaign()
	if _, err = w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	w.LoadAssistJourneys(1)
	p := w.aiActors.profiles[aiCompanionProfiles]
	if p.key != key || p.char.Level != 140 {
		t.Fatal("wrong control")
	}
	w.startAIResident(p)
	e := p.entity
	if e == nil || w.selectedTrainingPair(e).level() != 140 || e.eventDone(4) {
		t.Fatal("initial formation or quest state")
	}
	var route rebirthObservation
	if stage == 3 {
		probe := &guardianObservation{Client: e.client, actor: e}
		e.client = probe
		defer func() {
			fmt.Printf("GUARDIAN %s seen=%d offered=%d mixed=%d solo=%d escape=%d loss=%d hits=%d lethal=%d attempts=%d caught=%d\n",
				source, probe.seen, probe.offered, probe.mixed, probe.seen-probe.mixed, probe.escape, probe.loss, probe.hits, probe.lethal, probe.attempts, probe.caught)
			fmt.Printf("REBIRTH %s complete=%t guardianToFirstS=%d firstToRebirthS=%d guardianToRebirthS=%d visits=%d gateS=%d insideS=%d awayS=%d kingBattleS=%d awayBattleS=%d awayCaveS=%d\n",
				source, route.complete, route.travel, route.king+route.away, route.travel+route.king+route.away, route.visits, route.gate, route.king-route.gate, route.away, route.kingBattle, route.awayBattle, route.awayCave)
		}()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	markers := map[string]bool{}
	stamp := func(tag string) {
		if markers[tag] {
			return
		}
		markers[tag] = true
		c := e.char
		c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
		c.Items, c.Pets = residentSavedInventory(e).String(), e.pets.String()
		b, err := json.Marshal(w.aiActorSnapshot(e, c))
		if err != nil {
			t.Error(err)
			return
		}
		name := filepath.Join(out, tag+".json")
		if err = os.WriteFile(name, b, 0600); err != nil {
			t.Error(err)
			return
		}
		disk, err := os.ReadFile(name)
		var restored aiActorSave
		if err != nil || !bytes.Equal(b, disk) || json.Unmarshal(disk, &restored) != nil || !reflect.DeepEqual(restored.Character, c) {
			t.Error("snapshot readback", tag)
		}
		if tag == "after" && (!markers["before"] || c.Level != 1 || c.Trans != 1 || !e.eventDone(48)) {
			t.Error("first rebirth without a verified pre/post pair")
		}
		fmt.Printf("MARK %s-%d %s s=%d lv=%d trans=%d\n", source, stage, tag, int(time.Since(start).Seconds()), c.Level, c.Trans)
	}
	last := ""
	limit := 210000
	for sec := 0; sec <= limit; sec++ {
		if sec > 0 {
			time.Sleep(time.Second)
			synctest.Wait()
		}
		if w.Panics() != 0 || time.Since(start) != time.Duration(sec)*time.Second {
			t.Fatal("clock/world")
		}
		end := false
		w.Do(func() {
			if p.entity != e {
				t.Error("resident changed")
				end = true
				return
			}
			r := p.resident
			if e.eventDone(4) {
				stamp("adult")
			}
			caves := 0
			for _, id := range transNeedEvents {
				if e.eventDone(id) {
					caves++
					stamp(fmt.Sprint("cave-", id))
				}
			}
			if caves == 4 {
				stamp("four")
				if e.char.Trans == 0 && residentMissingRebirthGuardian(e) == 0 {
					stamp("guardian")
				}
			}
			if e.floor == spiritKingFloor && e.char.Trans == 0 && caves == 4 {
				stamp("before")
			}
			if e.char.Trans > 0 {
				stamp("after")
			}
			if stage == 3 && markers["guardian"] && (sec < limit || markers["after"]) {
				route.sample(w, e, source, sec, markers["before"], markers["after"])
			}
			key := fmt.Sprintf("f=%d script=%t assist=%t done=%t/%d t=%d lv=%d", e.floor, r.script != nil, e.assistTask != nil, e.eventDone(4), caves, e.char.Trans, e.char.Level)
			end = markers["adult"] && (stage == 1 || markers["four"] && (stage == 2 || markers["after"]))
			last = key
		})
		if t.Failed() {
			return
		}
		if end {
			return
		}
	}
	t.Fatal("no completion within observation window", last)
}

// Count one-second samples in [guardian, before) and [before, after).
// The first landing is south of the gate. A recall and a second cave run
// can occur before rebirth. Exclude the automatic warp home at rebirth.
type rebirthObservation struct {
	complete, onFloor                bool
	travel, visits, king, gate, away int
	kingBattle, awayBattle, awayCave int
}

func (o *rebirthObservation) sample(w *World, e *entity, source string, sec int, before, after bool) {
	if after {
		o.complete = true
		return
	}
	if !before {
		o.travel++
		return
	}
	if onFloor := e.floor == spiritKingFloor; onFloor != o.onFloor {
		o.onFloor = onFloor
		if onFloor {
			o.visits++
		}
		r := e.aiActor.resident
		fmt.Printf("KING %s s=%d visit=%d floor=%d upperScript=%t returning=%t travelPet=%t\n",
			source, sec, o.visits, e.floor, r.script != nil && r.script.entryID == residentDarkCaveUpperScript.ID, r.returning, w.residentQuestTravelPet(e) >= 0)
	}
	if o.onFloor {
		o.king++
		if outsideKingRoom(e) {
			o.gate++
		}
		if e.fight != nil {
			o.kingBattle++
		}
	} else {
		o.away++
		if e.floor >= 32001 && e.floor < spiritKingFloor {
			o.awayCave++
		}
		if e.fight != nil {
			o.awayBattle++
		}
	}
}

// Count delivered battle events without predicting the random damage roll or
// touching decisions. Count a battle once, even with two earth guardians.
type guardianObservation struct {
	Client
	actor                                                              *entity
	targets                                                            map[int]bool
	slot                                                               int
	seen, offered, mixed, escape, loss, hits, lethal, attempts, caught int
}

func (o *guardianObservation) Send(m proto.Message) {
	o.Client.Send(m)
	switch v := m.(type) {
	case *proto.BattleStart:
		o.targets = nil
		e := o.actor
		if !v.Wild || e.fight == nil || e.char.Trans != 0 || !e.eventDone(4) || residentMissingRebirthGuardian(e) != 693 {
			return
		}
		for _, event := range transNeedEvents {
			if !e.eventDone(event) {
				return
			}
		}
		o.slot = v.MySlot
		enemies := 0
		offered := false
		for _, f := range v.Fighters {
			if f.Slot/battle.SideOffset == o.slot/battle.SideOffset {
				continue
			}
			enemies++
			enemy := e.fight.b.F[f.Slot]
			if enemy == nil || enemy.Seed == nil || enemy.Seed.TempNo != 693 {
				continue
			}
			if o.targets == nil {
				o.targets = make(map[int]bool)
			}
			o.targets[f.Slot] = true
			offered = offered || !f.CaptureDenied
		}
		if o.targets != nil {
			o.seen++
			if offered {
				o.offered++
			}
			if enemies > 1 {
				o.mixed++
			}
		}
	case *proto.BattleTurn:
		for _, ev := range v.Events {
			if !o.targets[ev.Target] {
				continue
			}
			if ev.Kind == string(battle.Capture) && ev.Actor == o.slot {
				o.attempts++
				if ev.OK {
					o.caught++
				}
			} else if ev.Damage > 0 && (ev.Actor == o.slot || ev.Actor == o.slot+5) {
				o.hits++
				if ev.Dead || ev.Fly != 0 || ev.HP <= 0 {
					o.lethal++
				}
			}
		}
	case *proto.BattleEnd:
		if o.targets != nil {
			switch v.Result {
			case "lose":
				o.loss++
			case "escape":
				o.escape++
			}
		}
		o.targets = nil
	}
}
