//go:build resident_replay

package world

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"sa/server/internal/data"
	"sa/server/internal/store"
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// Only an isolated, synthetic world may wait synchronously for a model.
// The pipe accepts a finite vocabulary, never coordinates, files or Go code.
type careerRun struct {
	w                                                            *World
	p                                                            *aiActorProfile
	active, receipt                                              string
	seen, missed, awards, starts, rejects, ticks, holds, scripts int
	proof                                                        replayEvidence
	paid                                                         bool
}

func (c *careerRun) step(e *entity) {
	w, r := c.w, e.aiActor.resident
	c.ticks++
	if r.sharedAssist != nil {
		run := r.sharedAssist
		if w.stepResidentSharedAssist(e) {
			return
		}
		c.receipt = string(run.lastResult.State) + " " + run.lastResult.Detail
		c.active = ""
		return
	}
	if r.script != nil {
		w.stepResidentScript(e)
		if r.script == nil {
			c.active = ""
			c.receipt = "脚本已停止，查看是否有断点"
		}
		return
	}
	if e.assistTask != nil || e.busy() || e.party != nil || c.p.owner != nil || residentHasFreight(e) {
		return
	}
	switch c.active {
	case "forage":
		if !w.forageResidentMeat(e) && !w.stepResidentEmergencyForage(e) {
			c.active, c.receipt = "", "不符合采猎条件"
		}
	case "market":
		if e.floor == r.circuit.clinicFloor {
			w.walkAIResident(e, r.circuit.leaveClinic[r.doorOffset])
			return
		}
		if e.floor == fishingOutskirts {
			w.returnResidentForTraining(e)
			return
		}
		if e.floor == r.circuit.marketFloor {
			if w.residentClinicBeforeMarket(e) {
				c.active, c.receipt = "", "售货前须先治疗"
				return
			}
			if w.sellResidentHomeSupply(e) || w.sellResidentJunk(e) {
				c.receipt = "售货成交"
				return
			}
			shop := w.residentCounterSupply(e, false).shop
			if shop == nil {
				shop = w.residentJunkOffer(e, e.floor, false).shop
			}
			if shop != nil {
				w.walkAIResident(e, residentCounter(shop))
				return
			}
			c.active = ""
			if c.receipt != "售货成交" {
				c.receipt = "没有可出售的余货"
			}
			return
		}
		door := r.circuit.enterMarket[r.doorOffset]
		offer := w.residentMeatOffer(e, r.circuit.marketFloor, false)
		if offer.shop == nil {
			offer = w.residentJunkOffer(e, r.circuit.marketFloor, false)
		}
		if e.floor != r.circuit.villageFloor || door.exitFloor != r.circuit.marketFloor || w.residentClinicBeforeMarket(e) || !w.walkResidentSale(e, offer, door, 0) {
			c.active = ""
			c.receipt = "没有可成交的货物或当前不在本村"
		}
	case "return":
		if e.floor == fishingVillage || e.floor == fishingElderHouse {
			c.active = ""
			c.receipt = "已到村内"
			return
		}
		if e.floor == r.circuit.clinicFloor {
			w.walkAIResident(e, r.circuit.leaveClinic[r.doorOffset])
			return
		}
		if e.floor == r.circuit.marketFloor {
			w.walkAIResident(e, r.circuit.leaveMarket[r.doorOffset])
			return
		}
		w.returnResidentForTraining(e)
	}
}

func (c *careerRun) order(cmd string) string {
	w, e, r := c.w, c.p.entity, c.p.resident
	if cmd == "wait" {
		return "保持当前状态"
	}
	if cmd == "stop" {
		if e == nil || e.busy() || e.party != nil || c.p.owner != nil || r.scriptCheckpoint != nil || r.script != nil ||
			r.sharedAssist == nil || r.sharedAssist.task != e.assistTask || (c.active != "auto" && c.active != "stage") {
			return "忙或无可停的本人练级任务"
		}
		if !w.cancelResidentSharedAssist(e, r.sharedAssist, "本人停止练级") {
			return "未停止"
		}
		c.active = ""
		c.receipt = "已停止本次练级"
		return c.receipt
	}
	if cmd == "resume" && e != nil && !e.busy() && e.party == nil && c.p.owner == nil && !residentHasFreight(e) && r.script == nil && r.sharedAssist == nil && e.assistTask == nil {
		if !w.resumeResidentScript(e) {
			return "未恢复，断点无效或条件不足"
		}
		c.active, c.receipt = cmd, "已恢复"
		c.starts++
		return c.receipt
	}
	if e != nil && !e.busy() && e.party == nil && c.p.owner == nil && r.script == nil && r.scriptCheckpoint == nil && (cmd == "points" || cmd == "equip") {
		if cmd == "points" {
			if e.char.Points == 0 {
				return "未分配，当前没有剩余点数"
			}
			w.distributeResidentPoints(e, e.char.Points, e.char.Level)
			w.saveAIActor(e)
			return "已使用常规自动加点"
		}
		if r.sharedAssist != nil || e.assistTask != nil {
			return "忙，停止练级后才能调整阵容"
		}
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		return "已按正常资格检查战骑"
	}
	if e == nil || e.busy() || e.party != nil || e.assistTask != nil || r.sharedAssist != nil || r.script != nil || r.scriptCheckpoint != nil || c.p.owner != nil || residentHasFreight(e) {
		return "忙或有断点，不可抢占"
	}
	ok := false
	switch cmd {
	case "auto":
		ok = w.startResidentSharedAssist(e, trainingCampaignID, "渔村自动练级")
	case "stage":
		for i := range trainingTransportStops {
			f := trainingStage(i)
			if e.char.Level >= f.Level && e.char.Level < f.Until {
				ok = w.startResidentSharedAssist(e, f.ID, f.Title)
				break
			}
		}
	case "clinic":
		ok = w.startResidentClinicScript(e)
	case "market":
		ok = e.floor == r.circuit.marketFloor || e.floor == r.circuit.villageFloor || e.floor == r.circuit.clinicFloor || e.floor == fishingOutskirts
	case "forage":
		ok = w.forageResidentMeat(e) || w.stepResidentEmergencyForage(e)
	case "return":
		ok = e.floor != fishingVillage && e.floor != fishingElderHouse
	case "route":
		if pr, _ := w.residentScriptOffer(e, w.residentDecisionState(e)); pr != nil {
			ok = w.runResidentScoredAction(e, residentBid{Goal: "script", Script: pr.ID})
		}
	default:
		return "没有这个工具"
	}
	if !ok {
		return "未启动，检查地点、资格、资源或其他活动"
	}
	c.active = cmd
	c.starts++
	c.receipt = "已启动"
	return "已启动"
}

func (c *careerRun) sample() {
	r := c.p.resident
	if r.sharedAssist != nil {
		c.holds++
	}
	if r.script != nil {
		c.scripts++
	}
	for _, x := range c.p.history {
		if x.Seq <= c.seen {
			continue
		}
		c.missed += x.Seq - c.seen - 1
		c.seen = x.Seq
		c.proof.observe(x, &c.paid)
		if x.Kind == "石币流水" && x.Text == "战斗奖励" {
			c.awards += x.GoldDelta
		}
	}
}

// Count the autonomous planner entry as well as accepted rule and decision
// point selections. These overlapping counters are a zero check, not a KPI.
func (c *careerRun) nativeActivity() (plans, calls uint64) {
	r := c.w.aiActors
	plans = r.nativeSteps + r.ruleDecisions + r.modelDecisions + r.decisions.Decisions
	for _, v := range r.modelUsage.total {
		calls += v.Calls
	}
	return plans, calls
}

func (c *careerRun) checkController(hermes bool) error {
	plans, calls := c.nativeActivity()
	if c.w.aiActors.brain != nil || len(c.w.aiDialogues) != 0 || calls != 0 || (c.w.aiActors.pilot != nil) != hermes || (hermes && plans != 0) {
		return fmt.Errorf("unexpected native controller (planning markers %d, model calls %d)", plans, calls)
	}
	return nil
}

func TestHermesControllerGuard(t *testing.T) {
	r := &aiActorRoster{pilot: func(*entity) {}}
	c := careerRun{w: &World{aiActors: r}}
	if err := c.checkController(true); err != nil {
		t.Fatal(err)
	}
	c.w.stepAIResident(nil) // must be blocked before touching the entity
	if c.checkController(true) == nil {
		t.Fatal("planner bypass went unnoticed")
	}
	r.nativeSteps = 0
	r.decisions.Decisions++
	if c.checkController(true) == nil {
		t.Fatal("decision point went unnoticed")
	}
	r.decisions.Decisions = 0
	r.ruleDecisions++
	if c.checkController(true) == nil {
		t.Fatal("rule choice went unnoticed")
	}
	r.pilot = nil
	if err := c.checkController(false); err != nil {
		t.Fatal(err)
	}
	r.pilot = func(*entity) {}
	r.ruleDecisions = 0
	r.modelUsage.call(time.Unix(1, 0), aiModelKindLedgerPlanner)
	if c.checkController(true) == nil {
		t.Fatal("model call went unnoticed")
	}
}

func (c *careerRun) snapshot(minute int, answer string) string {
	e := c.p.entity
	if e == nil {
		return "离线"
	}
	hp, _ := c.w.maxHPMP(e)
	run := c.active
	if h := c.p.resident.sharedAssist; h != nil {
		run = h.id
	}
	if runes := []rune(c.receipt); len(runes) > 80 {
		c.receipt = string(runes[:80])
	}
	var pet [4]int
	if m := c.w.petAt(e, e.pets.Battle); m != nil {
		pet = [4]int{m.Level, m.HP, m.derive().HP, c.w.petLoyalty(e, m)}
	}
	plans, calls := c.nativeActivity()
	b, _ := json.Marshal(map[string]any{
		"nativePlans": plans, "nativeCalls": calls,
		"petLevelHpMaxLoyalty": pet,
		"cashReserve":          c.w.residentCashReserve(e),
		"inClinic":             e.floor == c.p.resident.circuit.clinicFloor,
		"inMarket":             e.floor == c.p.resident.circuit.marketFloor,
		"statPoints":           e.char.Points,
		"xp":                   e.char.Exp,
		"hasCheckpoint":        c.p.resident.scriptCheckpoint != nil,
		"minute":               minute,
		"level":                e.char.Level,
		"cash":                 e.char.Gold,
		"free":                 c.w.freeBagSlots(e),
		"petSpace":             e.pets.freeCount(),
		"hp":                   e.char.HP,
		"maxHP":                hp,
		"floor":                e.floor,
		"fishingVillage":       e.floor == fishingVillage || e.floor == fishingElderHouse,
		"busy":                 e.busy(),
		"task":                 run,
		"events":               c.receipt,
		"answer":               answer,
		"encounters":           c.w.battleSeq,
		"reward":               c.awards,
		"feathers":             c.proof.spend,
		"starts":               c.starts,
		"refused":              c.rejects,
		"assistSamples":        c.holds,
		"scriptSamples":        c.scripts,
		"ticks":                c.ticks,
		"gap":                  c.missed,
	})
	return string(b)
}

func TestHermesCareer(t *testing.T) {
	mode := os.Getenv("CAREER_PILOT")
	if mode == "" {
		t.Skip("explicit isolated career only")
	}
	if mode != "native" && mode != "hermes" {
		t.Fatal("unknown mode")
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	seed, _ := strconv.Atoi(os.Getenv("CAREER_SEED"))
	in := bufio.NewScanner(os.Stdin)
	synctest.Test(t, func(t *testing.T) {
		db, err := store.OpenSQLite(":memory:")
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
		start := time.Now()
		epoch := time.Unix(1800000000, 0).UTC()
		w.now = func() time.Time { return epoch.Add(time.Since(start)) }
		w.started = epoch
		w.rnd = rand.New(rand.NewPCG(uint64(2670+seed), 2520))
		w.Rules.ExpRate, w.Rules.BattleGold, w.Rules.BattleSpeed = 3, 2, 3
		w.Rules.DropRate, w.Rules.EncounterRate = 1, 1
		// No provider or dialogue is registered in either world. Only the
		// separate controller relay has model access.
		w.RecordAIHistory = true
		if err = w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentScoreV2()
		w.EnableResidentGoalSegments()
		w.EnableResidentPetSwap()
		w.EnableResidentDecisionPoint()
		if err = w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		if err = w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentPacing()
		if n, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil || n == 0 {
			t.Fatalf("scripts %d %v", n, err)
		}
		w.EnableExperienceScripts()
		c := careerRun{w: w, proof: replayEvidence{fares: map[int]int{}}}
		for _, p := range w.aiActors.profiles {
			if p.resident == nil {
				continue
			}
			if c.p != nil {
				t.Fatal("extra resident")
			}
			p.char.Level, p.char.Gold = 6, 5000
			p.char.HP, p.char.MP = -1, -1
			e := w.spawnAIActor(p, &entity{floor: fishingVillage, x: 91, y: 90}, 6)
			if e == nil {
				t.Fatal("spawn")
			}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			w.ensureResidentWorkLedger(e)
			c.p = p
		}
		if c.p == nil {
			t.Fatal("no resident")
		}
		if mode == "hermes" {
			w.aiActors.pilot = c.step
		}
		if err := c.checkController(mode == "hermes"); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done; close(w.saves); close(w.fam.saves) }()
		minute := 0
		w.ResidentStatusUnder(4, false)
		w.Do(func() { fmt.Println("STATE", c.snapshot(0, "起点")) })
		for in.Scan() {
			if in.Text() == "end" {
				break
			}
			name, span, _ := strings.Cut(in.Text(), " ")
			mins, err := strconv.Atoi(span)
			if err != nil || mins < 0 || mins > 60 || minute+mins > 1440 {
				t.Fatal("bad interval")
			}
			answer := "原生"
			w.Do(func() {
				if mode == "hermes" {
					answer = c.order(name)
					if strings.HasPrefix(answer, "忙") || strings.HasPrefix(answer, "未") || strings.HasPrefix(answer, "没有") {
						c.rejects++
						mins = 0
					}
				}
			})
			for step := 0; step < 12*mins; step++ {
				time.Sleep(5 * time.Second)
				synctest.Wait()
				w.ResidentStatusUnder(4, false)
				var guardErr error
				w.Do(func() { c.sample(); guardErr = c.checkController(mode == "hermes") })
				if guardErr != nil {
					t.Fatal(guardErr)
				}
				if w.Panics() != 0 || c.missed != 0 {
					t.Fatal("world panic or event gap")
				}
			}
			minute += mins
			w.Do(func() { fmt.Println("STATE", c.snapshot(minute, answer)) })
		}
		if in.Err() != nil || minute == 0 {
			t.Fatal("empty run")
		}
	})
}
