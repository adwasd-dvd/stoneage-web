package world

import (
	"strconv"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestPendingFreightLife(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableResidentPacing()
		p := w.aiActors.profiles[aiCompanionProfiles]
		r := p.resident
		r.circuit = &fishingCircuit
		// Restore a server-start snapshot. A voluntary logout would discard
		// the wares and is deliberately prohibited by residentCanPause.
		p.char.Floor, p.char.X, p.char.Y = 1011, 13, 12
		e := &entity{floor: 1011, x: 13, y: 12, aiActor: p, inv: &inventory{}}
		now := time.Unix(saEra+3700, 0)
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		p.char.Level, p.char.Gold, p.char.HP, p.char.MP = 65, 600000, -1, 100
		for i := range 10 {
			e.inv[data.EquipSlots+i] = w.newItem(w.game.Items[2405])
		}
		r.freightAccount = residentFreightAccount{Cargo: 2405, Units: 10, Deposit: 80, Started: now.Add(-time.Hour).UnixNano()}
		r.livelihood = &residentLivelihood{Generation: 1, Started: now.Add(-7 * 24 * time.Hour), Reincarnate: &residentReincarnation{Cause: "末尾淘汰", At: now.Add(-time.Hour)}}
		if len(w.aiResidentPath(e, samugirFreight.out)) != 0 {
			t.Error("fixture no longer isolated")
			return
		}
		p.char.Items = e.inv.String()
		w.startAIResident(p)
		e = p.entity
		if e == nil || e.floor != 1011 || len(w.aiResidentPath(e, samugirFreight.out)) == 0 || w.countItem(e, 2405) != 10 || r.freightAccount.Deposit != 80 || e.char.Gold != 600000 {
			if e == nil {
				t.Errorf("no spawn saved=%d %d %d", p.char.Floor, p.char.X, p.char.Y)
			} else {
				t.Errorf("entry %d (%d,%d) path=%v count=%d deposit=%d gold=%d", e.floor, e.x, e.y, w.aiResidentPath(e, samugirFreight.out), w.countItem(e, 2405), r.freightAccount.Deposit, e.char.Gold)
			}
			return
		}
		if w.residentCanPause(p) {
			t.Error("would lose cargo on logout")
		}
		e.noenemy = 1 << 30
		if _, n := w.residentFreightOffer(e, w.freightClerk(&samugirFreight), &fishingFreight); n != 0 {
			t.Error("offered new business")
		}

		_, good, margin := w.residentFreightQuote(w.freightClerk(&samugirFreight), &fishingFreight)
		delivered := false
		for i := 0; i < 900+saDay/2; i++ {
			now = now.Add(2 * time.Second)
			e.stepTokens = StepBurst
			w.stepAIResident(e)
			if !residentHasFreight(e) && !delivered {
				if e.floor != fishingFreight.floor || e.char.Gold != 600000+10*(good.price+margin) || r.freightAccount.Cargo != 0 {
					t.Errorf("invalid settlement floor=%d gold=%d", e.floor, e.char.Gold)
				}
				delivered = true
			}
			if p.resident != r {
				break
			}
		}
		if !delivered || p.resident == r || p.resident.livelihood.Generation != 2 || residentHasFreight(e) {
			t.Errorf("failed at %d (%d,%d) goal=%s cargo=%d", e.floor, e.x, e.y, p.goal, w.countItem(e, 2405))
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestPendingFreightAdmission(t *testing.T) {
	withAdmissionRoster(func(w *World) {
		pinned := &aiActorProfile{key: "priority", resident: &aiResident{}}
		w.aiActors.profiles = append(w.aiActors.profiles, pinned)
		for range 15 {
			w.aiActors.profiles = append(w.aiActors.profiles, &aiActorProfile{resident: &aiResident{}})
		}
		lender := w.aiActors.profiles[len(w.aiActors.profiles)-1]
		lender.key = "lender"
		wait := &aiActorProfile{key: "borrower", suspended: true, resident: &aiResident{livelihood: &residentLivelihood{Reincarnate: &residentReincarnation{}}}}
		w.aiActors.profiles = append(w.aiActors.profiles, wait)
		wait.resident.credit = residentCredit{Lender: lender.key, Principal: 30}
		w.EnableResidentPacing(pinned.key)
		for range 3 {
			total, paused := w.adjustResidentAdmission()
			if wait.suspended || pinned.suspended || lender.suspended || total-paused != 16 {
				t.Error("lost priority or exceeded cap")
			}
		}
		wait.resident.livelihood.Reincarnate = nil
		wait.suspended = true
		for _, a := range w.aiActors.profiles {
			if a != wait {
				a.suspended = false
			}
		}
		w.adjustResidentAdmission()
		if !wait.suspended {
			t.Error("successor retained priority")
		}
	})
}

func TestPendingFreightAdmissionSaturated(t *testing.T) {
	withAdmissionRoster(func(w *World) {
		clock, now := w.now, time.Unix(0, 0)
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		var borrowers, lenders []*aiActorProfile
		for i := range 16 {
			key := "lender" + strconv.Itoa(i)
			borrowers = append(borrowers, &aiActorProfile{key: "borrower" + strconv.Itoa(i), resident: &aiResident{credit: residentCredit{Lender: key, Principal: 40}, livelihood: &residentLivelihood{Reincarnate: &residentReincarnation{}}}})
			lenders = append(lenders, &aiActorProfile{key: key, suspended: true, resident: &aiResident{}})
		}
		w.aiActors.profiles = append(w.aiActors.profiles, borrowers...)
		w.aiActors.profiles = append(w.aiActors.profiles, lenders...)
		w.EnableResidentPacing()
		for range 3 {
			total, paused := w.adjustResidentAdmission()
			if total-paused != 16 {
				t.Error("wrong cap")
			}
			for i, b := range borrowers {
				if b.suspended != lenders[i].suspended || b.suspended != (i >= 8) {
					t.Error("split or unstable loan pair")
					return
				}
			}
		}
		// One pinned resident leaves 15 seats. Even without repayments
		// every pair must get a simultaneous turn without exceeding the cap.
		pinned := &aiActorProfile{key: "pinned", resident: &aiResident{}}
		w.aiActors.profiles = append(w.aiActors.profiles, pinned)
		w.residentPace.admissionPriority = map[string]int{"pinned": 1}
		served := map[int]bool{}
		for range 16 {
			total, paused := w.adjustResidentAdmission()
			if total-paused != 16 || pinned.suspended {
				t.Error("lost pin or changed cap")
			}
			for i, b := range borrowers {
				if !b.suspended && !lenders[i].suspended {
					served[i] = true
				}
			}
			now = now.Add(residentAdmissionGrowCooldown)
		}
		if len(served) != 16 {
			t.Errorf("only %d pairs had an opportunity", len(served))
		}
	})
}

// Both shops have a walkable island behind the service counter. A player
// standing on the default exit must not strand a loaded courier or force
// an otherwise valid saved position to change.
func TestPendingFreightCounterDoors(t *testing.T) {
	for _, tc := range []struct {
		name       string
		shop, dest *residentFreightStop
		x, y       int
		trapped    bool
	}{
		{"samugir island", &samugirFreight, &fishingFreight, 13, 12, true},
		{"samugir customer", &samugirFreight, &fishingFreight, 13, 15, false},
		{"fishing island", &fishingFreight, &samugirFreight, 18, 17, true},
		{"fishing customer", &fishingFreight, &samugirFreight, 16, 18, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			c := newChar(t, db, "visitor", tc.shop.floor, tc.shop.out.x, tc.shop.out.y)
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				p := w.aiActors.profiles[aiCompanionProfiles]
				p.resident.circuit = tc.dest.circuit
				p.char.Floor, p.char.X, p.char.Y = tc.shop.floor, tc.x, tc.y
				inv := &inventory{}
				inv[data.EquipSlots] = w.newItem(w.game.Items[tc.dest.cargo])
				p.char.Items = inv.String()
				visitor := w.players[int(c.ID)]
				if visitor == nil || visitor.floor != tc.shop.floor || !tc.shop.out.reached(visitor.x, visitor.y) {
					t.Error("default exit not occupied")
					return
				}
				w.startAIResident(p)
				e := p.entity
				if e == nil || e.floor != tc.shop.floor || tc.trapped == (e.x == tc.x && e.y == tc.y) {
					t.Error("wrong placement")
					return
				}
				if len(w.aiResidentPath(e, tc.shop.out)) != 0 {
					t.Error("occupied door offered")
					return
				}
				clock := w.now
				now := time.Unix(saEra+3700, 0)
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				for i := 0; i < 20 && e.floor == tc.shop.floor; i++ {
					now = now.Add(2 * time.Second)
					e.stepTokens = StepBurst
					w.residentDeliveryStep(e)
				}
				if e.floor != tc.shop.circuit.villageFloor || w.countItem(e, tc.dest.cargo) != 1 || visitor.floor != tc.shop.floor || !tc.shop.out.reached(visitor.x, visitor.y) {
					t.Errorf("exit failed at %d (%d,%d)", e.floor, e.x, e.y)
				}
			})
			if w.Panics() != 0 {
				t.Fatal("world panic")
			}
		})
	}
}
