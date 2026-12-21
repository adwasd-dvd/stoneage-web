package world

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

// One-fold wisdom fruit, a placeholder entry. Newbie beans stay reserved for human players.
const placeholderExperienceItem = 24147

func residentExchangeFixture(t *testing.T) (*World, *aiActorProfile, *entity, *time.Time) {
	t.Helper()
	w, _, _ := setup(t)
	var p *aiActorProfile
	var e *entity
	now := new(time.Time)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		*now = w.now()
		w.now = func() time.Time { return *now }
		// These tests drive purchases explicitly. Don't let the first background
		// decision spend the zero-point setup balance and start a cooldown.
		w.aiActors.nextTick = now.Add(time.Hour)
		p = w.aiActors.profiles[aiCompanionProfiles]
		e = w.placeAIActor(p, p.resident.circuit.villageFloor, 91, 90)
		e.char.Level = 20
		e.pets = parsePets("")
		e.inv = &inventory{}
		p.resident.disposition.Risk = 4
		p.resident.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour)}
	})
	return w, p, e, now
}

func residentOffer(w *World, kind string, id int) *residentExchangeOffer {
	for _, offer := range w.residentPetCatalog().offers {
		if offer.kind == kind && offer.id() == id {
			return offer
		}
	}
	return nil
}

func TestResidentBehaviorLedgerSurvivesSaveAndLoad(t *testing.T) {
	w, db, _ := setup(t)
	var key string
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		key = p.key
		p.resident.training.points = 500
		p.resident.ledger = residentBehaviorLedger{Spent: 150, Counts: map[string]int{"pet:B": 1},
			Last: map[string]time.Time{"pet": w.now().Truncate(time.Second)}, Entries: []residentBehaviorSpend{{Kind: "pet", ID: 3016, Price: 150}}}
		if state := w.aiActorSnapshot(e, e.char); state.behaviorTotal() != 350 {
			t.Fatalf("the saved total should be net of spending: %v", state.behaviorTotal())
		}
		w.saveAIActor(e)
	})
	// Saves are written in the background; wait for this one.
	var raw string
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		raw, _ = db.GetKV(t.Context(), key)
		if strings.Contains(raw, `"spent":150`) {
			break
		}
	}
	// A save written before the ledger existed loads with nothing spent.
	var legacy map[string]any
	if json.Unmarshal([]byte(raw), &legacy) != nil {
		t.Fatal("no saved profile")
	}
	delete(legacy, "aiBehaviorLedger")
	old, _ := json.Marshal(legacy)
	var oldState aiActorSave
	if json.Unmarshal(old, &oldState) != nil || oldState.BehaviorLedger != nil || oldState.behaviorTotal() != 500 {
		t.Fatal("a legacy save must load with an empty ledger")
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		r := w.aiActors.profiles[aiCompanionProfiles].resident
		if r.ledger.Spent != 150 || r.ledger.Counts["pet:B"] != 1 || len(r.ledger.Entries) != 1 || r.netPoints() != 350 ||
			r.behaviorScore == nil || r.behaviorScore.Total != 350 {
			t.Fatalf("the ledger did not survive a reload: %+v", r.ledger)
		}
	})
}

func TestResidentExchangeLowersRankingScoreAndGivesBoxOrPet(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		r := p.resident
		r.training.points = 2000
		box, direct := residentOffer(w, "pet", 933), residentOffer(w, "pet", 55)
		if box == nil || box.box == nil || direct == nil || direct.box != nil {
			t.Fatal("fixture needs a boxed and a direct placeholder entry")
		}
		if !w.commitResidentExchange(e, box, "测试", "规则", "") || w.countItem(e, box.box.ID) != 1 {
			t.Fatal("an entry with a box should hand over the box")
		}
		if r.netPoints() != 1400 || w.residentDecisionState(e).Total != 1400 {
			t.Fatalf("spending should lower the net score used for ranking: %v", r.netPoints())
		}
		if score := r.behaviorScore; score == nil || score.Total != 1400 || score.Latest.Delta != -600 {
			t.Fatal("the spend should settle as a negative behavior change")
		}
		r.ledger.Last = nil // skip the cooldown for the second exchange
		if !w.commitResidentExchange(e, direct, "测试", "规则", "") {
			t.Fatal("a direct entry should be exchanged")
		}
		var pet *Pet
		for _, candidate := range e.pets.Pets {
			if candidate != nil && candidate.TempNo == 55 {
				pet = candidate
			}
		}
		if pet == nil || pet.Level != 1 {
			t.Fatal("an entry without a box should hand over a level-1 pet")
		}
		var logged bool
		for _, m := range p.history {
			logged = logged || m.Kind == "行为分兑换" && strings.Contains(m.Text, "服主发放")
		}
		if !logged || len(r.ledger.Entries) != 2 {
			t.Fatal("each exchange belongs in the ledger and history")
		}
	})
}

// #581: the formerly empty templates are direct offers. Check the actual
// delivery against the loaded template, including unused skill slots.
func TestResidentExchangePetTemplateSkills(t *testing.T) {
	for id := 1190; id <= 1209; id++ {
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			w, p, e, _ := residentExchangeFixture(t)
			check := func(stage string, bag *petBag) {
				want := w.game.Battle.Temps[id]
				pet := bag.Pets[0]
				if pet == nil || pet.TempNo != id || pet.Level != 1 {
					t.Errorf("%s: expected level-1 pet from template %d", stage, id)
				} else if pet.Slot != want.Slot || pet.Skills != want.Skills {
					t.Errorf("%s: got %d slots %v, want %d %v", stage, pet.Slot, pet.Skills, want.Slot, want.Skills)
				}
			}
			w.Do(func() {
				p.resident.training.points = 2000
				offer := residentOffer(w, "pet", id)
				if offer == nil || offer.box != nil || offer.enemy == nil {
					t.Error("missing direct pet offer")
					return
				}
				if !w.commitResidentExchange(e, offer, "测试", "规则", "") {
					t.Error("exchange refused")
					return
				}
				check("delivered", e.pets)
				check("serialized", parsePets(e.char.Pets))
			})
			if t.Failed() {
				return
			}
			// Wait for the exchange's own queued save before rebuilding the roster.
			flushSaves(w)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				reloaded := w.aiActors.profiles[aiCompanionProfiles]
				if reloaded.key != p.key || reloaded == p {
					t.Error("expected a fresh profile for the same resident")
					return
				}
				check("reloaded", parsePets(reloaded.char.Pets))
			})
		})
	}
}

func TestResidentExchangeEnforcesCooldownAndCaps(t *testing.T) {
	w, p, e, now := residentExchangeFixture(t)
	w.Do(func() {
		r := p.resident
		r.training.points = 5000
		offer := residentOffer(w, "pet", 933)
		budget, _ := residentSpendBudget(r.disposition, r.netPoints())
		if why := w.residentSpendBlock(e, offer, budget); why != "" {
			t.Fatalf("fixture should allow the first exchange: %s", why)
		}
		w.commitResidentExchange(e, offer, "测试", "规则", "")
		e.inv = &inventory{}
		if why := w.residentSpendBlock(e, offer, budget); why != "冷却中" {
			t.Fatalf("expected the cooldown, got %q", why)
		}
		*now = now.Add(residentSpendLimits["pet:A"].cooldown)
		w.commitResidentExchange(e, offer, "测试", "规则", "")
		e.inv = &inventory{}
		*now = now.Add(residentSpendLimits["pet:A"].cooldown)
		if why := w.residentSpendBlock(e, offer, budget); why != "本生涯此档已满" {
			t.Fatalf("expected the per-life cap, got %q", why)
		}
		r.ledger.Counts = nil
		w.aiActors.exchangeQuota.Day = w.residentExchangeDay()
		w.aiActors.exchangeQuota.Counts = map[string]int{"pet:A": residentSpendLimits["pet:A"].daily}
		if why := w.residentSpendBlock(e, offer, budget); why != "全服今日此档已满" {
			t.Fatalf("expected the daily server cap, got %q", why)
		}
		w.aiActors.exchangeQuota.Counts = nil
		r.disposition.Risk = 0
		cautious, _ := residentSpendBudget(r.disposition, r.netPoints())
		if why := w.residentSpendBlock(e, offer, cautious); why != "超出预算" {
			t.Fatalf("a cautious resident spends at most 5%%, got %q", why)
		}
	})
}

func TestResidentExchangeQuotaIsSharedAcrossLines(t *testing.T) {
	q := NewResidentExchangeQuota()
	if !q.reserve("2026-12-09", "pet:A", 1) || q.reserve("2026-12-09", "pet:A", 1) {
		t.Fatal("the daily cap must hold across reservations")
	}
	if !q.reserve("2026-12-10", "pet:A", 1) {
		t.Fatal("the cap resets on a new day")
	}
}

// A delivery that fails after the daily slot is taken returns the slot (#618).
func TestResidentExchangeFailedDeliveryReturnsDailySlot(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		p.resident.training.points = 2000
		direct, box := residentOffer(w, "pet", 55), residentOffer(w, "pet", 933)
		day, q := w.residentExchangeDay(), w.aiActors.exchangeQuota
		q.Day, q.Counts = day, map[string]int{direct.tier: 1}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{Name: "占位"}
		}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(box.box)
		}
		risk := w.residentSpendRisk(e)
		before := w.aiActors.spendFunnel.Exchanged
		if w.deliverResidentExchange(e, direct, risk, "测试", "规则", "") ||
			w.deliverResidentExchange(e, box, risk, "测试", "规则", "") {
			t.Fatal("full pet and bag slots cannot take the exchange")
		}
		if _, counts := q.snapshot(); counts[direct.tier] != 1 || counts[box.tier] != 0 {
			t.Fatalf("a failed delivery must return the daily slot: %v", counts)
		}
		if p.resident.netPoints() != 2000 || len(p.resident.ledger.Entries) != 0 || w.aiActors.spendFunnel.Exchanged != before {
			t.Fatal("a failed delivery spends nothing")
		}
		e.pets.Pets[0] = nil
		if !w.deliverResidentExchange(e, direct, risk, "测试", "规则", "") {
			t.Fatal("a free slot takes the exchange")
		}
		if _, counts := q.snapshot(); counts[direct.tier] != 2 {
			t.Fatalf("a delivered exchange keeps its slot: %v", counts)
		}
	})
	q := NewResidentExchangeQuota()
	q.reserve("2026-12-09", "pet:A", 1)
	q.reserve("2026-12-10", "pet:A", 1)
	q.release("2026-12-09", "pet:A")
	if _, counts := q.snapshot(); counts["pet:A"] != 1 {
		t.Fatal("a slot from an earlier day is not returned into today's count")
	}
}

// Two lines share the quota but save through their own queues. Line 1
// snapshots first and commits last; the reload must still see line 2's newer
// count and map, or a restart releases extra exchanges and +30 firsts.
func TestResidentSharedQuotaSurvivesReversedLineSaves(t *testing.T) {
	w1, db, game := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	line := func(id int) *World {
		w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), int64(id))
		go w.Run(ctx)
		return w
	}
	w2 := line(2)
	q := NewResidentExchangeQuota()
	for i, w := range []*World{w1, w2} {
		w.Do(func() {
			if err := w.LoadAIActors(t.Context(), i+1, 1); err != nil {
				t.Fatal(err)
			}
			w.ShareResidentExchangeQuota(q)
		})
	}
	const day, tier = "2026-12-09", "pet:A"
	gate := make(chan struct{})
	w1.saves <- func() { <-gate } // hold line 1's queue
	w1.Do(func() {
		q.reserve(day, tier, 0)
		q.firstFloor(100, w1.now())
		w1.saveResidentExchangeQuota()
		w1.saveResidentExplore()
	})
	w2.Do(func() {
		q.reserve(day, tier, 0)
		q.firstFloor(200, w2.now())
		w2.saveResidentExchangeQuota()
		w2.saveResidentExplore()
	})
	if !w2.Flush(5 * time.Second) {
		t.Fatal("line 2 did not save")
	}
	close(gate)
	if !w1.Flush(5 * time.Second) {
		t.Fatal("line 1 did not save")
	}

	restarted := line(3)
	restarted.Do(func() {
		if err := restarted.LoadAIActors(t.Context(), 3, 1); err != nil {
			t.Fatal(err)
		}
		saved := restarted.aiActors.exchangeQuota
		if saved.Day != day || saved.Counts[tier] != 2 {
			t.Errorf("reloaded quota %s %v, want 2 exchanges on %s", saved.Day, saved.Counts, day)
		}
		restarted.loadResidentExplore()
		if !saved.Floors[100] || !saved.Floors[200] {
			t.Errorf("reloaded maps %v, want both lines' maps", saved.Floors)
		}
	})
}

func TestResidentExchangeOnlyOffersItemsItCanUse(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		p.resident.training.points = 2000
		exp := residentOffer(w, "item", placeholderExperienceItem)
		if exp == nil {
			t.Fatal("fixture needs the experience item placeholder")
		}
		if why := w.residentSpendBlock(e, exp, 2000); why != "" {
			t.Fatalf("an experience item has a use step: %s", why)
		}
		var gear *data.ItemDef
		for _, def := range w.game.Items {
			if def != nil && def.Type >= data.ItemPetHead && def.Type <= data.ItemPetFin && def.UseFunc == "" {
				gear = def
				break
			}
		}
		if _, why := w.residentItemUse(e, gear); why == "" || w.residentItemUseKind(gear) != "" {
			t.Fatal("items without an implemented use step, such as pet gear, must not be acquired")
		}
		if !w.commitResidentExchange(e, exp, "测试", "规则", "") {
			t.Fatal("expected the experience item exchange")
		}
		if why := w.residentSpendBlock(e, exp, 2000); why == "" {
			t.Fatal("an item is exchanged at most once per life")
		}
		if w.useResidentExperienceItem(e) {
			t.Fatal("experience items are used in the field, not in town")
		}
		w.placeOnFloor(e, fishingOutskirts, 116, 662, 0)
		if !w.useResidentExperienceItem(e) || e.addExp.secs == 0 || w.countItem(e, placeholderExperienceItem) != 0 {
			t.Fatal("the resident should use its experience item while training")
		}
	})
}

func TestResidentSpendRuleChoosesWithinBudget(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		r := p.resident
		r.training.points = 1000
		r.disposition.Risk = 2 // normal: 10%
		e.pets.Pets[0] = w.residentLevelOnePet(w.residentTemplateEnemy(161), e.char.ID)
		e.pets.Battle = 0
		if !w.stepResidentBehaviorSpend(e) {
			t.Fatal("a weak battle pet should trigger an exchange by rule without a model")
		}
		last := r.ledger.Entries[len(r.ledger.Entries)-1]
		if last.Price > 100 || last.Decider != "规则" {
			t.Fatalf("a normal resident spends at most 10%%: %+v", last)
		}
	})
}

func eliminationFixture(t *testing.T, residents int) (*World, []*aiActorProfile, *time.Time) {
	t.Helper()
	return initEliminationFixture(t, residents, nil)
}

func initEliminationFixture(t *testing.T, residents int, init func(*World, []*aiActorProfile, time.Time)) (*World, []*aiActorProfile, *time.Time) {
	t.Helper()
	w, _, _ := setup(t)
	now := new(time.Time)
	var profiles []*aiActorProfile
	w.Do(func() {
		// 06:30 in Phoenix: the latest round is 06:00.
		*now = time.Date(2026, 12, 9, 13, 30, 0, 0, time.UTC)
		w.now = func() time.Time { return *now }
		if err := w.LoadAIActors(t.Context(), 1, residents); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentElimination()
		w.RecordAIHistory = true
		profiles = w.aiActors.profiles[aiCompanionProfiles:]
		for i, p := range profiles {
			w.placeAIActor(p, fishingVillage, 91+i, 90)
			p.resident.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-48 * time.Hour)}
			p.resident.training.points = float64(1000 + 100*i)
			p.resident.ledger.Marks = []residentScoreMark{{At: now.Add(-25 * time.Hour), Net: float64(900 + 100*i)}}
		}
		if init != nil {
			init(w, profiles, *now)
		}
	})
	return w, profiles, now
}

func eliminated(profiles []*aiActorProfile, cause string) []int {
	var out []int
	for i, p := range profiles {
		if why := p.resident.livelihood.Reincarnate; why != nil && why.Cause == cause {
			out = append(out, i)
		}
	}
	return out
}

func TestResidentEliminationScheduleSurvivesRestart(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() {
		now := time.Date(2026, 12, 9, 13, 30, 0, 0, time.UTC)
		w.now = func() time.Time { return now }
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentElimination()
		roster := w.aiActors
		slot := time.Date(2026, 12, 9, 13, 0, 0, 0, time.UTC)
		if !roster.residentEliminationSlot(now).Equal(slot) ||
			!roster.residentEliminationSlot(time.Date(2026, 12, 9, 6, 59, 0, 0, time.UTC)).Equal(time.Date(2026, 12, 9, 1, 0, 0, 0, time.UTC)) {
			t.Fatal("rounds run at 00/06/12/18 Phoenix time, which is 07/13/19/01 UTC")
		}
		if !roster.elimination.Last.Equal(slot) {
			t.Fatal("a fresh deployment waits for the next round instead of running one immediately")
		}
		// A restart after a missed round runs it exactly once.
		raw, _ := json.Marshal(residentEliminationState{Last: slot.Add(-6 * time.Hour)})
		if err := db.PutKV(t.Context(), residentEliminationKV(1), string(raw)); err != nil {
			t.Fatal(err)
		}
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableResidentElimination()
		// The round waits until the line's residents are back in the world.
		w.runResidentEliminationRound()
		if len(w.aiActors.elimination.Rounds) != 0 {
			t.Fatal("a catch-up round waits for residents to log in")
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.placeAIActor(p, fishingVillage, 91, 90)
		p.resident.livelihood = &residentLivelihood{Generation: 1, Started: now}
		w.runResidentEliminationRound()
		w.runResidentEliminationRound()
		if rounds := w.aiActors.elimination.Rounds; len(rounds) != 1 || !w.aiActors.elimination.Last.Equal(slot) {
			t.Fatalf("expected exactly one catch-up round, got %d", len(rounds))
		}
		now = slot.Add(6 * time.Hour)
		w.runResidentEliminationRound()
		if len(w.aiActors.elimination.Rounds) != 2 {
			t.Fatal("the next scheduled time starts the next round")
		}
	})
}

func TestResidentEliminationTakesEveryNegativeThenTheBottomOne(t *testing.T) {
	w, profiles, _ := eliminationFixture(t, 11)
	w.Do(func() {
		held := w.now().Add(-residentNegativeHold)
		profiles[0].resident.training.points = -5
		profiles[0].resident.ledger.NegativeSince = held
		profiles[1].resident.training.points = 100
		profiles[1].resident.ledger.Spent = 150 // spending counts toward a negative score
		profiles[1].resident.ledger.NegativeSince = held
		profiles[2].resident.livelihood.Started = w.now().Add(-10 * time.Minute)
		profiles[2].resident.training.points = -1 // a brand-new life keeps its grace period
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if got := eliminated(profiles, "负分淘汰"); len(got) != 2 || got[0] != 0 || got[1] != 1 {
			t.Fatalf("every mature negative resident goes: %v", got)
		}
		// Pool: residents 3..10, eight in all, each up 100 in a day. The
		// lowest is not a fast riser, so it goes.
		if got := eliminated(profiles, "末尾淘汰"); len(got) != 1 || got[0] != 3 {
			t.Fatalf("the lowest eligible resident goes: %v", got)
		}
		round := w.aiActors.elimination.Rounds[0]
		if round.Negative != 2 || round.Bottom != 1 || round.Pool != 8 {
			t.Fatalf("the round summary is aggregate only: %+v", round)
		}
		if !w.reviewResidentReincarnation(profiles[3].entity) || profiles[3].resident.livelihood.Generation != 2 {
			t.Fatal("the queued reincarnation replaces the career")
		}
	})
}

func TestResidentBottomEliminationReprievesFastRiser(t *testing.T) {
	w, profiles, _ := eliminationFixture(t, 9)
	w.Do(func() {
		// The bottom resident rose 800 in a day, the top of the pool.
		profiles[0].resident.ledger.Marks[0].Net = 200
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if got := eliminated(profiles, "末尾淘汰"); len(got) != 1 || got[0] != 1 || !w.aiActors.elimination.Rounds[0].Reprieve {
			t.Fatalf("a fast riser is spared once and the next-lowest goes: %v", got)
		}
	})
}

func TestResidentBottomEliminationNeedsFullPool(t *testing.T) {
	w, profiles, _ := eliminationFixture(t, 8)
	w.Do(func() {
		profiles[7].resident.livelihood.Started = w.now().Add(-time.Hour) // a protected new life
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if got := eliminated(profiles, "末尾淘汰"); len(got) != 0 || w.aiActors.elimination.Rounds[0].Pool != 7 {
			t.Fatalf("eight eligible residents are needed: %v", got)
		}
	})
	w2, profiles2, _ := eliminationFixture(t, 9)
	w2.Do(func() {
		profiles2[8].resident.livelihood.Started = w2.now().Add(-time.Hour)
		w2.aiActors.elimination.Last = time.Time{}
		w2.runResidentEliminationRound()
		if got := eliminated(profiles2, "末尾淘汰"); len(got) != 1 || got[0] != 0 {
			t.Fatalf("with eight eligible residents the bottom one goes: %v", got)
		}
	})
}

func TestResidentGiftPetFollowsPolicy(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		catalog := w.residentPetCatalog()
		p := w.aiActors.profiles[aiCompanionProfiles]
		if stage := p.resident.ledger.GiftStage; stage == nil || *stage != 0 ||
			residentInventoryCount(parseInventory(p.char.Items), placeholderExperienceItem) == 0 {
			t.Fatal("a new resident is owed a gift pet and gets the starter items")
		}
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		give := func(stage string, grades []string) {
			t.Helper()
			before := e.pets.freeCount()
			if !w.stepResidentGiftPet(e) || e.pets.freeCount() != before-1 || p.resident.ledger.GiftStage != nil {
				t.Fatalf("%s: the gift pet should be delivered", stage)
			}
			var found bool
			for _, pet := range e.pets.Pets {
				for _, offer := range catalog.offers {
					if pet != nil && offer.kind == "pet" && pet.TempNo == offer.template && pet.Level == 1 &&
						slices.Contains(grades, offer.grade) {
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("%s: the gift should come from %v", stage, grades)
			}
		}
		give("new resident", []string{"C", "C-"})
		for generation, grades := range map[int][]string{2: {"C", "C-", "C+"}, 3: {"C", "C-", "B+", "B", "B-"},
			11: {"A", "B+", "B", "B-", "C+", "C", "C-"}} {
			p.resident.livelihood = &residentLivelihood{Generation: generation - 1, Started: w.now().Add(-time.Hour),
				Reincarnate: &residentReincarnation{Cause: "测试"}}
			if !w.replaceResidentCareer(e, 0) {
				t.Fatalf("replacement to generation %d failed", generation)
			}
			if residentInventoryCount(parseInventory(p.char.Items), placeholderExperienceItem) < 3 {
				t.Fatal("reincarnation adds the rebirth experience items")
			}
			e = w.placeAIActor(p, fishingVillage, 91, 90)
			e.pets = parsePets("")
			give(fmt.Sprintf("generation %d", generation), grades)
		}
	})
}

func residentInventoryCount(inv *inventory, id int) int {
	n := 0
	for _, item := range inv {
		if item != nil && item.ID == id {
			n += max(1, item.Pile)
		}
	}
	return n
}

func TestResidentPetCatalogValidatesEntries(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		catalog := w.residentPetCatalog()
		var file residentPetExchangeFile
		if err := json.Unmarshal(residentPetExchangeJSON, &file); err != nil {
			t.Fatal(err)
		}
		if want := len(file.Entries) + len(file.ItemEntries); len(catalog.offers) != want {
			t.Fatalf("every whitelisted entry should pass validation against the game data: %d of %d", len(catalog.offers), want)
		}
		count := func(offers []*residentExchangeOffer, grades ...string) int {
			n := 0
			for _, offer := range offers {
				if slices.Contains(grades, offer.grade) {
					n++
				}
			}
			return n
		}
		for stage, want := range map[int]map[string]int{
			0:  {"C,C-": 10},
			1:  {"C,C-": 10, "C+": 10},
			2:  {"C,C-": 5, "B+,B,B-": 5},
			9:  {"C,C-": 5, "B+,B,B-": 5},
			10: {"A": 3, "B+": 3, "B": 3, "B-": 3, "C+": 3, "C": 3, "C-": 3},
			40: {"A": 3, "B+": 3, "B": 3, "B-": 3, "C+": 3, "C": 3, "C-": 3},
		} {
			offers, total, seen := w.residentGiftCandidates(catalog, stage), 0, map[int]bool{}
			for grades, n := range want {
				if got := count(offers, strings.Split(grades, ",")...); got != n {
					t.Fatalf("life %d should draw %d of %s, got %d", stage+1, n, grades, got)
				}
				total += n
			}
			for _, offer := range offers {
				if seen[offer.template] || offer.giftEnemy == nil || offer.giftEnemy.TempNo != offer.template {
					t.Fatalf("life %d: candidates must be distinct level-1 pets", stage+1)
				}
				seen[offer.template] = true
			}
			if len(offers) != total {
				t.Fatalf("life %d: %d candidates, want %d", stage+1, len(offers), total)
			}
		}
		// #2061 has no enemy definition; the exchange builds it from the template.
		if w.game.Battle.Temps[2061] != nil {
			pet := w.residentLevelOnePet(w.residentTemplateEnemy(2061), 0)
			if pet.TempNo != 2061 || pet.Level != 1 || pet.HP <= 0 {
				t.Fatalf("a template without an enemy definition should still yield a level-1 pet: %+v", pet)
			}
		}
	})
}

func TestResidentNegativeEliminationNeedsTwoHours(t *testing.T) {
	w, profiles, now := eliminationFixture(t, 3)
	w.Do(func() {
		r := profiles[0].resident
		e := profiles[0].entity
		r.training.points = -20
		*now = now.Add(time.Minute)
		w.reviewResidentLivelihood(e)
		since := r.ledger.NegativeSince
		if since.IsZero() {
			t.Fatal("the review should note when the score went negative")
		}
		if saved := w.aiActorSnapshot(e, e.char); saved.BehaviorLedger == nil || !saved.BehaviorLedger.NegativeSince.Equal(since) {
			t.Fatal("the negative clock belongs in the save")
		}
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if r.livelihood.Reincarnate != nil || w.aiActors.elimination.Rounds[0].Recent != 1 {
			t.Fatal("a resident negative for under two hours is spared this round")
		}
		// Recovery resets the clock.
		*now = now.Add(time.Hour)
		r.training.points = 10
		*now = now.Add(time.Minute)
		w.reviewResidentLivelihood(e)
		if !r.ledger.NegativeSince.IsZero() {
			t.Fatal("returning to zero or above clears the negative clock")
		}
		r.training.points = -20
		*now = now.Add(time.Minute)
		w.reviewResidentLivelihood(e)
		restarted := r.ledger.NegativeSince
		*now = since.Add(residentNegativeHold + time.Minute)
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if r.livelihood.Reincarnate != nil {
			t.Fatal("the clock restarts after a recovery")
		}
		*now = restarted.Add(residentNegativeHold)
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if why := r.livelihood.Reincarnate; why == nil || why.Cause != "负分淘汰" {
			t.Fatal("two hours of continuous negative score is eliminated")
		}
	})
}

func TestResidentItemCatalogFollowsOwnerGrades(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		var file residentPetExchangeFile
		if err := json.Unmarshal(residentPetExchangeJSON, &file); err != nil {
			t.Fatal(err)
		}
		seen, grades := map[int]bool{}, map[string]int{}
		for _, entry := range file.ItemEntries {
			if seen[entry.Item] {
				t.Fatalf("item %d is listed twice", entry.Item)
			}
			seen[entry.Item] = true
			grades[entry.Grade]++
			if entry.OwnerPrice != (entry.Item == 26373) || !entry.OwnerPrice && entry.Price != file.ItemPrices[entry.Grade] {
				t.Fatalf("item %d: grade %s should cost %d, not %d", entry.Item, entry.Grade, file.ItemPrices[entry.Grade], entry.Price)
			}
		}
		for _, grade := range []string{"A+", "A", "A-", "B+", "B", "B-", "B--", "C", "D+", "D", "E"} {
			if grades[grade] == 0 {
				t.Fatalf("grade %s should have item offers: %v", grade, grades)
			}
		}
		items, sets, kinds := 0, 0, map[string]int{}
		for _, offer := range w.residentPetCatalog().offers {
			if offer.kind != "item" {
				continue
			}
			items++
			def, kind := offer.item, w.residentItemUseKind(offer.item)
			kinds[kind]++
			switch {
			case kind == "":
				t.Fatalf("item %d has no resident use step", def.ID)
			case def.Type == data.ItemJewel || def.Type >= data.ItemPetHead && def.Type <= data.ItemPetFin:
				t.Fatalf("gems and pet gear have no resident use step: %d", def.ID)
			}
			if strings.Contains(def.Name, "LV") && slices.ContainsFunc([]string{"碧华", "褐那", "洛炎", "温特"},
				func(set string) bool { return strings.HasPrefix(def.Name, set) }) {
				sets++
			}
		}
		// The owner included the LV1–5 sets at their own grades (#531).
		if sets != 100 {
			t.Fatalf("the 100 LV1–5 set pieces should be listed, got %d", sets)
		}
		if items != len(file.ItemEntries) {
			t.Fatalf("every listed item should load: %d of %d", items, len(file.ItemEntries))
		}
		for _, kind := range []string{"equip", "exp", "manual", "ride", "recovery"} {
			if kinds[kind] == 0 {
				t.Fatalf("expected %s items in the catalog: %v", kind, kinds)
			}
		}
		if ring := residentOffer(w, "item", 26373); ring == nil || ring.price != 600 || ring.tier != "item:A+" {
			t.Fatalf("the owner priced #26373 at 600, once per life: %+v", ring)
		}
	})
}

func TestResidentItemOfferIsCandidateWhenUsableAndAffordable(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		r := p.resident
		r.training.points = 2000
		var gear *residentExchangeOffer
		for _, offer := range w.residentPetCatalog().offers {
			if offer.kind == "item" && w.residentItemUseKind(offer.item) == "equip" && offer.price <= 100 {
				if _, why := w.residentItemUse(e, offer.item); why == "" {
					gear = offer
					break
				}
			}
		}
		if gear == nil {
			t.Fatal("a level-20 resident with nothing worn should be able to wear some listed gear")
		}
		open, _ := w.residentSpendCandidates(e, 2000)
		if !slices.Contains(open, gear) {
			t.Fatalf("usable, affordable gear %d should be a candidate", gear.id())
		}
		if use, _ := w.residentItemUse(e, gear.item); !strings.Contains(use, "换上") {
			t.Fatalf("the candidate should say how it is used: %q", use)
		}
		// Over budget: blocked by budget.
		if code, _, _ := w.residentSpendBlockReason(e, gear, float64(gear.price-1)); code != spendBlockBudget {
			t.Fatalf("gear over budget should be blocked by budget, got %d", code)
		}
		// Already wearing the same piece: nothing to gain, so not usable.
		target := residentGearSlot(e, gear.item, w.residentItemValue)
		e.inv[target] = w.newItem(gear.item)
		for i := range e.inv[target].Mods {
			e.inv[target].Mods[i] = gear.item.Mods[i][1]
		}
		if code, _, _ := w.residentSpendBlockReason(e, gear, 2000); code != spendBlockUnusable {
			t.Fatalf("gear no better than what is worn should be unusable, got %d", code)
		}
		e.inv[target] = nil
		if !w.commitResidentExchange(e, gear, "测试", "规则", "") || w.countItem(e, gear.item.ID) != 1 {
			t.Fatal("expected the gear exchange")
		}
		if code, _, _ := w.residentSpendBlockReason(e, gear, 2000); code != spendBlockTaken && code != spendBlockCooldown {
			t.Fatalf("an exchanged item should not be offered again this life, got %d", code)
		}
	})
}

func TestResidentSpendFunnelSplitsNoCandidates(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		r := p.resident
		funnel := &w.aiActors.spendFunnel
		// Full pet slots and a full bag with points to spare.
		r.training.points = 2000
		for i := range e.pets.Pets {
			e.pets.Pets[i] = w.residentLevelOnePet(w.residentTemplateEnemy(161), e.char.ID)
		}
		e.pets.Battle = 0
		filler := w.game.Items[placeholderExperienceItem]
		for w.addItem(e.inv, w.newItem(filler)) >= 0 {
		}
		if w.stepResidentBehaviorSpend(e) || funnel.NoCandidates != 1 {
			t.Fatalf("nothing should be open: %+v", funnel)
		}
		if funnel.NoCandidatesPet.PetsFull != 1 || funnel.NoCandidatesItem.BagFull != 1 {
			t.Fatalf("full pet slots and a full bag should be recorded: pet %+v item %+v",
				funnel.NoCandidatesPet, funnel.NoCandidatesItem)
		}
		// Room everywhere but too few points.
		e.pets = parsePets("")
		e.inv = &inventory{}
		r.training.points = 5
		r.nextBehaviorSpend = time.Time{}
		if w.stepResidentBehaviorSpend(e) || funnel.NoCandidates != 2 {
			t.Fatalf("nothing should be affordable: %+v", funnel)
		}
		if funnel.NoCandidatesPet.Budget != 1 || funnel.NoCandidatesItem.Budget != 1 {
			t.Fatalf("too few points should be recorded as budget: pet %+v item %+v",
				funnel.NoCandidatesPet, funnel.NoCandidatesItem)
		}
	})
}

// A delivery that fails returns its daily slot, so the next offer in the same
// tier can still take the last slot of the day (#618, #649 review). One case
// each for an ordinary item, a pet box and a direct pet.
func TestResidentFailedDeliveryLeavesTheTierSlotForTheNextOffer(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		p.resident.training.points = 5000
		pair := func(match func(*residentExchangeOffer) bool) (a, b *residentExchangeOffer) {
			seen := map[string]*residentExchangeOffer{}
			for _, offer := range w.residentPetCatalog().offers {
				if !match(offer) {
					continue
				}
				if first := seen[offer.tier]; first != nil && first.id() != offer.id() && (offer.box == nil || offer.box != first.box) {
					return first, offer
				}
				if seen[offer.tier] == nil {
					seen[offer.tier] = offer
				}
			}
			t.Fatal("the catalog needs two offers of one tier")
			return nil, nil
		}
		fillBag := func() {
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(w.game.Items[placeholderExperienceItem])
			}
		}
		fillPets := func() {
			for i := range e.pets.Pets {
				e.pets.Pets[i] = &Pet{Name: "占位"}
			}
		}
		cases := []struct {
			name       string
			match      func(*residentExchangeOffer) bool
			block, fix func()
		}{
			{"item", func(o *residentExchangeOffer) bool { return o.kind == "item" && o.tier == "item:B-" }, fillBag,
				func() { e.inv[data.EquipSlots] = nil }},
			{"box", func(o *residentExchangeOffer) bool { return o.kind == "pet" && o.box != nil }, fillBag,
				func() { e.inv[data.EquipSlots] = nil }},
			{"pet", func(o *residentExchangeOffer) bool { return o.kind == "pet" && o.box == nil }, fillPets,
				func() { e.pets.Pets[0] = nil }},
		}
		for _, c := range cases {
			first, next := pair(c.match)
			e.inv, e.pets = &inventory{}, parsePets("")
			day, q := w.residentExchangeDay(), w.aiActors.exchangeQuota
			daily := residentSpendLimits[first.tier].daily
			q.Day, q.Counts = day, map[string]int{first.tier: daily - 1}
			risk := w.residentSpendRisk(e)
			c.block()
			if w.deliverResidentExchange(e, first, risk, "测试", "规则", "") {
				t.Fatalf("%s: a full bag or pet list cannot take the exchange", c.name)
			}
			if _, counts := q.snapshot(); counts[first.tier] != daily-1 {
				t.Fatalf("%s: the failed delivery must return its slot: %v", c.name, counts)
			}
			c.fix()
			if !w.deliverResidentExchange(e, next, risk, "测试", "规则", "") {
				t.Fatalf("%s: the next offer in the tier should take the last daily slot", c.name)
			}
			if _, counts := q.snapshot(); counts[first.tier] != daily {
				t.Fatalf("%s: the delivered exchange keeps its slot: %v", c.name, counts)
			}
		}
	})
}

func TestResidentSpendBudgetFloorCoversTheCheapestPet(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		// Simulate the world tick between setup and the first explicit purchase.
		w.tickAIActors()
		if w.aiActors.spendFunnel.Considered.Total != 0 || w.now().Before(p.resident.nextBehaviorSpend) {
			t.Errorf("background tick reached exchange before points setup: considered=%d cooling=%t", w.aiActors.spendFunnel.Considered.Total, w.now().Before(p.resident.nextBehaviorSpend))
		}
		r := p.resident
		r.disposition.Risk = 0 // cautious: 5%
		cheapest := float64(w.residentPetCatalog().cheapestPet)
		if cheapest != 30 {
			t.Fatalf("the cheapest pet costs 30 (C-), got %v", cheapest)
		}
		r.training.points = 300 // 5% is 15
		if budget, temper := w.residentSpendBudgetFor(e, residentSpendRisk{}); budget != cheapest || !strings.Contains(temper, "保底") {
			t.Fatalf("a cautious resident with 300 points should afford the cheapest pet: %v %q", budget, temper)
		}
		r.training.points = 140 // below five times the price
		if budget, _ := w.residentSpendBudgetFor(e, residentSpendRisk{}); budget >= cheapest {
			t.Fatalf("the floor needs five times the price in points: %v", budget)
		}
		r.training.points = 1000 // 5% is already above the floor
		if budget, _ := w.residentSpendBudgetFor(e, residentSpendRisk{}); budget != 50 {
			t.Fatalf("the floor never lowers a budget: %v", budget)
		}
		// Counted in the funnel: a cautious resident with 300 points and no
		// pet raises its budget to 30 and buys the 30-point pet.
		r.training.points = 300
		funnel := &w.aiActors.spendFunnel
		if !w.stepResidentBehaviorSpend(e) || funnel.FloorRaised != 1 || funnel.FloorExchanged != 1 {
			t.Fatalf("the floor should be counted when it raises the budget and when it pays: %+v %+v", funnel, r.ledger.Entries)
		}
		if last := r.ledger.Entries[len(r.ledger.Entries)-1]; last.Price != cheapest {
			t.Fatalf("the floor buys the cheapest tier: %+v", last)
		}
	})
}

func TestResidentSpendChecksBattleReserve(t *testing.T) {
	w, p, e, _ := residentExchangeFixture(t)
	w.Do(func() {
		e.char.Level, e.char.Charm = 80, 100
		trainee := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[1], 60, 10), e.char.ID)
		reserve := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[1], 70, 10), e.char.ID)
		reserve.VariableAI, reserve.HP = 10000, w.petMaxHP(reserve)
		e.pets.Battle, e.pets.Pets[0], e.pets.Pets[1] = 0, trainee, reserve
		r := p.resident
		r.training.points = 130
		check := func(name string, want int) {
			t.Helper()
			if why, got := w.residentSpendTrigger(e); got != want || e.pets.Battle != 0 {
				t.Errorf("%s: trigger %d (%s), want %d, battle %d", name, got, why, want, e.pets.Battle)
			}
		}
		trainee.LimitLevel = trainee.Level + 5
		check("still growing", spendTriggerWeakPet)
		trainee.LimitLevel = trainee.Level
		check("healthy reserve at level boundary", spendTriggerNone)
		full := reserve.HP
		reserve.HP = (full + 1) / 2
		check("recoverable reserve", spendTriggerNone)
		reserve.HP = full
		r.stall.count = residentSpendStalls
		for _, reason := range []string{residentVillageWait, residentTrainingRouteStall} {
			r.stall.key.Kind = reason
			check(reason, spendTriggerNone)
		}
		if w.stepResidentBehaviorSpend(e) || r.ledger.Spent != 0 || e.pets.Battle != 0 {
			t.Error("spent or switched while raising trainee")
		}
		r.stall.key.Kind = "other"
		check("other stall", spendTriggerStall)
		r.stall.key.Kind = residentVillageWait
		r.training.points = residentSpendSurplus
		check("surplus while waiting", spendTriggerSurplus)
		r.stall.count = 0
		r.training.points = residentSpendSurplus
		check("surplus", spendTriggerSurplus)
		r.training.points = 130
		e.pets.Ride = 1
		check("ridden", spendTriggerWeakPet)
		e.pets.Ride = -1
		e.pets.Standby = 2
		check("standby", spendTriggerWeakPet)
		e.pets.Standby = 0
		good := *reserve
		for _, tc := range []struct {
			name   string
			change func(*Pet)
		}{
			{"low level", func(p *Pet) { p.Level-- }},
			{"low HP", func(p *Pet) { p.HP = 1 }},
			{"low loyalty", func(p *Pet) { p.VariableAI = -10000 }},
			{"away", func(p *Pet) { p.Away = true }},
			{"commission", func(p *Pet) { p.CommissionID = 1 }},
		} {
			*reserve = good
			tc.change(reserve)
			check(tc.name, spendTriggerWeakPet)
		}
		*reserve = good
		e.pets.Pets[0] = nil
		check("no active pet", spendTriggerNoPet)
	})
}
