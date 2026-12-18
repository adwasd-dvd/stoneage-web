package world

import (
	"strings"
	"testing"
)

func TestMarefiaStoneProgress(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mm-stones", 5000, 45, 53)
	e := &entity{char: c, inv: &inventory{}, pets: &petBag{Battle: -1, Ride: -1}, floor: 5000}
	const values = "49/47/46/50"
	for _, temp := range []int{transPetRebel, transPetRebl2} {
		m := &Pet{TempNo: temp, Owner: c.ID, Level: 73, LimitLevel: 75, HP: 10, Alloc: [4]int{49, 47, 46, 50}}
		e.pets.Pets[0] = m
		for _, level := range []int{73, 74, 79} {
			m.Level = level
			if level == 79 {
				m.LimitLevel = 79
			}
			_, hint := w.marefiaJourney(e)
			if !strings.Contains(hint, values) || strings.Contains(hint, "只会消耗") != (level >= 74) || strings.Contains(hint, "补到 50") != (level < 74) {
				t.Fatal(level, hint)
			}
		}
		m.Owner++
		if _, h := w.marefiaJourney(e); strings.Contains(h, values) {
			t.Fatal("foreign pet")
		}
		m.Owner--
		m.Alloc = [4]int{50, 50, 50, 50}
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "已满石") {
			t.Fatal(h)
		}
	}
	var b AIActorBrain
	b.LoadMarefiaGuide(g.PetTalk)
	for _, q := range []string{"mm 满石？", "玛蕾菲雅怎么吃石", "二代MM成长项链", "一代MM70级去哪", "MM75级"} {
		note, ok := w.publicFieldGuide(q)
		hits := b.QueryGuide(q)
		if !ok || len(hits) != 1 || hits[0].Excerpt != note.Text || !strings.Contains(note.Text, mmStoneRule) || strings.Contains(note.Text, values) {
			t.Fatal(q, note, hits)
		}
	}
	for _, r := range b.marefiaGuide {
		if strings.Contains(r.Action, mmStoneRule) != (r.Level >= 65) {
			t.Fatal(r)
		}
	}
}
