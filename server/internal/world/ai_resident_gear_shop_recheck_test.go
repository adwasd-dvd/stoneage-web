package world

import (
	"math"
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentGearShopReturnRejectsUnrelated615(t *testing.T) {
	now := time.Unix(615, 0)
	w := &World{now: func() time.Time { return now }}
	for _, tc := range []struct {
		name   string
		change func(*entity, *aiResident, *residentGearShopRecheck)
	}{
		{"absent", func(_ *entity, r *aiResident, _ *residentGearShopRecheck) { r.gearShopRecheck = nil }},
		{"different_resident", func(_ *entity, _ *aiResident, v *residentGearShopRecheck) { v.entity = &entity{} }},
		{"different_life", func(e *entity, _ *aiResident, _ *residentGearShopRecheck) { e.char.Trans++ }},
		{"different_exit", func(e *entity, _ *aiResident, _ *residentGearShopRecheck) { e.moveEpoch++ }},
		{"moved_after_landing", func(e *entity, _ *aiResident, _ *residentGearShopRecheck) { e.tileArrival++ }},
		{"replacement_task", func(e *entity, _ *aiResident, _ *residentGearShopRecheck) { e.assistTask = &playerAssistTask{} }},
		{"replacement_selection", func(_ *entity, r *aiResident, _ *residentGearShopRecheck) { r.intent.Ranking = new([13]residentBid) }},
		{"live_quest_same_pc", func(_ *entity, r *aiResident, v *residentGearShopRecheck) {
			r.script = &residentScriptRun{activityID: "fixture-quest", expires: v.until}
		}},
		{"interrupted_quest_checkpoint", func(_ *entity, r *aiResident, _ *residentGearShopRecheck) {
			r.scriptCheckpoint = new(scriptCheckpoint)
		}},
		{"expired", func(_ *entity, _ *aiResident, v *residentGearShopRecheck) { v.until = now }},
		{"returning", func(_ *entity, r *aiResident, _ *residentGearShopRecheck) { r.returning = true }},
		{"paid_entry", func(_ *entity, r *aiResident, v *residentGearShopRecheck) {
			r.intent.genou = &residentGenouEntry{}
			v.intent = r.intent
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &aiResident{circuit: &fishingCircuit, intent: residentIntent{Goal: "explore", Until: now.Add(time.Minute), Ranking: new([13]residentBid)}, nextIntent: now.Add(time.Minute)}
			p := &aiActorProfile{resident: r}
			e := &entity{aiActor: p, floor: fishingVillage}
			p.entity = e
			v := &residentGearShopRecheck{entity: e, actor: p, circuit: r.circuit, intent: r.intent, nextIntent: r.nextIntent, until: now.Add(time.Second), ranked: true, landed: true}
			r.gearShopRecheck = v
			tc.change(e, r, v)
			intent, throttle := r.intent, r.nextIntent
			if w.takeResidentGearShopRecheck(e, true) || r.gearShopRecheck != nil || !v.choiceAt.IsZero() || r.intent != intent || r.nextIntent != throttle {
				t.Fatal("unrelated return granted a rerank or changed the original intent clocks")
			}
		})
	}
}

func TestResidentGearReturnOwnLevelComparison615(t *testing.T) {
	t.Run("own_level_gap", func(t *testing.T) {
		e := &entity{}
		e.char.Level = MaxLevel - 1
		e.setEventDone(4)
		for _, id := range transNeedEvents {
			e.setEventDone(id)
		}
		if !residentShinzoOwnLevelGap(e) {
			t.Fatal("expected only the character's level gap at the post-cave checkpoint")
		}
		e.char.Level = MaxLevel
		if residentShinzoOwnLevelGap(e) {
			t.Fatal("already qualified character must not get the exception")
		}
		e.char.Level--
		e.setEventNow(69)
		if residentShinzoOwnLevelGap(e) {
			t.Fatal("in-progress Shinzo is not the pre-quest level gap")
		}
		missing := &entity{}
		missing.char.Level = e.char.Level
		missing.setEventDone(4)
		for _, id := range transNeedEvents {
			if id != 46 {
				missing.setEventDone(id)
			}
		}
		if residentShinzoOwnLevelGap(missing) {
			t.Fatal("missing a cave is not a level-only gap")
		}
	})
	t.Run("fresh_local_accept_only", func(t *testing.T) {
		e := &entity{floor: fishingVillage}
		plan := activities.Plan{ID: "fixture-quest", Event: 2}
		step := activities.Step{Phase: "accept", Target: activities.Route{Floor: fishingVillage, Action: "exchange"}}
		if !freshGearReturnQuestOffer(e, plan, step, true) || freshGearReturnQuestOffer(e, plan, step, false) {
			t.Fatal("only a ready quote with no prerequisite remedy is fresh")
		}
		paid := step
		paid.Target.Action = "feather"
		if freshGearReturnQuestOffer(e, plan, paid, true) || freshGearReturnQuestOffer(e, plan, activities.Step{Phase: "accept"}, true) {
			t.Fatal("paid departures and synthetic travel quotes must keep normal ranking")
		}
		handIn := step
		handIn.ProtectedHandIn = true
		if freshGearReturnQuestOffer(e, plan, handIn, true) {
			t.Fatal("protected hand-in must keep normal ranking")
		}
		e.setEventNow(plan.Event)
		if freshGearReturnQuestOffer(e, plan, step, true) {
			t.Fatal("active event is not a fresh quote even at an accept route")
		}
	})
	for _, tc := range []struct {
		name string
		menu [13]residentBid
		want bool
	}{
		{"fresh_near_tie", [13]residentBid{{Goal: "quest", Quest: "fixture-quest", Rate: 3.543}, {Goal: "pet", Script: trainingCampaignID, Rate: 3.5}}, true},
		{"other_bid_still_wins", [13]residentBid{{Goal: "quest", Quest: "fixture-quest", Rate: 3.7}, {Goal: "market", Rate: 3.6}, {Goal: "pet", Script: trainingCampaignID, Rate: 3.5}}, true},
		{"adjacent_exact_half", [13]residentBid{{Goal: "quest", Quest: "fixture-quest", Rate: 4}, {Goal: "pet", Script: trainingCampaignID, Rate: 3.5}}, true},
		{"adjacent_just_outside_half", [13]residentBid{{Goal: "quest", Quest: "fixture-quest", Rate: 4}, {Goal: "pet", Script: trainingCampaignID, Rate: math.Nextafter(3.5, math.Inf(-1))}}, false},
		{"higher_priority_quest", [13]residentBid{{Goal: "quest", Quest: "fixture-quest", Rate: 4.01}, {Goal: "pet", Script: trioTrainingID, Rate: 3.5}}, false},
		{"different_winning_quest", [13]residentBid{{Goal: "quest", Quest: "other-quest", Rate: 3.8}, {Goal: "pet", Script: trioTrainingID, Rate: 3.5}}, false},
		{"dedicated_practice_not_replaced", [13]residentBid{{Goal: "quest", Quest: "fixture-quest", Rate: 3.63}, {Goal: "pet", Script: petTrainingID, Rate: 3.5}}, false},
		{"native_winner_already_higher", [13]residentBid{{Goal: "rest", Rate: 4.5}, {Goal: "quest", Quest: "fixture-quest", Rate: 3.543}, {Goal: "pet", Script: trainingCampaignID, Rate: 3.5}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := tc.menu
			if changed := deferFreshGearReturnQuest(&got, "fixture-quest"); changed != tc.want {
				t.Fatalf("changed=%t, want %t", changed, tc.want)
			}
			want := tc.menu
			if tc.want {
				i := 1
				if tc.name == "other_bid_still_wins" {
					i = 2
				}
				copy(want[:i], tc.menu[1:i+1])
				want[i] = tc.menu[0]
			}
			for i, b := range got {
				if b.Goal != want[i].Goal || b.Quest != want[i].Quest || b.Script != want[i].Script || b.Rate != want[i].Rate {
					t.Fatalf("bid %d: changed a score or displaced another bid", i)
				}
			}
		})
	}
}
