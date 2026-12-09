package world

import (
	"encoding/json"
	"testing"
	"time"
)

var scoreTestStart = time.Date(2026, 12, 9, 15, 0, 0, 0, time.UTC) // 08:00 in Phoenix

func TestResidentScoreBookEarnsByTheTable(t *testing.T) {
	now := scoreTestStart
	b := newResidentScoreBook(now, 1, 0, 0)
	if b.balance() != 500 {
		t.Fatalf("a life starts at 500: %v", b.balance())
	}
	for _, c := range []struct {
		level  int
		points float64
	}{{2, 5}, {29, 5}, {30, 20}, {59, 20}, {60, 40}, {120, 40}} {
		if got := residentLevelPoints(c.level); got != c.points {
			t.Fatalf("level %d: %v, want %v", c.level, got, c.points)
		}
	}
	for key, want := range map[string]float64{"quest:7": 30, "challenge:1:2:3:x": 30, "pet-rebirth:9:1": 50,
		"pet-acquired:5": 5, "gear-sale:3": 0, "crafted:4": 0, "ride-licence:2": 0} {
		if _, got := residentMilestoneScore(key, 3); got != want {
			t.Fatalf("%s: %v, want %v", key, got, want)
		}
	}
	if _, got := residentMilestoneScore("knowledge:x", 8); got != 10 {
		t.Fatal("verified training knowledge is +10")
	}
}

func TestResidentScoreBookAntiFarming(t *testing.T) {
	now := scoreTestStart
	b := newResidentScoreBook(now, 1, 0, 0)
	// Rule 1: only the first three interactions with one counterparty a day.
	for i := range 4 {
		got := b.apply(now, residentScoreEvent{Kind: scoreHelp, Points: 2, Peer: "peer"})
		if want := map[bool]float64{true: 2, false: 0}[i < 3]; got != want {
			t.Fatalf("interaction %d with one peer: %v, want %v", i+1, got, want)
		}
	}
	// Rule 2: ten in full, the next twenty at half, then nothing.
	var total float64
	for i := range 35 {
		total += b.apply(now, residentScoreEvent{Kind: scoreFreight, Points: 10})
		if i == 9 && total != 100 || i == 29 && total != 200 {
			t.Fatalf("after %d deliveries: %v", i+1, total)
		}
	}
	if total != 200 {
		t.Fatalf("deliveries past thirty earn nothing: %v", total)
	}
	// Levels are exempt from rule 2.
	for range 40 {
		if b.apply(now, residentScoreEvent{Kind: scoreLevel, Points: 5}) != 5 {
			t.Fatal("level-ups are not capped")
		}
	}
	// A new day resets the counters.
	if b.apply(now.Add(24*time.Hour), residentScoreEvent{Kind: scoreHelp, Points: 2, Peer: "peer"}) != 2 {
		t.Fatal("the per-peer count resets each day")
	}
	// Rule 3: the same thing back within 24 hours earns nothing, again is reneging.
	b = newResidentScoreBook(now, 1, 0, 0)
	if b.apply(now, residentScoreEvent{Kind: scoreTrade, Points: 3, Peer: "a", Item: "pet:1"}) != 3 {
		t.Fatal("the first trade of a thing earns")
	}
	if b.apply(now.Add(time.Hour), residentScoreEvent{Kind: scoreTrade, Points: 3, Peer: "b", Item: "pet:1"}) != 0 {
		t.Fatal("the same thing back within 24 hours earns nothing")
	}
	if b.apply(now.Add(2*time.Hour), residentScoreEvent{Kind: scoreTrade, Points: 3, Peer: "c", Item: "pet:1"}) != residentRenegePenalty {
		t.Fatal("flipping it again is reneging")
	}
	if b.apply(now.Add(30*time.Hour), residentScoreEvent{Kind: scoreTrade, Points: 3, Peer: "d", Item: "pet:1"}) != 3 {
		t.Fatal("after 24 hours the thing trades normally again")
	}
}

func TestResidentScoreBookChargesFallsAndStalls(t *testing.T) {
	now := scoreTestStart
	b := newResidentScoreBook(now, 1, 0, 0)
	var falls []float64
	for i := range 5 {
		falls = append(falls, b.deathPoints(now.Add(time.Duration(i)*time.Minute)))
	}
	if want := []float64{-5, -5, -5, -10, -10}; !equalFloats(falls, want) {
		t.Fatalf("falls within an hour: %v, want %v", falls, want)
	}
	if b.deathPoints(now.Add(2*time.Hour)) != -5 {
		t.Fatal("falls older than an hour no longer count")
	}
	// Stall: nothing for two hours, then -5 for each further hour.
	b = newResidentScoreBook(now, 1, 0, 0)
	if b.stall(now.Add(2*time.Hour+59*time.Minute)) != 0 {
		t.Fatal("no charge before the third hour ends")
	}
	if b.stall(now.Add(3*time.Hour)) != -5 || b.stall(now.Add(3*time.Hour+30*time.Minute)) != 0 {
		t.Fatal("one charge per hour after two hours")
	}
	if b.stall(now.Add(5*time.Hour)) != -10 {
		t.Fatal("missed hours are charged together")
	}
	b.apply(now.Add(5*time.Hour), residentScoreEvent{Kind: scoreLevel, Points: 5})
	if b.stall(now.Add(7*time.Hour+30*time.Minute)) != 0 || b.stall(now.Add(8*time.Hour)) != -5 {
		t.Fatal("earning again restarts the two-hour clock")
	}
	// At most 110 a day.
	b = newResidentScoreBook(now, 1, 0, 0)
	var lost float64
	for h := 3; h <= 16; h++ { // 08:00 + 16 h stays on the same Phoenix day
		lost += b.stall(now.Add(time.Duration(h) * time.Hour))
	}
	if lost != -70 {
		t.Fatalf("fourteen hours of stall: %v", lost)
	}
	// Quiet since 20:00 the day before; at 23:00, 25 hours are due at once.
	b = newResidentScoreBook(now.Add(-12*time.Hour), 1, 0, 0)
	lost = b.stall(now.Add(15 * time.Hour))
	if lost != -residentStallDayCap {
		t.Fatalf("a day's stall is capped at 110: %v", lost)
	}
}

func equalFloats(a, b []float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func scoreV2Fixture(t *testing.T, residents int) (*World, []*aiActorProfile, *time.Time) {
	t.Helper()
	w, profiles, now := eliminationFixture(t, residents)
	w.Do(func() {
		w.EnableResidentScoreV2()
	})
	return w, profiles, now
}

func TestResidentScoreV2ResetsAndArchivesTheOldScore(t *testing.T) {
	w, profiles, _ := scoreV2Fixture(t, 2)
	w.Do(func() {
		r := profiles[1].resident
		b := r.ledger.Score
		if b == nil || b.balance() != 500 || r.netPoints() != 500 {
			t.Fatal("every resident restarts at 500")
		}
		if b.Legacy == nil || b.Legacy.Net != 1100 {
			t.Fatalf("the old score is archived: %+v", b.Legacy)
		}
		// Old components no longer move the balance; spending does.
		r.training.points += 1000
		r.ledger.Spent = 80
		if r.netPoints() != 420 {
			t.Fatalf("balance = 500 + points - spent: %v", r.netPoints())
		}
		e := profiles[1].entity
		saved := w.aiActorSnapshot(e, e.char)
		if saved.behaviorTotal() != 420 {
			t.Fatalf("the saved total is the v2 balance: %v", saved.behaviorTotal())
		}
		raw, err := json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		var back aiActorSave
		if err := json.Unmarshal(raw, &back); err != nil {
			t.Fatal(err)
		}
		if back.BehaviorLedger.Score == nil || back.BehaviorLedger.Score.Legacy.Net != 1100 || back.behaviorTotal() != 420 {
			t.Fatal("the book survives save and load")
		}
		// Enabling again does not reset an existing book.
		b.Points = 7
		w.EnableResidentScoreV2()
		if r.ledger.Score.Points != 7 {
			t.Fatal("the reset happens once")
		}
		if w.aiActors.elimination.ScoreSince.IsZero() {
			t.Fatal("the line remembers when v2 started")
		}
	})
}

func TestResidentScoreV2SettlesProgress(t *testing.T) {
	w, profiles, now := scoreV2Fixture(t, 1)
	w.Do(func() {
		p := profiles[0]
		e, r := p.entity, p.resident
		b := r.ledger.Score
		b.Maps = []int{e.floor}
		b.Level, e.char.Level = 28, 31
		w.settleResidentScore(e)
		if b.Points != 5+20+20 {
			t.Fatalf("levels 29, 30 and 31: %v", b.Points)
		}
		// A character rebirth: +100, then re-levelling below the old peak is +2.
		e.char.Trans, e.char.Level = 1, 3
		w.settleResidentScore(e)
		if b.Points != 45+100+2+2 || b.Peak != 31 {
			t.Fatalf("rebirth and re-levelling: %v peak %d", b.Points, b.Peak)
		}
		// A new map is +5 per life.
		before := b.Points
		e.floor = 30001
		w.settleResidentScore(e)
		w.settleResidentScore(e)
		if b.Points != before+5 {
			t.Fatalf("a new map: %v", b.Points-before)
		}
		// An overdue debt costs 20 at once and 20 each further day.
		before = b.Points
		r.credit = residentCredit{Lender: "someone", Principal: 100, Due: now.Add(-time.Minute)}
		w.settleResidentScore(e)
		w.settleResidentScore(e)
		if b.Points != before-20 {
			t.Fatalf("overdue debt: %v", b.Points-before)
		}
		r.credit = residentCredit{}
		// Battle losses.
		before = b.Points
		w.chargeResidentBattleLoss(e, residentTrainingScore{Deaths: 1, Defeats: 1, PetDowns: 1})
		if b.Points != before-5-2-1 {
			t.Fatalf("a fall, a defeat and a pet down: %v", b.Points-before)
		}
		// A first quest through the milestone hook.
		before = b.Points
		w.awardResidentMilestone(e, "quest:42", 15)
		w.awardResidentMilestone(e, "quest:42", 15)
		if b.Points != before+30 {
			t.Fatalf("a first quest: %v", b.Points-before)
		}
		// Stall: three quiet hours cost 5.
		before = b.Points
		*now = now.Add(3 * time.Hour)
		w.settleResidentScore(e)
		if b.Points != before-5 {
			t.Fatalf("stall: %v", b.Points-before)
		}
	})
}

func TestResidentScoreV2EliminationRanksByBalance(t *testing.T) {
	w, profiles, now := scoreV2Fixture(t, 10)
	w.Do(func() {
		since := w.aiActors.elimination.ScoreSince
		for i, p := range profiles {
			p.resident.ledger.Score.Points = float64(10 * i)
			p.resident.ledger.Score.LastEarn = *now
		}
		// Residents 0 and 1 tie for the lowest balance; 1 has stalled longer.
		profiles[1].resident.ledger.Score.Points = 0
		profiles[1].resident.ledger.Score.LastEarn = now.Add(-5 * time.Hour)
		// Within a day of the reset, the round only records.
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if got := eliminated(profiles, "末尾淘汰"); len(got) != 0 || !w.aiActors.elimination.Rounds[0].Waiting {
			t.Fatalf("bottom elimination waits a day after the reset: %v", got)
		}
		*now = since.Add(24 * time.Hour)
		for _, p := range profiles {
			p.resident.ledger.Marks = nil
		}
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if got := eliminated(profiles, "末尾淘汰"); len(got) != 1 || got[0] != 1 {
			t.Fatalf("the tie goes to the longest stall: %v", got)
		}
		// A negative balance still needs two hours.
		p := profiles[5]
		p.resident.ledger.Score.Points = -600
		*now = now.Add(6 * time.Hour)
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if p.resident.livelihood.Reincarnate != nil {
			t.Fatal("a fresh negative balance is spared")
		}
		*now = now.Add(2 * time.Hour)
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if why := p.resident.livelihood.Reincarnate; why == nil || why.Cause != "负分淘汰" {
			t.Fatal("two hours below zero is eliminated")
		}
		// The next life starts at 500 again.
		if !w.reviewResidentReincarnation(p.entity) {
			t.Fatal("the queued reincarnation replaces the career")
		}
		if b := p.resident.ledger.Score; b == nil || b.balance() != 500 || b.Legacy != nil || p.resident.netPoints() != 500 {
			t.Fatal("a new life starts at 500 with a fresh book")
		}
	})
}

func TestResidentEliminationWaitsForTheWholeLine(t *testing.T) {
	w, profiles, now := eliminationFixture(t, 9)
	w.Do(func() {
		away := profiles[3]
		w.removeAIActor(away)
		profiles[0].resident.training.points = -5
		profiles[0].resident.ledger.NegativeSince = now.Add(-residentNegativeHold)
		w.aiActors.elimination.Last = time.Time{}
		w.runResidentEliminationRound()
		if len(w.aiActors.elimination.Rounds) != 0 {
			t.Fatal("a round waits while a resident is still logging in")
		}
		*now = now.Add(residentEliminationGather)
		w.runResidentEliminationRound()
		if len(w.aiActors.elimination.Rounds) != 1 || eliminated(profiles, "负分淘汰")[0] != 0 {
			t.Fatal("after ten minutes the round runs with whoever is present")
		}
	})
}

func TestResidentScoreBookCountsPetLevelsOncePerPet(t *testing.T) {
	now := scoreTestStart
	b := newResidentScoreBook(now, 1, 0, 0)
	pet := &Pet{TempNo: 55, GetLevel: 1, Owner: 9, Level: 28, Born: &[4]int{1, 2, 3, 4}}
	if b.petLevel(now, pet) != 0 {
		t.Fatal("a pet first seen counts from its current level")
	}
	pet.Level = 31
	if got := b.petLevel(now, pet); got != 1+3+3 {
		t.Fatalf("levels 29, 30 and 31: %v", got)
	}
	if b.petLevel(now, pet) != 0 {
		t.Fatal("a level counts once")
	}
	pet.Level = 39 // the next day, eight more levels stay under the repeat cap
	if got := b.petLevel(now.Add(24*time.Hour), pet); got != 3*8 {
		t.Fatalf("levels 32 to 39: %v", got)
	}
	old := &Pet{TempNo: 57, Level: 59}
	b.petLevel(now.Add(24*time.Hour), old)
	old.Level = 61
	if got := b.petLevel(now.Add(24*time.Hour), old); got != 6+6 {
		t.Fatalf("levels 60 and 61: %v", got)
	}
	// Another pet of the same species is a different pet.
	other := &Pet{TempNo: 55, GetLevel: 1, Owner: 9, Level: 1, Born: &[4]int{4, 3, 2, 1}}
	b.petLevel(now, other)
	other.Level = 2
	if b.petLevel(now, other) != 1 {
		t.Fatal("each pet counts its own levels")
	}
	// Pet level-ups share the daily repeat cap: 10 full, then half up to 30.
	b = newResidentScoreBook(now, 1, 0, 0)
	pet = &Pet{TempNo: 56, Level: 1}
	b.petLevel(now, pet)
	pet.Level = 41
	if got := b.petLevel(now, pet); got != 10*1+18*0.5+2*1.5 { // levels 2-11 full, 12-31 half, then none
		t.Fatalf("forty pet levels in a day: %v", got)
	}
}
