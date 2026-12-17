package world

const sotCLastFareHint = "萨村羽毛还可用于最后领奖，若只剩一张，可从第八站步行到第九站，过桥可能需挑战愿藏。"
const sotBranchHint = "已完成龙之巢穴三龙任务走 C 线，未完成走 D 线。D 线领奖不会自动转到 C 线。"

// IslandStopFact exposes public locations, not the player's quest flags.
type IslandStopFact struct {
	Line   string `json:"line"`
	Step   int    `json:"step"`
	Action string `json:"action"`
	Area   string `json:"area"`
	Floor  int    `json:"floor"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Stone  int    `json:"requiredStone,omitempty"`
}

func IslandReferences() []IslandStopFact {
	var stops []IslandStopFact
	for b, line := range []string{"C", "D"} {
		for step, s := range sotStops[b] {
			f := IslandStopFact{Line: line, Step: step, Area: s.area, Floor: s.floor, X: s.x, Y: s.y, Action: "报名"}
			if step > 0 {
				f.Stone = 2574 + step
				f.Action = "答题"
			}
			if step == 13 {
				f.Action = "领奖"
			}
			stops = append(stops, f)
		}
	}
	return stops
}
