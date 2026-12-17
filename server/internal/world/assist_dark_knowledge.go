package world

import "strings"

// Only public requirements and the actor's own readiness. Do not include
// pet names, slot identities, NPC replies or any approval token.
type darkKnowledge struct {
	NextRebirth int      `json:"nextRebirth,omitempty"`
	Missing     []string `json:"missingGuardianElements,omitempty"`
	FreePets    int      `json:"freePetSlots"`
	Reserve     int      `json:"extraPetSlotsNeeded,omitempty"`
	SpawnHere   bool     `json:"firstMissingGuardianSpawnsHere,omitempty"`
	SixthQuests []string `json:"pendingSixthQuests,omitempty"`
	NeedsElder  bool     `json:"needsSecondRebirthElder,omitempty"`
	Shards      int      `json:"allShardsConsumedOnRebirth"`
	Short       int      `json:"missingShards,omitempty"`
}

func darkKnowledgeID(id string) bool {
	switch id {
	case darkChainID, residentRebirthScript.ID, residentDarkCaveEntryScript.ID, residentDarkCaveMazeScript.ID, residentDarkCaveUpperScript.ID:
		return true
	}
	return residentRebirthCavePlan(id)
}

func (w *World) darkKnowledgeFor(e *entity) *questKnowledge {
	if e.pets == nil || e.char.Trans < 0 {
		return nil
	}
	d := &darkKnowledge{FreePets: e.pets.freeCount(), Shards: w.countItem(e, transShard)}
	k := &questKnowledge{Quest: darkChainTitle, Level: e.char.Level, RequiredLevel: transMinLevel, FreeBag: w.freeBagSlots(e), Dark: d, Phase: "prepare"}
	if e.char.Trans >= transMax {
		k.Phase, k.Next = "done", "已达到人物转生上限"
		return k
	}
	d.NextRebirth = e.char.Trans + 1
	d.Missing = missingDarkGuardians(e)
	d.Reserve = max(0, len(d.Missing)-d.FreePets)
	if d.NextRebirth == transMax {
		d.SixthQuests = pendingSixthQuests(e)
		d.NeedsElder = transFindPet(e, transSixPetOK) < 0
		d.Short = max(0, 15-d.Shards)
	}
	if why := w.rebirthRequirements(e, true); why != "" {
		k.Next = why
		return k
	}
	if e.char.Points > 0 {
		k.Next = "先分配剩余属性点"
		return k
	}
	if len(d.Missing) > 0 {
		d.SpawnHere = w.guardianAvailableHere(e)
		k.Phase = "guardians"
		need := "缺" + strings.Join(d.Missing, "、") + "守护兽。"
		switch {
		case d.Reserve > 0:
			k.Next = need + guardianSpaceHint(e, len(d.Missing))
		case d.SpawnHere:
			k.Next = need + "当前区域可遇到所缺的" + d.Missing[0] + "守护兽，可原地遇敌。"
		case e.floor > 32012 && e.floor <= spiritKingFloor:
			k.Next = need + "可回漆黑 12 楼补抓或取回。"
		default:
			k.Next = need + "核对漆黑 4、6、8、12 楼的遇敌区域，连做在 8、12 楼停下补抓。"
		}
		return k
	}
	switch {
	case e.floor == spiritKingFloor:
		if _, why := w.characterRebirthReadiness(e); why != "" {
			k.Next = why
			return k
		}
		if e.y > 51 {
			k.Phase, k.Next = "gate", "通过精灵王房间守门人"
		} else {
			k.Phase, k.Next = "handoff", "核对交付宠物和全部魔界之门碎片，按原生流程确认人物转生"
		}
	case e.floor >= 32011 && e.floor <= 32020:
		k.Phase, k.Next = "upper", "继续漆黑洞窟深处，挑战帖拉所伊朵"
	case e.floor >= 32001 && e.floor <= 32010:
		k.Phase, k.Next = "maze", "穿过漆黑迷宫，挑战漆黑的守护兽"
	default:
		k.Phase, k.Next = "entry", "从吉鲁岛西侧接入漆黑洞窟"
	}
	return k
}
