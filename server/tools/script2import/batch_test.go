package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

func routeCandidate(id string) *entry {
	p := translate(parseSource("地图 2000\n坐标 10 10\n切换地图 12 10\n地图 2001\n坐标 3 3\n结束"), exact)
	return &entry{ID: id, Rel: id + ".txt", Title: id, Category: "交通", Program: p, Report: testWorld().validate(p)}
}

func TestBatchCandidates(t *testing.T) {
	dir := t.TempDir()
	library := filepath.Join(dir, "batch.json")
	var entries []*entry
	for i := range 31 {
		entries = append(entries, routeCandidate(fmt.Sprintf("s2-route-%d", i)))
	}
	repair := routeCandidate("repair")
	repair.Report.Repairs = []finding{{1, "repair", "确定的校正"}}
	pause := routeCandidate("pause")
	pause.Report.Warnings = []finding{{4, "runtime", "暂停"}}
	unverified := routeCandidate("dialog")
	unverified.Report.DialogUnverified = 1
	unknown := routeCandidate("unknown")
	unknown.Program.steps[1][0] = "unsupported_command"
	duplicate := routeCandidate("duplicate")
	duplicate.DuplicateOf = repair.ID
	unsupported := routeCandidate("unsupported")
	unsupported.Report.Unsupported = map[string]int{"bad": 1}
	entries = append(entries, repair, pause, unverified, unknown, duplicate, unsupported)
	if err := exportCandidates(entries, "../../internal/activities/script_commands.json", library, dir, &data.Game{}); err != nil {
		t.Fatal(err)
	}
	programs, err := activities.LoadScripts(library)
	if err != nil {
		t.Fatal(err)
	}
	if n := countPilots(programs); n != 32 {
		t.Fatalf("expected 31 ok and 1 repaired, got %d", n)
	}
	f, err := os.Open(filepath.Join(dir, "batch.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 36 {
		t.Fatalf("want header + 35 candidate rows, got %d", len(rows))
	}
	if rows[32][2] != "fixable" || rows[32][3] != "native" || rows[33][4] != "warning:runtime" || rows[34][4] != "unverified_dialog" || rows[35][3] != "compile_error" || rows[35][4] == "" {
		t.Fatalf("unexpected results: %v", rows[32:])
	}
}

func TestBatchPreservesPreviousLibraryOnError(t *testing.T) {
	dir := t.TempDir()
	library := filepath.Join(dir, "batch.json")
	if err := os.WriteFile(library, []byte("previous"), 0600); err != nil {
		t.Fatal(err)
	}
	e := routeCandidate("duplicate")
	if err := exportCandidates([]*entry{e, e}, "../../internal/activities/script_commands.json", library, dir, &data.Game{}); err == nil {
		t.Fatal("duplicate candidate ID accepted")
	}
	contents, err := os.ReadFile(library)
	if err != nil || string(contents) != "previous" {
		t.Fatalf("library changed: %s, %v", contents, err)
	}
}
