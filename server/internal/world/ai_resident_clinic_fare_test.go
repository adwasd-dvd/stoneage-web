package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
)

func TestResidentClinicFare(t *testing.T) {
	for _, mode := range []string{"active", "released", "retry", "expires", "enough", "visited", "healthy", "not-returning"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := ledgerResident(t, w, "on")
				r := e.aiActor.resident
				r.returning = mode != "not-returning"
				r.clinicVisited = mode == "visited"
				e.char.Level = 85
				e.char.HP, e.char.MP = w.maxHPMP(e)
				if mode != "healthy" {
					e.char.HP--
				}
				var nurse *entity
				for _, n := range w.floors[r.circuit.clinicFloor] {
					if n.npc != nil && n.npc.Function == "WindowHealer" {
						nurse = n
						break
					}
				}
				if nurse == nil {
					t.Fatal("no healer")
				}
				cost := healerCost(e, nurse, true, false)
				if cost <= 0 {
					t.Fatal("expected a paid treatment")
				}
				const target = 8068
				e.char.Gold = target + cost - 1
				immediate := mode == "enough" || mode == "visited" || mode == "healthy" || mode == "not-returning"
				if mode == "enough" {
					e.char.Gold++
				}
				p := &residentHeroIslandEntryScript
				const quest = "hero-island-entry"
				w.aiActors.activityScripts = map[string]*activities.Script{quest: p}
				w.aiActors.scripts = map[string]*activities.Script{p.ID: p}
				until := now.Add(3 * time.Minute)
				b := residentWorkBlock{Reason: residentBlockGold, Key: "script:" + p.ID, Title: p.Title, Bid: residentBid{Goal: "script", Script: p.ID}, At: *now, RetryAfter: now.Add(time.Minute), NeedGold: target, earnQuest: quest, earnStartUntil: until}
				if mode == "released" {
					b.Released = *now
				}
				if mode == "retry" {
					b.RetryAfter = *now
				}
				l := &residentWorkLedger{Life: e.char.ID, Blocked: []residentWorkBlock{b}}
				r.workLedger = l
				observe := func() { w.releaseResidentWorkBlocks(e, l, residentWorkItem{}) }
				observe()
				if immediate {
					if l.Resume == nil {
						t.Error("unnecessary delay")
					}
					return
				}
				if l.Resume != nil || len(l.Blocked) != 1 {
					t.Error("quest dispatched on pre-clinic balance")
					return
				}
				if mode == "retry" && l.Blocked[0].Released.IsZero() {
					t.Error("retry deadline extended")
				}
				e.floor, e.x, e.y = nurse.floor, nurse.x+1, nurse.y
				w.residentClinicAt(e, nurse, true, false)
				if e.char.Gold != target-1 {
					t.Fatalf("actual clinic payment left %d", e.char.Gold)
				}
				r.returning = false
				observe()
				if l.Resume != nil {
					t.Error("still one coin short")
				}
				e.char.Gold++
				if mode == "expires" {
					*now = until
				}
				observe()
				observe()
				if mode == "expires" {
					if l.Resume != nil {
						t.Error("expired authorization revived")
					}
					return
				}
				if l.Resume == nil || l.Resume.Bid.Quest != quest || !l.Resume.Deadline.Equal(until) || w.aiActors.workLedgerStats.ResumeQueued != 1 {
					t.Errorf("lost or duplicated quest after top-up: %+v", l.Resume)
				}
			})
		})
	}
}
