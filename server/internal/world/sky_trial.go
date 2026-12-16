package world

import (
	"fmt"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const skyQuest = "king-sky-trial"

type skyStage struct {
	route, onward, element, next string
	landing, exit, anchor        activities.Point
	guard, giver                 shinzoContact
}

var skySpirit = shinzoContact{85, 66, "地精灵玛蕾菲雅", "ExChangeMan", "file:king/event69_14", "209edf954dab6f56404e46a146a09a8d89e5704685b9a0b50f52bfbc1eddddd0"}
var skyStages = [...]skyStage{
	{"s2-67642837bffc", "sky-after-1", "地", "水", activities.Point{16, 14}, activities.Point{23, 14}, activities.Point{32, 23}, shinzoContact{49, 71, "地守护雅尔丝", "NPCEnemy", "file:king/event69_15.arg", "0a739b822cc500cf1be054be608cc37a34264c3c68eb0513e95b92d1894232a9"}, shinzoContact{18, 14, "地守护雅尔丝", "ExChangeMan", "file:king/event69_16", "cb1146b7370eb7f94fe08d37419fd7c48aa6ef00b930ce7118f96d94befd56f6"}},
	{"s2-439915c9a12b-walk828", "sky-after-2", "水", "火", activities.Point{18, 14}, activities.Point{25, 14}, activities.Point{61, 19}, shinzoContact{59, 67, "水守护瓦琦儿", "NPCEnemy", "file:king/event69_17.arg", "7a3d7aea53035e2b6c99ff44fcbd8d068eb010fbf70709567e98773a5671073c"}, shinzoContact{20, 14, "水守护瓦琦儿", "ExChangeMan", "file:king/event69_18", "bb4cdb797329a6f428f319f4783011ed0f2992c0718065e203ac7551b5a52bb7"}},
	{"s2-47740723ff42-walk828", "sky-after-3", "火", "风", activities.Point{14, 14}, activities.Point{23, 6}, activities.Point{72, 12}, shinzoContact{60, 36, "火守护费尔叶", "NPCEnemy", "file:king/event69_19.arg", "b9930fce8672d0781230348fa94b55cf5d825c962ce380917a2220a20d839b2a"}, shinzoContact{16, 14, "火守护费尔叶", "ExChangeMan", "file:king/event69_20", "0bafb0135afa79facbf6e7b63ed603fb139e20649133809acc897b3aad904baa"}},
	{"s2-96fa283747f4-walk828", "sky-after-4", "风", "暗", activities.Point{17, 14}, activities.Point{24, 6}, activities.Point{28, 45}, shinzoContact{54, 37, "风守护威恩德", "NPCEnemy", "file:king/event69_21.arg", "804a70c74400758f5f2d2d64b9f3764f00604546e5965bb44692e9f82ca187e9"}, shinzoContact{19, 14, "风守护威恩德", "ExChangeMan", "file:king/event69_22", "28c458f32c7c6a18d6964e8c7b194c621c3b1989ab341f5273420e8373e1ab6e"}},
}

func (w *World) withSkyLinks(programs []*activities.Script) []*activities.Script {
	if w.game == nil {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "天空之岛 · ", "守护者房间原生出口至脚本2下一界起点")
	for i, s := range skyStages {
		next := darkTrialApproach
		if i+1 < len(skyStages) {
			next = skyStages[i+1].route
		}
		available := false
		for _, p := range programs {
			if p.ID == next && p.Floor == 30692+i && p.Unavailable == "" {
				available = true
				break
			}
		}
		if !available {
			continue
		}
		for _, p := range programs {
			if p.ID != s.route || p.Floor != 30691+i || p.Unavailable != "" {
				continue
			}
			before := len(programs)
			add(s.onward, s.element+"之界领戒后到"+s.next+"之界", 30696+i, []classicWalkPoint{{s.landing[0], s.landing[1], 0}, {s.exit[0], s.exit[1], 30692 + i}, {s.anchor[0], s.anchor[1], 0}})
			if len(programs) > before {
				programs[before].Folder = "版本任务 › 2.5 › 精灵王后传 › 天空之岛"
			}
			break
		}
	}
	return programs
}

func (w *World) describeSky(e *entity, entry *proto.AssistScript) {
	for i, s := range skyStages {
		if entry.ID != s.route && entry.ID != s.onward {
			continue
		}
		entry.Folder = "版本任务 › 2.5 › 精灵王后传 › 天空之岛"
		if entry.ID == s.route {
			entry.Title = fmt.Sprintf("天空之岛 · %d %s之界挑战%s", 2*i+1, s.element, s.guard.name)
			entry.Purpose = fmt.Sprintf("仅带路。到站后手动挑战%s（%d,%d），战胜后找同名守护领取戒指。", s.guard.name, s.guard.x, s.guard.y)
			if i == 0 && !e.eventDone(71) && !e.eventDone(72) {
				entry.Purpose = "先找地精灵玛蕾菲雅（85,66）接委托，再交谈一次领羽毛。" + entry.Purpose
			}
		} else {
			entry.Title = fmt.Sprintf("天空之岛 · %d %s之界领戒后到%s之界", 2*i+2, s.element, s.next)
			entry.Purpose = fmt.Sprintf("仅带路。先找%s（%d,%d）领戒指，再从（%d,%d）出发。", s.giver.name, s.giver.x, s.giver.y, s.exit[0], s.exit[1])
			if w.hasItem(e, 19641+i) {
				entry.Purpose = "已持有本界戒指，可以前往" + s.next + "之界。"
			}
		}
		entry.Purpose += " 为四枚戒指留背包空间，最终领奖需一个宠物空位。"
		return
	}
}

func (w *World) skyRingWarning(e *entity, id string) string {
	for i, s := range skyStages {
		if s.onward == id && e.floor == 30696+i && !w.hasItem(e, 19641+i) {
			return fmt.Sprintf("还没有本界戒指。请留一个背包空位，找%s（%d,%d）领取。继续将直接离开领奖房，可能错过戒指。", s.giver.name, s.giver.x, s.giver.y)
		}
	}
	return ""
}

// Validate the remaining compiled handoffs before committing to a fight.
// A partial script library must not strand a resident beyond the exit.
func (w *World) skyPathReady(e *entity, start int) bool {
	for i := start; i < len(skyStages); i++ {
		s := skyStages[i]
		if i != start || e.floor < 30696 {
			d := w.importedAssistRoutes[s.route]
			if !w.residentSharedAssistProgram(d.program) || d.floor != 30691+i || max(abs(d.anchor.x-s.guard.x), abs(d.anchor.y-s.guard.y)) > 2 || w.shinzoContactAt(30691+i, s.guard) == nil {
				return false
			}
		}
		d := w.importedAssistRoutes[s.onward]
		if !w.residentSharedAssistProgram(d.program) || d.floor != 30692+i || d.anchor.x != s.anchor[0] || d.anchor.y != s.anchor[1] || (!w.hasItem(e, 19641+i) && w.shinzoContactAt(30696+i, s.giver) == nil) {
			return false
		}
	}
	d := w.importedAssistRoutes[darkTrialApproach]
	return w.residentSharedAssistProgram(d.program) && d.floor == 30695 && d.anchor.x == 31 && d.anchor.y == 16 && w.darkMazeAvailable() && w.darkTrialNPC(30695) != nil
}

func (w *World) skyEligible(e *entity) bool {
	if e.floor < 30691 || e.floor > 30699 || e.floor == 30695 {
		return false
	}
	a := e.aiActor
	r := a.resident
	if !w.aiActors.adaptiveTraining || a.owner != nil || a.commission.State == "accepted" || e.party != nil || e.bus != nil ||
		e.busy() || e.window != nil || r.returning || r.prepTrip != nil || r.afterSupply != nil || r.script != nil || r.sharedAssist != nil || e.assistTask != nil || w.now().Before(r.nextPetQuest) ||
		!e.eventDone(4) || !e.eventDone(69) || !e.eventDone(70) || e.eventDone(72) || e.pets.freeCount() < 1 ||
		w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: skyQuest}) {
		return false
	}
	i := (e.floor - 30691) % 5
	// Reserve the remaining unowned rings and the one-time feather before
	// choosing the next fight. Never drop equipment or pets to make space.
	need := 0
	if !e.eventDone(71) {
		if e.floor != 30691 || !e.eventNow(71) || w.shinzoContactAt(e.floor, skySpirit) == nil {
			return false
		}
		need++
	} else if !e.eventNow(72) {
		return false
	}
	for j := i; j < len(skyStages); j++ {
		if !w.hasItem(e, 19641+j) {
			need++
		}
	}
	return w.freeBagSlots(e) >= need && w.skyPathReady(e, i)
}

func (w *World) stepSkyTrial(e *entity) bool {
	r := e.aiActor.resident
	if !w.now().Before(r.intent.Until) || residentSelectedBid(r.intent).Quest != skyQuest || !w.skyEligible(e) || w.belowEncounterHP(e, 65) {
		return false
	}
	if w.advanceSkyTrial(e) {
		return true
	}
	r.nextPetQuest = w.now().Add(time.Minute)
	return false
}

func (w *World) advanceSkyTrial(e *entity) bool {
	i := (e.floor - 30691) % 5
	s := skyStages[i]
	ring := 19641 + i
	reward := e.floor >= 30696
	contact := s.guard
	step := activities.Step{DialogueType: "exchange", Target: activities.Route{Action: "exchange"}}
	if !e.eventDone(71) {
		contact = skySpirit
		if !e.eventNow(72) {
			step.DialogueType, step.DialogueEvent = "request", 72
		}
	} else if reward {
		if w.hasItem(e, ring) {
			d := w.importedAssistRoutes[s.onward]
			return w.residentSharedAssistProgram(d.program) && d.floor == 30692+i && d.anchor.x == s.anchor[0] && d.anchor.y == s.anchor[1] && w.startResidentSharedAssist(e, s.onward, d.name)
		}
		contact = s.giver
	} else {
		step.Target.Action = "battle"
	}
	n := w.shinzoContactAt(e.floor, contact)
	if n == nil {
		return false
	}
	if chebyshev(e, n) > 1 {
		if step.Target.Action == "battle" && chebyshev(e, n) > 3 {
			d := w.importedAssistRoutes[s.route]
			if !w.residentSharedAssistProgram(d.program) || d.floor != e.floor || max(abs(d.anchor.x-n.x), abs(d.anchor.y-n.y)) > 2 {
				return false
			}
			return w.startResidentSharedAssist(e, s.route, d.name)
		}
		x, y := e.x, e.y
		w.walkAIResident(e, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return x != e.x || y != e.y
	}
	if step.Target.Action == "battle" && (!w.npcEnemyValid(n) || w.npcEnemyBusy(n) || w.guardAttackRisk(e, n, n.name) != "") {
		return false
	}
	result := e.captureResidentNPC()
	defer func() { e.window = nil; e.residentNPC = nil }()
	w.face(e, n)
	w.talkNPC(e, n)
	for range 12 {
		win := e.window
		if win == nil || win.npc != n.id || result.refused != "" {
			break
		}
		button := activityReply(step, 72, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if step.Target.Action == "battle" {
		return e.fight != nil
	}
	if reward && !w.hasItem(e, ring) || !reward && (!e.eventNow(72) || step.DialogueType == "exchange" && !e.eventDone(71)) {
		return false
	}
	w.saveAIActor(e)
	return true
}
