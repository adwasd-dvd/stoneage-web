package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"sa/server/internal/proto"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func TestMarefiaNecklace(t *testing.T) {
	w, db, g := setup(t)
	c, _ := besideNPC(t, w, db, "necklace", transNPC(t, w))
	id := int(c.ID)
	for _, tc := range []struct {
		enemy, level int
		want         [4]int
	}{
		{1479, 73, [4]int{50, 0, 13, 9}},
		{2547, 1, [4]int{50, 0, 13, 9}},
		{1479, 74, [4]int{49, 1, 10, 10}},
		{2547, 79, [4]int{49, 1, 10, 10}},
		{petEnemy(t, g, 2).ID, 1, [4]int{49, 1, 10, 10}},
	} {
		m := enemyPet(t, w, tc.enemy, tc.level, c.ID)
		m.Alloc = [4]int{49, 1, 10, 10}
		rank := m.Rank
		w.Do(func() {
			p := w.players[id]
			p.pets.Pets[0] = m
			p.char.Pets = p.pets.String()
			it := w.newItem(g.Items[19629])
			it.Mods[data.ModHP], it.Mods[data.ModAtk], it.Mods[data.ModDef], it.Mods[data.ModQuick] = 8, -2, 3, -1
			p.inv[data.EquipSlots] = it
		})
		w.ItemUse(id, data.EquipSlots, 1)
		w.ItemUse(id, data.EquipSlots, 1)
		w.Do(func() {
			p := w.players[id]
			saved := parsePets(p.char.Pets).Pets[0]
			if saved.Alloc != tc.want || saved.Rank != rank || p.inv[data.EquipSlots] != nil || parseInventory(p.char.Items)[data.EquipSlots] != nil {
				t.Errorf("enemy %d lv %d: alloc %v want %v, rank %d want %d", tc.enemy, tc.level, saved.Alloc, tc.want, saved.Rank, rank)
			}
		})
	}
}

func TestMarefiaNecklaceGuard(t *testing.T) {
	w, db, g := setup(t)
	c, cl := besideNPC(t, w, db, "feedguard", transNPC(t, w))
	id := int(c.ID)
	for page, slot := range []int{9, 24, 53} {
		m := enemyPet(t, w, 1479, 73, c.ID)
		m.Alloc = [4]int{50, 49, 50, 50}
		var guard string
		cl.take()
		exChar(w, id, func(e *entity) {
			e.pets.Pets[page] = m
			it := w.newItem(g.Items[19629])
			it.Mods = [data.ModCount]int{}
			it.Mods[data.ModAtk] = 2
			e.inv[slot] = it
			w.sendInventory(e)
			w.sendPets(e)
		})
		msgs := cl.take()
		bag, _ := find[*proto.Inventory](msgs)
		pets, _ := find[*proto.Pets](msgs)
		for _, it := range bag.Items {
			if it.Slot != slot {
				continue
			}
			if !slices.Equal(it.Necklace, []int{0, 2, 0, 0}) {
				t.Fatalf("wrong preview %v", it)
			}
			for _, p := range pets.Pets {
				if p.Slot == page && p.Marefia && p.FeedGuard != "" {
					guard = fmt.Sprintf("%s:%s:%d:%s", it.Guard, it.NecklaceID, it.Pile, p.FeedGuard)
				}
			}
		}
		if guard == "" {
			t.Fatal("missing feed guard")
		}
		var original *Item
		exChar(w, id, func(e *entity) { original = e.inv[slot]; twin := *original; e.inv[slot] = &twin })
		w.CheckedItemUse(id, slot, page+1, guard)
		exChar(w, id, func(e *entity) {
			if e.inv[slot] == nil || m.Alloc[1] != 49 {
				t.Error("identical replacement consumed")
			}
			e.inv[slot] = original
		})
		replacement := *m
		exChar(w, id, func(e *entity) { e.pets.Pets[page] = &replacement })
		w.CheckedItemUse(id, slot, page+1, guard)
		exChar(w, id, func(e *entity) {
			if e.inv[slot] == nil || replacement.Alloc[1] != 49 {
				t.Error("replaced pet fed")
			}
			e.pets.Pets[page] = m
			m.Level = 74
		})
		w.CheckedItemUse(id, slot, page+1, guard)
		exChar(w, id, func(e *entity) {
			if e.inv[slot] == nil {
				t.Error("stale target consumed item")
			}
			m.Level = 73
		})
		w.CheckedItemUse(id, slot, page+1, guard)
		w.CheckedItemUse(id, slot, page+1, guard)
		exChar(w, id, func(e *entity) {
			if e.inv[slot] != nil || m.Alloc[1] != 50 || parsePets(e.char.Pets).Pets[page].Alloc != m.Alloc {
				t.Errorf("feed failed page %d", page+1)
			}
		})
	}
}

func TestResidentMarefiaNecklaceChoice(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		actor := w.aiActors.profiles[aiCompanionProfiles]
		actor.char.Level = 90
		e := w.placeAIActor(actor, fishingVillage, 48, 50)
		e.inv = &inventory{}
		for i, id := range []int{1479, 2547} {
			p := w.petFromEnemy(g.Battle.Enemies[id])
			p.Owner = e.char.ID
			p.Level = 73
			p.Alloc = [4]int{50, 50 - i*10, 50, 50}
			e.pets.Pets[i+1] = p
		}
		e.inv[24] = &Item{ID: 19629}
		e.inv[24].Mods[data.ModAtk] = 1
		e.inv[53] = &Item{ID: 19629}
		e.inv[53].Mods[data.ModAtk] = 2
		bad := &Item{ID: 19629}
		bad.Mods[data.ModAtk], bad.Mods[data.ModHP] = 5, -1
		e.inv[9] = bad
		if !w.stepResidentUsefulItems(e) || e.inv[53] != nil || e.inv[24] == nil || e.inv[9] != bad || e.pets.Pets[2].Alloc[1] != 42 || parsePets(e.char.Pets).Pets[2].Alloc[1] != 42 {
			t.Error("did not choose best non-lossy item and target")
		}
		for _, tc := range []struct{ level, atk int }{{74, 40}, {73, 50}} {
			e.pets.Pets[2].Level = tc.level
			e.pets.Pets[2].Alloc[1] = tc.atk
			if w.feedResidentMarefia(e) || e.inv[24] == nil || e.inv[9] != bad {
				t.Error("wasted necklace")
			}
		}
	})
}

func TestMarefiaOverLevelKingEntry(t *testing.T) {
	w, db, _ := setup(t)
	n := transNPC(t, w)
	c, cl := besideNPC(t, w, db, "overking", n)
	id := int(c.ID)
	for _, enemy := range []int{1479, 2547} {
		m := enemyPet(t, w, enemy, 80, c.ID)
		exChar(w, id, func(p *entity) { p.char.Level = 80; p.pets.Pets[0] = m })
		cl.take()
		w.Talk(id, n.id)
		if !strings.Contains(fmtMsgs(cl.take()), "清除") {
			t.Error("expected original over-level warning")
		}
		exChar(w, id, func(p *entity) {
			if p.pets.Pets[0] != nil {
				t.Error("unexpected change to original over-level rule")
			}
		})
	}
}

func TestResidentMarefiaCollectsUsefulNecklace(t *testing.T) {
	w, _, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "king/event69_7")
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA"); catalog != "" {
			if _, err := w.LoadAIResidentScripts(catalog); err != nil {
				t.Error(err)
				return
			}
		}
		actor := w.aiActors.profiles[aiCompanionProfiles]
		actor.char.Level = 90
		e := w.placeAIActor(actor, n.floor, n.x+1, n.y)
		p := w.petFromEnemy(g.Battle.Enemies[1479])
		p.Owner = e.char.ID
		p.Level = 73
		p.Alloc = [4]int{40, 40, 40, 40}
		slot := w.addPet(e, p)
		for _, flag := range []int{4, 69, 70} {
			e.setEventDone(flag)
		}
		e.inv = &inventory{}
		e.inv[9] = w.newItem(g.Items[19624])
		e.inv[10] = w.newItem(g.Items[19625])
		if w.feedResidentMarefia(e) {
			t.Error("spent last stone")
		}
		e.inv[11] = w.newItem(g.Items[19625])
		// Choose a fixture seed for the pure necklace in the native nine-entry pool.
		for seed := uint64(0); ; seed++ {
			if rand.New(rand.NewPCG(1245, seed)).IntN(9) == 0 {
				w.rnd = rand.New(rand.NewPCG(1245, seed))
				break
			}
		}
		if !w.stepResidentUsefulItems(e) || w.countItem(e, 19625) != 1 || w.countItem(e, 19629) != 1 {
			t.Errorf("socket failed: stone=%d necklace=%d", w.countItem(e, 19625), w.countItem(e, 19629))
			return
		}
		if !w.feedResidentMarefia(e) || w.countItem(e, 19629) != 0 || p.Alloc != [4]int{40, 40, 42, 40} || parsePets(actor.char.Pets).Pets[slot].Alloc != p.Alloc {
			t.Errorf("resident necklace choice failed: %v", p.Alloc)
		}
	})
}

func TestMilestoneStoneStop(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		a := w.aiActors.profiles[aiCompanionProfiles]
		a.char.Level = 140
		e := w.placeAIActor(a, fishingVillage, 48, 50)
		e.inv = &inventory{}
		e.inv[9] = w.newItem(g.Items[19624])
		e.setEventDone(70)
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner = e.char.ID
		m.Level, m.LimitLevel = 70, 75
		m.Alloc = [4]int{50, 48, 50, 50}
		e.pets.Pets[1] = m
		if w.needsCampaignStones(e, m) {
			t.Error("ordinary profile opted into full-stone trial")
		}
		w.aiActors.petFirstCampaign = true
		for _, level := range []int{20, 25, 30, 35, 40, 44, 45, 55, 59, 60, 70} {
			m.Level = level
			if w.reservedMarefiaFordTrip(e) != (level >= 25 && level < 60) {
				t.Error("wrong Ford reservation", level)
			}
		}
		if !w.needsCampaignStones(e, m) || w.residentMarefiaTrainee(e, m) {
			t.Error("practice with missing growth")
		}
		m.Level = 73
		e.inv[10] = w.newItem(g.Items[19631])
		if !w.feedResidentMarefia(e) || w.needsCampaignStones(e, m) || m.Alloc != [4]int{50, 50, 50, 50} || e.inv[10] != nil {
			t.Error("last safe feed", m.Alloc)
		}
		m.Level = 74
		m.Alloc[1] = 48
		e.inv[10] = w.newItem(g.Items[19631])
		if w.feedResidentMarefia(e) || e.inv[10] == nil || m.Alloc[1] != 48 {
			t.Error("wasted necklace")
		}
	})
}
