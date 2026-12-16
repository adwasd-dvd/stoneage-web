package world

import (
	"slices"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const (
	antelopeHahn    = "antelope-hahn"
	antelopeTruth   = "antelope-truth"
	antelopeTree    = "antelope-tree"
	antelopeElder   = "antelope-ford-kui"
	antelopeFirst   = "antelope-first-stone"
	antelopeEye     = "antelope-mirror-eye"
	antelopeReturn  = "antelope-return-stone"
	antelopeDana    = "s2-73628024b7ee"
	antelopeGate    = antelopeDana + "-p1236"
	antelopeStone   = antelopeDana + "-p1590"
	antelopeManager = "antelope-dana-manager"
	antelopeDoor    = "antelope-manager-gate"
)

// 脚本2「黄金羚羊」(达那) lines 36–342 and 358–475. Stop at
// each NPC. No feather, inventory change or automatic acceptance.
func (w *World) withAntelopeWalks(programs []*activities.Script) []*activities.Script {
	if w.game == nil || !slices.ContainsFunc(programs, func(p *activities.Script) bool {
		return p.ID == antelopeGate && p.Floor == 31903 && p.Unavailable == "" && p.Contract != nil && p.Contract.Produces.At != nil && *p.Contract.Produces.At == (activities.ContractPlace{Floor: 31903, Anchor: activities.Point{39, 5}})
	}) {
		return programs
	}
	add := w.classicWalkBuilder(&programs, "黄金羚羊 · ", "脚本2 黄金羚羊，达那至吉鲁采石场原生出口")
	antelopeWalkPoints(add)
	return programs
}
func antelopeWalkPoints(add func(string, string, int, []classicWalkPoint)) {
	add(antelopeManager, "① 达那到采石所管理人", 5106, []classicWalkPoint{
		{19, 37, 0}, {17, 49, 5100},
		{26, 33, 0}, {46, 37, 0}, {50, 38, 300},
		{514, 150, 0}, {522, 132, 0}, {515, 114, 0}, {497, 119, 0}, {476, 123, 0}, {455, 133, 0}, {444, 155, 0}, {437, 178, 0}, {416, 179, 0}, {398, 185, 0}, {398, 183, 30201},
		{40, 25, 0}, {28, 35, 0}, {19, 25, 0}, {13, 15, 0}, {13, 7, 0}, {11, 2, 30202},
		{40, 19, 0}, {21, 29, 0}, {13, 20, 0}, {11, 2, 30203},
		{55, 42, 0}, {43, 46, 0}, {41, 56, 0}, {49, 65, 0}, {50, 65, 30204},
		{6, 41, 0}, {14, 36, 0}, {23, 41, 0}, {33, 34, 0}, {42, 33, 0}, {41, 21, 0}, {29, 7, 0}, {19, 5, 0}, {13, 6, 30205},
		{39, 11, 0}, {30, 30, 0}, {15, 26, 0}, {9, 10, 0}, {10, 4, 300},
		{271, 134, 0}, {262, 130, 0}, {252, 123, 0}, {240, 118, 0}, {239, 103, 0}, {239, 98, 31901},
		{8, 43, 0}, {11, 22, 0}, {18, 19, 0}, {30, 20, 0}, {63, 21, 0}, {66, 10, 0}, {71, 6, 31902},
		{5, 4, 0}, {8, 7, 0},
	})
	add(antelopeDoor, "② 管理人到三层看门者", 31902, []classicWalkPoint{
		{6, 5, 0}, {0, 5, 31901},
		{69, 7, 0}, {65, 13, 0}, {64, 35, 0}, {58, 45, 0}, {62, 58, 0}, {63, 63, 0}, {58, 69, 0}, {46, 69, 0}, {41, 67, 0}, {39, 61, 0}, {29, 59, 31903},
		{15, 70, 0}, {8, 72, 0}, {6, 61, 0}, {8, 52, 0}, {17, 45, 0}, {30, 41, 0}, {35, 28, 0}, {40, 28, 0}, {43, 19, 0}, {41, 12, 0}, {39, 5, 0},
	})
	// Lines 485–776 and 1294–1600 share the same route through (22,25).
	// Only the second visit stops there. The player starts encounters.
	lower := []classicWalkPoint{
		{12, 4, 0}, {21, 6, 0}, {21, 13, 0}, {24, 19, 0}, {32, 27, 0}, {34, 32, 0}, {41, 40, 0}, {47, 43, 0}, {49, 50, 0}, {46, 55, 0}, {34, 56, 0}, {27, 58, 0}, {14, 60, 0}, {7, 57, 0}, {5, 47, 31905},
		{12, 55, 0}, {8, 52, 0}, {8, 34, 0}, {15, 27, 0}, {27, 26, 0}, {29, 20, 0}, {25, 17, 0}, {26, 10, 0}, {35, 6, 0}, {47, 9, 0}, {54, 17, 0}, {55, 30, 0}, {56, 30, 31906},
		{8, 11, 0}, {14, 13, 0}, {23, 15, 0}, {27, 23, 0}, {31, 35, 0}, {38, 39, 0}, {41, 46, 0}, {43, 51, 31907},
		{10, 41, 0}, {8, 34, 0}, {6, 24, 0}, {15, 22, 0}, {21, 24, 0}, {22, 25, 0},
	}
	upper := []classicWalkPoint{
		{22, 25, 0}, {25, 33, 0}, {30, 36, 0}, {41, 37, 0}, {47, 39, 0}, {50, 44, 0}, {54, 44, 31908},
		{6, 42, 0}, {9, 32, 0}, {14, 28, 0}, {29, 27, 0}, {38, 18, 0}, {50, 18, 0}, {53, 10, 0}, {52, 4, 31909},
		{13, 22, 0}, {8, 20, 0}, {10, 10, 0},
	}
	add(antelopeFirst, "③ 首访，四层直达九层精灵之石", 31904, slices.Concat(lower, upper[1:]))
	add(antelopeEye, "④ 带镜，四层到七层打真实之眼", 31904, lower)
	add(antelopeReturn, "⑤ 借镜后带真实之眼，七层回九层", 31907, upper)
	// Lines 1613–1655. Stop before each manual choice, especially
	// the one that takes the eye. Other messengers send players downstairs.
	add(antelopeHahn, "⑥ 九层精灵之石到哈恩的使者", 31909, []classicWalkPoint{
		{10, 10, 0}, {12, 10, 0}, {13, 9, 0}, {13, 7, 0}, {11, 4, 0},
	})
	add(antelopeTruth, "⑦ 真知之间找精灵的使者（8,9）", 31910, []classicWalkPoint{
		{10, 14, 0}, {8, 10, 0},
	})
	add(antelopeTree, "⑧ 找精灵之木领守护精灵的衣服", 31911, []classicWalkPoint{
		{6, 15, 0}, {6, 11, 0}, {8, 6, 0},
	})
	// Both visits start at Ford. Skip the optional detour to the feather shop.
	add(antelopeElder, "福村到库伊老爷爷（借镜或还镜）", 5000, fordToKui())
}

func (w *World) describeAntelope(e *entity, entry *proto.AssistScript) {
	switch entry.ID {
	case antelopeElder:
		entry.Purpose = "仅带路，从福尔德村步行到库伊老爷爷（15,10）。停下后请手动对话。" + w.antelopeLoanHint(e)
		return
	case antelopeDana:
		entry.Title = "黄金羚羊 · 可选补给，达那巫女"
		entry.Purpose = "仅带路。需补达那羽毛时自行购买。步行去管理人不需要羽毛。"
		return
	case antelopeFirst, antelopeEye, antelopeReturn, antelopeHahn, antelopeTruth, antelopeTree:
		entry.Purpose += " " + w.antelopeMirrorHint(e)
		return
	case antelopeStone:
		entry.Title = "黄金羚羊 · 九层短程，走到精灵之石附近"
		entry.Purpose = "仅带路，从采石场九层（13,22）到（10,10）。精灵之石在（10,8）。" + w.antelopeMirrorHint(e)
		return
	case antelopeGate:
		entry.Title = "黄金羚羊 · 三层短程，走到看门者"
	case antelopeManager, antelopeDoor:
	default:
		return
	}
	hint := "到二层找采石所管理人（9,7）接调查，留一个道具空位领采石场的钥匙。"
	switch {
	case w.exBagEntries(e, 2549) > 0:
		hint = "已有采石场的钥匙。到三层找看门者（39,4），单人确认进入四层。"
	case !e.eventDone(4):
		hint = "首次接调查需先完成成人礼。可先走到二层管理人（9,7）旁。"
	case e.eventDone(30):
		hint = "已完成采石场调查。若要重返四层，先找二层管理人（9,7）询问钥匙。"
	case e.eventNow(30):
		hint = "已接调查，缺采石场的钥匙。请向二层管理人（9,7）询问补领。"
	}
	entry.Purpose += " " + hint + " 原稿建议全程准备福村羽毛和四个道具空位。"
}

func (w *World) antelopeMirrorHint(e *entity) string {
	switch {
	case e.eventDone(29) || e.eventDone(54):
		return w.antelopeLoanHint(e)
	case e.eventNow(29):
		switch {
		case e.floor == 31911:
			if w.freeBagSlots(e) == 0 {
				return "背包已满。先腾出一个道具空位，再与精灵之木（10,6）对话领衣服。"
			}
			return "选⑧找精灵之木（10,6）领守护精灵的衣服，再回福村找库伊还镜。"
		case !w.hasItem(e, 2548):
			return "缺真实之眼。持心性之镜到七层（22,25）找精灵的使者。"
		case e.floor == 31910:
			return "选⑦找（8,9）的使者。确认后消耗一个真实之眼，其他使者会送你下楼。"
		default:
			return "选⑥找九层哈恩的使者（11,3），带真实之眼单人进入真知之间。"
		}
	case !e.eventNow(54) && !e.eventNow(30):
		return "首次上山先完成成人礼，找二层采石所管理人接调查。"
	case !e.eventNow(54) && e.floor == 31909:
		return "请与九层精灵之石（10,8）对话，接寻找真实之眼的委托。"
	case !e.eventNow(54):
		return "首次接采石场调查后选③，到九层与精灵之石（10,8）对话。"
	case !e.eventDone(30) && w.hasItem(e, 2548):
		return "已有真实之眼，但尚未完成借镜。请先找库伊老爷爷（地图30600，15,10）借心性之镜，再回九层。"
	case !e.eventDone(30) && (w.hasItem(e, 2532) || w.hasItem(e, 2547)):
		return "已有心性之镜，但借镜进度未完成。请先找库伊老爷爷（地图30600，15,10）确认。"
	case w.hasItem(e, 2548) && e.floor == 31909:
		return "已有真实之眼，请与九层精灵之石（10,8）对话。"
	case w.hasItem(e, 2548):
		return "已有真实之眼。从七层选⑤回九层，手动与精灵之石对话。"
	case w.hasItem(e, 2532) || w.hasItem(e, 2547):
		if e.floor == 31907 {
			return "已有心性之镜。到七层（22,25）开启原地遇敌，打精灵的使者，拿到真实之眼后再选⑤。"
		}
		return "已有心性之镜。从四层选④到七层（22,25），到站后自行开启原地遇敌，打精灵的使者，拿到真实之眼后再选⑤。"
	default:
		return "缺心性之镜。先找库伊老爷爷（地图30600，15,10）借镜。自己遇敌时需要持镜才能遇到精灵的使者。"
	}
}

func (w *World) antelopeLoanHint(e *entity) string {
	switch {
	case e.eventDone(54):
		return "还镜任务已结束。"
	case w.hasItem(e, 2547):
		if !e.eventDone(29) {
			return "请保留首次借到的心性之镜。完成真知之间的委托后再来还镜。"
		}
		if e.pets.freeCount() == 0 {
			return "宠物栏已满，先寄存一只宠物，再交原镜领取摩娜西普。"
		}
		return "交还原镜可领取摩娜西普，请留一个宠物空位。"
	case w.hasItem(e, 2532):
		return "你持有补借的心性之镜。还镜会结束任务，不会获得摩娜西普。"
	case !e.eventNow(54):
		return "先到采石场九层找精灵之石接委托。"
	case e.eventDone(30):
		return "补借的镜子可用于遇敌，归还后不会获得摩娜西普。"
	default:
		return "首次借到的心性之镜请保留到最后，补借的镜子不能换宠。"
	}
}

// Describe the actual exchange branch, even when both mirrors are present.
func antelopeExchangeNotice(p, n *entity, block string) string {
	if n.floor != 30600 || !slices.Contains(n.npc.Args, "file:king/event69_1") {
		return ""
	}
	give, _ := data.ArgField(block, "GetItem")
	take, _ := data.ArgField(block, "DelItem")
	pet, _ := data.ArgField(block, "GetPet")
	switch {
	case take == "2547" && pet == "355":
		if p.pets.freeCount() == 0 {
			return "宠物栏已满，请先寄存再还镜。"
		}
		return "交还原镜将领取摩娜西普。"
	case take == "2532" && pet == "":
		return "还补借镜会结束任务，不会获得摩娜西普。"
	case give == "2547":
		return "请保留原镜，补借镜不能换宠。"
	case give == "2532":
		return "补借镜可遇敌，归还不能换宠。"
	}
	return ""
}

func fordToKui() []classicWalkPoint {
	return []classicWalkPoint{
		{45, 41, 0}, {48, 37, 0}, {50, 33, 0}, {52, 26, 0}, {56, 23, 0}, {57, 23, 300},
		{268, 414, 0}, {274, 397, 0}, {277, 380, 0}, {285, 366, 0}, {289, 346, 0}, {279, 334, 0}, {278, 313, 0}, {276, 296, 0}, {266, 294, 30600},
		{15, 20, 0}, {16, 15, 0}, {15, 11, 0},
	}
}
