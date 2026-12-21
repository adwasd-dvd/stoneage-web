package world

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

const playerCaptureSearchTime = time.Hour

type babyHuntSpot struct {
	floor, x, y, temp, minLevel int
	area                        int
}

// Public entries have a verified native encounter area. Routes with a
// village exit can also start inside that village.
var babyHuntSpots = [...]babyHuntSpot{
	{floor: 200, x: 432, y: 630, temp: 191, minLevel: 18, area: 150},
	{floor: 200, x: 352, y: 693, temp: 192, minLevel: 18, area: 147},
	{floor: 300, x: 242, y: 364, temp: 193, minLevel: 30, area: 308},
	{floor: 300, x: 511, y: 93, temp: 92, minLevel: 30, area: 314},
	{floor: 300, x: 445, y: 112, temp: 94, minLevel: 30, area: 315},
	{floor: 31301, x: 33, y: 43, temp: 787, minLevel: 48},
	{floor: 817, x: 326, y: 28, temp: 1095, minLevel: 63, area: 1028},
	{floor: 7025, x: 143, y: 108, temp: 89, minLevel: 65, area: 1104},
	{floor: 7025, x: 99, y: 116, temp: 80, minLevel: 65, area: 1109},
	{floor: 7025, x: 99, y: 116, temp: 768, minLevel: 75, area: 1109},
	{floor: 60054, x: 46, y: 18, temp: 812, minLevel: 120, area: 877},
}

type playerAssistCapture struct {
	doctor    bool
	approach  *doctorApproach
	spot      babyHuntSpot
	name      string
	startedAt time.Time
	caught    bool
}

func (spot babyHuntSpot) assistID() string {
	return fmt.Sprintf("capture:%d", spot.temp)
}

func (spot babyHuntSpot) villageExit() activities.Route {
	switch spot.floor {
	case 200:
		return activities.Route{Floor: 3300, At: [2]int{43, 67}, To: 200, Action: "walk"}
	case 300:
		if spot.temp == 193 {
			return activities.Route{Floor: 5000, At: [2]int{28, 34}, To: 300, Action: "walk"}
		}
		return activities.Route{Floor: 5100, At: [2]int{50, 38}, To: 300, Action: "walk"}
	default:
		return activities.Route{}
	}
}

func (spot babyHuntSpot) huntRoute() activities.Route {
	route := activities.Route{Floor: spot.floor, At: [2]int{spot.x, spot.y}, Encounter: spot.area}
	if spot.floor == 200 {
		// The south road crosses the foothills before it rejoins the northbound path.
		route.Checkpoints = []activities.Point{{497, 766}, {449, 763}, {405, 761}, {368, 760}, {364, 745},
			{373, 728}, {388, 700}, {421, 698}, {445, 691}, {456, 669}, {466, 644}, {459, 627}}
		if spot.temp == 192 {
			route.Checkpoints = append(route.Checkpoints, activities.Point{440, 635}, activities.Point{434, 661},
				activities.Point{406, 683}, activities.Point{362, 685})
		}
		route.ExactCheckpoints = true
	} else if spot.temp == 193 {
		// Follow the verified ASSA route from the Fordel village exit to area 308.
		route.Checkpoints = []activities.Point{{232, 428}, {232, 426}, {232, 424}, {232, 422}, {232, 420}, {232, 418},
			{233, 417}, {234, 416}, {235, 415}, {235, 413}, {235, 411}, {236, 410}, {236, 409}, {236, 408},
			{237, 408}, {237, 406}, {237, 404}, {237, 402}, {237, 400}, {239, 399}, {241, 398}, {243, 396},
			{245, 394}, {245, 392}, {245, 390}, {245, 388}, {244, 387}, {243, 386}, {242, 385}, {241, 384},
			{240, 383}, {239, 382}, {238, 381}, {236, 380}, {234, 379}, {234, 377}, {234, 375}, {234, 373},
			{234, 371}, {234, 369}, {234, 367}, {235, 366}, {236, 365}, {237, 364}, {238, 363}, {240, 363},
			{242, 363}, {242, 364}}
		route.ExactCheckpoints = true
	}
	return route
}

func (w *World) playerCaptureDestination(id string) (babyHuntSpot, string, bool) {
	if w.game.Battle != nil {
		for _, k := range katanHunts {
			if k.spot().assistID() == id && w.game.Battle.Temps[k.temp] != nil {
				return k.spot(), k.pet, true
			}
		}
		if id == doctorKatanSpot.assistID() {
			if def := w.game.Battle.Temps[74]; def != nil {
				return doctorKatanSpot, def.Name, true
			}
		}
		for _, spot := range babyHuntSpots {
			if spot.area != 0 && spot.assistID() == id {
				if template := w.game.Battle.Temps[spot.temp]; template != nil {
					return spot, template.Name, true
				}
			}
		}
	}
	return babyHuntSpot{}, "", false
}

func (w *World) playerCaptureApproach(e *entity, spot babyHuntSpot) (residentTrainingDestination, bool) {
	if spot.temp != 812 || e.floor == spot.floor {
		return residentTrainingDestination{}, false
	}
	d, ok := w.importedAssistRoutes[goldCaveAssistImportID]
	if !ok || d.script == nil || d.floor != spot.floor || !d.script.IncludesFloor(e.floor) {
		return residentTrainingDestination{}, false
	}
	// Bind the alternate airport ticket to this run only. The script uses
	// a name shared by two tickets, so compare the actual landing as well.
	if e.aiActor == nil && playerTrainingTicket(e, d) == 20148 && !w.hasItem(e, 20148) && w.hasItem(e, 20593) && w.goldCaptureTeamTicket() {
		route := *d.script
		route.Steps = slices.Clone(route.Steps)
		route.Steps[0].Item = 20593
		d.script = &route
	}
	// The capture prompt covers the approach only up to its displayed level.
	// Keep harder requirements and the shared route intact.
	if d.level <= spot.minLevel && w.playerRouteLevelAdvice(e, d) {
		d.level = 0
	}
	return d, true
}

func (w *World) goldCaptureTeamTicket() bool {
	single, team := w.game.Items[20148], w.game.Items[20593]
	if single == nil || team == nil || single.Name != team.Name || !validAssistTicket(single, 7000) || !validAssistTicket(team, 7000) {
		return false
	}
	a, b := strings.Fields(single.Argument), strings.Fields(team.Argument)
	return a[0] == "0" && b[0] == "1" && slices.Equal(a[1:], b[1:])
}

func (w *World) playerCaptureGaps(e *entity, spot babyHuntSpot) entryGaps {
	var g entryGaps
	add := func(id int) {
		if id != 0 && !w.hasItem(e, id) {
			g.missing = append(g.missing, itemShortfall(activities.ContractItem{ID: id, Name: w.itemDefName(id)}, 0))
		}
	}
	if approach, ok := w.playerCaptureApproach(e, spot); ok {
		add(playerTrainingTicket(e, approach))
	}
	for _, id := range captureNeeds[spot.temp] {
		add(id)
	}
	if len(g.missing) == 0 || e.aiActor != nil {
		return g
	}
	// Check that buying just these items would clear every mandatory gate.
	// Never roll real items or mutate the bag while rendering a catalog.
	preview, bag := *e, *e.inv
	preview.inv = &bag
	for _, gap := range g.missing {
		if w.addItem(&bag, &Item{ID: gap.Item.ID}) < 0 {
			return g
		}
	}
	code, _ := w.playerCaptureCheck(&preview, spot, false)
	g.fillable = code == ""
	return g
}

func (w *World) playerCaptureEntry(e *entity, spot babyHuntSpot, name string) proto.AssistScript {
	village := w.game.Floors[spot.villageExit().Floor]
	outdoors := w.game.Floors[spot.floor]
	entry := proto.AssistScript{ID: spot.assistID(), Title: "捕捉 Lv.1 " + name, Category: "抓宠", Native: true,
		Purpose:     "捕获指定的 1 级野宠并在入栏后停止",
		MaterialIDs: slices.Clone(captureNeeds[spot.temp])}
	code, detail := w.playerCaptureCheck(e, spot, false)
	entry.Reason = detail
	if approach, ok := w.playerCaptureApproach(e, spot); ok && e.party == nil && e.pets.freeCount() > 0 {
		if ticket := playerTrainingTicket(e, approach); ticket > 0 && !w.hasItem(e, ticket) {
			entry.Reason = "出发前请准备" + w.itemDefName(ticket)
		}
	}
	if code == assistReasonConfirmation {
		entry.StartAnyway = true
		entry.Gaps = []proto.AssistGap{{Kind: string(shortfallLevelLow), Name: detail, Have: e.char.Level, Need: spot.minLevel, Remedy: "可确认后尝试，沿途遇敌和捕捉仍按原规则处理"}}
	}
	for _, id := range entry.MaterialIDs {
		entry.Materials = append(entry.Materials, w.itemDefName(id)+" ×1")
	}
	if outdoors != nil {
		departure := "到达" + outdoors.Name + "后启动脚本"
		if village != nil {
			departure = "从" + village.Name + "出发，或从" + outdoors.Name + "继续"
		}
		if approach, ok := w.playerCaptureApproach(e, spot); ok {
			departure = "沿已核对的原生路线进入" + outdoors.Name
			if ticket := playerTrainingTicket(e, approach); ticket != 0 {
				if ticket == 20593 {
					departure += "，使用团体机票前会单独询问"
				} else {
					entry.Ticket = w.itemDefName(ticket)
				}
			}
		}
		entry.Steps = []string{departure,
			"捕获率取决于幼宠血量与人物魅力。准备会「手下留情」且忠诚度至少 80 的战宠可安全削弱目标",
			fmt.Sprintf("走到原生遇敌区 (%d,%d)，保护 Lv.1 %s", spot.x, spot.y, name),
			"按原生规则捕捉，目标入栏后停止。本轮最多寻找一小时，可随时暂停"}
	}
	return entry
}

func (w *World) playerCaptureCheck(e *entity, spot babyHuntSpot, confirmed bool) (assistTaskReason, string) {
	if reason := w.playerCaptureBlock(e, spot); reason != "" {
		return assistReasonUnavailable, reason
	}
	if e.char.Level < spot.minLevel {
		if e.aiActor != nil {
			return assistReasonUnavailable, fmt.Sprintf("达到 %d 级后可启用此抓宠路线", spot.minLevel)
		}
		if !confirmed {
			return assistReasonConfirmation, fmt.Sprintf("抓宠路线建议 %d 级，当前 %d 级", spot.minLevel, e.char.Level)
		}
	}
	return "", ""
}

// Check mandatory prerequisites before offering a level override.
func (w *World) playerCaptureBlock(e *entity, spot babyHuntSpot) string {
	if e.party != nil {
		return "抓宠脚本需要单独行动"
	}
	if e.pets.freeCount() == 0 {
		return "请留出一个宠物栏空位"
	}
	if k := spot.fishTarget(); k != nil {
		return w.fishHuntBlock(e, *k)
	}
	if spot == doctorKatanSpot {
		return w.doctorHuntBlock(e)
	}
	exit := spot.villageExit()
	if approach, ok := w.playerCaptureApproach(e, spot); ok {
		if reason := w.playerTrainingBlock(e, approach); reason != "" {
			return reason
		}
	} else if e.floor != spot.floor && (exit.Floor == 0 || e.floor != exit.Floor) {
		if outdoors := w.game.Floors[spot.floor]; outdoors != nil {
			if village := w.game.Floors[exit.Floor]; village != nil {
				return "请先到" + village.Name + "或" + outdoors.Name
			}
			return "请先到" + outdoors.Name
		}
		return "请先到抓宠地图"
	}
	if e.floor == exit.Floor {
		if warp, ok := w.game.WarpAt(exit.Floor, exit.At[0], exit.At[1]); !ok || warp.ToFloor != exit.To {
			return "本服村口入口不可用"
		}
	}
	for _, id := range captureNeeds[spot.temp] {
		if !w.hasItem(e, id) {
			return "缺少原生捕捉道具：" + w.itemDefName(id)
		}
	}
	route := spot.huntRoute()
	if !w.activityEncounterEnabled(e, route) {
		return "本线路无法在指定区域遇敌，请核对驱魔状态"
	}
	area := w.game.Battle.AreaAt(spot.floor, spot.x, spot.y)
	if !w.residentAreaOffersBaby(e, *area, spot.temp) {
		return "当前条件下原生怪群不会出现该幼宠"
	}
	return ""
}

func (w *World) stepPlayerAssistCapture(e *entity, task *playerAssistTask) {
	run := task.capture
	if _, reason := w.playerCaptureCheck(e, run.spot, task.start.StartAnyway); reason != "" {
		w.pausePlayerAssistTask(e, reason)
		return
	}
	if hp, _ := w.maxHPMP(e); e.char.HP >= 0 && e.char.HP*2 < hp {
		if !w.tickAssistRecovery(e) {
			w.pausePlayerAssistUntil(e, assistReasonPlayerHP, "体力不足，请恢复后继续抓宠",
				assistResumeCondition{charHP: e.assistResumePercent(50)})
		}
		return
	}
	spot := run.spot
	if run.approach != nil && w.stepDoctorApproach(e, task) {
		return
	}
	if approach, ok := w.playerCaptureApproach(e, spot); ok {
		// Rebind after a ticket swap, never carrying consent across ticket IDs.
		if task.training == nil || playerTrainingTicket(e, approach) != playerTrainingTicket(e, task.training.destination) {
			task.training = &playerAssistTraining{destination: approach, step: -1}
		}
		w.stepPlayerAssistTraining(e, task)
		return
	}
	task.training = nil
	if e.floor != spot.floor {
		exit := spot.villageExit()
		task.sendStatus(e, "running", "沿村口原生出口前往抓宠地图", false)
		w.walkPlayerAssistRoute(e, task, exit, aiWaypoint{x: exit.At[0], y: exit.At[1], exitFloor: exit.To})
		return
	}
	goal := aiWaypoint{x: spot.x, y: spot.y}
	if !goal.reached(e.x, e.y) {
		// The reviewed gold-cave capture entrance connects two parts of
		// the same floor that cannot be joined by ordinary walking.
		if spot.temp == 812 && len(w.findAIResidentPath(e, e.x, e.y, goal, 0, false)) == 0 {
			const doorX, doorY = 56, 38
			warp, ok := w.game.WarpAt(spot.floor, doorX, doorY)
			if !ok || warp.Free != "" || warp.ToFloor != spot.floor || warp.ToX != 45 || warp.ToY != 27 {
				w.pausePlayerAssistTask(e, "金暴洞原生捕捉入口已变更")
				return
			}
			task.sendStatus(e, "running", "通过金暴洞内的原生捕捉入口", false)
			w.walkPlayerAssistRoute(e, task, activities.Route{Floor: spot.floor, To: spot.floor,
				At: activities.Point{doorX, doorY}, Action: "walk"}, aiWaypoint{x: doorX, y: doorY, exitFloor: spot.floor})
			return
		}
		task.sendStatus(e, "running", "前往 "+run.targetName()+" 的遇敌点", false)
		w.walkPlayerAssistRoute(e, task, spot.huntRoute(), goal)
		return
	}
	if run.startedAt.IsZero() {
		run.startedAt = w.now()
	}
	if w.now().Sub(run.startedAt) >= playerCaptureSearchTime {
		w.pausePlayerAssistTask(e, "本轮仍未捕获目标，可以整备后继续")
		return
	}
	task.sendStatus(e, "running", "原地寻找 "+run.targetName(), false)
	w.assistStationary(e, &task.nextEncounter)
}

func (spot babyHuntSpot) matchesBattle(ft *fight) bool {
	area := ft.room.practiceArea
	return !ft.room.pvp && ft.room.npc == nil && len(ft.room.members) == 1 &&
		area != nil && area.Floor == spot.floor && area.Index == spot.area
}

func (w *World) recordPlayerAssistCapture(e *entity, target *battle.Fighter, pet *Pet) {
	if task := e.assistTask; task != nil && task.capture != nil &&
		task.capture.spot.matchesBattle(e.fight) && task.capture.matchesLevel(target.Level) &&
		target.Seed != nil && target.Seed.TempNo == task.capture.spot.temp {
		if !task.capture.caught && task.capture.doctor {
			w.bindDoctorCatch(e, pet)
		}
		task.capture.caught = true
	}
}
