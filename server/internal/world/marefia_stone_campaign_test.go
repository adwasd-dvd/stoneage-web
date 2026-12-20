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
			m.Alloc = [4]int{48, 48, 48, 48}
			if w.stoneCampaignPet(e) != m {
				t.Error("trial not eligible")
			}
			e.aiActor.nextStep = w.now()
		})
		for sec := 1; sec <= 45000 && !t.Failed(); sec++ {
			time.Sleep(time.Second)
			synctest.Wait()
			full := false
			w.Do(func() {
				if m.Level != 70 || m.LimitLevel != 70 || m.Owner != e.char.ID || e.char.Trans != 0 || !w.hasItem(e, 19624) {
					t.Error("campaign advanced past stone stop", m.Level, m.LimitLevel)
					return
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
				return
			}
		}
		t.Error("stone circuit incomplete")
	})
}
