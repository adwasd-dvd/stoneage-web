package main

import (
	"os"
	"path/filepath"
	"testing"

	"sa/server/internal/activities"
)

func TestAssembleKeepsAliasAndRejectsConflictingBatch(t *testing.T) {
	dir := t.TempDir()
	write := func(name, programs string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(`{"version":2,"programs":[`+programs+`]}`), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	old := write("old.json", `{"id":"assa-original","title":"old","aliases":["assa-alias"],"steps":[["flow.finish"]]}`)
	pilot := write("pilot.json", `{"id":"s2-pilot","steps":[["flow.finish"]]}`)
	batch := write("batch.json", `{"id":"assa-original","title":"reviewed","contract":{},"steps":[["flow.finish"]]},
		{"id":"s2-new","contract":{},"steps":[["flow.finish"]]}`)
	out := filepath.Join(dir, "combined.json")
	if err := assembleLibrary(out, old, pilot, batch); err != nil {
		t.Fatal(err)
	}
	programs, err := activities.LoadScripts(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(programs) != 3 || programs[0].Title != "reviewed" ||
		len(programs[0].Aliases) != 1 || programs[0].Aliases[0] != "assa-alias" {
		t.Fatalf("unexpected assembly: %+v", programs[0])
	}
	conflict := write("conflict.json", `{"id":"s2-pilot","contract":{},"steps":[["flow.finish"]]}`)
	if err := assembleLibrary(out, old, pilot, conflict); err == nil {
		t.Fatal("expected duplicate ID to reject assembly")
	}
	if programs, err := activities.LoadScripts(out); err != nil || len(programs) != 3 {
		t.Fatalf("failed assembly replaced the previous output: %v (%d programs)", err, len(programs))
	}
}
