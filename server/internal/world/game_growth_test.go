package world

import (
	"strconv"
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

func TestGuidePetAlbumNames(t *testing.T) {
	_, _, g := setup(t)
	for _, tc := range []struct {
		guide, album          string
		number, enemy, sprite int
	}{
		{"霍克尔", "霍尔克", 187, 348, 100369}, {"布伊伦斯", "布依伦斯", 207, 1649, 100911},
		{"拉可洛斯", "拉可拉斯", 213, 362, 100383}, {"缪娜", "缪那", 251, 2058, 101443},
	} {
		enemy := g.Battle.Enemies[tc.enemy]
		if enemy == nil {
			t.Fatal(tc)
		}
		temp := g.Battle.Temps[enemy.TempNo]
		if temp == nil || temp.Image != tc.sprite || temp.Name != tc.album {
			t.Fatal(tc, temp)
		}
		if _, ok := residentPetReferences[tc.album]; ok {
			t.Fatalf("alias shadows reference %s", tc.album)
		}
		original, ok := publicGameGuide(tc.guide + "成长")
		if !ok || !strings.Contains(original.Text, tc.album) || !strings.Contains(original.Text, strconv.Itoa(tc.number)) {
			t.Fatal(tc, original)
		}
		for _, q := range []string{tc.album + "成长", tc.guide + "和" + tc.album + "成长"} {
			if note, ok := publicGameGuide(q); !ok || note.Text != original.Text {
				t.Error(q, note)
			}
		}
	}
	for _, q := range []string{"霍尔成长", "风魔兽成长", "霍尔克和成长", "图鉴187成长"} {
		if _, ok := petGrowthGuide(q); ok {
			t.Error(q)
		}
	}
	checkNearbyGuide(t, "霍尔克和缪娜成长", "布依伦斯和拉可拉斯成长", "霍尔克和霍克尔成长")
}
