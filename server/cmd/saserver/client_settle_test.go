package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Both client entries write the result to the chat log only when the battle
// screen is left (finish), never on BattleEnd; a quick battle leaves only after
// the quick combat log has replayed the fight.
func TestClientShowsResultAfterBattlePresentation(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		files := os.DirFS(dir)
		handler := clientFieldCompatibility(http.FileServerFS(files), files)
		served := t.TempDir()
		if err := os.CopyFS(served, os.DirFS(filepath.Join(dir, "dist"))); err != nil {
			t.Fatal(err)
		}
		body := map[string]string{}
		for _, name := range []string{"main", "menus", "field", "fieldpanel", "battle", "aismart", "assist", "battle_recovery", "profession_battle"} {
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+name+".js", nil))
			if res.Code != http.StatusOK {
				t.Fatalf("GET %s.js: status %d", name, res.Code)
			}
			body[name] = res.Body.String()
			if err := os.WriteFile(filepath.Join(served, name+".js"), res.Body.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
		main := body["main"]
		if !strings.Contains(main, battleEndReport) || strings.Contains(main, shippedBattleEndReport) {
			t.Error("BattleEnd must only record the result")
		}
		report, done := strings.Index(main, "得到经验：[自己："), strings.Index(main, `t: "BattleDone"`)
		finish := strings.Index(main, "        finish: (end) => {")
		if !strings.Contains(main, finishReport) || finish < 0 || report < finish || done < report {
			t.Error("the experience line must be written in finish, before BattleDone")
		}
		if !strings.Contains(main, "quickReplaying: () => assist.quickReplaying(),") {
			t.Error("the quick battle must ask the assist whether its combat log is still replaying")
		}
		cmd := exec.Command(node, "client_compat/battle_quick_end.mjs", filepath.Join(served, "battle.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("quick battle end: %v\n%s", err, output)
		}
	})
}

// client/src/main.ts already has the order the patch gives the shipped client.
func TestBattleReportPatchMatchesSource(t *testing.T) {
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "client", "src", "main.ts"))
	if os.IsNotExist(err) {
		t.Skip("client source is not in this checkout")
	} else if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{battleEndReport, finishReport} {
		if !strings.Contains(string(src), want) {
			t.Errorf("client/src/main.ts no longer contains the patched text:\n%s", want)
		}
	}
	shipped := []byte(shippedBattleEndReport + "\n" + shippedFinishReport)
	if got := string(patchBattleReport(shipped)); got != battleEndReport+"\n"+finishReport {
		t.Errorf("the patch does not apply to its own anchors:\n%s", got)
	}
	other := []byte("export const ready = true;")
	if string(patchBattleReport(other)) != string(other) || string(patchQuickReplay(other)) != string(other) {
		t.Error("a client without the anchors must be served unchanged")
	}
}
