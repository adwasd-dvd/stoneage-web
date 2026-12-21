package world

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"sa/server/internal/activities"
)

// Only report explicit level-cap steps in ptalk01/06. The second generation
// can visit either of two floors at level 25. PET_Talkfunc remains authoritative.
func (w *World) marefiaScenery(template, level, here int) (floor, next int) {
	if level < 10 || level >= 79 || w.game == nil {
		return
	}
	for seg := range strings.SplitSeq(w.game.PetTalk[template], "OVER") {
		l, f, n := sceneryStep(seg, level)
		if l != level {
			continue
		}
		floor, next = f, n
		if f == here {
			return
		}
	}
	return
}

// Keep the dialogue order for resident planning, including both second-
// generation destinations at 25. Never treat a negative FLOOR hint as a goal.
func sceneryStep(seg string, wanted int) (level, floor, next int) {
	// Accept only the documented ptalk01/06 rule shape. A new prerequisite
	// or side effect must not turn into unconditional public travel advice.
	seg = strings.Trim(seg, "|")
	tag, rest, ok := strings.Cut(seg, "|")
	if !ok || !strings.HasPrefix(tag, "EVENTRUN") || !strings.HasSuffix(tag, ":") {
		return
	}
	if id, err := strconv.Atoi(tag[len("EVENTRUN") : len(tag)-1]); err != nil || id < 0 {
		return
	}
	rest, ok = strings.CutPrefix(rest, "FREE:LV>0|PET:LV=")
	if !ok {
		return
	}
	levelText, rest, ok := strings.Cut(rest, "|FLOOR:")
	if !ok {
		return
	}
	l, err := strconv.Atoi(levelText)
	if err != nil || l < 10 || l > 75 || l%5 != 0 || wanted != 0 && l != wanted || strconv.Itoa(l) != levelText {
		return
	}
	floorText, rest, ok := strings.Cut(rest, "|LimitLevel:")
	if !ok {
		return
	}
	f, err := strconv.Atoi(floorText)
	if err != nil || f <= 0 || f > 2147483647 || strconv.Itoa(f) != floorText {
		return
	}
	capText, rest, _ := strings.Cut(rest, "|")
	n := min(79, l+5)
	if capText != strconv.Itoa(n) {
		return
	}
	if l == 65 {
		items, tail, _ := strings.Cut(rest, "|")
		if items != "AddItem:19688,19688,19688" {
			return
		}
		rest = tail
	}
	if rest != "" && (!strings.HasPrefix(rest, "TalkMsg:") || strings.Contains(rest, "|")) {
		return
	}
	return l, f, n
}

// Only numeric facts and fixed instructions are public. No dialogue text,
// inventory, script availability or claim of successful advancement.
type MarefiaFact struct {
	Generation int             `json:"generation"`
	Level      int             `json:"level"`
	Floor      int             `json:"floor"`
	NextLimit  int             `json:"nextLimit"`
	FreeBag    int             `json:"freeBag"`
	Practice   MarefiaPractice `json:"practice,omitzero"`
	Action     string          `json:"action"`
}

func MarefiaReferences(talk map[int]string) []MarefiaFact {
	rows := make([]MarefiaFact, 0, 29)
	for i, template := range []int{transPetRebel, transPetRebl2} {
		for seg := range strings.SplitSeq(talk[template], "OVER") {
			l, f, n := sceneryStep(seg, 0)
			if l == 0 {
				continue
			}
			row := MarefiaFact{Generation: i + 1, Level: l, Floor: f, NextLimit: n, Action: sceneryAdvice(template, l, f, n)}
			if kinzoDestination(l, f) {
				row.Action += kinzoAdvice
			}
			if template == transPetRebel && l == 15 && f == 1400 && n == 20 {
				row.Practice = samugirPractice()
				row.Action += row.Practice.publicAdvice(n)
			}
			if template == transPetRebel && l == 20 && f == 1200 && n == 25 {
				row.Action += kelPracticeAdvice
			}
			if template == transPetRebel && l == 25 && f == 5542 && n == 30 {
				row.Action += poruPracticeAdvice + kaluAdvice + poruReturnAdvice + mmFordSupplyAdvice
			}
			if template == transPetRebel && l == 30 && f == 4000 && n == 35 {
				row.Action += kaluAdvice
			}
			if template == transPetRebel && ((l == 30 && f == 4000 && n == 35) || (l == 35 && f == 20301 && n == 40)) {
				row.Practice = MarefiaPractice{SoloItem: samugirSoloFeather, ReturnSoloItem: jajaSoloFeather, Floor: kelPracticeExit.exitFloor, X: kelPracticeAnchor.x, Y: kelPracticeAnchor.y}
				row.Action += row.Practice.publicAdvice(n)
			}
			if trip := practiceTripFor(n); template == transPetRebel && trip != nil && f == trip.previous() && l == trip.firstLevel() {
				site := trip.site()
				row.Practice = MarefiaPractice{SoloItem: site.item, ReturnSoloItem: trip.item, Floor: site.floor, X: site.anchor.x, Y: site.anchor.y}
				row.Action += trip.publicAdvice()
			}
			if l == 60 && f == 31901 {
				row.Action += quarrySafetyAdvice
			}
			if l == 65 && f == 30703 {
				row.Action = mmDoorAdvice + row.Action
			} else if l == 60 && f == 31901 {
				row.Action = mmGateAdvice + row.Action
			}
			if l == 65 {
				row.FreeBag = 3
			}
			if l >= 65 {
				row.Action += mmStoneRule
			}
			rows = append(rows, row)
		}
	}
	slices.SortFunc(rows, func(a, b MarefiaFact) int {
		if a.Generation != b.Generation {
			return a.Generation - b.Generation
		}
		if a.Level != b.Level {
			return a.Level - b.Level
		}
		return a.Floor - b.Floor
	})
	return slices.Compact(rows)
}

func sceneryAdvice(template, level, floor, next int) string {
	// ptalk06 also matches a clue on 5578. An arrival does not mean success.
	hint := sceneryAction(next)
	if template == transPetRebl2 && level == 25 && floor == 5578 {
		return hint + "若只听到提示且上限未变，可再对话。"
	}
	return hint
}

func sceneryAction(next int) string {
	// EVENTRUN7 gives three flowers before applying LimitLevel in both generations.
	prep := ""
	if next == 70 {
		prep = "先留三个道具空位接收三朵花，再"
	}
	return prep + fmt.Sprintf("由主人将 MM 放在面前，点它对话后收回，确认上限升至 %d 级。", next)
}

func sceneryLevel(id string) int {
	switch id {
	case mmSamugir:
		return 10
	case mmKatanFromCamp, katanSceneryID, mmKakUru, mmKakDodo, mmKakBridge:
		return 15
	case blueSceneryID:
		return 45
	case mineSceneryID:
		return 70
	case mmKelVillage, mmKelFromCamp:
		return 20
	case "s2-2716f66b1dc2", mmReferral, mmRescue:
		return 25
	case forestID:
		return 50
	case qinuiID:
		return 55
	case mmKaluWalk:
		return 30
	case mmQuarry, mmQuarryFull:
		return 60
	case mmDoor, mmDoorFull:
		return 65
	case mmPool:
		return 75
	default:
		if level := kinzoCrossing(id); level != 0 {
			return level
		}
		return kinzoLevel(id)
	}
}

func sceneryTitle(p *activities.Script) string {
	if sceneryLevel(p.ID) != 0 && !strings.HasPrefix(p.Title, "MM · ") {
		return "MM · " + p.Title + " · 到景点"
	}
	return p.Title
}

// A player's chain ending with a sightseeing route still hands the pet back
// to the player. Other stops and explicit training goals keep their own end.
func sceneryEndLevel(p *activities.Script) int {
	if p.Goal != nil {
		return 0
	}
	// Catalog composites may reuse the same road for another purpose
	// (e.g. the preset trip to train pets in Chinui).
	if n := len(p.Segments); n > 0 && strings.HasPrefix(p.ID, assistPlannedPrefix) {
		return sceneryLevel(p.Segments[n-1])
	}
	return sceneryLevel(p.ID)
}

func (w *World) sceneryHandoff(d residentTrainingDestination) string {
	if d.program == nil {
		return ""
	}
	if hint := w.kinzoHandoff(d.program.ID); hint != "" {
		return hint
	}
	level := sceneryEndLevel(d.program)
	if level == 0 {
		return ""
	}
	if level == 15 && d.floor == 3400 {
		if f, next := w.marefiaScenery(transPetRebl2, 15, d.floor); f == d.floor && next > 15 {
			return "仅二代 MM 达到 15 级上限时在此对话，一代请去地图 1400。" + sceneryAction(next)
		}
		return ""
	}
	if level == 25 && (d.floor == 5577 || d.floor == 5578) {
		if f, next := w.marefiaScenery(transPetRebl2, 25, d.floor); f == d.floor && next > 25 {
			return "仅二代 MM 达到 25 级上限时在此对话，一代请去米兰达机场（地图 5542）。若上限未变，请再对话。" + sceneryAction(next)
		}
		return ""
	}
	floor, next := w.marefiaScenery(transPetRebel, level, d.floor)
	if floor != d.floor || next == 0 {
		return ""
	}
	if level == 10 {
		return "仅一代 MM 达到 10 级上限时在此对话，二代请去地图 3000。" + sceneryAction(next)
	}
	if level == 15 {
		return "一代 MM 达到 15 级上限时在此对话，二代请去奇喀喀（地图 3400）。" + sceneryAction(next)
	}
	if level == 25 {
		return "仅一代 MM 达到 25 级上限时在此对话，二代请去飞龙场（地图 5577 或 5578）。" + sceneryAction(next)
	}
	return fmt.Sprintf("MM 达到 %d 级上限时，%s", level, sceneryAction(next))
}

// A registered sightseeing walk can also be used just for travel. Report
// readiness without changing the route contract or authorizing a pet action.
func (w *World) sceneryKnowledge(e *entity, id string) *questKnowledge {
	level := sceneryLevel(id)
	d := w.importedAssistRoutes[id]
	if level == 0 || d.program == nil || d.program.ID != id || sceneryEndLevel(d.program) != level || d.floor <= 0 || e.pets == nil || e.inv == nil {
		return nil
	}
	hint := w.sceneryHandoff(d)
	if hint == "" {
		return nil
	}
	k := &questKnowledge{SceneryLevel: level, SceneryFloor: d.floor, Quest: fmt.Sprintf("玛蕾菲雅 · %d 级看风景", level), Level: e.char.Level, FreeBag: w.freeBagSlots(e)}
	if level == 65 {
		k.NeedFree = 3
	}
	if pet, next := w.residentSceneryPet(e, level, d.floor); pet != nil {
		gen := "一代"
		if pet.TempNo == transPetRebl2 {
			gen = "二代"
		}
		k.Phase = "travel"
		where := fmt.Sprintf("前往地图 %d", d.floor)
		if e.floor == d.floor {
			k.Phase = "at-scenery"
			where = fmt.Sprintf("已在景点地图 %d，对话后请核对等级上限", d.floor)
		}
		k.Next = fmt.Sprintf("本人%s MM 已达 %d 级上限，%s。%s", gen, level, where, sceneryAdvice(pet.TempNo, level, d.floor, next))
		if id == mmKaluWalk {
			if a, _ := w.kaluEntry(e); a.ID != "" {
				k.Next = a.Purpose + k.Next
			}
		}
		if kinzoCrossing(id) != 0 && e.floor != d.floor {
			k.Next += "近藏在场时，停在桥北面南对话，打赢后继续。"
		}
		if retryScenery(id) {
			k.Next += "若只听到伤势提示且上限未变，请先恢复后再对话。"
		}
		if hint := w.mmFlightBlock(e, id); e.floor != d.floor && hint != "" {
			k.Phase, k.Next = "gate", hint
			return k
		}
		if k.FreeBag < k.NeedFree {
			k.Phase = "bag"
			k.Next = fmt.Sprintf("看风景接花还差 %d 个道具空位。", k.NeedFree-k.FreeBag) + k.Next
		}
		return k
	}
	// Prefer a usable pet on this route (above), then one blocked only
	// by crowding, then an alternate destination. Never let bag order
	// turn a different pet's completed step into advice to repeat it.
	var crowded, unavailable, raised, katanReturn, kelPractice, poruPractice bool
	var alternate int
	for slot, p := range e.pets.Pets {
		if level == 25 && d.floor == 5542 && poruRaised(e, p) {
			poruPractice = true
		}
		if level == 20 && d.floor == 1200 && kelPracticeStage(e, p) {
			kelPractice = true
		}
		if level == 15 && d.floor == 1400 && katanPracticeStage(e, p) {
			katanReturn = true
		}
		if p == nil || p.Owner != e.char.ID || p.Away || p.Level != level || (p.TempNo != transPetRebel && p.TempNo != transPetRebl2) {
			continue
		}
		switch {
		case p.LimitLevel > level:
			raised = true
		case p.LimitLevel != level:
			continue
		case !w.sceneryPetAvailable(e, slot, level):
			unavailable = true
		default:
			floor, next := w.marefiaScenery(p.TempNo, level, e.floor)
			if floor == d.floor && e.floor == d.floor && w.petDropBlock(e, slot) != "" {
				crowded = true
			}
			if floor != 0 && next > level && floor != d.floor && (p.TempNo == transPetRebl2 || mmFlightFloor(id) != 0 || level == 15 && d.floor == 3400) {
				alternate = floor
			}
		}
	}
	switch {
	case crowded:
		k.Phase, k.Next = "crowded", "景点附近太拥挤，先在同一地图找个空旷位置，再与 MM 对话。"
	case alternate > 0 && level == 15 && d.floor == 3400:
		k.Phase, k.Next = "other-map", "这条路线只适用于二代 MM。一代 MM 请去地图 1400。"
	case alternate > 0 && mmFlightFloor(id) != 0:
		k.Phase, k.Next = "other-map", "这条路线只适用于二代 MM。一代 MM 请去米兰达机场（地图 5542）。"
	case alternate > 0:
		k.Phase = "other-map"
		k.Next = fmt.Sprintf("这条路线只适用于一代 MM。二代 MM 的 %d 级景点在地图 %d。", level, alternate)
		if level == 15 {
			for _, route := range []string{mmKakUru, mmKakDodo, mmKakBridge} {
				if p := w.importedAssistRoutes[route].program; p != nil && p.Floor == e.floor {
					k.Next += "可选「" + p.Title + "」。"
					break
				}
			}
		}
		if level == 25 {
			k.Next = "这条路线只适用于一代 MM。二代 MM 请去飞龙场（地图 5577 或 5578），在 5578 对话后若上限未变，请再对话。"
			if w.importedAssistRoutes[mmReferral].program != nil {
				if floor, _ := w.mmFlightPass(e); floor != 0 {
					k.Next += fmt.Sprintf("请选米兰达→飞龙场 %d。", floor)
				} else {
					k.Next += mmGateHint
				}
			}
		}
	case unavailable:
		k.Phase, k.Next = "unavailable", "达到当前上限的 MM 暂不能看风景，请先检查体力、委托、骑乘和携带状态。"
	case poruPractice:
		_, hint := w.poruJourney(e)
		k.Phase, k.Next = "raised", hint+kaluAdvice
	case kelPractice:
		k.Phase, k.Next = "raised", "本人一代 MM 已解限至 25 级。"+kelPracticeAdvice
	case katanReturn:
		k.Phase, k.Next = "raised", "本人一代 MM 上限已到 20 级，无需重复解锁。"+w.katanReturnAdvice(e)
	case raised:
		k.NeedFree = 0
		k.Phase, k.Next = "raised", fmt.Sprintf("本人携带的 %d 级 MM 已提高上限，无需重复解锁。", level)
	default:
		k.Phase, k.Next = "prepare", "未找到可在此解锁的本人 MM，仍可运行脚本到达景点。"+hint
	}
	if k.NeedFree > 0 && (k.Phase == "crowded" || k.Phase == "unavailable") {
		k.Next += "接三朵花要留三个道具空位。"
	}
	if k.FreeBag < k.NeedFree {
		k.Next += fmt.Sprintf("还差 %d 个道具空位。", k.NeedFree-k.FreeBag)
	}
	return k
}

func (w *World) sceneryInstruction(e *entity, d residentTrainingDestination) string {
	if d.program != nil && sceneryLevel(d.program.ID) > 0 && w.importedAssistRoutes[d.program.ID].program == d.program {
		if k := w.sceneryKnowledge(e, d.program.ID); k != nil {
			return k.Next
		}
	}
	return w.sceneryHandoff(d)
}

func (t *playerAssistTask) sceneryGuide() string {
	if t.training == nil || len(t.training.chain) != 0 || t.training.goal != nil {
		return ""
	}
	p := t.training.destination.program
	if p == nil || p.ID != t.start.ID || sceneryLevel(p.ID) == 0 {
		return ""
	}
	return p.ID
}
