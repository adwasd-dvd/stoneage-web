package world

import (
	"fmt"
	"strings"
	"testing"
)

func TestBrothersPublicGuide(t *testing.T) {
	checkNearbyGuide(t, "五兄弟奖励", "五兄弟居民怎么选？", "五兄弟扬奇洛斯怎么领")
	facts := BrothersReferences()
	if len(facts) != 5 {
		t.Fatal(facts)
	}
	var b AIActorBrain
	for i, r := range facts {
		if r.Floor != 31706 || r.Event != 31 || r.RequiredItem != 2517 || r.PetTemplate != [5]int{91, 94, 92, 93, 95}[i] || r.RewardItem != [5]int{2518, 2519, 2520, 2526, 2525}[i] || r.X != [5]int{23, 29, 20, 26, 32}[i] || r.Y != 4 || r.ReferenceHP <= 0 || r.ReferenceAttack <= 0 || r.ReferenceDefense <= 0 || r.ReferenceSpeed <= 0 {
			t.Fatal(r)
		}
		for _, q := range []string{"五兄弟" + r.NPC + "换什么", "五兄弟" + r.Pet + "怎么领？", "五兄弟" + r.Pet + "成长"} {
			hits := b.QueryGuide(q)
			if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, r.Pet) || !strings.Contains(hits[0].Excerpt, fmt.Sprintf("%s（%d,%d）", r.NPC, r.X, r.Y)) || len([]rune(hits[0].Excerpt)) > MaxChatRunes {
				t.Fatal(q, hits)
			}
		}
	}
	for _, q := range []string{"五兄弟任务攻略", "五兄弟利诺恩怎么领", "五兄弟布鲁顿二代怎么领", "布鲁顿", "五兄弟我领过了吗"} {
		if _, ok := publicGameGuide(q); ok {
			t.Fatal(q)
		}
	}
}
