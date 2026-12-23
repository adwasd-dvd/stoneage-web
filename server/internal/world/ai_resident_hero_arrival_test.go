package world

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestPaidHeroGate(t *testing.T) {
	for _, scenario := range []string{
		"island-funded:gate-normal", "island-funded:gate-early", "island-funded:gate-exact",
		"island-funded:gate-cancel", "island-funded:gate-redirect", "island-funded:gate-reload",
		"island-funded:gate-stale", "island-funded:gate-unpaid", "island-funded:gate-cooldown",
		"island-funded:gate-script", "island-funded:gate-ranking", "island-funded:gate-injured",
		"island-funded:gate-deadline", "island-funded:gate-delay",
		"island-funded:inside", "island-funded:closed", "island-funded:superseded", "island-funded:reload-before",
		"island-funded:cross", "island-funded:exact", "island-funded:late", "island-funded:cancel",
		"island-funded:reward", "island-funded:replace", "island-funded:redirect", "island-funded:reload",
		"island-funded:injured", "island-funded:script", "island-funded:lost", "island-funded:cooldown", "island-funded:low", "island-funded:unpaid",
		"island-open", "island-boundary", "island-wait-boundary", "island-fallback-boundary", "island-wait-full",
		"island-wait-full:recheck-cancel", "island-wait-full:recheck-hurt", "island-wait-full:recheck-expire",
		"island-wait-full:recheck-late", "island-wait-full:recheck-reload", "island-wait-full:recheck-fare",
		"island-wait-full:retry-overdue-held", "island-wait-full:retry-overdue", "island-wait-full:recheck-overdue-free",
		"island-wait-full:retry-race-free", "island-wait-full:retry-race-full",
		"island-wait-full:retry", "island-wait-full:retry-held", "island-wait-full:retry-late",
		"island-wait-full:slot-reload", "island-wait-full:slot-cancel", "island-wait-full:slot-sick",
		"island-wait-full:retry-paired", "island-wait-full:retry-paired-held",
		"island-wait-boundary:redirect", "island-wait-boundary:expired", "island-wait-boundary:stale",
		"island-wait-boundary:cooldown", "island-wait-boundary:pets", "island-wait-boundary:complete",
		"open", "full", "before", "boundary", "late", "cancel", "redirect", "injured",
		"expired", "short", "blocked", "complete", "otherFloor", "noTicketProof",
		"otherIntent", "returning", "missingShell", "cooldown",
		"reload", "reload-open", "reload-twice", "reload-early", "reload-late",
		"reload-cancel", "reload-redirect", "reload-fare-only", "reload-expired",
		"reload-stale", "reload-low", "reload-injured", "reload-no-shell",
		"reload-cancelled-before", "reload-redirect-before", "reload-cooldown-before",
		"reload-at-expiry", "reload-after-expiry", "reload-expire-before-action",
		"reload-after-gate",
		"wait-walk", "wait-held", "wait-boundary", "wait-redirect", "wait-reload-low", "wait-reload-expired", "wait-reload-departure",
		"fallback-full", "fallback-boundary", "fallback-redirect", "fallback-cancel",
		"fallback-noTicketProof", "fallback-reload-early", "fallback-reload-twice",
		"fallback-reload-at-expiry", "fallback-reload-after-gate", "fallback-reload-departure",
		"fallback-depart-expired", "fallback-depart-reward", "fallback-depart-cancel",
		"fallback-depart-missing", "fallback-depart-stale", "fallback-depart-redirect",
	} {
		journey, onward := strings.CutPrefix(scenario, "island-")
		journey, guard, _ := strings.Cut(journey, ":")
		source, wait := strings.CutPrefix(journey, "wait-")
		mode, fallback := strings.CutPrefix(source, "fallback-")
		wallets := []int{0, 110000}
		if strings.HasPrefix(guard, "retry-race-") {
			wallets = []int{15624, 23124, 110000}
		}
		for _, money := range wallets {
			if money == 0 && strings.Contains(guard, "paired") {
				continue
			}
			t.Run(fmt.Sprintf("%s/%d", scenario, money), func(t *testing.T) {
				w, _, g := setup(t)
				w.Do(func() {
					e, now, _ := ledgerResident(t, w, "on")
					*now = time.Unix(saEra+3700, 0)
					w.rnd = rand.New(rand.NewPCG(32, 99))
					w.EnableResidentPacing()
					p := &residentHeroIslandEntryScript
					plan := activityPlanByID(t, "hero-island-entry")
					w.aiActors.scripts[residentFreightScript.ID] = &residentFreightScript
					w.aiActors.scripts[p.ID] = p
					w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
					if onward {
						for id, program := range map[string]*activities.Script{
							heroIslandRescuePlan: &residentHeroIslandRescueScript,
							heroWaterStonePlan:   &residentHeroWaterStoneScript,
						} {
							w.aiActors.scripts[program.ID] = program
							w.aiActors.activityScripts[id] = program
						}
					}
					r := e.aiActor.resident
					r.circuit = w.fishingResidentCircuit()
					r.nextGearSupply = now.Add(time.Hour)
					e.inv = &inventory{}
					w.addItem(e.inv, w.newItem(g.Items[2414]))
					e.setEventNow(2)
					e.setEventDone(4)
					e.char.Hometown = 1
					e.char.Level, e.char.Gold, e.noenemy = 85, 7000, 1
					if onward {
						e.char.Level = 125
					}
					e.char.HP, e.char.MP = w.maxHPMP(e)
					pet := w.petAt(e, e.pets.Battle)
					pet.Level, pet.VariableAI = e.char.Level, 10000
					pet.HP = w.petMaxHP(pet)
					pet.FreeName = "trace-original"
					target := w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) + 7500
					initial := money
					if money == 0 {
						initial = target
					}
					e.char.Gold = initial
					offer := w.residentFeatherOffer(e, e.floor, "feather:1000", maxGold(e.char.Trans))
					if offer.shop == nil {
						t.Error("no shop")
						return
					}
					goal := residentCounter(offer.shop)
					path := w.aiResidentPath(e, goal)
					x, y := e.x, e.y
					for _, dir := range path[:max(0, len(path)-6)] {
						x += MOVE[dir][0]
						y += MOVE[dir][1]
					}
					w.placeOnFloor(e, fishingVillage, x, y, 0)
					w.aiActors.activeScriptTrials = 6
					if mode == "open" {
						w.aiActors.activeScriptTrials = 5
					}
					w.observeResidentWorkLedger(e)
					bid := residentBid{Goal: "quest", Quest: plan.ID, Script: p.ID}
					rank := &[13]residentBid{bid}
					if fallback {
						rank = &[13]residentBid{{Goal: "market"}, bid}
					}
					w.setResidentIntentRanking(e, rank[0].Goal, "hero", rank, nil)

					// Advance the synthetic clock only after the old world has flushed.
					restore := func(at time.Time) bool {
						w.saveAIActor(e)
						w.removeAIActor(e.aiActor)
						if !w.Flush(8 * time.Second) {
							t.Error("flush")
							return false
						}
						*now = at
						if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Error(err)
							return false
						}
						w.EnableAIResidentExpeditions()
						if err := w.EnableResidentWorkLedger("on"); err != nil {
							t.Error(err)
							return false
						}
						w.aiActors.scripts = map[string]*activities.Script{p.ID: p, residentFreightScript.ID: &residentFreightScript}
						w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: p}
						w.aiActors.activeScriptTrials = 6
						profile := w.aiActors.profiles[aiCompanionProfiles]
						profile.resident.circuit = w.fishingResidentCircuit()
						w.startAIResident(profile)
						e = profile.entity
						if e == nil {
							t.Error("reload failed")
							return false
						}
						r = e.aiActor.resident
						return true
					}
					originalPet := func() bool {
						for _, q := range e.pets.Pets {
							if q != nil && q.FreeName == "trace-original" && q.Owner == pet.Owner && q.TempNo == pet.TempNo && q.EnemyID == pet.EnemyID {
								return true
							}
						}
						return false
					}
					if mode == "funded" {
						for _, dir := range w.aiResidentPath(e, goal) {
							x += MOVE[dir][0]
							y += MOVE[dir][1]
						}
						w.placeOnFloor(e, fishingVillage, x, y, 0)
						checkFundedHeroTakeoff(t, w, e, now, guard, originalPet, func(at time.Time) *entity {
							if !restore(at) {
								return nil
							}
							return e
						})
						return
					}
					reload := strings.HasPrefix(mode, "reload")
					reloadAt := 29
					if mode == "reload-early" {
						reloadAt = 15
					}
					if mode == "reload-late" {
						reloadAt = 64
					}
					paid, landed, started, gate := -1, -1, -1, -1
					payments, flights, starts := 0, 0, 0
					limit := 180
					if onward {
						limit = 900
					}
					overdue := strings.Contains(guard, "overdue")
					for sec := 0; sec <= limit; sec++ {
						if sec > 0 {
							*now = now.Add(time.Second)
						}
						// Skip a scheduler turn so the decision arrives 4s after
						// the occupied first step, beyond the 3.2s recheck.
						if overdue && gate >= 0 && sec > gate+2 {
							if sec < gate+6 {
								continue
							}
							if proof := r.intent.heroRescue; proof == nil || !now.After(proof.recheckUntil) {
								t.Error("expected an overdue recheck")
								return
							}
						}
						if sec == 28 && mode == "before" || sec == 30 && mode == "boundary" || sec == 60 && mode == "late" {
							w.aiActors.activeScriptTrials = 5
						}
						if sec == 13 && mode == "noTicketProof" {
							r.intent.heroFeather = nil
						}
						if sec == 13 && (mode == "reload-departure" || strings.HasPrefix(mode, "depart-")) {
							if paid != 12 || r.intent.heroFeather == nil || r.intent.heroFallback == nil {
								t.Error("missing paid fallback ticket")
								return
							}
							until, at := r.nativeRouteFees[heroEntryFareKey], *now
							if mode == "depart-expired" {
								at = r.intent.Until
							}
							if mode == "depart-cancel" {
								r.intent = residentIntent{}
							}
							if !restore(at) {
								return
							}
							d := r.intent.heroDeparture
							slot, ticket := w.residentScriptNamedItem(e, "feather:1000")
							want := mode != "depart-expired" && mode != "depart-cancel"
							if (d != nil) != want || r.intent != (residentIntent{heroDeparture: d}) || ticket == nil || e.floor != fishingVillage ||
								!r.nativeRouteFees[heroEntryFareKey].Equal(until) || e.char.Gold != initial-7500 {
								t.Errorf("invalid departure checkpoint=%t ranking=%t", d != nil, r.intent.Ranking != nil)
								return
							}
							if mode != "reload-departure" {
								switch mode {
								case "depart-stale":
									r.nativeRouteFees[heroEntryFareKey] = until.Add(time.Second)
								case "depart-reward":
									ticket.QuestReward = true
								case "depart-missing":
									e.inv[slot] = nil
								case "depart-redirect":
									w.setResidentIntentRanking(e, "explore", "changed", &[13]residentBid{{Goal: "explore"}}, nil)
								}
								*now = now.Add(4 * time.Second)
								e.stepTokens = 2
								w.stepAIActors(*now, true, false, false)
								if e.floor == 1000 || e.floor == plan.CompletionFloor || r.intent.heroGate || r.intent.heroDeparture != nil || e.char.Gold != initial-7500 ||
									mode != "depart-missing" && e.inv[slot] != ticket || !originalPet() || !w.hasItem(e, 2414) {
									t.Errorf("unexpected flight or asset change floor=%d cash=%d", e.floor, e.char.Gold)
								}
								return
							}
						}
						if reload && (sec == reloadAt || mode == "reload-twice" && sec == 52) {
							if !r.intent.heroGate {
								t.Error("missing original approach")
								return
							}
							until := r.nativeRouteFees[heroEntryFareKey]
							want := true
							switch mode {
							case "reload-fare-only":
								r.intent.heroGate = false
								r.intent.Until = *now
								want = false
							case "reload-cancelled-before":
								r.intent = residentIntent{}
								want = false
							case "reload-redirect-before":
								r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
								want = false
							case "reload-cooldown-before":
								r.nextPetQuest = now.Add(time.Minute)
								want = false
							}
							snap := w.aiActorSnapshot(e, e.char)
							if (snap.HeroGateUntil != nil) != want || want && snap.Intent != nil {
								t.Error("checkpoint or original bid saved incorrectly")
								return
							}
							at := *now
							switch mode {
							case "reload-at-expiry":
								at = until
							case "reload-after-expiry":
								at = until.Add(time.Second)
							case "reload-expire-before-action":
								at = until.Add(-4 * time.Second)
							}
							if !restore(at) {
								return
							}
							active := at.Before(until)
							want = want && active
							if r.intent.heroGate != want || (r.intent.heroReload != nil) != want || (want || !active) && (r.intent.Goal != "" || r.intent.Ranking != nil || !r.intent.Until.IsZero()) || !until.Equal(r.nativeRouteFees[heroEntryFareKey]) || r.intent.heroFeather != nil || w.holdHeroEntryFare(e, plan, "feather:1000") != active || e.char.Gold != initial-7500 || e.floor != 1000 {
								t.Error("unexpected persisted state")
								return
							}
						}
						if reload && sec == reloadAt+4 {
							switch mode {
							case "reload", "reload-early", "reload-late", "reload-twice", "reload-after-gate", "reload-departure":
							case "reload-open":
								w.aiActors.activeScriptTrials = 5
							default:
								switch mode {
								case "reload-at-expiry", "reload-after-expiry", "reload-expire-before-action":
									if w.holdHeroEntryFare(e, plan, "feather:1000") || !w.hasItem(e, 2414) || !originalPet() {
										t.Error("expiry or inventory changed")
									}
								case "reload-expired":
									r.nativeRouteFees[heroEntryFareKey] = *now
								case "reload-stale":
									r.nativeRouteFees[heroEntryFareKey] = now.Add(time.Hour)
								case "reload-cancel":
									r.intent = residentIntent{}
								case "reload-redirect":
									r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
								case "reload-low":
									e.char.Gold = target - 7501
								case "reload-injured":
									e.char.HP = 1
								case "reload-no-shell":
									e.inv = &inventory{}
								}
								before := e.char.Gold
								e.stepTokens = 2
								w.stepAIActors(*now, true, false, false)
								if payments != 1 || flights != 1 || e.char.Gold != before || e.floor == plan.CompletionFloor || r.intent.heroGate || r.script != nil && r.script.activityID == plan.ID || w.aiActorSnapshot(e, e.char).HeroGateUntil != nil || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
									t.Errorf("unsafe retry gate=%t script=%t delta=%d", r.intent.heroGate, r.script != nil, e.char.Gold-before)
								}
								t.Logf("REJECT %s cashChange=%d", mode, e.char.Gold-before)
								return
							}
						}
						if sec == 30 && !reload {
							if paid != 12 || landed != 14 || e.floor != 1000 {
								t.Errorf("unexpected outbound pay=%d landing=%d floor=%d", paid, landed, e.floor)
								return
							}
							if mode != "open" && mode != "before" && mode != "noTicketProof" && !r.intent.heroGate {
								t.Errorf("lost gate before expiry: script=%v active=%d pet=%d", r.script != nil, w.aiActors.activeScriptTrials, w.residentQuestTravelPet(e))
								return
							}
							if mode == "noTicketProof" && r.intent.heroGate {
								t.Error("fare alone opened gate")
								return
							}
							switch mode {
							case "open", "before", "full", "boundary", "late":
							default:
								w.aiActors.activeScriptTrials = 5
								switch mode {
								case "cancel":
									r.intent = residentIntent{}
								case "redirect":
									r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
								case "injured":
									e.char.HP = 1
								case "expired":
									r.nativeRouteFees[heroEntryFareKey] = *now
								case "short":
									e.char.Gold = target - 7501
								case "blocked":
									for i, delta := range MOVE {
										id := -700 - i
										if w.floors[e.floor][id] != nil {
											t.Error("occupied test ID")
											return
										}
										w.floors[e.floor][id] = &entity{id: id, kind: "npc", floor: e.floor, x: e.x + delta[0], y: e.y + delta[1]}
									}
								case "complete":
									w.placeOnFloor(e, plan.CompletionFloor, 10, 10, 0)
								case "otherFloor":
									w.placeOnFloor(e, fishingVillage, 91, 90, 0)
								case "otherIntent":
									r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
								case "returning":
									r.returning = true
								case "missingShell":
									e.inv = &inventory{}
								case "cooldown":
									r.nextPetQuest = now.Add(time.Minute)
								}
								oldCash, x, y, oldFloor := e.char.Gold, e.x, e.y, e.floor
								e.stepTokens = 2
								w.stepAIActors(*now, true, false, false)
								if mode == "injured" && !r.returning {
									t.Error("treatment did not preempt")
								}
								if mode == "otherIntent" {
									// The new selection can use the free gate on its own merits.
									if r.intent.heroGate || r.script == nil || r.script.activityID != plan.ID || e.char.Gold != oldCash {
										t.Error("fresh explicit selection rejected")
									}
									return
								}
								if r.intent.heroGate || r.script != nil && r.script.activityID == plan.ID || e.char.Gold != oldCash || e.floor == plan.CompletionFloor && oldFloor != plan.CompletionFloor {
									t.Errorf("invalid continuation: gate=%t script=%t delta=%d move=%t floor=%d", r.intent.heroGate, r.script != nil, e.char.Gold-oldCash, x != e.x || y != e.y, e.floor)
								}
								t.Logf("NEG mode=%s return=%t hp=%d script=%t floor=%d", mode, r.returning, e.char.HP, r.script != nil, e.floor)
								return
							}
						}
						oldX, oldY := e.x, e.y
						old, before, was := e.floor, e.char.Gold, r.script
						e.stepTokens = 2
						if wait && (sec == 12 || mode == "walk" && sec == 0) {
							// At the counter the wait dispatcher still sees the old
							// training selection. Only the action can prove payment.
							r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
							if mode == "held" {
								w.addItem(e.inv, w.newItem(offer.good.def))
								r.rememberHeroFare(now.Add(20 * time.Minute))
							}
							e.aiActor.nextStep = now.Add(residentStepGap)
							e.aiActor.pacedStep = e.aiActor.nextStep
							if !w.dispatchResidentWaitActivity(e, bid, *now) {
								t.Error("wait activity rejected")
								return
							}
							fare := r.nativeRouteFees[heroEntryFareKey]
							if mode == "walk" || mode == "held" {
								if e.char.Gold != initial || r.intent.heroFeather != nil || r.intent.heroFallback != nil || r.intent.heroGate ||
									w.heroDepartureCheckpoint(e, r.intent, fare) != nil || !originalPet() || !w.hasItem(e, 2414) {
									t.Error("unpaid wait dispatch minted a receipt or changed assets")
								}
								return
							}
							if before-e.char.Gold != 7500 || !fare.Equal(now.Add(20*time.Minute)) ||
								!r.intent.Until.Equal(now.Add(residentWaitAlternativeWindow)) ||
								r.intent.heroFallback == nil || w.heroDepartureCheckpoint(e, r.intent, fare) == nil {
								t.Error("paid wait dispatch lost the ticket or changed a deadline")
								return
							}
							w.observeResidentWorkLedger(e)
						} else {
							w.stepAIActors(*now, true, false, false)
						}
						if before != e.char.Gold {
							if before-e.char.Gold != 7500 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
								t.Error("unexpected spend")
								return
							}
							paid = sec
							payments++
						}
						if old == fishingVillage && e.floor == 1000 {
							landed = sec
							flights++
						}
						if was == nil && r.script != nil && r.script.activityID == plan.ID {
							started = sec
							starts++
						}
						if onward && (gate >= 0 || e.floor == plan.CompletionFloor) {
							if gate < 0 {
								gate = sec
								receipt := r.intent.heroRescue
								if receipt == nil || !receipt.landed || !receipt.fare.Equal(r.nativeRouteFees[heroEntryFareKey]) || e.eventNow(63) {
									t.Error("missing proof of paid gate or rescue already active")
									return
								}
								switch guard {
								case "slot-sick":
									hp, _ := w.maxHPMP(e)
									e.char.HP = max(1, hp/5)
								case "redirect", "slot-cancel":
									w.setResidentIntentRanking(e, "train", "redirect", &[13]residentBid{{Goal: "train"}}, nil)
								case "expired":
									r.nativeRouteFees[heroEntryFareKey] = *now
								case "stale":
									r.nativeRouteFees[heroEntryFareKey] = now.Add(time.Hour)
								case "cooldown":
									r.scriptExperience = map[string]residentScriptExperience{residentHeroIslandRescueScript.ID: {Deaths: 1, Until: now.Add(time.Minute)}}
								case "complete":
									e.setEventDone(63)
								case "pets":
									for i, q := range e.pets.Pets {
										if q == nil {
											q = w.petFromEnemy(g.Battle.Enemies[95])
											q.Owner, q.Level, q.HP = e.char.ID, 1, 20
											e.pets.Pets[i] = q
										}
									}
								}
								t.Logf("GATE t=%d script=%t goal=%s quest=%s until=%s cash=%d reserve=%d", sec, r.script != nil, r.intent.Goal, residentSelectedBid(r.intent).Quest, r.intent.Until.Sub(*now), e.char.Gold, w.residentProtectedGold(e))
								continue
							}
							activity := ""
							if r.script != nil {
								activity = r.script.activityID
							}
							moved := oldX != e.x || oldY != e.y || old != e.floor
							if sec-gate == 2 {
								t.Logf("FIRST moved=%t done=%t script=%s floor=%d goal=%s", moved, was != nil && was != r.script, activity, e.floor, r.intent.Goal)
							}
							if payments != 1 || flights != 1 || e.char.Gold != initial-7500 || !originalPet() || !w.hasItem(e, 2414) || e.char.Gold < w.residentProtectedGold(e) || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
								t.Error("onward trip changed assets")
								return
							}
							if mode == "full" && sec-gate == 2 && guard != "slot-sick" && guard != "slot-cancel" {
								proof := r.intent.heroRescue
								if moved || activity != "" || proof == nil || !proof.landed || !now.Before(proof.recheckUntil) || w.heroEntrySlotBlocked(e) || !proof.fare.Equal(r.nativeRouteFees[heroEntryFareKey]) || w.aiActors.activeScriptTrials != 6 {
									t.Error("expected one non-spending slot recheck at the paid landing")
									return
								}
								if strings.HasPrefix(guard, "recheck-") {
									if guard == "recheck-reload" {
										if !restore(now.Add(time.Second)) || r.intent.heroRescue != nil || r.intent.heroDeparture != nil || r.intent.heroReload != nil || !r.nativeRouteFees[heroEntryFareKey].Equal(proof.fare) || e.char.Gold != initial-7500 || !originalPet() || !w.hasItem(e, 2414) {
											t.Error("reloaded a retry or changed assets")
										}
										return
									}
									w.aiActors.activeScriptTrials--
									switch guard {
									case "recheck-cancel":
										w.setResidentIntentRanking(e, "train", "redirect", &[13]residentBid{{Goal: "train"}}, nil)
									case "recheck-expire":
										r.intent.Until = now.Add(2 * time.Second)
									case "recheck-fare":
										r.nativeRouteFees[heroEntryFareKey] = now.Add(2 * time.Second)
									case "recheck-late":
										// Suppress the earlier decision, then run exactly at expiry.
										e.aiActor.nextStep = proof.recheckUntil
										*now = proof.recheckUntil.Add(-2 * time.Second)
									case "recheck-hurt":
										e.char.HP = 1
									}
								}
								continue
							}
							if mode == "full" && sec-gate == 3 {
								continue
							}
							if sec-gate >= 4 && strings.HasPrefix(guard, "recheck-") {
								if r.intent.heroRescue != nil || activity == heroIslandRescuePlan || e.eventNow(63) || !r.nativeRouteFees[heroSlotRecallKey].IsZero() || r.intent.heroFeather != nil {
									t.Errorf("invalid recheck resumed or recorded a slot failure: %s", guard)
								}
								if guard == "recheck-hurt" {
									cost, ok := w.residentHPTreatmentCost(e)
									for elapsed := 0; elapsed < 300 && e.char.HP == 1; elapsed++ {
										*now = now.Add(time.Second)
										e.stepTokens = 2
										w.stepAIActors(*now, true, false, false)
										if e.eventNow(63) || r.intent.heroRescue != nil || r.script != nil && r.script.activityID == heroIslandRescuePlan || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
											t.Error("rescue displaced emergency care")
											return
										}
									}
									debit := initial - 7500 - e.char.Gold
									hp, _ := w.maxHPMP(e)
									if !ok || decisionHP(e.char.HP, hp) != 100 || debit != cost || e.floor != r.circuit.clinicFloor || !originalPet() || !w.hasItem(e, 2414) {
										t.Errorf("care hp=%d fee=%d expected=%d", e.char.HP, debit, cost)
									}
									t.Logf("clinic fee=%d balance=%d", debit, e.char.Gold)
								}
								t.Logf("interrupt %s returning=%t floor=%d hp=%d", guard, r.returning, e.floor, e.char.HP)
								return
							}
							if (guard != "" || mode == "full") && sec-gate >= 2 {
								if activity != "" || mode == "full" && w.aiActors.activeScriptTrials != 6 || e.eventNow(63) || r.intent.heroRescue != nil || guard == "pets" && e.pets.freeCount() != 0 {
									t.Error("bypassed rescue guard")
									return
								}
								if guard == "slot-reload" {
									fare, miss := r.nativeRouteFees[heroEntryFareKey], r.nativeRouteFees[heroSlotRecallKey]
									if !now.Before(fare) || !miss.After(fare) || !restore(now.Add(time.Second)) {
										t.Error("missing full-roster return")
										return
									}
									if !r.nativeRouteFees[heroEntryFareKey].Equal(fare) || !r.nativeRouteFees[heroSlotRecallKey].Equal(miss) ||
										!w.heroEntrySlotBlocked(e) || r.heroSlotMiss || r.intent.heroRescue != nil || r.intent.heroFeather != nil || r.intent.heroDeparture != nil || r.intent.heroReload != nil ||
										!originalPet() || !w.hasItem(e, 2414) || e.char.Gold != initial-7500 {
										t.Error("reload changed the return evidence, authority or assets")
										return
									}
									blocked := func() bool { return w.holdHeroEntryFare(e, plan, "feather:1000") }
									w.aiActors.activeScriptTrials = 5
									*now = fare.Add(-time.Second)
									if !blocked() {
										t.Error("slot overrode payment cooldown")
									}
									*now = fare
									if blocked() {
										t.Error("vacancy at expiry was ignored")
									}
									w.aiActors.activeScriptTrials = 6
									if !w.heroEntrySlotBlocked(e) || blocked() {
										t.Error("roster check should affect checkout, not the original quote")
									}
									*now = miss
									if w.heroEntrySlotBlocked(e) {
										t.Error("expired slot evidence blocked entry")
									}
								} else if strings.HasPrefix(guard, "slot-") {
									if !r.nativeRouteFees[heroSlotRecallKey].IsZero() {
										t.Error("unrelated interruption created a roster hold")
									}
								} else if strings.HasPrefix(guard, "retry") {
									checkHeroWaitRetry(t, w, e, now, sec, bid, guard, initial, originalPet)
								}
								return
							}
							if sec-gate == 2 && (!moved || activity != heroIslandRescuePlan || r.intent.heroRescue != nil || w.aiActors.activeScriptTrials != 6) {
								t.Error("first step did not start a single rescue walk")
								return
							}
							if e.floor != plan.CompletionFloor && e.floor != 5500 {
								t.Errorf("left island instead of walking to the next quest elapsed=%d", sec-gate)
								return
							}
							if e.eventNow(63) {
								t.Logf("ACCEPT t=%d cash=%d", sec, e.char.Gold)
								return
							}
							continue
						}
						if landed >= 0 && e.floor != 1000 && e.floor != plan.CompletionFloor {
							t.Errorf("left paid trip at %d for floor %d", sec, e.floor)
							return
						}
						if e.floor == plan.CompletionFloor {
							if gate < 0 {
								gate = sec
							}
							if r.script == nil {
								break
							}
						}
					}
					if onward {
						t.Error("no rescue acceptance after paid entry")
						return
					}
					if mode == "reload-after-gate" {
						if payments != 1 || flights != 1 || starts != 0 || gate < 0 || !w.nativeActivityComplete(e, plan) || w.aiActorSnapshot(e, e.char).HeroGateUntil != nil {
							t.Error("missing completed gate")
							return
						}
						until := r.nativeRouteFees[heroEntryFareKey]
						if !restore(now.Add(time.Second)) {
							return
						}
						if r.intent.heroGate || r.intent.heroReload != nil || r.intent.heroFeather != nil || r.intent.Ranking != nil ||
							!w.nativeActivityComplete(e, plan) || !until.Equal(r.nativeRouteFees[heroEntryFareKey]) || !w.holdHeroEntryFare(e, plan, "feather:1000") {
							t.Error("gate or payment replay after completion")
							return
						}
						*now = now.Add(4 * time.Second)
						e.stepTokens = 2
						w.stepAIActors(*now, true, false, false)
						if r.intent.heroGate || r.script != nil && r.script.activityID == plan.ID || w.aiActorSnapshot(e, e.char).HeroGateUntil != nil ||
							!until.Equal(r.nativeRouteFees[heroEntryFareKey]) || e.char.Gold != initial-7500 || w.residentQuestFeatherCount(e, "feather:1000") != 0 || !originalPet() || !w.hasItem(e, 2414) {
							t.Error("finished trip restarted or assets changed")
						}
						t.Logf("POST gate=%d net=%d", gate, e.char.Gold-initial)
						return
					}
					kept := originalPet()
					t.Logf("POS mode=%s initial=%d pay=%d land=%d start=%d gate=%d bal=%d entries=%d pet=%t", mode, initial, paid, landed, started, gate, e.char.Gold, starts, kept)
					if !kept || !w.hasItem(e, 2414) || payments != 1 || flights != 1 || gate < 0 || !w.nativeActivityComplete(e, plan) || r.intent.heroGate || r.script != nil || e.char.Gold != initial-7500 || w.residentQuestFeatherCount(e, "feather:1000") != 0 {
						t.Error("gate completion or asset mismatch")
					}
					if reload && (w.aiActorSnapshot(e, e.char).HeroGateUntil != nil || !w.holdHeroEntryFare(e, plan, "feather:1000")) {
						t.Error("completion must retire only the walk")
					}
					walkOnly := mode == "full" || reload || fallback || wait
					if walkOnly && starts != 0 || !walkOnly && (starts != 1 || mode == "boundary" && started != 30 || mode == "late" && started != 60) {
						t.Error("script handoff mismatch")
					}
				})
				if w.Panics() != 0 {
					t.Error("world panic")
				}
			})
		}
	}
}

// Continue from a paid gate followed by a full-roster recall. Do not reset
// the wallet, selection, location or fare deadline between the two trips.
func checkHeroWaitRetry(t *testing.T, w *World, e *entity, now *time.Time, sec int, bid residentBid, mode string, initial int, originalPet func() bool) {
	t.Helper()
	r := e.aiActor.resident
	held := strings.HasSuffix(mode, "held")
	wantRecall := 128
	if strings.HasPrefix(mode, "retry-overdue") {
		wantRecall += 2
	}
	if sec != wantRecall || e.floor != w.elderPos(e).Floor {
		t.Error("expected the first full-roster recall")
		return
	}
	if r.heroSlotMiss || !w.heroEntrySlotBlocked(e) {
		t.Error("paid recall did not retain only the full-roster evidence")
		return
	}
	late := mode == "retry-late"
	if !held && !late {
		w.aiActors.activeScriptTrials--
	}
	deadline := r.nativeRouteFees[heroEntryFareKey]
	low := initial-7500 < 7500
	reserve := w.residentProtectedGold(e)
	purchases, transfers, gates, starts := 0, 0, 0, 0
	// The extra decision delays the return and the walk back to the counter.
	// Keep the paired dispatch on the same step as autonomous checkout.
	counterStep := sec + 1434
	race := strings.HasPrefix(mode, "retry-race-")
	checkout, arrival := -1, -1
	end := 2200
	if race {
		end = 3200
	}
	for sec++; sec <= end; sec++ {
		if race && checkout >= 0 && sec == checkout+1 {
			if r.script != nil || w.aiActors.activeScriptTrials != 5 || w.residentQuestFeatherCount(e, "feather:1000") != 1 {
				t.Error("last seat not available after checkout")
				return
			}
			w.aiActors.activeScriptTrials++
		}
		if race && arrival >= 0 && sec == arrival+3 && mode == "retry-race-free" {
			w.aiActors.activeScriptTrials--
		}
		if late && sec == counterStep+115 {
			w.aiActors.activeScriptTrials--
		}
		*now = now.Add(time.Second)
		old, run, cash, floor := r.intent, r.script, e.char.Gold, e.floor
		n := w.residentQuestFeatherCount(e, "feather:1000")
		e.stepTokens = 2
		if sec == counterStep && strings.Contains(mode, "paired") {
			offer := w.residentFeatherOffer(e, e.floor, "feather:1000", maxGold(e.char.Trans))
			if offer.shop == nil || !residentCounter(offer.shop).reached(e.x, e.y) || purchases != 0 {
				t.Error("expected a pending checkout at the counter")
				return
			}
			// Only change which dispatcher handles the second checkout.
			e.aiActor.nextStep = now.Add(residentStepGap)
			e.aiActor.pacedStep = e.aiActor.nextStep
			if acted := w.dispatchResidentWaitActivity(e, bid, *now); !acted || held && (cash != e.char.Gold || old.Ranking != r.intent.Ranking || !old.Until.Equal(r.intent.Until) || r.intent.heroFeather != nil || r.intent.heroFallback != nil) {
				t.Errorf("paired dispatch accepted=%t held=%t", acted, held)
				return
			}
			w.observeResidentWorkLedger(e)
		} else {
			w.stepAIActors(*now, true, false, false)
		}
		if !originalPet() || !w.hasItem(e, 2414) || e.char.Gold < reserve || w.aiActors.activeScriptTrials > 6 {
			t.Error("protected asset or slot limit violated")
			return
		}
		fare := r.nativeRouteFees[heroEntryFareKey]
		if w.residentQuestFeatherCount(e, "feather:1000") > n {
			purchases++
			checkout = sec
			if late && sec < counterStep+115 || now.Before(deadline) || cash-e.char.Gold != 7500 || !fare.Equal(now.Add(20*time.Minute)) {
				t.Error("premature or mispriced purchase")
				return
			}
			deadline = fare
		}
		if proof := old.heroRescue; proof != nil && !proof.landed && e.floor == 1000 && old.Ranking != r.intent.Ranking {
			if run != nil && (run != r.script || r.intent.Until.After(old.Until) || w.aiActors.activeScriptTrials != 6) {
				t.Error("same-route recheck changed script ownership, capacity or extended the intent")
			}
			transfers++
			t.Logf("reselection t=%d remaining=%s same=%t receipt=%t", sec, old.Until.Sub(*now), residentSelectedBid(old).Quest == bid.Quest, r.intent.heroRescue == proof)
			i := r.intent
			if i.heroRescue != proof || !proof.fare.Equal(deadline) || !fare.Equal(deadline) || i.heroFeather != nil || i.heroFallback != nil || i.heroDeparture != nil || i.heroReload != nil || i.heroGate || w.heroDepartureCheckpoint(e, i, fare) != nil {
				t.Error("reselection must carry only the consumed ticket proof")
			}
		}
		if floor == 1000 && e.floor == 500 {
			gates++
			arrival = sec
		}
		if r.script != nil && r.script != run && r.script.activityID == heroIslandRescuePlan {
			starts++
		}
		if race && arrival >= 0 && sec == arrival+2 && (r.intent.heroRescue == nil || r.intent.heroRescue.recheckUntil.IsZero() || e.floor != 500 || w.aiActors.activeScriptTrials != 6) {
			t.Error("missed the occupied first turn")
			return
		}
		if race && arrival >= 0 && sec == arrival+4 {
			t.Logf("race checkout=%d landed=%d finalCheck=%d start=%d cash=%d", checkout, arrival, sec, starts, e.char.Gold)
			if r.intent.heroRescue != nil || mode == "retry-race-free" && (starts != 1 || e.floor != 500) || mode == "retry-race-full" && (e.floor != w.elderPos(e).Floor || !w.heroEntrySlotBlocked(e)) {
				t.Error("second check neither resumed nor released the trip")
				return
			}
		}
		if e.eventNow(63) || (!race && floor == 500 && e.floor == w.elderPos(e).Floor) || low && sec >= 1812 {
			break
		}
	}
	t.Logf("retry t=%d cash=%d reserve=%d purchases=%d transfers=%d gates=%d starts=%d accepted=%t", sec, e.char.Gold, reserve, purchases, transfers, gates, starts, e.eventNow(63))
	if held && now.Before(deadline) {
		t.Error("observation stopped before the fare cooldown expired")
	}
	if held && !low && e.char.Gold != initial-7500 {
		t.Error("full-roster retry spent money on an alternate route")
	}
	if held && (starts != 0 || e.eventNow(63) || !w.heroEntrySlotBlocked(e)) {
		t.Error("full roster bypassed")
	}
	if low || held {
		if purchases != 0 || gates != 0 || starts != 0 || !deadline.Equal(r.nativeRouteFees[heroEntryFareKey]) {
			t.Error("blocked wallet or roster retried paid entry")
		}
		return
	}
	if purchases != 1 || !late && transfers != 1 || gates != 1 || e.char.Gold != initial-15000 || w.residentQuestFeatherCount(e, "feather:1000") != 0 || r.intent.heroRescue != nil {
		t.Error("expected exactly one new paid trip and a spent receipt")
	}
	if mode == "retry-race-full" {
		if starts != 0 || e.eventNow(63) || !w.heroEntrySlotBlocked(e) || now.Before(deadline) {
			t.Error("continued while full or ended before fare expiry")
		}
		return
	}
	if starts != 1 || !e.eventNow(63) {
		t.Error("free rescue did not reach acceptance exactly once")
	}
}

func TestHeroWaitReceipt(t *testing.T) {
	now := time.Unix(saEra+3700, 0)
	fare := now.Add(15 * time.Minute)
	entry := residentBid{Goal: "quest", Quest: "hero-island-entry", Script: residentHeroIslandEntryScript.ID}
	for _, mode := range []string{"primary", "fallback", "cancel", "oldQuest", "oldScript", "changedGoal", "changedQuest", "changedScript", "expiredIntent", "expiredFare", "stale", "landed", "offRoute", "cooldownOnly", "reload", "departure", "unspent", "staleRanking"} {
		t.Run(mode, func(t *testing.T) {
			proof := &residentHeroRescue{fare: fare}
			bid, floor, deadline := entry, 1000, fare
			i := residentIntent{Goal: entry.Goal, Ranking: &[13]residentBid{entry}, Until: now.Add(20 * time.Minute), heroRescue: proof}
			switch mode {
			case "fallback", "staleRanking":
				i.heroFallback = &residentHeroFallback{goal: i.Goal, ranking: i.Ranking, until: fare}
				if mode == "staleRanking" {
					i.Ranking = &[13]residentBid{entry}
				}
			case "cancel":
				i.Ranking = nil
			case "oldQuest":
				i.Ranking[0].Quest = heroIslandRescuePlan
			case "oldScript":
				i.Ranking[0].Script = ""
			case "changedGoal":
				bid.Goal = "train"
			case "changedQuest":
				bid.Quest = heroIslandRescuePlan
			case "changedScript":
				bid.Script = ""
			case "expiredIntent":
				i.Until = now
			case "expiredFare":
				proof.fare, deadline = now, now
			case "stale":
				deadline = fare.Add(time.Second)
			case "landed":
				proof.landed = true
			case "offRoute":
				floor = 500
			case "cooldownOnly":
				i.heroRescue = nil
			case "reload":
				i.heroReload = &fare
			case "departure":
				i.heroDeparture = &residentHeroDeparture{}
			case "unspent":
				i.heroFeather = &Item{}
			}
			var want *residentHeroRescue
			if mode == "primary" || mode == "fallback" {
				want = proof
			}
			if got := i.heroRescueForWait(bid, floor, now, deadline); got != want {
				t.Errorf("carried=%t want=%t", got != nil, want != nil)
			}
		})
	}
}

// Control the time between a real checkout and the next decision. The
// resident must use the same ticket and reach rescue acceptance unaided.
func checkFundedHeroTakeoff(t *testing.T, w *World, e *entity, now *time.Time, guard string, originalPet func() bool, restore func(time.Time) *entity) {
	t.Helper()
	plan := activityPlanByID(t, "hero-island-entry")
	r, initial := e.aiActor.resident, e.char.Gold
	bid := residentSelectedBid(r.intent)
	w.aiActors.activeScriptTrials = 5
	until := now.Add(time.Second)
	res := &residentWorkResume{Bid: bid, Key: residentBidWorkKey(bid), Deadline: until, Title: plan.Title, Since: *now}
	r.workLedger.Resume = res
	w.applyResidentWorkResume(e, r.workLedger, *now)
	if !w.stepResidentQuestTravel(e, plan) || e.char.Gold != initial-7500 || !res.ticketPaid {
		t.Error("missing real counter payment")
		return
	}
	fare := r.nativeRouteFees[heroEntryFareKey]
	slot, ticket := w.residentScriptNamedItem(e, "feather:1000")
	if ticket == nil || ticket != r.intent.heroFeather {
		t.Error("missing original ticket")
		return
	}
	at := until.Add(time.Second)
	switch guard {
	case "inside":
		at = until.Add(residentStepGap - time.Nanosecond)
	case "superseded":
		replacement := *res
		r.workLedger.Resume = &replacement
	case "closed":
		r.workLedger.Entries = append(r.workLedger.Entries, residentWorkEntry{ID: 1001, Key: res.Key, Status: residentWorkDone})
		res.Entry = 1001
	case "injured":
		e.char.HP = 1
	case "script":
		p := w.aiActors.scripts[bid.Script]
		changed := *p
		w.aiActors.scripts[p.ID] = &changed
		w.aiActors.activityScripts[plan.ID] = &changed
	case "exact":
		at = until
	case "late":
		at = until.Add(residentStepGap)
	case "cancel":
		r.workLedger.Resume = nil
	case "reward":
		ticket.QuestReward = true
	case "replace":
		e.inv[slot] = w.newItem(w.itemDef(ticket))
	case "redirect":
		r.intent = residentIntent{Goal: "train", Until: now.Add(time.Minute)}
	case "lost":
		e.inv[slot] = nil
	case "unpaid":
		res.ticketPaid = false
	case "cooldown":
		fare = fare.Add(time.Second)
		r.nativeRouteFees[heroEntryFareKey] = fare
	case "low":
		e.char.Gold = w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) - 1
	case "reload", "reload-before":
		if guard == "reload-before" {
			at = *now
		}
		e = restore(at)
		if e == nil {
			return
		}
		r = e.aiActor.resident
		at = until.Add(time.Second)
		if e.char.Gold != initial-7500 || r.intent.heroDeparture != nil || r.intent.Ranking != nil || r.intent.heroFeather != nil {
			t.Error("restored checkout")
			return
		}
	}
	*now = at
	before := e.char.Gold
	w.stepAIResident(e)
	w.observeResidentWorkLedger(e)
	gateCase, gate := strings.CutPrefix(guard, "gate-")
	want := gate || guard == "exact" || guard == "cross" || guard == "inside"
	if r.intent.heroTakeoff != nil {
		t.Error("kept the one-turn takeoff after a decision")
		return
	}
	if e.char.Gold != before || !r.nativeRouteFees[heroEntryFareKey].Equal(fare) || !originalPet() || !w.hasItem(e, 2414) {
		t.Errorf("unexpected debit=%d cooldown=%t pet=%t shell=%t", before-e.char.Gold, r.nativeRouteFees[heroEntryFareKey].Equal(fare), originalPet(), w.hasItem(e, 2414))
		return
	}
	if !want {
		held := 1
		if guard == "lost" {
			held = 0
		}
		if e.floor == 1000 || e.floor == 500 || r.intent.heroGate || r.intent.heroRescue != nil || w.aiActors.workLedgerStats.Resumed != 0 || w.residentQuestFeatherCount(e, "feather:1000") != held {
			t.Errorf("unintended takeoff floor=%d resumed=%d tickets=%d", e.floor, w.aiActors.workLedgerStats.Resumed, w.residentQuestFeatherCount(e, "feather:1000"))
		}
		return
	}
	if e.floor != 1000 || w.residentQuestFeatherCount(e, "feather:1000") != 0 || !r.intent.heroGate || !r.intent.Until.Equal(until) || !res.Deadline.Equal(until) || r.workLedger.Resume != nil {
		t.Errorf("flight failed floor=%d gate=%t ledger=%t", e.floor, r.intent.heroGate, r.workLedger.Resume != nil)
		return
	}
	if gate {
		for i := 0; i < 100 && e.floor == 1000; i++ {
			*now = now.Add(2 * time.Second)
			e.stepTokens = 2
			w.stepAIActors(*now, true, false, false)
		}
		proof, run := r.intent.heroRescue, r.script
		if e.floor != 500 || proof == nil || !proof.landed || run == nil || run.activityID != plan.ID || now.Before(until) || !r.nextPetQuest.Equal(now.Add(2*time.Second)) {
			t.Error("missing expired funded gate landing")
			return
		}
		gap := 1800 * time.Millisecond
		if gateCase == "early" {
			gap = 1999 * time.Millisecond
		}
		if gateCase == "exact" {
			gap = 2 * time.Second
		}
		step := func() {
			*now = now.Add(gap)
			e.stepTokens = 2
			w.stepAIActors(*now, true, false, false)
		}
		step()
		if gateCase != "exact" {
			if r.script != run || r.intent.heroRescue != proof || !r.intent.Until.Equal(until) || !res.Deadline.Equal(until) || r.workLedger.Resume != nil || e.char.Gold != before {
				t.Error("gate delay lost the receipt or renewed the funding window")
				return
			}
			switch gateCase {
			case "cancel":
				r.intent = residentIntent{}
			case "redirect":
				w.setResidentIntentRanking(e, "train", "redirect", &[13]residentBid{{Goal: "train"}}, nil)
			case "reload":
				e = restore(now.Add(gap))
				if e == nil {
					return
				}
				r = e.aiActor.resident
				if r.intent.heroRescue != nil || r.intent.heroFeather != nil || r.intent.heroTakeoff != nil || r.intent.heroDeparture != nil || r.workLedger != nil && r.workLedger.Resume != nil || e.char.Gold != before || !originalPet() || !w.hasItem(e, 2414) {
					t.Error("restored a paid handoff or lost assets")
				}
				return
			case "stale":
				gap = r.nextPetQuest.Add(2 * residentStepGap).Sub(*now)
			case "unpaid":
				res.ticketPaid = false
			case "cooldown":
				r.nativeRouteFees[heroEntryFareKey] = fare.Add(time.Second)
			case "script":
				other := *run
				r.script = &other
			case "ranking":
				other := *r.intent.Ranking
				r.intent.Ranking = &other
			case "injured":
				e.char.HP = 1
			case "deadline":
				r.intent.Until = until.Add(-time.Second)
			case "delay":
				r.nextPetQuest = r.nextPetQuest.Add(time.Millisecond)
			}
			step()
		}
		started := r.script != nil && r.script.activityID == heroIslandRescuePlan
		wantStart := gateCase == "normal" || gateCase == "early" || gateCase == "exact"
		if started != wantStart || r.intent.heroRescue != nil || r.workLedger.Resume != nil || !res.Deadline.Equal(until) || e.char.Gold != before || w.residentQuestFeatherCount(e, "feather:1000") != 0 || !originalPet() || !w.hasItem(e, 2414) {
			t.Errorf("handoff started=%t kept=%t cashDelta=%d", started, r.intent.heroRescue != nil, e.char.Gold-before)
			return
		}
		if !wantStart {
			return
		}
	}
	for i := 0; i < 450 && !e.eventNow(63); i++ {
		*now = now.Add(2 * time.Second)
		e.stepTokens = 2
		w.stepAIActors(*now, true, false, false)
	}
	if !e.eventNow(63) || e.char.Gold != before || w.aiActors.workLedgerStats.Resumed != 1 || !originalPet() || !w.hasItem(e, 2414) {
		t.Errorf("accepted=%t cash=%d resumed=%d", e.eventNow(63), e.char.Gold, w.aiActors.workLedgerStats.Resumed)
	}
}
