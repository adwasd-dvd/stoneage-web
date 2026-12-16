package world

import (
	"strings"
	"testing"
)

// Use the shipped event definitions. Give the pets directly to isolate the
// last hand-in from capture, travel and training.
func TestClassicPetHandInReload(t *testing.T) {
	for _, tc := range []struct {
		name, key            string
		floor, template, min int
		named                bool
	}{
		{"doctor", "sainasu/event/event15_1", 11006, 191, 30, false},
		{"tiger", "jaruga/event/kikukuev", 3412, 524, 15, false},
		{"named", "jaruga/event/kikukuev", 3412, 524, 15, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, g := setup(t)
			n := findNPC(t, w, "ExChangeMan", tc.key)
			if n.floor != tc.floor {
				t.Fatalf("wrong floor %d", n.floor)
			}
			c, cl := besideNPC(t, w, db, "classic"+tc.name, n)
			id := int(c.ID)
			doctor := tc.template == 191
			exChar(w, id, func(p *entity) {
				p.char.Level = 95
				if doctor {
					p.setEventDone(15)
				}
			})
			// Take the request in-game before introducing eligible pets.
			request, _ := exTalk(w, cl, id, n)
			if request == nil {
				t.Fatal("missing request")
			}
			exFinish(w, cl, id, n, request)
			exChar(w, id, func(p *entity) {
				if doctor && !p.eventNow(16) || !doctor && w.countItem(p, 2456) != 1 {
					t.Errorf("request not accepted: %s", request.Text)
				}
			})
			en := enemyOfTemp(t, g, tc.template)
			for i := 0; i < 3; i++ {
				slot := givePet(t, w, id, en, tc.min-1+i)
				if tc.named && i == 1 {
					w.PetRename(id, slot, "加特力奴")
				}
			}
			cl.take()
			check := func(settled bool) {
				t.Helper()
				exChar(w, id, func(p *entity) {
					var below, eligible, received int
					for _, pet := range p.pets.Pets {
						if pet == nil {
							continue
						}
						switch {
						case pet.TempNo == tc.template && pet.Level == tc.min-1:
							below++
						case pet.TempNo == tc.template && pet.Level >= tc.min:
							eligible++
							if settled && (pet.Level != tc.min+1 || pet.FreeName != "") {
								t.Errorf("wrong pet retained after hand-in: level=%d name=%q", pet.Level, pet.FreeName)
							}
						case doctor && pet.EnemyID == 95:
							received++
						default:
							t.Errorf("unexpected pet %d", pet.TempNo)
						}
					}
					want := 2
					if settled {
						want = 0
						if doctor || tc.named {
							want = 1
						}
					}
					if below != 1 || eligible != want {
						t.Errorf("settled=%v below=%d eligible=%d want=%d", settled, below, eligible, want)
					}
					if doctor {
						if !p.eventDone(15) || p.eventNow(16) == settled || p.eventDone(16) != settled || received != boolInt(settled) {
							t.Errorf("doctor settled=%v now=%v done=%v reward=%d", settled, p.eventNow(16), p.eventDone(16), received)
						}
					} else {
						var random int
						for i := 2451; i <= 2454; i++ {
							random += w.countItem(p, i)
						}
						if w.countItem(p, 2456) != boolInt(!settled) || w.countItem(p, 2455) != boolInt(settled && !tc.named) || random != boolInt(settled && tc.named) {
							t.Errorf("tiger settled=%v request=%d fixed=%d random=%d", settled, w.countItem(p, 2456), w.countItem(p, 2455), random)
						}
					}
				})
			}
			// No autonomous plan has designated a pet. Even a single
			// matching pet must not authorize a resident hand-in.
			exChar(w, id, func(p *entity) {
				p.aiActor = &aiActorProfile{resident: &aiResident{}}
				result := p.captureResidentNPC()
				w.exTypeCheck(p, n, "")
				p.residentNPC = nil
				p.aiActor = nil
				if result.refused == "" {
					t.Error("resident accepted an unplanned pet hand-in")
				}
			})
			check(false)
			offer, _ := exTalk(w, cl, id, n)
			count := "交出以下 1 只"
			if !tc.named && !doctor {
				count = "交出以下 2 只"
			}
			if offer == nil || !strings.Contains(offer.Text, count) {
				t.Fatalf("unexpected offer %+v", offer)
			}
			exReply(w, cl, id, n, offer, BtnNo)
			check(false)
			offer, _ = exTalk(w, cl, id, n)
			if offer == nil {
				t.Fatal("missing retry")
			}
			thanks, _ := exReply(w, cl, id, n, offer, BtnYes)
			if thanks == nil {
				t.Fatal("missing confirmation")
			}
			exReply(w, cl, id, n, thanks, BtnOK)
			check(true)
			exReply(w, cl, id, n, thanks, BtnOK)
			check(true)
			<-w.Leave(id, cl)
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			check(true)
		})
	}
}
