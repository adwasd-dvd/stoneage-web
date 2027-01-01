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
		checkedWishWorld615W(t, w, func() {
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
		checkedWishWorld615W(t, w, func() {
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
			if old := l.find(residentTierLong, "wish:rebirth"); old == nil || old.ID != 1 || !residentWorkClosed(old.Status) {
				t.Errorf("fixture must retain the earlier closed row, got %+v", old)
			}
			if !l.residentLedgerPlanWishAllowed("rebirth") {
				t.Error("planner rejected the fresh active wish behind the historical row")
			}
			l.planner.wish = "main_pet"
			l.Wishes[0].Weight, l.Wishes[1].Weight = 95, 5
			if got := l.residentLedgerPlanPreferredWish(); got != "rebirth" {
				t.Errorf("planner preferred %q instead of the recovered higher-weight wish", got)
			}
		})
	})

	t.Run("same_gap_across_cooldowns_and_reload_then_real_clearance", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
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

	t.Run("planner_only_closed_rows_do_not_offer_wish", func(t *testing.T) {
		key := "wish:rebirth"
		closed := residentWorkEntry{Tier: residentTierLong, Key: key, Status: residentWorkDropped}
		l := &residentWorkLedger{Wishes: []residentWish{{ID: "rebirth", Weight: 100}}}
		if !l.residentLedgerPlanWishAllowed("rebirth") {
			t.Error("an unseen wish should keep the pre-plan fallback")
		}
		l.Entries = []residentWorkEntry{closed}
		if l.residentLedgerPlanWishAllowed("rebirth") {
			t.Error("a closed-only legacy row must not be offered")
		}
		l.Entries, l.WishHistory = nil, []residentWorkEntry{closed}
		if l.residentLedgerPlanWishAllowed("rebirth") {
			t.Error("a closed-only archive must not be offered")
		}
	})

	t.Run("planner_blocks_achieved_even_after_row_archived", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
			e, clock, _ := ledgerResident(t, w, "on")
			e.char.Gold = 500000
			l := w.ensureResidentWorkLedger(e)
			l.Wishes = []residentWish{{ID: "wealth", Weight: 95}, {ID: "rebirth", Weight: 5}}
			w.rebuildResidentWorkPlan(e, l, *clock)
			x := l.find(residentTierLong, "wish:wealth")
			if x == nil || x.Status != residentWorkDone {
				t.Errorf("fixture did not record an achieved wish: %+v", x)
				return
			}
			if l.residentLedgerPlanWishAllowed("wealth") {
				t.Error("planner offered an already achieved wish")
			}
			l.WishHistory = append(l.WishHistory, *x)
			l.Entries = slices.DeleteFunc(l.Entries, func(x residentWorkEntry) bool { return x.Key == "wish:wealth" })
			w.rebuildResidentWorkPlan(e, l, *clock)
			if l.find(residentTierLong, "wish:wealth") != nil || l.residentLedgerPlanWishAllowed("wealth") {
				t.Error("archiving a fulfilled row must not make it executable")
			}
		})
	})

	t.Run("autonomous_main_quest_reselects_in_new_transmigration_cycle", func(t *testing.T) {
		w, _, _ := setup(t)
		checkedWishWorld615W(t, w, func() {
			e, clock, _ := ledgerResident(t, w, "on")
			r := e.aiActor.resident
			r.disposition = residentDisposition{Style: "做任务"}
			e.char.Level, e.char.Trans, e.char.Gold = 139, 0, 12000
			e.char.EndEvents = ""
			for i, q := range residentLedgerQuestEvents {
				if i < len(residentLedgerQuestEvents)-1 {
					e.setEventDone(q.event)
				}
			}
			l := &residentWorkLedger{Life: e.char.ID, NextID: 1,
				Wishes: []residentWish{{ID: "quests", Weight: 5, Low: 1, Last: -1}, {ID: "rebirth", Weight: 95, Last: -1}}}
			r.workLedger = l
			w.rebuildResidentWorkPlan(e, l, *clock)
			w.reviewResidentWorkLedger(e, l, *clock, "")
			if d, ok := l.WishDeferred["quests"]; !ok || d.Progress != 5.0/6.0 || l.wishWeight("quests") != 0 {
				t.Errorf("fixture did not autonomously set aside 5/6 quest progress: %+v / %+v", d, l.Wishes)
				return
			}
			raw, err := json.Marshal(l)
			if err != nil {
				t.Error(err)
				return
			}
			l = &residentWorkLedger{}
			if err := json.Unmarshal(raw, l); err != nil {
				t.Error(err)
				return
			}
			r.workLedger = l
			review := func() {
				lowFirst(l)
				l.Wishes[0].Low, l.Wishes[0].Last = 1, -1
				*clock = clock.Add(residentLedgerWishCooldown)
				w.reviewResidentWorkLedger(e, l, *clock, "")
			}
			review()
			if l.wishWeight("quests") != 0 {
				t.Error("identical quest progress in the same incarnation must not trigger reselection")
			}
			e.char.Trans, e.char.Level = 1, 1
			w.transFlags(e)
			if residentLedgerQuestsDone(e) != 0 || e.char.ID != l.Life {
				t.Error("fixture expected real flag reset without changing the resident's life ID")
				return
			}
			// Old deferrals lack the cycle; a known next cycle cannot waive
			// a specific unresolved resource gap either.
			d := l.WishDeferred["quests"]
			var legacy residentWishDeferral
			if err := json.Unmarshal([]byte(`{"progress":0.8333333333333334}`), &legacy); err != nil {
				t.Error(err)
				return
			}
			quest := *residentWishTemplateByID("quests")
			l.WishDeferred["quests"] = legacy
			if w.residentWishReeligible(e, l, quest) {
				t.Error("an unstamped deferral cannot prove a new quest cycle")
			}
			blocked := d
			blocked.Gaps = []residentWishGap{{Reason: residentBlockGold, Gold: 12001}}
			l.WishDeferred["quests"] = blocked
			if w.residentWishReeligible(e, l, quest) {
				t.Error("a new quest cycle cannot waive a real unpaid resource gap")
			}
			l.WishDeferred["quests"] = d
			review()
			x := l.currentPlanLine(residentTierLong, "wish:quests")
			y := l.currentPlanLine(residentTierMid, "step:quests:完成成人礼")
			if l.Wishes[0].ID != "quests" || x == nil || y == nil || y.Parent != x.ID || !l.residentLedgerPlanWishAllowed("quests") {
				t.Errorf("new cycle should autonomously pick quests and install its first step: %+v / %+v / %+v", l.Wishes, x, y)
			}
			if e.char.Gold != 12000 || l.Resume != nil || len(l.ResumeNext) != 0 {
				t.Error("reselection must not charge gold or revive a previous cursor")
			}
		})
	})
}
