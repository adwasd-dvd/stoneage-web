package world

import (
	"encoding/json"
	"strings"
	"testing"
)

// 融合的栏位都是 omitempty：一般宠物的存档不变，蛋的栏位存得回来（#584）。
func TestPetFusionFieldsSaveRoundTrip(t *testing.T) {
	b, err := json.Marshal(&Pet{TempNo: 1, Name: "乌力"})
	if err != nil {
		t.Fatal(err)
	}
	if s := string(b); strings.Contains(s, "fused") || strings.Contains(s, "egg") {
		t.Fatalf("ordinary pets should not save fusion fields: %s", s)
	}
	egg := &Pet{TempNo: 1045, Fused: 1, Egg: &PetEgg{Target: 1001, Feeds: 40, Last: 1_700_000_000, Nutrient: [4]int{0, 25, 0, 0}}}
	if b, err = json.Marshal(egg); err != nil {
		t.Fatal(err)
	}
	var back Pet
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	if back.Fused != 1 || back.Egg == nil || *back.Egg != *egg.Egg {
		t.Fatalf("egg round trip: %s → %+v", b, back)
	}
}
