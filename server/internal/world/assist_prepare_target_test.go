package world

import (
	"sa/server/internal/activities"
	"testing"
)

func TestPrepareHekisei(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "prep-cave", 2000, 91, 90)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 90
		e.char.Gold = 100000
		e.setEventDone(4)
		for _, p := range caveCampaignPlans[:3] {
			e.setEventDone(p.Event)
		}
		for _, id := range []int{0, 13045, 13065} {
			e.inv = &inventory{}
			if id != 0 {
				w.addItem(e.inv, w.newItem(g.Items[id]))
			}
			for _, with := range []bool{false, true} {
				if with {
					for _, d := range g.Items {
						if playerFeatherFits(e, d, 3400) {
							w.addItem(e.inv, w.newItem(d))
							break
						}
					}
				}
				entry := w.playerCaveCampaignEntry(e)
				w.describeEntryGaps(e, &entry)
				t.Log(id, with, entry.Purpose, entry.Reason, entry.Gaps, entry.FillItems, w.contractItemCount(e, activities.ContractItem{Name: "feather:5000"}))
			}
		}
	})
}
