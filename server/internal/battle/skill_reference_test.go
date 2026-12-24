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

// #1271: sound2.arg's fourth enemy is the non-capturable 史卡特.
// The reference skill 577 is 剧毒, remapped to 828 here (our 577 is 虚弱).
func TestSoundGuardDeepPoison(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "gamedata")
	if _, err := os.Stat(filepath.Join(dir, "battle", "enemybase1.txt")); os.IsNotExist(err) {
		t.Skip("repository gamedata/battle is not checked out")
	}
	book, err := data.LoadBattle(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := book.Enemies[2237]
	if e == nil || e.TempNo != 19 || e.PetFlag != 0 || e.LvMin != 120 || e.LvMax != 120 || e.TacticsMode != 1 {
		t.Fatalf("unexpected guard: %+v", e)
	}
	if pet := book.Temps[1109]; pet == nil || pet.Skills != [7]int{1, 2, -1, -1, -1, -1, -1} {
		t.Fatalf("same-name pet changed: %+v", pet)
	}
	guard := NewEnemy(EnemySpec{Enemy: e, Temp: book.Temps[e.TempNo], Level: e.LvMin}, EnemySlot(3), book.Skills, rnd(1))
	b := New(rnd(1))
	b.Add(player(0))
	b.Add(guard)

	// BATTLE_ai_normal: attack 3, guard 1, then seven weights of 3.
	// Cover each draw once, including both boundaries of the fourth slot.
	seen := map[int]bool{}
	for seed := uint64(1); seed <= 512 && len(seen) < 25; seed++ {
		b.Rnd = rnd(seed)
		draw := b.randi(0, 24)
		if seen[draw] {
			continue
		}
		seen[draw] = true
		b.Rnd = rnd(seed)
		cmd := b.enemyAI(guard)
		if draw < 13 || draw > 15 {
			if cmd.Skill != nil && cmd.Skill.ID == 828 {
				t.Errorf("unexpected deep poison at draw %d", draw)
			}
			continue
		}
		if cmd.Skill == nil || cmd.Skill.ID != 828 {
			t.Fatalf("draw %d: expected deep poison 828, got %+v", draw, cmd.Skill)
		}
		c := b.setup(guard, cmd)
		if c.Kind != Magic || c.Target != 0 || c.Magic == nil || c.Magic.Func != "MAGIC_StatusChange" || c.Magic.Option != "剧 turn 7 成 50" {
			t.Fatalf("draw %d: wrong single-target effect: %+v", draw, c)
		}
	}
	if len(seen) != 25 {
		t.Fatalf("covered %d of 25 draws", len(seen))
	}
}
