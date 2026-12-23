package world

import (
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestRanchBlueTrip(t *testing.T) {
	for _, role := range []string{"player", "resident", "player-village", "resident-village", "player-mail", "resident-mail", "resident-payroll", "player-jan", "resident-jan", "player-marlon", "resident-marlon", "player-south35", "resident-south35"} {
		t.Run(role, func(t *testing.T) {
			full := strings.HasSuffix(role, "-south35")
			marlon := full || strings.HasSuffix(role, "-marlon")
			if (marlon || role == "resident-jan" || role == "resident-payroll") && os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
				t.Skip("South Island continuation requires the village walk library")
			}
			w, db := setupQuestChains(t)
			floor, x, y := 201, 11, 23
			if strings.HasSuffix(role, "-village") {
				floor, x, y = 4000, 66, 55
			}

			jan := marlon || strings.HasSuffix(role, "-jan")
			payroll := role == "resident-payroll"
			resume := payroll || role == "resident-jan"
			if jan || payroll || strings.HasSuffix(role, "-mail") {
				floor, x, y = 20401, 14, 11
			}
			start := floor
			if full {
				start, x, y = 3300, 60, 74
			}
			c := newChar(t, db, "blue", start, x, y)
			ai := strings.HasPrefix(role, "resident")
			cl := &fakeClient{}
			paid := 0
			reward, savedSlot := 0, -1
			verifyReward := func(phase string, e *entity) {
				found := 0
				for slot, it := range e.inv {
					if it != nil && it.ID >= 2490 && it.ID <= 2494 {
						if reward == 0 {
							reward = it.ID
						}
						switch phase {
						case "handoff":
							if slot < data.EquipSlots || w.janBagPrizes(e) != 1 {
								t.Error("Jan reward not delivered to bag")
							}
						case "after capture":
							savedSlot = slot
						case "reloaded":
							if ai && savedSlot != slot {
								t.Errorf("reward moved across login: %d -> %d", savedSlot, slot)
							}
						}
						t.Logf("%s Jan reward %d in slot %d", phase, it.ID, slot)
						if it.ID != reward {
							t.Errorf("reward changed %d -> %d", reward, it.ID)
						}
						found += it.count()
					}
				}
				if found != 1 {
					t.Errorf("%s: got %d Jan rewards", phase, found)
				}
			}
			var roster [PetSlots]int
			var slot int
			if !ai {
				w.Enter(c, cl)
			}
			var mercy *data.Skill
			for _, s := range w.game.Battle.Skills {
				if s.Func == "PETSKILL_ShowMercy" && s.Field != 2 && (mercy == nil || s.ID < mercy.ID) {
					mercy = s
				}
			}
			if mercy == nil {
				t.Fatal("mercy")
			}
			enemy := petEnemy(t, w.game, 1)
			var e *entity
			var now time.Time
			var earlier south35Rewards
			prepare := func() {
				clock := w.now
				now = w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				e = w.players[int(c.ID)]
				if ai {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Error(err)
						return
					}
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
					w.EnableAIResidentExpeditions()
					e = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], floor, x, y)
				}
				if marlon && !ai {
					if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
						t.Error(err)
						return
					}
				}
				w.Rules.EncounterRate = 1
				w.rnd = rand.New(rand.NewPCG(2610, 1))
				e.char.Level, e.char.Charm = 120, 100
				e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 250
				e.char.HP, e.char.MP = w.maxHPMP(e)
				pet := petFromFighter(enemyFighter(w, enemy, 100, 15), e.char.ID)
				e.pets.Battle = w.addPet(e, pet)
				pet.Skills[0], pet.VariableAI = mercy.ID, 10000
				rexSupplies(w, e)
				w.petsChanged(e)
				if floor != 201 {
					e.setEventDone(6)
					w.addItem(e.inv, w.newItem(w.game.Items[2427]))
					w.addItem(e.inv, w.newItem(w.game.Items[2414]))
					if floor == 4000 {
						e.setEventDone(7)
						w.addItem(e.inv, w.newItem(w.game.Items[1206]))
					}
					if floor == 20401 {
						if jan || payroll {
							e.char.Gold = 50000
							w.addItem(e.inv, w.newItem(w.game.Items[13066]))
							if ai {
								w.addItem(e.inv, w.newItem(w.game.Items[13046]))
							}
						}
						id := 13064
						if ai {
							id = 13044
						}
						w.addItem(e.inv, w.newItem(w.game.Items[id]))
						if w.ranchEntry(e).Reason == "" {
							t.Error("flight without mail")
						}
						// N05 -> N06: keep the same character, position and inventory.
						w.Rules.EncounterRate = 0
						if ai {
							runMailBid(t, w, e, 0)
						} else {
							mail, _ := w.goayaMailEntry(e)
							if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: goayaMailID, ConfirmItems: mail.MaterialIDs}); task == nil {
								t.Errorf("mail: %+v", res)
								return
							}
							for i := 0; i < 2500 && e.assistTask != nil; i++ {
								now = now.Add(time.Second)
								e.stepTokens = 2
								w.tickPlayerAssistTasks()
							}
						}
						w.Rules.EncounterRate = 1
						if t.Failed() {
							return
						}
						checkMailReward(t, w, e)
						if t.Failed() || e.floor != 20401 || w.countItem(e, id) != 1 || !w.hasItem(e, 2427) {
							t.Errorf("handoff at %d: %v", e.floor, residentScriptItemCounts(e))
							return
						}
						probe, bag := *e, *e.inv
						probe.inv = &bag
						for n := w.freeBagSlots(&probe) - 1; n > 0; n-- {
							w.addItem(probe.inv, w.newItem(w.game.Items[1206]))
						}
						if reason := w.ranchEntry(&probe).Reason; !strings.Contains(reason, "还差 1 格") {
							t.Errorf("bag after flight: %s", reason)
						}
						bag[preferredQuestFeather(e, 13064, 13044)] = nil
						if !strings.Contains(w.ranchEntry(&probe).Reason, "羽毛 1 根，单人或集体") {
							t.Error("flight without ticket")
						}
						if task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: ranchID, ConfirmTicket: true, ConfirmItems: []int{2589, map[int]int{13044: 13064, 13064: 13044}[id]}}); task != nil {
							t.Error("changed ticket")
							return
						}
					}
					if a := w.ranchEntry(e); a.Reason != "" {
						t.Errorf("entry: %s", a.Reason)
						return
					}
				}
			}
			if full {
				e, now, earlier = runSouth35ToMail(t, w, int(c.ID), ai)
			}
			w.Do(func() {
				// Keep preparation and the first dispatch on one world turn.
				// An intervening actor tick can already start the ranch trip.
				if !full {
					prepare()
				}
				if t.Failed() || w.Panics() != 0 || e == nil {
					t.Error("ranch preparation")
					return
				}
				clock := w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				w.Rules.EncounterRate = 1
				if full {
					checkSouthNext(t, w, e, southEight, ranchID)
				}
				if ai {
					ranked := w.rankResidentActions(e, w.residentDecisionState(e))
					if len(ranked) == 0 || ranked[0].Quest != ranchID || !w.runResidentScoredAction(e, ranked[0]) {
						t.Errorf("not chosen %v ready=%t", ranked[:min(2, len(ranked))], w.residentRanchReady(e))
						return
					}
				} else {
					ctrl := proto.AssistTaskControl{ID: ranchID}
					if task, _ := w.startAssistTask(e, ctrl); task != nil {
						t.Error("no consent")
						return
					}
					ctrl.ConfirmItems = w.ranchEntry(e).MaterialIDs
					if floor == 20401 {
						if task, _ := w.startAssistTask(e, ctrl); task != nil || !w.hasItem(e, 13064) {
							t.Error("unconfirmed flight")
							return
						}
						ctrl.ConfirmTicket = true
					}
					if task, res := w.startAssistTask(e, ctrl); task == nil {
						t.Errorf("start %+v", res)
						return
					}
				}
				runRanchPayroll(t, w, e, &now, floor, mercy)
				if t.Failed() {
					return
				}
				paid = e.char.Gold
				if jan && !t.Failed() {
					if full {
						checkSouthNext(t, w, e, southEight, janID)
					}
					if ai {
						for range 10 {
							now = now.Add(800 * time.Millisecond)
							e.stepTokens = 2
							w.maintainAIActorMount(e)
							w.improveResidentBattlePet(e)
							w.stepAIResident(e)
							if e.assistTask != nil {
								break
							}
						}
						if e.assistTask == nil || e.assistTask.start.ID != janID || residentSelectedBid(e.aiActor.resident.intent).Quest != janID {
							t.Errorf("after payroll %d goal=%s selected=%s last=%s", e.floor, e.aiActor.goal, residentSelectedBid(e.aiActor.resident.intent).Quest, e.aiActor.resident.lastScript)
							return
						}
					} else {
						a, _ := w.janEntry(e)
						if a.Reason != "" || a.GoldBudget != 2000 || !strings.Contains(a.Purpose, "牧场") {
							t.Errorf("quote %+v", a)
							return
						}
						ctrl := proto.AssistTaskControl{ID: janID, ConfirmItems: a.MaterialIDs, ConfirmTicket: true, GoldLimit: a.GoldBudget}
						if task, _ := w.startAssistTask(e, ctrl); task != nil || !w.hasItem(e, 13066) {
							t.Error("unapproved purchase")
							return
						}
						ctrl.ConfirmGold = true
						if task, res := w.startAssistTask(e, ctrl); task == nil {
							t.Errorf("flight %+v", res)
							return
						}
					}
					if !ai || full {
						paid -= janFare
					}
					now = janAdvance(t, w, e, 0, 0)
					janCheckTickets(t, w, e, paid, 0)
					if marlon && !t.Failed() {
						verifyReward("handoff", e)
						if full {
							checkSouthNext(t, w, e, southEight, "marlon-jan")
						}
						slot = e.pets.free()
						for i, p := range e.pets.Pets {
							if p != nil {
								roster[i] = p.TempNo
							}
						}
						if e.floor != 3406 || slot < 0 || e.pets.freeCount() < 2 {
							t.Errorf("unexpected finish %d slot %d", e.floor, e.pets.free())
							return
						}
						if ai {
							probe, actor, r := *e, *e.aiActor, *e.aiActor.resident
							probe.aiActor, actor.resident = &actor, &r
							if !full {
								// Keep both branches available during the same decision window.
								bag := *e.inv
								probe.inv = &bag
								for _, id := range []int{13071, 13063} {
									w.addItem(&bag, w.newItem(w.game.Items[id]))
								}
								if !w.marlonReady(&probe) || !w.cedarAfterJan(&probe) {
									t.Error("expected both post-Jan choices")
									return
								}
								first := w.rankResidentActions(&probe, w.residentDecisionState(&probe))[0]
								if first.Quest != marlonQuest && first.Quest != "forestry-permit" {
									t.Errorf("unexpected choice %s", first.Quest)
									return
								}
								t.Log("both departures ready", first.Quest)
							}
							r.followUpUntil = now
							if w.marlonReady(&probe) {
								t.Error("expired Jan handoff")
								return
							}
							r.followUpUntil = now.Add(time.Second)
							r.lastScript = ranchID
							if w.marlonReady(&probe) {
								t.Error("unrelated visit")
								return
							}
							w.rnd = rand.New(rand.NewPCG(1283, 1))
							runMarlonTrip(t, w, e, &now, "jan", true)
							verifyReward("after capture", e)
						} else {
							// Keep the next player walk on the same simulated timeline.
							base := clock
							offset := now.Sub(base())
							clock = func() time.Time { return base().Add(offset) }
							w.Rules.EncounterRate = 0
							w.rnd = rand.New(rand.NewPCG(1275, 2))
						}
					}
				}
				if resume {
					// Consume the payroll result, as janAdvance does for the letter.
					if payroll {
						w.stepResidentSharedAssist(e)
						if e.aiActor.resident.lastScript != ranchID || !e.aiActor.resident.followUpUntil.After(now) {
							t.Error("missing payroll handoff")
						}
					} else {
						checkSouthBid(t, w, e, jan)
					}
					// The handoff is saved on the simulated clock. Retire this
					// actor from the old world's ticks before it returns to wall
					// time, or a second save can discard the future deadline.
					e.aiActor.suspended = true
				} else if ai && floor == 20401 {
					w.saveAIActor(e)
				}
			})
			if floor == 20401 && !t.Failed() {
				if marlon && !ai {
					id := int(c.ID)
					if entry := gapEntry(t, w, cl, id, "marlon-jan"); !entry.Native || entry.Reason != "" {
						t.Fatalf("missing walk %+v", entry)
					}
					classicWalkReplay(t, w, id, paid)("marlon-jan", 3400, 60, 50)
					n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
					deliverTiger(t, w, cl, id, n, data.EncountArea{}, paid, true, 0, slot, true)
				}
				check := func(w *World, e *entity) {
					if full {
						checkSouthNext(t, w, e, southEight, "")
						for _, item := range []int{2481, 2484, 2447, 1264, earlier.dragon, 2427} {
							if countItem(e, item) != 1 {
								t.Errorf("missing earlier reward %d", item)
							}
						}
						for _, ticket := range []int{13063, 13071, 13069, 13064, 13066} {
							if w.hasItem(e, ticket) {
								t.Errorf("unused ticket %d", ticket)
							}
						}
						earlier.checkPets(t, e)
						if paid != 68450 || !e.eventDone(1) || !e.eventDone(7) || !e.eventDone(6) || !e.eventDone(8) || !e.eventDone(17) || !e.eventDone(18) || !e.eventDone(19) {
							t.Errorf("eight stage balance %d", paid)
						}
					}
					if marlon {
						verifyReward("reloaded", e)
						grapes := 0
						for i := 2451; i <= 2454; i++ {
							grapes += w.countItem(e, i)
						}
						for i, p := range e.pets.Pets {
							if p == nil && roster[i] != 0 || p != nil && roster[i] != p.TempNo {
								t.Errorf("pet changed at %d", i)
							}
						}
						if grapes != 1 || w.hasItem(e, 2456) || e.floor != map[bool]int{true: 3400, false: 3412}[ai] {
							t.Errorf("after marlon grapes=%d floor=%d pets=%d", grapes, e.floor, e.pets.free())
						}
					}
					if jan {
						janCheckTickets(t, w, e, paid, 0)
					}
					if (!jan && e.floor != 201) || (jan && !marlon && e.floor != 3406) || e.char.Gold != paid || w.hasItem(e, 13044) || w.hasItem(e, 13064) || w.hasItem(e, 2589) || !w.hasItem(e, 2593) || !w.hasItem(e, 1206) || !w.hasItem(e, 2414) || !w.hasItem(e, 2427) {
						t.Errorf("settlement changed after reload %d %d %v", e.floor, e.char.Gold, residentScriptItemCounts(e))
					}
				}
				if ai {
					if resume {
						// Exercise the interleaving before reading the persisted handoff.
						w.Do(w.tickAIActors)
					}
					flushSaves(w)
					if resume {
						expired := New(w.game, db, w.log, 1)
						defer close(expired.saves)
						defer expired.Flush(8 * time.Second)
						expired.now = func() time.Time { return now.Add(30 * time.Second) }
						if err := expired.LoadAIActors(t.Context(), 1, 1); err != nil {
							t.Fatal(err)
						}
						r := expired.aiActors.profiles[aiCompanionProfiles].resident
						if !r.followUpUntil.IsZero() || r.lastScript != "" {
							t.Fatal("expired connection revived")
						}
					}
					next := New(w.game, db, w.log, 1)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					at := now.Add(time.Second)
					if resume {
						next.now = func() time.Time { return at }
					}
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					a := next.aiActors.profiles[aiCompanionProfiles]
					if resume {
						if _, err := next.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
							t.Fatal(err)
						}
						next.EnableAIResidentExpeditions()
						next.Rules.EncounterRate = 1
					}
					loaded := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
					check(next, loaded)
					if resume && !t.Failed() {
						if jan {
							checkSouthBid(t, next, loaded, jan)
						}
						if !a.resident.followUpUntil.Equal(now.Add(residentFollowUpWindow)) {
							t.Fatal("deadline changed")
						}
						if jan {
							next.rnd = rand.New(rand.NewPCG(1283, 1))
							runMarlonTrip(t, next, loaded, &at, "jan", true)
						} else {
							for range 10 {
								at = at.Add(800 * time.Millisecond)
								loaded.stepTokens = 2
								next.maintainAIActorMount(loaded)
								next.improveResidentBattlePet(loaded)
								next.stepAIResident(loaded)
								if loaded.assistTask != nil {
									break
								}
							}
							if loaded.assistTask == nil || loaded.assistTask.start.ID != janID {
								a, score := next.residentJan(loaded)
								t.Fatalf("no Jan dispatch after payroll reload: %q score %.1f goal=%s last=%s window=%v", a.Reason, score, loaded.aiActor.goal, loaded.aiActor.resident.lastScript, loaded.window != nil)
							}
							janAdvance(t, next, loaded, 0, 0)
							janCheckTickets(t, next, loaded, paid, 0)
						}
					}
				} else {
					<-w.Leave(int(c.ID), cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					w.Enter(saved, &fakeClient{})
					exChar(w, int(c.ID), func(e *entity) { check(w, e) })
				}
			}
			if w.Panics() != 0 {
				t.Error("world panic")
			}
		})
	}
}

func TestRanchBlueConsent(t *testing.T) {
	w, db := setupQuestChains(t)
	for i, change := range []string{"decline", "battle", "ride", "rename", "swap", "second", "old-proof", "stopped", "timeout", "full", "restart", "standby", "wallet", "gear", "rare", "auto", "expired"} {
		c := newChar(t, db, "protect"+change, 201, 17, 15)
		id := int(c.ID)
		cl := &fakeClient{}
		w.Enter(c, cl)
		slot := givePet(t, w, id, w.game.Battle.Enemies[1077], 25)
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 60
			for _, item := range []int{2593, 2596} {
				w.addItem(e.inv, w.newItem(w.game.Items[item]))
			}
			w.itemsChanged(e)
			pet := e.pets.Pets[slot]
			cmd := proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}}
			if run, _ := w.startAssistTask(e, cmd); run != nil {
				t.Errorf("%s adopted an old catch", change)
				return
			}
			if change == "restart" {
				return
			}
			// The full trip proves provenance. Here supply only the in-session
			// reference so that every mutation can exercise the same real NPC.
			trip := &ranchTrip{caught: pet, until: w.now().Add(time.Minute)}
			task := &playerAssistTask{start: cmd, state: "running", ranch: trip}
			e.assistTask = task
			guideBefore := w.assistHelpPlan(e, task)
			if k := guideBefore.QuestKnowledge; k == nil || k.Phase != "exchange" {
				t.Errorf("verified catch: %+v", k)
			}

			w.advanceAssistTask(e, task)
			win := e.window
			if win == nil || win.seq != seqExAccMain || win.exchange == nil || win.exchange.ranch != trip {
				t.Errorf("%s missing offer %v", change, task.result())
				return
			}
			after := w.assistHelpPlan(e, task)
			if k := after.QuestKnowledge; k == nil || k.Phase != "unconfirmed" || guideBefore.matches(after) {
				t.Errorf("pending confirmation: %+v", k)
			}
			button := BtnYes
			if change == "decline" {
				button = BtnNo
			} else if i%2 == 0 {
				w.answerNpcWindow(id, win.npc, win.seq, BtnYes, "")
				win = e.window
				if win == nil || win.seq != seqExAccThankNew {
					t.Errorf("%s no second page", change)
					return
				}
				button = BtnOK
			}
			before := 0
			switch change {
			case "battle":
				e.pets.Battle = slot
			case "ride":
				e.pets.Ride = slot
			case "standby":
				e.pets.Standby |= 1 << slot
			case "rename":
				pet.FreeName = "保留"
			case "swap":
				copyPet := *pet
				e.pets.Pets[slot] = &copyPet
			case "second":
				copyPet := *pet
				w.addPet(e, &copyPet)
			case "old-proof":
				w.addItem(e.inv, w.newItem(w.game.Items[2589]))
				before = 1
			case "stopped":
				w.finishPlayerAssistTask(e, "stopped", "已取消")
			case "expired":
				trip.until = w.now()
				w.advanceAssistTask(e, task)
				if e.window != nil || e.assistTask != nil {
					t.Error("expired offer still open")
				}
			case "timeout":
				trip.until = w.now()
			case "auto":
				pet.AutoSwap = true
			case "rare":
				pet.Rare = 1
			case "gear":
				pet.MailItem = w.newItem(w.game.Items[13071])
			case "wallet":
				e.char.Gold = maxGold(e.char.Trans) - 450
			case "full":
				for w.freeBagSlots(e) > 0 {
					w.addItem(e.inv, w.newItem(w.game.Items[13071]))
				}
			}
			expected := e.pets.Pets
			w.answerNpcWindow(id, win.npc, win.seq, button, "")
			if e.window != nil {
				w.answerNpcWindow(id, e.window.npc, e.window.seq, BtnOK, "")
			}
			if trip.certified || e.pets.Pets != expected || w.countItem(e, 2589) != before {
				t.Errorf("unsafe hand-in %s", change)
			}
		})
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

// A certificate is durable evidence. A similar-looking pet is not.
func TestRanchBlueLogin(t *testing.T) {
	w, db := setupQuestChains(t)
	// Leave the previous player at (17,24) to exercise a busy counter.
	for _, state := range []string{"letter", "catch", "certificate"} {
		c := newChar(t, db, "blue-"+state, 201, 17, 24)
		id := int(c.ID)
		cl := &fakeClient{}
		w.Enter(c, cl)
		if state == "catch" {
			givePet(t, w, id, w.game.Battle.Enemies[1077], 25)
		}
		w.Do(func() {
			e := w.players[id]
			e.char.Level = 50
			w.addItem(e.inv, w.newItem(w.game.Items[2593]))
			if state != "letter" {
				w.addItem(e.inv, w.newItem(w.game.Items[2596]))
			}
			if state == "certificate" {
				w.addItem(e.inv, w.newItem(w.game.Items[2589]))
			}
			w.itemsChanged(e)
		})
		<-w.Leave(id, cl)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}})
			if state == "catch" {
				if k := w.questKnowledgeFor(e, ranchID); k == nil || k.Phase != "unconfirmed" || !strings.Contains(k.Next, "寄存") {
					t.Errorf("unknown catch: %+v", k)
				}
				if task != nil || e.pets.freeCount() != PetSlots-1 || w.hasItem(e, 2589) {
					t.Errorf("reused catch %v", res)
				}
				return
			}
			if task == nil {
				t.Errorf("start %s %v", state, res)
				return
			}
			if state == "certificate" {
				if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || k.Phase != "restore" {
					t.Errorf("restore: %+v", k)
				}
				if w.hasItem(e, 2596) || !w.hasItem(e, 2593) || !w.hasItem(e, 2589) {
					t.Errorf("wrong logout items %v", residentScriptItemCounts(e))
					return
				}
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				visited := false
				w.Rules.EncounterRate = 0
				for i := 0; i < 600 && task.state == "running"; i++ {
					now = now.Add(time.Second)
					e.stepTokens = 2
					if e.floor == 20903 {
						t.Error("repeat hunt")
						return
					}
					if e.floor == 20901 && w.hasItem(e, 2596) {
						visited = true
					}
					w.advanceAssistTask(e, task)
				}
				if !visited || e.pets.freeCount() != PetSlots {
					t.Errorf("no wristband replacement %v", task.result())
				}
				if task.state != "done" || e.char.Gold != 450 || w.hasItem(e, 2589) {
					t.Errorf("pay %v gold %d", task.result(), e.char.Gold)
				}
			} else if w.advanceAssistTask(e, task); task.state != "running" || w.countItem(e, 2593) != 1 || task.goal.exitFloor != 200 {
				t.Errorf("letter %v goal %v", task.result(), task.goal)
			}
		})
	}
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
func TestRanchBlueWornRing(t *testing.T) {
	w, db := setupQuestChains(t)
	c := newChar(t, db, "blue-worn", 201, 17, 24)
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 50
		for _, id := range []int{2593, 2589} {
			w.addItem(e.inv, w.newItem(w.game.Items[id]))
		}
		ring := w.game.Items[2596]
		slot := w.autoEquipSlot(e, ring)
		e.inv[slot] = w.newItem(ring)
		w.itemsChanged(e)
		ctrl := proto.AssistTaskControl{ID: ranchID, ConfirmItems: []int{2589}}
		if task, res := w.startAssistTask(e, ctrl); task != nil || res.Detail != ranchWorn || !w.hasItem(e, 2593) {
			t.Errorf("worn ring %+v", res)
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}

func runRanchPayroll(t *testing.T, w *World, e *entity, clock *time.Time, floor int, mercy *data.Skill) {
	t.Helper()
	ai := isResident(e)
	task := e.assistTask
	if ai {
		if k := w.currentQuestKnowledge(e); k == nil || k.Quest != ranchTitle || k.Phase == "unconfirmed" {
			t.Errorf("resident ranch guide: %+v", k)
			return
		}
	}
	var floors []int
	confirmed, turns := 0, 0
	gold := -1
	for i := 0; i < 5500 && task.state == "running"; i++ {
		*clock = clock.Add(500 * time.Millisecond)
		e.stepTokens = 2
		if len(floors) == 0 || floors[len(floors)-1] != e.floor {
			floors = append(floors, e.floor)
		}
		if ft := e.fight; ft != nil {
			turns++
			if ai {
				w.aiBattleCommands(e)
				if w.ranchEnemy(e) >= 0 && ft.petCmd != nil && ft.petCmd.Kind == battle.Attack && (ft.petCmd.Skill == nil || ft.petCmd.Skill.Func != "PETSKILL_ShowMercy") {
					t.Error("pet attack could retarget the ranch catch")
					return
				}
			} else {
				ft.cmd = &battle.Command{Kind: battle.Escape, Target: -1}
				ft.petCmd = &battle.Command{Kind: battle.Guard, Target: -1}
				if name, temp := task.assistCaptureTarget(ft); temp == 558 {
					for _, f := range ft.b.F {
						if !ranchTarget(f) || f.Name != name {
							continue
						}
						if f.HP > 1 {
							ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
							ft.petCmd = &battle.Command{Kind: battle.Attack, Target: f.Slot, Skill: mercy}
						} else {
							ft.cmd = &battle.Command{Kind: battle.Capture, Target: f.Slot}
						}
						break
					}
				}
			}
			w.resolveTurn(ft.room)
			continue
		}
		if win := e.window; win != nil && !ai {
			button := BtnOK
			if win.buttons&BtnYes != 0 {
				if win.exchange == nil || win.exchange.ranch != task.ranch || !strings.Contains(win.text, "第") || !strings.Contains(win.text, "克克洛斯") {
					t.Errorf("unsafe prompt %s", win.text)
					return
				}
				confirmed++
				button = BtnYes
			}
			w.answerNpcWindow(e.id, win.npc, win.seq, button, "")
			continue
		}
		if task.ranch.certified && gold < 0 {
			if k := w.assistHelpPlan(e, task).QuestKnowledge; k == nil || k.Phase != "settle" {
				t.Errorf("settle: %+v", k)
				return
			}
			gold = e.char.Gold
		}
		w.advanceAssistTask(e, task)
	}
	t.Log(floors, turns, confirmed)

	want := []int{201, 200, 20901, 20903, 20901, 200, 201}
	if floor != 201 {
		want = append([]int{4000, 200}, want...)
		if floor == 20401 {
			want = append([]int{20401}, want...)
		}
		if w.hasItem(e, 13044) || w.hasItem(e, 13064) || !w.hasItem(e, 1206) || !w.hasItem(e, 2414) || !w.hasItem(e, 2427) {
			t.Error("wrong ticket or lost earlier reward")
		}
	}
	if !slices.Equal(floors, want) || turns == 0 || task.state != "done" || confirmed != boolInt(!ai) || gold < 0 || e.char.Gold != gold+450 || w.hasItem(e, 2589) || !w.hasItem(e, 2596) || !w.hasItem(e, 2593) {
		t.Errorf("at %d %d,%d task %v bag %v gold %d->%d", e.floor, e.x, e.y, task.result(), residentScriptItemCounts(e), gold, e.char.Gold)
	}

	if _, blocked := w.checkReturnHome(e); blocked != returnHomeProtectedItem {
		t.Errorf("ranch bracelet did not block recall: %s", blocked)
	}
}

func checkSouthBid(t *testing.T, w *World, e *entity, jan bool) {
	t.Helper()
	want := janID
	if jan {
		want = marlonQuest
	}
	ranking := w.rankResidentActions(e, w.residentDecisionState(e))
	if len(ranking) == 0 || ranking[0].Quest != want {
		_, score := w.residentJan(e)
		t.Errorf("floor=%d expected %s Jan score=%v Marlon ready=%v last=%s", e.floor, want, score, w.marlonReady(e), e.aiActor.resident.lastScript)
	}
}

func TestSouthFollowUpBoundaries(t *testing.T) {
	now := time.Unix(1000, 0)
	f := southFollowUp{From: ranchID, Until: now.Add(30 * time.Second)}
	if !f.valid(201, 0, 0, now) || f.valid(3406, 0, 0, now) || f.valid(201, 0, 0, now.Add(-time.Second)) || f.valid(201, 0, 0, f.Until) {
		t.Fatal("invalid payroll window")
	}
	f.From = janID
	if !f.valid(3406, 0, 0, now) || f.valid(201, 0, 0, now) {
		t.Fatal("invalid Jan location")
	}
	f.From = dragonReturnID
	if !f.valid(3000, 94, 97, now) || f.valid(3000, 94, 96, now) || f.valid(200, 94, 97, now) || f.valid(3000, 94, 97, f.Until) {
		t.Fatal("invalid dragon return")
	}
	f.From = mmKatanApproach
	if f.valid(201, 0, 0, now) || f.valid(3406, 0, 0, now) {
		t.Fatal("unrelated journey")
	}
}

func TestJanPrizeOwnership(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := &entity{inv: &inventory{}}
		if w.janPrizes(e) != 0 {
			t.Error("reward on empty character")
		}
		e.inv[2] = w.newItem(w.game.Items[2494])
		if w.janBagPrizes(e) != 0 || w.janPrizes(e) != 1 {
			t.Error("equipped club counted as delivery or lost")
		}
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[2491])
		if w.janBagPrizes(e) != 1 || w.janPrizes(e) != 2 {
			t.Error("duplicate reward hidden by equipment")
		}
	})
}
