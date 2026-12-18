package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func TestResidentOptionalTrainingTicket(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, now, p := ledgerResident(t, w, "on")
		r := e.aiActor.resident
		e.char.Level, e.char.Gold = 120, 50000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv = &inventory{}
		p.Title, p.StartItem, p.Floor = "渔村-金暴洞练级", "金飞航空机票", e.floor
		p.Anchor = activities.Point{e.x, e.y}
		w.aiActors.scriptStarts = map[int][]residentScriptEntry{e.floor: {{program: p, anchor: p.Anchor, trial: true}}}
		r.training.latest = &residentTrainingScore{}
		w.observeResidentWorkLedger(e)
		l := r.workLedger
		key := "script:" + p.ID
		offer := func() *activities.Script {
			best, _ := w.residentScriptOffer(e, w.residentDecisionState(e))
			return best
		}
		if _, s := w.residentScriptPreparation(e, p); s == nil || s.Kind != shortfallItem || s.Item.Name != p.StartItem || !w.residentScriptReady(e, p) {
			t.Errorf("fixture: %v", s)
			return
		}
		for range 2 {
			if offer() != nil {
				t.Error("offered a trip without a ticket")
			}
			if b := l.block(key); b != nil {
				t.Errorf("scoring alone created a block with %d failures", b.Failures)
			}
			*now = now.Add(11 * time.Minute)
		}
		_, near := w.residentScriptContext(e)
		if len(near) != 1 || !strings.Contains(near[0].Step, p.StartItem) {
			t.Errorf("missing ticket hint: %+v", near)
		}
		if !strings.Contains(residentHistory(e), "脚本跳过") {
			t.Error("missing skip reason")
		}
		w.aiActors.adaptiveTraining = true
		e.char.Pool = poolString([]*Item{w.newItem(w.game.Items[20148])})
		stored, gold := e.char.Pool, e.char.Gold
		_, near = w.residentScriptContext(e)
		if len(near) != 1 || !strings.Contains(near[0].Step, "取回") || offer() != p {
			t.Errorf("stored ticket not offered: %+v", near)
		}
		if stored != e.char.Pool || gold != e.char.Gold || w.hasItem(e, 20148) {
			t.Error("inspection moved stock or spent money")
		}
		e.char.Pool = ""
		e.inv[data.EquipSlots] = w.newItem(w.game.Items[20148])
		if offer() != p {
			t.Error("newly acquired ticket did not reopen route")
		}
		_, near = w.residentScriptContext(e)
		if len(near) != 1 || near[0].Step != "" {
			t.Error("stale ticket hint")
		}
		e.inv[data.EquipSlots] = nil
		l.Entries = append(l.Entries, residentWorkEntry{Key: key, ID: 999, Tier: residentTierShort, Status: residentWorkPaused})
		if offer() != nil || l.block(key) == nil {
			t.Error("committed work must retain item recovery")
		}
	})
}
