package data

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLegacyEnemyTemplateDefersToData(t *testing.T) {
	dir := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("npc.create", "NPCCREATE\n{\nfloorid=10\nborncorner=2,3,2,3\ngraphicname=123\nenemy=ev88_02|file:monster.arg\n}\n")
	write("monster.arg", "entype:2\nenemyno:1801")
	load := func(want string) {
		t.Helper()
		npcs, err := LoadNPCs(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(npcs) != 1 || npcs[0].Function != want || npcs[0].Floor != 10 ||
			npcs[0].X != 2 || npcs[0].Y != 3 || npcs[0].Sprite != 123 {
			t.Fatalf("expected function %q on original placement, got %+v", want, npcs)
		}
		if want == "NPCEnemy" {
			if got, _ := ArgField(npcs[0].Arg, "enemyno"); got != "1801" {
				t.Fatalf("original argument unavailable: %s", got)
			}
		}
	}
	load("NPCEnemy")
	write("npc.template", "{\ntemplatename=ev88_02\nfunctionset=TownPeople\n}\n")
	load("TownPeople")
	write("npc.template", "{\ntemplatename=ev88_02\nfunctionset=\n}\n")
	load("")
}
