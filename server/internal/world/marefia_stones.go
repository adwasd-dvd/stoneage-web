package world

import (
	"fmt"
	"regexp"
)

// ITEM_useOtherEditBase updates the four packed CHAR_ALLOCPOINT fields only
// below level 74. The current values cannot reconstruct a feeding history.
const mmStoneRule = "一、二代 MM 的体力、攻击、防御、敏捷成长点各到 50 才算满石。最晚在 73 级用成长项链，74 级起使用仍会消耗，但不再增加成长点。混合项链可能降低其他项。"

var mmStoneQuestion = regexp.MustCompile(`^(一代|二代)?(?i:MM|玛[蕾雷]菲[雅亚])(满石|吃石|怎么吃石|怎么满石|几级前吃石|成长项链|满石条件)$`)

// Keep individual values confined to the owner's handoff.
func mmStoneProgress(m *Pet) string {
	a := m.Alloc
	if a == [4]int{50, 50, 50, 50} {
		return "已满石，四项成长点均为 50。"
	}
	stats := fmt.Sprintf("成长点（体/攻/防/敏）%d/%d/%d/%d。", a[0], a[1], a[2], a[3])
	if m.Level >= 74 {
		return stats + "未满石，使用成长项链只会消耗道具。"
	}
	return stats + "若要满石，升到 74 级前先把四项补到 50。"
}
