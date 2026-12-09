package activities

import (
	"strings"
	"testing"
)

func TestScript2PilotLibraryLoads(t *testing.T) {
	programs, err := LoadScripts("imports/script2-pilot.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) == 0 || len(programs) > 30 {
		t.Fatalf("pilot has %d programs", len(programs))
	}
	for _, p := range programs {
		if !strings.HasPrefix(p.ID, "s2-") || p.Floor <= 0 || len(p.SourceLines) != len(p.Code) {
			t.Errorf("%s: id, entry floor or source lines missing", p.ID)
		}
		for _, step := range p.Code {
			if step[0] == "review" {
				t.Errorf("%s: pilot keeps an unreviewed step %q", p.ID, step)
			}
		}
	}
}
