package world

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// oev_edc and oev_edd use enemy numbers, not pet templates. The shipped
// staff and 11x fruit keep their IDs. Only these two reward IDs differ
// from the reference (20889 -> 32778 and 20594 -> 32779).
var sotPools = []struct {
	branch, items, pets string
	special             int
}{
	{"C", "20210,20211,20212,20213,1062,69,59,269,2565,2566,32778", "1592,1579,1577,1363,351,1645", 32778},
	{"D", "20805,20801,32779,20569,68,1063,58,68,2565,20801", "1797,1796,1795,1794", 32779},
}

func TestSOTRewardDefinitions(t *testing.T) {
	w, _, g := setup(t)
	if sk := g.Battle.Skills[592]; sk == nil || sk.Func != "PETSKILL_Refresh" || sk.TrainingCode != "" {
		t.Fatal("unexpected skill or restricted species")
	}
	if g.Items[20889].Name != "洛炎之棍1" || g.Items[20889].Image != 20184 || g.Items[20594].Argument != "增1000分180" {
		t.Fatal("existing rewards changed")
	}
	for b, pool := range sotPools {
		s := sotStops[b][13]
		w.Do(func() {
			n := w.residentActivityNPC(activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: "sainasu/event/oev_" + s.key})
			if n == nil {
				t.Error("missing checker")
				return
			}
			for key, want := range map[string]string{"GetRandItem": pool.items, "GetPet": pool.pets} {
				spec, ok := data.ArgField(n.npc.Arg, key)
				if !ok || spec != want {
					t.Errorf("%s %s pool %q", pool.branch, key, spec)
					continue
				}
				for _, token := range strings.Split(spec, ",") {
					id := data.Atoi(token)
					if key == "GetPet" {
						pet := w.exDrawPet(token)
						en := g.Battle.Enemies[id]
						if pet == nil || pet.EnemyID != id || pet.TempNo != en.TempNo || pet.Level < en.LvMin || pet.Level > en.LvMax || pet.Sprite <= 0 {
							t.Errorf("invalid enemy %d", id)
						}
					} else if def := w.exDrawItem(token); def == nil || def.ID != id || def.Image <= 0 {
						t.Errorf("invalid item %d", id)
					}
				}
			}
		})
	}
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

// Select a real draw in the original weighted list, without substituting
// a single-entry pool or injecting the reward into the inventory.
func sotSpecialSeed(spec string, id int) uint64 {
	ids := strings.Split(spec, ",")
	for seed := uint64(1); seed < 1000; seed++ {
		if ids[rand.New(rand.NewPCG(seed, 1453)).IntN(len(ids))] == strconv.Itoa(id) {
			return seed
		}
	}
	panic("missing draw")
}

func TestSOTRewardUse(t *testing.T) {
	for b, pool := range sotPools {
		for _, resident := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/resident=%t", pool.branch, resident), func(t *testing.T) {
				w, db, _ := setup(t)
				s := sotStops[b][13]
				x, y := 0, 0
				w.Do(func() {
					for _, d := range MOVE {
						if w.aiWalkable(s.floor, s.x+d[0], s.y+d[1]) {
							x, y = s.x+d[0], s.y+d[1]
							return
						}
					}
				})
				if x == 0 && y == 0 {
					t.Fatal("no walkable tile next to checker")
				}
				t.Logf("checker approach %d (%d,%d)", s.floor, x, y)
				c := newChar(t, db, "sotclaim", s.floor, x, y)
				id := int(c.ID)
				cl := &fakeClient{}
				if !resident {
					w.Enter(c, cl)
				}
				slot, ps := -1, -1
				w.Do(func() {
					e := w.players[id]
					if resident {
						e = arrivalHunter(t, w, arrivalTarget{floor: s.floor, x: x, y: y})
					}
					e.char.Level = 90
					e.char.HP, e.char.MP = w.maxHPMP(e)
					if b == 0 {
						e.setEventDone(17)
					}
					w.addItem(e.inv, w.newItem(w.game.Items[2587]))
					w.itemsChanged(e)
					q := sotPrefix + pool.branch + "-13"
					if resident {
						w.chooseResidentIntent(e)
						bid := residentSelectedBid(e.aiActor.resident.intent)
						if bid.Quest != q || !w.stepResidentSelectedSkill(e) {
							t.Errorf("choice %+v", bid)
							return
						}
					} else if task, res := w.startAssistTask(e, proto.AssistTaskControl{ID: q, ConfirmItems: []int{2587}}); task == nil {
						t.Errorf("start %+v", res)
						return
					}
					seed := sotSpecialSeed(pool.items, pool.special)
					w.rnd = rand.New(rand.NewPCG(seed, 1453))
					task := e.assistTask
					now := w.now()
					w.now = func() time.Time { return now }
					before := *e.pets
					for i := 0; i < 30 && task.state == "running"; i++ {
						now = now.Add(300 * time.Millisecond)
						w.advanceAssistTask(e, task)
						if resident {
							w.stepResidentSharedAssist(e)
						}
					}
					for i, p := range e.pets.Pets {
						if p != nil && before.Pets[i] == nil {
							ps = i
						}
					}
					for i, it := range e.inv {
						if it != nil && it.ID == pool.special {
							slot = i
						}
					}
					if task.state != "done" || slot < data.EquipSlots || ps < 0 || e.pets.freeCount() != before.freeCount()-1 || countItem(e, 2587) != 0 || countItem(e, pool.special) != 1 {
						t.Errorf("draw %d slot %d pet %d %+v", seed, slot, ps, task.result())
						return
					}
					if resident {
						w.saveAIActor(e)
					}
				})
				if w.Panics() != 0 || t.Failed() {
					t.Fatal("claim failed")
				}
				if resident {
					flushSaves(w)
					next := New(w.game, db, w.log, 1)
					defer close(next.saves)
					defer next.Flush(8 * time.Second)
					if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					next.EnableAIResidentExpeditions()
					a := next.aiActors.profiles[aiCompanionProfiles]
					e := next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
					if countItem(e, pool.special) != 1 || countItem(e, 2587) != 0 || e.pets.Pets[ps] == nil {
						t.Fatal("lost resident prize")
					}
					if b == 1 {
						next.warpTo(e, 100, 709, 488)
						// The earlier starter fruit has the same power. Never
						// replace an active effect just to use the new prize.
						if countItem(e, 24147) == 1 {
							if !next.useResidentExperienceItem(e) || countItem(e, 24147) != 0 || e.addExp.secs != 360*60 || next.useResidentExperienceItem(e) || countItem(e, pool.special) != 1 {
								t.Fatal("overwrote starter fruit or lost prize")
							}
							for range 360 * 60 / 300 {
								next.tickAddExp(e)
							}
							if e.addExp.secs != 0 {
								t.Fatal("starter fruit did not expire")
							}
						}
						if !next.useResidentExperienceItem(e) || e.addExp.boost(100) != 200 || e.addExp.secs != 180*60 || countItem(e, pool.special) != 0 {
							t.Error("resident could not use prize in field")
						}
					}
					return
				}
				reconnect := func() {
					t.Helper()
					<-w.Leave(id, cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					w.Enter(saved, cl)
					flushSaves(w)
				}
				reconnect()
				cl.take()
				if b == 0 {
					w.ItemUse(id, slot, ps+1)
					win, ok := find[*proto.NpcWindow](cl.take())
					if !ok || win.Kind != "petskillslot" || win.Text != strconv.Itoa(ps) {
						t.Fatal("missing skill choice")
					}
					w.NpcWindowReply(id, 0, win.Seq, 0, "1")
				} else {
					w.ItemUse(id, slot, 0)
				}
				reconnect()
				w.Do(func() {
					e := w.players[id]
					if countItem(e, pool.special) != 0 || countItem(e, 2587) != 0 || e.pets.Pets[ps] == nil {
						t.Error("reward state after use")
						return
					}
					if b == 0 {
						if e.pets.Pets[ps].Skills[1] != 592 {
							t.Error("missing refresh")
						}
					} else if e.addExp.boost(100) != 200 || e.addExp.secs != 180*60 {
						t.Errorf("wrong fruit %+v", e.addExp)
					}
				})
				if w.Panics() != 0 {
					t.Fatal("panic")
				}
			})
		}
	}
}
