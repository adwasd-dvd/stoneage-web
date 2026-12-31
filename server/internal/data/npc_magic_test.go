package data

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNPCOriginalFiles(t *testing.T) {
	dir := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.templete", "NPCTEMPLATE\r\n{\nFunctionSet=exchangeman\nTemplateName=npcgen_shop\n}\n{\ntemplatename=gate\nfunctionset=Warp\n}\n{\ntemplatename=npcgen_man\nfunctionset=Missing\n}\n")
	place := "NPCCREATE\n{\nFloorID=3400\nborncenter=44,55\nenemy=npcgen_shop|file:q\n}\n"
	write("q", "EventNo:45\nTYPE:REQUEST\nEventEnd\n")
	write("a.creata", place)
	// npccreate.c:139 discovers the mixed-case header; :207 refuses to read it.
	for _, name := range []string{"bad.creata", "bad.create"} {
		write(name, strings.Replace(place, "NPCCREATE", "nPcCrEaTe", 1))
	}
	write("fragment.create", strings.Replace(strings.TrimPrefix(place, "NPCCREATE\n"), "44,55", "45,55", 1))
	for _, name := range []string{"a.bak", "a.create~", "#a.create"} {
		write(name, place)
	}
	write("off.create", "#"+strings.Replace(place, "NPCCREATE", "nPcCrEaTe", 1))
	write("other", "NPCCREATE\n{\nfloorid=1\nborncenter=1,2\nenemy=gate|5|6|7\n}\n{\nfloorid=1\nborncenter=4,4\nenemy=npcgen_man\n}\n")
	ns, err := LoadNPCs(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(ns) != 4 || ns[0].Function != "ExChangeMan" || ns[1].Function != "ExChangeMan" || ns[1].X != 45 || ns[3].Function != "" {
		t.Fatalf("wrong bindings: %+v", ns)
	}
	if ev, _ := ArgField(ns[0].Arg, "EventNo"); ev != "45" {
		t.Fatalf("bad external argument %q", ev)
	}
	if ws := NPCWarps(ns); len(ws) != 1 || ws[0].ToFloor != 5 || ws[0].ToX != 6 || ws[0].ToY != 7 {
		t.Fatalf("warps: %+v", ws)
	}
}
