package world

import "testing"

func TestMarefiaReferences(t *testing.T) {
	w, _, g := setup(t)
	rows := MarefiaReferences(g.PetTalk)
	if len(rows) != 29 {
		t.Fatal("expected 14+15 increases", len(rows))
	}
	common := map[int]int{20: 1200, 30: 4000, 35: 20301, 40: 3300, 45: 21201, 50: 20105, 55: 6000, 60: 31901, 65: 30703, 70: 31201, 75: 40}
	for gen, template := range []int{718, 401} {
		for level := 10; level <= 75; level += 5 {
			floors := []int{common[level]}
			switch level {
			case 10:
				floors = []int{1000 + gen*2000}
			case 15:
				floors = []int{1400 + gen*2000}
			case 25:
				if gen == 0 {
					floors = []int{5542}
				} else {
					floors = []int{5577, 5578}
				}
			}
			for _, floor := range floors {
				r := rows[0]
				rows = rows[1:]
				dest, next := w.marefiaScenery(template, level, floor)
				if dest != floor || r.Generation != gen+1 || r.Floor != floor || r.Level != level || r.NextLimit != min(level+5, 79) || r.NextLimit != next || (r.FreeBag == 3) != (level == 65) || r.Action == "" {
					t.Fatalf("unexpected %d %d %d %+v", gen+1, level, floor, r)
				}
			}
		}
	}
}
