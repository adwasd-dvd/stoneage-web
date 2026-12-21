package world

import (
	"slices"

	"sa/server/internal/data"
)

type heroRecruitment struct {
	enemy, template, event int
	issuer                 string
}

var heroRecruits = [...]heroRecruitment{
	{1483, 720, 55, "file:poru/mary04"},
	{heroDioEnemy, 719, 56, "file:poru/mary06"},
	{1482, 721, 57, "file:poru/mary05"},
}

// NPC_EventAddPet records the recipient, while CHAR_inputUserPetName
// uses a separate key. A newly issued pet has no nickname lock.
func bindHeroRecruit(e, n *entity, p *Pet, block string) {
	if n == nil || n.npc == nil {
		return
	}
	for _, spec := range heroRecruits {
		if p.EnemyID != spec.enemy || p.TempNo != spec.template || !slices.Contains(n.npc.Args, spec.issuer) {
			continue
		}
		event, _ := data.ArgField(block, "EventNo")
		if data.Atoi(event) == spec.event {
			p.Owner = e.char.ID
			p.NameKey = new(int64)
			p.HeroRecruit = spec.event
		}
		return
	}
}

// Neither a legacy ownerless pet nor an ordinary pet of the same species
// proves that this resident received the recruit.
func residentHeroRecruit(e *entity, p *Pet) bool {
	if p == nil || p.Owner == 0 || p.Owner != e.char.ID || p.FreeName != "" || !e.eventNow(64) || e.eventDone(64) {
		return false
	}
	for _, spec := range heroRecruits {
		if p.HeroRecruit == spec.event && p.EnemyID == spec.enemy && p.TempNo == spec.template {
			if !e.eventNow(spec.event) || e.eventDone(spec.event) {
				return false
			}
			// A second candidate can arrive after the first confirmation.
			for _, other := range e.pets.Pets {
				if other != nil && other != p && (other.EnemyID == spec.enemy || other.TempNo == spec.template && other.Level == p.Level) {
					return false
				}
			}
			return true
		}
	}
	return false
}
