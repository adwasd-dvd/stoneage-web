package world

import "sa/server/internal/battle"

// ITEM_ChikulaStone replaces the blessing for this connection.
func (w *World) activateChikulaStone(e *entity, arg string) bool {
	hp, mp := battle.ChikulaRecovery(arg)
	if hp == 0 && mp == 0 {
		return false
	}
	e.chikulaHP, e.chikulaMP = hp, mp
	w.sysMsg(e, "接受奇克拉的祝福。", colorWhite)
	return true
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
		if c.HP >= 0 {
			c.HP += min(e.chikulaHP, hp-c.HP)
		}
		for _, pet := range e.pets.Pets {
			if pet == nil {
				continue
			}
			if limit := w.petMaxHP(pet); pet.HP != limit {
				pet.HP += min(e.chikulaHP, limit-pet.HP)
				petsChanged = true
			}
		}
	} else {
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
