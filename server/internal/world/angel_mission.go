package world

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

const (
	angelTokenID = 2884
	heroTokenID  = 2885
)

func (e *entity) angelMissionActor() store.AngelMissionActor {
	actor := store.AngelMissionActor{ID: e.char.ID}
	if e.aiActor != nil {
		actor.Profile = e.aiActor.key
	}
	return actor
}

// angelMissionCondition mirrors NPC_ActionMissionAngelCheck and
// NPC_ActionMissionHeroCheck. Token instances refer to the persistent
// assignment, whose row binds both characters and the mission.
func (w *World) angelMissionCondition(e *entity, name string, mission int) bool {
	if _, exists := w.game.AngelMissions[mission]; !exists {
		return false
	}
	state := store.AngelMissionActive
	switch {
	case strings.HasSuffix(name, "_OVER"):
		state = store.AngelMissionHeroComplete
	case strings.HasSuffix(name, "_OUT"):
		state = store.AngelMissionExpired
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, e.angelMissionActor())
	if err != nil {
		w.log.Warn("读取天使召唤归属失败", "err", err)
		return false
	}
	if m.Mission != mission || m.State != state {
		return false
	}
	owner, item := m.AngelID, angelTokenID
	if strings.HasPrefix(name, "HERO_") {
		owner, item = m.HeroID, heroTokenID
	}
	if owner != e.char.ID {
		return false
	}
	if !strings.Contains(name, "_I_") {
		return true
	}
	for _, token := range e.inv[data.EquipSlots:] {
		if token != nil && token.ID == item && token.AngelMissionID == m.ID {
			return true
		}
	}
	return false
}

const angelAskSeq = 520 // CHAR_WINDOWTYPE_ANGEL_ASK

const angelInvitation = "目前魔族肆虐，精灵们需要你的帮忙，前往寻找勇者来消灭这些魔族，你是否愿意帮忙？"

func (w *World) gmOfferAngelMission(gm *entity, angelAccount, heroAccount string, missionID int) {
	if _, ok := w.game.AngelMissions[missionID]; !ok {
		gmReply(gm, "找不到这项精灵召唤任务。")
		return
	}
	var angel, hero *entity
	for _, p := range w.players {
		if p.aiActor != nil {
			continue
		}
		if strings.EqualFold(p.account, angelAccount) {
			angel = p
		}
		if strings.EqualFold(p.account, heroAccount) {
			hero = p
		}
	}
	if angel == nil || hero == nil || angel == hero {
		gmReply(gm, "使者和勇者须是这条线路上两个不同的在线角色。")
		return
	}
	if _, err := w.offerAngelMission(angel, hero, missionID); err != nil {
		if errors.Is(err, store.ErrAngelMissionUnavailable) {
			gmReply(gm, "使者或勇者已经有任务，或任务表已满。")
		} else {
			w.log.Warn("创建使者任务失败", "err", err)
			gmReply(gm, "暂时无法派发精灵召唤任务。")
		}
		return
	}
	gmReply(gm, "已向使者发出邀请。")
}

func (w *World) offerAngelMission(angel, hero *entity, missionID int) (store.AngelMission, error) {
	if !w.Flush(time.Second) {
		return store.AngelMission{}, errors.New("待写入的角色存档尚未完成")
	}
	var events [2]store.AngelMissionEvents
	keep := func(s string) string {
		return flagsString(slices.DeleteFunc(parseFlags(s), func(flag int) bool {
			return flag >= 224 && flag <= 255
		}))
	}
	for i, p := range []*entity{angel, hero} {
		events[i] = store.AngelMissionEvents{Done: keep(p.char.EndEvents), Now: keep(p.char.NowEvents)}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.OfferAngelMission(ctx, store.AngelMission{
		AngelID: angel.char.ID, HeroID: hero.char.ID, Mission: missionID, Deadline: w.now().Add(time.Hour).Unix(),
		AngelProfile: angel.angelMissionActor().Profile, HeroProfile: hero.angelMissionActor().Profile,
	}, events)
	if err != nil {
		return store.AngelMission{}, err
	}
	for i, p := range []*entity{angel, hero} {
		p.char.EndEvents, p.char.NowEvents = events[i].Done, events[i].Now
		p.questDirty = true
	}
	if isAngelResident(angel) {
		angel.aiActor.angelHandoff = true
	} else {
		w.showAngelOffer(angel, m)
	}
	w.sysMsg(angel, "精灵正在召唤你。", colorYellow)
	return m, nil
}

func (w *World) showAngelOffer(p *entity, m store.AngelMission) {
	if p.window != nil || p.busy() {
		return
	}
	p.window = &npcWindow{seq: angelAskSeq, buttons: BtnYesNo, kind: "message", text: angelInvitation, angelOfferID: m.ID}
	p.client.Send(&proto.NpcWindow{Seq: angelAskSeq, Buttons: BtnYesNo, Kind: "message", Text: angelInvitation})
}

func (w *World) resumeAngelOffer(p *entity) {
	if len(w.game.AngelMissions) == 0 || p.aiActor != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, p.angelMissionActor())
	if err != nil {
		w.log.Warn("检查待接取的精灵召唤任务失败", "err", err)
		return
	}
	if m.AngelID == p.char.ID && m.State == store.AngelMissionOffered {
		w.showAngelOffer(p, m)
	}
}

func (w *World) answerAngelOffer(p *entity, id int64, button int) {
	if button != BtnYes && button != BtnNo {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	actor := p.angelMissionActor()
	m, err := w.db.FindAngelMission(ctx, actor)
	if err != nil || m.ID != id || m.AngelID != p.char.ID || m.State != store.AngelMissionOffered {
		w.sysMsg(p, "很抱歉，这项精灵召唤已失效。", colorYellow)
		return
	}
	if button == BtnNo {
		if err := w.db.DeclineAngelMission(ctx, m.ID, actor); err != nil {
			w.log.Warn("谢绝精灵召唤失败", "err", err)
			w.showAngelOffer(p, m)
		} else {
			p.client.Send(&proto.NpcWindow{Seq: -1, Buttons: BtnOK, Kind: "message",
				Text: "真是遗憾。\n少了你的帮助，看来魔族会继续危害大陆的人民了。"})
		}
		return
	}
	mission, ok := w.game.AngelMissions[m.Mission]
	angelDef, heroDef := w.game.Items[angelTokenID], w.game.Items[heroTokenID]
	if !ok || angelDef == nil || heroDef == nil {
		w.sysMsg(p, "任务或信物资料不完整。", colorYellow)
		return
	}
	next := *p.inv
	defs := []*data.ItemDef{angelDef, heroDef}
	placed := 0
	for slot := data.EquipSlots; slot < len(next) && placed < len(defs); slot++ {
		if next[slot] == nil {
			token := w.newItem(defs[placed])
			token.AngelMissionID = m.ID
			if token.ID == angelTokenID {
				token.Memo = fmt.Sprintf("精灵使者 %s 的信物，装备后不遇敌。", p.name)
			}
			next[slot] = token
			placed++
		}
	}
	if placed != len(defs) {
		w.sysMsg(p, "空间栏位不足。至少要有两个空道具栏位。", colorYellow)
		w.showAngelOffer(p, m)
		return
	}
	if !w.Flush(time.Second) {
		w.sysMsg(p, "角色存档忙，请再试一次。", colorYellow)
		w.showAngelOffer(p, m)
		return
	}
	now := w.now()
	if err := w.db.AcceptAngelMission(ctx, m.ID, actor, now.Unix(), now.Add(mission.Limit).Unix(), next.String()); err != nil {
		w.sysMsg(p, "暂时无法接受精灵召唤。", colorYellow)
		w.showAngelOffer(p, m)
		return
	}
	p.inv, p.char.Items = &next, next.String()
	w.sendInventory(p)
	w.sysMsg(p, "得到使者的信物。", colorYellow)
	w.sysMsg(p, "得到勇者的信物。", colorYellow)
	p.client.Send(&proto.NpcWindow{Seq: -1, Buttons: BtnYes, Kind: "message",
		Text: "非常感谢你答应帮忙，那我就将信物交给你了，请将勇者的信物转交给勇者。"})
}

// assignedAngelToken verifies that the token belongs to the user's current
// assignment. Either participant may use either token, with different effects.
func (w *World) assignedAngelToken(e *entity, it *Item) (store.AngelMission, bool) {
	if it.AngelMissionID == 0 {
		return store.AngelMission{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	m, err := w.db.FindAngelMission(ctx, e.angelMissionActor())
	return m, err == nil && m.ID == it.AngelMissionID
}

// Both mission tokens and the friend ring use checkUnlawWarpFloor,
// including check_TimeTicketMap and the five _UNLAW_WARP_FLOOR entries
// from setup.cf.
func angelTokenWarpBlocked(floor int) bool {
	switch floor {
	case 32021, 8213, 850, 30695, 60034,
		ticketFloor, 887, 117, 1042, 2032, 3032, 4032, 5032, 6032, 7032, 8032, 9032, 7532,
		8015, 8027, 8028, 8029, 154, 155, 156, 157, 8513, 8519, 8520:
		return true
	}
	return false
}

type heroTokenWarp struct {
	user        *entity
	arrival     uint64
	floor, x, y int
}

// Every placeOnFloor changes tileArrival, even for a scripted move within
// the same floor. Never override a quest, a forced return or a new battle.
func (w *World) finishHeroWarp(dest *heroTokenWarp) {
	if dest == nil || angelTokenWarpBlocked(dest.floor) || angelTokenWarpBlocked(dest.user.floor) {
		return
	}
	e := dest.user
	if w.players[e.id] == e && e.tileArrival == dest.arrival && e.party == nil && !w.pendingWarExit(e) && !e.busy() {
		w.warpTo(e, dest.floor, dest.x, dest.y)
	}
}

func (w *World) useAngelMissionToken(e *entity, it *Item) bool {
	m, ok := w.assignedAngelToken(e, it)
	if !ok {
		w.sysMsg(e, "这并不是属于你的信物。", colorYellow)
		return false
	}
	asAngel := e.char.ID == m.AngelID
	angelToken := it.ID == angelTokenID
	if asAngel == angelToken {
		now := w.now().Unix()
		state := m.State
		if state == store.AngelMissionExpired {
			w.sysMsg(e, "很可惜，使者和勇者并没有在时限内完成使命。", colorYellow)
			return true
		}
		remaining := max(int64(0), m.Deadline-now)
		hours, minutes := remaining/3600, remaining%3600/60
		if state == store.AngelMissionHeroComplete {
			w.sysMsg(e, fmt.Sprintf("使命已经完成了，可以去领奖了，还剩 %d 小时 %d 分。", hours, minutes), colorYellow)
		} else if mission, ok := w.game.AngelMissions[m.Mission]; state == store.AngelMissionActive && ok {
			if asAngel {
				w.sysMsg(e, fmt.Sprintf("请把勇者的信物交给勇者。%s，还剩 %d 小时 %d 分。", mission.Detail, hours, minutes), colorYellow)
			} else {
				w.sysMsg(e, fmt.Sprintf("你的使命是 %s，还剩 %d 小时 %d 分。", mission.Detail, hours, minutes), colorYellow)
			}
		} else {
			w.sysMsg(e, "任务资料不完整。", colorYellow)
			return false
		}
		return true
	}
	// warLose marks the loser before the next warKickLosers moves them.
	if w.pendingWarExit(e) {
		w.sysMsg(e, "等待战败离场，无法传送。", colorYellow)
		return false
	}
	if asAngel && e.party != nil {
		w.sysMsg(e, "组队中无法传送。", colorYellow)
		return false
	}
	if angelTokenWarpBlocked(e.floor) {
		w.sysMsg(e, "你所在的地方无法传送。", colorYellow)
		return false
	}
	if asAngel && w.hasItemWhere(e, func(def *data.ItemDef) bool { return def.DropAtLogout }) {
		w.sysMsg(e, "携带登出后消失的道具时无法使用。", colorYellow)
		return false
	}
	targetActor := m.Angel()
	if asAngel {
		targetActor = m.Hero()
	}
	target := w.players[int(targetActor.ID)]
	if target == nil || target.floor <= 0 || target.angelMissionActor() != targetActor {
		w.sysMsg(e, "对方目前不在线上或不在本线路。", colorYellow)
		return false
	}
	if angelTokenWarpBlocked(target.floor) {
		w.sysMsg(e, "对象所在的地方无法传送过去。", colorYellow)
		return false
	}
	// Use_HeroToken chooses coordinates when the action runs. Unlike
	// CHAR_warpToSpecificPoint, placeOnFloor sends EnterFloor immediately.
	// Keep that map change out of the turn and apply it after BattleEnd.
	if e.fight != nil {
		e.fight.heroWarp = &heroTokenWarp{user: e, arrival: e.tileArrival, floor: target.floor, x: target.x, y: target.y}
		w.sysMsg(e, fmt.Sprintf("战斗结束后传送至 %s 身边。", target.name), colorYellow)
		return true
	}
	w.sysMsg(e, fmt.Sprintf("传送至 %s 身边。", target.name), colorYellow)
	w.warpTo(e, target.floor, target.x, target.y)
	return true
}

// tickAngelSummons implements AngelReadyProc with the reference's _ANGEL_TIME
// build option. The setup value is in seconds at startup, then divided by
// the online count to obtain the next interval in minutes.
func (w *World) tickAngelSummons() {
	if len(w.game.AngelMissions) == 0 {
		return
	}
	// Residents get their own opportunity so unattended play cannot consume a
	// pending invitation for the original human population.
	period := max(1, w.Rules.AngelPlayerTime)
	w.tickAngelPopulation(w.humanPlayers(), max(2, w.Rules.AngelPlayerMin), period, period, &w.angelNext, &w.angelReady)
	if w.aiActors != nil {
		online := 0
		for _, p := range w.players {
			if isAngelResident(p) {
				online++
			}
		}
		initial, interval := period, period
		if w.Rules.AngelPlayerTime == 0 {
			initial, interval = 60, 5000
		}
		w.tickAngelPopulation(online, max(0, w.Rules.AngelPlayerMin), initial, interval, &w.residentAngelNext, &w.residentAngelReady)
	}
}

func (w *World) tickAngelPopulation(online, minimum, initial, period int, next *time.Time, ready *bool) {
	if next.IsZero() {
		*next = w.started.Add(time.Duration(initial) * time.Second)
	}
	now := w.now()
	if now.Before(*next) || online <= minimum {
		return
	}
	*ready = true
	*next = now.Add(time.Duration(min(period/online, 100)) * time.Minute)
}

func (w *World) tickAngelMissionSweep() {
	if len(w.game.AngelMissions) == 0 {
		return
	}
	now := w.now()
	if now.Before(w.angelSweepAt) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := w.db.SweepAngelMissions(ctx, now.Unix()); err != nil {
		w.log.Warn("精灵召唤超时检查失败", "err", err)
		w.angelSweepAt = now.Add(time.Minute)
		return
	}
	w.angelSweepAt = now.Add(store.AngelMissionSweepSeconds * time.Second)
}

// selectAngel follows the random eligibility checks on spending the last
// attribute point. The mission is chosen only after selecting a hero.
func (w *World) selectAngel(angel *entity) {
	ready := &w.angelReady
	resident := isAngelResident(angel)
	if resident {
		ready = &w.residentAngelReady
	} else if angel.aiActor != nil {
		return
	}
	if !*ready || angel.char.Level < 30 || !angel.eventDone(4) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	available := func(p *entity) bool {
		m, err := w.db.FindAngelMission(ctx, p.angelMissionActor())
		return err == nil && m.ID == 0
	}
	if !available(angel) || w.rnd.IntN(3) == 0 {
		return
	}
	var heroes []*entity
	for _, p := range w.players {
		samePopulation := resident && isAngelResident(p) || !resident && p.aiActor == nil
		if p != angel && samePopulation && p.char.Level >= 80 && p.eventDone(4) {
			heroes = append(heroes, p)
		}
	}
	if len(heroes) == 0 {
		return
	}
	slices.SortFunc(heroes, func(a, b *entity) int { return cmp.Compare(a.id, b.id) })
	start := w.rnd.IntN(len(heroes))
	var hero *entity
	for i := range heroes {
		p := heroes[(start+i)%len(heroes)]
		if available(p) && w.rnd.IntN(3) != 0 {
			hero = p
			break
		}
	}
	if hero == nil {
		return
	}
	var missions []int
	for id, m := range w.game.AngelMissions {
		if hero.char.Level >= m.MinLevel &&
			!slices.ContainsFunc(m.Required, func(flag int) bool { return !hero.eventDone(flag) }) &&
			!slices.ContainsFunc(m.Forbidden, hero.eventDone) {
			missions = append(missions, id)
		}
	}
	if len(missions) == 0 {
		return
	}
	slices.Sort(missions)
	if _, err := w.offerAngelMission(angel, hero, missions[w.rnd.IntN(len(missions))]); err == nil {
		*ready = false
	}
}

func (w *World) angelHeroCompletions(p *entity) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return w.db.AngelHeroCompletions(ctx, p.angelMissionActor())
}

func (w *World) angelHeroCountCheck(p *entity, want, flg int, exchange bool) bool {
	count, err := w.angelHeroCompletions(p)
	if err != nil {
		return false
	}
	if exchange {
		return exCmp(want, count, flg)
	}
	return compare(want, count, flg)
}

func (w *World) exAngelExchange(p, n *entity, b string) (handled, ok bool) {
	missionID, completes := data.ArgField(b, "MISSIONOVER")
	deletes, _ := data.ArgField(b, "DelItem")
	rewards, hasReward := data.ArgField(b, "GetRandItem")
	// The original reward NPC uses a MESSAGE with an assigned token and
	// its corresponding random reward list, without an explicit MISSIONCLEAN.
	reward := hasReward && (deletes == "2884" || deletes == "2885") &&
		slices.Contains(n.npc.Args, "file:sa75/angel/angelitem")
	if !completes && !reward {
		return false, false
	}
	if !w.Flush(time.Second) {
		return true, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	actor := p.angelMissionActor()
	m, err := w.db.FindAngelMission(ctx, actor)
	if err != nil || m.ID == 0 {
		return true, false
	}

	next := *p
	next.client = nopClient{}
	next.inv = cloneInventory(p.inv)
	if completes {
		if m.Mission != data.Atoi(missionID) || m.HeroID != p.char.ID || m.State != store.AngelMissionActive {
			return true, false
		}
		w.exDelItem(&next, deletes, false)
		if flags, ok := data.ArgField(b, "EndSetFlg"); ok {
			event, _ := data.ArgField(b, "EventNo")
			if eventNo := data.Atoi(event); eventNo != -1 {
				next.clearEventNow(eventNo)
			}
			for _, flag := range strings.Split(flags, ",") {
				next.setEventDone(data.Atoi(flag))
			}
		}
		exCleanFlags(&next, b)
		limit := int64(w.game.AngelMissions[m.Mission].Limit / time.Second)
		err = w.db.CompleteAngelMission(ctx, m.ID, actor, w.now().Unix(), limit, next.inv.String(),
			store.AngelMissionEvents{Done: next.char.EndEvents, Now: next.char.NowEvents})
	} else {
		item, claimed := heroTokenID, m.HeroClaimed
		if m.AngelID == p.char.ID {
			item, claimed = angelTokenID, m.AngelClaimed
		}
		if claimed || item != data.Atoi(deletes) || m.State != store.AngelMissionHeroComplete {
			return true, false
		}
		taken := false
		for i, token := range next.inv[data.EquipSlots:] {
			if token != nil && token.ID == item && token.AngelMissionID == m.ID {
				next.inv[data.EquipSlots+i] = nil
				taken = true
				break
			}
		}
		if !taken || !w.exGiveRandom(&next, w.exDrawItem(rewards)) {
			return true, false
		}
		err = w.db.ClaimAngelMissionReward(ctx, m.ID, actor, next.inv.String())
	}
	if err != nil {
		w.log.Warn("精灵召唤结算未保存", "err", err)
		w.sysMsg(p, "精灵召唤暂时无法结算。", colorYellow)
		return true, false
	}
	p.inv, p.char.Items = next.inv, next.inv.String()
	if completes && isAngelResident(p) {
		p.aiActor.angelJourney = true
		if angel := w.players[int(m.AngelID)]; angel != nil && isAngelResident(angel) && angel.angelMissionActor() == m.Angel() {
			angel.aiActor.angelJourney = true
		}
	}
	w.sendInventory(p)
	return true, true
}
