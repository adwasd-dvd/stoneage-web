package world

import (
	"strings"
	"testing"
)

func TestGuidePetGrowth(t *testing.T) {
	rows := PetGrowthReferences()
	if len(rows) != 153 || len(rows) != len(residentPetReferences) {
		t.Fatal(len(rows))
	}
	for i, r := range rows {
		if i > 0 && rows[i-1].Pet >= r.Pet {
			t.Fatal(r)
		}
		g := [4]float64{r.ReferenceHP, r.ReferenceAttack, r.ReferenceDefense, r.ReferenceSpeed}
		if g != residentPetReferences[r.Pet].Growth {
			t.Fatal(r)
		}
		for _, v := range g {
			if v <= 0 {
				t.Fatal(r)
			}
		}
		note, ok := publicGameGuide(r.Pet + "成长")
		if !ok || !strings.Contains(note.Text, r.Pet) || len([]rune(note.Text)) > MaxChatRunes {
			t.Fatal(r, note)
		}
	}
	for _, q := range []string{"成长", "乌力成长", "乌力乌力和未知成长", "乌力乌力和乌力斯坦和黑乌力成长", "乌力乌力在哪抓"} {
		if _, ok := petGrowthGuide(q); ok {
			t.Error(q)
		}
	}
	note, ok := publicGameGuide("乌力乌力 和 乌力斯坦 成长？")
	if !ok || !strings.Contains(note.Text, "乌力乌力 9.815/1.862/1.245/1.535。乌力斯坦 9.7/1.573/1.625/1.042。") {
		t.Fatal(note)
	}
	single, _ := publicGameGuide("乌力乌力成长")
	if dup, ok := publicGameGuide("乌力乌力和乌力乌力成长？"); !ok || dup.Text != single.Text {
		t.Error(dup)
	}
	checkNearbyGuide(t, "乌力乌力成长", "乌力乌力和乌力斯坦成长")
}
