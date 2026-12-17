package world

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

const ranchID = playerQuestPrefix + "ranch-blue"
const ranchWorn = "请将蓝手环从装备栏放回背包，再继续牧场任务"
const ranchWorkValue = 4.1
const ranchTitle = "卡鲁它那牧场 · 蓝手环打工"

type ranchTrip struct {
	entering           bool
	ticket             int
	caught             *Pet // Only this run's own wild catch. Never reconstruct it by name on login.
	next, until        time.Time
	offered, certified bool
}

// Collection 35 leaves Karutana at the south gate. The walk back out
// of the ranch to the material cave uses the same map in reverse.
func (w *World) newRanchTrip(e *entity) *ranchTrip {
	t := &ranchTrip{certified: w.countItem(e, 2589) == 1, entering: e.floor == 4000 || e.floor == 20401}
	if e.floor == 20401 {
		if slot := preferredQuestFeather(e, 13064, 13044); slot >= 0 {
			t.ticket = e.inv[slot].ID
		}
	}
	return t
}

func (w *World) ranchEntry(e *entity) proto.AssistScript {
	a := proto.AssistScript{ID: ranchID, Title: ranchTitle, Category: "任务", Folder: "版本任务 › 1.82", Native: true,
		Purpose:     "首次打工备三个道具空位、一个宠物空位，推荐带会手下留情的战宠。抓一只材料克克洛斯，核对栏位后亲自确认交宠，换一张证明领 450 石币。重登后已有宠物请手动换证。",
		MaterialIDs: []int{2589}, Materials: []string{"一张调查证明书（向场主换 450 石币）"}}
	t := w.newRanchTrip(e)
	if t.certified {
		a.Purpose = "已有调查证明书，无需再抓宠或预留宠物空位。重登后若蓝手环消失，带打工介绍信补领，再向场主交证明领 450 石币。"
	}
	a.Purpose = "30 级起单人从卡鲁它那村步行入场，或在牧场起步。从哥亚山一层出发需先交回信，再用卡鲁它那村羽毛 1 根（单人或集体）。" + a.Purpose
	if t.entering {
		a.Reason = w.ranchGap(e, t)
	}
	if t.ticket != 0 {
		a.Ticket = "前往卡鲁它那村的单人羽毛 1 根"
		if t.ticket == 13044 {
			a.Ticket = "前往卡鲁它那村的集体羽毛 1 根"
		}
		a.MaterialIDs = append(a.MaterialIDs, t.ticket)
		a.Materials = append(a.Materials, a.Ticket)
	}
	return a
}

func ranchItem(id int) bool { return id >= 2589 && id <= 2596 }

func (w *World) ranchGap(e *entity, t *ranchTrip) string {
	if e.char.Level < 30 || e.party != nil || e.bus != nil {
		return "蓝手环路线需要 30 级、单人步行"
	}
	if e.char.Gold+450 >= maxGold(e.char.Trans) {
		return "请先为工钱留出超过 450 石币的余额空间"
	}
	if isResident(e) && (e.aiActor.resident.returning || e.aiActor.owner != nil || e.aiActor.commission.State == "accepted" || residentHasFreight(e)) {
		return "居民需先完成当前委托或补给"
	}
	for _, id := range []int{2590, 2591, 2592, 2594, 2595} {
		if w.hasItem(e, id) {
			return "有其他手环或合并证明，请先寄存或手动结算"
		}
	}
	if w.countItem(e, 2589) != boolInt(t.certified) || w.hasItem(e, 2589) != t.certified {
		return "证明书数量变化，请手动确认"
	}
	found := false
	for i, p := range e.pets.Pets {
		if p == nil || p.TempNo != 558 {
			continue
		}
		if p != t.caught || t.certified || found || !ranchPetSafe(e, p, i) {
			return "请先寄存要保留的克克洛斯，重登后无法核实来源的宠物请手动换证"
		}
		found = true
	}
	if found != (t.caught != nil && !t.certified) {
		return "捕获对象已变化，停止换证"
	}
	// NPC_EventItemCheck scans only the bag. The encounter selector also
	// sees equipment, so never mistake an equipped ring for a lost one.
	letter, blue := w.countItem(e, 2593) > 0, w.countItem(e, 2596) > 0
	if !blue && w.hasItem(e, 2596) {
		return ranchWorn
	}
	// 2596 disappears on logout. The letter and certificate persist.
	if t.certified && !blue && !letter {
		return "请带打工介绍信补领蓝手环，保留证明书"
	}
	if t.certified && blue && e.floor == 201 {
		return ""
	}
	if found && (!letter || !blue) {
		return "缺介绍信或蓝手环，保留捕获宠"
	}
	if !t.certified && !found && (e.pets.freeCount() < 1 || w.Rules.EncounterRate <= 0) {
		return "请留一个宠物空位并确认可以遇敌"
	}
	free := w.freeBagSlots(e)
	if t.entering {
		if e.floor == 20401 {
			if !e.eventDone(8) {
				return "请先交回信，或自行前往卡鲁它那村"
			}
			if w.automaticWarpBlocked(e) {
				return automaticWarpAdvice
			}
			slot := preferredQuestFeather(e, 13064, 13044)
			if slot < 0 {
				return "缺卡鲁它那村羽毛 1 根，单人或集体均可。也可自行到卡鲁它那村步行入场"
			}
			if e.inv[slot].ID != t.ticket {
				return "请核对前往卡鲁它那村的羽毛"
			}
			d := w.itemDef(e.inv[slot])
			want := "0 4000 66 55"
			if t.ticket == 13044 {
				want = "1 4000 66 55"
			}
			if d == nil || !validAssistTicket(d, 4000) || strings.Join(strings.Fields(d.Argument), " ") != want {
				return "卡鲁它那羽毛落点已变化"
			}
			if e.inv[slot].count() == 1 {
				free++
			}
		}
		if e.floor != 201 {
			for _, gate := range [][4]int{{4000, 101, 96, 200}, {200, 328, 660, 201}} {
				wp, ok := w.game.WarpAt(gate[0], gate[1], gate[2])
				if !ok || wp.ToFloor != gate[3] || wp.Free != "" || wp.Period != "" {
					return "请核对卡鲁它那村和牧场入口"
				}
			}
		}
	}
	if need := boolInt(!t.certified) + boolInt(!letter) + boolInt(!blue); free < need {
		return fmt.Sprintf("请为介绍信、蓝手环和证明留出空位，背包还差 %d 格", need-free)
	}
	switch e.floor {
	case 201:
	case 20401, 4000:
		if !t.entering {
			return "请重新选择入场路线"
		}
	case 200:
		if t.entering && e.x >= 295 && e.x <= 345 && e.y >= 625 && e.y <= 667 {
			break
		}
		if !letter || e.x < 320 || e.x > 345 || e.y < 635 || e.y > 667 {
			return "请从牧场或附近洞口继续"
		}
	case 20901:
		if !letter {
			return "请携带介绍信进洞"
		}
	case 20903:
		if !letter {
			return "缺蓝手环或介绍信"
		}
	default:
		return "请前往卡鲁它那牧场"
	}
	return ""
}

func ranchPetSafe(e *entity, p *Pet, i int) bool {
	return p.TempNo == 558 && p.EnemyID == 1077 && p.Owner == e.char.ID &&
		p.GetLevel >= 25 && p.GetLevel <= 27 && p.Level == p.GetLevel && p.HP > 0 &&
		p.Rare == 0 && p.FreeName == "" && !p.Away && !p.Guard && p.CommissionID == 0 &&
		!p.EventPet && p.MailItem == nil && len(p.Items) == 0 && !p.AutoSwap &&
		p.Trans == 0 && p.Fused == 0 && !p.incubating() && i != e.pets.Ride &&
		i != e.pets.Battle && e.pets.Standby&(1<<i) == 0
}

func (w *World) residentRanchReady(e *entity) bool {
	if (e.floor != 201 && e.floor != 4000 && e.floor != 20401) || !w.aiActors.adaptiveTraining || e.assistTask != nil || e.window != nil || e.busy() {
		return false
	}
	r := e.aiActor.resident
	if r.script != nil || r.sharedAssist != nil || r.prepTrip != nil || r.afterSupply != nil || r.lastScript == ranchID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: ranchID}) {
		return false
	}
	if w.ranchGap(e, w.newRanchTrip(e)) != "" {
		return false
	}
	if w.hasItem(e, 2589) {
		return true
	}
	pet := w.petAt(e, e.pets.Battle)
	if pet == nil || w.belowEncounterHP(e, 65) || e.char.Charm < 50 || !w.residentBattlePetAvailable(e, e.pets.Battle) || w.petLoyalty(e, pet) < 80 || w.game.Battle == nil {
		return false
	}
	for _, id := range pet.Skills {
		if s := w.game.Battle.Skills[id]; s != nil && s.Func == "PETSKILL_ShowMercy" && s.Field != 2 {
			return true
		}
	}
	return false
}

func (t *playerAssistTask) ranchHunt(ft *fight) bool {
	if t == nil || t.ranch == nil || t.state != "running" || t.ranch.caught != nil || t.ranch.certified || ft == nil {
		return false
	}
	room := ft.room
	return room != nil && room.practiceArea != nil && room.practiceArea.Index == 401 && room.practiceArea.Floor == 20903 && room.npc == nil && !room.pvp && room.onEnd == nil && len(room.members) == 1
}

func ranchTarget(f *battle.Fighter) bool {
	return f.Alive() && f.Enemy() && f.Seed != nil && f.Seed.TempNo == 558 && f.Seed.EnemyID == 1077 && f.Seed.Capture && f.Level >= 25 && f.Level <= 27
}

func (w *World) ranchEnemy(e *entity) int {
	ft := e.fight
	if !e.assistTask.ranchHunt(ft) || e.party != nil || ft.babyCaptureAttempts >= 4 || ft.b.Turn > 25 || !w.hasItem(e, 2596) {
		return -1
	}
	for i, f := range ft.b.F {
		if ranchTarget(f) && w.canCapture(e, f) {
			return i
		}
	}
	return -1
}

type ranchStop struct {
	floor, x, y  int
	file, digest string
}

var (
	ranchOwner    = ranchStop{201, 19, 24, "jaruga/event/bait_01", "3786458b5df8ee1506d4b8f7bdc34c50970de80f11b88edf4fc2cef23a693713"}
	ranchIssuer   = ranchStop{201, 19, 15, "jaruga/event/bait_03c2", "c2f579f47293c276345d533d68e691b65f3afd4574b0c59d678d3c1bbdf2b14e"}
	ranchDoor     = ranchStop{200, 337, 653, "genout/wpm_200_337_653", "39f6ab9dd7773d4b7012af23cc14aac2cfd48fe41ec457f2d340cfbe9fb3d598"}
	ranchManager  = ranchStop{20901, 14, 8, "jaruga/event/bait_02", "73fb701142aaafe3a232e921bd0a8558e66eff29a9d6ea171fb0e4609c87a225"}
	ranchBlueDoor = ranchStop{20901, 16, 17, "genout/wpm_20901_16_17", "57e748c581832e7b1c0d14f030ef61e0443b5f128545cc01cd6c2c1a315a8b61"}
)

func (s ranchStop) matches(n *entity) bool {
	return n != nil && n.npc != nil && n.floor == s.floor && n.x == s.x && n.y == s.y && !n.hidden() && slices.Contains(n.npc.Args, "file:"+s.file) && fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == s.digest
}

func (w *World) stepRanch(e *entity, task *playerAssistTask) {
	t := task.ranch
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	if !w.now().Before(t.until) {
		stop("牧场打工超时，请核对进度")
		return
	}
	if t.offered && !t.certified {
		stop("未确认换证，保留宠物")
		return
	}
	if why := w.ranchGap(e, t); why != "" {
		if why == ranchWorn && !isResident(e) {
			w.pausePlayerAssistTaskFor(e, assistReasonUser, why)
			return
		}
		stop(why)
		return
	}
	walk := func(x, y, to, radius int, title string) {
		task.sendStatus(e, "running", title, false)
		route := activities.Route{Floor: e.floor, At: activities.Point{x, y}, To: to, Action: "walk"}
		w.walkPlayerAssistRoute(e, task, route, aiWaypoint{x: x, y: y, exitFloor: to, radius: radius})
	}
	if t.entering {
		switch e.floor {
		case 20401:
			w.itemUse(e, preferredQuestFeather(e, 13064, 13044), 0)
			if e.floor != 4000 {
				stop("未能抵达卡鲁它那村")
				return
			}
			t.ticket = 0
			return
		case 4000:
			walk(101, 96, 200, 0, "从卡鲁它那村出发")
			return
		case 200:
			walk(328, 660, 201, 0, "进入卡鲁它那牧场")
			return
		case 201:
			t.entering = false
		default:
			stop("已离开牧场入场路线")
			return
		}
	}
	returning := t.caught != nil || t.certified && w.hasItem(e, 2596)
	var s ranchStop
	title := ""
	switch e.floor {
	case 201:
		switch {
		case t.certified && returning:
			s, title = ranchOwner, "向牧场主人领取 450 石币"
		case t.caught != nil:
			s, title = ranchIssuer, "请核对本次捕获宠的栏位，确认后换证领工钱"
		case !w.hasItem(e, 2593):
			s, title = ranchOwner, "领取打工介绍信"
		default:
			walk(6, 19, 200, 0, "从牧场出发")
			return
		}
	case 200:
		if returning {
			walk(328, 660, 201, 0, "返回牧场")
			return
		}
		s, title = ranchDoor, "找长男进入材料洞窟"
	case 20901:
		if returning {
			walk(0, 8, 200, 0, "离开材料洞窟")
			return
		}
		if !w.hasItem(e, 2596) {
			s, title = ranchManager, "凭介绍信领取蓝手环"
		} else {
			s, title = ranchBlueDoor, "凭蓝手环上楼"
		}
	case 20903:
		if returning || !w.hasItem(e, 2596) {
			walk(28, 24, 20901, 0, "返回洞口")
			return
		}
		if e.x != 27 || e.y != 20 {
			walk(27, 20, 0, 0, "前往蓝手环捕捉区域")
			return
		}
		if w.ranchCaptureUnsafe(e, task) {
			stop("捕捉区域有风险或缺少补给，先撤回")
			return
		}
		if w.game.Battle == nil || w.encounterBlocked(e) {
			stop("当前无法遇敌")
			return
		}
		a := w.game.Battle.AreaAt(e.floor, e.x, e.y)
		if a == nil || a.Index != 401 || a.ProbMax <= 0 {
			stop("捕捉区域发生变化")
			return
		}
		task.sendStatus(e, "running", "寻找材料克克洛斯 Lv25–27", false)
		w.assistStationary(e, &t.next)
		return
	}
	// The counters separate the player and NPC by two tiles.
	if s == ranchOwner || s == ranchIssuer || s == ranchManager {
		goal := aiWaypoint{x: s.x, y: s.y, radius: 2, counter: true}
		if !goal.reached(e.x, e.y) {
			task.sendStatus(e, "running", title, false)
			route := activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: s.file}
			w.walkPlayerAssistRoute(e, task, route, goal)
			return
		}
	} else if max(abs(e.x-s.x), abs(e.y-s.y)) > 1 {
		walk(s.x, s.y, 0, 1, title)
		return
	}
	task.sendStatus(e, "running", title, false)
	var n *entity
	for _, candidate := range w.floors[e.floor] {
		if s.matches(candidate) {
			n = candidate
			break
		}
	}
	if n == nil {
		stop("牧场对话配置有变化，请手动核对")
		return
	}
	w.face(e, n)
	if s == ranchIssuer {
		t.offered = true
		if !isResident(e) {
			w.talkNPC(e, n)
			return
		}
	}
	result := e.captureResidentNPC()
	defer func() { task.answering = false; e.residentNPC = nil }()
	task.answering = true
	step := activities.Step{DialogueEvent: -1, DialogueType: "exchange", Target: activities.Route{Action: "exchange"}}
	if s == ranchIssuer {
		result.handIn = t.caught
	}
	if s == ranchOwner && !t.certified {
		step.DialogueType = "request"
	}
	if s == ranchDoor || s == ranchBlueDoor {
		step.Target.Action = "gate"
	}
	gold := e.char.Gold
	w.talkNPC(e, n)
	for range 6 {
		win := e.window
		if win == nil || win.npc != n.id || result.refused != "" {
			break
		}
		button := activityReply(step, -1, win)
		if button == 0 {
			break
		}
		w.npcWindowReply(e.id, n.id, win.seq, button, "")
	}
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	switch s {
	case ranchOwner:
		if t.certified {
			if e.char.Gold == gold+450 && !w.hasItem(e, 2589) {
				w.finishPlayerAssistTask(e, "done", "蓝手环打工完成，已领 450 石币")
				return
			}
		} else if w.hasItem(e, 2593) {
			return
		}
	case ranchManager:
		if w.hasItem(e, 2596) {
			return
		}
	case ranchDoor:
		if e.floor == 20901 {
			return
		}
	case ranchBlueDoor:
		if e.floor == 20903 {
			return
		}
	case ranchIssuer:
		if t.certified {
			return
		}
	}
	stop(result.describe("牧场对话未完成，请核对实际进度"))
}

// A displayed ranch offer expires if the task ends or the catch is protected.
func (w *World) validRanchOffer(e, n *entity, o *exchangeOffer) bool {
	if o == nil || o.ranch == nil {
		return true
	}
	task := e.assistTask
	t := o.ranch
	if task == nil || task.ranch != t || task.state != "running" || !t.offered || t.certified || t.caught == nil || !w.now().Before(t.until) || !ranchIssuer.matches(n) || w.ranchGap(e, t) != "" {
		return false
	}
	return slices.Contains(o.pets[:], t.caught)
}

func (w *World) ranchCaptureUnsafe(e *entity, task *playerAssistTask) bool {
	return isResident(e) && (w.residentDownBlocked(e, 401) || task != nil && task.encounterRecovery.paused && task.encounterRecovery.reason == "no_recovery")
}
