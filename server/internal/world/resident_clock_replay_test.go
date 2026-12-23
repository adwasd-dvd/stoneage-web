//go:build resident_replay

package world

import (
	"context"
	"io"
	"log/slog"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// TestResidentClockReplay runs the actual world loop, not a selected subset
// of its timers. Use -tags resident_replay with the isolated release data.
// The default canary covers 2h. Set STONEAGE_REPLAY_DURATION=24h for
// extended observation (-timeout 20m). Activity counts do not prove
// quest completion. History includes startup. Fees are labeled debits,
// not item-use events. Losses count explicit withdrawal reasons only.
func TestResidentClockReplay(t *testing.T) {
	for _, key := range []string{"STONEAGE_TEST_DATA", "STONEAGE_FISHING_AREA_TEST_DATA", "STONEAGE_SCRIPT_TEST_DATA"} {
		if os.Getenv(key) == "" {
			t.Fatalf("isolated input required: %s", key)
		}
	}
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
		start := time.Now()
		epoch := time.Unix(1800000000, 0).UTC()
		w.now = func() time.Time { return epoch.Add(time.Since(start)) }
		w.started = epoch
		w.rnd = rand.New(rand.NewPCG(2519, 2520))
		w.Rules.ExpRate, w.Rules.BattleGold, w.Rules.BattleSpeed = 3, 2, 3
		w.Rules.DropRate, w.Rules.EncounterRate = 1, 1
		w.UseAIDialogue(t.Context())
		w.RecordAIHistory = true
		const residents = 4
		if err := w.LoadUnifiedAIActors(t.Context(), 1, residents); err != nil {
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
		w.EnableResidentPacing()
		if n, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil || n == 0 {
			t.Fatalf("script library: %d, %v", n, err)
		}
		w.EnableExperienceScripts()
		type baseline struct {
			level, gold, seq int
			paid             bool
		}
		actors := map[*aiActorProfile]*baseline{}
		for _, p := range w.aiActors.profiles {
			if p.resident != nil {
				actors[p] = &baseline{level: p.char.Level, gold: p.char.Gold}
			}
		}
		if len(actors) != residents {
			t.Fatalf("roster %d", len(actors))
		}
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done; close(w.saves); close(w.fam.saves) }()
		kinds := map[string]int{}
		awards, peak := 0, 0
		proof := replayEvidence{fares: make(map[int]int)}
		horizon := 2 * time.Hour
		switch os.Getenv("STONEAGE_REPLAY_DURATION") {
		case "", "2h":
		case "24h":
			horizon = 24 * time.Hour
		default:
			t.Fatal("STONEAGE_REPLAY_DURATION must be 2h or 24h")
		}
		// Match publishResidentWorld's cadence with a brief maximum tier between
		// lower headroom intervals. This tests scheduling, not host throughput.
		const interval = 2 * time.Second
		limit := 4
		status := w.ResidentStatusUnder(limit, false)
		if status.Mode != "idle-grace" || status.AcceleratedTicks != 0 {
			t.Fatal("expected initial grace")
		}
		for elapsed := interval; elapsed <= horizon; elapsed += interval {
			time.Sleep(interval)
			synctest.Wait()
			prior := status
			limit = 4
			if elapsed >= time.Minute && elapsed < time.Minute+10*time.Second {
				limit = ResidentMaxIdleSpeed
			}
			status = w.ResidentStatusUnder(limit, false)
			delta := status.AcceleratedTicks - prior.AcceleratedTicks
			if prior.HostLimit == ResidentMaxIdleSpeed && delta <= uint64(interval/(aiTickGap/4)) {
				t.Fatalf("maximum tier did not advance beyond the lower tier: %d", delta)
			}
			if elapsed < residentIdleDelay && (status.Mode != "idle-grace" || status.AcceleratedTicks != 0) {
				t.Fatalf("early acceleration at %s", elapsed)
			}
			if elapsed >= residentIdleDelay+interval && (status.Mode != "idle-batch" || status.AcceleratedTicks <= prior.AcceleratedTicks || status.Ticks-status.AcceleratedTicks <= prior.Ticks-prior.AcceleratedTicks) {
				t.Fatalf("elapsed=%s mode=%s ticks=%d accelerated=%d", elapsed, status.Mode, status.Ticks, status.AcceleratedTicks)
			}
			if elapsed%(10*time.Second) != 0 {
				continue
			}
			active, holders, levels, gold, slots, battles := 0, 0, 0, 0, 0, 0
			w.Do(func() {
				slots, battles = w.aiActors.activeScriptTrials, w.battleSeq
				proof.checkpoints = w.aiActors.scriptResume
				for p, b := range actors {
					if p.resident.script != nil {
						holders++
					}
					c := p.char
					if e := p.entity; e != nil {
						active++
						c = e.char
					}
					levels += c.Level - b.level
					gold += c.Gold - b.gold
					for _, event := range p.history {
						if event.Seq <= b.seq {
							continue
						}
						proof.gaps += event.Seq - b.seq - 1
						b.seq = event.Seq
						proof.observe(event, &b.paid)
						kinds[event.Kind]++
						if event.Kind == "石币流水" && event.Text == "战斗奖励" {
							awards += event.GoldDelta
						}
					}
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
			if slots != holders {
				t.Fatalf("elapsed=%s script slots=%d holders=%d", elapsed, slots, holders)
			}
			peak = max(peak, holders)
			if elapsed%(30*time.Minute) == 0 {
				t.Logf("elapsed=%s active=%d levels=%+d cash=%+d awards=%d feathers=%d battles=%d moves=%d fastTicks=%d starts=%d pauses=%d ends=%d peakSlots=%d", elapsed, active, levels, gold, awards, proof.spend, battles, status.Moves, status.AcceleratedTicks, kinds["脚本开始"], kinds["脚本暂停"], kinds["脚本结束"], peak)
			}
			if elapsed == horizon {
				t.Logf("pauseEvents saved=%d loss=%d expired=%d other=%d historyEventsMissing=%d", proof.saved, proof.losses, proof.expired, proof.other, proof.gaps)
				t.Logf("worldCheckpoints %+v featherPayers=%d featherChargesByAmount=%v", proof.checkpoints, proof.payers, proof.fares)
			}
			if elapsed == horizon && (active == 0 || levels <= 0 || battles == 0 || status.Moves == 0 || status.BattleRounds == 0 || awards <= 0) {
				t.Fatal("missing autonomous progression")
			}
		}
	})
}

// A pause can be a terminal withdrawal. Keep world checkpoint counters
// separate: they also include specialized handlers. Neither a new start
// nor a same-title extension proves a resume or task progress.
type replayEvidence struct {
	saved, losses, expired, other, gaps int
	spend, payers                       int
	fares                               map[int]int
	checkpoints                         residentScriptResumeStats
}

func (r *replayEvidence) observe(event aiActorMilestone, paid *bool) {
	switch event.Kind {
	case "脚本暂停":
		_, detail, _ := strings.Cut(event.Text, " · ")
		// Titles may themselves contain the separator (e.g. island routes).
		// Match complete markers, never partial words from the battle summary.
		fields := " · " + detail + " · "
		switch {
		case strings.Contains(detail, " · 已记下断点："):
			r.saved++
		case strings.Contains(fields, " · 战斗倒下，先撤回补给 · ") || strings.Contains(fields, " · 试抓时出现战斗损失，重新评估路线和战宠 · "):
			r.losses++
		case strings.Contains(fields, " · 本次脚本时段结束 · "):
			r.expired++
		default:
			r.other++
		}
	case "石币流水":
		if event.GoldDelta < 0 && strings.Contains(event.Text, "羽毛") {
			r.spend -= event.GoldDelta
			r.fares[-event.GoldDelta]++
			if !*paid {
				r.payers++
				*paid = true
			}
		}
	}
}

func TestResidentClockEvidence(t *testing.T) {
	var paid [2]bool
	r := replayEvidence{fares: make(map[int]int)}
	for _, reason := range []string{
		"本次脚本时段结束 · 已记下断点：第 3 步，回来后接着做",
		"乙 · 战斗倒下，先撤回补给 · 25 分钟后再评估",
		"试抓时出现战斗损失，重新评估路线和战宠",
		"本次脚本时段结束 · 宠物倒下 1 次",
		"缺少材料",
	} {
		r.observe(aiActorMilestone{Kind: "脚本暂停", Text: "甲 · " + reason}, &paid[0])
	}
	r.observe(aiActorMilestone{Kind: "脚本开始", Text: "甲"}, &paid[0])
	r.observe(aiActorMilestone{Kind: "脚本续跑", Text: "甲 · 可就地继续"}, &paid[0])
	if r.saved != 1 || r.losses != 2 || r.expired != 1 || r.other != 1 {
		t.Fatalf("pause attribution: %+v", r)
	}
	for i, delta := range []int{-7500, -2000, -7500, 2000} {
		r.observe(aiActorMilestone{Kind: "石币流水", Text: "购买羽毛", GoldDelta: delta}, &paid[i/2])
	}
	r.observe(aiActorMilestone{Kind: "石币流水", Text: "治疗", GoldDelta: -2000}, &paid[0])
	if r.spend != 17000 || r.payers != 2 || r.fares[7500] != 2 || r.fares[2000] != 1 {
		t.Fatalf("fee attribution: %+v", r)
	}
}
