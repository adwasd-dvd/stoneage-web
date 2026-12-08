package world

import (
	"strings"

	"sa/server/internal/data"
)

// usePetSealItem handles the original field-only LVUPUP and UPUPLV items.
func (w *World) usePetSealItem(e *entity, p *Pet, slot int, arg string) bool {
	_, suffix, step := strings.Cut(arg, "LVUPUP")
	if !step {
		var ok bool
		if _, suffix, ok = strings.Cut(arg, "UPUPLV"); !ok {
			return false
		}
	}
	if p == nil {
		return true
	}
	if p.TempNo != data.Atoi(suffix) || p.LimitLevel == 0 {
		w.sysMsg(e, "无法使用", colorWhite)
		return true
	}
	if step {
		if p.Level < 10 || p.Level >= MaxLevel {
			w.sysMsg(e, "目前等级无法使用", colorWhite)
			return true
		}
		// The element applied by the last matching clause is the original one.
		phase := 0
		for _, element := range [...]struct {
			name  string
			phase int
		}{
			{"地", 2}, {"水", 3}, {"火", 0}, {"风", 1},
		} {
			if strings.Contains(arg, element.name) {
				phase = element.phase
			}
		}
		if p.Level%4 != phase || p.LimitLevel > p.Level {
			w.sysMsg(e, "破除封印失败", colorWhite)
			w.useUp(e, slot)
			w.itemsChanged(e)
			return true
		}
		p.LimitLevel++
		w.sysMsg(e, "封印魔咒减弱，最高等级提升", colorWhite)
	} else if p.Level < 125 || p.Level > MaxLevel {
		w.sysMsg(e, "目前等级无法使用", colorWhite)
		return true
	}

	if !step || p.LimitLevel == MaxLevel {
		p.LimitLevel = 0
		w.sysMsg(e, "封印魔咒解除了", colorWhite)
	}
	w.useUp(e, slot)
	w.petsChanged(e)
	w.itemsChanged(e)
	return true
}
