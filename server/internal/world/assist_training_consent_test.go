package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestTrainingEarlyOfferRound(t *testing.T) {
	now := time.Unix(100, 0)
	offer := func() trainingEarlyOffers {
		return trainingEarlyOffers{until: now.Add(trainingEarlyOfferLifetime), ids: map[string]string{"a": "a-first", "b": "b-first"}}
	}
	for _, tc := range []struct {
		name, script, id string
		at               time.Time
		set              func() trainingEarlyOffers
		want             bool
	}{
		{"first", "a", "a-first", now, offer, true},
		{"last instant", "a", "a-first", now.Add(trainingEarlyOfferLifetime - time.Nanosecond), offer, true},
		{"expired", "a", "a-first", now.Add(trainingEarlyOfferLifetime), offer, false},
		{"wrong script", "b", "a-first", now, offer, false},
		{"missing", "a", "", now, offer, false},
		{"stop or reconnect", "a", "a-first", now, func() trainingEarlyOffers { return trainingEarlyOffers{} }, false},
		{"previous round", "a", "a-first", now, func() trainingEarlyOffers {
			o := offer()
			o.ids["a"] = "a-second"
			return o
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := tc.set()
			if got := o.take(tc.at, tc.script, tc.id); got != tc.want {
				t.Fatalf("take = %t, want %t", got, tc.want)
			}
			if o.take(now, "a", "a-first") || o.take(now, "b", "b-first") || o.ids != nil || !o.until.IsZero() {
				t.Fatal("a start attempt must consume the entire catalog round")
			}
		})
	}
}

func catalogTrainingEarlyID(t *testing.T, w *World, id int, cl *fakeClient, script string) string {
	t.Helper()
	cl.take()
	w.AssistCatalog(id)
	w.Do(func() {})
	for _, m := range cl.take() {
		if catalog, ok := m.(*proto.AssistCatalog); ok {
			for _, s := range catalog.Scripts {
				if s.ID == script && s.EarlyFieldRecoveryID != "" {
					return s.EarlyFieldRecoveryID
				}
			}
		}
	}
	t.Fatal("catalog did not offer early field recovery for the test route")
	return ""
}

// Exercise the existing Catalog/TaskControl boundary rather than constructing
// early consent directly on a task. Native recovery itself is tested separately.
func TestHumanTrainingEarlyConsentLifecycle(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	stop := trainingTransportStops[3]
	c := newChar(t, db, "training-early-consent", stop.floor, stop.x, stop.y)
	c.Hometown, c.Elder, c.Level, c.Charm, c.Gold = 1, -1, 20, 100, 6000
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	t.Cleanup(func() { <-w.Leave(id, cl) })
	cfg := proto.AssistConfig{StwField: true, HealHP: 65, Spirits: true, KeepMP: 25, StwMP: 30}
	w.ConfigureAssist(id, cfg)
	const scriptA, scriptB = trainingCampaignID, "fishing-training-zone-72"
	requested := func(script, token string) proto.AssistTaskControl {
		return proto.AssistTaskControl{ID: script, Action: "start", EarlyFieldRecovery: true, EarlyFieldRecoveryID: token}
	}
	check := func(cmd proto.AssistTaskControl, started, early bool) {
		t.Helper()
		cl.take()
		w.AssistTaskControl(id, cmd)
		w.Do(func() {
			task := w.players[id].assistTask
			if (task != nil) != started {
				t.Errorf("%s start=%t, want %t", cmd.Action, task != nil, started)
			}
			if task != nil && (task.training == nil || task.training.earlyFieldRecovery != early || task.start.EarlyFieldRecovery || task.start.EarlyFieldRecoveryID != "") {
				t.Error("missing, inferred or persistable training consent")
			}
		})
		if cmd.Action == "start" && cmd.EarlyFieldRecovery && !started {
			for _, m := range cl.take() {
				if s, ok := m.(*proto.AssistTaskStatus); ok && s.State == "stopped" && strings.Contains(s.Detail, "确认") {
					return
				}
			}
			t.Error("invalid or replayed consent lacks an explicit rejection")
		}
	}
	stopCmd := proto.AssistTaskControl{Action: "stop"}
	first := requested(scriptA, catalogTrainingEarlyID(t, w, id, cl, scriptA))
	check(first, true, true)
	check(first, true, true) // double click doesn't reacquire
	check(stopCmd, false, false)
	check(first, false, false) // old frame cannot reopen a stopped task
	check(requested(scriptA, ""), false, false)
	oldA := requested(scriptA, catalogTrainingEarlyID(t, w, id, cl, scriptA))
	newB := requested(scriptB, catalogTrainingEarlyID(t, w, id, cl, scriptB))
	check(newB, true, true)
	check(stopCmd, false, false)
	check(oldA, false, false) // A → B → old A
	wrong := catalogTrainingEarlyID(t, w, id, cl, scriptA)
	check(requested(scriptB, wrong), false, false)
	check(requested(scriptA, wrong), false, false) // wrong binding spent its round
	issued := catalogTrainingEarlyID(t, w, id, cl, scriptA)
	check(stopCmd, false, false)
	check(requested(scriptA, issued), false, false) // stop invalidates even before start
	check(proto.AssistTaskControl{ID: scriptA, Action: "start", ConfirmGold: true, GoldLimit: 1500}, true, false)
	check(first, true, false) // an active default task cannot be upgraded
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: scriptA, Action: "pause"})
	resume := first
	resume.Action = "resume"
	check(resume, true, false)
	check(stopCmd, false, false)
	fresh := requested(scriptA, catalogTrainingEarlyID(t, w, id, cl, scriptA))
	check(fresh, true, true)
	cfg.HealHP = 70
	w.ConfigureAssist(id, cfg)
	check(resume, true, false) // editing the covered policy revokes early consent
	check(stopCmd, false, false)
	beforeReconnect := requested(scriptA, catalogTrainingEarlyID(t, w, id, cl, scriptA))
	<-w.Leave(id, cl)
	w.Enter(c, cl)
	w.ConfigureAssist(id, cfg)
	check(beforeReconnect, false, false)
}
