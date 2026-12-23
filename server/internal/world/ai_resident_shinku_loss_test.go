package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentShinkuNoProgress(t *testing.T) {
	for _, mode := range []string{"level", "held", "other", "owner", "stronger", "stale", "progress", "onward", "free", "replacement", "earned"} {
		t.Run(mode, func(t *testing.T) { checkShinkuLoss(t, mode) })
	}
}

func checkShinkuLoss(t *testing.T, mode string) {
	w, _, game := setup(t)
	checked := false
	w.Do(func() {
		e, now := setupShinkuPacking(t, w, game)
		w.Rules.EncounterRate = 0
		e.inv[data.ItemSlots-4] = nil
		e.inv[data.ItemSlots-5] = nil
		plan := activityPlanByID(t, "shinku-cave")
		program := &activities.Script{ID: "test-shinku", Title: plan.Title, Code: [][]string{{"activity", plan.ID}}}
		w.aiActors.activityScripts = map[string]*activities.Script{plan.ID: program}
		w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		r := e.aiActor.resident
		bid := residentBid{Goal: "quest", Quest: plan.ID, Script: program.ID}
		r.intent = residentIntent{Goal: "quest", Ranking: &[13]residentBid{bid}, Until: now.Add(time.Minute)}
		onward := e.inv[data.EquipSlots]
		q, ok := w.residentQuestTravelQuote(e, plan)
		if !ok || q.cost != 7500 || q.offer.shop == nil || !scriptItemMatches(q.offer.good.def, q.offer.good.def.Name, "feather:3300") {
			t.Error("missing outbound quote")
			return
		}
		c := residentCounter(q.offer.shop)
		w.placeOnFloor(e, fishingVillage, c.x, c.y, 0)
		start, gold := *now, e.char.Gold
		wantPaid := 7500
		if mode == "free" {
			w.addItem(e.inv, w.newItem(q.offer.good.def))
			wantPaid = 0
		}
		for range 3 {
			e.stepTokens = StepBurst
			w.runResidentScoredAction(e, bid)
			if mode == "replacement" && r.script == nil {
				if slot, item := w.residentScriptNamedItem(e, "feather:3300"); item != nil {
					e.inv[slot] = w.newItem(q.offer.good.def)
				}
			}
			if r.script != nil {
				break
			}
		}
		if r.script == nil || r.script.activityID != plan.ID || gold-e.char.Gold != wantPaid || e.floor != 3300 || w.residentQuestFeatherCount(e, "feather:3300") != 0 || e.inv[data.EquipSlots] != onward {
			t.Errorf("expected one 3300 flight, floor=%d paid=%d running=%v goal=%s", e.floor, gold-e.char.Gold, r.script != nil, e.aiActor.goal)
			return
		}
		*now = now.Add(3 * time.Second)
		if mode == "earned" {
			w.gainExp(e, 1)
		}
		w.chargeResidentBattleLoss(e, residentTrainingScore{Deaths: 1, Defeats: 1})
		w.stepResidentScript(e)
		outcome := r.scriptExperience[program.ID]
		if !r.returning || outcome.Deaths != 1 || (outcome.XP > 0) != (mode == "earned") || outcome.QuestChanged || r.script != nil {
			t.Errorf("unexpected outcome %+v", outcome)
			return
		}
		w.placeOnFloor(e, fishingVillage, c.x, c.y, 0)
		r.returning = false
		*now = start.Add(1580 * time.Second)
		e.char.Level += 2 // Level alone need not improve the active roster.
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if w.residentActivityCoolingAfterDeath(e, program) {
			t.Error("normal cooldown still active")
			return
		}
		before := e.char.Gold
		want := 7500
		switch mode {
		case "held":
			w.addItem(e.inv, w.newItem(q.offer.good.def))
			if !w.pursueResidentActivity(e, plan.ID) || e.floor != 3300 || e.char.Gold != before || e.inv[data.EquipSlots] != onward {
				t.Error("held Uru ticket failed to fly for free")
			}
			checked = true
			return
		case "other":
			plan.ID, plan.StartFeather = "other-quest", 0
		case "owner":
			e.aiActor.owner = &entity{}
		case "stronger":
			e.char.Str, e.char.Tgh, e.char.Vital = 800, 500, 1500
			e.char.HP, e.char.MP = w.maxHPMP(e)
		case "stale":
			*now = outcome.Until.Add(residentScriptFailMemory)
		case "progress":
			e.inv[data.EquipSlots] = w.newItem(game.Items[2706])
			want = 8000
		case "onward":
			e.inv[data.EquipSlots] = w.newItem(q.offer.good.def)
			want = 8000
		}
		if mode != "level" {
			q, ok = w.residentQuestTravelQuote(e, plan)
			if !ok || q.cost != want || q.offer.shop == nil || e.char.Gold != before {
				t.Errorf("independent fare unavailable: cost=%d want=%d", q.cost, want)
			}
			checked = true
			return
		}
		q, ok = w.residentQuestTravelQuote(e, plan)
		e.stepTokens = StepBurst
		w.runResidentScoredAction(e, bid)
		if ok || q.goldGap != nil || e.char.Gold != before || e.inv[data.EquipSlots] != onward || w.residentQuestFeatherCount(e, "feather:3300") != 0 {
			t.Errorf("same outbound risk after 1580s, quote=%d paid=%d", q.cost, before-e.char.Gold)
		}
		checked = true
	})
	if !checked || w.Panics() != 0 {
		t.Fatal("incomplete retry check")
	}
}
