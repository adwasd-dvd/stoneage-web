package world

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const genouPreflightTicket = "feather:1400"

type genouPreflightCase struct {
	name             string
	level            int
	adult, lowerPlan bool
}

// Keep serial. The campaign caches a copy of each child at startup, so the
// catalogue-only control must replace both copies and restore both afterwards.
func TestGenouOneTicketPreflight(t *testing.T) {
	for _, tc := range []genouPreflightCase{
		{"under", 69, true, false}, {"no-rite", 70, false, false},
		{"qualified", 70, true, false}, {"lower-plan", 69, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.lowerPlan {
				saved, campaign := residentActivities, caveCampaignPlans
				defer func() { residentActivities, caveCampaignPlans = saved, campaign }()
				residentActivities, caveCampaignPlans = slices.Clone(saved), slices.Clone(campaign)
				for _, list := range [][]activities.Plan{residentActivities, caveCampaignPlans} {
					for i := range list {
						if list[i].ID == "genou-cave" {
							list[i].Level = 69
						}
					}
				}
			}
			plan := activityPlanByID(t, "genou-cave")
			if (plan.Level == 69) != tc.lowerPlan || caveCampaignPlans[0].ID != plan.ID || caveCampaignPlans[0].Level != plan.Level || plan.EntryEvent != 4 {
				t.Fatal("invalid Genou catalogue")
			}
			for _, floor := range []int{fishingVillage, fishingElderHouse} {
				for _, id := range []string{playerQuestPrefix + plan.ID, caveCampaignID} {
					t.Run(fmt.Sprintf("%d/%s", floor, id), func(t *testing.T) {
						tc.player(t, floor, id)
					})
				}
				t.Run(fmt.Sprintf("%d/resident", floor), func(t *testing.T) {
					tc.resident(t, floor, plan)
				})
			}
		})
	}
}

func (tc genouPreflightCase) ready(t *testing.T, w *World, e *entity) bool {
	t.Helper()
	gate := w.residentActivityNPC(activities.Route{Floor: 100, At: activities.Point{278, 325}, Action: "gate", To: 11201})
	if gate == nil {
		t.Error("missing guard")
		return false
	}
	free, ok := data.ArgField(gate.npc.Arg, "FREE")
	if !ok || free != "LV>69&ENDEV=4" || w.passCheck(e, free) != (tc.level >= 70 && tc.adult) || e.char.Gold != 30000 ||
		w.residentQuestFeatherCount(e, genouPreflightTicket) != 1 || e.eventNow(41) || e.eventDone(41) || e.eventNow(42) || e.eventDone(42) {
		t.Error("invalid starting state or gate rule")
		return false
	}
	return true
}

func genouGuardExplained(s string) bool {
	return strings.Contains(s, "守门人") && strings.Contains(s, "70 级") && strings.Contains(s, "成人礼")
}

func (tc genouPreflightCase) player(t *testing.T, floor int, key string) {
	w, db, g := setup(t)
	x, y := 91, 90
	if floor == fishingElderHouse {
		x, y = 20, 16
	}
	c := newChar(t, db, "preflight", floor, x, y)
	c.Level, c.Hometown, c.Elder, c.Gold = tc.level, 1, -1, 30000
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	var held *Item
	var hint string
	exChar(w, id, func(e *entity) {
		if tc.adult {
			e.setEventDone(4)
		}
		e.char.HP = -1
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[13070]))
		if !tc.ready(t, w, e) {
			return
		}
		_, held = w.residentScriptNamedItem(e, genouPreflightTicket)
		k := w.questKnowledgeFor(e, key)
		if k == nil || k.Caves == nil || !k.Caves.Blocked {
			t.Error("missing blocked knowledge")
			return
		}
		hint = k.Next
	})
	if t.Failed() {
		return
	}
	w.AssistCatalog(id)
	cat, ok := find[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("missing catalogue")
	}
	i := slices.IndexFunc(cat.Scripts, func(s proto.AssistScript) bool { return s.ID == key })
	if i < 0 {
		t.Fatal("missing entry")
	}
	entry := cat.Scripts[i]
	if !entry.Native || entry.Reason == "" || entry.StartAnyway {
		t.Error("unsafe missing-ticket entry")
	}
	// Consent to use a feather is not consent to buy one. A single quest
	// can pause for supplies, whereas the campaign rejects a blocked entry.
	qualified := tc.level >= 70 && tc.adult
	wantPause := key != caveCampaignID && qualified
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: key, ConfirmTicket: true, StartAnyway: true})
	exChar(w, id, func(e *entity) {
		w.tickPlayerAssistTasks()
		_, left := w.residentScriptNamedItem(e, genouPreflightTicket)
		if !tc.ready(t, w, e) || left != held || held == nil || e.floor != floor || e.x != x || e.y != y || e.window != nil {
			t.Error("unexpected movement, charge or interaction")
		}
		if wantPause {
			if e.assistTask == nil || e.assistTask.state != "paused" || e.assistTask.start.ID != key {
				t.Error("expected a paused single quest")
			}
		} else if e.assistTask != nil {
			t.Error("refused start left an active task")
		}
	})
	status, ok := findLast[*proto.AssistTaskStatus](client.take())
	if !ok {
		t.Fatal("missing direct start status")
	}
	if (wantPause && status.State != "paused") || (!wantPause && status.State != "stopped") {
		t.Fatal("incorrect stop or pause")
	}
	if !qualified {
		if entry.FillGold != 0 || len(entry.FillItems) != 0 || len(entry.FillOrder) != 0 || status.FillGold != 0 || len(status.FillItems) != 0 || len(status.FillOrder) != 0 {
			t.Error("ineligible player offered a purchase")
		}
		if !genouGuardExplained(hint) || !genouGuardExplained(entry.Reason) || !genouGuardExplained(status.Detail) {
			t.Error("missing gate explanation")
		}
		return
	}
	if !strings.Contains(entry.Reason, "羽毛") || entry.FillGold != 7500 || len(entry.FillItems) != 1 {
		t.Fatal("qualified player missing one-ticket offer")
	}
	if wantPause {
		if status.FillGold != 7500 || !slices.Equal(entry.FillItems, status.FillItems) {
			t.Fatal("paused offer changed")
		}
		// A cached quote must not authorize a purchase after eligibility changes.
		exChar(w, id, func(e *entity) { e.char.Level = 69 })
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "fill", ID: key, FillGold: status.FillGold, FillItems: status.FillItems})
		next, ok := findLast[*proto.AssistTaskStatus](client.take())
		if !ok || next.State != "paused" || next.FillGold != 0 || len(next.FillItems) != 0 || !genouGuardExplained(next.Detail) {
			t.Error("stale fill not refused")
		}
		exChar(w, id, func(e *entity) {
			if e.assistTask == nil || e.assistTask.gap != nil || e.char.Gold != 30000 || w.residentQuestFeatherCount(e, genouPreflightTicket) != 1 {
				t.Error("retained stale fill or spent money")
			}
		})
	}
	// After restocking, the first flight must still require explicit consent.
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	exChar(w, id, func(e *entity) {
		e.char.Level = tc.level
		w.addItem(e.inv, w.newItem(g.Items[13070]))
	})
	for _, consent := range []bool{false, true} {
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: key, ConfirmTicket: consent})
		exChar(w, id, func(e *entity) {
			w.tickPlayerAssistTasks()
			n := w.residentQuestFeatherCount(e, genouPreflightTicket)
			if e.char.Gold != 30000 || e.eventNow(41) || e.eventDone(41) {
				t.Error("unexpected cost or quest change")
			}
			if consent {
				if e.floor != 1400 || n != 1 {
					t.Error("expected confirmed flight with onward ticket")
				}
			} else if e.floor != floor || n != 2 || e.assistTask == nil || e.assistTask.state != "paused" {
				t.Error("expected ticket confirmation pause")
			}
		})
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	}
}

func (tc genouPreflightCase) resident(t *testing.T, floor int, plan activities.Plan) {
	scripts := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if scripts == "" {
		t.Skip("requires resident scripts")
	}
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := ledgerResident(t, w, "on")
		if _, err := w.LoadAIResidentScripts(scripts); err != nil || w.aiActors.activityScripts[plan.ID] == nil {
			t.Error("missing Genou program")
			return
		}
		r := e.aiActor.resident
		r.circuit = w.fishingResidentCircuit()
		e.char.Hometown, e.char.Elder = 1, -1
		e.char.Level, e.char.Gold = tc.level, 30000
		if tc.adult {
			e.setEventDone(4)
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := w.petAt(e, e.pets.Battle)
		pet.Level, pet.VariableAI = 70, 10000
		pet.HP = w.petMaxHP(pet)
		e.inv = &inventory{}
		offer := w.residentFeatherOffer(e, fishingVillage, genouPreflightTicket, maxGold(e.char.Trans))
		if offer.shop == nil || offer.good.price != 7500 {
			t.Error("missing fare")
			return
		}
		w.addItem(e.inv, w.newItem(offer.good.def))
		if floor == fishingElderHouse {
			w.placeOnFloor(e, floor, 20, 16, 0)
		}
		if !tc.ready(t, w, e) {
			return
		}
		k := w.questKnowledgeFor(e, playerQuestPrefix+plan.ID)
		if k == nil || k.Caves == nil {
			t.Error("missing knowledge")
			return
		}
		bid := residentBid{Goal: "quest", Quest: plan.ID, Script: w.aiActors.activityScripts[plan.ID].ID}
		quote, ok := w.residentQuestTravelQuote(e, plan)
		x, y := e.x, e.y
		// Follow this one dispatch only up to the first payment or refusal.
		for n := 0; n < 110 && e.char.Gold == 30000; n++ {
			if n == 0 || !now.Before(r.intent.Until) {
				if !w.setResidentIntentRanking(e, bid.Goal, "test", &[13]residentBid{bid}, nil) {
					t.Error("missing dispatch")
					return
				}
			}
			e.stepTokens = StepBurst
			if !w.stepResidentSelectedSkill(e) {
				break
			}
			*now = now.Add(residentStepGap)
		}
		spent, left := 30000-e.char.Gold, w.residentQuestFeatherCount(e, genouPreflightTicket)
		if tc.level < 70 || !tc.adult {
			if !k.Caves.Blocked || !genouGuardExplained(k.Next) || ok || quote.cost != 0 || quote.offer.shop != nil || quote.goldGap != nil {
				t.Error("missing guard advice or unsafe purchase offer")
			}
		}
		t.Logf("quote=%t spent=%d tickets=%d", ok, spent, left)
		if e.floor != floor || e.eventNow(41) || e.eventDone(41) || e.eventNow(42) || e.eventDone(42) {
			t.Error("unexpected travel or quest change")
		}
		if !ok {
			if spent != 0 || left != 1 || e.x != x || e.y != y || floor == fishingVillage && tc.adult && tc.level >= 70 {
				t.Error("unexpected quote refusal or payment")
			}
		} else if !tc.adult || tc.level < 70 || floor != fishingVillage || quote.cost != offer.good.price || spent != quote.cost || left != 2 {
			t.Error("unexpected ticket purchase")
		}
	})
	if w.Panics() != 0 {
		t.Error("world panic")
	}
}
