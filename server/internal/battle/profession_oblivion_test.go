package battle

import (
	"math/bits"
	"testing"

	"sa/server/internal/data"
)

func TestProfessionOblivionLimitsSlotsAndExpires(t *testing.T) {
	for _, tc := range []struct{ rank, duration, limit int }{{0, 2, 2}, {5, 3, 3}, {10, 4, 6}} {
		b := New(rnd(2))
		caster := &Fighter{Slot: 0, Player: true, HP: 200}
		pet := &Fighter{Slot: 15, Pet: true, HP: 200, Skills: [7]*data.Skill{
			{ID: 1, Func: "PETSKILL_NormalAttack"}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5}, {ID: 6}, {ID: 7}}}
		b.Add(caster)
		b.Add(pet)
		skill := data.ProfessionSkill{ID: 62, Options: "忘|成%100|回%3"}
		var events []Event
		b.useProfessionSkill(caster, Command{Target: pet.Slot, ProfessionSkill: &skill, ProfessionRank: tc.rank}, &events)
		mask := pet.ForgottenSkillMask()
		if len(events) != 1 || events[0].Status != StOblivion || mask == 0 || mask&1 != 0 ||
			bits.OnesCount8(mask) > tc.limit || pet.status[StOblivion] != tc.duration+1 {
			t.Fatalf("rank %d: bad slot mask %07b or status: %+v", tc.rank, mask, events)
		}
		for slot, known := range pet.Skills {
			cmd := b.setup(pet, Command{Kind: Attack, Skill: known})
			if (cmd.Kind == None) != (mask&(1<<slot) != 0) {
				t.Fatalf("slot %d: wrong blocked command state %+v", slot, cmd)
			}
		}
		for range tc.duration + 1 {
			b.statusSeq(pet, Command{Kind: None}, &events)
		}
		if pet.Status() != StNone || pet.ForgottenSkillMask() != 0 ||
			b.setup(pet, Command{Kind: Attack, Skill: pet.Skills[2]}).Kind == None {
			t.Fatalf("rank %d: the pet did not relearn its skills", tc.rank)
		}
	}
}

func TestProfessionOblivionDoesNotReplaceAnotherStatus(t *testing.T) {
	b := New(rnd(3))
	caster := &Fighter{Slot: 0, Player: true, HP: 200}
	pet := &Fighter{Slot: 15, Pet: true, HP: 200, Skills: [7]*data.Skill{{ID: 10}}}
	b.Add(caster)
	b.Add(pet)
	pet.status[StSleep] = 2
	var events []Event
	b.useProfessionSkill(caster, Command{Target: pet.Slot, ProfessionSkill: &data.ProfessionSkill{ID: 62}, ProfessionRank: 10}, &events)
	if len(events) != 1 || events[0].Result != MagicFail || pet.Status() != StSleep || pet.ForgottenSkillMask() != 0 {
		t.Fatalf("existing status should prevail: %+v", events)
	}
}
