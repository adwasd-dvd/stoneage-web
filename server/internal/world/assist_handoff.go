package world

import (
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/proto"
)

// Catalog hints never start a plan or authorize an NPC exchange.
const flightStop = "s2-07e5407727dd"

func flightHint(e *entity) (string, string) {
	switch e.floor {
	case 5000:
		return flightStop, "从福村走到乘机点。到站先离队，再单人加入加美航空。"
	case 6000:
		if e.party != nil {
			return "", "先离队，再单人到奇努伊（40,79）加入加美航空。票价 1000 石币。"
		}
		if e.char.Gold < 1000 {
			return "", fmt.Sprintf("去米兰达的机票还差 %d 石币。", 1000-e.char.Gold)
		}
		return "", "到奇努伊（40,79）单人加入加美航空，票价 1000 石币，自己确认登机。"
	}
	return "", "请先回福村，再前往奇努伊乘坐加美航空去米兰达。"
}

// Match eden81_2's four PET branches, including renamed pets. The NPC
// takes a matching pet itself, so never imply that choosing a slot is safe.
func (w *World) airlineStep(e *entity) (string, string) {
	switch {
	case e.eventDone(81):
		return "", "金飞航空委托已完成。"
	case e.eventNow(81):
		switch {
		case e.floor == 5577 && w.hasItem(e, 19698):
			return "", "带信找霍特雷敦交付。"
		case w.hasItem(e, 19698):
			if e.floor == 5580 {
				return "s2-989cc32a8c74", "信已拿到，回航空公司入口找助手进门，再交给霍特雷敦。"
			}
			return "", "信已拿到，请回航空公司找霍特雷敦。"
		case e.floor == 5580:
			return "", "先在（58,19）找 PC 团老大拿信，再跑回程。"
		case e.floor == 5582:
			return "s2-84e84d2df025", "已过金刚阵，找到老大后手动挑战。"
		case e.floor == 5576:
			return formationID, "可选金刚阵连续挑战，战后按落点继续。过阵后另选带路去找老大。"
		case e.floor == 5577:
			return "s2-283d64a4835a", "已接委托，先走到金刚阵。"
		}
		return "", "委托进行中。按所在位置继续过阵、挑战老大或拿信。"
	}
	var slots []string
	for i, p := range e.pets.Pets {
		if p != nil && p.TempNo >= 271 && p.TempNo <= 274 && (exPetCond{temp: p.TempNo, flg: exGreater}).match(p, "", false) {
			slots = append(slots, strconv.Itoa(i+1))
		}
	}
	var warn string
	if len(slots) > 0 {
		warn = fmt.Sprintf("第 %s 格的飞龙符合交付条件，请先寄存要保留的宠物。", strings.Join(slots, "、"))
	}
	if e.floor == 5577 && w.hasItem(e, 19696) {
		return "", "先用推荐函换捕捉说明书。" + warn
	}
	if len(slots) == 0 {
		if e.pets.freeCount() == 0 {
			return "", "未找到可交付的飞龙。先寄存一只宠物，留出抓宠空位。"
		}
		if e.floor == 30701 {
			return "", "已到门的洞，开启原地遇敌，自行抓飞龙。"
		}
		return "s2-a56fc31e6126", "未找到可交付的飞龙。先从福村到门的洞，留一个宠物空位。"
	}
	if e.floor == 5577 && w.hasItem(e, 19697) {
		return "", warn + "确认后再找霍特雷敦交宠。"
	}
	if !w.hasItem(e, 19696) && !w.hasItem(e, 19697) && (e.char.Level < 81 || !e.eventDone(4)) {
		return "", warn + "克拉克要求达到 81 级并完成成人仪式，建议满足后再买机票。"
	}
	if e.floor != 5543 && e.floor != 5540 && e.floor != 5577 {
		id, hint := flightHint(e)
		return id, warn + hint
	}
	if w.hasItem(e, 19696) || w.hasItem(e, 19697) {
		if e.floor == 5543 {
			return "s2-c8386b321425", warn + "去航空公司，入口处找助手。"
		}
		return "", warn + "在（501,647）找霍特雷敦助手进门。"
	}
	if e.floor == 5543 {
		return "s2-7c9967613968", warn + "先找克拉克领取推荐函。"
	}
	return "", warn + "请回米兰达机场找克拉克领取推荐函。"
}

func (w *World) redRexStep(e *entity) (string, string) {
	switch {
	case e.eventDone(64) || w.hasItem(e, 18558):
		return "", "炎之圣石阶段已完成。"
	case !e.eventDone(63):
		return "quest:hero-island-rescue", "先完成寻找失踪的孙女，找龙王交付。"
	case w.hasItem(e, 18561) || w.hasItem(e, 18562):
		switch e.floor {
		case 5543:
			return "s2-3e6d2af1dcb6", "带钥匙到考古家处，手动换取炎之圣石。"
		case 5541:
			return "", "找（44,7）的考古家用钥匙换炎之圣石。"
		case 5000, 6000:
			return flightHint(e)
		}
		return "quest:hero-fire-stone", "已拿到钥匙。可查看炎之圣石的乘机方案，先核对花费。"
	case e.floor == 5511 && !w.hasItem(e, 18544):
		return "", "再与龙王交谈，留两个背包空位领守护。"
	case !e.eventNow(64):
		return "quest:hero-water-stone", "先找玛丽娜丝接四圣石委托，可从涛之圣石查看前置。"
	case !w.hasItem(e, 18553):
		if e.eventDone(65) {
			return "", "公文已交还。到波拉岛（438,407）找泰坦队员补领通行证，不用重做。"
		}
		if e.floor == 5511 && !e.eventNow(65) {
			return "s2-dff4ea3ecc0e", "去找泰坦队员接公文任务。"
		}
		return "quest:hero-water-stone", "需要泰坦队通行证。查看涛之圣石的公文步骤，已有两份公文可找泰坦队员换证。"
	case !w.hasItem(e, 18544):
		return "quest:hero-fire-stone", "还缺龙王的守护，查看炎之圣石的领取步骤。"
	case e.floor == 5532:
		return "s2-11a8c1c282ae", "进门后找泰坦队员，确认交出守护换钥匙。"
	case e.floor == 500:
		return "s2-eb5a6bc1d187", "已带守护和通行证，找守门员入场。"
	}
	return "quest:hero-fire-stone", "查看炎之圣石的换钥匙步骤，确认后再交出守护。"
}

func (w *World) assistHandoffs(e *entity) []proto.AssistHandoff {
	a, ah := w.airlineStep(e)
	r, rh := w.redRexStep(e)
	out := []proto.AssistHandoff{{Group: "airline", Script: a, Hint: ah}, {Group: "red-rex", Script: r, Hint: rh}}
	if id, hint := w.doctorJourney(e); hint != "" {
		out = append(out, proto.AssistHandoff{Group: "doctor", Script: id, Hint: hint})
	}
	if id, hint := w.mmStoneHandoff(e); hint != "" {
		out = append(out, proto.AssistHandoff{Group: "marefia-stones", Script: id, Hint: hint})
	}
	if id, hint := w.marefiaJourney(e); hint != "" {
		out = append(out, proto.AssistHandoff{Group: "marefia", Script: id, Hint: hint})
	}
	if id, hint := w.shinzoHandoff(e); hint != "" {
		out = append(out, proto.AssistHandoff{Group: "shinzo", Script: id, Hint: hint})
	}
	if id, k := w.skyGuide(e); k != nil {
		out = append(out, proto.AssistHandoff{Group: "sky", Script: id, Hint: k.Next})
	}
	if w.importedAssistRoutes[sealEntrance].script != nil {
		id, k := w.sealGuide(e)
		if k != nil {
			out = append(out, proto.AssistHandoff{Group: "seal", Script: id, Hint: k.Next})
		}
	}
	if len(w.katanWalks) > 0 || e.aiActor == nil && !e.eventDone(35) {
		out = append(out, proto.AssistHandoff{Group: "katan-fish", Hint: w.katanFishHint(e)})
	}
	if e.char.Trans == transMax-1 && !e.eventDone(63) {
		out = append(out, proto.AssistHandoff{Group: "sixth-rescue", Script: "quest:hero-island-rescue", Hint: "六转前置 · 查看寻找失踪的孙女"})
	}
	if _, ok := w.importedAssistRoutes["gems-scholar"]; ok {
		id, hint := w.gemStep(e)
		out = append(out, proto.AssistHandoff{Group: "four-gems", Script: id, Hint: hint})
	}
	return out
}
