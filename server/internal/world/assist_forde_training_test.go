package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestPlayerAssistStartsFordeSouthTrainingThroughNativeVillageGate(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	player := newChar(t, db, "forde-south-training", 5000, 57, 23)
	player.Level, player.Charm, player.Gold = 55, 100, 1000
	player.Vital, player.Str, player.Tgh, player.Dex = 500, 500, 500, 500
	w.Enter(player, &fakeClient{})
	id := int(player.ID)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 1
		e.char.HP = -1
		e.setEventNow(31)
		w.addItem(e.inv, w.newItem(game.Items[2517]))
		pet := w.petFromEnemy(game.Battle.Enemies[983])
		pet.Level, pet.VariableAI = 55, 10000
		w.addPet(e, pet)
		e.pets.Battle = 0

		route, ok := w.playerTrainingDestination(fordeSouthTrainingRoute)
		if !ok {
			t.Error("missing the shared south training route")
			return
		}
		entry := w.playerTrainingEntry(e, route)
		if entry.Reason != "" || entry.GoldBudget != 0 || entry.Ticket != "" {
			t.Errorf("wrong quote for the free native village approach: %+v", entry)
		}
		e.char.Level = route.level - 1
		if !strings.Contains(w.playerTrainingBlock(e, route), "级后使用") {
			t.Error("a free approach must keep the native training level requirement")
		}
		e.char.Level = player.Level
		for point, warp := range game.Warps[e.floor] {
			if !fordeSouthTrainingLanding(warp, route.script) {
				continue
			}
			blocked := warp
			blocked.Free = "denied"
			game.Warps[e.floor][point] = blocked
			defer func() { game.Warps[5000][point] = warp }()
		}
		if w.playerTrainingBlock(e, route) == "" {
			t.Error("the training assistant accepted a conditional replacement of the native gate")
		}
	})

	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: fordeSouthTrainingRoute})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("the regular assistant action did not start training from Forde")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 180 {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			if e.fight == nil {
				continue
			}
			if e.floor != 300 || e.fight.room.practiceArea == nil || e.fight.room.practiceArea.Index != 306 {
				t.Error("the assistant began a battle outside the shared native training area")
				return
			}
			for _, foe := range e.fight.b.F[battle.SideOffset:] {
				if foe.Alive() {
					e.fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					e.fight.petCmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					w.tryResolve(e.fight.room)
					break
				}
			}
			if e.assistTask.training.wins > 0 {
				if !e.eventNow(31) || !w.hasItem(e, 2517) || e.char.Gold != player.Gold || e.char.Exp <= 0 {
					t.Error("native training did not settle experience with the quest state and money unchanged")
				}
				return
			}
		}
		t.Errorf("the shared route did not settle a native win from Forde: floor=%d, status=%+v", e.floor, e.assistTask)
	})
}
