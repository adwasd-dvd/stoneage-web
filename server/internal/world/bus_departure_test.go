package world

import "testing"

func TestPassengerDepartureCommands(t *testing.T) {
	for _, tc := range []struct {
		vehicle, channel, command string
	}{
		{"Bus", "near", "可以出发了！"},
		{"Bus", "party", "go!"},
		{"Airplane", "near", "大家准备好了，Go！"},
		{"Airplane", "party", "出发吧"},
	} {
		t.Run(tc.vehicle+"/"+tc.channel, func(t *testing.T) {
			w, db, _ := setup(t)
			n := findNPC(t, w, tc.vehicle, "routename1")
			char, _ := besideNPC(t, w, db, "passenger", n)
			id := int(char.ID)
			w.Do(func() {
				p := w.players[id]
				p.char.Gold, p.char.Level = 10000, 40
			})

			w.Chat(id, "near", tc.command, 0, 0)
			w.Do(func() {
				if n.bus.mode != 0 {
					t.Error("a person who has not boarded must not start the vehicle")
				}
			})
			w.Talk(id, n.id)
			w.Chat(id, tc.channel, "先等等", 0, 0)
			w.Do(func() {
				p := w.players[id]
				if p.party == nil || p.party.leader() != n || n.bus.mode != 0 {
					t.Error("the passenger should be aboard and ordinary chat should not start the vehicle")
				}
			})
			w.Chat(id, tc.channel, tc.command, 0, 0)
			w.Do(func() {
				if n.bus.mode != 1 {
					t.Error("the passenger's chat command should depart immediately")
				}
			})
		})
	}
}
