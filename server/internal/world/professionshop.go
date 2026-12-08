package world

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

const (
	seqProfessionShop       = 530
	seqProfessionConfirm    = 531
	professionSkillsPerPage = 7
	maxProfessionSkills     = 26
)

type learnedProfessionSkill struct {
	ID          int
	Proficiency int // GMSV SKILL_LEVEL is stored in hundredths.
}

func professionShopPrice(n *entity, skill data.ProfessionSkill) int {
	rate := 1.0
	if value, ok := data.ArgField(n.npc.Arg, "skill_rate"); ok {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err == nil && !math.IsNaN(parsed) && !math.IsInf(parsed, 0) && parsed >= 0 {
			rate = parsed
		}
	}
	price := float64(skill.Price) * rate
	if price > float64(math.MaxInt32) {
		return math.MaxInt32
	}
	return int(price)
}

func canTalkToProfessionShop(p, n *entity) bool {
	return !p.busy() && p.floor == n.floor && (chebyshev(p, n) <= 1 || faceToFace(p, n, 2))
}

func (w *World) professionShopOpen(p, n *entity, page int) {
	if !canTalkToProfessionShop(p, n) {
		return
	}
	var choices []int
	for _, id := range data.ProfessionShopSkillIDs(*n.npc) {
		if _, ok := w.game.ProfessionSkills[id]; ok {
			choices = append(choices, id)
		}
	}
	start := page * professionSkillsPerPage
	if start < 0 || start >= len(choices) {
		return
	}
	end := min(start+professionSkillsPerPage, len(choices))
	main, _ := data.ArgField(n.npc.Arg, "main_msg")
	lines := []string{"2", n.name, strings.Join(strings.Fields(npcText(main)), " ")}
	for _, id := range choices[start:end] {
		skill := w.game.ProfessionSkills[id]
		lines = append(lines, fmt.Sprintf("%s　%d 石币", skill.Name, professionShopPrice(n, skill)))
	}
	buttons := BtnCancel
	if start > 0 {
		buttons |= BtnPrev
	}
	if end < len(choices) {
		buttons |= BtnNext
	}
	w.sendWindow(p, n, "select", buttons, seqProfessionShop, strings.Join(lines, "\n"))
	p.window.ids, p.window.event = choices[start:end], page
}

func (w *World) professionShopReply(p, n *entity, win *npcWindow, button int, reply string) {
	if !canTalkToProfessionShop(p, n) {
		return
	}
	page := win.event
	if win.seq == seqProfessionShop {
		switch button {
		case BtnPrev, BtnNext:
			if win.buttons&button != 0 {
				step := 1
				if button == BtnPrev {
					step = -1
				}
				w.professionShopOpen(p, n, page+step)
			}
		case 0:
			row, err := strconv.Atoi(reply)
			if err != nil || row < 1 || row > len(win.ids) {
				return
			}
			skill := w.game.ProfessionSkills[win.ids[row-1]]
			text := fmt.Sprintf("%s\n%s\n学习需要 %d 石币和 1 点职业技能点。", skill.Name, skill.Description, professionShopPrice(n, skill))
			w.sendWindow(p, n, "message", BtnYesNo, seqProfessionConfirm, text)
			p.window.slot, p.window.event = skill.ID, page
		}
		return
	}
	if win.seq == seqProfessionConfirm {
		if button == BtnYes {
			w.learnProfessionSkill(p, n, win.slot)
		}
		w.professionShopOpen(p, n, page)
	}
}

func (w *World) learnProfessionSkill(p, n *entity, id int) {
	skill, ok := w.game.ProfessionSkills[id]
	if !ok {
		return
	}
	c := &p.char
	price := professionShopPrice(n, skill)
	var learned []learnedProfessionSkill
	if c.ProfessionSkills != "" {
		if err := json.Unmarshal([]byte(c.ProfessionSkills), &learned); err != nil {
			w.sysMsg(p, "无法读取已学技能。", colorYellow)
			return
		}
	}
	if reason := w.professionLearningRefusal(p, n, skill, learned, price); reason != "" {
		w.sysMsg(p, reason, colorYellow)
		return
	}
	proficiency := 1000
	if id == 63 || id == 64 || id == 65 {
		proficiency = 5000
	}
	record, _ := json.Marshal(append(learned, learnedProfessionSkill{ID: id, Proficiency: proficiency}))
	c.ProfessionSkills = string(record)
	c.ProfessionPoints--
	p.noteResidentGold("学习职业技能 " + skill.Name)
	c.Gold -= price
	w.sysMsg(p, fmt.Sprintf("您学习了 %s，剩余学习点数 %d。", skill.Name, c.ProfessionPoints), colorYellow)
	w.sendInventory(p)
	w.sendStatus(p)
	w.saveProgress(p)
}

func (w *World) professionLearningRefusal(p, n *entity, skill data.ProfessionSkill, learned []learnedProfessionSkill, price int) string {
	c := &p.char
	switch {
	case c.Profession == professionNone:
		return "您尚未就职！"
	case c.Profession != skill.Class && skill.Class != 4:
		return "此技能你不能学喔！"
	case c.ProfessionPoints <= 0:
		return "你目前没有学习点数！"
	}
	known := make(map[int]int, len(learned))
	for _, s := range learned {
		if s.ID == skill.ID {
			return "你已经学习过此技能。"
		}
		known[s.ID] = s.Proficiency / 100
	}
	if len(learned) >= maxProfessionSkills {
		return "技能数量已达上限。"
	}
	var alternatives []string
	hasAlternative := false
	for _, req := range skill.Prerequisites {
		switch req.SkillID {
		case 0:
			continue
		case -1:
			if len(known) == 0 {
				return "需先学会任一种战斗技能才能学习。"
			}
			continue
		}
		proficiency, found := known[req.SkillID]
		name := w.game.ProfessionSkills[req.SkillID].Name
		if req.Proficiency == 0 {
			alternatives = append(alternatives, name)
			hasAlternative = hasAlternative || found
		} else if !found {
			return "尚未学会" + name + "！"
		} else if proficiency < req.Proficiency {
			return fmt.Sprintf("%s熟练度不足 %d！", name, req.Proficiency)
		}
	}
	if len(alternatives) != 0 && !hasAlternative {
		return "需先学会 " + strings.Join(alternatives, "、") + " 中的任一种技能。"
	}
	if c.Gold < price {
		return "石币不足。"
	}
	// The later teachers use "1,2,3,4,5"; the original atoi reads the leading 1.
	if trans, ok := data.ArgField(n.npc.Arg, "trans"); ok && c.Trans < data.Atoi(trans) {
		if msg, ok := data.ArgField(n.npc.Arg, "trans_msg"); ok {
			return npcText(msg)
		}
		return "您的转生次数不够哦。"
	}
	return ""
}
