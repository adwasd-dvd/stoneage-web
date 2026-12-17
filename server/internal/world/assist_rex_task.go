package world

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const rexID = playerQuestPrefix + "rex-mine"

type rexPhase int

const (
	rexAccept rexPhase = iota + 1
	rexLicense
	rexMining
	rexSwap
	rexDuel
	rexFinish
	// Never persisted. Keep the existing checkpoint step numbers stable.
	rexFlight
)

const rexFeather = 13067

func (w *World) rexFlightSlot(e *entity) (int, string) {
	return w.singleQuestFlightSlot(e, rexFeather, 5106, "0 5106 20 36", "达那", "，或自行前往达那村")
}

var rexSteps = [...]string{"", "向帖尼姆接委托", "找巴巴洛领采矿证", "三层遇敌取得阿斯玛鲁矿石", "回五层换参加证", "挑战矿工巴卡斯", "把权利书交给帖尼姆换入场证"}

func rexReserved(id int) bool { return id == 2527 || id >= 2533 && id <= 2536 }

func (w *World) rexProgress(e *entity) (rexPhase, string) {
	if e.eventDone(27) || w.hasItem(e, 2527) {
		return 0, "已完成或已有入场证，入场与补票需手动确认"
	}
	if e.party != nil {
		return 0, "请单人进行采矿权之争"
	}
	if e.char.Level < 30 {
		return 0, "请达到 30 级"
	}
	fromGaruna := e.floor == 31205 && hasGarunaProduct(e) && !e.eventNow(27)
	if !fromGaruna && e.floor != 5106 && e.floor != 5100 && e.floor != 300 && (e.floor < 31801 || e.floor > 31805) {
		return 0, "请先前往达那村或阿斯玛鲁矿山"
	}
	permit, ore, ticket, deed := w.countItem(e, 2536), w.countItem(e, 2534), w.countItem(e, 2535), w.countItem(e, 2533)
	bad := "采矿证件与任务进度不符，请核对背包"
	if permit > 1 || ticket > 1 || deed > 1 || ticket+deed > 1 || (ticket+deed > 0 && permit > 0) {
		return 0, bad
	}
	p := rexLicense
	switch {
	case !e.eventNow(27):
		if permit+ore+ticket+deed > 0 {
			return 0, bad
		}
		p = rexAccept
	case deed > 0:
		p = rexFinish
	case ticket > 0:
		p = rexDuel
	case ore > 0:
		// giruev2_2 ACCEPT requires only event 27 and 2534. After a
		// win without a deed, a spare ore can buy another entry.
		p = rexSwap
	case permit > 0:
		p = rexMining
	}
	// Reserve room for loot and the next hand-in. Extra ore from
	// the same encounter stays in the bag after exchanging a single piece.
	slots := 1
	if p <= rexLicense {
		slots = 3
	} else if p == rexMining {
		slots = 2
	}
	if w.freeBagSlots(e) < slots {
		return 0, fmt.Sprintf("请预留 %d 格背包", slots)
	}
	if fromGaruna {
		if _, why := w.rexFlightSlot(e); why != "" {
			return 0, why
		}
		return rexFlight, ""
	}
	return p, ""
}

func (w *World) rexEntry(e *entity) (proto.AssistScript, rexPhase) {
	p, why := w.rexProgress(e)
	a := proto.AssistScript{ID: rexID, Title: "暴龙之路 · 采矿权之争", Folder: "版本任务 › 1.82", Category: "任务", Native: true, Reason: why, Purpose: "30 级起单人从达那出发，建议 65 级以上带战宠和回复药，至少空三格。领到入场证即停。", Steps: rexSteps[1:]}
	if why != "" {
		return a, 0
	}
	remaining := p
	if p == rexFlight {
		a.MaterialIDs = []int{rexFeather}
		a.Materials = []string{"达那村单人羽毛 1 张"}
		a.Steps = append([]string{"用单人羽毛飞往达那村，保留贝壳和卡鲁娜矿石"}, a.Steps...)
		a.Purpose = "从卡鲁娜矿坑飞往达那村。" + a.Purpose
		remaining = rexAccept
	}
	for _, m := range []struct {
		until rexPhase
		id    int
		name  string
	}{{rexSwap, 2536, "巴巴洛的许可证 1 张"}, {rexSwap, 2534, "阿斯玛鲁矿石 1 件"}, {rexDuel, 2535, "参加许可证 1 张（战胜后收走）"}, {rexFinish, 2533, "采掘权利书 1 份"}} {
		if m.id == 2536 && p == rexSwap && !w.hasItem(e, 2536) {
			continue
		}
		if remaining <= m.until {
			a.MaterialIDs = append(a.MaterialIDs, m.id)
			a.Materials = append(a.Materials, m.name)
		}
	}
	return a, p
}

func (w *World) residentRex(e *entity) (proto.AssistScript, float64) {
	nearby := e.floor == 31205 && hasGarunaProduct(e) || e.floor == 5106 || e.floor == 5100 || e.floor >= 31801 && e.floor <= 31805
	if !nearby && !(e.floor == 300 && e.eventNow(27)) || e.char.Level < 65 || !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	a, p := w.rexEntry(e)
	r := e.aiActor.resident
	if a.Reason != "" || r.lastScript == rexID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: rexID}) {
		return a, 0
	}
	if p == rexAccept || p == rexFlight {
		return a, 4.5
	}
	return a, 5.5
}

var rexPeople = [...]struct {
	x, y             int
	fn, file, digest string
}{
	{19, 21, "ExChangeMan", "giiru/event/giruev2_1", "95515dc8aa3648830cd049abca71b1ffdcf148b216d7e27785005d560288feec"},
	{33, 23, "ExChangeMan", "giiru/event/giruev2_2", "818275164db5a77910e09e2731b88c5bcb9b28fb63e5c0e6e49dde6c8af419ce"},
	{26, 23, "NPCEnemy", "300/sb_bac.arg", "fa414d7f9aa836628620ed45ddd235b0cca971ade62f573811e27643e36429d4"},
}

func (w *World) rexPerson(i int) *entity {
	s := rexPeople[i]
	var found *entity
	for _, n := range w.floors[31805] {
		if n.npc == nil || n.hidden() || n.x != s.x || n.y != s.y || !slices.Contains(n.npc.Args, "file:"+s.file) {
			continue
		}
		if found != nil || n.npc.Function != s.fn || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != s.digest {
			return nil
		}
		found = n
	}
	return found
}

func (w *World) rexWalk(e *entity, t *playerAssistTask) {
	var pt classicWalkPoint
	var via []activities.Point
	switch e.floor {
	case 5106:
		pt = classicWalkPoint{17, 49, 5100}
	case 5100:
		pt = classicWalkPoint{39, 53, 300}
	case 300:
		pt = classicWalkPoint{483, 196, 31801}
	case 31801:
		pt = classicWalkPoint{6, 25, 31802}
		via = []activities.Point{{37, 25}, {21, 21}, {12, 41}}
	case 31802:
		pt = classicWalkPoint{30, 39, 31803}
		via = []activities.Point{{22, 15}, {37, 29}}
	case 31803:
		pt = classicWalkPoint{13, 16, 31804}
	case 31804:
		if t.rex == rexMining {
			pt = classicWalkPoint{7, 3, 31803}
			via = []activities.Point{{6, 36}, {16, 28}, {5, 20}, {43, 12}, {43, 4}}
		} else {
			pt = classicWalkPoint{29, 35, 31805}
			via = []activities.Point{{43, 4}, {43, 11}, {5, 11}, {16, 20}, {5, 28}}
		}
	case 31805:
		pt = classicWalkPoint{44, 40, 31804}
	}
	wp := w.game.Warps[e.floor][[2]int{pt.x, pt.y}]
	if pt.to == 0 || wp.ToFloor != pt.to || wp.Free != "" || wp.Period != "" {
		w.finishPlayerAssistTask(e, "stopped", "矿山出口已变动")
		return
	}
	r := activities.Route{Floor: e.floor, At: activities.Point{pt.x, pt.y}, To: pt.to, Checkpoints: via, FallbackCheckpoints: true}
	w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: pt.x, y: pt.y, exitFloor: pt.to})
}

func (w *World) stepRex(e *entity, t *playerAssistTask) {
	stop := func(s string) { w.finishPlayerAssistTask(e, "stopped", s) }
	p, why := w.rexProgress(e)
	if why != "" {
		stop(why)
		return
	}
	if t.rexChallenged {
		if p != rexFinish {
			if !w.hasItem(e, 2535) {
				stop("已收参加证，但未取得权利书。请重新报名，缺矿石时先重新领证采矿")
			} else {
				stop("未取得权利书，请整备后再挑战")
			}
			return
		}
		t.rexChallenged = false
		t.rex = rexFinish
	}
	if t.rex == rexMining && p == rexSwap {
		t.rex = p
	}
	if p != t.rex {
		stop("采矿进度变化，请重新确认")
		return
	}
	if p == rexFlight {
		slot, why := w.rexFlightSlot(e)
		if why != "" {
			stop(why)
			return
		}
		w.useWarp(e, slot, w.itemDef(e.inv[slot]))
		if e.floor != 5106 {
			stop("未到达达那村，请核对飞行条件")
			return
		}
		// The swap checkpoint compares the remaining consent exactly.
		// Keep the caller's original selection intact.
		t.start.ConfirmItems = slices.DeleteFunc(slices.Clone(t.start.ConfirmItems), func(id int) bool { return id == rexFeather })
		t.rex = rexAccept
		return
	}
	t.sendStatus(e, "running", rexSteps[p], false)
	if p <= rexDuel {
		if w.tickFieldRecovery(e) {
			return
		}
		// Respect the player's configured pause/resume pair even when its
		// recovery threshold is higher than the mining minimum.
		if policy, state := e.fieldRecoveryPolicy(); state.paused {
			w.pausePlayerAssistUntil(e, state.pauseTrigger, "请恢复体力后继续采矿任务", assistResumeCondition{encounterHP: policy.resumeAt})
			return
		}
	}
	if p == rexMining {
		if e.floor != 31803 {
			w.rexWalk(e, t)
			return
		}
		r := activities.Route{Floor: 31803, At: activities.Point{20, 17}, Action: "encounter", Encounter: 358}
		if !w.activityEncounterEnabled(e, r) {
			stop("请检查遇敌设置和驱魔状态")
			return
		}
		if e.x != 20 || e.y != 17 {
			w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: 20, y: 17})
			return
		}
		if w.belowEncounterHP(e, 40) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 40), "请先恢复体力再采矿", assistResumeCondition{encounterHP: 40})
			return
		}
		w.assistStationary(e, &t.nextEncounter)
		return
	}
	if e.floor != 31805 {
		w.rexWalk(e, t)
		return
	}
	i := 0
	if p == rexLicense || p == rexSwap {
		i = 1
	} else if p == rexDuel {
		i = 2
	}
	n := w.rexPerson(i)
	if n == nil {
		stop("矿山 NPC 暂不可用，请稍后重试")
		return
	}
	r := activities.Route{Floor: 31805, At: activities.Point{n.x, n.y}, Action: "exchange", NPC: rexPeople[i].file}
	if max(abs(n.x-e.x), abs(n.y-e.y)) > 1 {
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return
	}
	step := activities.Step{Target: r, DialogueType: "exchange", DialogueEvent: 27}
	if p == rexAccept || p == rexLicense {
		step.DialogueType = "request"
	}
	if p == rexLicense {
		step.DialogueEvent = -1
	}
	if p == rexDuel {
		if w.belowEncounterHP(e, 65) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 65), "请先恢复体力再挑战矿工", assistResumeCondition{encounterHP: 65})
			return
		}
		step.Target.Action = "battle"
	}
	if p == rexSwap && w.hasItem(e, 2536) != slices.Contains(t.start.ConfirmItems, 2536) {
		stop("采矿许可证有变化，请重新确认交件")
		return
	}
	gold, ore := e.char.Gold, w.countItem(e, 2534)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	if result.refused != "" || gold != e.char.Gold {
		stop(result.describe("矿山对话未完成"))
		return
	}
	if p == rexDuel {
		if e.fight == nil || e.fight.room.npc != n || !w.hasItem(e, 2535) {
			stop("挑战未开始")
			return
		}
		t.rexChallenged = true
		return
	}
	if p == rexFinish {
		if !e.eventDone(27) || w.hasItem(e, 2533) || w.countItem(e, 2527) != 1 {
			stop("请核对换证结果")
			return
		}
		w.finishPlayerAssistTask(e, "done", "已领取最上层入场许可证，请自行确认是否上楼")
		return
	}
	next, why := w.rexProgress(e)
	if why != "" || next != p+1 || p == rexSwap && w.countItem(e, 2534) != ore-1 {
		stop("请核对矿山任务进度和交件")
		return
	}
	t.rex = next
}
