package world

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const gemsID = playerQuestPrefix + "four-gems"
const gemScholarFile = "extra/event/hougyoku"

type gemSite struct {
	floor, x, y, area, enemy, item int
	name                           string
}

var gemSites = []gemSite{
	{400, 78, 35, 383, 1307, 2763, "风"},
	{300, 172, 157, 316, 1308, 2762, "火"},
	{200, 195, 617, 116, 1306, 2761, "水"},
	{100, 629, 373, 56, 1305, 2760, "地"},
}

type gemLeg struct {
	route   activities.Route
	title   string
	site    *gemSite
	feather int
}
type gemTrip struct {
	antelopeState string
	held          [5]bool
	legs          []gemLeg
	scholar       int
	attempted     bool
}

func gemReserved(id int) bool { return id >= 2760 && id <= 2764 }

func (w *World) gemScholarNow() *entity {
	for _, floor := range []int{6000, 4000, 2000, 5105} {
		n := w.learnedExchangeNPC(activities.Route{Floor: floor, NPC: gemScholarFile, Mobile: true})
		if n != nil && fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) == "d64eca4681c2388ce38d5950b9cf72f6a6ffcd2fc65f6dc1974809035acfa37c" {
			return n
		}
	}
	return nil
}

func (w *World) gemInventoryGap(e *entity) string {
	if e.party != nil {
		return "四宝玉请单人进行"
	}
	if e.eventDone(45) {
		return "四宝玉已交付"
	}
	if e.char.Level < 60 {
		return "学者要求达到 60 级"
	}
	for _, it := range e.inv[:data.EquipSlots] {
		if it != nil && gemReserved(it.ID) {
			return "请将四宝玉和结晶石放在背包"
		}
	}
	for id := 2760; id <= 2764; id++ {
		if w.countItem(e, id) > 1 {
			return "学者收走全部同编号物品，请先寄存重复件"
		}
	}
	if e.eventNow(45) != w.hasItem(e, 2764) {
		return "结晶石与委托不符，请检查寄存，避免误选放弃"
	}
	return ""
}

// Compile the same guide points as the standalone legs. Keep separate
// visits to 30305 and 30306, where the corridors are disconnected.
func (w *World) gemRoad(id string) []gemLeg {
	var legs []gemLeg
	add := func(key, title string, f int, points []classicWalkPoint) {
		if key != id {
			return
		}
		var via []activities.Point
		for i, p := range points {
			at := activities.Point{p.x, p.y}
			if p.to == 0 && i < len(points)-1 {
				via = append(via, at)
				continue
			}
			r := activities.Route{Floor: f, At: at, To: p.to, Action: "walk", Checkpoints: via, FallbackCheckpoints: true}
			if p.to != 0 {
				wp := w.game.Warps[f][[2]int(at)]
				if wp.ToFloor != p.to || wp.Free != "" || wp.Period != "" {
					legs = nil
					return
				}
			}
			legs = append(legs, gemLeg{route: r, title: title})
			via = nil
			f = p.to
		}
	}
	if id == "meng-samugir" {
		// North 37 lines 2144–2292. Both roads meet at the cave warp.
		add(id, "萨村到柯尔克村入口", 1000, []classicWalkPoint{
			{81, 97, 0}, {70, 88, 0}, {59, 96, 0}, {54, 110, 0}, {49, 118, 100},
			{635, 493, 0}, {622, 493, 0}, {598, 489, 0}, {570, 488, 0}, {549, 480, 0}, {529, 466, 0}, {502, 458, 0}, {474, 451, 0}, {449, 448, 0}, {434, 461, 0}, {409, 455, 0}, {389, 467, 0}, {368, 469, 0}, {350, 459, 0}, {343, 447, 0}, {335, 435, 0}, {319, 429, 0}, {318, 428, 10101}})
		marina := w.gemRoad("meng-marina")
		if len(legs) != 2 || len(marina) < 3 || marina[2].route.Floor != 10101 {
			return nil
		}
		return append(legs, marina[2:]...)
	}
	if id == dragonSpear || id == gemBridge || id == mengYouth || id == mengThief || id == mengKirk {
		d := w.importedAssistRoutes[id]
		floor := 100
		if id == mengYouth {
			floor = 1400
		} else if id == mengKirk {
			floor = 1200
		}
		if id == dragonSpear {
			floor = 20807
		}
		if d.script == nil {
			return nil
		}
		var points []classicWalkPoint
		for _, s := range d.script.Steps {
			if s.Action == activities.RouteEscapeWild {
				continue
			}
			if s.Floor != floor || s.Action != activities.RouteWalk {
				return nil
			}
			points = append(points, classicWalkPoint{s.At[0], s.At[1], 0})
		}
		if end, ok := map[string]classicWalkPoint{mengYouth: {71, 77, 0}, mengKirk: {96, 75, 0}, mengThief: {442, 127, 0}}[id]; ok {
			if len(points) > 0 && points[len(points)-1] == end {
				add(id, "梦德洞窟", floor, points)
			}
			return legs
		}
		if id == dragonSpear {
			if len(points) == 0 || points[len(points)-1] != (classicWalkPoint{23, 7, 0}) {
				return nil
			}
			add(id, "前往刚气龙", 20807, points)
			return legs
		}
		if len(points) == 0 || points[len(points)-1] != (classicWalkPoint{472, 298, 0}) {
			return nil
		}
		add(id, "去愿藏桥", 100, points)
	} else {
		antelopeWalkPoints(add)
		mengWalkPoints(add)
		gemWalkPoints(add)
		dragonWalkPoints(add)
	}
	return legs
}

func (w *World) gemEntry(e *entity) (proto.AssistScript, *gemTrip) {
	a := proto.AssistScript{ID: gemsID, Title: "四宝玉", Category: "任务", Folder: "版本任务 › 1.82", Native: true, Purpose: "学者 60 级可接。火珠洞口须 65 级且已成人。单人备战宠、回复药和所列羽毛（优先单人，不足时可用同村集体羽毛），辅助不会买羽毛、丢弃物品或放弃委托。", Reason: w.gemInventoryGap(e)}
	if a.Reason != "" {
		return a, nil
	}
	n := w.gemScholarNow()
	if n == nil {
		a.Reason = "暂未找到学者，请刷新"
		return a, nil
	}
	trip := &gemTrip{scholar: n.floor}
	for i := range trip.held {
		trip.held[i] = w.hasItem(e, 2760+i)
	}
	f := e.floor
	var chain []gemLeg
	road := func(id string) {
		legs := w.gemRoad(id)
		if len(legs) == 0 {
			a.Reason = "缺少四宝玉带路段 " + id
		}
		chain = append(chain, legs...)
	}
	npc := func(f, x, y, to int, action, file, title string) {
		chain = append(chain, gemLeg{title: title, route: activities.Route{Floor: f, At: activities.Point{x, y}, To: to, Action: action, NPC: file}})
	}
	// Rejoin on the closest corridor of the current leg only. A floor
	// shared by the two sides of the cave or bridge is not enough.
	join := func(dest int) {
		if len(chain) == 0 {
			return
		}
		idx, best := -1, 1<<30
		for i, l := range chain {
			if l.route.Floor != f {
				continue
			}
			check := func(pt activities.Point) {
				d := max(abs(e.x-pt[0]), abs(e.y-pt[1]))
				if d < best {
					best = d
					idx = i
				}
			}
			if len(trip.legs) > 0 {
				idx = i
				break
			}
			for _, p := range l.route.Checkpoints {
				check(p)
			}
			check(l.route.At)
		}
		if idx < 0 {
			id := map[int]int{5000: 13065, 4000: 13064, 2000: 13062}[dest]
			trip.legs = append(trip.legs, gemLeg{title: "飞往" + w.assistFloorName(dest), route: activities.Route{Floor: f, To: dest, Action: "feather"}, feather: id})
			idx = 0
		}
		trip.legs = append(trip.legs, chain[idx:]...)
		f = chain[len(chain)-1].route.Floor
		chain = nil
	}
	scholar := func(action, title string) {
		dest := n.floor
		switch n.floor {
		case 6000:
			dest = 5000
			road("gems-scholar")
		case 5105:
			dest = 5000
			road("gems-dana-walk")
		case 4000:
			road("gems-karuta")
		case 2000:
			road("gems-fish")
		}
		npc(n.floor, n.x, n.y, 0, action, gemScholarFile, title)
		join(dest)
	}
	if !e.eventNow(45) {
		scholar("request", "找村子的学者领结晶石")
	}
	need := 0
	for i := range gemSites {
		s := &gemSites[i]
		if w.hasItem(e, s.item) {
			continue
		}
		need++
		var dest int
		switch s.item {
		case 2763:
			dest = 5000
			road("gems-scholar")
			road("gems-wind")
		case 2762:
			if (e.char.Level < 65 || !e.eventDone(4)) && !(f == 300 && max(abs(e.x-s.x), abs(e.y-s.y)) < 15) && !(f >= 30301 && f <= 30307) {
				a.Reason = "火珠洞口要求 65 级和完成成人仪式，可先用分段带路"
				return a, nil
			}
			dest = 5000
			road("gems-gate")
			npc(300, 247, 222, 30301, "gate", "genout/wpm_300_247_222", "单人通过洞窟守门人")
			road("gems-fire")
		case 2761:
			dest = 4000
			road("gems-water")
		case 2760:
			dest = 2000
			road("gems-marina")
			road(gemBridge)
			npc(100, 472, 297, 0, "battle", "100/sb_ganzo.arg", "挑战守桥的愿藏")
			road("gems-earth")
		}
		chain = append(chain, gemLeg{title: "寻找" + s.name + "宝玉", site: s, route: activities.Route{Floor: s.floor, At: activities.Point{s.x, s.y}, Action: "encounter", Encounter: s.area}})
		join(dest)
	}
	scholar("submit", "向学者交四玉和结晶石，领取月光的手镯")
	if a.Reason != "" {
		return a, nil
	}
	if !e.eventNow(45) {
		need++
	}
	// The exchange itself releases the five input slots before awarding the bracelet.
	if free := w.freeBagSlots(e); free < need {
		a.Reason = fmt.Sprintf("请至少留 %d 格背包空位，还差 %d 格", need, need-free)
	}
	used := map[int]int{}
	var villages []int
	missing := map[int]int{}
	for i := range trip.legs {
		l := &trip.legs[i]
		if len(a.Steps) == 0 || a.Steps[len(a.Steps)-1] != l.title {
			a.Steps = append(a.Steps, l.title)
		}
		if l.feather == 0 {
			continue
		}
		if blocked := w.protectPlayerQuestFeather(e, activities.Step{Target: l.route}).Blocked; blocked != "" {
			a.Reason = blocked
			return a, nil
		}
		// Reserve each flight separately, including repeat visits to the same village.
		available := func(id int) bool {
			return id > 0 && playerFeatherFits(e, w.game.Items[id], l.route.To) && w.countItem(e, id) > used[id]
		}
		kind := "单人羽毛"
		if !available(l.feather) {
			group := map[int]int{5000: 13045, 4000: 13044, 2000: 13042}[l.route.To]
			if available(group) {
				l.feather = group
				kind = "集体羽毛"
			} else {
				kind = "羽毛（单人或集体）"
				if missing[l.route.To] == 0 {
					villages = append(villages, l.route.To)
				}
				missing[l.route.To]++
			}
		}
		used[l.feather]++
		a.MaterialIDs = append(a.MaterialIDs, l.feather)
		a.Materials = append(a.Materials, w.assistFloorName(l.route.To)+kind+" 1 根")
	}
	for id := 2760; id <= 2764; id++ {
		if w.game.Items[id] == nil {
			a.Reason = "缺少宝玉资料"
			return a, nil
		}
		a.MaterialIDs = append(a.MaterialIDs, id)
		a.Materials = append(a.Materials, w.game.Items[id].Name+" 1 件")
	}
	if len(villages) > 0 {
		var gaps []string
		for _, dest := range villages {
			gaps = append(gaps, fmt.Sprintf("%s %d 根", w.assistFloorName(dest), missing[dest]))
		}
		if a.Reason != "" {
			a.Reason += "。"
		}
		a.Reason += "还缺羽毛（单人或同村集体）：" + strings.Join(gaps, "、")
	}
	return a, trip
}

func (w *World) residentGems(e *entity) (proto.AssistScript, float64) {
	if !e.eventNow(45) && e.floor != 5000 || e.eventDone(45) || !w.residentIslandQuestReady(e) {
		return proto.AssistScript{}, 0
	}
	r := e.aiActor.resident
	if r.lastScript == gemsID && w.now().Before(r.lastScriptUntil) || w.residentWorkBlocked(e, residentBid{Goal: "quest", Quest: gemsID}) {
		return proto.AssistScript{}, 0
	}
	missing := 0
	for _, site := range gemSites {
		if !w.hasItem(e, site.item) {
			if w.residentDownBlocked(e, site.area) || w.residentSharedTrainingDanger(e, site.area) {
				return proto.AssistScript{}, 0
			}
			missing++
		}
	}
	if !w.residentHuntReady(e, missing) {
		return proto.AssistScript{}, 0
	}
	a, _ := w.gemEntry(e)
	a.Title += " · 集齐四玉换月光的手镯"
	if a.Reason != "" {
		return proto.AssistScript{}, 0
	}
	if e.eventNow(45) {
		return a, 6
	}
	return a, 5
}

func (t *gemTrip) advance() { t.legs = t.legs[1:] }

func (w *World) gemTripGap(e *entity, trip *gemTrip) string {
	if why := w.gemInventoryGap(e); why != "" {
		return why
	}
	if len(trip.legs) == 0 {
		return "请核对四宝玉进度"
	}
	if residentHasFreight(e) || w.automaticWarpBlocked(e) {
		for _, leg := range trip.legs {
			if leg.feather != 0 {
				return w.protectPlayerQuestFeather(e, activities.Step{Target: leg.route}).Blocked
			}
		}
	}
	l := trip.legs[0]
	r := l.route
	if e.floor != r.Floor {
		return "位置改变，请重新确认四宝玉路线"
	}
	// Do not spend another feather after a player moves a previously
	// collected gem out of the bag. The next start replans missing sites.
	for i, held := range trip.held {
		if held && !w.hasItem(e, 2760+i) {
			return "结晶石或宝玉有变化，请重新确认"
		}
	}
	return ""
}

func (w *World) stepGems(e *entity, t *playerAssistTask) {
	trip := t.gems
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	if why := w.gemTripGap(e, trip); why != "" {
		stop(why)
		return
	}
	l := trip.legs[0]
	r := l.route
	t.sendStatus(e, "running", l.title, false)
	if w.tickFieldRecovery(e) {
		return
	}
	if policy, state := e.fieldRecoveryPolicy(); state.paused {
		w.pausePlayerAssistUntil(e, state.pauseTrigger, "请先恢复体力", assistResumeCondition{encounterHP: policy.resumeAt})
		return
	}
	switch r.Action {
	case "feather":
		n := w.gemScholarNow()
		if n == nil || n.floor != trip.scholar {
			stop("学者位置改变，请重新确认羽毛")
			return
		}
		for slot := data.EquipSlots; slot < data.ItemSlots; slot++ {
			it := e.inv[slot]
			if it != nil && it.ID == l.feather && playerFeatherFits(e, w.itemDef(it), r.To) {
				w.useWarp(e, slot, w.itemDef(it))
				if e.floor != r.To {
					stop("羽毛未送达，请核对飞行条件")
					return
				}
				trip.advance()
				return
			}
		}
		stop("缺少已确认的羽毛，请重新确认行程")
		return
	case "walk", "encounter":
		w.stepJadeRoute(e, t, 2760)
		return
	}
	var n *entity
	step := activities.Step{Target: r}
	switch r.Action {
	case "request", "submit":
		n = w.gemScholarNow()
		if n == nil || n.floor != trip.scholar || n.floor != e.floor || n.x != r.At[0] || n.y != r.At[1] {
			stop("学者位置变化，请重新确认")
			return
		}
		if r.Action == "request" && w.freeBagSlots(e) < 1 {
			stop("请为结晶石留一格")
			return
		}
		step.Target.Action = "exchange"
		step.DialogueEvent = 45
		step.DialogueType = "request"
		if r.Action == "submit" {
			if !e.eventNow(45) {
				stop("未接到学者的委托")
				return
			}
			for id := 2760; id <= 2764; id++ {
				if w.countItem(e, id) != 1 {
					stop("缺少结晶石或宝玉，请重新核对")
					return
				}
			}
			step.DialogueType = "exchange"
		} else if e.eventNow(45) {
			stop("委托已变化，请核对结晶石")
			return
		}
	case "gate":
		n = w.residentActivityNPC(r)
		if n == nil || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "453f35b0251f3f08ef117864f79f2c66cc491c551a9b3626e82acf02428b1d23" || !e.eventDone(4) || e.char.Level < 65 {
			stop("洞窟守门人条件不符")
			return
		}
	case "battle":
		n = w.blockingBridgeGuard(100, 472, 297)
		if n == nil {
			trip.advance()
			return
		}
		if trip.attempted || fmt.Sprintf("%x", sha256.Sum256([]byte(n.npc.Arg))) != "f20eccc284ff013195f52a5d011f4a2d999044c5ad887abc46cde0b9fbfa78b3" {
			stop("愿藏仍在守桥，请检查后重试")
			return
		}
	default:
		stop("请核对四宝玉路线")
		return
	}
	goal := aiWaypoint{x: n.x, y: n.y, radius: 1}
	if !goal.reached(e.x, e.y) {
		w.walkPlayerAssistRoute(e, t, r, goal)
		return
	}
	if r.Action == "battle" {
		trip.attempted = true
	}
	before := w.countItem(e, 2765)
	t.answering = true
	res := e.captureResidentNPC()
	defer func() { t.answering = false; e.residentNPC = nil }()
	w.runAssistDialogue(e, t, step, n, res)
	if e.window != nil && e.window.npc == n.id {
		w.dismissWindow(e)
	}
	switch {
	case r.Action == "battle" && e.fight != nil:
		return
	case r.Action == "gate" && e.floor == r.To:
		trip.advance()
	case r.Action == "request" && e.eventNow(45) && w.countItem(e, 2764) == 1:
		trip.held[4] = true
		trip.advance()
	case r.Action == "submit" && e.eventDone(45) && w.countItem(e, 2765) == before+1:
		w.finishPlayerAssistTask(e, "done", "已交四宝玉和结晶石，获得月光的手镯")
	default:
		stop(res.describe("四宝玉对话未完成，请核对条件"))
	}
}

// Use the visible opponent, never its pre-rolled loot. Keep fighting
// after a target falls so its reward can reach normal battle settlement.
func (t *gemTrip) hunt(e *entity, area *data.EncountArea) bool {
	if len(t.legs) == 0 || e.fight == nil {
		return false
	}
	s := t.legs[0].site
	if s == nil || area.Index != s.area || e.floor != s.floor {
		return false
	}
	for _, f := range e.fight.b.F {
		if f != nil && f.Enemy() && f.Seed != nil && f.Seed.EnemyID == s.enemy {
			return true
		}
	}
	return false
}

func (w *World) stepJadeRoute(e *entity, t *playerAssistTask, base int) {
	trip := t.gems
	l := trip.legs[0]
	r := l.route
	stop := func(msg string) { w.finishPlayerAssistTask(e, "stopped", msg) }
	switch r.Action {
	case "walk":
		if r.To == 0 && e.x == r.At[0] && e.y == r.At[1] {
			trip.advance()
			return
		}
		w.walkPlayerAssistRouteStep(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1], exitFloor: r.To}, func() {
			if r.To != 0 && e.floor == r.To {
				trip.advance()
			}
		})
		return
	case "encounter":
		if w.hasItem(e, l.site.item) {
			trip.held[l.site.item-base] = true
			trip.advance()
			return
		}
		if w.freeBagSlots(e) == 0 {
			stop("背包已满，请整理后按缺玉进度继续")
			return
		}
		if !w.activityEncounterEnabled(e, r) || w.residentDownBlocked(e, r.Encounter) {
			stop("请检查驱魔和遇敌设置")
			return
		}
		if e.x != r.At[0] || e.y != r.At[1] {
			w.walkPlayerAssistRoute(e, t, r, aiWaypoint{x: r.At[0], y: r.At[1]})
			return
		}
		if w.belowEncounterHP(e, 40) {
			w.pausePlayerAssistUntil(e, w.encounterHPReason(e, 40), "请先恢复体力", assistResumeCondition{encounterHP: 40})
			return
		}
		w.assistStationary(e, &t.nextEncounter)
		return
	}
}

func (w *World) residentHuntReady(e *entity, missing int) bool {
	return missing <= 0 || w.residentHuntEquipped(e) && w.gemDoses(e) >= 2*missing
}

func (w *World) residentHuntEquipped(e *entity) bool {
	pet := w.petAt(e, e.pets.Battle)
	// A high level alone did not keep lightly equipped travellers
	// alive in repeated fire encounters. Check the actual loadout.
	return e.char.Level >= 100 && pet != nil && pet.Level >= 90 && pet.HP > 0 && w.residentHuntProtection(e)
}

func (w *World) residentHuntProtection(e *entity) bool {
	if e.inv[data.SlotBody] == nil || e.inv[data.SlotArm] == nil {
		return false
	}
	kit := w.residentTrainingLoadout(e)
	if kit.Health < 600 || kit.Defense < 180 {
		return false
	}
	return true
}

func (w *World) gemDoses(e *entity) int {
	doses := 0
	for _, it := range e.inv[data.EquipSlots:] {
		d := w.itemDef(it)
		if isBattleRecovery(d) && d.Field != 1 && !w.reserveHaroHerb(e, d.ID) && argNum(d.Argument, "体", 1) >= 100 {
			doses += it.count()
		}
	}
	return doses
}
