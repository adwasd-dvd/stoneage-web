package world

import (
	"fmt"
	"strings"
)

// BrothersFact describes an option, never a character's entitlement.
// Growth is the same reference the resident uses, not a promised roll.
type BrothersFact struct {
	Pet              string  `json:"pet"`
	PetTemplate      int     `json:"petTemplate"`
	NPC              string  `json:"npc"`
	Floor            int     `json:"floor"`
	X                int     `json:"x"`
	Y                int     `json:"y"`
	RequiredItem     int     `json:"requiredItem"`
	RewardItem       int     `json:"rewardItem"`
	Event            int     `json:"event"`
	ReferenceHP      float64 `json:"referenceHpGrowth"`
	ReferenceAttack  float64 `json:"referenceAttackGrowth"`
	ReferenceDefense float64 `json:"referenceDefenseGrowth"`
	ReferenceSpeed   float64 `json:"referenceSpeedGrowth"`
}

func BrothersReferences() []BrothersFact {
	plan, _ := playerAssistPlan(playerQuestPrefix + "five-brothers")
	for _, step := range plan.Stage {
		if step.Target.Action != fiveBrothersRewardAction {
			continue
		}
		facts := make([]BrothersFact, 0, len(fiveBrothersRewards))
		for _, r := range fiveBrothersRewards {
			ref, ok := residentPetReferences[r.pet]
			if !ok {
				return nil
			}
			g := ref.Growth
			facts = append(facts, BrothersFact{Pet: r.pet, PetTemplate: r.petTemplate, NPC: r.npc, Floor: step.Target.Floor, X: r.at[0], Y: r.at[1], RequiredItem: step.Require.Item, RewardItem: r.item, Event: step.DialogueEvent, ReferenceHP: g[0], ReferenceAttack: g[1], ReferenceDefense: g[2], ReferenceSpeed: g[3]})
		}
		return facts
	}
	return nil
}

func brothersGuide(q string) (residentGuideExcerpt, bool) {
	if !strings.HasPrefix(q, "五兄弟") {
		return residentGuideExcerpt{}, false
	}
	facts := BrothersReferences()
	if len(facts) == 0 {
		return residentGuideExcerpt{}, false
	}
	note := residentGuideExcerpt{Title: "五兄弟 · 智慧晶石兑换"}
	switch q {
	case "五兄弟奖励", "五兄弟五选一", "五兄弟有哪些宠物", "五兄弟怎么领宠", "五兄弟选哪只":
		names := make([]string, 0, len(facts))
		for _, r := range facts {
			names = append(names, r.Pet)
		}
		note.Text = fmt.Sprintf("进入领奖阶段后，留一个宠位和一个道具位，在地图%d用智慧晶石五选一。%s。玩家自行确认。问“五兄弟%s怎么领”可查坐标和成长。", facts[0].Floor, strings.Join(names, "、"), facts[0].Pet)
	case "五兄弟居民怎么选", "五兄弟AI怎么选", "五兄弟居民固定选哪只":
		note.Text = "居民按性格给五只宠物的成长打分，与主战宠重叠的属性越多，扣分越多。随身或普通寄放已有的宠物也会扣分，同分按兑换列表顺序选。"
	default:
		for _, r := range facts {
			if q == "五兄弟"+r.Pet+"怎么领" || q == "五兄弟"+r.Pet+"成长" || q == "五兄弟"+r.NPC+"换什么" {
				note.Text = fmt.Sprintf("地图%d找%s（%d,%d），用智慧晶石五选一领%s。参考成长为体力%g、攻击%g、防御%g、敏捷%g，实际以宠物为准。", r.Floor, r.NPC, r.X, r.Y, r.Pet, r.ReferenceHP, r.ReferenceAttack, r.ReferenceDefense, r.ReferenceSpeed)
				break
			}
		}
	}
	return note, note.Text != ""
}
