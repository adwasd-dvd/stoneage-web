package battle

import "testing"

func TestSTW2540RecoveryAtActualAction(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*Fighter)
		want bool
	}{
		{"still-hurt", func(*Fighter) {}, true},
		{"already-healed", func(p *Fighter) { p.HP = p.MaxHP }, false},
		{"poison-before-use", func(p *Fighter) { p.Toxicated = true }, false},
		{"gone-before-use", func(p *Fighter) { p.Escaped = true }, false},
		{"fell-before-use", func(p *Fighter) { p.HP = 0 }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, owner, _ := itemBattle()
			owner.HP = 1 // native fallback would be able to heal the owner instead
			pet := &Fighter{Slot: 5, Name: "pet", Pet: true, HP: 1, MaxHP: 100}
			b.Add(pet)
			cmd := Command{Kind: UseItem, ItemFunc: "ITEM_useRecovery", ItemArg: "体35", Target: 5, DoseGuard: "accepted"}
			if !b.CanSTWRecoveryTarget(0, 5, cmd.ItemFunc, cmd.ItemArg) {
				t.Fatal("expected originally usable target")
			}
			tc.edit(pet)
			before := pet.HP
			var ev []Event
			b.useItem(owner, cmd, &ev)
			if len(ev) != 1 || ev[0].Consume != tc.want || (pet.HP > before) != tc.want || owner.HP != 1 {
				t.Fatalf("changes after receipt: pet=%d->%d owner=%d events=%+v", before, pet.HP, owner.HP, ev)
			}
			if tc.name == "gone-before-use" {
				cmd.DoseGuard, ev = "", nil
				b.useItem(owner, cmd, &ev)
				if len(ev) != 1 || !ev[0].Consume || ev[0].Target != owner.Slot || owner.HP <= 1 {
					t.Fatalf("native manual fallback changed: owner=%d events=%+v", owner.HP, ev)
				}
			}
		})
	}
}
