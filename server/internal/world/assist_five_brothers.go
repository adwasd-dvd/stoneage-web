package world

import (
	"math"
	"slices"
	"strings"

	"sa/server/internal/activities"
	"sa/server/internal/proto"
)

const (
	fiveBrothersRewardAction = "five-brothers-reward"
	fiveBrothersRewardSeq    = 521
	fiveBrothersConfirmSeq   = 522
)

type fiveBrothersReward struct {
	npc, pet          string
	at                activities.Point
	item, petTemplate int
	file              string
}

// The five native exchanges share event 31 and consume the same crystal.
var fiveBrothersRewards = [...]fiveBrothersReward{
	{npc: "利诺恩", pet: "利则诺顿", at: activities.Point{23, 4}, item: 2518, petTemplate: 91, file: "giiru/event/ev28_ed1"},
	{npc: "吉诺", pet: "邦奇诺", at: activities.Point{29, 4}, item: 2519, petTemplate: 94, file: "giiru/event/ev28_ed2"},
	{npc: "奇洛斯", pet: "扬奇洛斯", at: activities.Point{20, 4}, item: 2520, petTemplate: 92, file: "giiru/event/ev28_ed3"},
	{npc: "浦洛斯", pet: "邦浦洛斯", at: activities.Point{26, 4}, item: 2526, petTemplate: 93, file: "giiru/event/ev28_ed4"},
	{npc: "浦鲁德", pet: "布鲁顿", at: activities.Point{32, 4}, item: 2525, petTemplate: 95, file: "giiru/event/ev28_ed5"},
}

func isFiveBrothersRewardLeg(ref learnedAssistActivity) bool {
	return ref.Plan == "five-brothers" && ref.Phase == "submit" && slices.ContainsFunc(fiveBrothersRewards[:], func(reward fiveBrothersReward) bool {
		return ref.NPC == reward.file && ref.At == reward.at
	})
}

func (r fiveBrothersReward) apply(step activities.Step) activities.Step {
	step.Task = "找" + r.npc + "用智慧晶石领取" + r.pet
	step.Target.At, step.Target.Action, step.Target.NPC = r.at, "exchange", r.file
	return step
}

func (w *World) residentFiveBrothersReward(e *entity) fiveBrothersReward {
	bestScore := math.Inf(-1)
	best := fiveBrothersRewards[0]
	main := w.petAt(e, e.pets.Battle)
	owned := make(map[int]bool, len(e.pets.Pets)+len(e.pets.Pool))
	for _, pets := range [][]*Pet{e.pets.Pets[:], e.pets.Pool} {
		for _, pet := range pets {
			if pet != nil {
				owned[pet.TempNo] = true
			}
		}
	}
	for _, reward := range fiveBrothersRewards {
		score := residentGrowthFit(e, residentPetReferences[reward.pet].Growth)
		// Favor a pet with elements the current main pet does not cover.
		if main != nil && w.game.Battle != nil {
			if template := w.game.Battle.Temps[reward.petTemplate]; template != nil {
				for i, affinity := range template.Attr {
					score -= .03 * float64(min(affinity, main.Attr[i]))
				}
			}
		}
		if owned[reward.petTemplate] {
			score -= 5
		}
		if score > bestScore {
			best, bestScore = reward, score
		}
	}
	return best
}

func (w *World) openFiveBrothersRewards(e *entity) {
	w.pausePlayerAssistTask(e, "请选择并确认要用智慧晶石兑换的奖励。")
	var text strings.Builder
	text.WriteString("1\n选择要用智慧晶石兑换的奖励\n")
	for _, reward := range fiveBrothersRewards {
		text.WriteString(reward.pet + " · " + reward.npc)
		if item := w.game.Items[reward.item]; item != nil {
			text.WriteString(" / " + item.Name)
		}
		text.WriteByte('\n')
	}
	e.window = &npcWindow{seq: fiveBrothersRewardSeq, kind: "select", buttons: BtnCancel}
	e.client.Send(&proto.NpcWindow{Seq: fiveBrothersRewardSeq, Kind: "select", Buttons: BtnCancel, Text: text.String()})
}

func (w *World) answerFiveBrothersReward(e *entity, win *npcWindow, button int, arg string) {
	task := e.assistTask
	if task == nil || task.plan.ID != "five-brothers" || task.state != "paused" {
		return
	}
	step, ok := w.playerActivityStep(e, task.plan)
	if !ok || step.Blocked != "" || step.Target.Action != fiveBrothersRewardAction {
		return
	}
	if win.seq == fiveBrothersConfirmSeq {
		if button == BtnYes {
			task.fiveBrothersReward = win.slot
			w.resumePlayerAssistTask(e, task, "已选择领取"+fiveBrothersRewards[win.slot-1].pet)
		} else if button == BtnNo {
			w.openFiveBrothersRewards(e)
		}
		return
	}
	choice := atoiSafe(arg)
	if button != 0 || choice < 1 || choice > len(fiveBrothersRewards) {
		return
	}
	reward := fiveBrothersRewards[choice-1]
	text := "确定交出智慧晶石，领取" + reward.pet
	if item := w.game.Items[reward.item]; item != nil {
		text += "和" + item.Name
	}
	text += "吗？"
	if reward.petTemplate == 95 {
		text += "\n玄黄洞窟主线无需交宠。另找风的使者兑换奖赏时，会收走这种布鲁顿一只和风的手镯。"
	}
	e.window = &npcWindow{seq: fiveBrothersConfirmSeq, kind: "message", buttons: BtnYesNo, slot: choice}
	e.client.Send(&proto.NpcWindow{Seq: fiveBrothersConfirmSeq, Kind: "message", Buttons: BtnYesNo, Text: text})
}
