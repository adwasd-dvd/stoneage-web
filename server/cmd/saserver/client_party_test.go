package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestClientPartyClearsPreviousCharacterAndRequiresSelf(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := os.DirFS(dir)
	res := httptest.NewRecorder()
	clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/main.js", nil))
	body := res.Body.String()
	if res.Code != http.StatusOK || !strings.Contains(body, "clearParty();\n    field = new Field") {
		t.Fatal("entering the field should reset the old client's roster")
	}
	if !strings.Contains(body, "if (m.slot === 0 && !m.used) {\n        clearParty();") {
		t.Fatal("an empty leader slot should clear even a stale roster with multiple entries")
	}
	panel := httptest.NewRecorder()
	clientFieldCompatibility(http.FileServerFS(files), files).ServeHTTP(panel, httptest.NewRequest(http.MethodGet, "/dist/fieldpanel.js", nil))
	if !strings.Contains(panel.Body.String(), "this.canSend()) h.party(!inParty);") {
		t.Fatal("the party button should let the server validate facing and the target")
	}
	start := strings.Index(body, "function partyActive() {")
	if start < 0 {
		t.Fatal("missing own-character party predicate")
	}
	end := strings.Index(body[start:], "\n}")
	if end < 0 {
		t.Fatal("incomplete party predicate")
	}
	if node, err := exec.LookPath("node"); err == nil {
		program := body[start:start+end+2] + `
const assert = require("node:assert/strict");
const field = {self: {id: 7}};
const party = [null, null];
assert.equal(partyActive(), false);
party[0] = {id: 9};
assert.equal(partyActive(), false);
party[1] = {id: 7};
assert.equal(partyActive(), true);
party[0] = null;
assert.equal(partyActive(), false);
party[0] = {id: 0};
assert.equal(partyActive(), true);
party[0] = null;
party[2] = {id: 9};
assert.equal(partyActive(), false);
`
		if out, err := exec.Command(node, "-e", program).CombinedOutput(); err != nil {
			t.Fatalf("incorrect party indicator: %v\n%s", err, out)
		}
	}
}
