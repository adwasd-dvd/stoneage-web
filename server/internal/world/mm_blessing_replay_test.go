package world

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// A checkpoint has no stable pet ID. Compare the capped combat pet's
// immutable training record and reject ambiguous matches, even in storage.
// HP, loyalty, equipment and the battle assignment can change on the road.
func originalMMTarget(origin *Pet, bag *petBag) *Pet {
	if origin == nil || origin.Level != MaxLevel || origin.Trans != 0 || petIsMarefia(origin) {
		return nil
	}
	var match *Pet
	for _, p := range append(bag.Pets[:], bag.Pool...) {
		if p == nil || p.Owner != origin.Owner || p.TempNo != origin.TempNo || p.EnemyID != origin.EnemyID ||
			p.Level != origin.Level || p.Trans != origin.Trans || p.GetLevel != origin.GetLevel ||
			p.Vital != origin.Vital || p.Str != origin.Str || p.Tgh != origin.Tgh || p.Dex != origin.Dex ||
			p.Alloc != origin.Alloc || p.Rank != origin.Rank || !reflect.DeepEqual(p.Born, origin.Born) {
			continue
		}
		if match != nil {
			return nil
		}
		match = p
	}
	if !slices.Contains(bag.Pets[:], match) {
		return nil
	}
	return match
}

// The server accepts only the conservative singular setting. A synthetic
// control may also opt in to using a single batch of ordinary spare stones.
func enableMMReplayRemainder(w *World) {
	if os.Getenv("STONEAGE_AI_MM_BLESSING_RESIDUE") != "1" {
		return
	}
	w.EnableMMBlessingResidue()
	w.aiActors.mmReplayBatch = os.Getenv("STONEAGE_MM_TEST_RESIDUE") == "batch"
	w.aiActors.mmRecoverBlocked = os.Getenv("STONEAGE_MM_RECOVER_BLOCKED") == "1"
}
func TestOriginalMMTarget(t *testing.T) {
	origin := Pet{Owner: 1, Level: MaxLevel, TempNo: 1, Born: &[4]int{1, 2, 3, 4}}
	other, target := origin, origin
	other.Str++
	target.HP++
	bag := &petBag{Battle: 1}
	bag.Pets[1], bag.Pets[3] = &other, &target
	if originalMMTarget(&origin, bag) != &target {
		t.Fatal("selected by template or current battle slot")
	}
	bag.Pool = []*Pet{&origin}
	if originalMMTarget(&origin, bag) != nil {
		t.Fatal("ambiguous target")
	}
	bag.Pool = nil
	target.Owner++
	if originalMMTarget(&origin, bag) != nil {
		t.Fatal("changed owner")
	}
}

// TestMMBlessingReplay reads a separate copy of the natural MM79 result.
// Neither the role assignment nor any in-game resource is injected here.
func TestMMBlessingReplay(t *testing.T) {
	source := os.Getenv("STONEAGE_MM_SOURCE")
	if source == "" {
		t.Skip("isolated MM79 checkpoint and original paired control required")
	}
	controls, output := os.Getenv("STONEAGE_MILESTONE_CONTROLS"), os.Getenv("STONEAGE_MILESTONE_OUTPUT")
	if source != "baseline" && source != "checkpoint" || controls == "" || output == "" {
		t.Fatal("invalid cohort or missing controls/output")
	}
	read := func(path string) []byte {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var control aiActorSave
	if json.Unmarshal(read(filepath.Join(controls, source+".json")), &control) != nil ||
		control.Level != MaxLevel || control.Trans != 0 {
		t.Fatal("invalid original control")
	}
	raw := read(os.Getenv("STONEAGE_MM_CHECKPOINT"))
	positive := func(name string) int {
		n, err := strconv.Atoi(os.Getenv(name))
		if err != nil || n < 1 {
			t.Fatal("invalid", name)
		}
		return n
	}
	elapsed, seed, limit := positive("STONEAGE_MM_ELAPSED"), positive("STONEAGE_MM_REPLICA"), positive("STONEAGE_MM_WINDOW")
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	out, err := os.MkdirTemp(output, "issue-2570-mm-blessing-")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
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
		w.now = func() time.Time { return time.Unix(1800000000+int64(elapsed), 0).UTC().Add(time.Since(start)) }
		w.started = w.now()
		w.rnd = rand.New(rand.NewPCG(2570, uint64(seed)))
		w.Rules.ExpRate, w.Rules.BattleGold = 3, 100
		w.UseAIDialogue(t.Context())
		w.RecordAIHistory = true
		if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableMMTrainingCampaign()
		enableMMReplayRemainder(w)
		if os.Getenv("STONEAGE_AI_MM_SURPLUS_CLEANUP") == "1" {
			w.EnableMMSurplusCleanup()
		}
		fmt.Printf("CONSENT necklaces=%t surplus=%t residue=%t batch=%t\n", w.aiActors.mmDiscardRejected, w.aiActors.mmDiscardSurplus, w.aiActors.mmUseResidualStones, w.aiActors.mmReplayBatch)
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
		w.LoadAssistJourneys(1)
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.startAIResident(p)
		e := p.entity
		if p.key != key || e == nil || e.char.ID != control.ID || e.char.Level != MaxLevel || e.char.Trans != 0 ||
			e.eventNow(71) || e.eventDone(48) || !w.petTransCheck(e) || kingGateIncomplete(e) {
			t.Fatal("invalid pre-blessing control")
		}
		_, m, why := journeyPet(e)
		if why != "" || m == nil || m.Level != 79 || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} ||
			m.TempNo != transPetRebel || m != w.marefia(e, 0) {
			t.Fatal("missing owned full-stone MM79")
		}
		original := w.selectedTrainingPair(&entity{pets: parsePets(control.Pets)})
		target := originalMMTarget(original.battle, e.pets)
		if original.level() != MaxLevel || target == nil || target.Owner != e.char.ID {
			t.Fatal("original battle pet absent or ambiguous")
		}
		if p.mmTarget != target || p.mmBinding == nil {
			t.Fatal("campaign failed to restore the original battle pet")
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done }()
		stamp := func(tag string, sec int) {
			c := e.char
			c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
			c.Items, c.Pets = residentSavedInventory(e).String(), e.pets.String()
			b, err := json.Marshal(w.aiActorSnapshot(e, c))
			path := filepath.Join(out, tag+".json")
			if err != nil || os.WriteFile(path, b, 0600) != nil {
				t.Error("snapshot", tag)
				return
			}
			var check aiActorSave
			disk, err := os.ReadFile(path)
			if err != nil || json.Unmarshal(disk, &check) != nil || !reflect.DeepEqual(check.Character, c) {
				t.Error("snapshot readback", tag)
			}
			fmt.Printf("MARK mm-6 %s s=%d lv=%d trans=%d petLv=%d petTrans=%d\n", tag, sec, c.Level, c.Trans, target.Level, target.Trans)
		}
		before, finished := false, false
		last := -1
		for sec := 0; sec <= limit; sec++ {
			if sec > 0 {
				time.Sleep(time.Second)
				synctest.Wait()
			}
			if w.Panics() != 0 || time.Since(start) != time.Duration(sec)*time.Second {
				t.Fatal("clock/world")
			}
			w.Do(func() {
				if p.entity != e || e.char.Level != MaxLevel || e.char.Trans != 0 || e.eventDone(48) ||
					!slices.Contains(e.pets.Pets[:], target) || target.Owner != e.char.ID || target.TempNo != original.battle.TempNo {
					t.Error("resident or designated pet changed")
					return
				}
				if target.Trans != 0 {
					if !before || target.Trans != 1 || target.Level != 1 || !e.eventNow(71) || e.floor != spiritKingFloor ||
						slices.ContainsFunc(e.pets.Pets[:], petIsMarefia) || slices.Contains(e.pets.Pool, m) {
						t.Error("unverified pet exchange")
						return
					}
					stamp("pet-trans", sec)
					finished = true
					return
				}
				if w.marefia(e, 0) != m || m.LimitLevel != 79 || m.Alloc != [4]int{50, 50, 50, 50} || e.eventNow(71) {
					t.Error("material changed before exchange")
					return
				}
				if !before && e.floor == spiritKingFloor && w.petAt(e, e.pets.Battle) == target {
					stamp("before-pet", sec)
					before = true
				}
				if last != e.floor || sec%300 == 0 || sec == limit {
					last = e.floor
					fmt.Printf("MM6 s=%d floor=%d goal=%s target=%t candidate=%t free=%d gold=%d advice=%s\n",
						sec, e.floor, p.goal, w.petAt(e, e.pets.Battle) == target, w.residentBlessingCandidate(e, p.resident.script) != nil, w.freeBagSlots(e), e.char.Gold, w.petBlessingAdvice(e))
				}
			})
			if t.Failed() || finished {
				return
			}
		}
		t.Fatal("no designated pet exchange within observation window")
	})
}
