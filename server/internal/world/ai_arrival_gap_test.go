package world

import (
	"sa/server/internal/activities"
	"testing"
	"time"
)

func TestArrivalGapBid(t *testing.T) {
	t.Run("existing", func(t *testing.T) { checkArrivalGap(t, true) })
	t.Run("first", func(t *testing.T) { checkArrivalGap(t, false) })
}
func checkArrivalGap(t *testing.T, existing bool) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, parent := ledgerResident(t, w, "on")
		w.Rules.DropRate = 1
		prepareSharedAssistResident(w, e)
		e.noenemy = 0
		e.char.Level, e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 100, 600, 600, 600, 300
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(4)
		w.observeResidentWorkLedger(e)
		p := &activities.Script{ID: "s2-1407b3e16c6e", Title: "金线藻", Category: "素材", Floor: e.floor, Anchor: activities.Point{e.x, e.y}, Code: [][]string{{"end"}}}
		w.aiActors.scripts[p.ID] = p
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: p.Anchor, trial: true}}}
		if existing {
			w.startResidentScript(e, parent)
			w.observeResidentWorkLedger(e)
			w.finishResidentScript(e, "先处理补给或队伍活动", false)
			*now = now.Add(5 * time.Minute)
		}
		key := "script:" + parent.ID
		parent.RequiredItems = []int{1575}
		gaps := w.scriptShortfalls(e, parent)
		for i := range gaps {
			if gaps[i].Kind == shortfallItem {
				w.noteResidentScriptSkip(e, parent, &gaps[i])
				break
			}
		}
		b := e.aiActor.resident.workLedger.block(key)
		if b == nil {
			t.Error("missing block")
			return
		}
		reject := func(why string) {
			if got := w.arrivalGapBid(e, b); got.Goal != "" {
				t.Error(why, got)
			}
		}
		b.NeedItem.ID = 11899
		reject("other item on same tile")
		b.NeedItem.ID = 1575
		b.checkpoint = &residentItemCheckpoint{}
		reject("location-bound checkpoint")
		b.checkpoint = nil
		b.Key = "script:" + p.ID
		reject("recursive filler")
		b.Key = key
		start := w.aiActors.scriptStarts[e.floor][0].anchor
		w.aiActors.scriptStarts[e.floor][0].anchor = activities.Point{e.x + 51, e.y}
		reject("unreachable")
		w.aiActors.scriptStarts[e.floor][0].anchor = start
		for i := range e.inv {
			e.inv[i] = &Item{ID: 1575}
		}
		reject("owned")
		for i := range e.inv {
			e.inv[i] = &Item{ID: 2469}
		}
		reject("no room")
		e.inv = &inventory{}
		if got := w.arrivalGapBid(e, b); got.Script != p.ID {
			t.Errorf("missing exact offer %+v ready=%v reason=%s", got, w.residentScriptReady(e, p), w.arrivalDeparture(e, p))
			return
		}
		l := e.aiActor.resident.workLedger
		w.observeResidentWorkLedger(e)
		b = l.block(key)
		if b == nil || b.Filler == nil || b.Filler.Bid.Script != p.ID {
			t.Error("no filler")
			return
		}
		var brain AIActorBrain
		brain.LoadMaterialGuide(w.game)
		w.aiActors.brain = &brain
		if ref := w.materialForGap(e, b); ref == nil || ref.Assigned != p.ID || ref.ID != 1575 {
			t.Fatalf("native filler missing from material guide: %+v", ref)
		}
		e.inv[len(e.inv)-1] = &Item{ID: 1575}
		if !w.residentWorkGapClosed(e, b) {
			t.Error("target did not close gap")
		}
		w.observeResidentWorkLedger(e)
		if l.block(key) != nil || l.Resume == nil || l.Resume.Key != key || residentSelectedBid(e.aiActor.resident.intent).Script != parent.ID {
			t.Errorf("missing return to original task, resume=%+v", l.Resume)
		}
	})
}
