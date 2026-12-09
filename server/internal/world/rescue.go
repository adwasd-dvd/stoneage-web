package world

import (
	"slices"
	"sort"
	"strings"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 求救与参战（callfromcli.c lssproto_HL_recv / JB_recv，battle.c BATTLE_RescueTry / BATTLE_RescueEntry）：
//
//	求救     战斗中按"求救"切换我方的 BSIDE_FLG_HELP_OK，我方每个玩家看到"<名字> 在求救！" / "<名字> 决定拒绝帮助。"，地图上的战斗记号多一个求救图
//	参战     没组队的玩家面向开着求救的战斗里的人按"参战"，站进我方第一个空位（0..4），从下一回合开始下指令；
//	         面前有好几场可以加入时先开选单"加入谁的战斗呢？"，原版接着再开观战选单"观看谁的战斗呢？"（两个都发，#102）
//
// 加不进去（没开求救、决斗、只能观战的楼层、自己在队伍里）就改成观战（watch.go watchTry）。

const battleSelectSeq = 21     // CHAR_WINDOWTYPE_SELECTBATTLE
const battleSelectionLimit = 7 // GMSV CONNECT_WINDOWBUFSIZE

func (w *World) watchOnlyFloor(floor int) bool {
	switch floor {
	case 1007, 2007, 3007, 4007, 130, 20000:
		return true
	}
	return w.Rules.WatchOnly || floor > 0 && slices.Contains(w.Rules.WatchOnlyFloors, floor)
}

func rescueTarget(e *entity) bool {
	return e != nil && e.fight != nil && !e.fight.room.pvp && e.fight.room.help
}

// noHelpFloor 是不能求救的楼层（_LOCKHELP_OK、_NO_HELP_MAP）。
func (w *World) noHelpFloor(floor int) bool {
	return floor >= 8200 && floor <= 8213 || floor >= 30017 && floor <= 30021 || floor == 20000 || floor >= 33001 && floor <= 33101 || slices.Contains(w.Rules.NoHelpFloors, floor)
}

// BattleHelp 是 lssproto_HL_recv。
func (w *World) BattleHelp(charID int, on bool) {
	w.Do(func() {
		e := w.players[charID]
		w.setBattleHelp(e, on)
	})
}

func (w *World) setBattleHelp(e *entity, on bool) bool {
	if e == nil || e.fight == nil || e.fight.room.pvp || w.noHelpFloor(e.floor) {
		return false
	}
	room := e.fight.room
	room.help = on
	if on {
		e.aiHelpCallUntil = w.now().Add(20 * time.Second)
	} else {
		e.aiHelpCallUntil = time.Time{}
	}
	msg := e.name + " 在求救！"
	if !on {
		msg = e.name + " 决定拒绝帮助。"
	}
	for _, m := range room.members {
		m.client.Send(&proto.HelpFlag{On: on})
		w.sysMsg(m, msg, colorYellow)
		w.broadcastMark(m)
	}
	return true
}

// JoinBattle 是 lssproto_JB_recv → BATTLE_RescueTry。
func (w *World) JoinBattle(charID int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || e.trade != nil {
			return
		}
		if e.fight != nil || e.watch != nil {
			w.sysMsg(e, " 重复加入战斗! ", colorRed)
			return
		}
		if e.party != nil || w.watchOnlyFloor(e.floor) {
			w.watchTry(e)
			return
		}
		fx, fy := e.x+MOVE[e.dir][0], e.y+MOVE[e.dir][1]
		var cands []*entity
		for _, o := range w.floors[e.floor] {
			if o.kind == "player" && o != e && o.x == fx && o.y == fy && rescueTarget(o) {
				cands = append(cands, o)
			}
		}
		switch len(cands) {
		case 0:
			w.watchTry(e) // 加不进去：改成观战
		case 1:
			if !w.rescueEntry(e, cands[0]) {
				w.watchTry(e)
			}
		default:
			// battle/battle.c:1836-1861：好几场可以加入时发"加入谁的战斗呢？"（CHAR_WINDOWTYPE_SELECTBATTLE），
			// 但 BATTLE_RescueTry 仍回 FALSE（1864），lssproto_JB_recv（callfromcli.c:2290-2291）于是紧接着
			// BATTLE_WatchTry，再发"观看谁的战斗呢？"（battle.c:2185-2215，CHAR_WINDOWTYPE_SELECTBATTLEWATCH）。
			// owner 12-09 决定照原版依次发两个选单（#102）。可加入的人都在战斗中，观战名单至少同样多，第二个一定是选单。
			sort.Slice(cands, func(i, j int) bool { return cands[i].tileArrival < cands[j].tileArrival })
			cands = cands[:min(len(cands), battleSelectionLimit)]
			var sb strings.Builder
			sb.WriteString("1\n加入谁的战斗呢？\n")
			ids := make([]int, len(cands))
			for i, c := range cands {
				sb.WriteString(c.name + "\n")
				ids[i] = c.id
			}
			rescue := &npcWindow{npc: 0, seq: battleSelectSeq, kind: "select", buttons: BtnCancel, ids: ids}
			e.window = rescue
			e.client.Send(&proto.NpcWindow{ID: 0, Kind: "select", Buttons: BtnCancel, Seq: battleSelectSeq, Text: sb.String()})
			w.watchTry(e)
			// 原版两个选单的回应都照收（char/char.c:6583-6584、6614-6615 按窗口种类分派，没有"目前窗口"），
			// 这里让观战选单的窗口也认参战选单的回应。原版两者共用 CONNECT_setBattlecharaindex 的名单，
			// BATTLE_WatchTry 先清空（battle.c:2132-2134）再写观战名单，参战选单的回应其实按观战名单的序号取人
			// （char/char.c:6273-6303 再查求救、P_vs_E、距离）；名单不同时会选到别人或失败，这里不复刻，参战回应
			// 仍按参战选单上显示的名单。
			if e.window != nil && e.window.seq == watchSelectSeq {
				e.window.rescueIDs = ids
			} else if e.fight == nil && e.watch == nil {
				e.window = rescue
			}
		}
	})
}

// joinBattleReply 是 CHAR_JoinBattle_WindowResult：再检查一次（没组队、对方开着求救、在身边）。
func (w *World) joinBattleReply(e *entity, win *npcWindow, button int, arg string) {
	n := data.Atoi(arg) - 1
	if button != 0 || n < 0 || n >= len(win.ids) || e.party != nil || e.fight != nil || e.watch != nil || w.watchOnlyFloor(e.floor) {
		return
	}
	if o := w.players[win.ids[n]]; rescueTarget(o) && chebyshev(e, o) <= 1 {
		w.rescueEntry(e, o)
	}
}

// rescueEntry 是 BATTLE_RescueEntry：站进对方那一边的第一个空位。
func (w *World) rescueEntry(e, target *entity) bool {
	room := target.fight.room
	slot := -1
	for i := 0; i < partyMax; i++ {
		if room.b.F[i] == nil {
			slot = i
			break
		}
	}
	if slot < 0 || len(room.members) == 0 {
		w.sysMsg(e, "无法参战。", colorYellow)
		return false
	}
	w.joinRoom(room, e, slot)
	e.fight.rescuePending = true
	w.broadcastMark(e)
	return true
}

// rescueDepartures matches BATTLE_OnlyRescue: when only newly arrived rescuers
// are alive, the downed participants leave before the next round.
func (r *battleRoom) rescueDepartures(waiting []int) []*entity {
	if len(waiting) == 0 {
		return nil
	}
	var liveRescue bool
	var downed []*entity
	for _, m := range r.members {
		ft := m.fight
		f := r.b.F[ft.slot]
		if ft.rescuePending {
			liveRescue = liveRescue || f.Alive()
		} else if f.Alive() {
			return nil
		} else if !f.Escaped && !f.Flown {
			downed = append(downed, m)
		}
	}
	if liveRescue {
		return downed
	}
	return nil
}

func (w *World) activateBattleRescues(room *battleRoom) {
	var arrived, current []*entity
	for _, m := range room.members {
		if m.fight.rescuePending {
			m.fight.rescuePending = false
			arrived = append(arrived, m)
		} else {
			current = append(current, m)
		}
	}
	if len(arrived) == 0 {
		return
	}
	join := &proto.BattleJoin{}
	for _, m := range arrived {
		w.sendBattleStart(m, room.field, 0, room.baseMode())
		m.client.Send(&proto.HelpFlag{On: room.help})
		for _, slot := range []int{m.fight.slot, m.fight.slot + 5} {
			if f := room.b.F[slot]; f != nil {
				join.Fighters = append(join.Fighters, w.fighterInfo(room, f))
			}
		}
	}
	for _, m := range current {
		m.client.Send(join)
	}
	w.sendWatchers(room, join)
}
