package world

import (
	"crypto/sha256"
	"fmt"
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const sadonID = playerQuestPrefix + "sadon"
const sadonMinLevel = 16

type sadonPhase int

const (
	sadonBegin sadonPhase = iota + 1
	sadonReplace
	sadonOne
	sadonTwo
	sadonThree
	sadonReturn
)

var sadonSteps = [...]string{"", "找老人萨顿接委托", "向老人补领足迹", "挑战一层怪力的小阵", "挑战三层铁壁的小守", "挑战五层疾风的咪雅", "带传家宝步行回柯奥领取秘药"}

func sadonReserved(e *entity, id int) bool {
	return id >= 2428 && id <= 2431 && e.eventNow(13)
}

func sadonCave(f int) bool { return f >= 10701 && f <= 10705 }

func (w *World) sadonProgress(e *entity) (sadonPhase, string) {
	if e.eventDone(13) {
		return 0, "已向萨顿交还传家宝"
	}
	if e.party != nil {
		return 0, "请单人进行萨顿家秘药"
	}
	active := e.eventNow(13)
	if !active && e.char.Level < sadonMinLevel {
		return 0, fmt.Sprintf("请达到 %d 级", sadonMinLevel)
	}
	if e.floor != 1100 && e.floor != 1106 && e.floor != 1112 && e.floor != 1006 && e.floor != 1000 && e.floor != 100 && !sadonCave(e.floor) && !(active && (e.floor == 2000 || e.floor == 2006)) {
		return 0, "请先到柯奥或萨村，持足迹也可从渔村出发"
	}
	p, need, why := w.sadonInventory(e)
	if why != "" {
		return 0, why
	}
	if w.freeBagSlots(e) < need {
		return 0, fmt.Sprintf("请至少留 %d 格背包", need)
	}
	return p, ""
}

// Share the remaining item requirements with the guide even when the
// character cannot start yet. Inventory alone never authorizes a step.
func (w *World) sadonInventory(e *entity) (sadonPhase, int, string) {
	active := e.eventNow(13)
	// event13_1 deletes every matching slot, including equipment. Authorize
	// at most one of each from the bag, never an equipped or extra copy.
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && it.ID >= 2428 && it.ID <= 2431 {
			return 0, 0, "请先将萨顿家的装备放回背包"
		}
	}
	p := sadonReturn
	need := 0
	for id := 2428; id <= 2431; id++ {
		n := w.countItem(e, id)
		if n > 1 {
			return 0, 0, "老人会收走清单中的全部同编号物品，请先寄存多余物品"
		}
		if n > 0 && !active {
			return 0, 0, "未接委托但已有任务物，请先核对进度"
		}
		if n == 0 && id <= 2430 {
			if p == sadonReturn {
				p = sadonOne + sadonPhase(id-2428)
			}
			need++
		}
	}
	// ACCEPT precedes the lost-footprint message and requires just the three heirlooms.
	if p != sadonReturn && !w.hasItem(e, 2431) {
		need++
		p = sadonReplace
		if !active {
			p = sadonBegin
		}
	}
	return p, need, ""
}

func (w *World) sadonEntry(e *entity) (proto.AssistScript, sadonPhase) {
	p, why := w.sadonProgress(e)
	a := proto.AssistScript{ID: sadonID, Title: "萨顿家秘药", Folder: "版本任务 › 1.82", Category: "任务", Native: true, Reason: why, Purpose: "16 级起单人接取。对手最高 40 级且带战宠，请先备战、备药，初次接取至少留四格。", Steps: []string{sadonSteps[sadonBegin], sadonSteps[sadonOne], sadonSteps[sadonTwo], sadonSteps[sadonThree], sadonSteps[sadonReturn]}}
	if why != "" {
		return a, 0
	}
	for _, id := range []int{2428, 2429, 2430, 2431} {
		if id == 2431 && p == sadonReturn && !w.hasItem(e, id) {
			continue
		}
		d := w.game.Items[id]
		if d == nil {
			a.Reason = "请检查传家宝数据"
			return a, 0
		}
		a.MaterialIDs = append(a.MaterialIDs, id)
		a.Materials = append(a.Materials, d.Name+" 1 件")
	}
	return a, p
}

func (t *playerAssistTask) sadonMatches(p sadonPhase, items []int, fighting bool) bool {
	if !sameIntSet(t.start.ConfirmItems, items) {
		return false
	}
	// Logout snapshots before abandoning a fight. Only a settled win
	// must already have advanced the inventory to the next phase.
	if t.sadonBattle && !fighting {
		return p > t.sadon && p <= sadonReturn
	}
	return p == t.sadon
}

func (w *World) residentSadon(e *entity) (proto.AssistScript, float64) {
	// North 37 returns to Samugir by ticket or on foot. Only offer
	// the onward journey to residents carrying the two preceding awards.
	fromYam := e.floor == 1000 && e.eventDone(4) && e.eventDone(5) && e.eventDone(9) && e.eventDone(38) && w.hasItem(e, 2448) && w.hasItem(e, 2474)
	if !fromYam && e.floor != 1100 && e.floor != 1112 && !e.eventNow(13) || !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	a, p := w.sadonEntry(e)
	r := e.aiActor.resident
	if a.Reason != "" || r.lastScript == sadonID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: sadonID}) {
		return a, 0
	}
	if p == sadonBegin {
		if fromYam && !w.sadonDepartureReady(e) {
			return a, 0
		}
		return a, 4.4
	}
	return a, 5.5
}

// Reuse the guide's island corridors. The original return uses the exit
// on floor five, even for a resumed task starting deeper in the cave.
var sadonExits = func() map[[2]int][]activities.Route {
	exits := make(map[[2]int][]activities.Route)
	island := map[string]activities.Route{}
	sadonWalkPoints(func(id, title string, f int, points []classicWalkPoint) {
		var via []activities.Point
		for _, pt := range points {
			if pt.to == 0 {
				via = append(via, activities.Point{pt.x, pt.y})
				continue
			}
			key := [2]int{f, pt.to}
			r := activities.Route{Floor: f, To: pt.to, At: activities.Point{pt.x, pt.y}, Checkpoints: via, FallbackCheckpoints: true}
			if f == 100 {
				island[id] = r
			}
			exits[key] = append(exits[key], r)
			via = nil
			f = pt.to
		}
	})
	// A defeat can return a footprint holder to Sam. Join the Sam and
	// Kao corridors outside Kao, without stepping on its village entrance.
	toCave := island["sadon-first"]
	toKao := island["sadon-sam"]
	back := slices.Clone(toCave.Checkpoints)
	slices.Reverse(back)
	toCave.Checkpoints = slices.Concat(toKao.Checkpoints, toCave.Checkpoints)
	exits[[2]int{100, 10701}] = append(exits[[2]int{100, 10701}], toCave)
	// A missing footprint may also require returning from Marina.
	toKao.Checkpoints = slices.Concat(island["sadon-marina"].Checkpoints, back)
	exits[[2]int{100, 1100}] = append(exits[[2]int{100, 1100}], toKao)
	for _, door := range []struct{ from, x, y, to int }{{1006, 10, 20, 1000}, {1106, 20, 21, 1100}, {2006, 20, 21, 2000}} {
		exits[[2]int{door.from, door.to}] = []activities.Route{{Floor: door.from, To: door.to, At: activities.Point{door.x, door.y}}}
	}
	return exits
}()

func (w *World) sadonWalk(e *entity, t *playerAssistTask, target int) {
	f := e.floor
	to := 100
	switch f {
	case 1006, 1106, 2006:
		to = f - 6
	case 1112:
		to = 1100
	case 1100:
		if target == 1112 {
			to = 1112
		}
	case 100:
		if target == 1112 {
			to = 1100
		} else {
			to = 10701
		}
	case 10701, 10702, 10703, 10704:
		to = f + 1
	}
	var r activities.Route
	distance := -1
	for _, candidate := range sadonExits[[2]int{f, to}] {
		if t.hasRoute && samePlayerAssistRoute(candidate, t.route) {
			r = candidate
			break
		}
		if distance < 0 {
			r = candidate
			distance = max(abs(e.x-r.At[0]), abs(e.y-r.At[1]))
		}
		for _, pt := range candidate.Checkpoints {
			if d := max(abs(e.x-pt[0]), abs(e.y-pt[1])); d < distance {
				r = candidate
				distance = d
			}
		}
	}
	wp := w.game.Warps[f][[2]int{r.At[0], r.At[1]}]
	if r.To == 0 || wp.ToFloor != to || wp.Free != "" || wp.Period != "" {
		w.finishPlayerAssistTask(e, "stopped", "请核对盗贼洞窟路线")
		return
	}
	w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: to})
}

var sadonPeople = [...]struct {
	floor, x, y      int
	fn, file, digest string
}{
	{1112, 16, 15, "ExChangeMan", "sainasu/event/event13_1", "fb746b4841179503ee80440865880a369fb55d0b1976d9720d3f0aadacb76fcf"},
	{10701, 23, 51, "NPCEnemy", "100/sb_nusu1.arg", "7c9199843763cd38234d06ded664a7c8fb393b5f4399674c3a64739080179340"},
	{10703, 6, 63, "NPCEnemy", "100/sb_nusu2.arg", "3655f8407f2a5830a0d881da2943fed9e4598e4013bb7b078c9b4b8e142b5b50"},
	{10705, 44, 41, "NPCEnemy", "100/sb_nusu3.arg", "ebc09a6bcbb912324be465908480b9dbb0f1fe2406354b77fc4825ed65396c2a"},
}

func (w *World) sadonNPC(i int) *entity {
	s := sadonPeople[i]
	var found *entity
	for _, n := range w.floors[s.floor] {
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

func (w *World) stepSadon(e *entity, t *playerAssistTask) {
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	a, p := w.sadonEntry(e)
	if a.Reason != "" {
		stop(a.Reason)
		return
	}
	if !t.sadonMatches(p, a.MaterialIDs, false) {
		if t.sadonBattle && p == t.sadon {
			stop("本场未取得传家宝，请检查背包和掉落后重试")
		} else {
			stop("传家宝或足迹改变，请重新确认")
		}
		return
	}
	t.sadonBattle = false
	t.sadon = p
	t.sendStatus(e, "running", sadonSteps[p], false)
	if w.tickFieldRecovery(e) {
		return
	}
	if policy, state := e.fieldRecoveryPolicy(); state.paused {
		w.pausePlayerAssistUntil(e, state.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: policy.resumeAt})
		return
	}
	i := 0
	if p >= sadonOne && p <= sadonThree {
		i = int(p-sadonOne) + 1
	}
	s := sadonPeople[i]
	if e.floor != s.floor {
		w.sadonWalk(e, t, s.floor)
		return
	}
	n := w.sadonNPC(i)
	if n == nil {
		stop("萨顿任务 NPC 暂不可用，请稍后再试")
		return
	}
	r := activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "exchange", NPC: s.file}
	if max(abs(n.x-e.x), abs(n.y-e.y)) > 1 {
		w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: n.x, y: n.y, radius: 1})
		return
	}
	step := activities.Step{Target: r, DialogueType: "exchange", DialogueEvent: 13}
	if p == sadonBegin {
		step.DialogueType = "request"
	}
	if i != 0 {
		if w.belowEncounterHP(e, 65) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 65), "请恢复体力后挑战盗贼", assistResumeCondition{encounterHP: 65})
			return
		}
		step.Target.Action = "battle"
	}
	gold, prizes := e.char.Gold, w.countItem(e, 2450)
	t.answering = true
	result := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, result)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	if result.refused != "" || gold != e.char.Gold {
		stop(result.describe("萨顿委托未完成"))
		return
	}
	if i != 0 {
		if e.fight == nil || e.fight.room.npc != n || !w.hasItem(e, 2431) {
			stop("挑战未开始，请检查足迹")
			return
		}
		t.sadonBattle = true
		return
	}
	if p == sadonReturn {
		for id := 2428; id <= 2431; id++ {
			if w.hasItem(e, id) {
				stop("请检查交物结果")
				return
			}
		}
		if !e.eventDone(13) || w.countItem(e, 2450) != prizes+1 {
			stop("请检查秘药领取结果")
			return
		}
		w.finishPlayerAssistTask(e, "done", "已归还萨顿家的传家宝，收到秘药一份")
		return
	}
	next, why := w.sadonProgress(e)
	if why != "" || next < sadonOne || next > sadonThree || !w.hasItem(e, 2431) {
		stop("请检查足迹与委托进度")
		return
	}
	t.sadon = next
}

func (w *World) sadonDepartureReady(e *entity) bool {
	if _, next := sotProgress(e); next != 0 || residentHasFreight(e) || !w.residentReadyForDangerRetry(e) || w.sadonNPC(0) == nil {
		return false
	}
	for i := 1; i < len(sadonPeople); i++ {
		n := w.sadonNPC(i)
		if n == nil || !w.npcEnemyValid(n) || w.guardAttackRisk(e, n, n.name) != "" {
			return false
		}
	}
	return true
}
