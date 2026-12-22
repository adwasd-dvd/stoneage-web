package world

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

type petCaveStart struct{ floor, x, y int }

var petCaveStarts = map[string]petCaveStart{
	"west": {300, 157, 209}, "east": {300, 527, 148}, "forde": {5000, 57, 23}, "danna": {5106, 20, 36}, "fish": {fishingVillage, 54, 92},
}

func TestResidentPetCaveJourney(t *testing.T) {
	for _, gap := range []time.Duration{aiTickGap, time.Second} {
		for name, start := range petCaveStarts {
			t.Run(gap.String()+"/"+name, func(t *testing.T) { testResidentPetCave(t, gap, start, false, false) })
		}
	}
}
func TestResidentPetCaveFare(t *testing.T) {
	for _, gap := range []time.Duration{aiTickGap, time.Second} {
		t.Run(gap.String(), func(t *testing.T) { testResidentPetCave(t, gap, petCaveStarts["fish"], true, false) })
	}
}
func TestResidentPetCaveFundedResume(t *testing.T) {
	testResidentPetCave(t, aiTickGap, petCaveStarts["fish"], true, true)
}
func testResidentPetCave(t *testing.T, gap time.Duration, start petCaveStart, buy, resume bool) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	en := petEnemy(t, g, 2)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		p := w.aiActors.profiles[aiCompanionProfiles]
		for _, other := range w.aiActors.profiles {
			other.suspended = true
		}
		p.suspended = false
		if gap == time.Second {
			p.key = "ai-player:v1:1:reef"
			w.EnableFixedResidentLevelingCampaign()
		}
		e := w.placeAIActor(p, start.floor, start.x, start.y)
		e.char.Level, e.char.Points = 80, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		if start.floor == fishingVillage {
			w.addItem(e.inv, w.newItem(g.Items[13065]))
		}
		e.pets = parsePets("")
		pet, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level = e.char.ID, 100
		pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 79, 79
		e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
		w.publishPets(e)
		for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(f)
		}
		if w.characterRebirthQualification(e) == "" || w.residentBlessingCandidate(e, nil) == nil || !strings.Contains(w.shinzoKnowledge(e, shinzoQuest).Next, "入洞") {
			t.Error("unexpected prerequisites", w.characterRebirthQualification(e), w.petBlessingAdvice(e))
			return
		}
		if gap == time.Second && (!residentCampaignProfile(e) || !w.residentSeeksRebirthGuardian(e) || w.residentQuestTravelPet(e) < 0) {
			t.Error("missing competing character campaign")
			return
		}
		east := *e
		east.floor, east.x, east.y = 300, 527, 148
		if w.canReachPetCaveEntrance(&east) || strings.Contains(w.petCaveAdvice(&east), "经西侧两道守卫") {
			t.Error("claimed disconnected east field")
		}
		if w.pursueResidentActivity(e, "dark-cave-entry") {
			t.Error("unbound walk")
		}
		entry, _ := playerAssistPlan(playerQuestPrefix + "dark-cave-entry")
		check := func(why string) {
			if st, ok := w.residentActivityStep(e, entry); ok && st.Blocked == "" {
				t.Errorf("allowed %s", why)
			}
		}
		e.clearEvent(42)
		check("missing cave")
		e.setEventDone(42)
		e.char.Level = 79
		check("level")
		e.char.Level = 80
		m.Owner++
		check("borrowed MM")
		m.Owner--
		e.pets.Pets[1] = nil
		check("missing MM")
		e.pets.Pets[1] = m
		if k := w.questKnowledgeFor(e, entry.ID); k == nil || k.Dark != nil || !strings.Contains(k.Next, entry.Title) {
			t.Error("wrong cave guide", k)
		}
		if k := w.questKnowledgeFor(e, darkChainID); k == nil || k.Dark == nil {
			t.Error("lost character guide")
		}
		wantedGold := e.char.Gold
		if buy {
			e.inv = &inventory{}
			e.char.Gold = 0
			if !w.residentOnPetCaveTrip(e) {
				t.Error("missing fare handed to guardian campaign")
			}
			if quote, ok := w.residentQuestTravelQuote(e, entry); ok || quote.goldGap == nil {
				t.Error("missing budget guard", ok, quote.cost, p.resident.circuit.villageFloor)
				return
			}
			if resume {
				if err := w.EnableResidentWorkLedger("on"); err != nil {
					t.Error(err)
					return
				}
				w.observeResidentWorkLedger(e)
				r := p.resident
				bid := residentBid{Goal: "quest", Quest: entry.ID, Script: residentDarkCaveEntryScript.ID}
				r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: w.now().Add(time.Minute)}
				w.runResidentScoredAction(e, bid)
				l := r.workLedger
				if r.earnGoal == nil || l.block("script:"+bid.Script) == nil || r.script != nil {
					t.Error("missing pre-start fare goal")
					return
				}
				r.intent = residentIntent{}
				e.char.Gold = 50000
				w.observeResidentWorkLedger(e)
				if l.Resume == nil || !l.Resume.fundedActivity() || l.Resume.Bid.Script != bid.Script || residentSelectedBid(r.intent).fundedDispatch != l.Resume {
					t.Errorf("missing funded resume %+v", l.Resume)
					return
				}
				original := *l.Resume
				for _, mutate := range []func(*residentWorkResume){
					func(r *residentWorkResume) { r.Bid.Quest = "other"; r.Key = residentBidWorkKey(r.Bid) },
					func(r *residentWorkResume) { r.Bid.Script = "other" },
					func(r *residentWorkResume) { r.Key = "quest:other" },
					func(r *residentWorkResume) { r.Deadline = w.now() },
				} {
					mutate(l.Resume)
					if _, ok := w.residentQuestTravelQuote(e, entry); ok {
						t.Error("unrelated or stale resume allowed fare")
					}
					*l.Resume = original
				}
			} else {
				e.char.Gold = 50000
			}
			quote, ok := w.residentQuestTravelQuote(e, entry)
			if !ok || quote.offer.shop == nil || quote.cost <= 0 || quote.cost != quote.offer.good.price {
				t.Error("missing live quote", ok, quote.cost)
				return
			}
			for _, id := range []string{residentDarkCaveMazeScript.ID, residentDarkCaveUpperScript.ID} {
				old := p.resident.scriptExperience
				until := w.now().Add(time.Minute)
				p.resident.scriptExperience = map[string]residentScriptExperience{id: {Deaths: 1, Until: until}}
				if _, ok := w.residentQuestTravelQuote(e, entry); ok {
					t.Error("offered another ticket during death hold", id)
				}
				w.addItem(e.inv, w.newItem(g.Items[13065]))
				if w.tryResidentActivityScript(e, &residentDarkCaveEntryScript, entry.ID, false) || !w.hasItem(e, 13065) {
					t.Error("restarted during death hold", id)
				}
				e.inv = &inventory{}
				p.resident.scriptExperience[id] = residentScriptExperience{Deaths: 1, Until: w.now()}
				if _, ok := w.residentQuestTravelQuote(e, entry); !ok {
					t.Error("expired hold prevented retry", id)
				}
				p.resident.scriptExperience = old
			}
			wantedGold = e.char.Gold - quote.cost
			t.Log("village fare", quote.cost, quote.offer.good.def.ID)
			for _, bad := range []int{2609, 2704, 19625, fishingFreight.cargo} {
				e.inv[data.EquipSlots] = &Item{ID: bad}
				if _, allowed := w.residentQuestTravelQuote(e, entry); allowed {
					t.Error("unsafe purchase", bad)
				}
			}
			e.inv[data.EquipSlots] = nil
		}
		departed := false
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		fights := 0
		last := 0
		changed, resumed, grace := false, false, false
		prev := ""

		for i := 0; i < 17000 && !e.eventNow(71); i++ {
			if !departed && start.floor == fishingVillage && e.floor != start.floor {
				if e.floor != 5000 || e.char.Gold != wantedGold || w.hasItem(e, 13065) {
					t.Errorf("bad fare %d got %d want %d", e.floor, e.char.Gold, wantedGold)
					return
				}
				departed = true
			}
			activity := ""
			if r := p.resident.script; r != nil {
				activity = r.activityID
				if r.activityGrace {
					grace = true
				}
				if gap == time.Second && !resumed && ((!buy && e.floor == 32006) || (buy && e.floor == 30301)) && r.cavePets != nil {
					t.Log("before pause", e.pets.Battle, e.pets.Ride, e.pets.Pets[0] != nil)
					w.removeAIActor(p)
					raw, err := json.Marshal(p.resident.scriptCheckpoint)
					var cp scriptCheckpoint
					if err != nil || json.Unmarshal(raw, &cp) != nil || cp.Resident == nil || cp.Resident.CavePair == "" {
						t.Error("missing cave checkpoint")
						return
					}
					p.resident.scriptCheckpoint = &cp
					e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
					if e == nil || e.pets.Pets[2] == pet {
						t.Error("failed to rebuild roster")
						return
					}
					pet, m = e.pets.Pets[2], e.pets.Pets[1]
					// A gate opens a two-second NPC cooldown. During that
					// cooldown the restored checkpoint must wait, not be discarded.
					if now.Before(p.resident.nextPetQuest) {
						if why, wait := w.residentCheckpointProblem(e, &cp); why != "" || !wait || p.resident.nextPetQuest.Sub(now) > 2*time.Second {
							t.Error("bad gate cooldown", why, wait, p.resident.nextPetQuest.Sub(now))
							return
						}
						now = p.resident.nextPetQuest
					}
					m.Str++
					if why, _ := w.residentCheckpointProblem(e, &cp); !strings.Contains(why, "已变化") {
						t.Error("accepted changed MM", why)
					}
					m.Str--
					pet.Dex++
					if why, _ := w.residentCheckpointProblem(e, &cp); !strings.Contains(why, "已变化") {
						t.Error("accepted changed target", why)
					}
					pet.Dex--
					if why, wait := w.residentCheckpointProblem(e, &cp); why != "" || wait {
						t.Error("cannot resume", why, wait)
						return
					}
					w.aiActors.petSwap = true
					e.assist.petSwap.defaults, e.assist.petSwap.enabled = true, true
					if w.assistPetSwap(e) != nil {
						t.Error("unprotected checkpoint")
					}
					if buy && (e.char.Gold != wantedGold || w.hasItem(e, 13045)) {
						t.Error("lost fare on reload")
					}
					resumed = true
				}
				if !changed && r.cavePets != nil && e.floor == 32002 {
					plan, _ := playerAssistPlan(playerQuestPrefix + activity)
					if step, ok := w.residentActivityStep(e, plan); !ok || step.Blocked != "" {
						t.Error("missing ongoing route", step.Blocked)
						return
					}
					copyPet := *pet
					e.pets.Pets[2] = &copyPet
					if step, ok := w.residentActivityStep(e, plan); ok && step.Blocked == "" {
						t.Error("allowed switched target")
					}
					e.pets.Pets[2] = pet
					e.pets.Pets[1] = nil
					if step, ok := w.residentActivityStep(e, plan); ok && step.Blocked == "" {
						t.Error("allowed missing MM")
					}
					e.pets.Pets[1] = m
					changed = true
				}
			}
			if p.resident.script == nil && w.aiActors.scriptResume.Dropped > 0 {
				t.Errorf("dropped checkpoint at %d battle=%d ride=%d", e.floor, e.pets.Battle, e.pets.Ride)
				return
			}
			if activity != prev {
				t.Log(i, "script", activity, e.floor, e.x, e.y, p.goal)
				prev = activity
			}
			if last != e.floor {
				last = e.floor
				t.Log(i, last, e.x, e.y, p.goal)
			}
			if e.fight != nil {
				if e.floor != 32010 && e.floor != 32020 {
					t.Errorf("unexpected fight %d", e.floor)
					return
				}
				fights++
				room := e.fight.room
				for j, f := range e.fight.b.F {
					if j >= 10 && f != nil {
						f.HP = 0
					}
				}
				w.aiBattleCommands(e)
				if e.fight != nil {
					w.tryResolve(room)
				}
			}
			e.stepTokens = StepBurst
			now = now.Add(gap)
			w.stepAIActors(now, true, false, false)
			if buy && i == 0 {
				savedNow := now
				now = p.resident.intent.Until
				if !w.pendingCavePair(e) {
					t.Error("pair exposed on intent renewal")
				}
				now = now.Add(residentStepGap)
				if w.pendingCavePair(e) {
					t.Error("expired intent kept pair locked")
				}
				now = savedNow
			}
			if e.floor != start.floor && e.floor != 300 && e.floor != 5000 && e.floor != 5100 && (e.floor < 30201 || e.floor > 32021) {
				break
			}
		}
		if gap == time.Second && (!resumed || !grace || w.aiActors.scriptResume.Resumed == 0) {
			t.Errorf("missing checkpoint or grace %v %v %+v", resumed, grace, w.aiActors.scriptResume)
		}
		if start.floor == fishingVillage && !departed || w.hasItem(e, 13065) || !changed || fights != 2 || !e.eventNow(71) || e.pets.Pets[1] != nil || e.pets.Pets[2] != pet || pet.Trans != 1 || pet.Level != 1 || e.char.Trans != 0 {
			t.Errorf("stalled %d (%d,%d) fights=%d goal=%q quest=%q script=%v battle=%d ride=%d advice=%s", e.floor, e.x, e.y, fights, p.goal, residentSelectedBid(p.resident.intent).Quest, p.resident.script != nil, e.pets.Battle, e.pets.Ride, w.petBlessingAdvice(e))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// Use the player's separate route buttons, never the character confirmation.
// As in the shared route tests, resolve each real boss encounter as a win.
func TestPlayerPetCaveJourney(t *testing.T) {
	for name, start := range petCaveStarts {
		t.Run(name, func(t *testing.T) { testPlayerPetCave(t, start) })
	}
}
func testPlayerPetCave(t *testing.T, start petCaveStart) {
	w, db, g := setup(t)
	c := newChar(t, db, "pet-cave", start.floor, start.x, start.y)
	c.Level = 80
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	en := petEnemy(t, g, 2)
	w.Do(func() {
		e := w.players[id]
		if start.floor == fishingVillage {
			w.addItem(e.inv, w.newItem(g.Items[13065]))
		}
		w.Rules.EncounterRate = 0
		e.pets = parsePets("")
		pet, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level = e.char.ID, 100
		m.Owner, m.Level = e.char.ID, 79
		e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
		w.publishPets(e)
		for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(f)
		}
	})
	for _, leg := range []struct {
		id            string
		boss, landing int
	}{{"dark-cave-entry", 0, 32001}, {"dark-cave-maze", 32010, 32011}, {"dark-cave-upper", 32020, 32021}} {
		key := playerQuestPrefix + leg.id
		w.Do(func() {
			e := w.players[id]
			plan, ok := playerAssistPlan(key)
			k := w.questKnowledgeFor(e, key)
			if start.floor == fishingVillage && leg.id == "dark-cave-entry" {
				var entry proto.AssistScript
				w.describeAssistQuestStep(e, plan, &entry)
				if !strings.Contains(entry.Ticket, "1 张") {
					t.Error("no fare", entry.Ticket)
				}
				slot, ticket := w.playerHeldFeather(e, 5000)
				if ticket == nil {
					t.Error("missing ticket")
					return
				}
				e.inv[slot] = nil
				if st, ok := w.playerActivityStep(e, plan); !ok || st.Lack == nil || st.Blocked == "" {
					t.Error("missing ticket not explained")
				}
				e.inv[slot] = ticket
				for _, item := range []int{2609, 2704, fishingFreight.cargo} {
					e.inv[data.ItemSlots-1] = &Item{ID: item}
					if st, ok := w.playerActivityStep(e, plan); !ok || st.Blocked == "" || st.Lack != nil {
						t.Error("unsafe flight", item)
					}
				}
				e.inv[data.ItemSlots-1] = nil
				e.party = &party{slots: [partyMax]*entity{e}}
				if st, ok := w.playerActivityStep(e, plan); !ok || st.Blocked == "" {
					t.Error("party flight")
				}
				e.party = nil
			}
			if !ok || k == nil || !strings.Contains(k.Next, plan.Title) || w.playerAssistRebirthEntry(e).Reason == "" {
				t.Errorf("wrong guide %s %+v", key, k)
			}
		})
		if t.Failed() {
			return
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "start"})
		if start.floor == fishingVillage && leg.id == "dark-cave-entry" {
			var prompt string
			w.Do(func() {
				e := w.players[id]
				w.tickPlayerAssistTasks()
				if e.floor != fishingVillage || !w.hasItem(e, 13065) || e.assistTask == nil || e.assistTask.state != "paused" || e.assistTask.ticketPrompt == "" {
					t.Error("unconfirmed flight")
					return
				}
				prompt = e.assistTask.ticketPrompt
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "resume", ConfirmTicket: true, RouteHash: "stale"})
			w.Do(func() {
				e := w.players[id]
				if e.floor != fishingVillage || !w.hasItem(e, 13065) || e.assistTask == nil || e.assistTask.state != "paused" {
					t.Error("stale consent")
				}
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "resume", ConfirmTicket: true, RouteHash: prompt})
		}
		w.Do(func() {
			e := w.players[id]
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			// The previous leg advanced the same character's walk clock.
			// Resume from its last native step instead of rewinding time.
			if now.Before(e.lastStep) {
				now = e.lastStep
			}
			for range 3600 {
				if e.fight != nil || e.assistTask == nil || e.assistTask.state != "running" {
					break
				}
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
			}
			if leg.boss > 0 && (e.floor != leg.boss || e.fight == nil) {
				t.Errorf("%s stopped before boss %d at %d", key, leg.boss, e.floor)
			}
		})
		if t.Failed() {
			return
		}
		if leg.boss > 0 {
			cl.take()
			npcEnemyWin(t, w, id, cl)
		}
		w.Do(func() {
			e := w.players[id]
			if task := e.assistTask; task != nil {
				clock := w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return task.retryAt.Add(time.Second) }
				w.tickPlayerAssistTasks()
			}
			if w.hasItem(e, 13065) || e.floor != leg.landing || e.assistTask != nil || e.char.Trans != 0 || e.eventNow(71) || e.pets.Pets[1] == nil || e.pets.Pets[2].Trans != 0 {
				t.Errorf("unexpected landing %s at %d", key, e.floor)
			}
		})
		if t.Failed() {
			return
		}
	}
}

func TestPlayerPetCaveTicketReload(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "pet-cave-ticket", fishingVillage, 54, 92)
	c.Level = 80
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	en := petEnemy(t, g, 2)
	key := playerQuestPrefix + "dark-cave-entry"
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		e.pets = parsePets("")
		pet, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[1479])
		pet.Owner, pet.Level = e.char.ID, 100
		m.Owner, m.Level = e.char.ID, 79
		e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = pet, m, 2
		w.publishPets(e)
		for _, f := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(f)
		}
		for _, item := range []int{13065, 13065, 13062} {
			w.addItem(e.inv, w.newItem(g.Items[item]))
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: key, Action: "start", ConfirmTicket: true})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.floor != 5000 || w.countItem(e, 13065) != 1 || e.assistTask == nil {
			t.Error("first flight", e.floor, w.countItem(e, 13065))
			return
		}
		w.pausePlayerAssistTask(e, "pause for return trip")
		slot, item := w.playerHeldFeather(e, fishingVillage)
		if item == nil {
			t.Error("return ticket")
			return
		}
		w.useWarp(e, slot, w.itemDef(item))
		if e.floor != fishingVillage {
			t.Error("return failed")
		}
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	if !w.Flush(5 * time.Second) {
		t.Fatal("save")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	again := &fakeClient{}
	w.Enter(saved, again)
	if offer := waitAssistCheckpointOffer(t, w, again); offer == nil || offer.State != "checkpoint" {
		t.Fatal("missing checkpoint", offer)
	}
	w.Do(func() {
		cp := w.players[id].assistOffer
		if cp.Assist.Command.ConfirmTicket {
			t.Error("saved approval")
		}
		cp.Assist.Command.ConfirmTicket = true // simulate legacy snapshot
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.ticketPrompt == "" || e.floor != fishingVillage || w.countItem(e, 13065) != 1 {
			status := "no task"
			if task := e.assistTask; task != nil {
				status = string(task.state) + " " + task.detail
			}
			t.Error("restored ticket authorization", e.floor, w.countItem(e, 13065), status, w.petCaveAdvice(e), e.assistOffer != nil)
		}
	})
}
