package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestJiajiaResidentRetreatPublishesReplayablePublicApproach(t *testing.T) {
	w, db, game := setup(t)
	var route learnedAssistRoute
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		door := residentJiajiaCrystalDoor
		startFloor := jiajiaFreightCircuit.villageFloor
		resident := w.placeAIActor(p, startFloor, door.x+1, door.y)
		resident.char.Level, resident.char.HP, resident.noenemy = 55, -1, 1
		resident.setEventDone(28)
		resident.setEventNow(31)
		resident.inv[data.EquipSlots] = w.newItem(game.Items[2517])
		resident.inv[data.EquipSlots+1] = w.newItem(game.Items[2422])
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		resident.stepTokens = 2
		if !w.startResidentJiajiaCrystalRetreat(resident) {
			t.Error("must use the public retreat with a protected crystal and a native return pass")
			return
		}
		for range 480 {
			now = now.Add(time.Second)
			resident.stepTokens = 2
			p.nextStep, p.pacedStep = now, now
			w.stepResidentJiajiaCrystalRetreat(resident)
			for _, entry := range w.learnedJourneys {
				if entry.Source == jiajiaCavernApproachSource {
					route = entry
					break
				}
			}
			if route.ID != "" {
				break
			}
		}
		if route.ID == "" || !validJiajiaCavernApproach(route.Trace) || !w.validAssistJourney(route.Trace) {
			t.Error("expected a witnessed, continuous approach from the actual village gate")
			return
		}
		for i, move := range route.Trace {
			if move.To.Floor == 200 && move.From.Floor == startFloor {
				if validJiajiaCavernApproach(route.Trace[i+1:]) {
					t.Error("a resumed trace beyond the village gate must not replace the witnessed village approach")
				}
				break
			}
		}
		if !resident.eventNow(31) || !w.hasItem(resident, 2517) {
			t.Error("resident lost the active crystal quest")
		}
		w.removeAIActor(p)
	})
	if t.Failed() {
		return
	}

	ready := make(chan struct{})
	w.Do(func() { w.saves <- func() { close(ready) } })
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("the shared route was not saved")
	}
	w.Do(func() {
		clear(w.learnedJourneys)
		w.LoadAssistJourneys(1)
		if _, present := w.learnedJourneys[route.ID]; !present {
			t.Error("the shared route must survive catalog reload")
		}
	})
	start, finish := route.Trace[0].From, route.Trace[len(route.Trace)-1].To
	character := newChar(t, db, "jiajia-approach-replay", start.Floor, start.X, start.Y)
	client := &fakeClient{}
	w.Enter(character, client)
	id := int(character.ID)
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route.ID, Action: "start"})
	if status, ok := find[*proto.AssistTaskStatus](client.take()); !ok ||
		status.State != "stopped" || !strings.Contains(status.Detail, "通行证") {
		t.Fatal("the public assistant should surface the original passage condition")
	}
	w.Do(func() {
		player := w.players[id]
		player.inv[data.EquipSlots] = w.newItem(game.Items[2422])
		player.inv[data.EquipSlots+1] = w.newItem(game.Items[2517])
		player.setEventNow(31)
		player.noenemy = 1
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route.ID, Action: "start"})
	w.Do(func() {
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		player := w.players[id]
		for range len(route.Trace) + 5 {
			if player.assistTask == nil {
				break
			}
			now = now.Add(time.Second)
			player.stepTokens = 2
			w.tickPlayerAssistTasks()
		}
		if (assistRoutePoint{player.floor, player.x, player.y}) != finish || player.assistTask != nil ||
			!w.hasItem(player, 2422) || !w.hasItem(player, 2517) || !player.eventNow(31) {
			t.Error("public replay must reach the witnessed endpoint with both original items and the active quest")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("the shared approach replay panicked")
	}
}
