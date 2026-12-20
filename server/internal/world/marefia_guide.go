package world

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Keep unqualified questions ("MM", acquisition, rebirth) on their usual
// paths. Nearby chat and private replies use only the public rule table.
var mmQuestion = regexp.MustCompile(`^(一代|二代)?(MM|玛[蕾雷]菲[雅亚])(一代|二代)?([0-9]{1,2})级?(看风景|解限|去哪|去哪看风景|哪里看风景)?$`)

// LoadMarefiaGuide snapshots only public numeric facts before the brain
// starts. Do not retain NPC dialogue or a pointer into a running world.
func (b *AIActorBrain) LoadMarefiaGuide(talk map[int]string) int {
	b.marefiaGuide = MarefiaReferences(talk)
	return len(b.marefiaGuide)
}

func marefiaQuestion(text string) []string {
	q := strings.TrimRight(strings.ToUpper(strings.Join(strings.Fields(text), "")), "？?。！!")
	return mmQuestion.FindStringSubmatch(q)
}

func NeedsMarefiaGuide(text string) bool { return marefiaQuestion(text) != nil }

func (w *World) publicFieldGuide(text string) (residentGuideExcerpt, bool) {
	if w.aiActors != nil && w.aiActors.brain != nil {
		if notes := w.aiActors.brain.materialAnswer(text); len(notes) == 1 {
			return notes[0], true
		}
	}
	match := marefiaQuestion(text)
	if match == nil || w.game == nil {
		return publicGameGuide(text)
	}
	return marefiaFieldGuide(match, MarefiaReferences(w.game.PetTalk))
}

func marefiaFieldGuide(match []string, rows []MarefiaFact) (residentGuideExcerpt, bool) {
	if match[1] != "" && match[3] != "" && match[1] != match[3] {
		return residentGuideExcerpt{}, false
	}
	gen := match[1]
	if gen == "" {
		gen = match[3]
	}
	level, _ := strconv.Atoi(match[4])
	if gen == "一代" && level >= 26 && level < 30 {
		for _, row := range rows {
			if row.Generation == 1 && row.Level == 25 && row.NextLimit == 30 && row.Floor == 5542 {
				return residentGuideExcerpt{Title: "玛蕾菲雅返岛练级", Text: poruReturnAdvice + poruPracticeAdvice + kaluAdvice}, true
			}
		}
	}
	var floors [2][]string
	var next int
	retry := false
	kinzo := false
	var practice MarefiaPractice
	for _, r := range rows {
		if r.Level != level || gen == "一代" && r.Generation != 1 || gen == "二代" && r.Generation != 2 {
			continue
		}
		floors[r.Generation-1] = append(floors[r.Generation-1], strconv.Itoa(r.Floor))
		next = r.NextLimit
		if r.Practice.SoloItem != 0 {
			practice = r.Practice
		}
		retry = retry || r.Floor == 5578
		kinzo = kinzo || kinzoDestination(level, r.Floor)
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
	if level >= 65 {
		msg += mmStoneRule
	}
	if level == 60 && (slices.Contains(floors[0], "31901") || slices.Contains(floors[1], "31901")) {
		msg += quarrySafetyAdvice
	}
	if level == 65 {
		msg = mmDoorAdvice + msg
	} else if level == 60 {
		msg = mmGateAdvice + msg
	}
	if practice.SoloItem != 0 {
		msg += practice.publicAdvice(next)
	}
	if level == 15 && next == 20 && slices.Contains(floors[0], "1400") {
		msg += "一代若在渔村，" + mmKatanApproachHint
	}
	if level == 20 && next == 25 && len(floors[0]) > 0 && floors[0][0] == "1200" {
		msg += kelPracticeAdvice
	}
	if level == 25 && next == 30 && len(floors[0]) > 0 && floors[0][0] == "5542" {
		msg += "一代解限后，" + poruPracticeAdvice + kaluAdvice + poruReturnAdvice + mmFordSupplyAdvice
	}
	if level == 30 && next == 35 && slices.Contains(floors[0], "4000") {
		msg += "一代" + kaluAdvice
	}
	if kinzo {
		msg += kinzoAdvice
	}
	if retry {
		msg += "5578 若只听到提示且上限未变，可再对话。"
	}
	return residentGuideExcerpt{Title: "玛蕾菲雅看风景", Text: msg}, true
}
