package world

import (
	"math/rand/v2"
	"testing"

	"sa/server/internal/data"
)

// Controlled exchange only. The fixture supplies spare stones and holds
// unusable necklaces off-actor. Neither service is present in a career.
func TestMarefiaSocketSeries(t *testing.T) {
	w, _, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "king/event69_7")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		a := w.aiActors.profiles[aiCompanionProfiles]
		a.char.Level = 140
		e := w.placeAIActor(a, n.floor, n.x+1, n.y)
		for _, flag := range []int{4, 69, 70} {
			e.setEventDone(flag)
		}
		for seed := uint64(1); seed <= 8; seed++ {
			w.rnd = rand.New(rand.NewPCG(2570, seed))
			e.inv = &inventory{}
			e.inv[9] = w.newItem(g.Items[19624])
			e.pets = parsePets("")
			m := w.petFromEnemy(g.Battle.Enemies[1479])
			m.Level, m.LimitLevel, m.Owner = 70, 70, e.char.ID
			m.Alloc = [4]int{27, 23, 23, 27}
			if seed%2 == 0 {
				m.Alloc = [4]int{24, 23, 27, 26}
			}
			slot := w.addPet(e, m)
			var held []*Item
			draws, uses := 0, 0
			for _, fact := range MarefiaStoneReferences() {
				h := mmHunts[fact.Script]
				for m.Alloc[h.stat] < 50 && draws < 2000 {
					e.inv[10], e.inv[11] = w.newItem(g.Items[h.Item]), w.newItem(g.Items[h.Item])
					if !w.socketResidentMarefia(e) || w.countItem(e, h.Item) != 1 {
						t.Errorf("seed %d socket failed after %d", seed, draws)
						return
					}
					draws++
					pos := -1
					for i, it := range e.inv[data.EquipSlots:] {
						if it != nil && (it.ID >= 19629 && it.ID <= 19632 || it.ID >= 19672 && it.ID <= 19687) {
							pos = i + data.EquipSlots
							break
						}
					}
					if pos < 0 {
						t.Error("missing NPC reward")
						return
					}
					it := e.inv[pos]
					before := m.Alloc
					change := necklaceChange(m, it)
					if w.feedResidentMarefia(e) {
						uses++
						if change.safeGain() <= 0 || e.inv[pos] != nil || parsePets(e.char.Pets).Pets[slot].Alloc != m.Alloc {
							t.Error("unsafe or unsaved feed")
							return
						}
						for i, v := range before {
							if m.Alloc[i] != v+change[i] || m.Alloc[i] < v {
								t.Error("growth mismatch")
								return
							}
						}
					} else {
						if change.safeGain() > 0 || m.Alloc != before || it != e.inv[pos] {
							t.Error("incorrect stop")
							return
						}
						held = append(held, it)
						e.inv[pos] = nil
					}
				}
			}
			if draws != uses+len(held) || m.Alloc != [4]int{50, 50, 50, 50} || !w.hasItem(e, 19624) {
				t.Errorf("incomplete seed %d %v", seed, m.Alloc)
				return
			}
			t.Logf("controlled seed=%d draws=%d used=%d held=%d", seed, draws, uses, len(held))
		}
	})
}
