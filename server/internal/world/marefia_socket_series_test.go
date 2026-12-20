package world

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"sa/server/internal/data"
)

// Controlled exchange only. Supply fresh stones and retain rejected
// necklaces off-actor. The net-positive policy is an experimental control,
// never used by the resident. Both use the native exchange and item actions.
func TestMarefiaSocketSeries(t *testing.T) {
	g := testWorldGame(t)
	for seed := uint64(1); seed <= 8; seed++ {
		for _, policy := range []string{"safe", "net"} {
			t.Run(fmt.Sprintf("%d/%s", seed, policy), func(t *testing.T) {
				runStoneTrial(t, g, seed, fishingVillage, 48, 47, func(t *testing.T, w *World, e *entity, m *Pet) {
					slot, pet, why := journeyPet(e)
					if why != "" || pet != m {
						t.Fatal("missing trainee", why)
					}
					gold, initial := e.char.Gold, m.Alloc
					var held []*Item
					var spent [4]int
					draws, uses, losses := 0, 0, 0
					for m.Alloc != [4]int{50, 50, 50, 50} && draws < 2000 {
						// Fill one missing stat at a time, revisiting any
						// shortfalls created by the experimental policy.
						var h stoneHunt
						for _, fact := range MarefiaStoneReferences() {
							candidate := mmHunts[fact.Script]
							if m.Alloc[candidate.stat] < 50 {
								h = candidate
								break
							}
						}
						time.Sleep(time.Second)
						synctest.Wait()
						pos := -1
						w.Do(func() {
							e.inv[10], e.inv[11] = w.newItem(g.Items[h.Item]), w.newItem(g.Items[h.Item])
							if !w.socketResidentMarefia(e) || w.countItem(e, h.Item) != 1 {
								t.Errorf("socket failed after %d", draws)
								return
							}
							draws++
							spent[h.Item-19625]++
							for i, it := range e.inv[data.EquipSlots:] {
								if it != nil && (it.ID >= 19629 && it.ID <= 19632 || it.ID >= 19672 && it.ID <= 19687) {
									pos = i + data.EquipSlots
									break
								}
							}
						})
						if pos < 0 {
							t.Fatal("missing NPC reward")
						}
						time.Sleep(time.Second)
						synctest.Wait()
						w.Do(func() {
							it := e.inv[pos]
							before := m.Alloc
							change := necklaceChange(m, it)
							net := change[0] + change[1] + change[2] + change[3]
							want := change.safeGain() > 0
							if policy == "net" && net > 0 && !want {
								want = true
								w.itemUse(e, pos, slot+1)
							} else if w.feedResidentMarefia(e) != want {
								t.Error("wrong feeding choice")
								return
							}
							if want {
								uses++
								if e.inv[pos] != nil || parsePets(e.char.Pets).Pets[slot].Alloc != m.Alloc {
									t.Error("unsaved feed")
									return
								}
								for i, v := range before {
									if m.Alloc[i] != v+change[i] || policy == "safe" && m.Alloc[i] < v {
										t.Error("growth mismatch")
										return
									}
									losses += max(0, v-m.Alloc[i])
								}
							} else {
								if m.Alloc != before || it != e.inv[pos] {
									t.Error("incorrect stop")
									return
								}
								held = append(held, it)
								e.inv[pos] = nil
							}
						})
						if t.Failed() {
							return
						}
					}
					if draws != uses+len(held) || m.Alloc != [4]int{50, 50, 50, 50} || !w.hasItem(e, 19624) {
						t.Fatalf("incomplete %v", m.Alloc)
					}
					t.Logf("MM-C seed=%d policy=%s s=%d draws=%d spent=%v used=%d held=%d losses=%d gold_cost=%d feathers=0 deaths=0 acquired=0 growth=%v final=%v", seed, policy, int(w.now().Sub(w.started).Seconds()), draws, spent, uses, len(held), losses, gold-e.char.Gold, stoneTrialGrowth(initial, m.Alloc), m.Alloc)
				})
			})
		}
	}
}
