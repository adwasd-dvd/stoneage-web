package world

import (
	"strconv"
	"strings"
)

// ITEM_ChikulaStone replaces the blessing for this connection.
func (w *World) useChikulaStone(e *entity, slot int, arg string) {
	kind, raw, ok := strings.Cut(arg, ":")
	amount, err := strconv.Atoi(raw)
	if !ok || err != nil || amount <= 0 {
		return
	}
	switch kind {
	case "hp":
		e.chikulaHP, e.chikulaMP = amount, 0
	case "mp":
		e.chikulaHP, e.chikulaMP = 0, amount
	default:
		return
	}
	w.sysMsg(e, "接受奇克拉的祝福。", colorWhite)
	w.useUp(e, slot)
	w.itemsChanged(e)
}

// CHAR_AutoChikulaStone runs on the shared 30-second pulse outside battle.
func (w *World) tickChikulaStone(e *entity) {
	if (e.chikulaHP == 0 && e.chikulaMP == 0) || e.watch != nil || w.now().Before(e.battleScreenUntil) {
		return
	}
	hp, mp := w.maxHPMP(e)
	c := &e.char
	beforeHP, beforeMP := c.HP, c.MP
	petsChanged := false
	if e.chikulaHP > 0 {
		if c.HP >= 0 && c.HP < hp {
			c.HP += min(e.chikulaHP, hp-c.HP)
		}
		for _, pet := range e.pets.Pets {
			if pet == nil {
				continue
			}
			if limit := w.petMaxHP(pet); pet.HP < limit {
				pet.HP += min(e.chikulaHP, limit-pet.HP)
				petsChanged = true
			}
		}
	} else if c.MP < mp {
		c.MP += min(e.chikulaMP, mp-c.MP)
	}
	changed := c.HP != beforeHP || c.MP != beforeMP
	if changed {
		w.sendStatus(e)
	}
	if petsChanged {
		w.petsChanged(e)
	} else if changed {
		w.saveProgress(e)
	}
}
