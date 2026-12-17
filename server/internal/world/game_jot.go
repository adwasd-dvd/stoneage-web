package world

import (
	"fmt"
	"strings"
)

// JOTStopFact is public itinerary data, not a flight instruction. FullRouteReturnBefore
// describes the full route; a resumed task may already be back in the village.
type JOTStopFact struct {
	Line                  string `json:"line"`
	FlowerDone            bool   `json:"flowerDone"`
	Step                  int    `json:"step"`
	Action                string `json:"action"`
	Floor                 int    `json:"floor"`
	X                     int    `json:"x"`
	Y                     int    `json:"y"`
	Stone                 int    `json:"requiredStone,omitempty"`
	FullRouteReturnBefore bool   `json:"fullRouteReturnBefore"`
}

func jotFact(b, next int) JOTStopFact {
	s := jotRoutes[b][next]
	f := JOTStopFact{Line: []string{"A", "B"}[b], FlowerDone: b == 1, Step: next, Floor: s.floor, X: s.x, Y: s.y, FullRouteReturnBefore: jotFlight(b, next), Action: "报名"}
	if next > 0 {
		f.Stone = 2551 + next
		f.Action = fmt.Sprintf("第%d站", next)
	}
	if next == 13 {
		f.Action = "领奖"
	}
	return f
}

func JOTReferences() []JOTStopFact {
	out := make([]JOTStopFact, 0, 28)
	for b := range jotRoutes {
		for n := range jotRoutes[b] {
			out = append(out, jotFact(b, n))
		}
	}
	return out
}

const jotBranchHint = "送花未完成走A线，已完成走B线。"

func jotGuide(q string) (residentGuideExcerpt, bool) {
	note := residentGuideExcerpt{Title: "南岛环岛 · 加鲁卡"}
	switch q {
	case "南岛环岛", "南岛环岛怎么报名", "南岛环岛怎么选线", "JOT怎么报名":
		f := jotFact(0, 0)
		note.Text = fmt.Sprintf("单人到加加村（%d,%d）报名。%s留一个宠位。中途不要交贝壳改变分线。问“南岛环岛2561”可查任务石对应的两站。", f.X, f.Y, jotBranchHint)
	case "南岛环岛怎么买票", "南岛环岛要多少钱", "南岛环岛要几根羽毛":
		var counts [2]int
		for b := range jotRoutes {
			for n := range jotRoutes[b] {
				if jotFlight(b, n) {
					counts[b]++
				}
			}
		}
		note.Text = fmt.Sprintf("全程返村A线%d次、B线%d次，另留一根备用。优先用加加村单人羽毛，也可用已有集体羽毛。缺票在加加村（%d,%d）按需补单人票，参考每根%d石币，续跑以当前确认为准。", counts[0], counts[1], jotShopX, jotShopY, jotPrice)
	default:
		if !strings.HasPrefix(q, "南岛环岛") && !strings.HasPrefix(q, "#25") {
			return residentGuideExcerpt{}, false
		}
		for n := 1; n < len(jotRoutes[0]); n++ {
			a, b := jotFact(0, n), jotFact(1, n)
			id := fmt.Sprint(a.Stone)
			if q == "#"+id || q == "南岛环岛"+id || q == "南岛环岛任务石"+id || n == 13 && q == "南岛环岛在哪领奖" {
				note.Text = fmt.Sprintf("任务石%d对应%s。%sA线地图%d（%d,%d），B线地图%d（%d,%d）。", a.Stone, a.Action, jotBranchHint, a.Floor, a.X, a.Y, b.Floor, b.X, b.Y)
				break
			}
		}
	}
	return note, note.Text != ""
}
