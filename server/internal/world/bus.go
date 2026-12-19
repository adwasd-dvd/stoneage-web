package world

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 长毛象巴士与加美航空（npc/npc_bus.c、npc_airplane.c "Made from Bus"）：会沿着路线走动的 NPC，乘客是它的队员。
//
//	参数  routenum、routetoN（巴士 "x,y;x,y;…"，飞机 "楼层,x,y;…"，换楼层就连乘客一起传送）、routenameN（路线名）、
//	      waittime（到站后等几秒再开，预设 180）、needstone（车资）、needlevel、denieditem（不准带的道具）、oneway（飞机单程）、
//	      msg_gettingon / msg_notparty / msg_overparty / msg_denieditem / msglevel / msg_stone / msg_start / msg_end（没写用预设的话）。
//	上车  面向停着的巴士说话（NPC_BusCheckJoinParty）：开走了不能上（msg_gettingon）、组队中不能上、满员（队伍 5 格，司机占 1 格）、
//	      带着禁带道具或货物、等级不够、钱不够都不行；付了车资就加入巴士的队伍（CHAR_JoinParty_Main：巴士是队长，乘客跟着它走）。
//	运行  mode 0 每 5 秒检查是否等过 waittime（乘客喊 go 可以提早出发）→ mode 1 按车辆类型逐步行驶
//	      → 走完全部点 mode 3，按原版整数秒检查到站时间后解散队伍（乘客下车）、
//	      随机挑一条路线并掉头（roundtrip）。飞机 oneway 在目的地清客后空载沿线折返，回起点才候客。
//	巴士的队伍沿用 party.go：巴士实体带一个什么都不送的 nopClient，队员跟随（partyFollow）、换楼层一起传（placeOnFloor）都照旧。
//	发车与到站播放音效。路线名写在上车讯息里。
//	路线  原版 MAP_walkAble 对 CHAR_TYPEBUS（巴士、飞机与它们的乘客）一律回 TRUE：不看通行，每步朝目标点直走（NPC_Util_getDirFromTwoPoint）。
//	      以前这里照一般 NPC 查通行、被挡就往旁边滑，在桥头会来回打转卡死。现在开机时把每条路线相邻两站之间连成直线的逐格路径
//	      （busRoute.path，x、y 各自每步靠近 1 格），行驶时只按下标走、回程倒着走，不再临时算；两站不在同一层（飞机）就在那一步传送。

const (
	busLoopTime      = 200 * time.Millisecond // NPC_BUS_LOOPTIME
	airplaneLoopTime = 100 * time.Millisecond // NPC_AIR_LOOPTIME
	busWaitPoll      = 5 * time.Second        // NPC_*_WAITINGMODE_WAITTIME
	busWaitTime      = 180 * time.Second      // NPC_*_WAITTIME_DEFAULT
	busArrived       = 3 * time.Second        // mode 3
)

var busDefaultMsg = map[string]string{
	"msg_gettingon":  "PAON！（你无法於中途加入我们唷！）",
	"msg_notparty":   "PAPAON！！无法以团队加入唷！",
	"msg_overparty":  "PAON！！人数已满。",
	"msg_denieditem": "PAPAON！！我可不要这个道具！",
	"msg_allowitem":  "哇喔~(想要那个道具啊!)",
	"msglevel":       "PAPAON！！你的等级还不够唷！",
	"msg_stone":      "PAPAON！！金钱不足唷！",
	"msg_event":      "PAON！！你无法加入唷！",
	"msg_start":      "哇喔~(出发进行)",
	"msg_end":        "哇喔~(到罗)",
}

type busRoute struct {
	name      string
	points    [][3]int     // 楼层, x, y（参数写的站点）
	path      [][3]int     // 开机算好的逐格路径，包含跨楼层传送
	waypoints map[int]bool // 中途配置点在 path 中的下标
}

type bus struct {
	routes         []busRoute
	cur            int  // 现在走的路线
	step           int  // 现在站在 path 的第几格
	reverse        bool // 回程（NPC_WORK_ROUNDTRIP）
	mode           int  // 0 停站 1 行驶 3 到站
	se             bool // seflg：发车、到站时对附近的人放音效
	sound          int  // 巴士 60，飞机默认 77（WAVE 可覆盖）
	at             time.Time
	lastLoop       time.Time
	nextLoop       time.Time
	targetSelected bool
	wait           time.Duration
	oneway         bool
	airplane       bool
	deny, allow    []int
	pickup         bool
	level          int
	stone          int
}

// nopClient 给会走动的 NPC 当队长用：party.go 会对队长送讯息，NPC 没有连线，全部丢掉。
type nopClient struct{}

func (nopClient) Send(proto.Message) {}
func (nopClient) Kick(string)        {}

// newBus 按参数建巴士（NPC_BusInit）；参数不全回 nil（原版 return FALSE，NPC 不建）。
func (w *World) newBus(n *entity) *bus {
	arg := n.npc.Arg
	num := npcArgNum(arg, "routenum")
	if num <= 0 {
		return nil
	}
	b := &bus{airplane: n.npc.Function == "Airplane", wait: busWaitTime}
	b.sound = 60
	if b.airplane {
		b.sound = 77
		if value, ok := data.ArgField(arg, "WAVE"); ok {
			b.sound = data.Atoi(value)
		}
	}
	for i := 1; i <= num; i++ {
		s, ok := data.ArgField(arg, fmt.Sprintf("routeto%d", i))
		if !ok {
			return nil
		}
		r := busRoute{}
		r.name, _ = data.ArgField(arg, fmt.Sprintf("routename%d", i))
		for _, pt := range strings.Split(s, ";") {
			f := strings.Split(strings.TrimSpace(pt), ",")
			switch {
			case len(f) >= 3: // 飞机：楼层,x,y
				r.points = append(r.points, [3]int{data.Atoi(f[0]), data.Atoi(f[1]), data.Atoi(f[2])})
			case len(f) == 2:
				r.points = append(r.points, [3]int{n.floor, data.Atoi(f[0]), data.Atoi(f[1])})
			}
		}
		if len(r.points) < 2 {
			return nil
		}
		r.buildPath()
		b.routes = append(b.routes, r)
	}
	if value, ok := data.ArgField(arg, "waittime"); ok {
		if seconds, err := strconv.Atoi(strings.TrimSpace(value)); err == nil && seconds >= 0 {
			b.wait = time.Duration(seconds) * time.Second
		}
	}
	b.stone = max(0, npcArgNum(arg, "needstone"))
	b.level = max(0, npcArgNum(arg, "needlevel"))
	b.oneway = npcArgNum(arg, "oneway") == 1
	b.se = npcArgNum(arg, "seflg") != 0
	b.deny, b.allow = busItemIDs(arg, "denieditem"), busItemIDs(arg, "allowitem")
	_, b.pickup = data.ArgField(arg, "pickupitem")
	b.cur = w.rnd.IntN(len(b.routes))
	b.step = 0 // 停在路线的起点上
	if npcArgNum(arg, "reverse") == 1 {
		b.reverse = true
		b.step = len(b.routes[b.cur].path) - 1
	}
	b.at = w.now()
	b.lastLoop, b.nextLoop = b.at, b.at.Add(busWaitPoll)
	// 停在路线的起点上（.create 的出生点通常就是它）
	p0 := b.routes[b.cur].points[0]
	if b.reverse {
		p0 = b.routes[b.cur].points[len(b.routes[b.cur].points)-1]
	}
	n.floor, n.x, n.y = p0[0], p0[1], p0[2]
	return b
}

func busItemIDs(arg, key string) []int {
	s, _ := data.ArgField(arg, key)
	var ids []int
	for _, part := range strings.Split(s, ",") {
		if id := data.Atoi(part); id > 0 {
			ids = append(ids, id)
		}
	}
	return ids
}

func (w *World) busMsg(n *entity, key string) string {
	if s, ok := data.ArgField(n.npc.Arg, key); ok && s != "" {
		return s
	}
	return busDefaultMsg[key]
}

// busSay：巴士对一个人说话（NPC_BusSendMsg）。
func (w *World) busSay(n, p *entity, key string) {
	if p.client != nil {
		w.npcSay(p, n, w.busMsg(n, key))
	}
}

func (w *World) busPassengers(n *entity) []*entity {
	var out []*entity
	if n.party != nil {
		for _, m := range n.party.slots[1:] {
			if m != nil {
				out = append(out, m)
			}
		}
	}
	return out
}

func (n *entity) changesPassengerAppearance() bool {
	return n != nil && n.bus != nil && n.sprite > 0 && n.sprite != 100355 && n.sprite != 100461
}

// The transport party determines the temporary appearance. The character's
// saved base appearance stays available when the passenger leaves.
// CHAR_CHECKJOINENEMY checks the party leader, even on routes that
// leave the passenger's appearance unchanged.
func (e *entity) isPassenger() bool {
	return e.isFollower() && e.party.leader() != nil && e.party.leader().bus != nil
}

func (e *entity) passengerSprite() int {
	if !e.isFollower() {
		return 0
	}
	vehicle := e.party.leader()
	if !vehicle.changesPassengerAppearance() {
		return 0
	}
	if vehicle.sprite == 100348 { // _SHIP_MATEMO
		return 102062 + min(11, max(0, (e.char.Sprite-100000)/20))
	}
	return vehicle.sprite
}

func (w *World) dismountTransportPassenger(p, vehicle *entity) {
	if vehicle.changesPassengerAppearance() && p.pets != nil && p.pets.Ride >= 0 {
		w.interruptRide(p)
		w.petsChanged(p)
	}
}

// transportDisembark returns passengers stranded off walkable terrain to their record point.
func (w *World) transportDisembark(p, vehicle *entity) {
	if p == vehicle || vehicle.bus == nil {
		return
	}
	if vehicle.changesPassengerAppearance() {
		w.updateSprite(p)
	}
	if p.floor != vehicle.floor {
		return
	}
	if f := w.game.Floors[p.floor]; f != nil && w.game.Tiles.Walkable(f, p.x, p.y) {
		for _, step := range MOVE {
			if w.game.Tiles.Walkable(f, p.x+step[0], p.y+step[1]) {
				return
			}
		}
	}
	h := w.validRecordPoint(p.char)
	w.placeOnFloor(p, h.Floor, h.X, h.Y, p.dir)
	w.save(p)
	w.sysMsg(p, "这里无法步行，已送你返回记录点。", colorYellow)
}

// busTalk 处理点击交通 NPC 的对话；相邻玩家可以直接上车。
func (w *World) busTalk(p, n *entity) {
	if n.bus == nil || chebyshev(p, n) > 1 {
		return
	}
	if p.party != nil && p.party.leader() == n {
		return
	}
	if p.x != n.x || p.y != n.y {
		w.face(p, n)
	}
	w.busBoard(p, n)
}

// busChat lets any passenger start their own vehicle from local or party chat.
func (w *World) busChat(p *entity, text string) bool {
	if p.party == nil || !busDepartureCommand(text) {
		return false
	}
	n := p.party.leader()
	if n.bus == nil || n.floor != p.floor {
		return false
	}
	if n.bus.mode == 0 && !p.busy() {
		w.busStart(n)
	}
	return true
}

func busDepartureCommand(text string) bool {
	return strings.Contains(text, "出发") || strings.Contains(text, "Go") ||
		strings.Contains(text, "go") || strings.EqualFold(strings.TrimSpace(text), "go")
}

// busBoard 是 NPC_BusCheckJoinParty + CHAR_JoinParty_Main。
func (w *World) busBoard(p, n *entity) {
	b := n.bus
	if p.busy() || chebyshev(p, n) > 1 {
		return
	}
	if b.mode != 0 {
		w.busSay(n, p, "msg_gettingon")
		return
	}
	if p.party != nil {
		w.busSay(n, p, "msg_notparty")
		return
	}
	if n.party != nil && n.party.free() < 0 {
		w.busSay(n, p, "msg_overparty")
		return
	}
	for _, id := range b.deny {
		if w.hasItem(p, id) {
			w.busSay(n, p, "msg_denieditem")
			return
		}
	}
	if w.hasItemWhere(p, func(d *data.ItemDef) bool { return d.Type == data.ItemWares }) { // _ITEM_CHECKWARES
		w.sysMsg(p, "无法携带货物上车。", colorYellow)
		return
	}
	for _, id := range b.allow {
		if !w.hasItem(p, id) {
			w.busSay(n, p, "msg_allowitem")
			return
		}
	}
	if b.level > 0 && p.char.Level < b.level {
		w.busSay(n, p, "msglevel")
		return
	}
	if b.stone > 0 && p.char.Gold < b.stone {
		w.busSay(n, p, "msg_stone")
		return
	}
	w.joinPartyMain(p, n)
	if n.changesPassengerAppearance() {
		w.dismountTransportPassenger(p, n)
		w.updateSprite(p)
	}
	if b.stone > 0 {
		p.noteResidentGold("乘坐" + n.name)
		p.char.Gold -= b.stone
		w.sendInventory(p) // H5 reads the fare balance from Inventory.Gold.
		w.sendStatus(p)
		w.sysMsg(p, fmt.Sprintf("支付了%d Stone！", b.stone), colorYellow)
		w.saveProgress(p)
	}
	if name := b.routes[b.cur].name; name != "" {
		w.sysMsg(p, "上车了："+name, colorYellow)
	}
	w.sysMsg(p, fmt.Sprintf("将在 %d 秒后出发。乘客可在附近或队伍频道喊「出发」或 go 提前发车。", b.secondsToDeparture(w.now())), colorYellow)
}

// GMSV checks pickupitem when a member leaves the vehicle party. The vehicle's
// end-of-route disband takes a different branch and does not collect tickets.
func (w *World) collectTransportTickets(p, vehicle *entity) {
	b := vehicle.bus
	if b == nil || !b.pickup {
		return
	}
	changed := false
	for _, id := range b.allow {
		slot := -1
		for i, item := range p.inv {
			if item != nil && item.ID == id {
				slot = i
				break
			}
		}
		if slot < 0 {
			break
		}
		w.useUp(p, slot)
		changed = true
	}
	if changed {
		w.itemsChanged(p)
	}
}

func (b *bus) secondsToDeparture(now time.Time) int {
	first := b.at.Truncate(time.Second).Add(b.wait + time.Second)
	next := b.nextLoop
	if until := first.Sub(next); until > 0 {
		next = next.Add((until + busWaitPoll - 1) / busWaitPoll * busWaitPoll)
	}
	return max(0, int((next.Sub(now)+time.Second-1)/time.Second))
}

// busStationTalk distinguishes the station guide from the vehicle and describes its stop.
func (w *World) busStationTalk(p, guide *entity) {
	var stops []string
	for _, vehicle := range w.buses {
		b := vehicle.bus
		r := b.routes[b.cur]
		for _, i := range []int{0, len(r.points) - 1} {
			point := r.points[i]
			if point[0] != guide.floor || max(abs(point[1]-guide.x), abs(point[2]-guide.y)) > 10 {
				continue
			}
			status := "尚未停靠"
			if b.mode == 0 && vehicle.floor == point[0] && vehicle.x == point[1] && vehicle.y == point[2] {
				status = fmt.Sprintf("正在候客，约 %d 秒后出发", b.secondsToDeparture(w.now()))
			}
			stops = append(stops, fmt.Sprintf("%s (%d,%d) %s", r.name, point[1], point[2], status))
			break
		}
	}
	if len(stops) == 0 {
		return
	}
	w.sysMsg(p, strings.Join(stops, "；"), colorYellow)
	w.sysMsg(p, "请点击停靠的交通 NPC 上车，或面对它按组队。上车后可喊「出发」或 go 提前发车。", colorYellow)
}

func (w *World) busStart(n *entity) {
	b := n.bus
	b.mode, b.at = 1, w.now()
	b.nextLoop = b.lastLoop.Add(w.busInterval(b))
	w.busSE(n)
	for _, m := range w.busPassengers(n) {
		w.busSay(n, m, "msg_start")
	}
}

func (w *World) busInterval(b *bus) time.Duration {
	if b.mode == 0 {
		return busWaitPoll
	}
	if b.airplane {
		if w.Rules.AirplaneStep > 0 {
			return w.Rules.AirplaneStep
		}
		return airplaneLoopTime
	}
	if w.Rules.BusStep > 0 {
		return w.Rules.BusStep
	}
	return busLoopTime
}

func (w *World) nextBusLoop() time.Time {
	var next time.Time
	for _, n := range w.buses {
		at := n.bus.nextLoop
		if next.IsZero() || at.Before(next) {
			next = at
		}
	}
	return next
}

func (w *World) tickBuses() {
	now := w.now()
	for _, n := range w.buses {
		b := n.bus
		if now.Before(b.nextLoop) {
			continue
		}
		b.lastLoop, b.nextLoop = now, now.Add(w.busInterval(b))
		w.busLoop(n)
		b.nextLoop = now.Add(w.busInterval(b))
	}
}

func (w *World) busLoop(n *entity) {
	b := n.bus
	now := w.now()
	switch b.mode {
	case 0:
		if now.Unix() > b.at.Unix()+int64(b.wait/time.Second) {
			w.busStart(n)
		}
	case 1:
		w.busWalk(n)
	case 3:
		if now.Unix() <= b.at.Unix()+int64(busArrived/time.Second) {
			return
		}
		w.leaveParty(n, false) // 乘客下车（CHAR_DischargeParty）
		b.cur = w.rnd.IntN(len(b.routes))
		b.reverse = !b.reverse
		b.step = 0
		b.targetSelected = false
		if b.reverse {
			b.step = len(b.routes[b.cur].path) - 1
		}
		b.mode, b.at = 0, now
		if b.airplane && b.oneway && b.reverse {
			b.mode = 1 // NPC_AirLoop skips the destination's waiting stop on a one-way route.
		}
	}
}

// busWalk 是 NPC_Bus_walk 的固定路径版：沿 path 走一格（回程倒着走），乘客跟着（partyFollow）；走到路径尽头就到站。
// 下一格不在同一层或不相邻（飞机换楼层、开机时没找到路）就传送过去（NPC_BusSetPoint 的 CHAR_warpToSpecificPoint）。
func (w *World) busWalk(n *entity) {
	b := n.bus
	route := b.routes[b.cur]
	path := route.path
	next := b.step + 1
	if b.reverse {
		next = b.step - 1
	}
	if next < 0 || next >= len(path) {
		b.step = max(0, min(len(path)-1, b.step))
		b.mode, b.at = 3, w.now()
		w.busSE(n)
		for _, m := range w.busPassengers(n) {
			w.busSay(n, m, "msg_end")
		}
		return
	}
	t := path[next]
	// SetPoint takes one loop to select a same-floor waypoint. For an airplane
	// crossing floors it warps the full party during that same loop.
	if route.waypoints[b.step] && t[0] == n.floor && t != path[b.step] && !b.targetSelected {
		b.targetSelected = true
		return
	}
	warp := t[0] != n.floor || abs(t[1]-n.x) > 1 || abs(t[2]-n.y) > 1
	if !warp && (t[1] != n.x || t[2] != n.y) && w.blockedByGround(n.floor, t[1], t[2]) {
		n.dir = moveDir(t[1]-n.x, t[2]-n.y)
		return
	}
	b.targetSelected = false
	b.step = next
	if warp {
		w.npcWarp(n, t[0], t[1], t[2])
		return
	}
	if t[1] == n.x && t[2] == n.y {
		return
	}
	ox, oy := n.x, n.y
	n.x, n.y, n.dir = t[1], t[2], moveDir(t[1]-ox, t[2]-oy)
	w.broadcastMove(n)
	w.partyFollow(n, ox, oy)
}

// buildPath 把路线的站点串成逐格路径：同一层的相邻两站之间直线走（x、y 各自每步靠近 1 格，原版 getDirFromTwoPoint 的走法，
// 不查通行：原版 MAP_walkAble 对巴士一律 TRUE）；换楼层就只接上目标点（行驶时传送）。
func (r *busRoute) buildPath() {
	r.path = [][3]int{r.points[0]}
	r.waypoints = make(map[int]bool)
	for i := 1; i < len(r.points); i++ {
		a, t := r.points[i-1], r.points[i]
		if a[0] != t[0] || a == t {
			r.path = append(r.path, t)
		} else {
			x, y := a[1], a[2]
			for x != t[1] || y != t[2] {
				x, y = x+sign(t[1]-x), y+sign(t[2]-y)
				r.path = append(r.path, [3]int{a[0], x, y})
			}
		}
		if i < len(r.points)-1 {
			r.waypoints[len(r.path)-1] = true
		}
	}
}

// npcWarp 把会走动的 NPC（与它的队伍）传到别的楼层。
func (w *World) npcWarp(n *entity, floor, x, y int) {
	f := w.game.Floors[floor]
	if f == nil || !f.In(x, y) {
		return
	}
	w.placeOnFloor(n, floor, x, y, n.dir)
}

// busSE 是 CHAR_sendSEoArroundCharacter：发车、到站时向附近未在战斗的玩家发送线路音效。
func (w *World) busSE(n *entity) {
	if !n.bus.se {
		return
	}
	msg := &proto.Sound{X: n.x, Y: n.y, Se: n.bus.sound}
	for _, o := range w.floors[n.floor] {
		if o.client != nil && o.fight == nil && abs(o.x-n.x) <= ViewRadius && abs(o.y-n.y) <= ViewRadius {
			o.client.Send(msg)
		}
	}
}
