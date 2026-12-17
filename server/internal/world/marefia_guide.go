package world

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Keep unqualified questions ("MM", acquisition, rebirth) on their usual
// paths. Nearby chat and private replies use only the public rule table.
var mmQuestion = regexp.MustCompile(`^(一代|二代)?(MM|玛[蕾雷]菲[雅亚])(一代|二代)?([0-9]{1,2})级?(看风景|解限|去哪|去哪看风景|哪里看风景)?$`)

func (w *World) publicFieldGuide(text string) (residentGuideExcerpt, bool) {
	q := strings.TrimRight(strings.ToUpper(strings.Join(strings.Fields(text), "")), "？?。！!")
	match := mmQuestion.FindStringSubmatch(q)
	if match == nil || w.game == nil {
		return publicGameGuide(text)
	}
	if match[1] != "" && match[3] != "" && match[1] != match[3] {
		return residentGuideExcerpt{}, false
	}
	gen := match[1]
	if gen == "" {
		gen = match[3]
	}
	level, _ := strconv.Atoi(match[4])
	var floors [2][]string
	var next int
	retry := false
	for _, r := range MarefiaReferences(w.game.PetTalk) {
		if r.Level != level || gen == "一代" && r.Generation != 1 || gen == "二代" && r.Generation != 2 {
			continue
		}
		floors[r.Generation-1] = append(floors[r.Generation-1], strconv.Itoa(r.Floor))
		next = r.NextLimit
		retry = retry || r.Floor == 5578
	}
	if next == 0 {
		return residentGuideExcerpt{}, false
	}
	var places []string
	for i, name := range []string{"一代", "二代"} {
		if len(floors[i]) > 0 {
			places = append(places, name+"去地图 "+strings.Join(floors[i], " 或 "))
		}
	}
	msg := fmt.Sprintf("MM 等级和上限均为 %d 时，%s。%s", level, strings.Join(places, "，"), sceneryAction(next))
	if retry {
		msg += "5578 若只听到提示且上限未变，可再对话。"
	}
	return residentGuideExcerpt{Title: "玛蕾菲雅看风景", Text: msg}, true
}
