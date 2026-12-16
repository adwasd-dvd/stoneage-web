package world

import "sa/server/internal/proto"

// The two source titles refer to one chain. Inspect the same bag slots as
// ExChangeMan. These are directions only; neither branch nor money is committed.
func (w *World) describeGaruna(e *entity, entry *proto.AssistScript) {
	switch entry.ID {
	case "s2-48dfa15251f0", "s2-48dfa15251f0-p263", "s2-48dfa15251f0-p751",
		"s2-010c8eb04de3", "s2-010c8eb04de3-p340", "s2-010c8eb04de3-p441":
		entry.Purpose += " " + w.garunaNext(e)
	}
}

func (w *World) garunaNext(e *entity) string {
	has := func(id int) bool { return w.exBagEntries(e, id) > 0 }
	const paru = "帕鲁（31103，18,10）"
	const bon = "邦恩达鲁（31003，13,5）"
	const snow = "雪鲁（31103，16,8）"
	const left = "左恩巴（31003，16,8）"
	const meru = "美鲁（31205，12,11）"
	const garo = "加洛（31205，12,12）"
	switch {
	case has(2503) && has(2504) && has(2414):
		return "带不可思议的贝壳找" + meru + "或" + garo + "，确认交出两种矿石合成卡鲁娜矿石。贝壳保留。"
	case e.eventNow(23):
		if !has(2414) {
			return "找" + snow + "补领贝壳。"
		}
		return "带贝壳找" + meru + "。"
	case e.eventNow(24):
		if !has(2414) {
			return "找" + left + "补领贝壳。"
		}
		return "带贝壳找" + garo + "。"
	case e.eventNow(25):
		if has(2502) {
			return "拿回信找" + paru + "领美鲁娜矿石。"
		}
		if has(2499) {
			return "把帕鲁的信交给" + bon + "换回信。"
		}
		return "找" + paru + "补领信。"
	case e.eventNow(26):
		if has(2501) {
			return "拿回信找" + bon + "领加都洛矿石。"
		}
		if has(2500) {
			return "把邦恩达鲁的信交给" + paru + "换回信。"
		}
		return "找" + bon + "补领信。"
	case has(2506):
		return "已持有卡鲁娜矿石。"
	case e.eventDone(25) || e.eventDone(26):
		if !has(2414) {
			return "缺不可思议的贝壳，可找" + snow + "花 1200 石币补买，确认后才付款。"
		}
		if !has(2503) {
			return "缺加都洛矿石，可找矿石贩卖者（31002，45,21）手动购买，3000 石币一块。"
		}
		return "缺美鲁娜矿石，可找矿石贩卖者（31102，45,42）手动购买，3000 石币一块。"
	case e.eventDone(23) || e.eventDone(24):
		return "选一位族长接信，送给另一位再带回回信。" + bon + "给加都洛矿石，" + paru + "给美鲁娜矿石。"
	default:
		return "31 级起任选一条线。找" + snow + "领贝壳后去找美鲁，或找" + left + "领贝壳后去找加洛。"
	}
}
