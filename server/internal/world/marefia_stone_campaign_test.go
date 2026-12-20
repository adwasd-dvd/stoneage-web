package world

import (
	"os"
	"testing"
	"testing/synctest"
	"time"
)

// A staged 70/70 MM starts at home. No tickets, stones, necklaces,
// inventory resets, travel, healing or combat commands after the start.
func TestMarefiaStoneCircuit(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires script library")
	}
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 65, 58, func(t *testing.T, w *World, e *entity, m *Pet) {
		limit := 45000
		if os.Getenv("STONEAGE_MM_STONE_FULL") == "1" {
			limit = 400000
		}
		w.Do(func() {
			if _, err := w.LoadAIResidentScripts(path); err != nil {
				t.Error(err)
				return
			}
			w.EnableFixedResidentLevelingCampaign()
			w.aiActors.petFirstCampaign = true
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.char.Gold = 700000
			for i := 10; i < 16; i++ {
				e.inv[i] = w.newItem(g.Items[1506])
			}
			if limit == 45000 {
				m.Alloc = [4]int{48, 48, 48, 48}
			}
			if w.stoneCampaignPet(e) != m {
				t.Error("trial not eligible")
			}
			e.aiActor.nextStep = w.now()
		})
		before := m.Alloc
		var acquired, held [4]int
		feathers, tickets := 0, 0
		for sec := 1; sec <= limit && !t.Failed(); sec++ {
			time.Sleep(time.Second)
			synctest.Wait()
			full := false
			w.Do(func() {
				if m.Level != 70 || m.LimitLevel != 70 || m.Owner != e.char.ID || e.char.Trans != 0 || !w.hasItem(e, 19624) {
					t.Error("campaign advanced past stone stop", m.Level, m.LimitLevel)
					return
				}
				next := 0
				for _, it := range e.inv {
					if it != nil && it.ID >= 13040 && it.ID < 13080 {
						next += it.count()
					}
				}
				feathers += max(0, tickets-next)
				tickets = next
				for i := range held {
					n := w.countItem(e, 19625+i)
					acquired[i] += max(0, n-held[i])
					held[i] = n
				}
				full = m.Alloc == [4]int{50, 50, 50, 50}
				if sec == 5 || sec%500 == 0 || full {
					h := w.stoneCampaignTarget(e, m)
					t.Logf("MM-stones s=%d f=%d xy=%d,%d hp=%d mp=%d free=%d gold=%d alloc=%v item=%d held=%d goal=%s", sec, e.floor, e.x, e.y, e.char.HP, e.char.MP, w.freeBagSlots(e), e.char.Gold, m.Alloc, h.Item, w.countItem(e, h.Item), e.aiActor.goal)
				}
			})
			if sec == 500 && e.floor == fishingVillage && e.char.Gold == 700000 {
				t.Fatal("departure did not start")
			}
			if full {
				t.Logf("MM-circuit s=%d gold_cost=%d feathers=%d deaths=%d acquired=%v held=%v growth=%v", sec, 700000-e.char.Gold, feathers, e.aiActor.mmDeaths, acquired, held, stoneTrialGrowth(before, m.Alloc))
				for i, count := range acquired {
					if count <= held[i] || m.Alloc[i] <= before[i] {
						t.Error("growth without spending earned stones")
					}
				}
				return
			}
		}
		t.Error("stone circuit incomplete")
	})
}

func TestMarefiaStoneCampaignGuards(t *testing.T) {
	g := testWorldGame(t)
	runStoneTrial(t, g, 2, fishingVillage, 48, 47, func(t *testing.T, w *World, e *entity, m *Pet) {
		w.Do(func() {
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			const stone = 19625
			spare := w.newItem(g.Items[stone])
			e.inv[10] = spare
			if w.socketResidentMarefia(e) || e.inv[10] != spare {
				t.Error("ordinary resident spent its last stone")
			}
			w.EnableFixedResidentLevelingCampaign()
			w.aiActors.petFirstCampaign = true
			m.Level = 74
			if w.stoneCampaignPet(e) != nil || w.socketResidentMarefia(e) || e.inv[10] != spare {
				t.Error("campaign continued past the feeding limit")
			}
			m.Level = 70
			spare.QuestReward = true
			if w.socketResidentMarefia(e) || e.inv[10] != spare {
				t.Error("campaign spent a protected stone")
			}
			spare.QuestReward = false
			old := w.newItem(g.Items[19672])
			e.inv[11] = old
			w.rejectStoneRoll(e, m, stone, *e.inv)
			if w.socketResidentMarefia(e) || e.inv[11] != old || e.inv[10] != spare {
				t.Error("campaign removed an existing necklace")
			}
			e.inv[11] = nil
			if w.stoneCampaignPet(e) != m || !w.socketResidentMarefia(e) || w.hasItem(e, stone) || !w.hasItem(e, 19624) {
				t.Error("campaign failed a valid exchange")
			}
		})
	})
}
