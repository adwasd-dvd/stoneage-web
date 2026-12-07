package world

import (
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestPlayerAssistHeroPoleWaitsForDaylight(t *testing.T) {
	w, db, game := setup(t)
	n := findNPC(t, w, "ExChangeMan", "sainasu/event/nevent01_2")
	c, client := besideNPC(t, w, db, "hero-pole", n)
	id := int(c.ID)
	var now time.Time
	w.Do(func() {
		now = time.Unix(saEra+saDay*500/1024, 0)
		w.now = func() time.Time { return now }
		e := w.players[id]
		w.addItem(e.inv, w.newItem(game.Items[2569]))
		w.addItem(e.inv, w.newItem(game.Items[2572]))
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{
		ID: "quest:hero-kamei-pole", Action: "start", ConfirmItems: []int{2569, 2572},
	})
	w.Do(func() {
		e := w.players[id]
		w.tickPlayerAssistTasks()
		if e.assistTask == nil || e.assistTask.state != "running" || !w.hasItem(e, 2569) || !w.hasItem(e, 2572) || w.hasItem(e, 2432) {
			t.Error("night-time should preserve the materials and leave the task waiting")
		}
		now = time.Unix(saEra+saDay*800/1024, 0)
		w.tickPlayerAssistTasks()
		now = now.Add(time.Second)
		w.tickPlayerAssistTasks()
		if e.assistTask != nil || w.hasItem(e, 2569) || w.hasItem(e, 2572) || !w.hasItem(e, 2432) {
			t.Errorf("daytime NPC should exchange both materials for the fishing pole, %s", fmtMsgs(client.take()))
		}
	})
}

func TestResidentAssistHeroPoleUsesNativeRecipe(t *testing.T) {
	w, _, game := setup(t)
	n := findNPC(t, w, "ExChangeMan", "sainasu/event/nevent01_2")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		clock := w.now
		defer func() { w.now = clock }()
		now := time.Unix(saEra+saDay*500/1024, 0)
		w.now = func() time.Time { return now }
		e := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], n, 1)
		if e == nil {
			t.Error("cannot place resident beside the native maker")
			return
		}
		w.addItem(e.inv, w.newItem(game.Items[2569]))
		w.addItem(e.inv, w.newItem(game.Items[2572]))
		if w.startResidentActivityScript(e, &residentHeroKameiPoleScript, "hero-kamei-pole") {
			t.Error("a resident should wait for daylight before starting")
		}
		now = time.Unix(saEra+saDay*800/1024, 0)
		if !w.startResidentActivityScript(e, &residentHeroKameiPoleScript, "hero-kamei-pole") {
			t.Error("a prepared resident should start the native recipe during daytime")
			return
		}
		for range 10 {
			if e.aiActor.resident.script == nil {
				break
			}
			now = now.Add(time.Second)
			w.stepResidentScript(e)
		}
		if !w.hasItem(e, 2432) || w.hasItem(e, 2569) || w.hasItem(e, 2572) {
			t.Error("the resident should receive the pole and spend both materials")
		}
	})
}
