package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func emptySkills() [7]int { return [7]int{-1, -1, -1, -1, -1, -1, -1} }

func TestPlanSkipsFieldsWeightedByEnemyTactics(t *testing.T) {
	tp := &data.EnemyTemp{Slot: 7, Skills: emptySkills()}
	tp.Skills[0] = 1
	var weighted [7]bool
	weighted[1] = true // an enemy of this template picks field 1 with wa
	got, blocked := Plan(tp, []int{2, 601}, weighted)
	if blocked != "" {
		t.Fatal(blocked)
	}
	if want := [7]int{1, -1, 2, 601, -1, -1, -1}; got != want {
		t.Fatalf("plan = %v, want %v", got, want)
	}
}

func TestPlanStaysBelowSlotOrBlocks(t *testing.T) {
	tp := &data.EnemyTemp{Slot: 3, Skills: emptySkills()}
	tp.Skills[0], tp.Skills[1] = 1, 659
	if got, blocked := Plan(tp, []int{2}, [7]bool{}); blocked != "" || got[2] != 2 {
		t.Fatalf("plan = %v, %q", got, blocked)
	}
	got, blocked := Plan(tp, []int{2, 618}, [7]bool{})
	if blocked == "" || got != tp.Skills {
		t.Fatalf("over-full plan = %v, %q; want the template unchanged and blocked", got, blocked)
	}
}

func TestApplyRewritesOnlySkillFields(t *testing.T) {
	// GBK 布里斯卡 and its material names, CRLF line ending, the template-1198 layout.
	name := []byte{0xb2, 0xbc, 0xc0, 0xef, 0xcb, 0xb9, 0xbf, 0xa8}
	fields := append([][]byte{name, {0xb7, 0xc0, 0xd2, 0xa9}, {}, {}, {}, {}}, bytes.Split([]byte(
		"1198,17,4.50,25,23,38,13,250,0,90,10,0,0,0,0,0,0,0,0,-1,-1,-1,-1,-1,-1,-1,0,1,1,7,101932,1,0,,700,700"), []byte(","))...)
	line := bytes.Join(fields, []byte(","))
	raw := append(append([]byte("# comment\r\n"), line...), []byte("\r\nnext,row\r\n")...)
	tp := &data.EnemyTemp{TempNo: 1198}
	fixed := emptySkills()
	fixed[0], fixed[1] = 1, 2
	tp.Skills = emptySkills()
	out, n, refused := Apply(raw, []Row{{Temp: tp, Fixed: fixed, Changed: true}})
	if n != 1 || refused != nil {
		t.Fatalf("changed %d rows, refused %v; want 1 row", n, refused)
	}
	want := bytes.Replace(raw, []byte(",0,-1,-1,-1,-1,-1,-1,-1,0,"), []byte(",0,1,2,-1,-1,-1,-1,-1,0,"), 1)
	if !bytes.Equal(out, want) {
		t.Fatalf("apply =\n%q\nwant\n%q", out, want)
	}
}

// The repository data needs no further skill changes, and every obtainable
// template carries attack and guard unless it has no room for them.
func TestRepositoryPetTemplatesMatchReference(t *testing.T) {
	repo, ref := "../../../gamedata", os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	for _, f := range []string{"battle/enemybase1.txt", "map/battlemap.txt", "item/itemset6.txt", "npc"} {
		if _, err := os.Stat(filepath.Join(repo, f)); err != nil {
			t.Skip("repository gamedata is not fully checked out")
		}
	}
	if ref == "" {
		t.Skip("STONEAGE_FISHING_AREA_TEST_DATA (reference pack) not set")
	}
	bd, err := data.LoadBattle(repo)
	if err != nil {
		t.Fatal(err)
	}
	items, err := data.LoadItems(repo)
	if err != nil {
		t.Fatal(err)
	}
	npcs, err := data.LoadNPCs(filepath.Join(repo, "npc"))
	if err != nil {
		t.Fatal(err)
	}
	refTemps, refSkills, err := loadReference(ref)
	if err != nil {
		t.Fatal(err)
	}
	src := Obtainable(bd, items, npcs)
	if err := addExchange(src, bd, "../../internal/world/resident_pet_exchange.json"); err != nil {
		t.Fatal(err)
	}
	rows := Compare(bd, refTemps, refSkills, src)
	if len(rows) < 500 {
		t.Fatalf("only %d obtainable templates", len(rows))
	}
	for _, r := range rows {
		name := strings.TrimSpace(r.Temp.Name)
		if r.Changed || len(r.MissingSignature) > 0 {
			t.Errorf("%d %s still needs skills %v", r.Temp.TempNo, name, r.Fixed)
		}
		if r.Blocked != "" {
			// 小狗..狗王 (NPC battle, six skills already) have no room; listed in #581.
			if r.Temp.TempNo < 10476 || r.Temp.TempNo > 10479 {
				t.Errorf("%d %s blocked: %s", r.Temp.TempNo, name, r.Blocked)
			}
			continue
		}
		if !slices.Contains(r.Temp.Skills[:], 1) || !slices.Contains(r.Temp.Skills[:], 2) {
			t.Errorf("%d %s lacks attack or guard: %v", r.Temp.TempNo, name, r.Temp.Skills)
		}
	}
}

// A template number on two rows is refused, and so is a planned field that
// the row already uses: Apply never overwrites a skill.
func TestApplyRefusesDuplicateRowsAndBusyFields(t *testing.T) {
	row := func(id string, skills string) []byte {
		return []byte("name,,,,,," + id + ",17,4.50,25,23,38,13,250,0,90,10,0,0,0,0,0,0,0,0," + skills +
			",0,1,1,7,101932,1,0,,700,700\r\n")
	}
	raw := slices.Concat(row("1198", "-1,-1,-1,-1,-1,-1,-1"), row("1198", "5,-1,-1,-1,-1,-1,-1"),
		row("1199", "9,-1,-1,-1,-1,-1,-1"), row("1200", "-1,-1,-1,-1,-1,-1,-1"))
	plan := func(id int) Row {
		tp := &data.EnemyTemp{TempNo: id, Skills: emptySkills()}
		fixed := emptySkills()
		fixed[0], fixed[1] = 1, 2
		return Row{Temp: tp, Fixed: fixed, Changed: true}
	}
	out, n, refused := Apply(raw, []Row{plan(1198), plan(1199), plan(1200)})
	want := slices.Concat(row("1198", "-1,-1,-1,-1,-1,-1,-1"), row("1198", "5,-1,-1,-1,-1,-1,-1"),
		row("1199", "9,-1,-1,-1,-1,-1,-1"), row("1200", "1,2,-1,-1,-1,-1,-1"))
	if n != 1 || !bytes.Equal(out, want) {
		t.Fatalf("apply changed %d rows:\n%s", n, out)
	}
	if len(refused) != 2 || !strings.HasPrefix(refused[0], "1198: on 2 rows") || !strings.HasPrefix(refused[1], "1199: field 0 holds 9") {
		t.Fatalf("refused = %q", refused)
	}
}
