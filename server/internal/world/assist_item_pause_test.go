package world

import (
	"slices"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestScript2EquipmentPause(t *testing.T) {
	for _, tc := range []struct {
		slot int
		ring bool
	}{
		{data.EquipSlots, false}, {data.SlotDeco1, false}, {data.SlotDeco2, false},
		{data.EquipSlots, true}, {data.SlotDeco2, true},
	} {
		slot := tc.slot
		w, _, id, p, _ := gapPlayer(t, "equip-pause")
		w.Do(func() {
			e := w.players[id]
			p.Code = [][]string{{"ifitem", "104-105", "LIKE", "*太阳神*", "next"}, {"pause", "请手动处理"}, {"label", "next"}, {"walkpos", itoa(e.x), itoa(e.y)}, {"end"}}
			delete(w.importedAssistRoutes, p.ID)
			w.loadScript2AssistRoutes(w.assistPrograms)
			task, _ := w.startAssistTask(e, proto.AssistTaskControl{ID: p.ID})
			if task == nil {
				t.Error("rejected conditional pause")
				return
			}
			// The player equipped it after the script was compiled.
			item := w.newItem(w.game.Items[18546])
			e.inv[slot] = item
			var ring *Item
			if tc.ring {
				ring = w.newItem(w.game.Items[20130]) // 驯兽戒指
				e.inv[data.SlotDeco1] = ring
			}
			w.tickPlayerAssistTasks()
			if (task.state == "paused") != (slot == data.EquipSlots) || task.training.step != 1 || e.inv[slot] != item || (tc.ring && e.inv[data.SlotDeco1] != ring) {
				t.Errorf("slot %d ring %t: %s at %d", slot, tc.ring, task.state, task.training.step)
			}
			p.Code[0][4] = "different"
			if _, err := w.compileScript2Route(p, nil); err == nil {
				t.Error("unsafe jump")
			}
		})
	}
}

type equipmentResumeCase struct {
	name                          string
	slot, ringSlot                int
	loginBefore, loginAfter, drag bool
}

func TestScript2EquipmentPauseResumeWalk(t *testing.T) {
	for _, tc := range []equipmentResumeCase{
		{name: "same session", slot: data.SlotDeco1},
		{name: "relogin", slot: data.SlotDeco1, loginAfter: true},
		{name: "second slot relogin", slot: data.SlotDeco2, loginAfter: true, drag: true},
		{name: "equip after relogin", slot: data.SlotDeco1, loginBefore: true},
		{name: "second slot between logins", slot: data.SlotDeco2, loginBefore: true, loginAfter: true, drag: true},
		{name: "second slot beside ring between logins", slot: data.SlotDeco2, loginBefore: true, loginAfter: true, ringSlot: data.SlotDeco1, drag: true},
		{name: "double click beside ring between logins", slot: data.SlotDeco2, loginBefore: true, loginAfter: true, ringSlot: data.SlotDeco1},
		{name: "double click with ring in second slot between logins", slot: data.SlotDeco1, loginBefore: true, loginAfter: true, ringSlot: data.SlotDeco2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkEquipmentResume(t, tc)
		})
	}
}

func checkEquipmentResume(t *testing.T, tc equipmentResumeCase) {
	equipSlot, loginBefore, loginAfter, ringSlot := tc.slot, tc.loginBefore, tc.loginAfter, tc.ringSlot
	w, client, id, p, now := gapPlayer(t, "equip-resume")
	to := p.Contract.Produces.At.Anchor
	tick := func(e *entity) {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
	}
	var savedRing *Item
	w.Do(func() {
		p.Code = [][]string{
			{"ifitem", "104-105", "LIKE", "*太阳神*", "next"}, {"pause", "检查装备"}, {"label", "next"},
			{"walkpos", itoa(to[0]), itoa(to[1])}, {"pause", "确认到达"}, {"end"},
		}
		delete(w.importedAssistRoutes, p.ID)
		w.loadScript2AssistRoutes(w.assistPrograms)
		w.players[id].char.Level = w.game.Items[18546].Level
		w.players[id].inv[data.EquipSlots] = w.newItem(w.game.Items[18546])
		if ringSlot != 0 {
			savedRing = w.newItem(w.game.Items[20130])
			w.players[id].inv[ringSlot] = savedRing
		}
		w.itemsChanged(w.players[id]) // Persist the bag even when logout precedes ItemUse.
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: p.ID})
	var task *playerAssistTask
	var item *Item
	w.Do(func() {
		e := w.players[id]
		task = e.assistTask
		for range 5 {
			tick(e)
		}
		if task == nil || task.state != "paused" || task.reason != assistReasonUser || task.training.step != 1 ||
			task.resume.auto() || (activities.Point{e.x, e.y}) != p.Anchor || e.inv[data.EquipSlots] == nil {
			t.Error("bag item bypassed equipment prompt or route advanced without confirmation")
			return
		}
		item = e.inv[data.EquipSlots]
	})
	if t.Failed() {
		return
	}
	relogin := func(loginSlot int) {
		var account int64
		w.Do(func() { account = w.players[id].char.AccountID })
		<-w.Leave(id, client)
		w.Flush(5 * time.Second)
		row, err := w.db.GetCharacter(t.Context(), account, int64(id))
		if err != nil {
			t.Fatal(err)
		}
		client = &fakeClient{}
		w.Enter(row, client)
		offer := waitAssistCheckpointOffer(t, w, client)
		if offer == nil || offer.State != "checkpoint" || offer.ID != p.ID || offer.Step != 2 {
			t.Fatalf("expected the walk after the equipment prompt, got %+v", offer)
		}
		w.Do(func() {
			e := w.players[id]
			e.noenemy = 1 << 30
			for range 5 {
				tick(e)
			}
			if ringSlot != 0 {
				savedRing = e.inv[ringSlot]
				if savedRing == nil || savedRing.ID != 20130 {
					t.Error("login lost the ring")
				}
			}
			item = e.inv[loginSlot]
			empty := data.EquipSlots
			if loginSlot == data.EquipSlots {
				empty = equipSlot
			}
			if item == nil || item.ID != 18546 || e.inv[empty] != nil || e.assistTask != nil ||
				e.assistOffer == nil || (activities.Point{e.x, e.y}) != p.Anchor {
				t.Errorf("login changed slot %d or advanced before confirmation", loginSlot)
			}
		})
	}
	if loginBefore {
		relogin(data.EquipSlots)
	}
	// Neither dragging nor double-clicking acknowledges the prompt.
	if tc.drag {
		w.ItemMove(id, data.EquipSlots, equipSlot)
	} else {
		w.ItemUse(id, data.EquipSlots, 0)
	}
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.EquipSlots] != nil || e.inv[equipSlot] != item {
			t.Error("item use did not equip the original accessory")
			return
		}
		for range 5 {
			tick(e)
		}
		waiting := e.assistTask == task && task.state == "paused" && task.training.step == 1
		if loginBefore {
			waiting = e.assistTask == nil && e.assistOffer != nil && e.assistOffer.Program == p.ID && e.assistOffer.Step == 2
		}
		if (ringSlot != 0 && e.inv[ringSlot] != savedRing) || !waiting || (activities.Point{e.x, e.y}) != p.Anchor {
			t.Error("equipping resumed the walk without confirmation")
		}
	})
	if t.Failed() {
		return
	}
	if loginAfter {
		relogin(equipSlot)
	}
	if loginBefore || loginAfter {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
		w.Do(func() {
			e := w.players[id]
			task = e.assistTask
			if task == nil || task.resumed == nil || task.resumed.Program != p.ID || task.training == nil ||
				task.training.step != 1 || e.assistOffer != nil {
				t.Error("confirmation did not restore the original walk")
			}
		})
		if t.Failed() {
			return
		}
	} else {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	}
	w.Do(func() {
		e := w.players[id]
		for range 30 {
			tick(e)
		}
		if e.assistTask != task || task.state != "paused" || task.training.step != 3 ||
			(activities.Point{e.x, e.y}) != to || e.inv[equipSlot] != item ||
			(ringSlot != 0 && e.inv[ringSlot] != savedRing) {
			t.Errorf("expected arrival prompt with equipment intact, got %s step %d at %d,%d", task.state, task.training.step, e.x, e.y)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	w.Do(func() {
		e := w.players[id]
		tick(e)
		if e.inv[equipSlot] != item || (ringSlot != 0 && e.inv[ringSlot] != savedRing) {
			t.Error("confirmation changed equipped accessories")
		}
		if task.state != "done" || e.assistTask != nil {
			t.Error("final confirmation did not finish the original task")
		}
	})
}

// Residents must not acknowledge a player prompt just because the accessory
// is in the bag, or skip a later unconditional prompt when wearing it.
func TestScript2EquipmentPauseResident(t *testing.T) {
	const outerAction = "training takes over after unequipping"
	for _, tc := range []struct {
		name        string
		slot        int
		finalPrompt bool
		ring        bool
		unequip     bool
	}{
		{"equipped", data.SlotDeco1, false, false, false},
		{"second slot", data.SlotDeco2, false, false, false},
		{"bag", data.EquipSlots, false, false, false},
		{"ring and bag", data.EquipSlots, false, true, false},
		{"unequipped after selection", data.EquipSlots, false, true, true},
		{outerAction, data.EquipSlots, false, true, true},
		{"ring and second slot", data.SlotDeco2, false, true, false},
		{"later prompt", data.SlotDeco1, true, false, false},
		{"second slot with later prompt", data.SlotDeco2, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				p, e, program := sharedAssistResidentFixture(t, w)
				to := program.Contract.Produces.At.Anchor
				program.Code = [][]string{
					{"ifitem", "104-105", "LIKE", "*太阳神*", "next"}, {"pause", "检查装备"}, {"label", "next"},
					{"walkpos", itoa(to[0]), itoa(to[1])},
				}
				if tc.finalPrompt {
					program.Code = append(program.Code, []string{"pause", "确认到达"})
				}
				program.Code = append(program.Code, []string{"end"})
				delete(w.importedAssistRoutes, program.ID)
				w.loadScript2AssistRoutes(w.assistPrograms)
				route := w.importedAssistRoutes[program.ID].script
				if route == nil || len(route.Steps) == 0 || route.Steps[0].SkipPauseIfEquipped == nil {
					t.Error("missing equipment guard")
					return
				}
				e.char.Level = w.game.Items[18546].Level
				item := w.newItem(w.game.Items[18546])
				e.inv[tc.slot] = item
				if tc.ring {
					ring := w.newItem(w.game.Items[20130])
					e.inv[data.SlotDeco1] = ring
					defer func() {
						if e.inv[data.SlotDeco1] != ring {
							t.Error("resident changed the other accessory")
						}
					}()
				}
				w.aiActors.scriptStarts[e.floor][0].trial = residentScriptTrialReady(program)
				if tc.unequip {
					// The plan was eligible before the accessory returned to the bag.
					e.inv[data.SlotDeco2], e.inv[tc.slot] = item, nil
					if _, ready := w.residentScriptStart(e, program); !ready || !w.residentUsesSharedExecutor(e, program) {
						t.Error("equipped route unavailable before selection")
						return
					}
					// A poor training result makes this training route worth trying.
					p.resident.training.latest = &residentTrainingScore{PerMinute: 0.5}
					rank := func() []residentBid {
						return w.rankResidentActions(e, w.residentDecisionState(e))[:]
					}
					isRoute := func(bid residentBid) bool {
						return bid.Goal == "script" && bid.Script == program.ID
					}
					if bids := rank(); bids[0].Goal != "pet" || !slices.ContainsFunc(bids, isRoute) {
						t.Error("expected backup recruitment ahead of the equipped route")
						return
					}
					pet := petFromFighter(enemyFighter(w, w.game.Battle.Enemies[307], e.char.Level, battle.EnemySlot(0)), e.char.ID)
					pet.HP, pet.VariableAI = w.petMaxHP(pet), 10000
					e.pets.Pets[0], e.pets.Battle = pet, 0
					// With a reliable pet and no reachable local practice spot, try the route first.
					training := &p.resident.training
					training.noPracticeFloor, training.noPracticeAt = e.floor, aiWaypoint{x: e.x, y: e.y}
					training.noPracticeUntil = w.now().Add(time.Minute)
					ranked := w.rankResidentActions(e, w.residentDecisionState(e))
					bid := ranked[0]
					if !isRoute(bid) || (ranked[1].Goal != "train" && ranked[1].Goal != "explore") {
						t.Errorf("with battle pet: %s %v then %s %v", bid.Goal, bid.Rate, ranked[1].Goal, ranked[1].Rate)
						return
					}
					if !w.setResidentIntentRanking(e, bid.Goal, bid.Reason, ranked, nil) || w.residentWorkBlocked(e, bid) {
						t.Error("expected an active script intent before unequipping")
						return
					}
					e.inv[data.SlotDeco2], e.inv[tc.slot] = nil, item
					if tc.name == outerAction {
						w.aiActors.adaptiveTraining = true
						w.Rules.EncounterRate = 1
						e.stepTokens = StepBurst
						w.stepAIResident(e)
						r := p.resident
						if ranked[1].Goal != "train" || p.goal != "train" || r.activity != activityTraining ||
							e.floor != program.Floor || (activities.Point{e.x, e.y}) == program.Anchor {
							t.Errorf("runner-up %s: got %s/%s at %d (%d,%d)", ranked[1].Goal, p.goal, r.activity, e.floor, e.x, e.y)
						}
						if _, credited := r.scriptExperience[program.ID]; credited || r.lastScript == program.ID ||
							residentHistoryCount(p, program.Title) != 0 || r.script != nil || r.sharedAssist != nil || e.assistTask != nil {
							t.Error("unequipped script started or received credit during training")
						}
						if e.inv[tc.slot] != item || e.inv[data.SlotDeco2] != nil {
							t.Error("training changed the unequipped accessory")
						}
						return
					}
					if w.runResidentScoredAction(e, bid) || p.resident.script != nil || p.resident.sharedAssist != nil || e.assistTask != nil {
						t.Error("stale bid started a script after unequipping")
						return
					}
					// Training and exploration belong to the outer loop, even after a stale first choice.
					if w.stepResidentSelectedSkill(e) || p.resident.script != nil || p.resident.sharedAssist != nil || e.assistTask != nil {
						t.Error("selector did not yield to the outer loop after unequipping")
						return
					}
					if bids := rank(); slices.ContainsFunc(bids, isRoute) || bids[0].Goal != ranked[1].Goal {
						t.Error("expected runner-up to replace the unequipped route")
					}
					if e.floor != program.Floor || (activities.Point{e.x, e.y}) != program.Anchor || e.inv[tc.slot] != item || e.inv[data.SlotDeco2] != nil {
						t.Error("stale bid moved resident or changed accessory")
						return
					}
					// Give the cached ranking a fallback with an observable side effect.
					// Only moving it ahead of the outer loop's bid should spend points.
					e.char.Points = 16
					fallback := residentBid{Goal: "build"}
					for _, goal := range []string{"train", "explore"} {
						ranked[1], ranked[2] = residentBid{Goal: goal}, fallback
						if w.stepResidentSelectedSkill(e) || e.char.Points != 16 {
							t.Errorf("selector ran past %s after unequipping", goal)
							return
						}
					}
					ranked[1], ranked[2] = ranked[2], ranked[1]
					if !w.stepResidentSelectedSkill(e) || e.char.Points != 0 {
						t.Error("build fallback did not spend points ahead of exploration")
						return
					}
					defer func() {
						if e.inv[data.SlotDeco2] != nil {
							t.Error("rejected route filled the vacated accessory slot")
						}
					}()
				}
				_, ready := w.residentScriptStart(e, program)
				if (tc.slot == data.SlotDeco1 || tc.slot == data.SlotDeco2) && !tc.finalPrompt {
					if !ready || !w.runResidentScoredAction(e, residentBid{Goal: "script", Script: program.ID}) || p.resident.sharedAssist == nil {
						t.Error("equipped resident did not start shared assist")
						return
					}
					run := p.resident.sharedAssist
					now, clock := w.now(), w.now
					w.now = func() time.Time { return now }
					defer func() { w.now = clock }()
					for i := 0; i < 60 && p.resident.sharedAssist != nil; i++ {
						now = now.Add(500 * time.Millisecond)
						e.stepTokens = StepBurst
						w.tickPlayerAssistTasks()
						w.stepResidentSharedAssist(e)
					}
					if run.task.result().State != assistTaskCompleted || (activities.Point{e.x, e.y}) != to || e.inv[tc.slot] != item || p.resident.sharedAssist != nil {
						t.Errorf("expected arrival with accessory, got %+v at %d,%d", run.task.result(), e.x, e.y)
					}
					return
				}
				if ready || w.residentUsesSharedExecutor(e, program) {
					t.Error("manual confirmation offered to resident")
				}
				run, result := w.holdResidentAssist(e, proto.AssistTaskControl{ID: program.ID}, program.Title)
				if run != nil || result.Reason != assistReasonUnavailable || e.assistTask != nil || p.resident.sharedAssist != nil {
					t.Errorf("expected manual handoff rejection, got %+v", result)
				}
				if e.inv[tc.slot] != item || (activities.Point{e.x, e.y}) != program.Anchor {
					t.Error("rejected route moved resident or changed accessory")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("resident assist panicked")
			}
		})
	}
}
