package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentPackedForage(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Level, e.char.Gold, e.char.HP = 102, 1000, -1
		e.setEventDone(4)
		w.aiActors.workLedger = residentLedgerOn
		w.Rules.DropRate = 1
		r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:gate", Reason: residentBlockGold, NeedGold: 8102, At: *now, RetryAfter: now.Add(time.Hour)}}}
		r.training.gateRecheck = now.Add(45 * time.Second)
		fillPersonalStackBag(w, e, 1568)
		arrived := false
		for i := 0; i < 80; i++ {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if i == 0 && w.freeBagSlots(e) != 2 {
				t.Errorf("no packing %d goal=%s", w.freeBagSlots(e), e.aiActor.goal)
				return
			}
			if e.floor == fishingOutskirts && e.aiActor.goal == "打猎攒口粮和补给钱" {
				spot, ok := w.residentForageSpot(e)
				a := w.residentForageArea(e, spot.x, spot.y)
				if ok && a != nil && a == w.game.Battle.AreaAt(e.floor, e.x, e.y) {
					arrived = true
					break
				}
			}
		}
		if !arrived || e.floor != fishingOutskirts || e.aiActor.goal != "打猎攒口粮和补给钱" || w.countItem(e, 1568) != 3 || w.freeBagSlots(e) != 2 || e.char.Gold != 1000 || !e.inv[data.EquipSlots+4].QuestReward {
			t.Errorf("missed return floor=%d goal=%q free=%d gap=%v", e.floor, e.aiActor.goal, w.freeBagSlots(e), w.residentLedgerActiveBlock(e, residentBlockGold))
		}
	})
	if w.Panics() != 0 {
		t.Error("simulation panic")
	}
}

func TestResidentPackedForageStops(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, _ := waitCapResident(t, w, false)
		r := e.aiActor.resident
		e.char.Level, e.char.Gold, e.char.HP = 102, 1000, -1
		e.setEventDone(4)
		w.aiActors.workLedger = residentLedgerOn
		w.Rules.DropRate = 1
		r.workLedger = &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{{Key: "script:gate", Reason: residentBlockGold, NeedGold: 8102, At: *now, RetryAfter: now.Add(time.Hour)}}}
		fillPersonalStackBag(w, e, 1568)
		if !w.packBeforeForage(e) || r.packedForage == nil {
			t.Error("missing packing handoff")
			return
		}
		p := r.packedForage
		check := func(reason string) {
			r.packedForage = p
			if w.resumePackedForage(e) || r.packedForage != nil {
				t.Errorf("unexpected handoff %s", reason)
			}
		}
		w.aiActors.workLedger = residentLedgerShadow
		check("shadow")
		w.aiActors.workLedger = residentLedgerOn
		r.training.gateTransport = trainingTransportStops[0]
		check("training transport")
		r.training.gateTransport = trainingTransportStop{}
		r.workLedger.Resume = &residentWorkResume{Key: "script:other", Deadline: now.Add(time.Minute)}
		check("pending resume")
		r.workLedger.Resume = nil
		r.workLedger.Blocked = append(r.workLedger.Blocked, residentWorkBlock{Key: "other", RetryAfter: now.Add(time.Hour), Filler: &residentWorkFiller{Until: now.Add(time.Minute)}})
		check("other filler")
		r.workLedger.Blocked = r.workLedger.Blocked[:1]
		if !w.runResidentTrainingCandidate(e, &r.waitCap, residentLowerSpot{floor: fishingOutskirts, lower: true}, *now) || r.intent != p.intent {
			t.Error("expected village recheck without intent change")
			return
		}
		check("lower-tier village departure")
		r.waitCap.lowerTierUntil = time.Time{}
		r.decision.active = &residentDecisionActive{}
		check("active decision")
		r.decision.active = nil
		e.char.Gold = 8102
		check("funded")
		e.char.Gold = 1000
		r.workLedger.Blocked[0].Key = "other"
		check("other gap")
		r.workLedger.Blocked[0].Key = p.key
		r.intent.Goal = "quest"
		check("assignment")
		r.intent = p.intent
		e.eqRand = 100
		check("encounters")
		e.eqRand = 0
		circuit := *r.circuit
		r.circuit = &circuit
		door := r.circuit.leaveVillage[r.doorOffset]
		r.circuit.leaveVillage[r.doorOffset] = aiWaypoint{}
		check("missing gate")
		r.circuit.leaveVillage[r.doorOffset] = door
		*now = p.until
		check("expired")
	})
	if w.Panics() != 0 {
		t.Error("simulation panic")
	}
}
