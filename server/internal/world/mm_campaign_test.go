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
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestMMCampaign(t *testing.T) {
	dir := os.Getenv("STONEAGE_MILESTONE_CONTROLS")
	if dir == "" || os.Getenv("STONEAGE_MILESTONE_OUTPUT") == "" {
		t.Skip("isolated synthetic saves only")
	}
	for _, source := range []string{"baseline", "checkpoint"} {
		t.Run(source, func(t *testing.T) {
			for stage := 4; stage <= 4; stage++ {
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
					synctest.Test(t, func(t *testing.T) { runMMCampaign(t, g, source, stage, raw, out) })
				})
			}
		})
	}
}

// TestMMTraining replays one immutable, naturally earned post-claim checkpoint.
// Each process owns its database and output directory. The clock is advanced
// by the time already spent in both the leveling and the quest runs.
func TestMMTraining(t *testing.T) {
	path := os.Getenv("STONEAGE_MM_CHECKPOINT")
	if path == "" {
		t.Skip("isolated MM controls only")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	out, err := os.MkdirTemp(os.Getenv("STONEAGE_MILESTONE_OUTPUT"), "issue-2570-mm-")
	if err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) { runMMCampaign(t, g, "mm", 5, raw, out) })
}

func runMMCampaign(t *testing.T, g *data.Game, source string, stage int, raw []byte, out string) {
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
	seed := uint64(1)
	if v := os.Getenv("STONEAGE_MM_REPLICA"); v != "" {
		seed, err = strconv.ParseUint(v, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
	}
	if stage == 5 {
		elapsed, err = strconv.Atoi(os.Getenv("STONEAGE_MM_ELAPSED"))
		if err != nil || elapsed < 1 {
			t.Fatal("invalid elapsed time")
		}
		seed, err = strconv.ParseUint(os.Getenv("STONEAGE_MM_REPLICA"), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
	}
	fmt.Printf("ORIGIN %s-%d elapsed=%d\n", source, stage, elapsed)
	w.now = func() time.Time { return time.Unix(1800000000+int64(elapsed), 0).UTC().Add(time.Since(start)) }
	w.started = w.now()
	w.rnd = rand.New(rand.NewPCG(2570, seed))
	w.Rules.ExpRate = 3
	w.Rules.BattleGold = 100
	if w.Rules.EncounterRate != 1 || w.Rules.DropRate != 1 {
		t.Fatal("encounter/drop rates changed")
	}
	w.UseAIDialogue(t.Context())
	w.RecordAIHistory = true
	count := 1
	if stage == 4 {
		other := "checkpoint"
		if source == "checkpoint" {
			other = "baseline"
		}
		data, err := os.ReadFile(filepath.Join(os.Getenv("STONEAGE_MILESTONE_CONTROLS"), other+".json"))
		if err != nil {
			t.Fatal(err)
		}
		var helper aiActorSave
		if json.Unmarshal(data, &helper) != nil || helper.Level != 140 || helper.Trans != 0 {
			t.Fatal("invalid partner")
		}
		// Both controls are from the same resident slot. Scope the other
		// actor and its own pets to the other campaign roster key.
		pets := parsePets(helper.Pets)
		for _, pet := range append(pets.Pets[:], pets.Pool...) {
			if pet != nil && pet.Owner == helper.ID {
				pet.Owner += 2
			}
		}
		helper.ID += 2
		helper.Pets = pets.String()
		raw, err := json.Marshal(helper)
		if err != nil {
			t.Fatal(err)
		}
		if err = db.PutKV(t.Context(), "ai-player:v1:1:shell", string(raw)); err != nil {
			t.Fatal(err)
		}
		count += 2
	}
	if err = w.LoadUnifiedAIActors(t.Context(), 1, count); err != nil {
		t.Fatal(err)
	}
	if stage == 4 {
		// Only reef and shell are campaign participants. Exclude the unrelated tide profile.
		roster := w.aiActors.profiles
		w.aiActors.profiles = append(roster[:aiCompanionProfiles+1], roster[aiCompanionProfiles+2])
	}
	w.EnableAIResidentExpeditions()
	w.EnableFixedResidentLevelingCampaign()
	w.EnableMMTrainingCampaign()
	if stage == 4 {
		enableMMReplayRemainder(w)
	} else if stage == 5 && os.Getenv("STONEAGE_MM_CHECKPOINT") != "" && os.Getenv("STONEAGE_MM_RECOVER_BLOCKED") == "1" {
		enableMMReplayRemainder(w)
		w.aiActors.mmRecoverBlocked = w.aiActors.mmReplayBatch
	}
	if os.Getenv("STONEAGE_AI_MM_REJECTED_NECKLACE_CLEANUP") == "1" {
		w.EnableMMRejectedNecklaceCleanup()
	}
	if os.Getenv("STONEAGE_AI_MM_SURPLUS_CLEANUP") == "1" {
		w.EnableMMSurplusCleanup()
	}
	fmt.Printf("CONSENT necklaces=%t surplus=%t residue=%t batch=%t recover=%t\n", w.aiActors.mmDiscardRejected, w.aiActors.mmDiscardSurplus, w.aiActors.mmUseResidualStones, w.aiActors.mmReplayBatch, w.aiActors.mmRecoverBlocked)
	if _, err = w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	w.LoadAssistJourneys(1)
	p := w.aiActors.profiles[aiCompanionProfiles]
	if p.key != key || p.char.Level != 140 || p.char.Trans != 0 {
		t.Fatal("wrong control")
	}
	w.startAIResident(p)
	if stage == 4 {
		other := w.aiActors.profiles[aiCompanionProfiles+1]
		w.startAIResident(other)
		if other.entity == nil || other.char.ID != p.char.ID+2 || w.selectedTrainingPair(other.entity).level() != MaxLevel {
			t.Fatal("invalid partner placement")
		}
	}
	e := p.entity
	var trainee *Pet
	if stage == 5 {
		if e == nil || !e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || !w.hasItem(e, 19624) || kingGateIncomplete(e) {
			t.Fatal("missing MM prerequisites")
		}
		_, pet, why := journeyPet(e)
		trainee = pet
		if pet == nil || why != "" || pet.Owner != e.char.ID || pet.TempNo != transPetRebel || pet.Away {
			t.Fatal("no owned MM")
		}
	} else if e == nil || w.selectedTrainingPair(e).level() != 140 || e.eventDone(4) {
		t.Fatal("initial formation or quest state")
	}
	pair := w.selectedTrainingPair(e)
	if stage == 4 && (p.mmTarget != pair.battle || p.mmBinding == nil) {
		t.Fatal("original battle pet was not bound during startup")
	}
	p.mmCareOnly = stage == 5
	p.mmPracticeOnly = stage == 5 && os.Getenv("STONEAGE_MM_GROUP") == "A"
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()
	markers := map[string]bool{}
	originGold := e.char.Gold
	var used int
	var flown, nonFlight [40]int
	var flights, other int
	lastFloor := e.floor
	var mined [4]int
	var prev [44]int
	var observed, carriers, rolls, escaped, assigned [4]int
	var battleSeen *fight
	lastHunt := -1
	// Only sample battles already underway. These counters never inform
	// decisions. Battles shorter than the one-second sample can be missed.
	observe := func() {
		if battleSeen == e.fight {
			return
		}
		if lastHunt >= 0 && battleSeen != nil {
			if player := battleSeen.b.F[battleSeen.slot]; player != nil {
				if player.Escaped {
					escaped[lastHunt]++
				}
				for _, item := range player.Loot {
					if item == 19625+lastHunt {
						assigned[lastHunt]++
					}
				}
			}
		}
		battleSeen, lastHunt = e.fight, -1
		if battleSeen == nil || battleSeen.b == nil {
			return
		}
		for _, h := range mmHunts {
			if e.floor != h.Floor || e.x != h.X || e.y != h.Y {
				continue
			}
			i := h.Item - 19625
			lastHunt = i
			observed[i]++
			for _, foe := range battleSeen.b.F {
				if foe == nil || !foe.Enemy() || foe.Seed == nil || foe.Seed.EnemyID != h.Enemy {
					continue
				}
				carriers[i]++
				for _, id := range foe.Drops {
					if id == h.Item {
						rolls[i]++
					}
				}
			}
			break
		}
	}
	// Count only observed returns, grouped by hunting floor and decision.
	recalls := map[string]int{}
	sample := func() {
		if lastFloor != e.floor && (e.floor == fishingVillage || e.floor == fishingElderHouse) && strings.HasPrefix(p.goal, mmRecallLabel) {
			for _, h := range MarefiaStoneReferences() {
				if h.Floor == lastFloor {
					recalls[fmt.Sprintf("%d-%s", lastFloor, strings.TrimPrefix(p.goal, mmRecallLabel))]++
					break
				}
			}
		}
		var counts [44]int
		for _, it := range e.inv {
			if it == nil {
				continue
			}
			if it.ID >= 13040 && it.ID < 13080 {
				counts[it.ID-13040] += it.count()
			}
			if it.ID >= 19625 && it.ID <= 19628 {
				counts[40+it.ID-19625] += it.count()
			}
		}
		for i := 0; i < 40; i++ {
			if n := prev[i] - counts[i]; n > 0 {
				used += n
				if e.floor != lastFloor {
					flown[i] += n
					flights += n
				} else {
					nonFlight[i] += n
					other += n
				}
			}
		}
		for i := 0; i < 4; i++ {
			mined[i] += max(0, counts[40+i]-prev[40+i])
		}
		lastFloor = e.floor
		prev = counts
	}
	sample()
	mined = [4]int{}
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
		if tag == "mm" && (!markers["four"] || !e.eventDone(69) || !w.hasItem(e, 19624)) {
			t.Error("incomplete grandmother handoff")
		}
		fmt.Printf("COST s=%d net=%d featherOut=%d deaths=%d stonesIn=%v\n", int(time.Since(start).Seconds()), e.char.Gold-originGold, used, p.mmDeaths, mined)
		fmt.Printf("MARK %s-%d %s s=%d lv=%d trans=%d\n", source, stage, tag, int(time.Since(start).Seconds()), c.Level, c.Trans)
	}
	last := ""
	lastProgress, lastMM, lastCap := 0, 0, 0
	var lastAlloc, lastMined [4]int
	limit := 210000
	if stage == 4 {
		limit = 2400000
		if os.Getenv("STONEAGE_MM_GROUP") == "claim" {
			limit = 50000
		}
	}
	if stage == 5 {
		limit, err = strconv.Atoi(os.Getenv("STONEAGE_MM_WINDOW"))
		if err != nil || limit < 1 {
			t.Fatal("invalid training window")
		}
	}
	defer func() {
		// Count occupied slots, not piles. Only these isolated fixtures
		// expose aggregate item types and progress at a failed handoff.
		if t.Failed() && e.inv != nil {
			bag, pool := map[int]int{}, map[int]int{}
			for _, it := range e.inv[data.EquipSlots:] {
				if it != nil {
					bag[it.ID]++
				}
			}
			for _, it := range parsePool(e.char.Pool) {
				if it != nil {
					pool[it.ID]++
				}
			}
			if _, m, _ := journeyPet(e); m != nil {
				fmt.Printf("STALL level=%d exp=%d free=%d hpDoses=%d bag=%v pool=%v\n",
					m.Level, m.Exp, w.freeBagSlots(e), w.kelDoses(e), bag, pool)
			}
		}
		fmt.Printf("SAMPLE battles=%v carriers=%v rolled=%v escaped=%v assigned=%v\n", observed, carriers, rolls, escaped, assigned)
		fmt.Printf("RECALL %v\n", recalls)
		fmt.Printf("TRAVEL flights=%d other=%d byID=%v otherByID=%v\n", flights, other, flown, nonFlight)
		fmt.Printf("OUTCOME net=%d featherOut=%d deaths=%d stonesIn=%v alloc=%v\n", e.char.Gold-originGold, used, p.mmDeaths, mined, lastAlloc)
	}()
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
			sample()
			observe()
			if p.entity != e {
				t.Error("resident changed")
				end = true
				return
			}
			r := p.resident
			if stage == 5 && (!slices.Contains(e.pets.Pets[:], trainee) || trainee.Owner != e.char.ID || trainee.Away) {
				t.Error("original trainee missing or transferred")
				return
			}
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
			if stage == 4 && pair.battle.Trans == 1 {
				if !markers["before-pet"] || !markers["mm79"] || pair.battle.Level != 1 || !e.eventNow(71) ||
					e.char.Trans != 0 || e.char.Level != MaxLevel || e.eventDone(48) || e.floor != spiritKingFloor ||
					!slices.Contains(e.pets.Pets[:], pair.battle) || pair.battle.Owner != e.char.ID || slices.ContainsFunc(e.pets.Pets[:], petIsMarefia) || slices.ContainsFunc(e.pets.Pool, petIsMarefia) {
					t.Error("unverified pet rebirth")
				}
				stamp("pet-trans")
			}
			if e.floor == spiritKingFloor && e.char.Trans == 0 && caves == 4 {
				if stage == 4 && !markers["pet-trans"] {
					stamp("before-pet")
				} else {
					stamp("before")
				}
			}
			if stage == 4 && e.char.Trans > 0 && !markers["pet-trans"] {
				t.Error("premature rebirth")
			}
			if e.char.Trans > 0 {
				stamp("after")
			}
			mm := 0
			for _, pet := range e.pets.Pets {
				if e.eventDone(70) && pet != nil && pet.TempNo == transPetRebel && pet.Owner == e.char.ID {
					mm = pet.Level
					if mm != lastMM || pet.LimitLevel != lastCap || pet.Alloc != lastAlloc || mined != lastMined {
						lastMined = mined
						lastAlloc = pet.Alloc
						lastMM, lastCap, lastProgress = mm, pet.LimitLevel, sec
					}
					if sec-lastProgress > 50000 || p.mmPracticeOnly && sec-lastProgress > 18000 {
						t.Errorf("no MM growth for %d world seconds at %d/%d, %s", sec-lastProgress, mm, pet.LimitLevel, last)
						return
					}
					if !p.mmPracticeOnly && mm >= 74 && pet.Alloc != [4]int{50, 50, 50, 50} {
						t.Error("missed stone deadline")
					}
					if !markers["mm"] && stage == 4 && mm != 1 {
						t.Error("not a newborn MM")
					}
					stamp("mm")
					if p.mmPracticeOnly && mm == 79 && pet == trainee && pet.HP > 0 && !pet.Away {
						stamp("level-only-79")
					}
					if mm >= 70 && mm < 74 {
						for idx, v := range pet.Alloc {
							if v >= 30 && v < 50 && v%5 == 0 && !e.busy() && e.floor == fishingVillage {
								stamp(fmt.Sprintf("stone-%d-at-%d", idx, v))
							}
							if v == 50 {
								stamp(fmt.Sprintf("stone-%d-full", idx))
							}
						}
					}
					if mm == 70 && pet.Alloc == [4]int{50, 50, 50, 50} {
						stamp("stage-70-full")
					}
					if mm == pet.LimitLevel || mm == 75 && pet.LimitLevel == 79 || mm%5 == 0 && mm+5 == pet.LimitLevel {
						stamp(fmt.Sprintf("stage-%d-%d", mm, pet.LimitLevel))
					}
					if (stage != 5 || pet == trainee) && mm == 79 && pet.LimitLevel == 79 && pet.HP > 0 && !pet.Away && pet.Alloc == [4]int{50, 50, 50, 50} {
						stamp("mm79")
					}
				}
			}
			id := ""
			if r.script != nil {
				id = r.script.script.ID
			}
			if e.assistTask != nil {
				id, _ = e.assistTask.identity()
			}
			key := fmt.Sprintf("f=%d run=%s goal=%s done=%t/%d t=%d lv=%d mm=%d", e.floor, id, p.goal, e.eventDone(4), caves, e.char.Trans, e.char.Level, mm)
			end = markers["pet-trans"] || os.Getenv("STONEAGE_MM_GROUP") == "claim" && markers["mm"]
			if stage == 5 {
				end = markers["mm79"] || markers["level-only-79"]
				if e.char.Trans != 0 {
					t.Error("unexpected rebirth")
				}
			}
			if stage == 4 && !markers["mm"] && sec >= 70000 {
				t.Error("no MM within the initial acquisition window", last)
				return
			}
			if stage == 4 && markers["mm79"] && !markers["pet-trans"] && sec-lastProgress > 50000 {
				t.Error("no blessing after the verified MM79 checkpoint", last)
				return
			}
			if stage == 4 && mm == 0 && sec%600 == 0 {
				other := w.aiActors.profiles[aiCompanionProfiles+1].entity
				if other != nil {
					if n := w.shinzoNPC(30605); n != nil && e.floor == 30605 && other.floor == 30605 {
						for _, x := range []*entity{e, other} {
							o := other
							if x == other {
								o = e
							}
							rr := x.aiActor.resident
							hp, mp := w.maxHPMP(x)
							fmt.Printf("PAIR %d %d/%d mp%d/%d reason=%v pot=%d party=%t busy=%t eligible=%t risk=%s hold=%t%t%t%t%t\n", sec, x.char.HP, hp, x.char.MP, mp, w.encounterHPReason(x, 75), w.kelDoses(x), w.partyCandidate(o, x) == x, w.npcEnemyBusy(n), w.npcEnemyCheck(x, n.npc.Arg), w.guardAttackRisk(x, n, n.name), x.busy(), x.window != nil, x.assistTask != nil, rr.sharedAssist != nil, rr.script != nil)
						}
					}
					fmt.Printf("CLAIM s=%d %s xy=%d,%d health=%d mp=%d slot=%d 69=%t/%t 70=%t bead=%t jade=%t party=%t peer=%d/%d,%d %s 69=%t/%t 70=%t bead=%t jade=%t party=%t\n", sec, key, e.x, e.y, e.char.HP, e.char.MP, w.freeBagSlots(e), e.eventNow(69), e.eventDone(69), e.eventNow(70), w.hasItem(e, 19622), w.hasItem(e, 19623), e.party != nil, other.floor, other.x, other.y, other.aiActor.goal, other.eventNow(69), other.eventDone(69), other.eventNow(70), w.hasItem(other, 19622), w.hasItem(other, 19623), other.party != nil)
				}
			}
			if mm > 0 {
				if sec%300 == 0 || end || sec == limit || stage == 5 && sec < 180 && sec%3 == 0 {
					_, m, why := journeyPet(e)
					if m != nil {
						_, leg := w.residentMarefiaLeg(e)
						if m.Level >= 70 && w.needsCampaignStones(e, m) {
							h := w.stoneCampaignTarget(e, m)
							if area := w.game.Battle.AreaAt(h.Floor, h.X, h.Y); area != nil {
								now := w.now()
								last := r.scriptExperience[h.Script]
								if sec%1500 == 0 {
									fmt.Printf("SAMPLE s=%d battles=%v carriers=%v rolled=%v escaped=%v assigned=%v in=%v\n", sec, observed, carriers, rolls, escaped, assigned, mined)
								}
								fmt.Printf("HUNT s=%d hold=%t%t%t%t%t%t%t deaths=%d in=%v\n", sec, now.Before(r.nextScriptTrial), r.lastScript == h.Script && now.Before(r.lastScriptUntil), !last.Useful && now.Before(last.Until), w.residentScriptOnHold(h.Script, h.start), w.stonePetRest(e, area), w.residentDownBlocked(e, area.Index), w.residentTrainingAreaDanger(e, area, r.training.known[area.Index]), p.mmDeaths, mined)
							}
						}
						fmt.Printf("TEAM s=%d hp=%d/%d loyal=%d holder=%d trainee=%d ford=%d dana=%d heal=%d mp=%d trip=%s retr=%t rest=%t route=%s\n", sec, m.HP, w.petMaxHP(m), w.petLoyalty(e, m), e.pets.Battle, slices.Index(e.pets.Pets[:], m), w.countItem(e, 13065), w.countItem(e, 13067), w.kelDoses(e), w.residentRecoverySlot(e, false, false), w.residentTripCommitment(e), r.returning, r.defeats > 0, r.nativeRouteID)
						fmt.Printf("MM s=%d %s cap=%d alloc=%v xy=%d,%d hp=%d mp=%d free=%d pot=%d gold=%d leg=%s block=%s\n", sec, key, m.LimitLevel, m.Alloc, e.x, e.y, e.char.HP, e.char.MP, w.freeBagSlots(e), w.kelDoses(e), e.char.Gold, leg, why)
					}
				}
			}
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
