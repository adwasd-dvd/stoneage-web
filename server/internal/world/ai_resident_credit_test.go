package world

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentClinicLoanMovesExistingGoldAndPersistsDebt(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		lender := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingClinic, 7, 10)
		borrower := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingClinic, 8, 10)
		lender.char.Gold, borrower.char.Gold = 500, 1
		if !w.exchangeResidentCredit(lender, borrower, clinicLoan, false) ||
			lender.char.Gold != 440 || borrower.char.Gold != 61 {
			t.Errorf("loan did not move existing gold: %d, %d", lender.char.Gold, borrower.char.Gold)
			return
		}
		for _, e := range []*entity{lender, borrower} {
			raw, err := db.GetKV(t.Context(), e.aiActor.key)
			var state aiActorSave
			if err != nil || json.Unmarshal([]byte(raw), &state) != nil || state.Gold != e.char.Gold || state.Credit != e.aiActor.resident.credit {
				t.Errorf("the saved balance and debt disagree for %s", e.name)
			}
		}
		if w.exchangeResidentCredit(lender, borrower, clinicLoan, false) {
			t.Error("second loan issued while the first is outstanding")
		}
		if !w.exchangeResidentCredit(lender, borrower, 0, false) ||
			lender.char.Gold != 500 || borrower.char.Gold != 1 || borrower.aiActor.resident.credit.Principal != 0 {
			t.Error("repayment did not clear the principal and restore the balances")
		}
		if lender.aiActor.resident.tradeMerit.Points != 0 || borrower.aiActor.resident.tradeMerit.Points != 0 {
			t.Error("moving an unused loan out and back must not earn contribution points")
		}
	})
}

func TestResidentPaysForTreatmentBySellingBeforeTakingAnotherLoan(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		lender := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingClinic, 11, 12)
		p := w.aiActors.profiles[aiCompanionProfiles+1]
		e := w.placeAIActor(p, fishingClinic, 12, 12)
		e.char.Level, e.char.HP, e.char.Gold = 48, 1, 0
		lender.char.Gold = 2500
		p.resident.circuit, lender.aiActor.resident.circuit = &fishingCircuit, &fishingCircuit
		p.resident.credit = residentCredit{Lender: lender.aiActor.key, Principal: 2, Used: true}
		e.inv = &inventory{}
		const herbID = 1572
		for i := range 4 {
			e.inv[data.EquipSlots+i] = w.newItem(game.Items[herbID])
		}
		now := w.now()
		w.now = func() time.Time { return now }
		if !w.residentCreditStep(e) || !p.resident.fundingTreatment || e.char.Gold != 0 {
			t.Error("a wounded resident should leave the clinic to sell its own surplus first")
			return
		}
		for range 320 {
			if e.char.HP < 0 {
				break
			}
			now = now.Add(2 * time.Second)
			p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
			e.stepTokens = 2
			w.stepAIResident(e)
		}
		if e.char.HP >= 0 || e.floor != fishingClinic || w.exBagEntries(e, herbID) != 3 ||
			lender.char.Gold != 2500 || p.resident.credit.Principal != 2 {
			t.Errorf("expected one native sale and paid treatment with unchanged debt, floor=%d (%d,%d), HP=%d, items=%d, debt=%d, goal=%q",
				e.floor, e.x, e.y, e.char.HP, w.exBagEntries(e, herbID), p.resident.credit.Principal, p.goal)
		}
	})
}

func TestResidentRepaysClinicDebtAtAnInPersonMeeting(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		lp, bp := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		l := w.placeAIActor(lp, 10006, 25, 48)
		b := w.placeAIActor(bp, fishingOutskirts, 115, 662)
		lp.resident.circuit, bp.resident.circuit = &fishingCircuit, &fishingCircuit
		l.char.Hometown, l.char.Elder = 1, -1
		b.char.Hometown, b.char.Elder = 1, -1
		l.char.Gold, b.char.Gold = 600, 250
		l.char.HP, b.char.HP = -1, -1
		now := w.now()
		w.now = func() time.Time { return now }
		bp.resident.credit = residentCredit{Lender: lp.key, Principal: 60, Purpose: "治疗耐久", Used: true, Due: now.Add(-time.Minute)}
		if !w.stepResidentRepayment(b) || b.floor == l.floor || b.char.Gold != 250 || lp.resident.repaymentMeeting == nil {
			t.Error("the borrower should schedule a meeting before any gold changes hands")
			return
		}
		for i := 0; i < 60 && bp.resident.credit.Principal > 0; i++ {
			now = now.Add(time.Second)
			w.stepResidentRepayment(l)
			w.stepResidentRepayment(b)
		}
		if b.floor != fishingElderHouse || l.floor != fishingElderHouse || bp.resident.credit.Principal != 0 ||
			l.char.Gold != 660 || b.char.Gold != 190 || bp.resident.tradeMerit.Points != 0 ||
			lp.resident.repaymentMeeting != nil || bp.resident.repaymentMeeting != nil {
			t.Errorf("repayment did not settle in person, lender %d/%d borrower %d/%d, debt %+v",
				l.floor, l.char.Gold, b.floor, b.char.Gold, bp.resident.credit)
			return
		}
		for _, e := range []*entity{l, b} {
			raw, err := db.GetKV(t.Context(), e.aiActor.key)
			var stored aiActorSave
			if err != nil || json.Unmarshal([]byte(raw), &stored) != nil || stored.Gold != e.char.Gold || stored.Credit.Principal != 0 {
				t.Errorf("settlement not persisted for %s", e.name)
			}
		}
	})
}

func TestResidentFreightUsesNativeShopsAndRoad(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, samugirFreight.circuit.villageFloor, 63, 116)
		p.resident.circuit = &samugirCircuit
		e.char.Gold, e.noenemy = 120, 1
		now := w.now()
		w.now = func() time.Time { return now }
		for _, stop := range []*residentFreightStop{&fishingFreight, &samugirFreight} {
			start := e.char.Gold
			source := &samugirFreight
			if stop == source {
				source = &fishingFreight
			}
			clerk := w.freightClerk(source)
			_, count := w.residentFreightOffer(e, clerk, stop)
			_, _, margin := w.residentFreightQuote(clerk, stop)
			if count <= 5 || margin <= 0 {
				t.Errorf("delivery should quote more than five items when affordable, got %d at margin %d", count, margin)
				return
			}
			for range 900 {
				now = now.Add(2 * time.Second)
				if e.floor == stop.floor && e.char.Gold > start && residentCargoSlot(e, stop) < 0 {
					break
				}
				if !w.residentFreight(e, stop, residentCargoSlot(e, stop)) {
					t.Errorf("freight ended early on floor %d at (%d,%d)", e.floor, e.x, e.y)
					return
				}
			}
			if e.floor != stop.floor || e.char.Gold-start != count*margin || residentCargoSlot(e, stop) >= 0 {
				t.Errorf("delivery to floor %d: ended on %d at (%d,%d), earned %d", stop.floor, e.floor, e.x, e.y, e.char.Gold-start)
				return
			}
		}
	})
}

func TestResidentWithCashChoosesAndSettlesFreight(t *testing.T) {
	for _, scenario := range []string{"ordinary", "script", "expired script retains cargo", "warned while walking to clerk"} {
		t.Run(scenario, func(t *testing.T) {
			testResidentFreightSettlement(t, scenario != "ordinary", scenario == "expired script retains cargo", scenario == "warned while walking to clerk")
		})
	}
}

func TestResidentFreightFastOverlandSettlement(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.RecordAIHistory = true
		w.EnableAIResidentExpeditions()
		w.EnableResidentPacing()
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &samugirCircuit
		if w.freightClerk(&samugirFreight) == nil {
			t.Error("missing source freight clerk")
			return
		}
		// Approach through the public door so pathfinding picks a reachable
		// counter tile. The tile west of the clerk has no path to the exit.
		e := w.placeAIActor(p, samugirCircuit.villageFloor, 63, 116)
		const startingGold = 1400
		e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 25, startingGold, -1, 1
		p.char.Gold = startingGold
		now := w.now()
		w.now = func() time.Time { return now }
		const purchaseSteps = 50
		for step := 0; step < purchaseSteps && !residentHasFreight(e); step++ {
			e.stepTokens = 2
			w.residentFreight(e, &fishingFreight, -1)
		}
		if !residentHasFreight(e) {
			t.Errorf("no cargo after %d purchase steps: floor=%d position=(%d,%d)", purchaseSteps, e.floor, e.x, e.y)
			return
		}
		started := now
		deposit := startingGold - e.char.Gold
		if deposit <= 0 || p.resident.freightAccount.Deposit != deposit {
			t.Errorf("the cargo purchase did not debit its deposit: %d", deposit)
			return
		}
		p.nextStep, p.pacedStep = now, now
		crossedOutskirts := false
		// Model four fast slots per two pulses at the 32x setting without
		// depending on the real-time CPU budget of runResidentBatch. Both
		// loops stop on sale so now is still the settlement timestamp.
		for pulse := 0; pulse < 240 && residentHasFreight(e); pulse++ {
			now = now.Add(2 * residentPulse)
			for slot := 0; slot < 4 && residentHasFreight(e); slot++ {
				w.stepAIActors(now, true, true, false)
				crossedOutskirts = crossedOutskirts || e.floor == fishingOutskirts
			}
		}
		if !crossedOutskirts || e.floor != fishingFreight.floor || residentHasFreight(e) {
			t.Errorf("fast delivery did not walk via the outskirts and sell its cargo: outskirts=%v map=%d cargo=%v", crossedOutskirts, e.floor, residentHasFreight(e))
			return
		}
		if elapsed := now.Sub(started); elapsed < time.Second || elapsed >= 3*time.Second {
			t.Errorf("fixture delivered in %s, want 1 to under 3 seconds", elapsed)
		}
		settledGold := e.char.Gold
		w.saveAIActor(e)
		w.saveAIActor(e)
		receipts, debits, settlements := 0, 0, 0
		for _, event := range p.history {
			switch event.Kind {
			case "石币流水":
				switch {
				case strings.HasPrefix(event.Text, "向长毛象快递购买"):
					debits -= event.GoldDelta
				case strings.HasPrefix(event.Text, "向长毛象快递出售"):
					receipts += event.GoldDelta
				}
			case "货运结算":
				settlements++
				if !strings.Contains(event.Text, " · 耗时 0.0 分钟 · ") {
					t.Errorf("fast settlement history did not show 0.0 minutes: %q", event.Text)
				}
			}
		}
		if settlements != 1 || debits != deposit || receipts <= deposit || settledGold != startingGold-debits+receipts || e.char.Gold != settledGold {
			t.Errorf("fast delivery did not settle exactly once: settlements=%d deposit=%d debits=%d receipts=%d balance=%d after saves=%d",
				settlements, deposit, debits, receipts, settledGold, e.char.Gold)
		}
	})
}

func TestResidentFreightReservesCapacityBeforeCargoPickup(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 4); err != nil {
			t.Error(err)
			return
		}
		var residents []*entity
		for i, p := range w.aiActors.profiles[aiCompanionProfiles:] {
			residents = append(residents, w.placeAIActor(p, samugirFreight.circuit.villageFloor, 63+i, 116))
		}
		for _, e := range residents[:3] {
			w.startResidentScript(e, &residentFreightScript)
		}
		if w.residentFreightHasCapacity(residents[3]) || !w.residentFreightHasCapacity(residents[0]) {
			t.Error("three booked scripts must block a fourth resident without blocking their own pickup")
		}
		w.finishResidentScript(residents[0], "未能及时揽货", false)
		if !w.residentFreightHasCapacity(residents[3]) {
			t.Error("stopping before pickup must release the reserved slot")
		}
	})
}

func testResidentFreightSettlement(t *testing.T, scripted, expire, warn bool) {
	w, _, _ := setup(t)
	w.RecordAIHistory = true
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentPacing()
		if scripted {
			w.aiActors.scripts = map[string]*activities.Script{residentFreightScript.ID: &residentFreightScript}
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		r.circuit, r.disposition.Style = &samugirCircuit, "冲级"
		e := w.placeAIActor(p, samugirFreight.circuit.villageFloor, 63, 116)
		const startingGold = 1800
		e.char.Level, e.char.Gold, e.char.HP, e.noenemy = 25, startingGold, -1, 1
		// Match the saved balance so the first shop entry excludes the fixture funding.
		p.char.Gold = startingGold
		now := w.now()
		w.now = func() time.Time { return now }

		clerk := w.freightClerk(&samugirFreight)
		_, count := w.residentFreightOffer(e, clerk, &fishingFreight)
		_, good, margin := w.residentFreightQuote(clerk, &fishingFreight)
		if count < 2 || margin <= 0 || startingGold-good.price*count < w.residentCashReserve(e) {
			t.Errorf("fixture needs profitable native cargo within the treatment budget")
			return
		}
		if w.residentWorkStep(e) {
			t.Error("an unplanned rescue should not take the funded resident away")
		}
		state := w.residentDecisionState(e)
		fast, _ := w.residentFreightOpportunity(e, state)
		wealthy := state
		wealthy.Spendable = 100000
		wealthyValue, _ := w.residentFreightOpportunity(e, wealthy)
		r.contributions = []residentContribution{{Kind: "运货", Points: 12, At: now}}
		capped, cappedReason := w.residentFreightOpportunity(e, state)
		r.contributions = nil
		if wealthyValue >= fast || capped >= fast || !strings.Contains(cappedReason, "预计 +0 行为分") {
			t.Errorf("cash should matter less to a wealthy resident, and the earned-point cap must be quoted: ordinary=%f wealthy=%f capped=%f, %s",
				fast, wealthyValue, capped, cappedReason)
		}
		r.freightRoadSeconds = 30 * 60
		slow, reason := w.residentFreightOpportunity(e, state)
		r.freightRoadSeconds = 0
		if slow <= 0 || slow >= fast || !strings.Contains(reason, "用时约 30 分钟") {
			t.Errorf("the same load should rank lower when past trips took longer: fast=%f slow=%f, %s", fast, slow, reason)
		}
		w.chooseResidentIntent(e)
		if r.intent.Goal != "freight" {
			t.Errorf("expected the funded resident to choose freight by comparing net income, got %+v", r.intent)
			return
		}
		if scripted && (!w.stepResidentSelectedSkill(e) || r.script == nil || r.script.entryID != residentFreightScript.ID) {
			t.Error("the scored choice should start the native freight script")
			return
		}
		if warn {
			if residentHasFreight(e) {
				t.Fatal("the warning must happen before any deposit is made")
			}
			r.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-time.Hour), Best: 100}
			r.training.points = 30
			r.nextLifeReview = time.Time{}
			started := r.script
			if w.reviewResidentLivelihood(e) || r.livelihood.Due != now.Add(residentProbationPeriod) || r.script != started {
				t.Fatal("the warning should preserve the actual freight journey and still start the ordinary review")
			}
		}
		expired := false
		var cargoStarted time.Time
		for range 950 {
			if e.floor == fishingFreight.floor && !residentHasFreight(e) && e.char.Gold > startingGold {
				break
			}
			if cargoStarted.IsZero() && r.freightAccount.Started != 0 {
				cargoStarted = time.Unix(0, r.freightAccount.Started)
			}
			now = now.Add(2 * time.Second)
			e.stepTokens = 2
			if scripted {
				if expire && !expired && residentHasFreight(e) && r.script != nil {
					cargo := r.freightAccount
					r.script.expires = now
					w.stepAIResident(e)
					if r.script != nil || !residentHasFreight(e) || r.freightAccount != cargo {
						t.Error("expiry must keep the paid cargo and its cost basis for native delivery")
						return
					}
					expired = true
					continue
				}
				w.stepAIResident(e)
				continue
			}
			if w.residentDeliveryStep(e) {
				continue
			}
			if !w.stepResidentSelectedSkill(e) {
				t.Errorf("selected work stopped at map %d (%d,%d)", e.floor, e.x, e.y)
				return
			}
		}
		if e.floor != fishingFreight.floor || e.char.Gold != startingGold+count*margin || residentHasFreight(e) || r.tradeMerit.Points <= 0 {
			t.Errorf("delivery did not settle cash and behavior points: map=%d gold=%d score=%d", e.floor, e.char.Gold, r.tradeMerit.Points)
		}
		if r.freightRoadSeconds == 0 || w.aiActorSnapshot(e, e.char).FreightRoadSeconds != r.freightRoadSeconds {
			t.Error("expected the completed route time to be retained in the resident save")
		}
		if cargoStarted.IsZero() || !now.After(cargoStarted) {
			t.Error("expected to observe the cargo purchase before delivery")
			return
		}
		deliverySeconds := int(now.Sub(cargoStarted).Seconds())
		// Saving again after delivery must neither pay nor log the same load again.
		w.saveAIActor(e)
		w.saveAIActor(e)
		if e.char.Gold != startingGold+count*margin {
			t.Errorf("repeated saves changed the settled balance: got %d, want %d", e.char.Gold, startingGold+count*margin)
		}
		deposit, receipts, settlements := 0, 0, 0
		for _, event := range p.history {
			switch event.Kind {
			case "石币流水":
				switch {
				case strings.HasPrefix(event.Text, "向长毛象快递购买"):
					deposit -= event.GoldDelta
				case strings.HasPrefix(event.Text, "向长毛象快递出售"):
					receipts += event.GoldDelta
				}
			case "货运结算":
				settlements++
				want := fmt.Sprintf("收款 %d、保证金 %d、交通成本 0，净收益 %+d 石币 · 耗时 %.1f 分钟",
					count*(good.price+margin), count*good.price, count*margin, float64(deliverySeconds)/60)
				if !strings.HasPrefix(event.Text, want+" · 行为分 ") {
					t.Errorf("settlement history = %q, want prefix %q", event.Text, want)
				}
			}
		}
		if settlements != 1 || deposit != count*good.price || receipts != count*(good.price+margin) {
			t.Errorf("freight history: got %d settlements, deposit %d, receipts %d; want one settlement, deposit %d, receipts %d",
				settlements, deposit, receipts, count*good.price, count*(good.price+margin))
		}
		if scripted {
			outcome := r.scriptExperience[residentFreightScript.ID]
			if r.script != nil || expire != expired || expire == outcome.Useful || !expire && outcome.Gold != count*margin {
				t.Errorf("script should be useful only after actual delivery, got %+v", outcome)
			}
		}
	})
}

func TestResidentFreightUsesAllBagPagesAndProfitableReturnFeather(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		w.RecordAIHistory = true
		p.resident.circuit = &samugirCircuit
		buyer := w.freightClerk(&samugirFreight)
		clerk := w.freightClerk(&fishingFreight)
		if buyer == nil || clerk == nil {
			t.Error("freight counters did not load")
			return
		}
		e := w.placeAIActor(p, clerk.floor, clerk.x-1, clerk.y)
		e.inv = &inventory{}
		e.char.Gold = 5000
		_, count := w.residentFreightOffer(e, clerk, &samugirFreight)
		if count != data.BagSlots {
			t.Errorf("empty backpack should offer all %d slots, got %d", data.BagSlots, count)
		}
		e.char.Level, e.char.HP = 25, -1
		e.inv[data.EquipSlots] = &Item{ID: 13061}
		_, fast := w.residentFreightOpportunity(e, residentDecisionState{})
		if !strings.Contains(fast, "净赚 1168，用时约 2 分钟") {
			t.Errorf("expected the profitable return feather to affect both net income and elapsed time: %s", fast)
		}
		e.char.Gold = w.residentCashReserve(e) + 8
		if value, _ := w.residentFreightOpportunity(e, residentDecisionState{}); value != 0 {
			t.Error("a return load that cannot cover the feather should not be ranked as a job")
		}
		e.char.Gold = 5000
		e.inv[data.EquipSlots] = nil
		var shop *entity
		for _, n := range w.floors[1000] {
			if n.npc != nil && n.npc.Source == "genout/shop_nuke1.create" {
				shop = n
				break
			}
		}
		if shop == nil {
			t.Error("home feather shop did not load")
			return
		}
		w.placeOnFloor(e, 1000, shop.x-1, shop.y, 0)
		if !w.buyResidentFreightFeather(e, &samugirFreight, &fishingFreight) || e.char.Gold != 3000 {
			t.Error("resident did not buy its 2000-stone home feather from the actual shop")
			return
		}
		w.placeOnFloor(e, clerk.floor, clerk.x-1, clerk.y, 0)
		_, count = w.residentFreightOffer(e, clerk, &samugirFreight)
		if count != data.BagSlots-1 {
			t.Errorf("reserved return feather should use one slot, got %d", count)
		}
		if !w.residentDeliveryStep(e) || w.countItem(e, samugirFreight.cargo) != count {
			t.Error("resident did not buy the return cargo at the actual counter")
			return
		}
		receipt := w.aiActorSnapshot(e, e.char).FreightAccount
		if receipt.Units != count || receipt.Deposit != 44*8 || p.resident.tradeMerit.Points != 0 {
			t.Errorf("deposit should be saved without earning points: %+v", receipt)
		}
		w.placeOnFloor(e, fishingVillage, 103, 80, 0)
		if !w.residentDeliveryStep(e) || e.floor != 1000 || w.residentFreightFeatherSlot(e, &samugirFreight) >= 0 {
			t.Error("profitable delivery did not consume its return feather")
			return
		}
		w.placeOnFloor(e, buyer.floor, buyer.x-1, buyer.y, 0)
		if !w.residentDeliveryStep(e) || w.countItem(e, samugirFreight.cargo) != 0 || e.char.Gold != 5000-2000+44*72 {
			t.Errorf("bulk delivery payout incorrect, balance %d", e.char.Gold)
		}
		if total := p.resident.tradeMerit.Points; total <= 0 || total > 6 || p.resident.freightAccount.Cargo != 0 {
			t.Errorf("expected one bounded score for the whole profitable shipment, got %d", total)
		}
		historyOK := false
		for _, event := range p.history {
			if event.Kind == "货运结算" && strings.Contains(event.Text, "交通成本 2000") &&
				strings.Contains(event.Text, "净收益 +1168 石币") {
				historyOK = true
			}
		}
		if !historyOK {
			t.Error("settlement must record native sale receipts minus the deposit and transport")
		}
		w.placeOnFloor(e, fishingVillage, 103, 80, 0)
		e.inv[data.EquipSlots] = &Item{ID: 13061}
		e.inv[data.EquipSlots+1] = &Item{ID: samugirFreight.cargo}
		if w.useResidentFreightFeather(e, &fishingFreight, &samugirFreight) || e.inv[data.EquipSlots] == nil {
			t.Error("one box of cargo should not consume a 2000-stone feather")
		}
	})
}

func TestResidentFreightLoadsBothDirectionsWithoutFeather(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &fishingCircuit
		w.RecordAIHistory = true
		clerk := w.freightClerk(&fishingFreight)
		if clerk == nil || w.freightClerk(&samugirFreight) == nil {
			t.Error("expected both native freight counters")
			return
		}
		e := w.placeAIActor(p, clerk.floor, clerk.x-1, clerk.y)
		const initialGold = 1800
		e.inv = &inventory{}
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 30, -1, initialGold, 1
		now := w.now()
		w.now = func() time.Time { return now }
		p.resident.intent.Goal = "freight"
		p.char.Gold = initialGold
		// Read new entries after each step. Two full loads exceed the history limit.
		const deposit, payout = data.BagSlots * 8, data.BagSlots * 80
		prefix := fmt.Sprintf("收款 %d、保证金 %d、交通成本 0，净收益 %+d 石币 · ", payout, deposit, payout-deposit)
		var seq, debits, receipts, settlements int
		if n := len(p.history); n > 0 {
			seq = p.history[n-1].Seq
		}
		checkSettlements := func(legs int) {
			t.Helper()
			if settlements != legs || debits != legs*deposit || receipts != legs*payout || e.char.Gold != initialGold-debits+receipts {
				t.Errorf("after %d legs: settlements=%d deposits=%d receipts=%d balance=%d", legs, settlements, debits, receipts, e.char.Gold)
			}
		}
		var sawOutboundDelivery, sawReturnLoad bool
		for range 2200 {
			now = now.Add(2 * time.Second)
			e.stepTokens = 2
			if !w.residentDeliveryStep(e) {
				t.Errorf("freight stalled at map %d (%d,%d)", e.floor, e.x, e.y)
				return
			}
			for _, event := range p.history {
				if event.Seq <= seq {
					continue
				}
				seq = event.Seq
				switch event.Kind {
				case "石币流水":
					switch {
					case strings.HasPrefix(event.Text, "向长毛象快递购买"):
						debits -= event.GoldDelta
					case strings.HasPrefix(event.Text, "向长毛象快递出售"):
						receipts += event.GoldDelta
					}
				case "货运结算":
					settlements++
					if !strings.HasPrefix(event.Text, prefix) {
						t.Errorf("unexpected settlement %q", event.Text)
					}
				}
			}
			if !sawOutboundDelivery && e.floor == samugirFreight.floor && !residentHasFreight(e) &&
				w.aiActorSnapshot(e, e.char).FreightAccount.ReturnClerk == samugirFreight.floor {
				sawOutboundDelivery = true
				checkSettlements(1)
			}
			if e.floor == samugirFreight.floor && w.countItem(e, fishingFreight.cargo) == data.BagSlots {
				sawReturnLoad = true
			}
			if sawReturnLoad && e.floor == fishingFreight.floor && !residentHasFreight(e) {
				break
			}
		}
		checkSettlements(2)
		want := initialGold + 2*data.BagSlots*72
		if !sawOutboundDelivery || !sawReturnLoad || e.char.Gold != want || p.resident.freightAccount.ReturnClerk != 0 {
			t.Errorf("wanted two native deliveries and balance %d; got outbound %t, return load %t, balance %d at map %d",
				want, sawOutboundDelivery, sawReturnLoad, e.char.Gold, e.floor)
		}
	})
}

func TestResidentFreightShuttleRestocksBothVillages(t *testing.T) {
	t.Run("original", func(t *testing.T) {
		w, _, _ := setup(t)
		testResidentFreightShuttleRestocksBothVillages(t, w)
	})
	t.Run("fishing area pack", func(t *testing.T) {
		base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
		if base == "" || pack == "" {
			t.Skip("set original and fishing area data directories")
		}
		game, err := data.Load(base)
		if err != nil {
			t.Fatal(err)
		}
		if err := game.ApplyFishingArea(pack); err != nil {
			t.Fatal(err)
		}
		db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "freight.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		w := New(game, db, slog.Default(), 1)
		ctx, cancel := context.WithCancel(t.Context())
		done := make(chan struct{})
		go func() { defer close(done); w.Run(ctx) }()
		defer func() { cancel(); <-done }()
		testResidentFreightShuttleRestocksBothVillages(t, w)
	})
}

func testResidentFreightShuttleRestocksBothVillages(t *testing.T, w *World) {
	t.Helper()
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &fishingCircuit
		w.RecordAIHistory = true
		shop := w.residentFreightFeatherShop(fishingVillage)
		if shop == nil {
			t.Error("expected the native feather store")
			return
		}
		counter := residentCounter(shop)
		e := w.placeAIActor(p, fishingVillage, counter.x, counter.y)
		const initialGold = 30000
		e.inv = &inventory{}
		e.char.Level, e.char.HP, e.char.Gold, e.noenemy = 30, -1, initialGold, 1
		now := w.now()
		w.now = func() time.Time { return now }
		p.resident.intent.Goal = "freight"
		plan, _, _ := w.residentFreightShuttlePlan(e, &fishingFreight, &samugirFreight)
		if plan != (residentFreightShuttle{legs: 10, units: 43, net: 5460}) {
			t.Errorf("want ten full legs and 5460 net after both travel rates, got %+v", plan)
			return
		}
		started := false
		for range 5000 {
			now = now.Add(2 * time.Second)
			e.stepTokens = 2
			if !w.residentDeliveryStep(e) && !w.stepResidentFreightWork(e, true) {
				t.Errorf("freight stalled at map %d (%d,%d)", e.floor, e.x, e.y)
				return
			}
			if p.resident.freightAccount.ShuttleLegs > 0 {
				started = true
			} else if started {
				break
			}
		}
		if !started || e.floor != fishingFreight.floor || e.char.Gold != initialGold+plan.net-4000 ||
			residentHasFreight(e) || w.residentFreightFeatherSlot(e, &fishingFreight) < 0 ||
			w.residentFreightFeatherSlot(e, &samugirFreight) < 0 {
			t.Errorf("want ten deliveries, both next-session feathers and %d cash, got map %d, cash %d, account %+v",
				initialGold+plan.net-4000, e.floor, e.char.Gold, p.resident.freightAccount)
		}
		next, home, away := w.residentFreightShuttlePlan(e, &fishingFreight, &samugirFreight)
		if next.legs != 2 || home.def != nil || away.def != nil || next.net != 2192 {
			t.Errorf("restarting with both feathers should require no startup premium: %+v", next)
		}
	})
}

func TestResidentCanEarnWithoutLoanAndProtectsClinicCash(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.resident.circuit = &samugirCircuit
		e := w.placeAIActor(p, samugirFreight.circuit.villageFloor, 63, 116)
		reserve := w.residentCashReserve(e)
		e.char.HP, e.char.Gold = -1, reserve
		if w.residentWorkStep(e) {
			t.Error("resident dispatched using the protected clinic cash")
		}
		e.char.Gold = reserve + 40
		e.char.Level = 1
		if w.residentWorkStep(e) {
			t.Error("a newly created resident dispatched long-haul freight before it could travel safely")
		}
		e.char.Level = 8
		now := w.now()
		w.now = func() time.Time { return now }
		for range 24 {
			if residentCargoSlot(e, &fishingFreight) >= 0 {
				break
			}
			now = now.Add(2 * time.Second)
			if !w.residentWorkStep(e) {
				t.Error("healthy resident with no loan did not take the paid delivery")
				return
			}
		}
		if residentCargoSlot(e, &fishingFreight) < 0 || e.char.Gold < reserve || p.resident.credit.Principal != 0 {
			t.Error("work should acquire actual cargo with existing spendable cash")
		}
		e.char.Gold = reserve + 120
		p.resident.credit.Principal = 100
		if budget := w.residentDiscretionaryGold(e); budget != 20 {
			t.Errorf("discretionary budget = %d, want 20 after debt and clinic reserve", budget)
		}
	})
}

func TestReturningResidentCanLeaveForeignFreightVillage(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.residentRescue = true
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 103, 80)
		e.char.Hometown, e.char.Elder = 0, -1
		e.char.Level, e.char.Gold, e.char.HP, e.char.MP = 4, 460, -1, 100
		p.resident.circuit, p.resident.returning = &samugirCircuit, true
		pet := w.petAt(e, e.pets.Battle)
		pet.HP = 1
		w.stepAIResident(e)
		if e.floor != samugirCircuit.homeFloor || residentHasFreight(e) {
			t.Errorf("returning from the foreign freight town got floor %d with goal %q", e.floor, p.goal)
		}
	})
}

func TestResidentCanBorrowOnlyTheClinicShortfallNearby(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		lender := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingClinic, 11, 9)
		borrower := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], fishingClinic, 12, 9)
		lender.char.Gold = 1000
		borrower.char.Gold, borrower.char.Level, borrower.char.HP = 2, 40, 1
		borrower.inv = &inventory{}
		cost, ok := w.residentHPTreatmentCost(borrower)
		if !ok || !w.residentLocalClinicLoan(lender) {
			t.Error("nearby funded lender could not cover the clinic shortfall")
			return
		}
		if borrower.char.Gold != cost || lender.char.Gold != 1000-(cost-2) ||
			borrower.aiActor.resident.credit.Principal != cost-2 || w.residentLocalClinicLoan(lender) {
			t.Error("loan did not conserve stone coins or enforce the clinic shortfall and cooldown")
		}
	})
}

func TestResidentFundsProfitableFreightAndRepaysExistingLender(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		lp, bp := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		lender := w.placeAIActor(lp, fishingOutskirts, 114, 663)
		borrower := w.placeAIActor(bp, fishingOutskirts, 114, 662)
		bp.resident.circuit = &fishingCircuit
		borrower.inv = &inventory{}
		borrower.char.Hometown, borrower.char.Elder = 1, -1
		lender.char.Gold = 1000
		borrower.char.Gold, borrower.char.Level, borrower.char.HP = 12, 45, -1
		bp.resident.credit = residentCredit{Lender: lp.key, Principal: 22, Purpose: "治疗耐久"}
		now := w.now()
		w.now = func() time.Time { return now }
		source, target := w.freightClerk(&fishingFreight), w.freightClerk(&samugirFreight)
		_, good, margin := w.residentFreightQuote(source, &samugirFreight)
		reserve := w.residentCashReserve(borrower)
		stake := 3 * good.price
		advance := reserve + stake - 12
		if !w.offerResidentFreightCredit(borrower) || borrower.char.Gold != reserve+stake ||
			lender.char.Gold != 1000-advance || bp.resident.credit.Principal != advance+22 {
			t.Error("a nearby existing lender should advance only cargo and protected reserve, preserving old principal")
			return
		}
		for range 150 {
			now = now.Add(2 * time.Second)
			if residentHasFreight(borrower) || !w.residentWorkStep(borrower) {
				break
			}
		}
		if borrower.floor != source.floor || w.countItem(borrower, samugirFreight.cargo) != 3 ||
			borrower.char.Gold != reserve || bp.resident.credit.FreightStake != 0 || bp.resident.credit.Used {
			t.Error("the advance should buy exactly the agreed cargo while leaving the treatment reserve")
			return
		}
		w.placeOnFloor(borrower, target.floor, target.x-1, target.y, 0)
		if !w.residentDeliveryStep(borrower) || !bp.resident.credit.Used ||
			borrower.char.Gold != reserve+stake+3*margin {
			t.Error("only a completed native cargo sale should show the loan was used")
			return
		}
		if !w.repayResidentFreightCredit(borrower) || borrower.floor != fishingElderHouse {
			t.Error("finishing delivery should return the borrower to the original village using the recorded point")
			return
		}
		for range 150 {
			now = now.Add(2 * time.Second)
			if bp.resident.credit.Principal == 0 || !w.repayResidentFreightCredit(borrower) {
				break
			}
		}
		if bp.resident.credit.Principal != 0 ||
			lender.char.Gold != 1022 || borrower.char.Gold != 12+3*margin-22 {
			t.Error("valid repayment must restore the lender's funds and leave the borrower the trading profit")
		}
	})
}

func TestResidentWithOutstandingLoanLeavesUnaffordableClinic(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingClinic, 9, 7)
		e.char.Level, e.char.Gold = 35, 5
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 3
		p.resident.credit = residentCredit{Lender: "other", Principal: clinicLoan}
		if w.residentCreditStep(e) {
			t.Error("an unaffordable treatment blocked the ordinary clinic exit")
		}
	})
}

func TestResidentLosesBehaviorPointsOnceForLostCargo(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		source, target := &fishingFreight, &samugirFreight
		clerk := w.freightClerk(source)
		if clerk == nil {
			t.Error("expected the native freight clerk")
			return
		}
		e := w.placeAIActor(p, clerk.floor, clerk.x-1, clerk.y)
		e.inv = &inventory{}
		_, good, _ := w.residentFreightQuote(clerk, target)
		e.char.Gold = w.residentCashReserve(e) + good.price
		if !w.residentFreightTrade(e, source, target, -1) || w.countItem(e, target.cargo) != 1 {
			t.Error("resident did not load one actual cargo unit")
			return
		}
		w.dropItem(e, residentCargoSlot(e, target))
		if w.countItem(e, target.cargo) != 0 || p.resident.freightAccount.Cargo != 0 || p.resident.tradeMerit.Points != -1 {
			t.Errorf("lost cargo should close the account at a loss, got %+v and %d points", p.resident.freightAccount, p.resident.tradeMerit.Points)
		}
		w.saveAIActor(e)
		if p.resident.tradeMerit.Points != -1 {
			t.Error("saving again must not charge the loss again")
		}
	})
}
