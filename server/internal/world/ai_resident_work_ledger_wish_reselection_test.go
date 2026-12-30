package world

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
)

func TestResidentWishReselection615W(t *testing.T) {
	t.Run("reopen_real_gap_without_rewriting_old_rows", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			e.pets.Pets[0] = &Pet{Level: 120}
			l := w.ensureResidentWorkLedger(e)
			set := func(id string) {
				l.Wishes = []residentWish{{ID: id, Weight: 5}, {ID: "wealth", Weight: 50}, {ID: "rebirth", Weight: 45}}
				*clock = clock.Add(time.Minute)
				w.rebuildResidentWorkPlan(e, l, *clock)
			}
			step := "step:main_pet:主力宠练到 Lv.130"
			set("main_pet")
			originalLong := l.currentPlanLine(residentTierLong, "wish:main_pet").ID
			originalStep := l.currentPlanLine(residentTierMid, step).ID
			l.entry(originalStep).Failures = 3
			set("helper")
			oldLine := func(id int) *residentWorkEntry {
				if x := l.entry(id); x != nil {
					return x
				}
				for i := range l.WishHistory {
					if l.WishHistory[i].ID == id {
						return &l.WishHistory[i]
					}
				}
				return nil
			}
			if x := oldLine(originalStep); x == nil || x.Status != residentWorkDropped || x.Failures != 3 || x.Successes != 0 {
				t.Fatalf("replacing an unmet step must not finish it: %+v", x)
			}
			// A prior version mislabeled unchanged steps as done. Reload
			// must keep that historical row, but not mistake it for live work.
			oldLine(originalStep).Status = residentWorkDone
			raw, err := json.Marshal(l)
			if err != nil {
				t.Fatal(err)
			}
			l = &residentWorkLedger{}
			if err := json.Unmarshal(raw, l); err != nil {
				t.Fatal(err)
			}
			set("main_pet")
			x, y := l.currentPlanLine(residentTierLong, "wish:main_pet"), l.currentPlanLine(residentTierMid, step)
			if x == nil || y == nil || x.ID == originalLong || y.ID == originalStep || y.Parent != x.ID || y.Failures != 0 || y.Successes != 0 {
				t.Fatalf("expected fresh long and exactly one executable child, got %+v / %+v", x, y)
			}
			newID := y.ID
			set("main_pet")
			if n := slices.IndexFunc(l.Entries, func(x residentWorkEntry) bool {
				return x.Key == step && !residentWorkClosed(x.Status) && x.ID != newID
			}); n >= 0 || l.currentPlanLine(residentTierMid, step).ID != newID || oldLine(originalStep).Status != residentWorkDone {
				t.Fatal("rebuild duplicated the step or rewrote closed history")
			}
			e.pets.Pets[0].Level = 130
			set("main_pet")
			if y := oldLine(newID); y == nil || y.Status != residentWorkDone || l.currentPlanLine(residentTierMid, "step:main_pet:主力宠练到 Lv.140") == nil {
				t.Fatalf("real level advancement should finish the old step and open the next: %+v", y)
			}
			e.pets.Pets[0].Level = 140
			set("main_pet")
			if l.currentPlanLine(residentTierLong, "wish:main_pet") != nil || l.currentPlanLine(residentTierMid, "step:main_pet:主力宠练到 Lv.140") != nil {
				t.Fatal("a fulfilled wish must not retain an executable step")
			}
		})
	})

	t.Run("legacy_closed_rebirth_row_is_not_an_absent_goal", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			e.char.Trans, e.char.Level = 0, 140
			step := "step:rebirth:完成第 1 次转生"
			l := &residentWorkLedger{Life: e.char.ID, NextID: 3,
				Wishes: []residentWish{{ID: "rebirth", Weight: 5}, {ID: "main_pet", Weight: 95}},
				Entries: []residentWorkEntry{
					{ID: 1, Tier: residentTierLong, Key: "wish:rebirth", Status: residentWorkDropped},
					{ID: 2, Tier: residentTierMid, Key: step, Status: residentWorkDone, Parent: 1},
				}}
			e.aiActor.resident.workLedger = l
			w.rebuildResidentWorkPlan(e, l, *clock)
			parent, child := l.currentPlanLine(residentTierLong, "wish:rebirth"), l.currentPlanLine(residentTierMid, step)
			if parent == nil || child == nil || child.Parent != parent.ID || child.ID == 2 || e.char.Trans != 0 || l.entry(2).Status != residentWorkDone {
				t.Fatalf("native unmet stage needs a fresh child, not a reward or an overwritten row: %+v / %+v", parent, child)
			}
		})
	})

	t.Run("same_gap_across_cooldowns_and_reload_then_real_clearance", func(t *testing.T) {
		w, _, _ := setup(t)
		w.Do(func() {
			e, clock, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			r.disposition = residentDisposition{Style: "经商"}
			e.char.Gold = 10000
			e.pets.Pets[0] = &Pet{Level: 140}
			l := w.ensureResidentWorkLedger(e)
			l.Wishes = []residentWish{{ID: "wealth", Weight: 5, Low: 2, Last: -1}, {ID: "rebirth", Weight: 95, Last: -1}}
			w.rebuildResidentWorkPlan(e, l, *clock)
			l.add(residentWorkEntry{Tier: residentTierShort, Key: "wealth-bid", Wishes: []string{"wealth"}, Status: residentWorkWaiting, Touched: *clock}, nil)
			l.Blocked = []residentWorkBlock{{Key: "wealth-bid", Reason: residentBlockGold, NeedGold: 20000}}
			w.reviewResidentWorkLedger(e, l, *clock, "")
			if l.Wishes[0].ID == "wealth" || l.Wishes[0].ID == "main_pet" {
				t.Fatalf("expected a viable different wish: %+v", l.Wishes)
			}
			// Count and timer aren't evidence of a cleared gap. Neither is
			// partial income that leaves the purchase short.
			l.Blocked = nil
			raw, err := json.Marshal(l)
			if err != nil {
				t.Fatal(err)
			}
			l = &residentWorkLedger{}
			if err := json.Unmarshal(raw, l); err != nil {
				t.Fatal(err)
			}
			r.workLedger = l
			for _, gold := range []int{10000, 19999} {
				e.char.Gold = gold
				lowFirst(l)
				l.Wishes[0].Low = 2
				*clock = clock.Add(residentLedgerWishCooldown)
				w.reviewResidentWorkLedger(e, l, *clock, "")
				if id := l.Wishes[0].ID; id == "wealth" || id == "main_pet" {
					t.Fatalf("at %d, ineffective reselection: %s", gold, id)
				}
			}
			e.char.Gold = 20000
			lowFirst(l)
			l.Wishes[0].Low = 2
			*clock = clock.Add(residentLedgerWishCooldown)
			w.reviewResidentWorkLedger(e, l, *clock, "")
			if l.Wishes[0].ID != "wealth" {
				t.Fatalf("style should favor its now-viable wish: %+v", l.Wishes)
			}
			if e.char.Gold != 20000 || l.Resume != nil || len(l.ResumeNext) != 0 {
				t.Fatal("a recovered wish is not a purchase or an old resume")
			}
		})
	})
}
