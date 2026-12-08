package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentLivelihoodWarnsRecoversAndRenews(t *testing.T) {
	w, db, _ := setup(t)
	var key, archive string
	var oldID, newID int64
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		key, oldID = p.key, e.char.ID
		archive = fmt.Sprintf("retired-resident:v1:%s:1", key)
		e.char.Level, e.char.Gold, e.char.EndEvents = 35, 0, "4,17"
		w.saveAIActor(e)
		// Old negative scores establish today's baseline.
		p.resident.training.points = -600
		if w.reviewResidentLivelihood(e) || !p.resident.livelihood.Warned.IsZero() {
			t.Error("an old negative score must not trigger retirement")
		}
		now = now.Add(residentLifeGrace + time.Minute)
		p.resident.training.points = -630
		if w.reviewResidentLivelihood(e) || p.resident.livelihood.Warned.IsZero() {
			t.Error("a real drop with insufficient cash should trigger a warning first")
		}
		now = now.Add(time.Minute)
		p.resident.training.points = -608
		if w.reviewResidentLivelihood(e) || !p.resident.livelihood.Warned.IsZero() {
			t.Error("a successful recovery should stop the countdown")
		}
		now = now.Add(time.Minute)
		p.resident.training.points = -655
		w.reviewResidentLivelihood(e)
		now = now.Add(residentProbationPeriod + time.Minute)
		p.resident.credit = residentCredit{Principal: 30}
		if w.reviewResidentLivelihood(e) {
			t.Error("a new character must not erase an outstanding loan")
		}
		p.resident.credit = residentCredit{}
		for range aiHistoryLimit {
			w.recordAIProfile(p, "石币流水", "旧生涯测试记录")
		}
		now = now.Add(time.Minute)
		if !w.reviewResidentLivelihood(e) || p.entity != nil || w.players[int(oldID)] != nil {
			t.Error("exhausted recovery period should retire the old actor")
			return
		}
		newID = p.char.ID
		if newID == oldID || p.char.Level != 1 || p.char.EndEvents != "" ||
			p.resident.livelihood.Generation != 2 || p.resident.training.points != 0 {
			t.Errorf("the new life must have its own identity and begin at level 1: %+v", p.char)
		}
		if pet := parsePets(p.char.Pets).Pets[0]; pet == nil || pet.Owner != newID {
			t.Error("the replacement should own a newly generated starter")
		}
	})
	if key == "" {
		return
	}
	var retired, current aiActorSave
	for k, into := range map[string]*aiActorSave{key: &current, archive: &retired} {
		raw, err := db.GetKV(t.Context(), k)
		if err != nil || json.Unmarshal([]byte(raw), into) != nil {
			t.Fatalf("reading archived and replacement snapshots for %s: %v", k, err)
		}
	}
	if retired.ID != oldID || retired.Level != 35 || retired.EndEvents != "4,17" || current.ID != newID ||
		current.Livelihood == nil || current.Livelihood.Generation != 2 {
		t.Fatalf("retirement did not preserve the complete old save alongside the replacement")
	}
	if len(retired.History) != aiHistoryLimit || len(current.History) != aiHistoryLimit {
		t.Fatal("expected both snapshots to preserve the capped history")
	}
	oldEnd, newStart := retired.History[len(retired.History)-1], current.History[len(current.History)-1]
	if oldEnd.Kind != "居民退役" || newStart.Kind != "新生涯" || newStart.Seq != oldEnd.Seq+1 {
		t.Fatalf("old and replacement snapshots do not have distinct history boundaries: %v %v", oldEnd, newStart)
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.startAIResident(p)
		if p.entity == nil || p.entity.char.ID != newID || p.entity.char.Level != 1 {
			t.Error("replacement did not log in after loading the persisted roster")
		}
	})
}

func TestResidentCashReviewReturnsFromRemoteMapWhenAllowed(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, 300, 498, 168)
		e.char.Level, e.char.HP, e.char.Gold = 50, -1, 0
		if w.stepResidentCashReturn(e) {
			t.Error("cash reallocation must follow an actual cash warning")
		}
		p.resident.livelihood = &residentLivelihood{Generation: 1, CashWarning: true}
		crystal := w.newItem(game.Items[2517])
		e.inv[data.EquipSlots] = crystal
		if w.stepResidentCashReturn(e) || e.floor != 300 || e.inv[data.EquipSlots] != crystal {
			t.Error("cash review must respect the quest crystal's native recall restriction")
		}
		e.inv[data.EquipSlots] = nil
		now = now.Add(time.Minute)
		home := w.elderPos(e)
		if !w.stepResidentCashReturn(e) || e.floor != home.Floor || e.x != home.X || e.y != home.Y || e.char.Gold != 0 {
			t.Errorf("expected ordinary recall without any cash transfer, reached %d (%d,%d)", e.floor, e.x, e.y)
		}
	})
}

func TestResidentLivelihoodUsesNewResultsDuringReview(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name      string
		change    float64
		shortCash bool
		result    string
	}{
		{"funded and improving despite old loss", 6, false, "stabilized"},
		{"funded but still losing points", -14, false, "retire"},
		{"cash short but earning points", 9, true, "extended"},
		{"still cash short and making no progress", 0, true, "retire"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			life := residentLivelihood{Started: now.Add(-time.Hour), Best: 200}
			const warnedPoints = 139
			shortfall := 0
			if tc.shortCash {
				shortfall = 40
			}
			if got := life.update(now, warnedPoints, shortfall); got != "warn" {
				t.Fatalf("expected observation at initial drawdown, got %s", got)
			}
			end, points := life.Due, warnedPoints+tc.change
			if got := life.update(end, points, shortfall); got != tc.result {
				t.Fatalf("expected %s at review, got %s", tc.result, got)
			}
			if tc.result == "stabilized" &&
				(life.Best != 200 || life.RiskPeak == nil || *life.RiskPeak != points ||
					life.update(end.Add(time.Minute), points, shortfall) != "") {
				t.Error("stable resident should keep the lifetime record without reliving the old loss")
			}
		})
	}
	life := residentLivelihood{Started: now.Add(-time.Hour), Best: 200,
		Warned: now.Add(-residentProbationPeriod), Due: now}
	if got := life.update(now, 139, 0); got != "renewed" || life.Due.Sub(now) != residentProbationPeriod {
		t.Error("old saved warnings without a score baseline require a fresh observed window")
	}
}

func TestResidentLivelihoodUsesProportionalDrawdownForEstablishedCareer(t *testing.T) {
	now := time.Now()
	const peak, warned, after = 1834.24, 1773.24, 1758.24
	life := residentLivelihood{Started: now.Add(-time.Hour), Best: peak}
	if got := life.update(now, warned, -81604); got != "" {
		t.Fatalf("ordinary score variance should not open a review: %q", got)
	}
	// This is the saved state from the real resident's previous retirement.
	life.Warned, life.Due = now, now.Add(residentProbationPeriod)
	legacyPoints := warned
	life.ReviewPoints = &legacyPoints
	if got := life.update(life.Due, after, -81604); got != "recovered" {
		t.Fatalf("a legacy review should be released after a modest drop: %q", got)
	}
	if got := life.update(now.Add(time.Hour), 1600, -81604); got != "warn" {
		t.Fatalf("a substantial drawdown should still open a review: %q", got)
	}
	if got := life.update(life.Due, 1540, -81604); got != "retire" {
		t.Fatalf("continued substantial losses should still retire the resident: %q", got)
	}
}

func TestResidentLivelihoodReviewsBothMembersOfAnAutonomousTeam(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		leader := w.aiActors.profiles[aiCompanionProfiles]
		follower := w.aiActors.profiles[aiCompanionProfiles+1]
		a := w.placeAIActor(leader, fishingOutskirts, 116, 662)
		b := w.placeAIActor(follower, fishingOutskirts, 117, 662)
		for _, member := range []*entity{a, b} {
			member.char.Level, member.char.Gold, member.char.HP, member.noenemy = 52, 12, -1, 1
			member.aiActor.resident.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour), Best: 100}
			member.aiActor.resident.training.points = 40
		}
		w.attachCompanion(a, follower)
		leader.resident.residentTeamUntil = now.Add(30 * time.Minute)
		team := a.party
		if team == nil || b.party != team {
			t.Fatal("fixture needs the native resident team")
		}
		leader.nextStep = now.Add(time.Hour)
		w.reviewResidentLivelihood(a)
		w.stepAIActors(now, false, false, false)
		for _, p := range []*aiActorProfile{leader, follower} {
			if p.resident.livelihood.Due != now.Add(residentProbationPeriod) || p.entity.party != team {
				t.Fatalf("each resident should open its own review without interrupting the native team: due=%v grouped=%t",
					p.resident.livelihood.Due, p.entity.party == team)
			}
		}
		oldID := b.char.ID
		now = now.Add(residentProbationPeriod)
		w.stepAIActors(now, false, false, false)
		if b.party != team || follower.resident.livelihood.Generation != 1 || b.char.ID != oldID {
			t.Fatal("review may run while grouped, but retirement must wait for the team to end")
		}
		w.releaseCompanion(follower)
		now = now.Add(30 * time.Second)
		if !w.reviewResidentLivelihood(b) || follower.resident.livelihood.Generation != 2 || follower.char.ID == oldID {
			t.Fatal("the same unresolved review should retire the resident safely after leaving")
		}
	})
}

func TestResidentLivelihoodWarnsOnStalledBudgetWithoutInventingALoss(t *testing.T) {
	now := time.Now()
	life := residentLivelihood{Started: now.Add(-time.Hour), Best: 50}
	if got := life.update(now, 50, 40); got != "" {
		t.Fatalf("an immediate shortage prompted warning: %q", got)
	}
	if got := life.update(now.Add(residentCashStallPeriod), 75, 40); got != "cash-warn" || !life.CashWarning {
		t.Fatalf("expected warning for a long unchanged shortage: %q", got)
	}
	if got := life.update(life.Due, 85, 40); got != "cash-extended" {
		t.Fatalf("extra behavior points should not close an unchanged cash shortfall, got %q", got)
	}
	progressAt := life.Due.Add(-time.Minute)
	if got := life.update(progressAt, 85, 30); got != "cash-progress" ||
		!life.CashWarning || life.CashWatch == nil || life.CashWatch.Shortfall != 30 ||
		!life.Due.Equal(progressAt.Add(residentProbationPeriod)) {
		t.Fatalf("real savings should earn more time without ending an unresolved warning, got %q", got)
	}
	deadline := life.Due
	if got := life.update(deadline.Add(-2*time.Minute), 85, 38); got != "" {
		t.Fatalf("a balance dip should not replace the lower deficit checkpoint, got %q", got)
	}
	if got := life.update(deadline.Add(-time.Minute), 85, 30); got != "" || !life.Due.Equal(deadline) {
		t.Fatalf("recovering the same amount twice should not reset the review, got %q", got)
	}
	if got := life.update(deadline, 86, 0); got != "cash-improved" || life.CashWarning || life.CashWatch != nil {
		t.Fatalf("clearing the gap should end the warning, got %q", got)
	}
}

func TestResidentLivelihoodMinorShortfallDoesNotTriggerRetirement(t *testing.T) {
	now := time.Now()
	points := float64(residentCriticalPoints - 20)
	life := residentLivelihood{Started: now.Add(-time.Hour), Best: points}
	for range 12 {
		if got := life.update(now, points, residentCashMaterialShortfall-1); got != "" {
			t.Fatalf("a minor shortage should not enter forced review: %q", got)
		}
		now = now.Add(residentProbationPeriod)
	}
	life.CashWatch = &residentCashWatch{Since: now.Add(-residentCashStallPeriod), Shortfall: residentCashMaterialShortfall}
	if got := life.update(now, points, residentCashMaterialShortfall); got != "cash-warn" {
		t.Fatalf("a sustained shortage at the intervention threshold should start review, got %q", got)
	}
	life.StalledReviews = residentCriticalReviews - 1
	if got := life.update(life.Due, points, residentCashMaterialShortfall-1); got != "cash-improved" {
		t.Fatalf("dropping below the threshold should stop the last cash review, got %q", got)
	}
	now = now.Add(time.Hour)
	if got := life.update(now, points-50, 2); got != "warn" || life.CashWarning {
		t.Fatalf("a real fall in scores should still open its own review, got %q", got)
	}
	if got := life.update(life.Due, points-65, 2); got != "retire" {
		t.Fatalf("continued losses should still trigger retirement, got %q", got)
	}
}

func TestResidentLivelihoodRestartsOnlyAfterRepeatedCriticalShortfall(t *testing.T) {
	w, db, _ := setup(t)
	var key string
	var oldID, newID int64
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		now := w.now()
		w.now = func() time.Time { return now }
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		key, oldID = p.key, e.char.ID
		e.char.Level, e.char.Gold, e.char.EndEvents = 52, 10, "4,17"
		life := &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour), Best: -370}
		p.resident.livelihood, p.resident.training.points = life, -373
		w.reviewResidentLivelihood(e)
		for range int(residentCashStallPeriod / (30 * time.Second)) {
			now = now.Add(30 * time.Second)
			if w.reviewResidentLivelihood(e) {
				t.Fatal("no retirement is allowed before the cash observation starts")
			}
		}
		if !life.CashWarning || life.StalledReviews != 0 {
			t.Fatal("the resident must be warned and given a new recovery interval")
		}
		for expected := 1; expected < residentCriticalReviews; expected++ {
			now = life.Due
			if w.reviewResidentLivelihood(e) || life.StalledReviews != expected {
				t.Fatalf("expected a grace window at stalled review %d", expected)
			}
		}
		if state := w.residentDecisionState(e); state.CriticalReviewsLeft != 1 || state.ReviewShortfall != 50 {
			t.Fatalf("the resident must see its final chance and actual cash deficit: %+v", state)
		}
		now = life.Due
		if !w.reviewResidentLivelihood(e) || p.char.Level != 1 || p.resident.livelihood.Generation != 2 {
			t.Fatal("the resident should restart after three genuinely stalled recovery windows")
		}
		newID = p.char.ID
	})
	for storedKey, id := range map[string]int64{fmt.Sprintf("retired-resident:v1:%s:1", key): oldID, key: newID} {
		raw, err := db.GetKV(t.Context(), storedKey)
		var snap aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &snap) != nil || snap.ID != id {
			t.Fatal("the reset must retain the old character while giving the new character a distinct ID")
		}
	}
}

func TestResidentLivelihoodCriticalCountResetsWithRealProgress(t *testing.T) {
	now := time.Now()
	score := float64(residentCriticalPoints - 20)
	for _, reward := range []struct {
		name      string
		points    float64
		shortfall int
		result    string
	}{
		{"improved score", score + residentReviewGain, 50, "cash-extended"},
		{"improved cash", score, 35, "cash-progress"},
	} {
		t.Run(reward.name, func(t *testing.T) {
			life := residentLivelihood{Started: now.Add(-time.Hour), Best: score, CashWarning: true,
				StalledReviews: residentCriticalReviews - 1, CashWatch: &residentCashWatch{Shortfall: 50}}
			life.beginReview(now, score)
			if got := life.update(life.Due, reward.points, reward.shortfall); got != reward.result || life.StalledReviews != 0 {
				t.Fatalf("progress should clear accumulated stalled reviews: got %q with %d", got, life.StalledReviews)
			}
		})
	}
}

func TestResidentLivelihoodAllowsOneVerifiedFinalSale(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.resident.circuit.marketFloor, 12, 12)
		r := p.resident
		now := w.now()
		w.now = func() time.Time { return now }
		e.char.Gold, e.char.Level, e.char.HP = 12, 52, -1
		e.inv = &inventory{}
		for i := range 8 {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1236])
		}
		shortfall := w.residentCashShortfall(e)
		offer, _ := w.residentBestTownSale(e)
		if offer.shop == nil {
			t.Fatal("fixture requires a native buyer")
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		r.training.points = residentCriticalPoints - 10
		r.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-2 * time.Hour), Best: r.training.points, CashWarning: true,
			StalledReviews: residentCriticalReviews - 1, CashWatch: &residentCashWatch{Shortfall: shortfall}}
		r.livelihood.beginReview(now.Add(-residentProbationPeriod), r.training.points)
		if w.reviewResidentLivelihood(e) || r.intent.Goal != "market" ||
			!r.livelihood.FinalSaleUntil.Equal(now.Add(residentFinalSalePeriod)) || e.char.Gold != 12 {
			t.Fatal("a verified nearby sale should earn one settlement window without giving the resident credit in advance")
		}
		now = now.Add(30 * time.Second)
		if w.reviewResidentLivelihood(e) || !r.livelihood.FinalSaleUntil.Equal(now.Add(residentFinalSalePeriod-30*time.Second)) {
			t.Fatal("the same quote must not extend the original deadline")
		}
		for w.residentCashShortfall(e) >= residentCashMaterialShortfall {
			if !w.sellResidentMeat(e) {
				t.Fatal("the quoted native buyer did not accept sufficient goods")
			}
		}
		now = now.Add(30 * time.Second)
		if w.reviewResidentLivelihood(e) || !r.livelihood.Due.IsZero() || !r.livelihood.FinalSaleUntil.IsZero() ||
			r.livelihood.Generation != 1 {
			t.Fatal("only the settled sale should close the review, allowing the same career to continue")
		}
	})
}

func TestResidentEvaluatesSpecificScriptByOwnReadiness(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.MP, e.char.Gold = 24, 100, 10000
		bad := &activities.Script{ID: "blocked", Title: "依赖旧商店窗口的路线", Category: "任务",
			Code: [][]string{{"buy", "12", "1"}}}
		good := &activities.Script{ID: "useful", Title: "当前地图任务", Category: "任务", Purpose: "推进任务",
			Code: [][]string{{"delay", "2000"}}}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {
			{program: bad, anchor: activities.Point{e.x, e.y}, trial: residentScriptTrialReady(bad)}, {program: good, anchor: activities.Point{e.x, e.y}, trial: residentScriptTrialReady(good)},
		}}
		w.aiActors.scripts = map[string]*activities.Script{bad.ID: bad, good.ID: good}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		i := slices.IndexFunc(ranking[:], func(b residentBid) bool { return b.Goal == "script" })
		if i < 0 || ranking[i].Script != good.ID || !strings.Contains(ranking[i].Reason, good.Title) {
			t.Errorf("ranking did not identify the qualified script: %+v", *ranking)
			return
		}
		w.runResidentScoredAction(e, ranking[i])
		if p.resident.script == nil || p.resident.script.entryID != good.ID {
			t.Error("the executor did not run the selected program")
		}
	})
}

func TestResidentBattleCostSettlesOutsideTrainingAndOnlyOnce(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		loss := residentTrainingScore{Deaths: 1, PetDowns: 1}
		w.chargeResidentBattleLoss(e, loss)
		r := p.resident
		if r.training.points >= 0 {
			t.Error("a native loss outside a grinding window should debit behavior points")
		}
		r.training.begin(w.now().Add(-time.Minute))
		r.training.outcome = loss
		w.chargeResidentBattleLoss(e, loss)
		charged := r.training.points
		w.pauseResidentTraining(e)
		if r.training.points != charged {
			t.Errorf("the training window should not charge the same loss again: %.1f vs %.1f", r.training.points, charged)
		}
	})
}

func TestResidentPicksSaleOverGrindingWhenItNeedsGold(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Gold, e.char.Level, e.char.HP = 4, 30, -1
		now := w.now()
		p.resident.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour), Best: 100}
		p.resident.training.points = 69
		w.reviewResidentLivelihood(e)
		p.resident.training.points += 2
		p.resident.training.latest = &residentTrainingScore{PerMinute: 2}
		var meat *data.ItemDef
		for _, def := range game.Items {
			if residentMeat(def) && (meat == nil || def.ID < meat.ID) {
				meat = def
			}
		}
		if meat == nil {
			t.Error("test data has no ordinary meat")
			return
		}
		for i := range residentMeatReserve + 3 {
			e.inv[data.EquipSlots+i] = w.newItem(meat)
		}
		offer := w.residentMeatOffer(e, p.resident.circuit.marketFloor, false)
		if offer.shop == nil {
			t.Error("the native market did not accept the ordinary surplus")
			return
		}
		w.chooseResidentIntent(e)
		bid := p.resident.intent.Ranking[0]
		state := p.resident.intent.State
		if state.CashObservation || state.ReviewShortfall != w.residentCashReserve(e)-4 ||
			state.ReviewPoints == nil || *state.ReviewPoints != 2 ||
			!slices.ContainsFunc(bid.Factors, func(f residentScoreFactor) bool {
				return strings.Contains(f.Label, "补给和还款缺") && f.Delta > 1.25
			}) {
			t.Errorf("score-triggered observation should evaluate the real cash deficit and recovery points: %+v, %+v", state, bid)
		}
		if p.resident.intent.Goal != "market" || !w.stepResidentSelectedSkill(e) {
			t.Errorf("expected a resident with saleable stock and only 4 stone coins to head to market: %+v", p.resident.intent)
			return
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		if !w.sellResidentMeat(e) || e.char.Gold != 4+offer.total ||
			w.exBagEntries(e, meat.ID) < residentMeatReserve {
			t.Error("native sale should replenish cash and preserve enough meat for field recovery")
		}
	})
}

func TestFixedCampaignResidentSkipsOptionalSaleButKeepsNecessarySale(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.Gold, e.char.HP = 59, 300000, -1
		e.inv = &inventory{}
		for i := range 6 {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
		}
		if offer, _ := w.residentBestTownSale(e); offer.shop == nil {
			t.Fatal("fixture needs an ordinary native sale offer")
		}
		state := w.residentDecisionState(e)
		if w.residentCampaignNeedsSale(e, state) {
			t.Fatal("a funded campaign resident with open bag slots should defer optional sales")
		}
		ranking := w.rankResidentActions(e, state)
		for _, bid := range ranking {
			if bid.Goal == "market" {
				t.Fatalf("optional sale should not replace campaign exploration: %+v", bid)
			}
		}
		switch ranking[0].Goal {
		case "train", "explore", "team", "pet":
		default:
			t.Fatalf("the resident should train or prepare for training before making optional sales: %+v", ranking[0])
		}
		p.key = "ai-player:v1:1:shell"
		if w.residentCampaignNeedsSale(e, state) {
			t.Fatal("the second fixed campaign resident should also defer optional sales")
		}
		e.char.Gold = 0
		p.key = "ai-player:v1:1:reef"
		if !w.residentCampaignNeedsSale(e, w.residentDecisionState(e)) {
			t.Fatal("a cash shortfall must keep native sales available during the campaign")
		}
		p.key = "ai-player:v1:1:shore"
		if !w.residentCampaignNeedsSale(e, w.residentDecisionState(e)) {
			t.Fatal("non-campaign residents must retain their ordinary market choice")
		}
	})
}

func TestFixedCampaignResidentPrioritizesLevelingUntil70(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.key = "ai-player:v1:1:reef"
		e := w.placeAIActor(p, 200, 98, 425)
		e.char.Level, e.char.Gold, e.char.HP = 59, 300000, -1
		e.setEventNow(6)
		state := w.residentDecisionState(e)
		if !slices.Contains(w.residentOptions(e), "quest") {
			t.Fatal("fixture must expose an optional quest before the 70-level campaign gate")
		}
		if !w.residentCampaignGoalAllowed(e, state, "quest", "", false) {
			t.Fatal("an ordinary world must still allow optional quests for a fixed resident key")
		}
		w.EnableFixedResidentLevelingCampaign()
		if w.residentCampaignGoalAllowed(e, state, "quest", "", false) {
			t.Fatal("campaign residents below level 70 must not select optional quests")
		}
		for _, bid := range w.rankResidentActions(e, state) {
			if bid.Goal != "" && !w.residentCampaignGoalAllowed(e, state, bid.Goal, bid.Script, w.residentTrainingSupportNeed(e) != nil) {
				t.Fatalf("leveling campaign exposed a non-training goal: %+v", bid)
			}
		}
		e.char.Level = 70
		if !w.residentCampaignGoalAllowed(e, state, "quest", "", false) {
			t.Fatal("the strict leveling gate must end at level 70")
		}
	})
}

func TestResidentSellsOneReservedMaterialForUnaffordableCare(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.HP, e.char.Gold = 48, 1, 0
		e.inv = &inventory{}
		def := game.Items[1572]
		for i := range residentSupplyReserve(def) {
			e.inv[data.EquipSlots+i] = w.newItem(def)
		}
		cost, _ := w.residentHPTreatmentCost(e)
		offer := w.residentMeatOffer(e, p.resident.circuit.marketFloor, false)
		if offer.shop == nil || offer.count != 1 || offer.total < cost {
			t.Errorf("should sell only enough to pay for ordinary treatment: cost %d, offer %+v", cost, offer)
			return
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x-1, offer.shop.y, 0)
		if !w.sellResidentMeat(e) || w.residentMeatOffer(e, e.floor, false).shop != nil ||
			w.exBagEntries(e, def.ID) != residentSupplyReserve(def)-1 {
			t.Error("once affordable, treatment should take precedence over selling more of the reserve")
		}
	})
}

func TestResidentKeepsForagingAreaWhenAnotherResidentCrossesAnchor(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p, other := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level = 48
		anchor, ok := w.residentForageSpot(e)
		if !ok {
			t.Error("expected a hunting area with native meat drops")
			return
		}
		w.placeAIActor(other, fishingOutskirts, anchor.x, anchor.y)
		if next, ok := w.residentForageSpot(e); !ok || next != anchor {
			t.Errorf("another resident crossing the anchor changed the hunting target: %v -> %v", anchor, next)
		}
	})
}

func TestResidentShortOnCashForagesWhenNoLocalTrainingFits(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level, e.char.Gold, e.char.HP = 52, 24, -1
		p.resident.training.latest = &residentTrainingScore{Experience: 17, PerMinute: 6}
		scored := w.rankResidentActions(e, w.residentDecisionState(e))
		if scored[0].Goal != "forage" {
			t.Errorf("an unrelated historic XP score outweighed feasible income: %+v", scored[0])
		}
		if !w.seekResidentTraining(e) || e.floor != fishingOutskirts || e.aiActor.goal != "打猎攒口粮和补给钱" {
			t.Errorf("the training fallback returned to town without trying nearby income: floor=%d goal=%q", e.floor, e.aiActor.goal)
		}
		scored = w.rankResidentActions(e, w.residentDecisionState(e))
		for _, bid := range scored {
			if bid.Goal == "train" && (bid.Base == nil || *bid.Base != 0) {
				t.Errorf("a confirmed lack of local training should remove its unobserved yield: %+v", bid)
			}
		}
	})
}

func TestResidentResumesTrainingWithEnoughCashAndRations(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 116, 662)
		e.char.Level, e.char.HP, e.char.Charm = 24, -1, 100
		pet := w.petAt(e, e.pets.Battle)
		if pet == nil {
			t.Error("the resident should have its native starter pet")
			return
		}
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		clear(e.inv[data.EquipSlots:])
		for slot := data.EquipSlots; slot < data.EquipSlots+4; slot++ {
			e.inv[slot] = w.newItem(game.Items[1234])
		}
		reserve := w.residentCashReserve(e)
		e.char.Gold = reserve
		state := w.residentDecisionState(e)
		if state.Spendable != 0 || !state.canResumeTraining() || w.residentWalkingTrainingRoute(e, false, false) == nil {
			t.Errorf("fixture needs a usable route at exactly the reserve: %+v", state)
			return
		}
		bids := w.rankResidentActions(e, state)
		if bids[0].Goal != "train" && bids[0].Goal != "explore" {
			t.Errorf("ready resident should return to training at the reserve: %+v", bids[0])
		}
		for _, bid := range bids {
			if bid.Goal == "forage" {
				t.Error("food gathering should no longer be necessary")
			}
		}
		e.char.Gold--
		if bids := w.rankResidentActions(e, w.residentDecisionState(e)); bids[0].Goal != "forage" {
			t.Errorf("a real shortage should still favor income: %+v", bids[0])
		}
	})
}

func TestResidentEmergencyForageLeavesClinicOnlyForSafeArea(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		e := w.placeAIActor(p, fishingClinic, 2, 15)
		e.char.Level, e.char.Gold, e.char.Vital, e.char.HP = 52, 16, 70, 74
		r.credit = residentCredit{Principal: 60, Used: true}
		r.returning = true
		now := w.now()
		spot, ok := w.residentForageSpot(e)
		if !ok || !w.strandedResident(e) {
			t.Fatal("fixture needs an unaffordable treatment and native village hunting")
		}
		area := w.game.Battle.AreaAt(fishingOutskirts, spot.x, spot.y)
		r.training.known = map[int]residentTrainingSample{area.Index: {
			UnsafeUntil: now.Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1,
		}}
		if w.stepResidentEmergencyForage(e) {
			t.Fatal("a recent defeat at the hunting area should rule it out")
		}
		delete(r.training.known, area.Index)
		w.now = func() time.Time { return now }
		for range 180 {
			now = now.Add(time.Second)
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			if e.fight != nil {
				break
			}
			if !w.stepResidentEmergencyForage(e) {
				break
			}
		}
		if e.floor != fishingOutskirts || e.fight == nil || e.fight.room.practiceArea != area || r.returning ||
			e.char.Gold != 16 || r.credit.Principal != 60 {
			t.Errorf("expected native steps from clinic through the village to a safe battle: map=%d (%d,%d), goal=%s",
				e.floor, e.x, e.y, p.goal)
		}
	})
}

func TestResidentForagingKeepsVillageGateAfterAnExpedition(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.HP = 48, -1
		route := *p.resident.circuit
		distant := aiWaypoint{x: 365, y: 440}
		route.training = [2]aiWaypoint{distant, distant}
		p.resident.circuit = &route
		inVillage, ok := w.residentForageSpot(e)
		if !ok || inVillage == distant {
			t.Error("the destination should be a hunting spot by the village")
			return
		}
		w.placeOnFloor(e, fishingOutskirts, 114, 662, 0)
		outside, ok := w.residentForageSpot(e)
		if !ok || inVillage != outside || !w.forageResidentMeat(e) {
			t.Errorf("forage should remain actionable after crossing the gate: %+v → %+v", inVillage, outside)
		}
	})
}

func TestResidentCanReachSafeForageFromBeyondVillageGateRadius(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 79, 645)
		e.char.Level, e.char.HP, e.char.Gold = 50, -1, 10
		e.inv = &inventory{}
		now := w.now()
		w.now = func() time.Time { return now }
		w.Rules.EncounterRate = 12
		spot, ok := w.residentForageSpot(e)
		if !ok {
			t.Fatal("the resident should be able to walk back to its safe hunting spot")
		}
		area := w.residentForageArea(e, spot.x, spot.y)
		if area == nil || w.rankResidentActions(e, w.residentDecisionState(e))[0].Goal != "forage" {
			t.Fatal("the reachable low-risk food source should be considered for the cash shortfall")
		}
		for range 350 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if !w.forageResidentMeat(e) {
				t.Fatal("the forage route stopped being actionable during travel")
			}
			if e.fight != nil {
				break
			}
		}
		if e.fight == nil || e.fight.room.practiceArea != area || e.char.Gold != 10 {
			t.Errorf("expected a native wild encounter reached on foot without charging the resident: map=%d (%d,%d), goal=%s",
				e.floor, e.x, e.y, p.goal)
		}
	})
}

func TestSamugirResidentReachesMoreProductiveForageWhenShortOnCash(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &samugirCircuit
		e := w.placeAIActor(p, fishingOutskirts, 631, 498)
		e.char.Level, e.char.HP, e.char.Gold = 56, -1, 12
		spot, ok := w.residentForageSpot(e)
		if !ok || game.Battle.AreaAt(e.floor, spot.x, spot.y).Index != 65 {
			t.Errorf("expected the nearby higher-yield encounter area: %+v", spot)
			return
		}
		e.char.Gold = w.residentCashReserve(e)
		if next, ok := w.residentForageSpot(e); !ok || next == spot {
			t.Error("the longer detour should be reserved for a meaningful cash shortage")
		}
		e.char.Gold = 12
		p.resident.training.known = map[int]residentTrainingSample{
			65: {UnsafeUntil: w.now().Add(time.Hour), UnsafeLevel: e.char.Level, UnsafeParty: 1},
		}
		if next, ok := w.residentForageSpot(e); !ok || next == spot {
			t.Error("the richer forage spot must respect the resident's actual danger memory")
		}
		delete(p.resident.training.known, 65)
		now := w.now()
		w.now = func() time.Time { return now }
		e.noenemy = 1
		for range 350 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if area := game.Battle.AreaAt(e.floor, e.x, e.y); area != nil && area.Index == 65 {
				e.noenemy = 0
				w.Rules.EncounterRate = 12
			}
			if !w.forageResidentMeat(e) || e.fight != nil {
				break
			}
		}
		if e.fight == nil || e.fight.room.practiceArea.Index != 65 || e.char.Gold != 12 {
			t.Errorf("native walk and encounter should reach the richer area: floor=%d (%d,%d), gold=%d", e.floor, e.x, e.y, e.char.Gold)
		}
	})
}

func TestResidentChoosesAndRunsNativeForageScript(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.scripts = map[string]*activities.Script{residentForageScript.ID: &residentForageScript}
		w.RecordAIHistory = true
		w.Rules.EncounterRate, w.Rules.DropRate = 12, 100
		w.rnd = rand.New(rand.NewPCG(145, 19))
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &samugirCircuit
		e := w.placeAIActor(p, fishingOutskirts, 631, 498)
		e.char.Level, e.char.HP, e.char.Gold, e.char.Charm = 56, -1, 30, 100
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 80, 80, 80, 60
		clear(e.inv[data.EquipSlots:])
		for slot := data.EquipSlots; slot < data.EquipSlots+residentMeatReserve; slot++ {
			e.inv[slot] = w.newItem(game.Items[1612])
		}
		now := w.now()
		w.now = func() time.Time { return now }
		p.resident.livelihood = &residentLivelihood{Generation: 1, CashWarning: true, Due: now.Add(time.Hour)}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		if ranking[0].Goal != "forage" || ranking[0].Script != residentForageScript.ID ||
			!w.runResidentScoredAction(e, ranking[0]) {
			t.Errorf("expected the known forage script to be selected: %+v", ranking[0])
			return
		}
		for range 1000 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if e.fight != nil {
				w.aiBattleCommands(e)
				w.tryResolve(e.fight.room)
			} else if p.resident.script == nil {
				break
			} else {
				w.stepResidentScript(e)
			}
		}
		outcome := p.resident.scriptExperience[residentForageScript.ID]
		if p.resident.script != nil || w.battleSeq == 0 || e.floor != samugirCircuit.marketFloor ||
			e.char.Gold < w.residentCashReserve(e) || outcome.Gold != e.char.Gold-30 || !outcome.Useful {
			t.Errorf("native harvest and sale did not complete: battles=%d floor=%d (%d,%d) gold=%d goal=%s outcome=%+v",
				w.battleSeq, e.floor, e.x, e.y, e.char.Gold, p.goal, outcome)
			t.Log(p.history)
		}
	})
}

func TestResidentForageScriptReturnsBeforeDeadlineWithPartialCatch(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 48, -1, 12, 1
		e.inv = &inventory{}
		for slot := data.EquipSlots; slot < data.EquipSlots+residentMeatReserve; slot++ {
			e.inv[slot] = w.newItem(game.Items[1612])
		}
		now := w.now()
		w.now = func() time.Time { return now }
		w.startResidentScript(e, &residentForageScript)
		e.inv[data.EquipSlots+residentMeatReserve] = w.newItem(game.Items[1234])
		offer := w.residentMeatOffer(e, p.resident.circuit.marketFloor, false)
		if offer.total <= 0 || offer.cashValue(w.residentCashShortfall(e)) >= w.residentCashShortfall(e) {
			t.Error("test requires a native price that covers only part of the shortage")
			return
		}
		now = now.Add(17 * time.Minute)
		for range 150 {
			now = now.Add(time.Second)
			e.stepTokens = 2
			p.pacedStep, p.nextStep = now.Add(residentStepGap), now.Add(residentStepGap)
			if p.resident.script == nil {
				break
			}
			w.stepResidentScript(e)
		}
		outcome := p.resident.scriptExperience[residentForageScript.ID]
		if p.resident.script != nil || e.char.Gold != 12+offer.total || w.residentCashShortfall(e) <= 0 ||
			!outcome.Useful || outcome.Gold != offer.total || outcome.Seconds >= 20*60 {
			t.Errorf("expected revenue before the deadline and a remaining shortage: gold=%d goal=%s outcome=%+v", e.char.Gold, p.goal, outcome)
		}
	})
}

func TestResidentSellsForageWhenBatchCoversTheCashShortfall(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Gold = 52, -1, 24
		p.resident.livelihood = &residentLivelihood{CashWarning: true, Due: w.now().Add(time.Minute)}
		e.inv = &inventory{}
		const saleCount = 12
		for i := range residentMeatReserve + saleCount {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
		}
		offer := w.residentMeatOffer(e, p.resident.circuit.marketFloor, false)
		if offer.shop == nil || offer.batchTotal != saleCount*offer.total {
			t.Errorf("expected a quote covering the full saleable batch and keeping four meals: %+v", offer)
			return
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		if ranking[0].Goal != "market" {
			t.Errorf("selling should beat continued foraging: %+v", ranking[0])
		}
	})
}

func TestResidentPrioritizesQuotedSaleThatCanCloseReviewGapInTime(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Gold = 52, -1, 24
		e.inv = &inventory{}
		for i := range residentMeatReserve + 6 {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[1612])
		}
		offer, _ := w.residentBestTownSale(e)
		if offer.shop == nil || offer.cashValue(w.residentCashShortfall(e)) < w.residentCashShortfall(e) {
			t.Fatal("fixture needs a real buyer and a batch that can cover the shortage")
		}
		w.placeOnFloor(e, offer.shop.floor, offer.shop.x, offer.shop.y+1, 0)
		state := w.residentDecisionState(e)
		state.ReviewShortfall = w.residentCashShortfall(e)
		state.ProbationDue = w.now().Add(time.Second)
		tooLate, _ := w.residentMarketValue(e, state)
		state.ProbationDue = w.now().Add(time.Minute)
		onTime, reason := w.residentMarketValue(e, state)
		if onTime <= tooLate || !strings.Contains(reason, "复审前可补") || e.char.Gold != 24 {
			t.Errorf("the same quote should gain urgency only when it can be collected in time: %f vs %f, %s", onTime, tooLate, reason)
		}
		if !w.sellResidentMeat(e) || e.char.Gold <= 24 {
			t.Error("the forecast must correspond to an actual native sale")
		}
	})
}

func TestResidentCashWarningCanFundRecoveryFromHealthyRations(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		e.char.Level, e.char.HP, e.char.Gold = 52, -1, 12
		e.inv = &inventory{}
		food := game.Items[1236]
		for i := range 3 {
			e.inv[data.EquipSlots+i] = w.newItem(food)
		}
		market := p.resident.circuit.marketFloor
		if w.residentMeatOffer(e, market, false).shop != nil {
			t.Fatal("stock below the normal ration reserve should not be sold in ordinary play")
		}
		now := w.now()
		shortfall := w.residentCashShortfall(e)
		p.resident.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour), CashWarning: true,
			CashWatch: &residentCashWatch{Since: now, Shortfall: shortfall}}
		p.resident.livelihood.beginReview(now, 0)
		offer := w.residentMeatOffer(e, market, false)
		if offer.shop == nil || offer.total < shortfall {
			t.Fatalf("one ration should cover the actual deficit: offer %d, gap %d, retention %d",
				offer.total, shortfall, w.residentMarketRationReserve(e, shortfall))
		}
		e.char.HP = 1
		if w.residentMeatOffer(e, market, false).shop != nil {
			t.Fatal("an injured resident should keep its recovery supply")
		}
		e.char.HP = -1
		w.placeOnFloor(e, market, offer.shop.x-1, offer.shop.y, 0)
		if !w.sellResidentMeat(e) || e.char.Gold != 12+offer.total || w.countItem(e, food.ID) != 2 ||
			w.residentCashShortfall(e) > 0 {
			t.Fatal("the native sale must cover the shortage while leaving two rations")
		}
		if w.sellResidentMeat(e) {
			t.Fatal("recovery should stop once the cash shortage closes")
		}
	})
}
