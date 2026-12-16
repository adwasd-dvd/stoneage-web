package world

import (
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestSkyTrialResident(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.rnd = rand.New(rand.NewPCG(1471, 72))
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		e := w.placeAIActor(p, 30691, 87, 68)
		e.pets = parsePets("")
		e.noenemy = 1 << 30
		e.char.Level = 135
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 3500, 3500, 2400, 1400
		e.char.HP, e.char.MP = w.maxHPMP(e)
		for _, f := range []int{4, 69, 70} {
			e.setEventDone(f)
		}
		if w.skyEligible(e) {
			t.Error("no story")
			return
		}
		e.setEventNow(71)
		original := e.inv
		e.inv = cloneInventory(original)
		for i := 0; i < len(e.inv) && w.freeBagSlots(e) > 4; i++ {
			w.addItem(e.inv, w.newItem(w.game.Items[2187]))
		}
		if w.skyEligible(e) {
			t.Error("no room for feather and rings")
		}
		e.inv = original
		for i := range e.pets.Pets {
			e.pets.Pets[i] = &Pet{}
		}
		if w.skyEligible(e) {
			t.Error("full roster")
		}
		e.pets = parsePets("")
		p.resident.intent.Goal = "quest"
		p.resident.intent.Ranking = &[13]residentBid{{Goal: "quest", Quest: sealHuntQuest}}
		p.resident.intent.Until = now.Add(time.Minute)
		p.resident.nextIntent = now.Add(time.Minute)
		for i, s := range skyStages {
			if w.shinzoContactAt(30691+i, s.guard) == nil || w.shinzoContactAt(30696+i, s.giver) == nil {
				t.Errorf("missing NPC %d", i)
			}
			if w.importedAssistRoutes[s.onward].program == nil {
				t.Errorf("missing onward %d", i)
			}
		}
		old := w.importedAssistRoutes[darkTrialMaze]
		delete(w.importedAssistRoutes, darkTrialMaze)
		if w.skyEligible(e) {
			t.Error("started with missing dark route")
		}
		w.importedAssistRoutes[darkTrialMaze] = old
		battles := 0
		seen := map[string]bool{}
		healed := false
		for i := 0; i < 4000 && !e.eventDone(72); i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			if e.fight != nil {
				battles++
				for n := 0; n < 100 && e.fight != nil; n++ {
					room := e.fight.room
					w.aiBattleCommands(e)
					w.resolveTurn(room)
				}
				t.Log("battle", battles, e.floor, e.x, e.y, e.char.HP)
				if e.fight != nil {
					t.Error("unresolved")
					return
				}
				continue
			}
			if task := e.assistTask; task != nil {
				if run := p.resident.sharedAssist; run != nil {
					seen[run.id] = true
				}
				w.advanceAssistTask(e, task)
				if task.state == "paused" || task.state == "failed" {
					t.Errorf("route at %d %d,%d %+v", e.floor, e.x, e.y, task.result())
					return
				}
				w.stepResidentSharedAssist(e)
				continue
			}
			if e.floor == 30695 && !healed {
				approach := w.importedAssistRoutes[darkTrialApproach]
				delete(w.importedAssistRoutes, darkTrialApproach)
				// The original portal lands one step before the script anchor.
				x, y := e.x, e.y
				for _, at := range []int{44, 45} {
					e.x, e.y = 28, at
					if w.darkTrialEligible(e) {
						t.Errorf("missing gate approach at %d", at)
					}
					for _, bid := range w.rankResidentActions(e, w.residentDecisionState(e)) {
						if bid.Quest == darkTrialQuest {
							t.Errorf("ranked missing approach at %d", at)
						}
					}
				}
				e.x, e.y = x, y
				w.importedAssistRoutes[darkTrialApproach] = approach
				hp, _ := w.maxHPMP(e)
				e.char.HP = hp * 60 / 100
				w.addItem(e.inv, w.newItem(w.game.Items[2187]))
				if w.darkTrialReady(e) || !w.prepareAIResident(e) || !w.darkTrialReady(e) {
					t.Error("dark handoff recovery")
					return
				}
				healed = true
			}
			w.chooseResidentIntent(e)
			bid := residentSelectedBid(p.resident.intent)
			if bid.Quest != skyQuest && bid.Quest != darkTrialQuest || !w.stepResidentSelectedSkill(e) {
				t.Errorf("stop at %d %d,%d %s done71=%v now72=%v spirit=%v goal=%s seen=%v", e.floor, e.x, e.y, bid.Quest, e.eventDone(71), e.eventNow(72), w.shinzoContactAt(30691, skySpirit) != nil, p.goal, seen)
				return
			}
		}
		for i, s := range skyStages {
			if !w.hasItem(e, 19641+i) || !seen[s.route] || !seen[s.onward] {
				t.Errorf("missing %d %v", i, seen)
			}
		}
		feathers := 0
		for id := 13061; id <= 13064; id++ {
			feathers += w.countItem(e, id)
		}
		if !healed || feathers != 1 || battles != 5 || !e.eventDone(72) || e.pets.freeCount() != PetSlots-1 {
			t.Errorf("feathers %d battles %d done %v pets %d", feathers, battles, e.eventDone(72), e.pets.freeCount())
		}
	})
}

func TestSkyTrialPlayer(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	for i, s := range skyStages {
		c := newChar(t, db, "sky"+s.element, 30696+i, s.landing[0], s.landing[1])
		cl := &fakeClient{}
		id := int(c.ID)
		w.Enter(c, cl)
		gold := 0
		w.Do(func() { e := w.players[id]; e.char.Level = 135; e.noenemy = 1 << 30; gold = e.char.Gold })
		if entry := gapEntry(t, w, cl, id, s.onward); !entry.Native || !entry.StartAnyway || !strings.Contains(entry.Reason, "错过戒指") || !strings.Contains(entry.Purpose, s.giver.name) {
			t.Fatalf("hint %s %s", s.onward, entry.Purpose)
		}
		w.Do(func() {
			e := w.players[id]
			task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: s.onward})
			if task != nil || res.Reason != assistReasonConfirmation {
				t.Errorf("no warning: %+v", res)
			}
		})
		giveItem(w, id, 19641+i)
		walk := classicWalkReplay(t, w, id, gold)
		walk(s.onward, 30692+i, s.anchor[0], s.anchor[1])
	}
}

func TestSkyTrialRingChain(t *testing.T) {
	w, db, _ := setup(t)
	loadSealLibrary(t, w, false)
	c := newChar(t, db, "wind", 30699, 17, 14)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	w.Do(func() { e := w.players[id]; e.char.Level = 135; e.noenemy = 1 << 30 })
	req := proto.AssistPlanReq{Parts: []string{skyStages[3].onward, darkTrialApproach}, Action: "preview"}
	send := func() *proto.AssistPlanResult {
		cl.take()
		w.AssistPlan(id, req)
		res, ok := find[*proto.AssistPlanResult](cl.take())
		if !ok || res.Gap != "" {
			t.Fatalf("plan %+v", res)
		}
		return res
	}
	preview := send().Preview
	if !strings.Contains(strings.Join(preview.Needs, ""), "错过戒指") {
		t.Fatalf("missing warning %+v", preview)
	}
	req.Action = "confirm"
	req.PlanID = preview.ID
	if !send().Started {
		t.Fatal("confirmed exit blocked")
	}
}
