package world

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentScoreTrendSplitsTheLastDay(t *testing.T) {
	now := time.Date(2026, 12, 10, 12, 30, 0, 0, time.UTC)
	b := newResidentScoreBook(now.Add(-48*time.Hour), 1, 0, 0)
	b.book(now.Add(-24*time.Hour), scoreLevel, 40)  // 11:00 bucket yesterday, a day old: out
	b.book(now.Add(-23*time.Hour), scoreStall, -5)  // 13:00 bucket yesterday: the oldest hour still in
	b.book(now.Add(-23*time.Hour), scoreDeath, -10) // same hour, other loss
	b.book(now.Add(-time.Minute), scoreLevel, 5)
	b.book(now, scoreStall, -10)
	got := b.trend(now)
	if got != (residentScoreTrend{Earned: 5, Stall: 15, Other: 10}) {
		t.Fatalf("the trend covers the current hour and the 23 before it: %+v", got)
	}
	if len(b.Hours) != 2 {
		t.Fatalf("hours older than the window are dropped when booking: %+v", b.Hours)
	}
	if c := b.clone(); &c.Hours[0] == &b.Hours[0] {
		t.Fatal("a cloned book must not share its hours")
	}
	for _, c := range []struct {
		trend residentScoreTrend
		want  bool
	}{
		{residentScoreTrend{Stall: 15, Earned: 14}, true},
		{residentScoreTrend{Stall: 14.9}, false},
		{residentScoreTrend{Stall: 15, Earned: 15}, false},
	} {
		if c.trend.netStalled() != c.want {
			t.Errorf("netStalled(%+v) = %v", c.trend, !c.want)
		}
	}
	var none *residentScoreBook
	if none.trend(now) != (residentScoreTrend{}) {
		t.Fatal("a resident without a v2 book has no trend")
	}
}

// spendRiskFixture ranks n residents: profile i has a balance of 500+10i.
// Profile 0 lost 20 to the stall charge in the last day and earned nothing.
func spendRiskFixture(t *testing.T, n int) (*World, []*aiActorProfile, *time.Time) {
	// Block background decisions in the same world command that creates the
	// actors. A tick before the score setup used to arm the spend cooldown.
	return initEliminationFixture(t, n, func(w *World, profiles []*aiActorProfile, now time.Time) {
		w.aiActors.nextTick = now.Add(time.Hour) // no background steps
		for i, p := range profiles {
			b := newResidentScoreBook(now.Add(-48*time.Hour), 20, 0, 0)
			b.Points = float64(10 * i)
			p.resident.ledger.Score = b
		}
		b := profiles[0].resident.ledger.Score
		b.book(now.Add(-3*time.Hour), scoreStall, -5)
		b.book(now.Add(-2*time.Hour), scoreStall, -5)
		b.book(now.Add(-time.Hour), scoreStall, -10)
		b.Points = 0
	})
}

func TestResidentSpendFixtureFirstTick(t *testing.T) {
	w, profiles, now := spendRiskFixture(t, 8)
	w.Do(func() {
		w.tickAIActors()
		if now.Before(profiles[0].resident.nextBehaviorSpend) || w.aiActors.spendFunnel.Considered.Total != 0 {
			t.Error("background decision before the spend test")
		}
	})
}

func TestResidentSpendRiskRanksAndTriggers(t *testing.T) {
	w, profiles, _ := spendRiskFixture(t, 8)
	w.Do(func() {
		risk := w.residentSpendRisk(profiles[0].entity)
		if risk.Rank != 8 || risk.Ranked != 8 || risk.AboveLast != 0 || !risk.Bottom || !risk.Trigger {
			t.Fatalf("the last resident with stall losses should trigger: %+v", risk)
		}
		if risk.Stall != 20 || risk.Earned != 0 || risk.Life != 1 || risk.Rebirths != 0 {
			t.Fatalf("trend and life: %+v", risk)
		}
		// 06:30 Phoenix: the next round is 12:00, 330 minutes away.
		if !risk.CullOn || risk.NextCull != 330 || !risk.BottomCull {
			t.Fatalf("cull timing: %+v", risk)
		}
		if !strings.Contains(risk.NextGift, "C/C- 共 10 只 + C+ 共 10 只") {
			t.Fatalf("the next life's gift comes from the ladder: %q", risk.NextGift)
		}
		// With 8 ranked the bottom quarter is 2 places: 7th is in, 6th is not.
		second := w.residentSpendRisk(profiles[1].entity)
		if second.Rank != 7 || second.AboveLast != 10 || !second.Bottom || second.Trigger {
			t.Fatalf("7th of 8 is in the bottom quarter but has no stall losses: %+v", second)
		}
		if third := w.residentSpendRisk(profiles[2].entity); third.Bottom {
			t.Fatalf("6th of 8 is outside the bottom quarter: %+v", third)
		}
		// A tie at the bottom shares the better place and stays in the bottom.
		profiles[1].resident.ledger.Score.Points = 0
		if tied := w.residentSpendRisk(profiles[0].entity); tied.Rank != 7 || !tied.Bottom {
			t.Fatalf("tied bottom: %+v", tied)
		}
		profiles[1].resident.ledger.Score.Points = 10
		// 8 ranked but 7 cull candidates: no last-place cull next round.
		profiles[5].owner = profiles[6].entity
		if owned := w.residentSpendRisk(profiles[0].entity); owned.Ranked != 8 || !owned.Bottom || owned.CullPool != 7 || owned.BottomCull {
			t.Fatalf("an owned resident is ranked but not a cull candidate: %+v", owned)
		}
		profiles[5].owner = nil
		profiles[6].resident.livelihood.Started = w.now().Add(-time.Hour)
		if young := w.residentSpendRisk(profiles[0].entity); young.CullPool != 7 || young.BottomCull {
			t.Fatalf("a young life is not a cull candidate: %+v", young)
		}
		profiles[6].resident.livelihood.Started = w.now().Add(-48 * time.Hour)
		profiles[6].resident.ledger.Spent = 1000 // on the negative-score path
		if neg := w.residentSpendRisk(profiles[0].entity); neg.CullPool != 7 || neg.BottomCull {
			t.Fatalf("a negative resident is not a last-place candidate: %+v", neg)
		}
		profiles[6].resident.ledger.Spent = 0
		if full := w.residentSpendRisk(profiles[0].entity); full.CullPool != 8 || !full.BottomCull || full.AbovePoolLast != 0 {
			t.Fatalf("restored pool: %+v", full)
		}
		// A resident whose life ends is not ranked; below 8 nothing triggers.
		profiles[7].resident.livelihood.Reincarnate = &residentReincarnation{Cause: "测试"}
		if small := w.residentSpendRisk(profiles[0].entity); small.Ranked != 7 || small.Bottom || small.Trigger || small.BottomCull {
			t.Fatalf("a line below the cull pool minimum has no bottom quarter: %+v", small)
		}
		profiles[7].resident.livelihood.Reincarnate = nil
		// A life younger than a day at the next round is not in the bottom cull.
		profiles[0].resident.livelihood.Started = w.now().Add(-15 * time.Hour) // 20.5 h old at the next round
		if young := w.residentSpendRisk(profiles[0].entity); young.BottomCull || !young.Trigger {
			t.Fatalf("young life: %+v", young)
		}
		profiles[0].resident.livelihood.Generation = 11
		if late := w.residentSpendRisk(profiles[0].entity); late.Life != 11 || late.Rebirths != 10 ||
			!strings.Contains(late.NextGift, "A 共 3 只") {
			t.Fatalf("life 11 and its next gift: %+v", late)
		}
	})
}

func TestResidentSpendBudgetLoosensOneStepUnderRankRisk(t *testing.T) {
	w, profiles, _ := spendRiskFixture(t, 8)
	w.Do(func() {
		e := profiles[0].entity
		r := profiles[0].resident
		risk := w.residentSpendRisk(e)
		for _, c := range []struct {
			disposition  int
			plain, loose float64
		}{{0, 30, 50}, {1, 30, 50}, {2, 50, 100}, {3, 500, 500}, {4, 500, 500}} { // 5% of 500 is 25, raised to the 30-point floor (#531)
			r.disposition.Risk = c.disposition
			plain, _ := w.residentSpendBudgetFor(e, residentSpendRisk{})
			loose, temper := w.residentSpendBudgetFor(e, risk)
			if plain != c.plain || loose != c.loose {
				t.Errorf("risk %d: budget %v/%v, want %v/%v (%s)", c.disposition, plain, loose, c.plain, c.loose, temper)
			}
		}
		r.ledger.Spent = 600 // negative balance: nothing to spend
		if budget, _ := w.residentSpendBudgetFor(e, risk); budget != 0 {
			t.Fatalf("a negative balance has no budget: %v", budget)
		}
	})
}

func TestResidentSpendPromptCarriesBothRisksWithoutNames(t *testing.T) {
	if prompt := residentSpendPrompt(residentSpendRisk{}); !strings.Contains(prompt, "卡住") || !strings.Contains(prompt, "noneReason") ||
		!strings.Contains(prompt, "下一世") {
		t.Fatal("the prompt must weigh staying stuck, the next life and a fixed none code")
	}
	w, profiles, _ := spendRiskFixture(t, 8)
	w.Do(func() {
		raw, _ := json.Marshal(w.residentSpendRisk(profiles[0].entity))
		var fields map[string]any
		_ = json.Unmarshal(raw, &fields)
		for _, key := range []string{"rank", "rankedResidents", "pointsAboveLast", "minutesToNextCullRound",
			"earned24h", "stallLost24h", "otherLost24h", "life", "reincarnations", "nextLifeGift", "bottomCullCoversYou"} {
			if _, ok := fields[key]; !ok {
				t.Errorf("risk field %s missing: %s", key, raw)
			}
		}
		for _, p := range profiles {
			if name := p.char.Name; name != "" && strings.Contains(string(raw), name) {
				t.Fatalf("the risk block names a resident: %s", raw)
			}
		}
	})
}

func TestResidentSpendRuleFixesTheShortfallUnderRankRisk(t *testing.T) {
	w, profiles, _ := spendRiskFixture(t, 8)
	w.Do(func() {
		p, e := profiles[0], profiles[0].entity
		r := p.resident
		w.placeOnFloor(e, r.circuit.villageFloor, 91, 90, 0)
		e.char.Level = 20
		e.pets = parsePets("")
		e.pets.Pets[0] = w.residentLevelOnePet(w.residentTemplateEnemy(161), e.char.ID)
		e.pets.Pets[0].Level = 18
		e.pets.Battle = 0
		e.inv = &inventory{}
		r.disposition.Risk = 1 // cautious: 25 plain, 50 loosened
		if kind := func() int { _, k := w.residentSpendTrigger(e); return k }(); kind != spendTriggerNone {
			t.Fatalf("fixture should have no base trigger, got %d", kind)
		}
		w.stepResidentBehaviorSpend(e)
		f := w.aiActors.spendFunnel
		if f.Considered.Total != 1 || f.Considered.RankRisk != 1 || f.ConsideredByLife.Life1 != 1 || f.Fallback != 1 ||
			f.Exchanged != 1 || f.ExchangedByLife.Life1 != 1 || f.FallbackNone != 0 {
			t.Fatalf("funnel after a rule exchange: %+v", f)
		}
		last := r.ledger.Entries[len(r.ledger.Entries)-1]
		if power, _ := residentExperienceItem(w.game.Items[last.ID]); last.Kind != "item" || power <= 0 || last.Price > 50 ||
			last.Decider != "规则" || !strings.Contains(last.Trigger, "排名靠后") {
			t.Fatalf("stalled earning is fixed by an experience item within the loosened budget: %+v", last)
		}
		// With experience items already held there is no direct fix: no exchange.
		*e.inv = inventory{}
		for slot := 0; slot < residentSpendHeldExp; slot++ {
			e.inv[data.EquipSlots+slot] = w.newItem(w.game.Items[placeholderExperienceItem])
		}
		r.ledger.Items, r.ledger.ItemSpent = nil, 0
		r.nextBehaviorSpend = time.Time{}
		before := len(r.ledger.Entries)
		w.stepResidentBehaviorSpend(e)
		f = w.aiActors.spendFunnel
		if len(r.ledger.Entries) != before || f.FallbackNone != 1 || f.Fallback != 2 || f.Exchanged != 1 {
			t.Fatalf("a risk trigger without a direct fix spends nothing: %+v", f)
		}
	})
}

// spendModel answers every spend prompt with reply.
type spendModel struct {
	reply string
	seen  chan string
}

func (m spendModel) Reply(_ context.Context, instructions, input string) (string, error) {
	m.seen <- instructions + "\n" + input
	return m.reply, nil
}

func TestResidentSpendModelNoneIsCountedByFixedReason(t *testing.T) {
	for _, c := range []struct {
		reply string
		check func(ResidentSpendFunnel) bool
	}{
		{`{"choice":"none","noneReason":"save","reason":"留着"}`, func(f ResidentSpendFunnel) bool { return f.ModelNone.Save == 1 }},
		{`{"choice":"none","noneReason":"随便写的","reason":"x"}`, func(f ResidentSpendFunnel) bool { return f.ModelNone.Other == 1 }},
		{`not json`, func(f ResidentSpendFunnel) bool { return f.ModelInvalid == 1 && f.Fallback == 1 && f.Exchanged == 1 }},
		{`{"choice":"pet:999999","noneReason":"rank_risk"}`, func(f ResidentSpendFunnel) bool {
			return f.ModelInvalid == 1 && f.Fallback == 1 && f.Exchanged == 1 && f.ModelNone == (ResidentSpendNone{})
		}},
		{`{"choice":{"id":"none"},"noneReason":"save"}`, func(f ResidentSpendFunnel) bool {
			return f.ModelInvalid == 1 && f.Fallback == 1 && f.ModelNone == (ResidentSpendNone{})
		}},
		{`{"choice":" NONE ","noneReason":"no_fit"}`, func(f ResidentSpendFunnel) bool { return f.ModelNone.NoFit == 1 && f.ModelInvalid == 0 }},
	} {
		w, profiles, _ := spendRiskFixture(t, 8)
		model := spendModel{c.reply, make(chan string, 4)}
		var e *entity
		w.Do(func() {
			w.UseAIDialogue(t.Context())
			w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
			p := profiles[0]
			e = p.entity
			w.placeOnFloor(e, p.resident.circuit.villageFloor, 91, 90, 0)
			e.char.Level = 20
			e.pets = parsePets("")
			e.inv = &inventory{}
			// The shared calls are used up: only the exchange reserve is left.
			for i := range w.aiActors.brain.planningCalls {
				w.aiActors.brain.planningCalls[i] = w.now()
			}
			if w.planAIActor(profiles[1].entity, "测试") {
				t.Error("planning must leave the reserved call to spend decisions")
			}
			w.stepResidentBehaviorSpend(e)
			f := w.aiActors.spendFunnel
			if f.AskedModel != 1 || f.ReservedCalls != 1 || f.ModelBusy != 0 {
				t.Errorf("the spend decision should take the reserved call: %+v", f)
			}
		})
		select {
		case input := <-model.seen:
			if !strings.Contains(input, `"risk"`) || !strings.Contains(input, `"stallLost24h":20`) {
				t.Errorf("the model input lacks the risk block: %s", input)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the model was not asked")
		}
		var f ResidentSpendFunnel
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			w.Do(func() {
				if !e.aiActor.resident.spendPending {
					f = w.aiActors.spendFunnel
				}
			})
			if f.AskedModel != 0 {
				break
			}
		}
		if !c.check(f) {
			t.Errorf("reply %s: funnel %+v", c.reply, f)
		}
		w.Do(func() { w.EnableResidentPacing() })
		if status := w.ResidentStatus(1); status.SpendFunnel != f {
			t.Errorf("the world status carries the funnel: %+v", status.SpendFunnel)
		}
	}
}

// spendAskFixture puts profile 0 at its counter with a battle pet that is
// fine, so only the rank trigger fires, and installs model.
func spendAskFixture(t *testing.T, w *World, p *aiActorProfile, model DialogueModel) *entity {
	w.UseAIDialogue(t.Context())
	w.UseAIActorBrain(NewAIDialogue(model, 300, "", "").NewActorBrain())
	e := p.entity
	w.placeOnFloor(e, p.resident.circuit.villageFloor, 91, 90, 0)
	e.char.Level = 20
	e.pets = parsePets("")
	e.pets.Pets[0] = w.residentLevelOnePet(w.residentTemplateEnemy(161), e.char.ID)
	e.pets.Pets[0].Level = 18
	e.pets.Battle = 0
	e.inv = &inventory{}
	p.resident.disposition.Risk = 1
	return e
}

func TestResidentSpendRuleRunsWhenTheModelHasNoCall(t *testing.T) {
	w, profiles, _ := spendRiskFixture(t, 8)
	model := spendModel{`{"choice":"none"}`, make(chan string, 4)}
	w.Do(func() {
		p := profiles[0]
		e := spendAskFixture(t, w, p, model)
		brain := w.aiActors.brain
		fillModelBudget(brain, w.now()) // shared and reserved calls are all used
		w.stepResidentBehaviorSpend(e)
		f := w.aiActors.spendFunnel
		last := p.resident.ledger.Entries
		if f.ModelBusy != 1 || f.AskedModel != 0 || f.Fallback != 1 || f.Exchanged != 1 || len(last) != 1 ||
			!residentExperienceKind(w.game.Items[last[0].ID]) || last[0].Decider != "规则" || last[0].Price > 50 {
			t.Fatalf("a full pool runs the rule within the loosened budget: %+v %+v", f, last)
		}
		// No direct fit: nothing is spent.
		*e.inv = inventory{}
		for slot := range residentSpendHeldExp {
			e.inv[data.EquipSlots+slot] = w.newItem(w.game.Items[placeholderExperienceItem])
		}
		p.resident.ledger.Items, p.resident.ledger.ItemSpent = nil, 0
		p.resident.nextBehaviorSpend = time.Time{}
		spent := p.resident.ledger.Spent
		w.stepResidentBehaviorSpend(e)
		f = w.aiActors.spendFunnel
		if f.ModelBusy != 2 || f.FallbackNone != 1 || p.resident.ledger.Spent != spent {
			t.Fatalf("without a direct fit the rule spends nothing: %+v", f)
		}
		// This resident's own quota full, shared pool free: the rule runs too.
		resetModelBudget(brain)
		for i := range p.modelCalls {
			p.modelCalls[i] = w.now()
		}
		p.resident.nextBehaviorSpend = time.Time{}
		w.stepResidentBehaviorSpend(e)
		if f = w.aiActors.spendFunnel; f.ModelBusy != 3 || f.AskedModel != 0 || f.FallbackNone != 2 {
			t.Fatalf("a full personal quota runs the rule: %+v", f)
		}
	})
	select {
	case <-model.seen:
		t.Fatal("no model request while the quota is full")
	default:
	}
}

func TestResidentSpendPromptFollowsTheLiveCullRules(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(w *World, profiles []*aiActorProfile)
		want  string
		not   string
	}{
		{"off", func(w *World, _ []*aiActorProfile) { w.aiActors.eliminationEnabled = false }, "没有定时淘汰", "每天 4 轮"},
		{"7 of 8", func(_ *World, profiles []*aiActorProfile) { profiles[5].owner = profiles[6].entity }, "不做末位淘汰", "淘汰末位候选"},
		{"enough", func(*World, []*aiActorProfile) {}, "每天 4 轮", "不做末位淘汰"},
		{"two rounds", func(w *World, _ []*aiActorProfile) {
			w.SetResidentEliminationSchedule(residentEliminationZone, []int{0, 12})
		}, "每天 2 轮", "每天 4 轮"},
		// Eight candidates, but the next round (12:00 Phoenix, 19:00 UTC) is
		// still within the first day of score v2.
		{"warmup", func(w *World, _ []*aiActorProfile) {
			w.aiActors.scoreV2 = true
			w.aiActors.elimination.ScoreSince = time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
		}, "启用还不满一天，下一轮不做末位淘汰", "候选不到 8 人"},
		{"after warmup", func(w *World, _ []*aiActorProfile) {
			w.aiActors.scoreV2 = true
			w.aiActors.elimination.ScoreSince = time.Date(2026, 12, 8, 19, 0, 0, 0, time.UTC)
		}, "淘汰末位候选", "不做末位淘汰"},
	} {
		w, profiles, _ := spendRiskFixture(t, 8)
		model := spendModel{`{"choice":"none","noneReason":"save"}`, make(chan string, 4)}
		w.Do(func() {
			e := spendAskFixture(t, w, profiles[0], model)
			c.setup(w, profiles)
			w.stepResidentBehaviorSpend(e)
		})
		select {
		case got := <-model.seen:
			prompt, _, _ := strings.Cut(got, "\n")
			if !strings.Contains(prompt, c.want) || strings.Contains(prompt, c.not) {
				t.Errorf("%s: prompt %s", c.name, prompt)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("%s: the model was not asked", c.name)
		}
	}
}

// With the quota full, a surplus-only trigger without a need waits for the
// model instead of buying the most valuable offer (owner, #616).
func TestResidentSpendSurplusWaitsForTheModelWhenTheQuotaIsFull(t *testing.T) {
	w, profiles, _ := spendRiskFixture(t, 8)
	model := spendModel{`{"choice":"none"}`, make(chan string, 4)}
	w.Do(func() {
		p := profiles[7] // top of the line: no rank risk
		e := spendAskFixture(t, w, p, model)
		p.resident.disposition.Risk = 4
		p.resident.ledger.Score.Points = 2000 // surplus
		for slot := range residentSpendHeldExp {
			e.inv[data.EquipSlots+slot] = w.newItem(w.game.Items[placeholderExperienceItem])
		}
		if _, kind := w.residentSpendTrigger(e); kind != spendTriggerSurplus {
			t.Fatalf("fixture should trigger on surplus only, got %d", kind)
		}
		brain := w.aiActors.brain
		fillModelBudget(brain, w.now())
		spent := p.resident.ledger.Spent
		w.stepResidentBehaviorSpend(e)
		f := w.aiActors.spendFunnel
		if p.resident.ledger.Spent != spent || f.Exchanged != 0 || f.FallbackNone != 1 || f.ModelBusy != 1 {
			t.Fatalf("a discretionary spend must wait for the model: %+v", f)
		}
		if !p.resident.nextBehaviorSpend.Equal(w.now().Add(residentSpendRetryGap)) {
			t.Fatal("it retries soon for a model call")
		}
		// Without a model configured the old rule still applies.
		w.aiActors.brain = nil
		p.resident.nextBehaviorSpend = time.Time{}
		w.stepResidentBehaviorSpend(e)
		if f = w.aiActors.spendFunnel; f.Exchanged != 1 {
			t.Fatalf("without a model the rule picks the most valuable offer: %+v", f)
		}
	})
}
