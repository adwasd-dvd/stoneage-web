package battle

import "sa/server/internal/data"

func (b *Battle) professionToxinTargets(a *Fighter, slot int) []int {
	row := slot - slot%5
	switch a.Weapon {
	case data.ItemBow:
		// The toxin loop takes BATTLE_TargetListSet's list (battle_event.c:9371-9375)
		// and walks it while ToList[i] != -1 (9391), so it stops at the attacker's slot.
		var targets []int
		for _, s := range b.bowTargetList(a, slot) {
			if s < 0 {
				break
			}
			targets = append(targets, s)
		}
		return targets
	case data.ItemBoomerang:
		targets := make([]int, 0, len(boomerangOrder))
		for _, col := range boomerangOrder {
			targets = append(targets, row+col)
		}
		return targets
	default:
		if target := b.pickTarget(a, slot); target != nil {
			return []int{target.Slot}
		}
		return nil
	}
}

// The reference rolls toxin after each physical contact. A reaction can
// redirect or remove its HP damage without undoing that contact.
func (b *Battle) useProfessionToxinWeapon(a *Fighter, c Command, ev *[]Event) {
	skill := c.ProfessionSkill
	chance := magicNum(skill.Options, "成%", 20) + c.ProfessionRank*2
	turns := max(1, magicNum(skill.Options, "回%", 5))
	// The toxin loop calls BATTLE_AttackSeq and BATTLE_DamageSub itself
	// (battle_event.c:9410-9430); only its own poison roll follows, never the
	// stone thrower's paralysis or the suit's poison.
	opts := attackOpts{name: skill.Name, noCounter: true, noStatus: true}
	switch a.Weapon {
	case data.ItemBoomerang:
		opts.dmgMod = 0.3
	case data.ItemFist:
		opts.div = float64(b.playerHits(a))
	}
	first := len(*ev)
	for _, slot := range b.professionToxinTargets(a, c.Target) {
		d := b.F[slot]
		// The native toxin volley checks only for a living fighter in
		// each listed slot (battle_event.c:9391-9403). Single-target
		// attacks have already gone through pickTarget.
		if !d.Alive() {
			continue
		}
		e, _ := b.attackOnce(a, d, opts, false)
		if e.Guardian >= 0 {
			d = b.F[e.Guardian]
		}
		if e.Damage > 0 || e.Result == Vanished {
			if b.randi(1, 100) < chance && d.Alive() && !d.hasBattleStatus() {
				d.status[StPoison] = turns + 1
			}
			e.Status = d.Status()
		}
		e.ActorMP = a.MP
		*ev = append(*ev, e)
	}
	for i := first; i < len(*ev)-1; i++ {
		(*ev)[i].Combo = true
	}
}
