package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/data"
)

// Focused observer cases, not replacements for the 240s natural reask arms.
// The virtual clock is sampled at the observer boundary; no planner event,
// trigger, deadline, budget, or next-question time is seeded or cleared by
// the natural arms. The bare-block negative control adds only the generic bit.
func TestResidentLedgerFlightObserver714(t *testing.T) {
	for _, mode := range []string{"same_floor_first_answer", "return_through_shop_exit", "mixed_life_and_gap", "life_without_gap_owner", "mixed_life_and_gap_in_village", "life_without_gap_owner_in_village", "blocked_without_gap_owner_in_village", "active_quest_keeps_its_turn", "expired_step_allows_training", "shop_sale_keeps_its_turn", "shop_sale_without_shortfall", "shop_sale_without_shortfall_held", "local_shortfall_keeps_choices", "local_low_hp_keeps_choices", "local_party_keeps_choices", "local_other_work_keeps_choices", "mixed_life_reply_after_move", "local_shortfall_keep_then_funded", "local_shortfall_keep_then_expired", "local_shortfall_reply_crosses_cutoff"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			completed := false
			w.Do(func() {
				e, now, program := ledgerResident(t, w, "on")
				actor, r := e.aiActor, e.aiActor.resident
				key := "script:" + program.ID
				option := "action/supply/" + key
				mixedHome := mode == "mixed_life_and_gap_in_village"
				bareBlocked := mode == "blocked_without_gap_owner_in_village"
				unownedHome := mode == "life_without_gap_owner_in_village" || bareBlocked
				answer := option
				lateMove := mode == "mixed_life_reply_after_move"
				saleHeld := mode == "shop_sale_without_shortfall_held"
				saleListed := mode == "shop_sale_without_shortfall" || saleHeld
				sale := mode == "shop_sale_keeps_its_turn" || saleListed
				cashRecovered, cashExpired := mode == "local_shortfall_keep_then_funded", mode == "local_shortfall_keep_then_expired"
				cashLate := mode == "local_shortfall_reply_crosses_cutoff"
				cashControl := cashRecovered || cashExpired || cashLate
				localNoQuote := cashControl || mode == "local_shortfall_keeps_choices" || mode == "local_low_hp_keeps_choices" ||
					mode == "local_party_keeps_choices" || mode == "local_other_work_keeps_choices"
				if mixedHome || lateMove || localNoQuote && !cashControl {
					answer = "keep" // independent event is not a direction to buy
				}
				input := make(chan actorObservation, 1)
				brain := NewAIDialogue(ledger714FixedModel{option: answer, input: input}, fishingVillage, "", "").NewActorBrain()
				defer w.UseAIActorBrain(nil)
				stats := &w.aiActors.workLedgerStats.Model
				step := func() { *now = now.Add(time.Second); w.stepAIActors(*now, true, true, false) }
				finish := func(q *residentLedgerPlanRequest) actorObservation {
					t.Helper()
					select {
					case brain.decisions <- struct{}{}:
						<-brain.decisions
					case <-time.After(10 * time.Second):
						t.Fatal("fixed observer reply did not post")
					}
					w.drain()
					select {
					case obs := <-input:
						if !q.replied || !slices.Equal(obs.Options, q.options) {
							t.Fatal("fixed reply missing or choices not bound to the actual request")
						}
						return obs
					default:
						t.Fatal("fixed observer input was not captured")
						return actorObservation{}
					}
				}
				openPlanner := func() {
					w.EnableResidentLedgerModel()
					w.UseAIActorBrain(brain)
				}
				mixed, unowned := mode == "mixed_life_and_gap" || mixedHome || lateMove, mode == "life_without_gap_owner" || unownedHome
				away, expired := mode == "return_through_shop_exit", mode == "expired_step_allows_training"
				committed := mode == "active_quest_keeps_its_turn"
				e.char.Gold = 100000 // same opening balance as interruptLedgerFlight
				opening := &inventory{}
				var listed *Item
				var listedAt time.Time
				if saleListed {
					e.inv = opening
					listed = ledger714EquipSale(t, w, e)
					const slot = data.EquipSlots
					_, price, listable := w.residentListable(e, slot)
					if !listable || price <= 0 || e.floor != fishingVillage || w.residentCashShortfall(e) != 0 {
						t.Fatalf("fixture: no genuine stall candidate listable=%t price=%d floor=%d shortfall=%d", listable, price, e.floor, w.residentCashShortfall(e))
					}
					if _, exists := r.listedSince[listed]; exists {
						t.Fatal("fixture: listing clock started before acceptance")
					}
					w.vendorSet(e, "备用装备", []int{0}, []int{slot}, []int{price})
					listedAt = r.listedSince[listed]
					if listedAt.IsZero() || !listedAt.Equal(*now) || e.stall == nil ||
						!slices.ContainsFunc(e.stall.entries, func(v vendorEntry) bool {
							return v.kind == 0 && v.slot == slot && v.itemID == listed.ID && v.price == price
						}) {
						t.Fatal("fixture: listing was not accepted for this exact bag item")
					}
					w.vendorEnd(e)
					// Age the listing monotonically before the PC2 gap even exists.
					// In the held control leave room for the live minute observer.
					age := residentListingDeadline
					if saleHeld {
						age -= 3 * time.Minute
					}
					*now = listedAt.Add(age)
				}
				w.observeResidentWorkLedger(e)
				l := r.workLedger
				p := &l.planner
				if !mixed && !unowned {
					// Settle the genuine life event before starting the paid step,
					// so it cannot be mistaken for a uniquely owned gap later.
					openPlanner()
					w.observeResidentWorkLedger(e)
					w.stepResidentLedgerPlanner(e)
					q := p.pending
					if q == nil || q.blocked || stats.Calls != 1 {
						t.Fatal("fixture: no standalone life request")
					}
					finish(q)
					w.stepResidentLedgerPlanner(e)
					if q.reply != "keep" || p.pending != nil || stats.Dispatched != 0 {
						t.Fatal("fixture: life request did not settle without an action")
					}
				}
				f := interruptLedgerFlightWithBag714(t, w, e, now, program, 5000, true, step, opening)
				block := l.block(key)
				if block == nil || block.checkpoint == nil || block.checkpoint.run != f.run || block.checkpoint.floor != fishingVillage || f.run.pc != 2 {
					t.Fatal("fixture: no paid step followed by the actual missing-ticket checkpoint")
				}
				if block.Filler != nil {
					block.Filler.Until = *now // separate spent-filler fixture, not a planner clock
				}
				block.Fill = true
				e.char.Points = 0
				r.nextGift, r.nextBehaviorSpend = now.Add(time.Hour), now.Add(time.Hour)
				r.nextEnergySupply, r.nextDoctor = now.Add(time.Hour), now.Add(time.Hour)
				if !away && !expired && !mixed && !unowned {
					// Isolate the same-floor checkout from an unrelated training trip.
					r.retryTrainingRoute = now.Add(time.Hour)
				}
				if away || sale || committed || mixed && !mixedHome || unowned && !unownedHome {
					// Start inside the actual shop, away from its door. The return
					// arm must use native movement/exit; no scripted return warp.
					const startX, startY = 16, 16 // (10,11) is an impassable tile in floor 2001.
					shop, exit := fishingCircuit.gearShopFloor, fishingCircuit.leaveGearShop
					floor := w.game.Floors[shop]
					if floor == nil || !w.game.Tiles.Walkable(floor, startX, startY) {
						t.Fatalf("fixture: shop floor %d start (%d,%d) is not walkable", shop, startX, startY)
					}
					warp, ok := w.game.WarpAt(shop, exit.x, exit.y)
					if !ok || warp.ToFloor != fishingVillage || warp.Free != "" || w.warpClosedReason(warp) != "" {
						t.Fatal("fixture: loaded shop exit does not lead publicly to the checkpoint floor")
					}
					if !w.warpForAny(e, shop, startX, startY, false) || e.floor != shop || e.x != startX || e.y != startY {
						t.Fatal("fixture: cannot place at the walkable shop start")
					}
					path := w.searchAIResidentPath(e, startX, startY, exit, 16)
					if len(path) <= 2 || len(path) > 16 {
						t.Fatalf("fixture: wanted a native path of 3–16 steps to the real exit, got %d", len(path))
					}
					t.Logf("shop start=(%d,%d) public exit=(%d,%d) path_steps=%d", startX, startY, exit.x, exit.y, len(path))
				}
				due, gap := block.Since.Add(time.Minute), ledgerGapOf(block)
				if now.After(due.Add(-time.Second)) {
					t.Fatal("fixture: missed the before-minute boundary")
				}
				*now = due.Add(-time.Second)
				if unowned {
					openPlanner()
				}
				w.observeResidentWorkLedger(e)
				if len(p.triggers) != 0 || p.events&ledgerPlanBlocked != 0 {
					t.Fatalf("real observer attributed a premature gap: events=%d owners=%d", p.events, len(p.triggers))
				}
				if !unowned {
					*now = due
					if mixed {
						openPlanner()
					}
					if cashControl {
						e.char.Gold = 0 // The real observer sees lost buying power with the mature gap.
					}
					w.observeResidentWorkLedger(e)
				}
				want := ledgerPlanBlocked
				if cashControl {
					want |= ledgerPlanChanged
				}
				if mixed {
					want |= ledgerPlanLife
				} else if unowned {
					want = ledgerPlanLife
					if bareBlocked {
						// A genuine life notification plus a legacy bare blocked bit
						// must not borrow the real but still unattributed PC2 gap.
						want |= ledgerPlanBlocked
						p.queue(ledgerPlanBlocked, *now)
					}
				}
				if p.events != want || (unowned && len(p.triggers) != 0) || (!unowned && (len(p.triggers) != 1 || p.triggers[key] != gap)) {
					t.Fatalf("fixture: event ownership not separable: events=%d want=%d owners=%d", p.events, want, len(p.triggers))
				}
				t.Logf("observer age=%s floor=%d events=%d owners=%d next=%s remaining=%s", now.Sub(block.Since), e.floor, p.events, len(p.triggers), p.next.Sub(*now), p.until.Sub(*now))
				calls := stats.Calls
				if committed {
					r.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: "adult-rite"}}}
					r.activity = activityQuest
					intent, floor, x, y, next := r.intent, e.floor, e.x, e.y, p.next
					if w.ledgerFirstFlightGap(e, l, *now) != block || w.residentCurrentWork(e).Key != "quest:adult-rite" {
						t.Fatal("control did not reach the owned flight gate with an active quest")
					}
					checked, used := w.stepOwnedLedgerFirstFlight(e, l)
					if checked || used || r.intent != intent || e.floor != floor || e.x != x || e.y != y || p.pending != nil ||
						!p.next.Equal(next) || p.triggers[key] != gap || f.run.pc != 2 || stats.Calls != calls || e.char.Gold != f.gold {
						t.Fatal("the old flight diverted an active quest or used its own planning slot")
					}
					completed = true
					return
				}
				var cashCutoff time.Time
				if mixed || unowned || localNoQuote {
					// Exercise the decision gate, not the route scheduler, for these controls.
					r.intent = residentIntent{Goal: "explore", Until: now.Add(3 * time.Minute)}
					switch mode {
					case "local_shortfall_keeps_choices", "local_shortfall_keep_then_funded", "local_shortfall_keep_then_expired":
						e.char.Gold = 0
					case "local_low_hp_keeps_choices":
						e.char.HP = 1
					case "local_party_keeps_choices":
						e.party = &party{slots: [partyMax]*entity{e}}
						defer func() { e.party = nil }()
					case "local_other_work_keeps_choices":
						r.intent = residentIntent{Goal: "quest", Until: now.Add(3 * time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: "adult-rite"}}}
						r.activity = activityQuest
					}
					gold, originalUntil := e.char.Gold, p.until
					if cashControl {
						state := w.residentDecisionState(e)
						ranked := w.residentLedgerPlanRanking(e, state)
						if !slices.ContainsFunc(ranked[:], func(b residentBid) bool {
							return b.Goal == "forage" && w.residentLedgerPlanBidAllowed(e, b, ranked[0], state)
						}) {
							t.Fatal("fixture: no real village forage action at zero gold")
						}
					}
					if localNoQuote {
						if w.ledgerFirstFlightGap(e, l, *now) != block ||
							w.ledgerFirstFlightUncommitted(e, block) && w.ledgerFirstFlightQuotable(e, block) {
							t.Fatal("fixture: expected a genuine local gap but no payable first-flight decision")
						}
						if checked, used := w.stepOwnedLedgerFirstFlight(e, l); checked || used || p.pending != nil {
							t.Fatal("unpayable local gap took priority over the native turn")
						}
					}
					w.stepResidentLedgerPlanner(e)
					q := p.pending
					wantFloor := fishingCircuit.gearShopFloor
					if mixedHome || unownedHome || localNoQuote {
						wantFloor = fishingVillage
					}
					wantRequest := want
					if mixed && !mixedHome {
						wantRequest &^= ledgerPlanBlocked
					}
					if q == nil || q.floor != wantFloor || q.blocked != (wantRequest&ledgerPlanBlocked != 0) || stats.Calls != calls+1 {
						t.Fatal("independent life event did not reach its own decision")
					}
					obs := finish(q)
					t.Log(ledger714Question(q, obs, option, f))
					if obs.Reason != wantRequest.label() || !slices.Contains(obs.Options, "keep") || obs.ScoredOptions == nil {
						t.Fatal("independent life decision or its native alternatives were removed")
					}
					if mixedHome || unownedHome {
						if raw := w.ledgerSupplyQuote(e, block, true); raw.run != f.run || raw.fact.Option != option || raw.pc != 2 || raw.fact.Gold != f.price {
							t.Fatal("control lacks a genuinely payable same-floor quote before attribution")
						}
					}
					if cashControl && !slices.ContainsFunc(obs.ScoredOptions[:], func(b residentBid) bool {
						return b.Goal == "forage" && slices.Contains(obs.Options, residentLedgerBid(b).option())
					}) {
						t.Fatal("temporarily unavailable flight suppressed the real forage alternative")
					}
					offer, permitted := q.supply[option]
					if permitted != mixedHome || slices.Contains(obs.Options, option) != mixedHome ||
						mixedHome && (offer.run != f.run || offer.pc != 2 || offer.fact.Gold != f.price || q.flightRecheck != nil || q.afterMove == nil || q.afterMove.gaps[key] != gap) {
						t.Fatal("independent decision suppressed options or acquired the wrong step's quote")
					}
					if unownedHome && !slices.ContainsFunc(obs.LedgerPlanFacts.Supply, func(s residentSupplyOption) bool {
						return s.Work == key && s.Option == "" && s.Failure == "unattributed_checkpoint"
					}) {
						t.Fatal("same-floor unowned quote was not explicitly refused")
					}
					if mixed && !mixedHome && (q.afterMove != nil || q.flightCheck != nil || q.flightDeferred == nil ||
						q.flightDeferred.gaps[key] != gap || q.flightDeferred.until != originalUntil) {
						t.Fatal("independent question swallowed the owned gap or attached it to the wrong reply")
					}
					if localNoQuote && (q.afterMove != nil || q.flightCheck != nil || !q.waitUntil.IsZero()) {
						t.Fatal("local unavailable quote held the rule turn or created a targeted retry")
					}
					if localNoQuote && !slices.ContainsFunc(obs.LedgerPlanFacts.Supply, func(s residentSupplyOption) bool {
						return s.Work == key && s.Option == "" && s.Failure != "" && s.Failure != "unattributed_checkpoint"
					}) {
						t.Fatal("unavailable but owned step was misreported as unattributed")
					}
					if lateMove && !w.warpForAny(e, fishingVillage, 65, 58, false) {
						t.Fatal("fixture could not move between the callback and application")
					}
					next := p.next
					w.stepResidentLedgerPlanner(e)
					if mixed && !mixedHome && (p.triggers[key] != gap || p.events != ledgerPlanBlocked ||
						p.until != originalUntil || p.next != next || p.flightRetry != nil || p.gapRetry != nil) {
						t.Fatal("retiring the independent reply did not restore just the original first check")
					}
					if lateMove && stats.StaleAfterCallback.Floor != 1 {
						t.Fatal("late independent reply did not retire on the floor change")
					}
					if q.reply != "keep" || p.pending != nil || stats.Dispatched != 0 || stats.FlightsPaid != 0 || stats.SuppliesBought != 0 ||
						w.contractItemCount(e, f.missing) != 0 || e.char.Gold != gold || f.run.pc != 2 {
						t.Fatal("mixed keep or unowned notification started checkout or advanced the original step")
					}
					if lateMove {
						// Sample the original cadence after the controlled floor
						// change, not an early wake or an answer-derived retry.
						*now = next.Add(-time.Nanosecond)
						w.stepResidentLedgerPlanner(e)
						if p.pending != nil || stats.Calls != calls+1 || p.next != next || p.triggers[key] != gap {
							t.Fatal("the restored first check fired ahead of cadence")
						}
						*now = next
						w.stepResidentLedgerPlanner(e)
						first := p.pending
						if first == nil || first == q || first.floor != fishingVillage || first.flightRecheck != nil ||
							stats.Calls != calls+2 || first.supply[option].run != f.run || first.supply[option].pc != 2 {
							t.Fatal("the first eligible home check was lost or issued as a stale-reply retry")
						}
						finish(first)
						w.stepResidentLedgerPlanner(e)
						if p.pending != nil || stats.FlightsPaid != 0 || e.char.Gold != gold || f.run.pc != 2 {
							t.Fatal("keeping the fresh local offer changed the original order")
						}
					}
					if !cashControl {
						completed = true
						return
					}
					hold := p.localFirstFlight
					cashCutoff = minLedgerFlightTime(originalUntil, block.RetryAfter, f.run.expires, r.lastScriptUntil)
					if hold == nil || hold.gap != gap || hold.checkpoint != block.checkpoint || hold.pc != 2 || hold.entry != f.entryID ||
						hold.until != cashCutoff || p.events != 0 || len(p.triggers) != 0 || !next.Add(time.Second).Before(cashCutoff) {
						t.Fatal("keep lost the live gap, extended its clock, or left a question queued")
					}
					for _, at := range []time.Time{next, next.Add(time.Second)} {
						*now = at
						if checked, used := w.stepOwnedLedgerFirstFlight(e, l); checked || used {
							t.Fatal("still short: owned flight took a rule turn")
						}
						w.stepResidentLedgerPlanner(e)
						if p.localFirstFlight != hold || p.pending != nil || p.next != next || p.events != 0 ||
							stats.Calls != calls+1 || stats.FlightsPaid != 0 || e.char.Gold != gold || f.run.pc != 2 {
							t.Fatal("still short: same gap spent another question, money or cadence")
						}
					}
					// Supply the balance as a fixture change, not an earnings claim.
					// No new observer attribution is allowed for the old episode.
					e.char.Gold = f.gold
					if cashExpired {
						*now = cashCutoff
						w.stepOwnedLedgerFirstFlight(e, l)
						w.stepResidentLedgerPlanner(e)
						if p.localFirstFlight != nil || p.pending != nil || p.events != 0 || len(p.triggers) != 0 ||
							stats.Calls != calls+1 || stats.Dispatched != 0 || stats.FlightsPaid != 0 || e.char.Gold != f.gold || f.run.pc != 2 {
							t.Fatal("money at the exact original cutoff resurrected the old step")
						}
						completed = true
						return
					}
				}
				if expired {
					*now = f.run.expires // natural cutoff: do not edit the original run
					r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
					if block.checkpoint.valid(e, program, *now) {
						t.Fatal("fixture: original step was still eligible at expiry")
					}
				} else {
					r.intent = residentIntent{Goal: "explore", Until: now.Add(3 * time.Minute)}
				}
				var stages []string
				w.aiActors.ledgerFlightTrace = func(subject *entity, stage string, _ int) {
					if subject == e {
						stages = append(stages, stage)
					}
				}
				defer func() { w.aiActors.ledgerFlightTrace = nil }()
				turn := func() {
					stages = stages[:0]
					floor, x, y, events, owners, next := e.floor, e.x, e.y, p.events, len(p.triggers), p.next
					step()
					t.Logf("observer tick=%s floor=%d>%d moved=%t returning=%t route=%t events=%d>%d owners=%d>%d next=%s>%s expiry_in=%s calls=%d stages=%v", now.Sub(due), floor, e.floor,
						floor != e.floor || x != e.x || y != e.y, r.returning, r.nativeRouteID != "" || r.trainingRoute != nil, events, p.events, owners, len(p.triggers), next.Sub(*now), p.next.Sub(*now), p.until.Sub(*now), stats.Calls-calls, stages)
				}
				if sale {
					// Keep the exact accepted object in its slot for no-shortfall
					// cases. The original low-cash case still uses unlisted gear.
					if !saleListed {
						ledger714EquipSale(t, w, e)
					} else if e.inv[data.EquipSlots] != listed || r.listedSince[listed] != listedAt || e.stall != nil {
						t.Fatal("fixture: accepted gear or its first listing time did not survive to the counter")
					}
					if mode == "shop_sale_keeps_its_turn" {
						e.char.Gold = 0
					}
					low := w.residentCashShortfall(e) > 0
					offer := w.residentGearOffer(e, e.floor, false)
					atCounter := offer.shop != nil && residentCounter(offer.shop).reached(e.x, e.y)
					t.Logf("714 sale preflight: shop=%t expected_slot=%t positive=%t at_counter=%t shortfall=%t free=%d",
						offer.shop != nil, offer.slot == data.EquipSlots, offer.total > 0, atCounter, low, w.freeBagSlots(e))
					if saleListed {
						age := now.Sub(listedAt)
						held := w.residentListingHeld(e, data.EquipSlots)
						t.Logf("714 accepted listing: age=%s held=%t due=%t", age, held, age >= residentListingDeadline)
						if low || w.freeBagSlots(e) < residentFieldJunkFree || held != saleHeld || (age < residentListingDeadline) != saleHeld {
							t.Fatal("fixture: no-shortfall listing is on the wrong side of its native deadline")
						}
						if saleHeld {
							if offer.shop != nil || w.ledgerFirstFlightGap(e, l, *now) != block ||
								stats.Calls != calls || p.triggers[key] != gap || f.run.pc != 2 || e.char.Gold != f.gold {
								t.Fatal("held listing leaked a native quote or mutated the original paid step")
							}
							completed = true
							return
						}
					}
					if offer.shop == nil || offer.slot != data.EquipSlots || offer.total <= 0 ||
						residentCounter(offer.shop).reached(e.x, e.y) || low != (mode == "shop_sale_keeps_its_turn") {
						t.Fatal("fixture: no genuine local sale that needs a counter approach")
					}
					if path := w.searchAIResidentPath(e, e.x, e.y, residentCounter(offer.shop), 16); len(path) == 0 {
						t.Fatal("fixture: local sale counter is unreachable")
					}
					r.intent = residentIntent{Goal: "market", Until: now.Add(3 * time.Minute)}
					if w.ledgerFirstFlightGap(e, l, *now) != block || !w.ledgerFirstFlightUncommitted(e, block) {
						t.Fatal("fixture: did not reach the original priority conflict")
					}
					gold, x, y := e.char.Gold, e.x, e.y
					for i := 0; i < 32 && e.inv[offer.slot] != nil; i++ {
						turn()
						if e.floor != offer.shop.floor || slices.Contains(stages, "first_flight:walk_to_checkpoint_floor") ||
							stats.Calls != calls || p.triggers[key] != gap || f.run.pc != 2 {
							t.Fatal("first flight interrupted the native sale trip")
						}
					}
					if e.inv[offer.slot] != nil || e.char.Gold != gold+offer.total || (e.x == x && e.y == y) {
						t.Fatal("no actual counter movement and native sale settlement")
					}
					completed = true
					return
				}
				if expired {
					trained, travelled := false, false
					for range 60 {
						turn()
						if q := p.pending; q != nil && !q.replied {
							if obs := finish(q); slices.Contains(obs.Options, option) {
								t.Fatal("expired step remained a payable choice")
							}
						}
						trained = trained || slices.Contains(stages, "rule:training_travel")
						if trained && (r.trainingRoute != nil || r.nativeRouteID != "" || e.floor == fishingOutskirts) {
							travelled = true
							break
						}
					}
					if !travelled || stats.FlightsPaid != 0 || stats.Dispatched != 0 || f.run.pc != 2 {
						t.Fatal("no native training release was observed without resurrecting the old step")
					}
					completed = true
					return
				}
				var first *residentLedgerPlanRequest
				wantCalls := calls + 1
				if cashRecovered || cashLate {
					wantCalls++
					if cashRecovered {
						w.observeResidentWorkLedger(e)
						if p.events != ledgerPlanChanged || len(p.triggers) != 0 {
							t.Fatal("fixture: cash change re-attributed the old block instead of raising an ordinary event")
						}
					} else {
						*now = cashCutoff.Add(-time.Nanosecond)
						r.intent = residentIntent{Goal: "explore", Until: now.Add(3 * time.Minute)}
					}
					w.stepResidentLedgerPlanner(e)
					first = p.pending
					if first == nil || p.localFirstFlight != nil || first.localFirstKey != key || !first.localFirstUntil.Equal(cashCutoff) {
						t.Fatal("funds did not wake the original first question with its original cutoff")
					}
					t.Log(ledger714Question(first, finish(first), option, f))
				} else if away {
					if w.residentGearOffer(e, e.floor, false).shop != nil || w.residentJunkOffer(e, e.floor, false).shop != nil {
						t.Fatal("fixture: the no-sale return control actually has a local sale")
					}
					returned, early, awayDueIdle := false, false, false
					for range 120 {
						floor, paced := e.floor, actor.pacedStep
						prevNext, prevUntil := p.next, p.until
						dueIdle := !now.Add(time.Second).Before(p.next) && w.ledgerQuestionReady(e, l)
						turn()
						if slices.Contains(stages, "first_flight:walk_to_checkpoint_floor") &&
							(!p.next.Equal(prevNext) || !p.until.Equal(prevUntil) || p.triggers[key] != gap || stats.Calls != calls || e.char.Gold != f.gold || block.checkpoint.run != f.run || f.run.pc != 2) {
							t.Fatal("native return changed the original timing, gap, or budget before a same-floor question")
						}
						awayDueIdle = awayDueIdle || dueIdle && floor == fishingCircuit.gearShopFloor && e.floor == floor &&
							!paced.Equal(actor.pacedStep) && !slices.Contains(stages, "rule_exit_next")
						returned = returned || floor == fishingCircuit.gearShopFloor && e.floor == fishingVillage
						if q := p.pending; q != nil && !q.replied {
							obs := finish(q)
							t.Log(ledger714Question(q, obs, option, f))
							if !returned || q.floor != fishingVillage {
								early = true
								continue // keep observing the original cadence and native return
							}
							first = q
							break
						}
					}
					if early || !returned || !awayDueIdle {
						t.Errorf("first-check opportunity: away due and idle turn=%t premature question=%t native shop return=%t", awayDueIdle, early, returned)
					}
				} else {
					w.stepResidentLedgerPlanner(e)
					first = p.pending
					if first != nil {
						t.Log(ledger714Question(first, finish(first), option, f))
					}
				}
				if first == nil || first.floor != fishingVillage || first.reply != option || first.flightRecheck != nil || stats.Calls != wantCalls {
					t.Fatal("no single first effective same-floor question at the native planner boundary")
				}
				quote := first.supply[option]
				if first.flightCheck == nil || quote.run != f.run || quote.pc != 2 || quote.fact.Gold != f.price {
					t.Fatal("first answer did not bind the original PC2 and current ordinary quote")
				}
				if cashLate {
					*now = cashCutoff
					w.stepResidentLedgerPlanner(e)
					if p.pending != nil || stats.StaleAfterCallback.SupplyNeed != 1 || stats.Dispatched != 0 ||
						stats.FlightsPaid != 0 || stats.SuppliesBought != 0 || e.char.Gold != f.gold || f.run.pc != 2 {
						t.Fatal("answer crossing the original deadline authorized checkout")
					}
					completed = true
					return
				}
				var ticket *Item
				advanced := false
				for range 120 {
					pc, gold := f.run.pc, e.char.Gold
					_, before := w.residentScriptNamedItem(e, f.missing.Name)
					turn()
					_, after := w.residentScriptNamedItem(e, f.missing.Name)
					if slices.Contains(stages, "checkout") && before == nil && after != nil && gold-e.char.Gold == f.price && f.run.flight != nil && f.run.flight.ticket == after {
						ticket = after
					}
					if slices.Contains(stages, "advance") && ticket != nil && before == ticket && after == nil && pc == 2 && f.run.pc == 3 && r.script == f.run && e.floor == 5000 {
						advanced = true
						break
					}
				}
				if advanced {
					for range 3 {
						turn() // no second checkout on the next ordinary turns
					}
				}
				entry := l.find(residentTierShort, key)
				if !advanced || actor.entity != e || actor.resident != r || r.workLedger != l || l.fromPreviousLife(e) || entry == nil || entry.ID != f.entryID ||
					stats.Calls != wantCalls || stats.Dispatched != 1 || stats.FlightsPaid != 1 || stats.FlightsAdvanced != 1 || stats.SuppliesBought != 1 ||
					stats.SupplyGold != uint64(f.price) || f.gold-e.char.Gold != f.price || w.contractItemCount(e, f.home) != 0 || w.contractItemCount(e, f.missing) != 0 {
					t.Fatal("first answer did not settle one real debit and consume that ticket at the same PC2→3")
				}
				completed = true
			})
			if !completed || w.Panics() != 0 {
				t.Fatal("observer sample did not finish")
			}
		})
	}
}

// Real native weapon counter stock: an equipped winner and a spare ax.
func ledger714EquipSale(t *testing.T, w *World, e *entity) *Item {
	t.Helper()
	def := w.game.Items[10]
	if def == nil {
		t.Fatal("fixture: missing shop weapon")
	}
	wear := data.EquipSlot(def.Type)
	if wear < 0 {
		t.Fatal("fixture: no native equipment slot")
	}
	e.inv[wear] = w.newItem(def)
	e.inv[wear].Mods[data.ModAtk] += 60
	spare := w.newItem(def)
	e.inv[data.EquipSlots] = spare
	return spare
}
