package world

import (
	"encoding/json"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func checkFreightFunding(t *testing.T, w *World, started, funded, queued, paid, resumed uint64) {
	t.Helper()
	want := residentFreightFundingStats{Started: started, SettledAtTarget: funded, Queued: queued, Paid: paid, ResumedAfterPayment: resumed}
	if got := w.aiActors.workLedgerStats.FreightFunding; got != want {
		t.Errorf("freight funding = %+v, want %+v", got, want)
	}
}

func TestResidentFreightFundsFlight(t *testing.T) {
	for _, mode := range []string{"complete", "experience", "expired", "manual"} {
		t.Run(mode, func(t *testing.T) { testFreightFundsFlight(t, mode) })
	}
}
func testFreightFundsFlight(t *testing.T, mode string) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		*now = time.Unix(saEra+3700, 0)
		w.EnableResidentPacing()
		w.aiActors.scripts[residentFreightScript.ID] = &residentFreightScript
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		r.nextGearSupply = now.Add(time.Hour)
		e.inv = &inventory{}
		const initial = 7000
		e.char.Gold, e.noenemy = initial, 1
		e.char.HP, e.char.MP = w.maxHPMP(e)
		item := activities.ContractItem{Name: "feather:3000", Count: 1}
		offer := w.residentFeatherOffer(e, e.floor, item.Name, 100000)
		price := offer.good.price
		p.Title, p.Category, p.Floor = "飞往加加村", "任务", e.floor
		p.Code = [][]string{{"useitem", item.Name}, {"delay", "30000"}, {"end"}}
		p.Contract = contractProgram(e, activities.ContractRequires{Items: []activities.ContractItem{item}}).Contract
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: activities.Point{e.x, e.y}, trial: true}}}
		var wantPurchases uint64
		if mode == "experience" {
			w.EnableExperienceScripts()
			spec := experienceScriptSpec{Source: p.ID, SourceVersion: flightLessonVersion(p),
				Floor: e.floor, X: offer.shop.x, Y: offer.shop.y, Destination: 3000, Item: offer.good.def.ID, Price: price}
			w.settleExperienceDraft(e, &residentScriptRun{script: p, experienceDraft: &experienceScriptDraft{
				spec: spec, purchased: *now, life: e.char.ID, trans: e.char.Trans,
			}})
			wantPurchases = 1
		}
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "script", Script: p.ID}
		r.intent = residentIntent{Goal: "script", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
		if w.runResidentScoredAction(e, bid) {
			t.Fatal("started without fare")
		}
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		b := l.block("script:" + p.ID)
		if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "freight" {
			t.Fatalf("missing freight bid: %+v intent=%s", b, r.intent.Goal)
		}
		if mode == "manual" {
			w.startResidentScript(e, &residentFreightScript)
			checkFreightFunding(t, w, 0, 0, 0, 0, 0)
			if r.script.freightParent != "" {
				t.Fatal("manual freight inherited a pending order")
			}
			return
		}
		expired := false
		start := *now
		var changes []int
		var funded, bought time.Duration
		checked := false
		for range 1800 {
			old, floor := e.char.Gold, e.floor
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIActors(*now, true, true, false)
			if mode == "expired" && checked && r.sharedAssist != nil && r.sharedAssist.care == careSupply && !expired {
				r.intent.Until = *now
				expired = true
			}
			if expired && r.sharedAssist == nil {
				checkFreightFunding(t, w, 1, 1, 1, 0, 0)
				if bought != 0 || e.char.Gold != 11336 || w.contractItemCount(e, item) != 0 {
					t.Fatal("expired purchase charged")
				}
				return
			}
			if !checked && w.freightFundedResume(e, p) {
				checked = true
				until := r.nextScriptTrial
				r.nextScriptTrial, l.Resume.gapTrial = *now, *now
				if w.freightReceipt(e, p.ID) != nil {
					t.Error("unrelated dispatch inherited script receipt")
				}
				r.dispatchReceipt = residentSelectedBid(r.intent).freightProof
				if w.supplyResume(e, p) != nil || w.freightReceipt(e, p.ID) != l.Resume {
					t.Error("cooldown changed receipt or authorization")
				}
				r.dispatchReceipt = nil
				r.nextScriptTrial, l.Resume.gapTrial = until, until
				other := *p
				other.ID = "different"
				if w.freightFundedResume(e, &other) {
					t.Fatal("unrelated program")
				}
				r.nextScriptTrial = r.nextScriptTrial.Add(time.Second)
				if w.freightFundedResume(e, p) {
					t.Fatal("new cooldown")
				}
				r.nextScriptTrial = r.nextScriptTrial.Add(-time.Second)
				deadline := l.Resume.Deadline
				l.Resume.Deadline = *now
				if w.freightFundedResume(e, p) {
					t.Fatal("expired resume")
				}
				l.Resume.Deadline = deadline
			}
			if e.char.Gold < w.residentProtectedGold(e) {
				t.Fatal("spent protected cash")
			}
			if e.char.Gold != old {
				if old == 4648 && e.char.Gold == 8168 {
					if e.char.Gold < b.NeedGold || r.script != nil {
						t.Error("expected first receipt to cross the threshold and settle the script")
					}
					checkFreightFunding(t, w, 1, 1, 1, 0, 0)
				}
				changes = append(changes, e.char.Gold-old)
				if funded == 0 && e.char.Gold >= price+w.residentProtectedGold(e) {
					funded = now.Sub(start)
				}
				if old-e.char.Gold == price {
					bought = now.Sub(start)
					checkFreightFunding(t, w, 1, 1, 1, 1, 0)
					if r.script != nil {
						t.Error("source script already running at checkout")
					}
				}
			}
			if e.char.Gold != old || e.floor != floor {
				t.Logf("%s floor=%d gold=%d delta=%d goal=%s cargo=%d reserve=%d", now.Sub(start), e.floor, e.char.Gold, e.char.Gold-old, e.aiActor.goal, r.freightAccount.Cargo, w.residentCashReserve(e))
			}
			if e.floor == 3000 {
				break
			}
		}
		t.Logf("funded=%s bought=%s flight/stop=%s changes=%v", funded, bought, now.Sub(start), changes)
		checkFreightFunding(t, w, 1, 1, 1, 1, 1)
		if got := w.experienceUsage.Resident.Purchased; got != wantPurchases {
			t.Errorf("experience purchases = %d, want %d", got, wantPurchases)
		}
		if (mode != "complete" && mode != "experience") || !checked || e.floor != 3000 || residentHasFreight(e) || r.freightAccount.Cargo != 0 || price != 7500 ||
			!slices.Equal(changes, []int{-2000, -352, 3520, -352, 3520, -price}) ||
			w.contractItemCount(e, item) != 0 || !historyHas(e, "脚本开始", p.Title) || w.aiActors.workLedgerStats.Resumed != 1 {
			t.Errorf("expected a settled round trip and one funded flight: floor=%d gold=%d goal=%s resumed=%d", e.floor, e.char.Gold, e.aiActor.goal, w.aiActors.workLedgerStats.Resumed)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

// No injected income: the village controller delivers both loads before
// funding the selected native quest and buying its Samugir feather.
func TestResidentFreightFundsHeroEntry(t *testing.T) {
	t.Run("held shell", func(t *testing.T) { testFreightHero(t, false, "immediate") })
	t.Run("earn shell", func(t *testing.T) { testFreightHero(t, true, "immediate") })
}
func TestResidentFreightFundsDelayedHeroEntry(t *testing.T) { testFreightHero(t, false, "delayed") }

func TestResidentFreightRoadDelay(t *testing.T)      { testFreightHero(t, false, "road-delay") }
func TestResidentFreightAfterRoadSale(t *testing.T)  { testFreightHero(t, false, "road-sale") }
func TestResidentFreightAfterModelSale(t *testing.T) { testFreightHero(t, false, "after-sale") }

func TestResidentFreightPartialAfterForage(t *testing.T) { testFreightHero(t, false, "partial") }

func TestResidentFreightAutonomousNextMorning(t *testing.T) { testFreightHero(t, false, "autonomous") }

func TestResidentFreightAfterForage(t *testing.T) { testFreightHero(t, false, "forage") }

func TestResidentFreightRequoteAfterReload(t *testing.T) { testFreightHero(t, false, "old-price") }

func TestResidentFreightReselectedAfterExpiry(t *testing.T) { testFreightHero(t, false, "expired") }

func testFreightHero(t *testing.T, earnShell bool, timing string) {
	t.Helper()
	slow := timing == "road-delay"
	road := timing == "road-sale" || slow
	afterSale := timing == "after-sale" || road
	auto := timing == "autonomous" || afterSale
	partial := timing == "partial" || auto
	wantStarted, wantFinal := uint64(1), 3692
	if partial {
		wantStarted, wantFinal = 2, 4084
	}
	w, _, game := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		*now = time.Unix(saEra+3700, 0)
		w.EnableResidentPacing()
		p := &residentHeroIslandEntryScript
		const id = "hero-island-entry"
		plan := activityPlanByID(t, id)
		w.aiActors.scripts[residentFreightScript.ID] = &residentFreightScript
		w.aiActors.scripts[p.ID] = p
		w.aiActors.activityScripts = map[string]*activities.Script{id: p}
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		r.nextGearSupply = now.Add(time.Hour)
		e.inv = &inventory{}
		if !earnShell {
			w.addItem(e.inv, w.newItem(game.Items[2414]))
			e.setEventNow(2)
		}
		e.setEventDone(4) // otherwise the resident prioritizes the adult rite
		e.char.Level, e.char.Gold, e.noenemy = 85, 7000, 1
		if auto {
			w.rnd = rand.New(rand.NewPCG(32, 99))
		}
		if partial {
			e.char.Gold = 3200
			if afterSale {
				e.char.Gold -= 10
			}
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 85, 10000
		pet.HP = w.petMaxHP(pet)
		if earnShell {
			e.char.Hometown = 1
			if e.eventNow(2) || w.hasItem(e, 2414) || !w.startResidentActivityScript(e, &residentHeroShellScript, "hero-shell") {
				t.Error("shell start")
				return
			}
			for i := 0; i < 500 && r.script != nil; i++ {
				*now = now.Add(time.Second)
				e.stepTokens = 2
				w.stepResidentScript(e)
			}
			if r.script != nil || !e.eventNow(2) || w.exBagEntries(e, 2414) != 1 || e.char.Gold != 7000 || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
				t.Errorf("shell floor=%d gold=%d event=%v shells=%d", e.floor, e.char.Gold, e.eventNow(2), w.exBagEntries(e, 2414))
				return
			}
			*now = now.Add(4 * time.Minute)
		}
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "quest", Quest: id, Script: p.ID}
		r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
		w.runResidentScoredAction(e, bid)
		if timing == "expired" || timing == "old-price" {
			r.nextFreight = now.Add(residentBlockFillerWindow)
			w.observeResidentWorkLedger(e)
			b := r.workLedger.block("script:" + p.ID)
			if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "forage" {
				t.Error("expected initial forage")
				return
			}
			b.Failures = 6
			b.RetryAfter = b.At.Add(residentBlockRetry(b.Failures))
			b.Filler.Tries = residentBlockFillerTries
			retry := b.RetryAfter
			current := b.NeedGold
			if timing == "old-price" {
				// Simulate a save made before village preflight reserved working money.
				b.NeedGold -= 500
			}
			saved := b.NeedGold
			*now = b.Filler.Until
			raw, err := json.Marshal(r.workLedger)
			var restored residentWorkLedger
			if err != nil || json.Unmarshal(raw, &restored) != nil {
				t.Error("ledger reload")
				return
			}
			r.workLedger, r.earnGoal, r.intent = &restored, nil, residentIntent{}
			w.observeResidentWorkLedger(e)
			b = restored.block("script:" + p.ID)
			if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "forage" || b.filling(*now) {
				t.Error("an expired filler must not restart from storage alone")
				return
			}
			if b.NeedGold != saved || b.earnQuest != "" || r.earnGoal != nil {
				t.Fatal("reload silently requoted or dispatched")
			}
			r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
			if timing == "old-price" {
				r.earnGoal = &residentEarnGoal{For: b.Title, Target: current, Until: now.Add(time.Hour)}
				check := func() {
					w.rememberFundedStart(e, p, id, b.Title, &scriptShortfall{Kind: shortfallGold, Need: current})
					if b.NeedGold != saved || b.earnQuest != "" || b.Filler.reselected != nil {
						t.Fatal("replaced unrelated or running order")
					}
				}
				frame := b.Filler.Frame
				b.Filler.Frame.Key = "script:other"
				check()
				b.Filler.Frame = frame
				b.Filler.Until = now.Add(time.Second)
				check()
				b.Filler.Until = *now
				b.earnStartUntil = now.Add(time.Minute)
				check()
				b.earnStartUntil = time.Time{}
				r.earnGoal = nil
			}
			w.runResidentScoredAction(e, bid)
			if r.earnGoal == nil || r.earnGoal.Target != current || b.NeedGold != current {
				t.Fatalf("old=%d current=%d block=%d goal=%+v", saved, current, b.NeedGold, r.earnGoal)
			}
			w.observeResidentWorkLedger(e)
			if w.residentFareBlock(e) != b || !w.residentFreightScriptReady(e) || b.Filler == nil || b.Filler.Bid.Goal != "forage" || b.filling(*now) || e.char.Gold != 7000 {
				t.Error("must decline an open desk when the destination will be closed")
				return
			}
			// At 3700 the trip fits only if pickup is instantaneous.
			*now = time.Unix(saEra+saDay+3700, 0)
			r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
			w.runResidentScoredAction(e, bid)
			w.observeResidentWorkLedger(e)
			if !w.residentFreightScriptReady(e) || b.filling(*now) || e.char.Gold != 7000 {
				t.Error("ignored pickup delay")
				return
			}
			*now = time.Unix(saEra+2*saDay+3600, 0)
			w.observeResidentWorkLedger(e)
			if b.filling(*now) {
				t.Error("stale order was reused next morning")
				return
			}
			r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
			w.runResidentScoredAction(e, bid)
			w.observeResidentWorkLedger(e)
			if !b.RetryAfter.Equal(retry) || b.Failures != 6 || b.Filler == nil || b.Filler.Bid.Goal != "freight" {
				t.Errorf("reselection failed: fare=%t ready=%t retry unchanged=%t", w.residentFareBlock(e) == b, w.residentFreightScriptReady(e), b.RetryAfter.Equal(retry))
				return
			}
		}
		if timing == "forage" || partial {
			// This resident has measured a ten-minute road leg.
			r.freightRoadSeconds = 600
			r.nextFreight = now.Add(residentBlockFillerGap)
			w.observeResidentWorkLedger(e)
			b := r.workLedger.block("script:" + p.ID)
			if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "forage" {
				t.Errorf("expected initial forage: %+v", b)
				return
			}
			*now = now.Add(residentBlockFillerGap)
			f := b.Filler
			entry, until, tries := f.Entry, f.Until, f.Tries
			// A single small receipt reopens the hunting window even though
			// neither the target nor the original retry budget has changed.
			if afterSale {
				r.gateFare = w.gateFareSnapshot(e)
				if r.gateFare == nil {
					t.Fatal("missing bound fare")
				}
				b.modelFare = r.gateFare
				w.allowQuestHunt(e)
				if w.forageFreightBid(e, b, *now, false).Goal != "" {
					t.Fatal("interrupted uncredited hunt")
				}
				if road {
					// Enter the market on a normal two-slot bag shortfall.
					for range 5 {
						w.addItem(e.inv, w.newItem(game.Items[1612]))
					}
					for w.freeBagSlots(e) > 1 {
						protected := w.newItem(game.Items[11899])
						protected.QuestReward = true
						if w.addItem(e.inv, protected) < 0 {
							t.Fatal("could not fill bag")
						}
					}
					entryPoint, ok := w.gateArrival(e, r.circuit.enterMarket[r.doorOffset], r.circuit.marketFloor)
					if !ok {
						t.Fatal("missing market")
					}
					w.placeOnFloor(e, entryPoint.floor, entryPoint.x, entryPoint.y, 0)
					for range 90 {
						*now = now.Add(time.Second)
						e.stepTokens = StepBurst
						if !w.stepGateSale(e) {
							t.Fatal("market interrupted")
						}
						if e.floor == fishingVillage {
							break
						}
					}
					t.Log("native meat sale", e.floor, e.char.Gold, w.countItem(e, 1612), w.freeBagSlots(e), now.Sub(f.Frame.At))
					if e.floor != fishingVillage || e.char.Gold != 3200 || w.countItem(e, 1612) != 4 {
						t.Fatal("missing sale")
					}

					if w.forageFreightBid(e, b, *now, false).Goal != "" {
						t.Fatal("unmeasured walk")
					}
					r.freightAccount = residentFreightAccount{Cargo: fishingFreight.cargo, Deposit: 8, Revenue: 80, Started: now.Add(-150 * time.Second).UnixNano()}
					w.settleResidentFreightAccount(e)
					at := r.recentFreightAt
					r.recentFreightAt = at.Add(-saDay * time.Second)
					if w.forageFreightBid(e, b, *now, false).Goal != "" {
						t.Fatal("stale walk")
					}
					r.recentFreightAt = at
					r.recentFreightLeg = 7 * time.Minute
					if w.forageFreightBid(e, b, *now, false).Goal != "" {
						t.Fatal("would arrive after closing")
					}
					r.recentFreightLeg = 150 * time.Second
				} else {
					before := e.char.Gold
					e.char.Gold += 10
					w.noteHuntFunding(e, b, before, false)
					w.allowQuestHunt(e)
				}
				if !b.modelEarned || b.modelFunded || !now.Before(r.gateForageUntil) {
					t.Fatal("missing partial receipt")
				}
				other := *r.gateFare
				r.gateFare = &other
				if w.forageFreightBid(e, b, *now, false).Goal != "" {
					t.Error("used another hunt receipt")
				}
				r.gateFare = b.modelFare
				inv := e.inv
				packed := *inv
				e.inv = &packed
				for w.freeBagSlots(e) > 1 {
					if w.addItem(e.inv, w.newItem(game.Items[1612])) < 0 {
						t.Fatal("cannot fill bag")
					}
				}
				if !w.gateSaleDue(e) || w.forageFreightBid(e, b, *now, false).Goal != "" {
					t.Error("interrupted unloading")
				}
				e.inv = inv
				active := r.gateForageUntil
				r.gateForageUntil = time.Time{}
				outside := w.forageFreightBid(e, b, *now, false)
				r.gateForageUntil = active
				live := w.forageFreightBid(e, b, *now, false)
				t.Log("earnings", e.char.Gold-f.startGold, "gap", b.NeedGold-e.char.Gold, "outside", outside.Goal, "active", live.Goal, "time left", active.Sub(*now))
				if !road && outside.Goal != "freight" || live.Goal != "freight" {
					t.Error("eligible trip lost after a small sale")
					return
				}
			}
			gold, hp := e.char.Gold, e.char.HP
			if partial {
				if w.forageFreightBid(e, b, *now, true).Goal != "" {
					t.Fatal("partial funding after expired order")
				}
				// 830 in three minutes beats 4192 in sixteen minutes,
				// but not a mistaken forecast using the full gap of 4884.
				f.startGold = gold - 830
				if w.forageFreightBid(e, b, *now, false).Goal != "" {
					t.Fatal("replaced faster hunt with partial funding")
				}
				f.startGold = gold
				if afterSale {
					f.startGold -= 10
				}
			}
			e.char.Gold = b.NeedGold - 1
			w.reconsiderForageFunding(e, b, *now)
			if f.Bid.Goal != "forage" {
				t.Error("replaced faster income")
			}
			e.char.Gold, e.char.HP = gold, 1
			w.reconsiderForageFunding(e, b, *now)
			if f.Bid.Goal != "forage" {
				t.Error("dispatched injured resident")
			}
			e.char.HP = hp
			w.observeResidentWorkLedger(e)
			if afterSale && (r.gateFare != nil || !r.gateForageUntil.IsZero() || b.modelFare != nil) {
				t.Error("old hunt retained ownership")
			}
			if b.Filler != f || f.Entry != entry || f.Until != until || f.Tries != tries+1 || f.Bid.Goal != "freight" {
				t.Error("funding retry must switch in place without renewing its budget")
				return
			}
		}
		if timing == "delayed" {
			rescue, rate := w.aiActors.residentRescue, w.Rules.EncounterRate
			w.aiActors.residentRescue, w.Rules.EncounterRate = false, 0
			w.observeResidentWorkLedger(e)
			w.aiActors.residentRescue, w.Rules.EncounterRate = rescue, rate
			*now = now.Add(residentBlockFillerGap - time.Second)
			w.observeResidentWorkLedger(e)
			if block := r.workLedger.block("script:" + p.ID); block == nil || !block.Fill || block.Filler != nil {
				t.Errorf("expected initial search without an order and no early retry: %+v", block)
				return
			}
			*now = now.Add(time.Second)
		}
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		b := l.block("script:" + p.ID)
		if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "freight" {
			t.Error("expected freight to fund the hero quest")
			return
		}
		if partial {
			target := b.NeedGold
			ticks := 1200
			if road {
				ticks = 2400
			}
			if slow {
				ticks = saDay + 600
			}
			for tick := range ticks {
				step := time.Second
				if road && !slow {
					step = baseWalkStep
				}
				*now = now.Add(step)
				e.stepTokens = 2
				w.stepAIActors(*now, true, !road || slow, road && !slow)
				if slow && tick == 1199 && (e.floor != fishingVillage || e.char.Gold != 3328 || !residentHasFreight(e) || r.freightAccount.Deposit != 16) {
					t.Fatal("lost paid return cargo while depot closed")
				}
				if l.Resume != nil || w.aiActors.workLedgerStats.Resumed != 0 {
					t.Fatal("partial funding resumed quest")
				}
				if e.floor == fishingVillage && e.char.Gold > 3200 && r.script == nil && !residentHasFreight(e) && r.freightAccount.ReturnClerk == 0 {
					break
				}
			}
			t.Log("first trip", e.floor, e.char.Gold, target, r.nextFreight.Sub(*now), w.aiActors.workLedgerStats.FreightFunding)
			if road {
				if e.floor != fishingVillage || e.char.Gold != 3488 || w.freeBagSlots(e) != 2 || w.countItem(e, 1612) != 4 || w.countItem(e, 11899) != 38 || !w.hasItem(e, 2414) || r.freightAccount.ReturnClerk != 0 || residentHasFreight(e) || l.block("script:"+p.ID) == nil {
					t.Errorf("lost walk receipt, cargo space or original goal: slots %d meat %d reward %d shell %t blocked %t", w.freeBagSlots(e), w.countItem(e, 1612), w.countItem(e, 11899), w.hasItem(e, 2414), l.block("script:"+p.ID) != nil)
				}
				checkFreightFunding(t, w, 1, 0, 0, 0, 0)
				return
			}
			if e.floor != fishingVillage || e.char.Gold != 7392 || e.char.Gold >= target || !now.Before(r.nextFreight) || w.residentFreightScriptReady(e) {
				t.Fatal("first trip must settle below target and respect cooldown")
			}
			checkFreightFunding(t, w, 1, 0, 0, 0, 0)
			if auto {
				// After the first trip, let the scheduler choose every action.
				from := *now
				var changes []int
				stats := &w.aiActors.workLedgerStats
				for range saDay + 1800 {
					before := e.char.Gold
					*now = now.Add(time.Second)
					e.stepTokens = 2
					w.stepAIActors(*now, true, true, false)
					if delta := e.char.Gold - before; delta != 0 {
						changes = append(changes, delta)
						if delta == -344 && now.Unix() < saEra+saDay {
							t.Fatal("unexpected same-day pickup")
						}
					}
					if (r.freightAccount.ReturnClerk != 0 || residentHasFreight(e)) && l.Resume != nil {
						t.Fatal("premature island handback during freight")
					}
					if e.floor == 500 && r.script == nil {
						break
					}
				}
				if afterSale && (stats.Model.ForageEarned != 1 || stats.Model.ForageFunded != 0 || stats.Model.ForageResumed != 0) {
					t.Error("misattributed freight to hunt")
				}
				t.Log("autonomous", now.Sub(from), changes, e.floor, e.char.Gold, stats.ResumeQuests)
				// Allow intervening care expenses before the next morning.
				want := []int{-2000, -344, 3440, -344, 3440, -7500}
				if len(changes) < len(want) || !slices.Equal(changes[len(changes)-len(want):], want) || e.char.Gold+7500 < target {
					t.Error("missing autonomous second round trip and paid fare")
				}
				if e.floor != 500 || r.script != nil || !w.nativeActivityComplete(e, plan) || residentHasFreight(e) || r.freightAccount.ReturnClerk != 0 || w.exBagEntries(e, 2414) != 1 {
					t.Error("missing island completion")
				}
				if l.Resume != nil || stats.Resumed != 1 || stats.ResumeQuests != (residentResumeQuestStats{Tracked: 1, Completed: 1}) {
					t.Error("expected one verified handback without model credit")
				}
				// The second trip was chosen by ordinary scoring, not a new ledger order.
				checkFreightFunding(t, w, 1, 0, 0, 0, 0)
				return
			}
			// Re-select the quest next morning; never renew the original order.
			*now = time.Unix(saEra+saDay+3600, 0)
			w.observeResidentWorkLedger(e)
			r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
			w.runResidentScoredAction(e, bid)
			w.observeResidentWorkLedger(e)
			b = l.block("script:" + p.ID)
			if b == nil || b.Filler == nil || b.Filler.Bid.Goal != "freight" || e.char.Gold != 7392 {
				t.Fatal("missing fresh order next morning")
			}
		}
		var changes []int
		viaSamugir := false
		for range 1800 {
			old := e.char.Gold
			*now = now.Add(time.Second)
			e.stepTokens = 2
			w.stepAIActors(*now, true, true, false)
			if old != e.char.Gold {
				changes = append(changes, e.char.Gold-old)
			}
			if (r.freightAccount.ReturnClerk != 0 || residentHasFreight(e)) && l.Resume != nil {
				t.Error("resumed during freight")
				return
			}
			if e.floor == 1000 && e.char.Gold == wantFinal {
				viaSamugir = true
			}
			if e.floor == 500 && r.script == nil {
				break
			}
		}
		checkFreightFunding(t, w, wantStarted, 1, 1, 1, 1)
		outcome := r.scriptExperience[p.ID]
		if !viaSamugir || !w.nativeActivityComplete(e, plan) || r.script != nil || !outcome.Useful || outcome.InputValue <= 0 || l.Resume != nil {
			t.Errorf("island via Samugir=%v floor=%d active=%t useful=%t cost=%d resume=%t", viaSamugir, e.floor, r.script != nil, outcome.Useful, outcome.InputValue, l.Resume != nil)
		}
		if !slices.Equal(changes, []int{-2000, -344, 3440, -344, 3440, -7500}) || e.floor != 500 || e.char.Gold != wantFinal || w.exBagEntries(e, 2414) != 1 || w.residentQuestFeatherCount(e, "feather:1000") != 0 || residentHasFreight(e) || w.aiActors.workLedgerStats.Resumed != 1 {
			t.Errorf("floor=%d changes=%v resumed=%d", e.floor, changes, w.aiActors.workLedgerStats.Resumed)
		}
	})
	if t.Failed() {
		return
	}
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}

	if auto {
		return
	}
	raw, err := json.Marshal(w.ResidentStatus(1))
	var status struct {
		Ledger struct {
			Funding map[string]uint64 `json:"freight_funding"`
		} `json:"work_ledger"`
	}
	if err != nil || json.Unmarshal(raw, &status) != nil || len(status.Ledger.Funding) != 5 {
		t.Fatal("missing freight funding status")
	}
	for _, key := range []string{"started", "settled_at_target", "queued", "paid", "resumed_after_payment"} {
		want := uint64(1)
		if key == "started" {
			want = wantStarted
		}
		if status.Ledger.Funding[key] != want {
			t.Errorf("%s count=%d want=%d", key, status.Ledger.Funding[key], want)
		}
	}
}

func TestResidentFreightFundingNotPersisted(t *testing.T) {
	res := residentWorkResume{freightFunded: true, freightPaid: true, Key: "script:travel"}
	raw, err := json.Marshal(res)
	var restored residentWorkResume
	if err != nil || json.Unmarshal(raw, &restored) != nil || restored.Key != res.Key || restored.freightPaid || restored.freightFunded {
		t.Fatal("transient payment evidence crossed a restart")
	}
}

func TestResidentFreightFundingReceipt(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		res := &residentWorkResume{freightFunded: true, Deadline: now.Add(time.Minute), Bid: residentBid{Goal: "script", Script: p.ID}, Key: "script:" + p.ID}
		r.workLedger.Resume = res
		r.intent = residentIntent{Goal: "script", Until: *now, Ranking: &[13]residentBid{res.Bid}}
		w.noteFreightPayment(e, res, 7500)
		checkFreightFunding(t, w, 0, 0, 0, 0, 0)
		r.intent.Until = res.Deadline
		w.noteFreightPayment(e, res, 7500)
		checkFreightFunding(t, w, 0, 0, 0, 0, 0)
		r.intent.Ranking[0].freightProof = res
		stale := *res
		w.noteFreightPayment(e, &stale, 7500)
		w.noteFreightPayment(e, res, 0)
		checkFreightFunding(t, w, 0, 0, 0, 0, 0)
		w.noteFreightPayment(e, res, 7500)
		w.noteFreightPayment(e, res, 7500)
		checkFreightFunding(t, w, 0, 0, 0, 1, 0)
		if w.paidFreightScriptRunning(e, res, *now) {
			t.Error("no running script")
		}
		r.sharedAssist = &residentSharedAssist{id: p.ID, entity: e, task: &playerAssistTask{}}
		if w.paidFreightScriptRunning(e, res, *now) {
			t.Error("detached executor")
		}
		e.assistTask = r.sharedAssist.task
		if !w.paidFreightScriptRunning(e, res, *now) {
			t.Error("missed shared executor")
		}
		r.sharedAssist.closed = true
		if w.paidFreightScriptRunning(e, res, *now) {
			t.Error("closed shared executor")
		}
		r.sharedAssist = nil
		e.assistTask = nil
		r.script = &residentScriptRun{entryID: "other"}
		if w.paidFreightScriptRunning(e, res, *now) {
			t.Error("other program")
		}
		r.script.entryID = p.ID
		if w.paidFreightScriptRunning(e, res, res.Deadline) {
			t.Error("expired resume")
		}
		if !w.paidFreightScriptRunning(e, res, *now) {
			t.Error("missing live receipt")
		}
	})
}

func TestResidentFreightFundingWalkIsNotExecution(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		l := r.workLedger
		w.aiActors.activityScripts = map[string]*activities.Script{"walk": p}
		bid := residentBid{Goal: "quest", Quest: "walk", Script: p.ID}
		res := &residentWorkResume{freightFunded: true, Deadline: now.Add(time.Minute), Bid: bid, Key: "quest:walk"}
		l.Resume = res
		bid.fundedDispatch = res
		bid.freightProof = res
		r.intent = residentIntent{Goal: "quest", Until: res.Deadline, Ranking: &[13]residentBid{bid}}
		if w.freightReceipt(e, p.ID) != nil {
			t.Error("fixed branch inherited dispatch from intent")
		}
		w.noteFreightPayment(e, res, 7500)
		r.activity = activityQuest
		w.observeResidentWorkLedger(e)
		if l.Resume != nil {
			t.Error("walk did not settle quest")
		}
		checkFreightFunding(t, w, 0, 0, 0, 1, 0)
		if w.runResidentScoredAction(e, bid) {
			t.Error("walk revived an invalidated order")
		}
		w.observeResidentWorkLedger(e)
		checkFreightFunding(t, w, 0, 0, 0, 1, 0)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentFreightFundingSharedDispatch(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		profile, e, p := sharedAssistResidentFixture(t, w)
		if err := w.EnableResidentWorkLedger("on"); err != nil {
			t.Error(err)
			return
		}
		r := profile.resident
		w.observeResidentWorkLedger(e)
		bid := residentBid{Goal: "script", Script: p.ID}
		res := &residentWorkResume{freightFunded: true, Deadline: w.now().Add(time.Minute), Bid: bid, Key: "script:" + p.ID}
		r.workLedger.Resume = res
		bid.freightProof = res
		r.intent = residentIntent{Goal: "script", Until: res.Deadline, Ranking: &[13]residentBid{bid}}
		w.noteFreightPayment(e, res, 7500)
		if !w.runResidentScoredAction(e, bid) || r.sharedAssist == nil || e.assistTask != r.sharedAssist.task {
			t.Error("shared dispatch failed")
			return
		}
		w.observeResidentWorkLedger(e)
		w.observeResidentWorkLedger(e)
		checkFreightFunding(t, w, 0, 0, 0, 1, 1)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentFreightFundingImmediateEnd(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		w.observeResidentWorkLedger(e)
		r := e.aiActor.resident
		res := &residentWorkResume{freightFunded: true, freightPaid: true, Deadline: now.Add(time.Minute), Bid: residentBid{Goal: "script", Script: p.ID}, Key: "script:" + p.ID}
		r.workLedger.Resume = res
		w.startResidentScript(e, p)
		w.stepResidentScript(e)
		checkFreightFunding(t, w, 0, 0, 0, 0, 0)
		r.dispatchReceipt = res
		w.startResidentScript(e, p)
		checkFreightFunding(t, w, 0, 0, 0, 0, 1)
		w.stepResidentScript(e)
		r.dispatchReceipt = nil
		checkFreightFunding(t, w, 0, 0, 0, 0, 1)
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentFreightFundingSearchBounds(t *testing.T) {
	now := time.Unix(saEra+3700, 0)
	g := &residentEarnGoal{For: residentLedgerQuestTitle("shinku-cave"), Target: 8100, Until: now.Add(time.Hour)}
	b := residentWorkBlock{Fill: true, Reason: residentBlockGold, earnQuest: "shinku-cave", NeedGold: g.Target, earnStartUntil: g.Until, fundSearches: 1, nextFundSearch: now}
	if !b.searchDue(g, now) || b.searchDue(nil, now) || b.searchDue(g, g.Until) || b.searchDue(g, now.Add(-1)) {
		t.Fatal("invalid savings window")
	}
	other := *g
	other.For = residentLedgerQuestTitle("hero-island-entry")
	if b.searchDue(&other, now) {
		t.Fatal("replaced goal retried")
	}
	b.Filler = &residentWorkFiller{}
	if b.searchDue(g, now) {
		t.Fatal("rebooked an existing order")
	}
	b.Filler = nil
	b.fundSearches = residentBlockFillerTries
	if b.searchDue(g, now) {
		t.Fatal("exceeded search budget")
	}
}
