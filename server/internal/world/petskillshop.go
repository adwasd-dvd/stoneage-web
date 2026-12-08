package world

import (
	"fmt"
	"strconv"
	"strings"

	"sa/server/internal/data"
)

// 宠物技能店（npc_petskillshop.c）：参数 pet_skill 列出卖的技能编号，skill_rate 是价格倍率。
// 窗口是 petskillshop（WINDOW_MESSAGETYPE_PETSKILLSHOP），文字照原版的字串：
//   "1|店名|main_msg|技能名|价格|说明|技能名|价格|说明…"（_VERSION_25：每个技能后面没有 "|0"）
// 客户端回传 "第几个技能|第几只宠物|第几格|价格"（都从 1 起，价格服务端会重算）。

const seqPetSkillShop = 260 // CHAR_WINDOWTYPE_WINDOWPETSKILLSHOP

// petSkillShopList：参数 pet_skill 里的技能（找不到的略过，ILLEGAL 的原版不卖）。
func (w *World) petSkillShopList(n *entity) []*data.Skill {
	list, _ := data.ArgField(n.npc.Arg, "pet_skill")
	var out []*data.Skill
	for _, id := range strings.Split(list, ",") {
		if strings.TrimSpace(id) == "" {
			continue
		}
		s := w.game.Battle.Skills[data.Atoi(id)]
		if n.npc.Function == "NPC_FreePetSkill" {
			s = w.game.SpecialTrainingSkill(n.floor, data.Atoi(id))
		}
		if s != nil && !s.Unlisted {
			out = append(out, s)
		}
	}
	return out
}

func petSkillRate(n *entity) float64 {
	s, ok := data.ArgField(n.npc.Arg, "skill_rate")
	if !ok {
		return 1.0
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return f
}

// petSkillShopOpen 是 NPC_PetSkillShopTalked + NPC_PetSkillMakeStr：面对面 2 格内或相邻。
func (w *World) petSkillShopOpen(p, n *entity) {
	if !faceToFace(p, n, 2) && max(abs(p.x-n.x), abs(p.y-n.y)) > 1 {
		return
	}
	w.petSkillShopWindow(p, n)
}

func (w *World) petSkillShopWindow(p, n *entity) {
	w.sendPetSkillShopWindow(p, n, seqPetSkillShop)
}

func (w *World) sendPetSkillShopWindow(p, n *entity, seq int) {
	msg, ok := data.ArgField(n.npc.Arg, "main_msg")
	if !ok {
		return
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "1|%s|%s", n.name, msg)
	rate := petSkillRate(n)
	for _, s := range w.petSkillShopList(n) {
		fmt.Fprintf(&sb, "|%s|%d|%s", s.Name, int(float64(s.Price)*rate), s.Comment)
	}
	w.sendWindow(p, n, "petskillshop", 0, seq, sb.String())
}

// petSkillShopReply 是 NPC_PetSkillShopWindowTalked：换掉宠物的第 slot 格技能，收技能价格 × skill_rate。
// 近距离交易，操作后同步实际余额与当前技能清单。
func (w *World) petSkillShopReply(p, n *entity, text string) {
	if chebyshev(p, n) > 2 || p.busy() {
		return
	}
	s, pet, slot, cost := w.petSkillPurchase(p, n, text)
	if s == nil {
		w.sendInventory(p)
		w.petSkillShopWindow(p, n)
		return
	}
	w.teachPetSkill(p, pet, slot, s, cost)
	w.petSkillShopWindow(p, n)
}

func (w *World) petSkillPurchase(p, n *entity, text string) (*data.Skill, *Pet, int, int) {
	f := strings.Split(text, "|")
	if len(f) < 3 {
		return nil, nil, 0, 0
	}
	skill, petNo, slot := data.Atoi(f[0]), data.Atoi(f[1]), data.Atoi(f[2])-1
	list := w.petSkillShopList(n)
	pet := w.petAt(p, petNo-1)
	if skill < 1 || skill > len(list) || pet == nil || pet.Away || slot < 0 || slot >= petSkillMax {
		return nil, nil, 0, 0
	}
	s := list[skill-1]
	cost := int(float64(s.Price) * petSkillRate(n))
	if cost < 0 || p.char.Gold < cost {
		return nil, nil, 0, 0
	}
	return s, pet, slot, cost
}

func (w *World) teachPetSkill(p *entity, pet *Pet, slot int, s *data.Skill, cost int) {
	pet.Skills[slot] = s.ID // CHAR_setPetSkill
	p.char.Gold -= cost
	w.petsChanged(p)
	w.sendInventory(p)
}
