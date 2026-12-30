package world

import (
	"testing"
	"time"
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
