package world

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// Synthetic careers only. Exercise the real ride gate, never give a
// growth bonus, quest unlock, extra money or pet experience after starting.
type trainingBuild struct {
	stats, elements [4]int
	gear            []int
}

var trainingBuilds = []trainingBuild{
	{[4]int{76, 145, 150, 80}, [4]int{5, 5, 0, 0}, []int{1948, 1944, 1950}},
	{[4]int{110, 150, 95, 96}, [4]int{0, 0, 6, 4}, []int{1948, 1944}},
	{[4]int{90, 125, 95, 141}, [4]int{0, 5, 5, 0}, []int{1944, 1950}},
}

func drawTrainingPair(t *testing.T, w *World, e *entity) trainingPair {
	t.Helper()
	var mounts, fighters []*Pet
	var ids []int
	for id, en := range w.game.Battle.Enemies {
		temp := w.game.Battle.Temps[en.TempNo]
		if id > 0 && en.LvMin <= 1 && en.LvMax >= 1 && temp != nil && w.mountSprite(e, temp.Image) != 0 {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	seen := map[int]bool{}
	for _, id := range ids {
		en := w.game.Battle.Enemies[id]
		if seen[en.TempNo] {
			continue
		}
		seen[en.TempNo] = true
		p := w.residentLevelOnePet(en, e.char.ID)
		if p.Level == 1 && petMaxLevel(p) == MaxLevel && w.rideInfo(e, p) == "ok" {
			mounts = append(mounts, p)
		}
	}
	for _, o := range w.residentPetCatalog().offers {
		if o.enemy == nil || o.template == stoneExperiencePet {
			continue
		}
		p := w.residentLevelOnePet(o.enemy, e.char.ID)
		if p.Level != 1 || petMaxLevel(p) < MaxLevel || p.EventPet || residentKeepsMarefia(p) {
			continue
		}
		fighters = append(fighters, p)
	}
	if len(mounts) == 0 {
		t.Error("no rideable mount", len(fighters), e.char.Sprite, learnRide(e), w.stats(e).Charm)
		return trainingPair{}
	}
	a := mounts[w.rnd.IntN(len(mounts))]
	w.rnd.Shuffle(len(fighters), func(i, j int) { fighters[i], fighters[j] = fighters[j], fighters[i] })
	for _, b := range fighters {
		if a.TempNo == b.TempNo {
			continue
		}
		e.pets.Pets[0], e.pets.Pets[1] = a, b
		if !w.requestPetRide(e, 0) || !w.requestPetState(e, 1, "battle") {
			t.Error("invalid formation")
			return trainingPair{}
		}
		return trainingPair{a, b}
	}
	t.Error("no distinct battle pet")
	return trainingPair{}
}

func TestDualPetTraining(t *testing.T)            { runPetCareers(t, 3, 140) }
func TestAcceleratedDualPetTraining(t *testing.T) { runPetCareers(t, 300, 140) }

// Exercise the ordinary rate across multiple changes of camp before the long run.
func TestDualPetFirstZones(t *testing.T)                 { runPetCareers(t, 3, 98) }
func runPetCareers(t *testing.T, rate float64, goal int) { runTrainingHousehold(t, rate, goal, false) }
func TestTrioCareer(t *testing.T)                        { runTrainingHousehold(t, 3, 140, true) }
func TestTrioOpening(t *testing.T)                       { runTrainingHousehold(t, 3, 25, true) }

func runTrainingHousehold(t *testing.T, rate float64, goal int, trio bool) {
	if os.Getenv("STONEAGE_TRAINING_CAREER") != "1" {
		t.Skip("opt-in dual pet career")
	}
	for i, b := range trainingBuilds {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
			if err != nil {
				t.Fatal(err)
			}
			if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
				t.Fatal(err)
			}
			synctest.Test(t, func(t *testing.T) {
				db, err := store.OpenSQLite(":memory:")
				if err != nil {
					t.Fatal(err)
				}
				defer db.Close()
				w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
				defer close(w.saves)
				defer close(w.fam.saves)
				start := time.Now()
				w.now = func() time.Time { return time.Unix(1800000000, 0).UTC().Add(time.Since(start)) }
				w.started = w.now()
				w.rnd = rand.New(rand.NewPCG(2567, uint64(1+i)))
				w.Rules.ExpRate = rate
				w.Rules.BattleGold = 100
				w.UseAIDialogue(t.Context())
				w.RecordAIHistory = true
				if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				var actor *aiActorProfile
				for _, p := range w.aiActors.profiles {
					if p.resident != nil {
						actor = p
						break
					}
				}
				if actor == nil {
					t.Fatal("no resident")
				}
				c := &actor.char
				c.Sprite = []int{100080, 100000, 100040}[i]
				if trio {
					c.Hometown, c.Elder, c.Charm = 1, -1, 100
					b.gear = nil
					if c.Level != 1 {
						t.Fatal("not a fresh resident")
					}
				} else {
					c.Hometown, c.Elder, c.Level, c.Charm, c.Gold = 1, -1, 140, 100, 500000
					c.Vital, c.Str, c.Tgh, c.Dex = b.stats[0], b.stats[1], b.stats[2], b.stats[3]
					c.Earth, c.Water, c.Fire, c.Wind = b.elements[0], b.elements[1], b.elements[2], b.elements[3]
				}
				w.startAIResident(actor)
				e := actor.entity
				if e == nil {
					t.Fatal("missing resident")
				}
				e.pets = &petBag{Ride: -1, Battle: -1}
				for _, id := range b.gear {
					def := w.game.Items[id]
					slot := data.EquipSlot(def.Type)
					it := w.newItem(def)
					if err := w.canEquip(e, it, slot); err != nil {
						t.Fatal(err)
					}
					e.inv[slot] = it
				}
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pair := drawTrainingPair(t, w, e)
				if pair.level() != 1 {
					t.Fatal("invalid draw")
				}
				a, bp := pair.ride, pair.battle
				fmt.Printf("PAIR build=%d rate=%.0f templates=%d/%d levels=%d/%d share=%v stats=%v gear=%v\n", i, rate, a.TempNo, bp.TempNo, a.Level, bp.Level, w.Rules.ShareExp, [4]int{e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex}, b.gear)
				if trio {
					fmt.Printf("START level=%d gold=%d floor=%d ride=%d %d\n", e.char.Level, e.char.Gold, e.floor, w.petLoyalty(e, a), a.ModAI)
					for _, bid := range w.rankResidentActions(e, w.residentDecisionState(e)) {
						if bid.Goal == "" {
							continue
						}
						fmt.Printf("OFFER %s %s %.1f\n", bid.Goal, bid.Script, bid.Rate)
					}
				} else if !w.startResidentPetTraining(e) {
					_, why := w.trainingCampaignPlan(e, residentTrainingDestination{campaign: true, petPair: true})
					t.Fatal("start", why)
				}
				task := e.assistTask
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				go func() { defer close(done); w.Run(ctx) }()
				defer func() { cancel(); <-done }()
				var retained store.Character
				var at time.Time
				path := fmt.Sprintf("dual-pets-%d.json", i)
				if trio {
					path = fmt.Sprintf("trio-%d.json", i)
				}
				last, level, xp := 0, 0, 0
				for sec := 15; ; sec += 15 {
					time.Sleep(15 * time.Second)
					synctest.Wait()
					if w.Panics() != 0 || time.Since(start) != time.Duration(sec)*time.Second {
						t.Fatal("clock/world error")
					}
					var end, ok bool
					w.Do(func() {
						if task == nil {
							if e.assistTask != nil && e.assistTask.training != nil && e.assistTask.training.destination.trio {
								task = e.assistTask
								fmt.Printf("EVENT autonomous start %d\n", sec)
							} else {
								if sec%300 == 0 || sec == 15 {
									fmt.Printf("EVENT wait=%d floor=%d lv=%d ride=%d battle=%d goal=%s\n", sec, e.floor, e.char.Level, e.pets.Ride, e.pets.Battle, actor.resident.intent.Goal)
								}
								end = sec >= 3600
								return
							}
						}
						tr := task.training
						slow := a
						if bp.Level < a.Level {
							slow = bp
						}
						current, experience := slow.Level, slow.Exp
						if trio && e.char.Level < current {
							current, experience = e.char.Level, e.char.Exp
						}
						if current != level || experience != xp || w.now().Before(tr.checkAgain) {
							last = sec
						}
						end = task.state != "running" || e.assistTask != task || sec-last > 3600
						ok = task.state == "done" && a.Level == 140 && bp.Level == 140 && w.selectedTrainingPair(e) == pair && e.char.Level == 140 && !e.eventDone(4) && tr.wins > 0
						if goal < 140 && !end && current >= goal && pair == w.selectedTrainingPair(e) {
							end, ok = true, true
						}
						if end || level != current || sec%86400 == 0 {
							if trio {
								fmt.Printf("STEP i=%d s=%d lv=%d xp=%d battles=%d gold=%d slots=%d potions=%d\n", i, sec, e.char.Level, e.char.Exp, w.battleSeq, e.char.Gold, w.freeBagSlots(e), trainingBottles(w, e))
							}
							fmt.Printf("PETS i=%d s=%d lv=%d/%d xp=%d/%d hp=%d/%d loyal=%d/%d charm=%d money=%d wins=%d care=%d area=%d state=%s %s\n", i, sec, a.Level, bp.Level, a.Exp, bp.Exp, a.HP, bp.HP, w.petLoyalty(e, a), w.petLoyalty(e, bp), e.char.Charm, e.char.Gold, tr.wins, tr.visits, tr.area, task.state, task.detail)
						}
						level, xp = current, experience
						if trio && (end || level != current || sec%86400 == 0) {
							s := tr.session
							fmt.Printf("LEDGER s=%d lv=%d xp=%v credit=%d fees=%d escapes=%d losses=%d falls=%d petDown=%d free=%d paid=%d capped=%d\n", sec, current, s.xp, s.earned, s.fees, s.escapes, s.losses, s.falls, s.petDown, s.freeVisits, s.paidVisits, s.capped)
						}
						if end && !ok {
							for _, stop := range trainingTransportStops[13:] {
								area := w.trainingTransportArea(stop)
								sample := actor.resident.training.known[stop.encounter]
								fmt.Printf("ZONE id=%d mob=%d safe=%v danger=%v down=%v shared=%v gain=%v wait=%v unsafe=%v\n", stop.encounter, w.residentAreaMonsterLevel(e, area), w.residentTrainingSpotSafe(e, area), w.residentTrainingAreaDanger(e, area, sample), w.residentDownBlocked(e, stop.encounter), w.residentSharedTrainingDanger(e, stop.encounter), w.trainingYieldAtLevel(e, area, current, 20, 1, 2), tr.checkAgain.Sub(w.now()), sample.UnsafeUntil.Sub(w.now()))
							}
							fmt.Printf("EVENT slots=%d/%d floor=%d clinic=%v battles=%d\n", e.pets.Ride, e.pets.Battle, e.floor, tr.clinic, w.battleSeq)
							for _, ev := range actor.history[max(0, len(actor.history)-5):] {
								fmt.Printf("EVENT %s %s\n", ev.Kind, ev.Text)
							}
						}
						if end && ok && goal == 140 && os.Getenv("STONEAGE_KEEP_PETS") == "1" {
							c := e.char
							c.Floor, c.X, c.Y, c.Dir = e.floor, e.x, e.y, e.dir
							c.Items, c.Pets = residentSavedInventory(e).String(), e.pets.String()
							retained, at = c, w.now()
							f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
							if err != nil {
								t.Error(err)
								return
							}
							if err := json.NewEncoder(f).Encode(w.aiActorSnapshot(e, c)); err != nil {
								t.Error(err)
							}
							if err := f.Close(); err != nil {
								t.Error(err)
							}
						}
					})
					if end {
						if !ok {
							t.Fatal("original pair did not finish")
						}
						if !at.IsZero() {
							checkPetContinuation(t, g, actor.key, path, retained, at)
						}
						break
					}
				}
			})
		})
	}
}

// Use a new, empty database and the real login path. Slots are private to
// each scenario. Only synthetic opt-in runs can create these files.
func checkPetContinuation(t *testing.T, g *data.Game, key, path string, expected store.Character, now time.Time) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.PutKV(t.Context(), key, string(raw)); err != nil {
		t.Fatal(err)
	}
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	defer close(w.saves)
	defer close(w.fam.saves)
	w.now = func() time.Time { return now }
	if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	p := w.aiActors.profiles[aiCompanionProfiles]
	w.startAIResident(p)
	e := p.entity
	if e == nil || e.char.Level != 140 || e.char.Gold != expected.Gold || e.char.Charm != expected.Charm || e.char.Vital != expected.Vital || e.char.Str != expected.Str || e.char.Tgh != expected.Tgh || e.char.Dex != expected.Dex || residentSavedInventory(e).String() != expected.Items {
		t.Fatal("character or kit changed after login")
	}
	before := parsePets(expected.Pets)
	for _, slot := range []int{before.Ride, before.Battle} {
		prev, next := before.Pets[slot], w.petAt(e, slot)
		if next == nil || next.Level != 140 || next.TempNo != prev.TempNo || next.Owner != prev.Owner || next.Exp != prev.Exp || next.HP != prev.HP || next.VariableAI != prev.VariableAI {
			t.Fatal("pet changed after login", slot)
		}
	}
	if e.pets.Ride != before.Ride || e.pets.Battle != before.Battle {
		t.Fatal("role changed after login")
	}
	t.Log("dual pet save and fresh login verified")
}
