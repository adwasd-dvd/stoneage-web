package world

import (
	"os"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestImportedFlightWithHeldFeathers(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the reviewed ASSA import library")
	}
	const route = "assa-58506317abd9" // Fishing village to floor 5000.
	for _, tc := range []struct {
		name            string
		resident, party bool
		ticket          int
	}{
		{"player-single", false, false, 13065},
		{"player-group", false, false, 13045},
		{"party", false, true, 13045},
		{"resident-single", true, false, 13065},
		{"resident-group", true, false, 13045},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			client := &fakeClient{}
			t.Cleanup(func() {
				if n := w.Panics(); n != 0 {
					t.Errorf("world panics: %d", n)
				}
			})
			const last = data.ItemSlots - 1
			var id, peerID, x, y int
			fill := func(e *entity) {
				e.char.Gold = 0
				// Fill the bag with wrong-destination tickets. A party must also skip a single ticket to the right floor.
				for slot := data.EquipSlots; slot < last; slot++ {
					e.inv[slot] = w.newItem(w.game.Items[13043])
				}
				if tc.party {
					e.inv[last-1] = w.newItem(w.game.Items[13065])
				}
				e.inv[last] = w.newItem(w.game.Items[tc.ticket])
			}
			check := func(e *entity) {
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				if tc.resident {
					p := e.aiActor
					for i := 0; i < 1600 && p.resident.script != nil; i++ {
						now = now.Add(200 * time.Millisecond)
						p.nextStep, p.pacedStep = now.Add(residentStepGap), now.Add(residentStepGap)
						e.stepTokens = 2
						w.stepResidentScript(e)
					}
					if p.resident.script != nil || p.resident.review != "" || !historyHas(e, "脚本结束", w.aiActors.scripts[route].Title) {
						t.Errorf("resident flight unfinished: %s", p.resident.review)
					}
				} else {
					for i := 0; i < 2600 && e.assistTask != nil && e.assistTask.state == "running"; i++ {
						now = now.Add(time.Second)
						w.tickPlayerAssistTasks()
					}
					if e.assistTask != nil {
						t.Errorf("player flight unfinished: %s", e.assistTask.detail)
					}
					if tc.party && w.players[peerID].floor != 5000 {
						t.Error("party member left behind")
					}
				}
				if e.floor != 5000 || e.char.Gold != 0 || e.inv[last] != nil {
					t.Errorf("floor %d gold %d final ticket %v", e.floor, e.char.Gold, e.inv[last])
				}
				for slot := data.EquipSlots; slot < last; slot++ {
					want := 13043
					if tc.party && slot == last-1 {
						want = 13065
					}
					if item := e.inv[slot]; item == nil || item.ID != want {
						t.Errorf("unexpected change at slot %d", slot)
						break
					}
				}
			}
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				p := w.aiActors.scripts[route]
				if p == nil || p.Floor != 2000 || p.StartFeather != 5000 {
					t.Error("missing flight")
					return
				}
				x, y = p.Anchor[0], p.Anchor[1]
				w.Rules.EncounterRate = 0
				if tc.resident {
					w.RecordAIHistory = true
					w.aiActors.adaptiveTraining = true
					e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 2000, x, y)

					if e == nil {
						t.Error("resident already present")
						return
					}
					fill(e)
					if msg := w.assignResidentScript(e, route); e.aiActor.resident.script == nil {
						t.Errorf("assignment: %s", msg)
						return
					}
					check(e)
				}
			})
			if tc.resident || t.Failed() {
				return
			}

			c := newChar(t, db, "flight", 2000, x, y)
			w.Enter(c, client)
			id = int(c.ID)
			if tc.party {
				peer := newChar(t, db, "peer", 2000, x, y)
				w.Enter(peer, &fakeClient{})
				peerID = int(peer.ID)
			}

			w.Do(func() {
				e := w.players[id]
				if tc.party {
					peer := w.players[peerID]
					team := &party{slots: [partyMax]*entity{e, peer}}
					e.party, peer.party = team, team
				}

				fill(e)
			})
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: route, ConfirmTicket: true})
			w.Do(func() { check(w.players[id]) })

			var state string
			for _, packet := range client.take() {
				if status, ok := packet.(*proto.AssistTaskStatus); ok && status.ID == route {
					state = status.State
				}
			}
			if state != "done" {
				t.Errorf("last flight status %q, want done", state)
			}
		})
	}
}
