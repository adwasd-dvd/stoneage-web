package battle

import (
	"slices"
	"strings"
)

const SarsSpread Kind = "sarsSpread"

// PETSKILL_Sars selects the first native status marker and defaults to three turns.
func sarsSkillOptions(option string) (int, int) {
	marker := strings.Index(option, "煞")
	status := -1
	if marker >= 0 {
		status = statusOf(option[:marker])
		if status < 0 {
			status = StSars
		}
	} else {
		status = statusOf(option)
	}
	turns := 3
	if n, ok := optNum(option, "turn"); ok {
		turns = n
	}
	return status, turns
}

var sarsFormation = [SideOffset]int{3, 1, 0, 2, 4, 8, 6, 5, 7, 9}

// Compute_Down_SARS takes a tenth of current HP and MP. The mount
// uses ordinary poison damage. Only directly afflicted fighters spread it.
func (b *Battle) tickSars(f *Fighter, ev *[]Event) {
	hp, mp, pet := f.HP/10, 0, 0
	f.HP -= hp
	if f.Player {
		mp = f.MP / 10
		f.MP -= mp
	}
	if f.riding() {
		pet = poisonDown(f.Ride.Base, f.Ride.HP)
		f.Ride.HP -= pet
		f.Ride.Sync()
	}
	*ev = append(*ev, Event{Actor: f.Slot, Kind: Poison, Skill: "毒煞", Target: -1, Guardian: -1,
		Damage: hp, MPDamage: mp, PetDamage: pet, HP: f.HP, ActorMP: f.MP, RideHP: f.rideHP(), Status: f.Status()})
	if !f.sarsSource {
		return
	}
	base := (f.Slot / SideOffset) * SideOffset
	i := slices.Index(sarsFormation[:], f.Slot-base)
	row, col := i/5, i%5
	// Same-row neighbors, then the diagonals and directly across.
	for _, offset := range [...]struct{ row, col int }{
		{row, col + 1}, {row, col - 1}, {1 - row, col + 1}, {1 - row, col - 1}, {1 - row, col},
	} {
		if offset.col < 0 || offset.col >= 5 {
			continue
		}
		target := b.F[base+sarsFormation[offset.row*5+offset.col]]
		if target == nil || target.Escaped || target.status[StSars] > 0 || b.randi(1, 100) > 60 || !target.Alive() {
			continue
		}
		target.status[StSars] = 3
		*ev = append(*ev, Event{Actor: f.Slot, Kind: SarsSpread, Skill: "毒煞蔓延", Target: target.Slot,
			Guardian: -1, HP: target.HP, Status: target.Status()})
	}
}
