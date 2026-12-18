package world

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestNativeZhuangDongDrinkReward(t *testing.T) {
	w, db, game := setup(t)
	var npc *entity
	w.Do(func() {
		for _, e := range w.floors[3016] {
			if e.npc != nil && e.x == 31 && e.y == 49 && e.npc.Function == "ExChangeMan" &&
				slices.Contains(e.npc.Args, "file:eden3/gan/wuwan") {
				npc = e
				break
			}
		}
	})
	if npc == nil {
		t.Fatal("missing native reward NPC on floor 3016 at (31,49)")
	}
	pool, _ := data.ArgField(npc.npc.Arg, "GetRandItem")
	rewards := strings.Split(pool, ",")
	const receipt = 20222
	rewardPet := game.Battle.Enemies[1912]
	group := game.Battle.Groups[1020]
	if rewardPet == nil || rewardPet.TempNo != 962 || rewardPet.PetFlag != 1 ||
		group == nil || group.AppearItem != receipt || !slices.Contains(group.Enemies, rewardPet.ID) {
		t.Fatal("missing native receipt-gated capture encounter")
	}
	for _, tc := range []struct {
		name              string
		receipt           bool
		reward, poolIndex int
		attrs             []int
	}{
		{"pet fin with receipt", true, 21161, 0, nil},
		{"beer with receipt", true, 20599, 4, []int{9, 0, 0, 1}},
		{"cocktail without receipt", false, 20600, 5, []int{9, 1, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if game.Items[tc.reward] == nil {
				t.Fatalf("native reward %d is missing", tc.reward)
			}
			index := slices.Index(rewards, strconv.Itoa(tc.reward))
			if index != tc.poolIndex {
				t.Fatalf("reward %d moved in the configured prize pool %q", tc.reward, pool)
			}
			c, client := besideNPC(t, w, db, fmt.Sprintf("zhuang%d", tc.reward), npc)
			id := int(c.ID)

			// Start after the original battle and the shared quest unlock.
			w.Do(func() {
				player := w.players[id]
				player.setEventDone(4)
				player.char.Earth, player.char.Water, player.char.Fire, player.char.Wind = 10, 0, 0, 0
				player.char.Gold = 20000
				player.char.Level, player.char.Charm, player.char.Dex = 100, 100, 150
			})
			giveItem(w, id, 20220)
			giveItem(w, id, 20221)
			client.take()
			win, _ := exTalk(w, client, id, npc)
			exFinish(w, client, id, npc, win)
			if exCount(w, id, receipt) != 1 || exCount(w, id, 20220) != 0 || exCount(w, id, 20221) != 0 {
				t.Fatal("did not exchange the note and IOU for the receipt")
			}
			w.Do(func() {
				if w.players[id].char.Gold != 0 {
					t.Error("receipt should cost 20000 stone coins")
				}
			})

			var slot int
			if tc.receipt {
				// A hand-in with another receipt uses a separate native reward branch.
				slot = givePet(t, w, id, rewardPet, rewardPet.LvMin)
			} else {
				slot = catchZhuangDongPet(t, w, client, id, rewardPet)
				if exCount(w, id, receipt) != 0 {
					t.Fatal("receipt remained after a successful capture")
				}
			}
			var seed uint64
			for rand.New(rand.NewPCG(seed, 0)).IntN(len(rewards)) != index {
				seed++
			}

			w.Do(func() { w.rnd = rand.New(rand.NewPCG(seed, 0)) })
			client.take()
			win, _ = exTalk(w, client, id, npc)
			if win == nil || win.Buttons != BtnNext {
				t.Fatalf("reward NPC did not offer hand-in: %+v", win)
			}
			msgs := exFinish(w, client, id, npc, win)
			rewardMsg := slices.ContainsFunc(msgs, func(msg proto.Message) bool {
				chat, ok := msg.(*proto.ChatMsg)
				return ok && strings.Contains(chat.Text, game.Items[tc.reward].Name)
			})
			if !rewardMsg || exCount(w, id, tc.reward) != 1 {
				t.Fatalf("expected one reward %d and its receipt message; got %s", tc.reward, fmtMsgs(msgs))
			}
			if exCount(w, id, receipt) != 0 {
				t.Fatal("receipt remained after the hand-in")
			}
			bagSlot := -1
			w.Do(func() {
				player := w.players[id]
				if player.pets.Pets[slot] != nil {
					t.Error("handed-in pet remained in pet slot")
				}
				for i := data.EquipSlots; i < data.ItemSlots; i++ {
					if item := player.inv[i]; item != nil && item.ID == tc.reward {
						bagSlot = i
					}
				}
			})
			if bagSlot < 0 {
				t.Fatal("reward never entered the bag")
			}
			if tc.reward == 21161 {
				target := givePet(t, w, id, petEnemy(t, game, 2), 60)
				w.Do(func() { w.players[id].pets.Pets[target].VariableAI = 100 })
				w.PetItemEquip(id, target, bagSlot, -1)
				w.Do(func() {})
				if !w.Flush(3 * time.Second) {
					t.Fatal("save pet equipment")
				}
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				p := parsePets(saved.Pets).Pets[target]
				if p == nil || p.item(6) == nil || p.item(6).ID != tc.reward || parseInventory(saved.Items)[bagSlot] != nil || exCount(w, id, tc.reward) != 0 {
					t.Fatal("native fin reward not equipped exactly once")
				}
				return
			}
			w.ItemUse(id, bagSlot, 0)
			status, sent := find[*proto.Status](client.take())
			wantStatus := slices.Clone(tc.attrs)
			for i := range wantStatus {
				wantStatus[i] *= 10
			}
			if !sent || !slices.Equal(status.Attrs, wantStatus) || exCount(w, id, tc.reward) != 0 {
				t.Fatalf("expected the drink spent and client attributes %v, got %+v", wantStatus, status)
			}
			if !w.Flush(3 * time.Second) {
				t.Fatal("could not save hand-in and item use")
			}
			saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := []int{saved.Earth, saved.Water, saved.Fire, saved.Wind}; !slices.Equal(got, tc.attrs) ||
				parseInventory(saved.Items)[bagSlot] != nil || parsePets(saved.Pets).Pets[slot] != nil {
				t.Fatalf("saved hand-in/use mismatch, attributes %v", got)
			}
		})
	}
}

func catchZhuangDongPet(t *testing.T, w *World, client *fakeClient, id int, enemy *data.Enemy) int {
	t.Helper()
	target := battle.EnemySlot(0)
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(1, 2))
		fighter := enemyFighter(w, enemy, enemy.LvMin, target)
		// Start after lowering the target's HP, with the original template and level.
		fighter.HP, fighter.Tactics = 1, "gu:1"
		w.startBattleWith(w.players[id], []*battle.Fighter{fighter}, nil, func(string, []*entity) {})
	})
	client.take()
	for attempt := 0; attempt < 20; attempt++ {
		w.BattleCommand(id, "capture", target, -1)
		msgs := client.take()
		if turn, ok := find[*proto.BattleTurn](msgs); ok && slices.ContainsFunc(turn.Events, func(event proto.BattleEvent) bool {
			return event.Kind == "capture" && event.OK
		}) {
			pets, ok := find[*proto.Pets](msgs)
			if !ok || len(pets.Pets) != 1 || pets.Pets[0].Level != enemy.LvMin {
				t.Fatalf("bad capture result: %+v", pets)
			}
			return pets.Pets[0].Slot
		}
	}
	t.Fatal("could not capture the native enemy")
	return -1
}
