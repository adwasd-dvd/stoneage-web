package world

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestResidentPetBlessing(t *testing.T) {
	for _, tc := range []struct {
		name         string
		enemy, trans int
	}{{"first", 1479, 0}, {"second", 2547, 1}, {"second-material-first", 2547, 0}, {"reload-gate", 1479, 0}, {"wake-gate", 2547, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			loadSealLibrary(t, w, true)
			n := transNPC(t, w)
			en := petEnemy(t, g, 2)
			w.Do(func() {
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.suspended = false
				e := w.placeAIActor(p, spiritKingFloor, 29, 57)
				e.char.Level, e.char.Points = 100, 0
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets = parsePets("")
				e.inv = &inventory{}
				target, m := w.petFromEnemy(en), w.petFromEnemy(g.Battle.Enemies[tc.enemy])
				target.Owner, target.Level, target.Trans = e.char.ID, 100, tc.trans
				m.Owner, m.Level, m.LimitLevel = e.char.ID, 79, 79
				e.pets.Pets[2], e.pets.Pets[1], e.pets.Battle = target, m, 2
				for _, f := range []int{4, 69, 70} {
					e.setEventDone(f)
				}
				check := func(label string) {
					if w.residentPetBlessing(e) != nil {
						t.Errorf("allowed %s", label)
					}
				}
				check("missing cave events")
				for _, flag := range transNeedEvents {
					e.setEventDone(flag)
				}
				if w.residentPetBlessing(e) == nil {
					t.Errorf("not ready %q king=%v pet=%v busy=%v suspended=%v gate=%v limit=%d", w.petBlessingAdvice(e), w.shinzoContactAt(e.floor, petBlessingKing) == n, w.residentBattlePetAvailable(e, 2), e.busy(), p.suspended, w.shinzoContactAt(e.floor, petBlessingGate) != nil, target.LimitLevel)
					return
				}
				if tc.name == "first" {
					old := p.resident.workLedger
					l := &residentWorkLedger{Resume: &residentWorkResume{Key: "quest:dark-cave-entry", Deadline: w.now().Add(time.Minute), Bid: residentBid{Goal: "quest", Quest: "dark-cave-entry"}}}
					p.resident.workLedger = l
					for _, mode := range []string{"on", "shadow", "off"} {
						if err := w.EnableResidentWorkLedger(mode); err != nil {
							t.Error(err)
							return
						}
						if (w.residentPetBlessing(e) != nil) != (mode != "on") {
							t.Errorf("unexpected blessing eligibility in %s", mode)
						}
					}
					p.resident.workLedger = old
				}
				e.pets.Pets[3] = &Pet{TempNo: 718, Level: 1}
				check("extra")
				e.pets.Pets[3] = nil
				m.Owner++
				check("owner")
				m.Owner--
				target.Owner++
				check("borrowed")
				target.Owner--
				e.clearEvent(69)
				check("story")
				e.setEventDone(69)
				m.CommissionID = 2
				check("commission")
				m.CommissionID = 0
				e.pets.Ride = 2
				check("ride")
				e.pets.Ride = -1
				target.Fused = 1
				check("fusion")
				target.Fused = 0
				e.inv[data.EquipSlots] = &Item{ID: 19625}
				check("spare stones")
				e.inv[data.EquipSlots] = &Item{ID: 19632}
				check("necklace")
				m.Items = []*Item{{ID: 19625}}
				e.inv[data.EquipSlots] = nil
				check("equipped MM")
				m.Items = nil
				m.Level = 80
				check("overlevel")
				if !strings.Contains(w.shinzoKnowledge(e, shinzoQuest).Next, "清除") {
					t.Error("missing warning")
				}
				m.Level = 79
				e.inv[data.EquipSlots] = nil
				p.owner = e
				check("companion")
				p.owner = nil
				if tc.trans == 1 {
					e.setEventDone(71)
					m.TempNo = 718
					check("generation")
					if id, hint := w.shinzoHandoff(e); id != "" || !strings.Contains(hint, "二代") {
						t.Error("handoff", id, hint)
					}
					if !strings.Contains(w.residentMarefiaPlan(e), "二代") || !strings.Contains(w.shinzoKnowledge(e, shinzoQuest).Next, "二代") {
						t.Error("missing generation hint")
					}
					m.TempNo = 401
					e.clearEvent(71)
				}
				now := w.now()
				w.now = func() time.Time { return now }
				w.chooseResidentIntent(e)
				bid := residentSelectedBid(p.resident.intent)
				if bid.Quest != petBlessingQuest || bid.blessing == nil {
					t.Errorf("not selected %+v", bid)
					return
				}
				copyPet := *target
				e.pets.Pets[2] = &copyPet
				if w.stepPetBlessing(e, bid) {
					t.Error("stale identity")
				}
				e.pets.Pets[2] = target
				copyMM := *m
				e.pets.Pets[1] = &copyMM
				if w.stepPetBlessing(e, bid) {
					t.Error("stale MM identity")
				}
				e.pets.Pets[1] = m
				old := m.TempNo
				if tc.trans == 0 {
					if old == 718 {
						m.TempNo = 401
					} else {
						m.TempNo = 718
					}
					if w.stepPetBlessing(e, bid) {
						t.Error("stale generation")
					}
					m.TempNo = old
				}
				p.resident.intent = residentIntent{Goal: "quest", Until: now.Add(time.Minute), Ranking: &[13]residentBid{{Goal: "quest", Quest: "dark-cave-upper"}}}
				crossed, woke := false, false
				for range 80 {
					if e.eventNow(71) {
						break
					}
					e.stepTokens = StepBurst
					w.stepAIActors(now, true, false, false)
					crossed = crossed || e.floor == spiritKingFloor && e.x == 32 && e.y == 47
					if crossed && tc.name == "wake-gate" && !woke {
						w.removeAIActor(p)
						e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
						if e == nil || e.pets.Pets[2] == target || p.resident.intent.Goal != "" || now.Before(p.resident.nextIntent) {
							t.Error("stale intent on wake")
							return
						}
						target = e.pets.Pets[2]
						woke = true
					}
					if crossed && tc.name == "reload-gate" {
						w.removeAIActor(p)
						return
					}
					now = now.Add(time.Second)
				}
				if !crossed || !e.eventNow(71) {
					t.Errorf("stalled %d %d,%d quest=%s plan=%s goal=%s", e.floor, e.x, e.y, residentSelectedBid(p.resident.intent).Quest, w.residentMarefiaPlan(e), p.goal)
					return
				}
				if !e.eventNow(71) || target.Trans != tc.trans+1 || target.Level != 1 || e.pets.Pets[1] != nil || e.char.Trans != 0 || w.stepPetBlessing(e, bid) {
					t.Errorf("bad exchange %v %d %d", e.eventNow(71), target.Trans, target.Level)
					return
				}
				w.removeAIActor(p)
			})
			if t.Failed() || w.Panics() != 0 || !w.Flush(8*time.Second) {
				t.Fatal("incomplete exchange")
			}
			next := New(g, db, slog.Default(), 1)
			defer close(next.saves)
			defer next.Flush(8 * time.Second)
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			p := next.aiActors.profiles[aiCompanionProfiles]
			e := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
			if tc.name == "reload-gate" {
				if e.floor != spiritKingFloor || e.x != 32 || e.y != 47 || p.resident.intent.Goal != "" || e.eventNow(71) {
					t.Fatal("bad gate snapshot", e.floor, e.x, e.y, p.resident.intent.Goal)
				}
				next.EnableAIResidentExpeditions()
				p.suspended = false
				now := next.now()
				next.now = func() time.Time { return now }
				for range 80 {
					if e.eventNow(71) {
						break
					}
					e.stepTokens = StepBurst
					next.stepAIActors(now, true, false, false)
					now = now.Add(time.Second)
				}
			}
			if !e.eventNow(71) || e.pets.Pets[1] != nil || e.pets.Pets[2] == nil || e.pets.Pets[2].Trans != tc.trans+1 || e.pets.Pets[2].Level != 1 {
				t.Fatal("lost on reload")
			}
		})
	}
}
