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
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

type replayPersonalModel struct {
	reader       *bufio.Reader
	calls, reads int
	choices      map[string]int
}

func (m *replayPersonalModel) Reply(_ context.Context, instructions, raw string) (string, error) {
	var q PersonalObservation
	if instructions != PersonalInstructions || json.Unmarshal([]byte(raw), &q) != nil || !q.Valid() {
		return "", fmt.Errorf("unexpected request")
	}
	if q.Guides > 0 || q.RecentTeam {
		m.reads++
	}
	fmt.Println("ASK", raw)
	reply, err := m.reader.ReadString('\n')
	if err != nil {
		return "", err
	}
	goal := strings.TrimSpace(reply)
	m.calls++
	_, s, _ := strings.Cut(goal, "/")
	if s == "" {
		s = goal
	}
	m.choices[s]++
	b, _ := json.Marshal(map[string]string{"goal": goal})
	return string(b), nil
}

// Run the ordinary world timers. A real model outside the clock bubble
// receives only typed observations over the pipe. Time does not advance
// while the synchronous experiment waits for its decisions.
func TestPersonalClock(t *testing.T) {
	mode := os.Getenv("STONEAGE_PERSONAL_ARM")
	if mode == "" {
		t.Skip("choose control, rules or luna")
	}
	if mode != "control" && mode != "rules" && mode != "luna" {
		t.Fatal("unknown arm")
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	model := &replayPersonalModel{reader: bufio.NewReader(os.Stdin), choices: map[string]int{}}
	brain := NewAIDialogue(model, 0, "", "").NewActorBrain()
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
		seed, _ := strconv.Atoi(os.Getenv("STONEAGE_PERSONAL_SEED"))
		w.rnd = rand.New(rand.NewPCG(uint64(2670+seed), 2520))
		w.Rules.ExpRate, w.Rules.BattleGold, w.Rules.BattleSpeed = 3, 2, 3
		w.Rules.DropRate, w.Rules.EncounterRate = 1, 1
		w.UseAIDialogue(t.Context())
		w.RecordAIHistory = true
		if err := w.LoadUnifiedAIActors(t.Context(), 1, 10); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentScoreV2()
		w.EnableResidentGoalSegments()
		w.EnableResidentPetSwap()
		w.EnableResidentDecisionPoint()
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Fatal(err)
		}
		if err := w.EnableResidentBBS(); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentPacing()
		if n, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil || n == 0 {
			t.Fatalf("scripts %d %v", n, err)
		}
		w.EnableExperienceScripts()
		if mode != "control" {
			if err := w.EnablePersonalAgents(); err != nil {
				t.Fatal(err)
			}
		}
		w.aiActors.agentMetrics = &agentMetrics{}

		var ps []*aiActorProfile
		for _, p := range w.aiActors.profiles {
			if p.resident == nil {
				continue
			}
			// Shared fixture: ten young adventurers, no family bonuses.
			// No quest flags, money or stats are injected after the fixture.
			p.char.Level = 6 + len(ps)%3
			p.char.Gold = 5000

			p.char.HP, p.char.MP = -1, -1
			e := w.spawnAIActor(p, &entity{floor: fishingOutskirts, x: 118, y: 663}, 6)
			if e == nil {
				t.Fatal("spawn")
			}

			e.char.HP, e.char.MP = w.maxHPMP(e)
			w.ensureResidentWorkLedger(e)
			ps = append(ps, p)
		}
		if len(ps) != 10 {
			t.Fatal(len(ps))
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done; close(w.saves); close(w.fam.saves) }()
		var teamWindows, activeScripts, activeSTW int
		// Connect only at the sampled planning points, excluding chat and
		// unrelated models. Keep the same brain and its budgets throughout.
		decide := func(offset int) {
			for i := range ps {
				p := ps[(offset+i)%len(ps)]
				w.Do(func() { w.UseAIActorBrain(brain); w.requestPersonalPlan(p.entity) })
				synctest.Wait()
				w.Do(func() {
					w.UseAIActorBrain(nil)
					if p.planning {
						t.Error("reply not settled")
					}
				})
			}
		}
		if mode == "luna" {
			decide(0)
		}
		w.ResidentStatusUnder(4, false)
		var base, levels, gold, xp, earned, help, fights, gaps int
		proof := replayEvidence{fares: map[int]int{}}
		paid := map[*aiActorProfile]bool{}
		seen := map[*aiActorProfile]int{}
		for _, p := range ps {
			base += p.entity.char.Level
		}
		for step := 1; step <= 360; step++ {
			time.Sleep(5 * time.Second)
			synctest.Wait()
			w.ResidentStatusUnder(4, false)
			if step%12 == 0 && step != 360 && mode == "luna" {
				decide(step / 12)
			}
			w.Do(func() {
				levels, gold = 0, 0
				for _, p := range ps {
					c := p.char
					if e := p.entity; e != nil {
						c = e.char
						if e.party != nil && !e.isFollower() {
							teamWindows++
						}
						if p.resident.script != nil {
							activeScripts++
						}
						if p.resident.sharedAssist != nil {
							activeSTW++
						}
					}
					levels += c.Level
					gold += c.Gold
					for _, ev := range p.history {
						if ev.Seq <= seen[p] {
							continue
						}
						gaps += ev.Seq - seen[p] - 1
						seen[p] = ev.Seq
						didPay := paid[p]
						proof.observe(ev, &didPay)
						paid[p] = didPay
						if ev.Kind == "互助" && ev.Points > 0 {
							help++
						}
						if ev.Kind == "石币流水" && ev.Text == "战斗奖励" {
							earned += ev.GoldDelta
						}
					}
				}
				fights = w.battleSeq
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		}
		uses, team, loss, learners := 0, 0, 0, 0
		for _, p := range ps {
			if m := p.resident.workLedger.Agent; m != nil {
				s := m.Lessons
				uses += s.SkillUses
				xp += s.SoloWins + s.TeamWins
				team += s.TeamWins
				loss += s.SoloLoss + s.TeamLoss
				if s.TeamWins >= 2 || s.SoloWins >= 2 {
					learners++
				}
			}
		}
		fmt.Printf("RECEIPTS seed=%d arm=%s field=%+v skillUses=%d fees=%d payers=%d fares=%v\n", seed, mode, *w.aiActors.agentMetrics, uses, proof.spend, proof.payers, proof.fares)
		fmt.Printf("RESULT arm=%s duration=%s levels=%d cash=%d goldAward=%d encounters=%d teamSamples=%d help=%d posts=%d agentWins=%d teamWins=%d loss=%d learned=%d calls=%d accepted=%d goals=%v intel=%d scripts=%d assist=%d gaps=%d checkpoints=%+v\n", mode, time.Since(start), levels-base, gold-50000, earned, fights, teamWindows, help, len(w.aiActors.bbs.posts), xp, team, loss, learners, model.calls, w.aiActors.agentMetrics.Accepted, model.choices, model.reads, activeScripts, activeSTW, gaps, w.aiActors.scriptResume)
		// Controlled succession after the measurement window. Only use
		// ordinary field evidence earned during this run. No artificial
		// defeat, cash adjustment, or bypass of retirement checks.
		if mode != "control" {
			var checked, wins int
			w.Do(func() {
				for _, p := range ps {
					e, r := p.entity, p.resident
					if e == nil || e.party != nil || e.busy() || p.owner != nil || r.script != nil || r.sharedAssist != nil || r.workLedger == nil || r.workLedger.Agent == nil {
						continue
					}
					before := r.workLedger.Agent.Lessons
					if before.TeamWins+before.SoloWins == 0 {
						continue
					}
					id, style := e.char.ID, r.disposition
					if r.livelihood == nil {
						w.reviewResidentLivelihood(e)
					}
					if p.entity != e || r.livelihood == nil || !w.replaceResidentCareer(e, 0) {
						continue
					}
					fresh := w.placeAIActor(p, fishingVillage, 91, 90)
					before.LifeReviews++
					if fresh == nil || fresh.char.ID == id || fresh.char.Level != 1 || fresh.char.Gold != 100 || p.resident.disposition != style || p.resident.scriptCheckpoint != nil || p.resident.workLedger == nil || p.resident.workLedger.Resume != nil || w.personalObservation(fresh).Experience != before {
						t.Error("succession evidence mismatch")
						return
					}
					checked++
					wins += before.TeamWins + before.SoloWins
				}
			})
			fmt.Printf("SUCCESSION arm=%s checked=%d priorWins=%d\n", mode, checked, wins)
		}
		if gaps != 0 {
			t.Errorf("history gaps %d", gaps)
		}
		if mode == "luna" && (model.calls < 1 || model.calls > 24 || model.calls != w.aiActors.agentMetrics.Accepted) {
			t.Errorf("invalid request budget or acceptance: %d", model.calls)
		}
	})
}
