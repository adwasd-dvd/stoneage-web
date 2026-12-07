package world

import (
	"fmt"
	"strings"

	"sa/server/internal/data"
)

const stoneExperiencePet = 1163 // 炼之精灵 (_ITEM_ADDPETEXP).

func (w *World) battlePetExperience(e *entity, p *Pet, raw int, recipient experienceRecipient) int {
	if p.TempNo == stoneExperiencePet {
		return 0
	}
	return w.battleExperience(e, raw, p.Level, petMaxLevel(p), recipient)
}

// ITEM_useRecovery_Field consumes a stone when used on a pet, even if the
// species or level prevents an award. A human target does not consume it.
func (w *World) usePetExperienceStone(e *entity, p *Pet, slot int, arg string) {
	fields := strings.SplitN(arg, "|", 4)
	if p == nil || len(fields) != 4 {
		w.sysMsg(e, "不能使用", colorWhite)
		return
	}

	if p.TempNo == data.Atoi(fields[1]) {
		switch {
		case p.Level < data.Atoi(fields[2]):
			w.sysMsg(e, "这石头....(无法判别，无法增加经验)", colorWhite)
		case p.Level >= petMaxLevel(p):
			w.sysMsg(e, "不能使用", colorWhite)
		default:
			exp := data.Atoi(fields[3])
			before := p.Level
			w.petGainExp(e, p, exp)
			w.recordResidentBabyGrowth(e, p, before)
			w.sysMsg(e, fmt.Sprintf("这石头里面不知道有什麽样的矿，让我看看。(增加经验%d)", exp), colorWhite)
		}
	}

	w.useUp(e, slot)
	w.petsChanged(e)
	w.itemsChanged(e)
}
