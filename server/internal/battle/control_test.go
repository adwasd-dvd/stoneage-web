package battle

import (
	"os"
	"testing"

	"sa/server/internal/data"
)

func TestNativeControl(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		t.Skip("needs game data")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int{506, 606, 580, 631} {
		s := book.Skills[id]
		if s == nil {
			t.Fatal(id)
		}
		for _, kind := range []string{"player", "pet", "wild", "protected"} {
			success := 0
			for seed := uint64(1); seed <= 96; seed++ {
				foe := bigFoe(10)
				switch kind {
				case "player", "protected":
					foe = player(10)
				case "pet":
					foe = pet(15, 100)
				}
				foe.HP, foe.MaxHP, foe.MP = 10000, 10000, 101
				if kind == "protected" {
					foe.Vanish = 1
					foe.Resist[StNocast] = 100
				}
				b, p := skillBattle(seed, foe)
				b.PvP = kind != "wild"
				p.FixDef, p.FixQuick = 100, 100
				cmd := b.setup(p, Command{Kind: Attack, Target: foe.Slot, Skill: s})
				var events []Event
				b.act(p, cmd, &events)
				switch id {
				case 506:
					if p.Atk != 200 {
						t.Fatal("MP setup", p.Atk)
					}
					if foe.MP != 101 {
						if foe.MP != 51 {
							t.Fatal("MP", foe.MP)
						}
						success++
					}
				case 606:
					if p.Atk != 140 || p.Def != 40 || p.Quick != 80 {
						t.Fatal("timid stats", p.Atk, p.Def, p.Quick)
					}
					if foe.Escaped {
						success++
						if foe.HP >= 9999 {
							t.Fatal("no damage")
						}
					}
				case 580:
					if foe.status[StNocast] > 0 {
						success++
						if foe.status[StNocast] != 3 || b.SilenceThreat(p, foe) {
							t.Fatal("silence")
						}
					}
				case 631:
					if foe.Pig != 0 {
						success++
						if foe.Pig != 60 || foe.Sprite != pigSprite {
							t.Fatal("pig", foe.Pig)
						}
					}
				}
			}
			// Vanish cancels damage, not the transformation check on a landed blow.
			allowed := kind == "player" || id == 631 && kind == "protected" || kind != "protected" && (id == 606 || id == 580 && kind == "wild")
			if allowed != (success > 0) {
				t.Errorf("%d %s: %d", id, kind, success)
			}
		}
	}
}
