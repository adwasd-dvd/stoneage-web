package world

import (
	"fmt"

	"sa/server/internal/activities"
)

type kinzoTrip struct {
	north, road, id, destination string
	level, y, floor              int
}

var kinzoTrips = []kinzoTrip{
	{"s2-55fcabfba6d3", "s2-e61e5ff2e4b8-w2134", "mm-kinzo-35", "拉多拉回廊", 35, 510, 20301},
	{"s2-c51875862d9a", "s2-b6523c8aa9d5-w1615", "mm-kinzo-40", "乌鲁力", 40, 511, 3300},
}

// Share immutable walking instructions, keeping ordinary transport independent
// of pet selection and the arrival conversation.
func withKinzoScenery(programs []*activities.Script) []*activities.Script {
	for _, trip := range kinzoTrips {
		var road *activities.Script
		for _, p := range programs {
			if p.ID == trip.id {
				road = nil
				break
			}
			if p.ID == trip.road {
				road = p
			}
		}
		if road == nil || road.Category != "交通" || road.Floor != 200 ||
			road.Anchor != (activities.Point{479, trip.y}) || road.Contract == nil || road.Contract.Produces.At == nil ||
			road.Contract.Produces.At.Floor != trip.floor || road.Unavailable != "" {
			continue
		}
		p := *road
		p.ID, p.Aliases, p.Category = trip.id, nil, "宠物培养"
		p.Folder = "玛蕾菲雅 › 带MM看风景脚本"
		p.Title = fmt.Sprintf("MM · %d级（近藏桥南到%s） · 到景点", trip.level, trip.destination)
		p.Purpose = fmt.Sprintf("过桥后从地图 200（479，%d）出发，仅带路到%s。", trip.y, trip.destination)
		programs = append(programs, &p)
	}
	return programs
}

func kinzoLevel(id string) int {
	for _, trip := range kinzoTrips {
		if trip.id == id {
			return trip.level
		}
	}
	return 0
}

func kinzoWrongBank(e *entity, id string) bool {
	return kinzoLevel(id) != 0 && (e.floor != 200 || e.y <= 507)
}

const kinzoStart = "请先过近藏桥，在桥南起点单独启动看风景后半程。"

func (w *World) kinzoHandoff(id string) string {
	for _, trip := range kinzoTrips {
		if id != trip.north {
			continue
		}
		text := "这里只到桥北，尚未看风景。近藏在场时面南对话，打赢再过桥。"
		if d := w.importedAssistRoutes[trip.id]; d.program != nil {
			text += fmt.Sprintf("到桥南（479，%d）后选择「%s」。", trip.y, d.program.Title)
		}
		return text
	}
	return ""
}
