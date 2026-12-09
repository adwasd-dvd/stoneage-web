package battle

import (
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/data"
)

// #581: 剧毒 (828) and 狂猫乱抓改 (829), taken from the reference pack, run on
// the existing PETSKILL_Deeppoison and PETSKILL_BattleModel code.
func TestReferencePetSkillsRunOnExistingFunctions(t *testing.T) {
	path := filepath.Join("..", "..", "..", "gamedata", "battle", "petskill2.txt")
	if _, err := os.Stat(path); err != nil {
		t.Skip("repository gamedata/battle is not checked out")
	}
	skills, err := data.LoadSkills(path)
	if err != nil {
		t.Fatal(err)
	}
	poison, cat := skills[828], skills[829]
	if poison == nil || cat == nil {
		t.Fatalf("missing skills: %v %v", poison, cat)
	}

	e := bigFoe(EnemySlot(0))
	e.Level = 1
	b, pt := skillBattle(1, e)
	pt.Level = 60
	m, ok := b.skillMagic(pt, poison, e.Slot)
	if !ok || m.Magic.Func != "MAGIC_StatusChange" || magicNum(m.Magic.Option, "turn", 0) != 7 || m.Target != e.Slot {
		t.Fatalf("剧毒 should become a 7-turn status magic on one enemy: %+v %+v", m, m.Magic)
	}

	b, pt = skillBattle(4, bigFoe(10), bigFoe(11), bigFoe(15))
	hit := map[int]int{}
	for _, x := range petUse(b, cat, 10) {
		if x.Actor == pt.Slot && x.Kind == Attack {
			hit[x.Target]++
		}
	}
	if hit[10] < 1 || hit[11] < 1 || hit[15] < 1 || hit[10]+hit[11]+hit[15] != 5 {
		t.Fatalf("狂猫乱抓改 should spread 5 hits over all 3 enemies: %v", hit)
	}
}
