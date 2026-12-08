package world

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestPlayerAssistWhiteStoneBuysMissingMaterialsAndAttemptsOnce(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires the reviewed ASSA import library")
	}
	for _, returnedMaterial := range []bool{false, true} {
		name := "from-village"
		if returnedMaterial {
			name = "returned-material"
		}
		t.Run(name, func(t *testing.T) {
			w, db, game := setup(t)
			floor, x, y := fishingVillage, 64, 58
			if returnedMaterial {
				floor, x, y = 1009, 25, 24
			}
			c := newChar(t, db, "assist-white-stone", floor, x, y)
			client := &fakeClient{}
			w.Enter(c, client)
			id := int(c.ID)
			petSlot := givePet(t, w, id, petEnemy(t, game, 1), 25)
			const gold = 30_000
			var quote int
			w.Do(func() {
				e := w.players[id]
				e.char.Gold, e.char.HP, e.noenemy = gold, -1, 1
				pet := e.pets.Pets[petSlot]
				pet.TempNo, pet.Skills[0] = 112, residentCraftSkill
				if _, err := w.LoadAIResidentScripts(catalog); err != nil {
					t.Error(err)
					return
				}
				d, offered := w.playerTrainingDestination(whiteStoneAssistID)
				if !offered || d.craft == nil {
					t.Error("expected the known native recipe in the player catalog")
					return
				}
				for _, materialID := range []int{11826, 11836, 11846} {
					if returnedMaterial || materialID == 11826 {
						w.addItem(e.inv, w.newItem(game.Items[materialID]))
					}
				}
				var reason string
				quote, reason = w.playerCraftQuote(e, d)
				if reason != "" || (quote == 0) != returnedMaterial {
					t.Errorf("unexpected opening quote %d, %q", quote, reason)
				}
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: whiteStoneAssistID, Action: "start", ConfirmGold: true, GoldLimit: quote, ConfirmTicket: true})
			w.Do(func() {
				e := w.players[id]
				w.tickPlayerAssistTasks()
				if e.assistTask != nil || e.char.Gold != gold || e.floor != floor || w.countItem(e, 11826) != 1 {
					t.Error("unconfirmed recipe must leave the character, stone and materials untouched")
				}
			})
			if quote > 0 {
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: whiteStoneAssistID, Action: "start", ConfirmGold: true, GoldLimit: quote - 1, ConfirmTicket: true, ConfirmCraft: true})
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" || e.char.Gold != gold || e.floor != floor {
						t.Error("craft script must check the total budget before departure")
					}
				})
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: whiteStoneAssistID, Action: "start", ConfirmGold: true, GoldLimit: quote, ConfirmTicket: true, ConfirmCraft: true})
			w.Do(func() {
				e := w.players[id]
				materials := []*data.ItemDef{game.Items[11826], game.Items[11836], game.Items[11846]}
				var chosen uint64
				for seed := uint64(1); seed <= 200; seed++ {
					w.rnd = rand.New(rand.NewPCG(seed, seed+9901))
					item := w.mergeItem(&entity{}, materials, e.pets.Pets[petSlot])
					if !returnedMaterial && item == 2111 || returnedMaterial && (item == 11826 || item == 11836 || item == 11846) {
						chosen = seed
						break
					}
				}
				if chosen == 0 {
					t.Error("native recipe test needs a reproducible outcome")
					return
				}
				clock, now := w.now, w.now()
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				for range 800 {
					if e.assistTask == nil || e.assistTask.state != "running" {
						break
					}
					now = now.Add(time.Second)
					w.rnd = rand.New(rand.NewPCG(chosen, chosen+9901))
					w.tickPlayerAssistTasks()
				}
				if e.assistTask != nil {
					t.Errorf("craft ended at map %d (%d,%d): %s", e.floor, e.x, e.y, e.assistTask.detail)
					return
				}
				if e.char.Gold != gold-quote || e.floor != 1009 || (w.countItem(e, 2111) == 0) != returnedMaterial {
					t.Errorf("incorrect craft result, map=%d gold=%d shoes=%d", e.floor, e.char.Gold, w.countItem(e, 2111))
				}
				last := e.lastMerge
				now = now.Add(5 * time.Second)
				w.tickPlayerAssistTasks()
				if e.lastMerge != last {
					t.Error("finished craft attempted a second merge")
				}
			})
			for _, packet := range client.take() {
				if state, ok := packet.(*proto.AssistTaskStatus); ok && state.State == "done" {
					if strings.Contains(state.Detail, "返还材料") != returnedMaterial || !strings.Contains(state.Detail, "加工一次") {
						t.Errorf("wrong reported result: %s", state.Detail)
					}
					return
				}
			}
			t.Error("craft completion was not reported to the player")
		})
	}
}
