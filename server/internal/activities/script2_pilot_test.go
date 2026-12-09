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
	pilots, composites := 0, 0
	for _, p := range programs {
		if p.Category != SegmentCategory {
			pilots++
		}
		if p.Composite() {
			composites++
			if p.Contract == nil {
				t.Errorf("%s: composite without a combined contract", p.ID)
			}
		}
		if p.Contract == nil || p.Contract.Status != ContractPending {
			t.Errorf("%s: every pilot program and segment carries a pending contract", p.ID)
		}
	}
	if pilots == 0 || pilots > 30 || composites == 0 {
		t.Fatalf("pilot has %d programs, %d composites", pilots, composites)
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
