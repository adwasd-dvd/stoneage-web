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
		served, main := servedBattleClient(t, dir)

		if !strings.Contains(main, battleEndReport) || strings.Contains(main, shippedBattleEndReport) {
			t.Error("BattleEnd must only record the result")
		}
		if !strings.Contains(main, finishReport) {
			t.Error("the experience line must be written at the end of finish")
		}
		assertBattleEndOrder(t, main)
		if !strings.Contains(main, "quickReplaying: () => assist.quickReplaying(),") {
			t.Error("the quick battle must ask the assist whether its combat log is still replaying")
		}
		cmd := exec.Command(node, "client_compat/battle_quick_end.mjs", filepath.Join(served, "battle.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("quick battle end: %v\n%s", err, output)
		}
	})
}

// assertBattleEndOrder checks finish in a served main.js: the panel's
// settlement, the auto-drop cleanup, BattleDone (EO), then the result window
// and the experience line, as the original shows the result after EO.
func assertBattleEndOrder(t *testing.T, main string) {
	t.Helper()
	start := strings.Index(main, "        finish: (end) => {")
	if start < 0 {
		t.Fatal("finish not found")
	}
	body := main[start:]
	body = body[:strings.Index(body, "\n      }, m);")]
	at := func(s string) int { return strings.Index(body, s) }
	order := []string{`t: "ItemDrop"`, `t: "BattleDone", seq: end?.seq ?? 0`, "back.showResult(end)", "得到经验：[自己："}
	if strings.Contains(main, "import { FieldAssist }") {
		// The meat drop goes through the assist's drop queue (#619, #623);
		// its first chunk is still sent before BattleDone.
		order[0] = "assist.dropItems("
		order = append([]string{"assist.reportBattleEnd(end);"}, order...)
	}
	for i := 1; i < len(order); i++ {
		if at(order[i-1]) < 0 || at(order[i]) <= at(order[i-1]) {
			t.Fatalf("finish must run %q before %q:\n%s", order[i-1], order[i], body)
		}
	}
	if strings.Count(body, `t: "BattleDone"`) != 1 {
		t.Fatal("finish sends BattleDone exactly once")
	}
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

func servedBattleClient(t *testing.T, dir string) (string, string) {
	t.Helper()
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	served := t.TempDir()
	if err := os.CopyFS(served, os.DirFS(filepath.Join(dir, "dist"))); err != nil {
		t.Fatal(err)
	}
	body := map[string]string{}
	for _, name := range []string{"main", "menus", "family", "items", "field", "field-upstream", "fieldpanel", "battle", "aismart", "aisetting", "assist", "assist_help", "battle_recovery", "profession_battle"} {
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
	return served, body["main"]
}

func TestBattleItemPages(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, main := servedBattleClient(t, dir)
		if strings.Count(main, "itemLevel: () => selfStatus?.trans ? Infinity : selfStatus?.level ?? 1,") != 1 {
			t.Fatal("missing battle item status binding")
		}
		cmd := exec.Command(node, "client_compat/battle_items.mjs", filepath.Join(served, "battle.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("battle item pages: %v\n%s", err, output)
		}
	})
}

func TestClientDiagonalSteps(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, main := servedBattleClient(t, dir)
		if !strings.Contains(main, "f.canStep(e.x, e.y, nx, ny)") {
			t.Fatal("encounter walk missing step check")
		}
		cmd := exec.Command(node, "client_compat/diagonal.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("diagonal: %v\n%s", err, output)
		}
	})
}

func TestClientMapEffect(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/map_effect.mjs", filepath.Join(served, "field.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("map effect: %v\n%s", err, output)
		}
	})
}

func TestClientMaterialSkill(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/material_test.mjs", filepath.Join(served, "menus.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("material skill: %v\n%s", err, output)
		}
	})
}

func TestClientPetEquipment(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/pet_equipment.mjs", filepath.Join(served, "items.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("pet equipment: %v\n%s", err, output)
		}
	})
}

func TestClientRepairSkill(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/repair.mjs", filepath.Join(served, "items.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("repair skill: %v\n%s", err, output)
		}
	})
}

func TestClientPetRow(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/pet_row.mjs", served)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("pet row: %v\n%s", err, output)
		}
	})
}

func TestClientPetDrain(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/pet_drain.mjs", served)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("pet drain: %v\n%s", err, output)
		}
	})
}

func TestClientMaterialPanelMatchesSource(t *testing.T) {
	src, err := os.ReadFile("../../../client/src/menus.ts")
	if os.IsNotExist(err) {
		t.Skip("requires client sources")
	}
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(src), clientMaterialPanel) != 1 {
		t.Fatal("client_compat/material.js must match the panel in menus.ts")
	}
}

func TestClientRideQuery(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, main := servedBattleClient(t, dir)
		if strings.Count(main, `t: "PartyLeader"`) != 1 {
			t.Fatal("missing or duplicate leader sender")
		}
		if strings.Count(main, `t: "RideQuery"`) != 1 {
			t.Fatal("missing or duplicate ride query sender")
		}
		cmd := exec.Command(node, "client_compat/ride_query_test.mjs", filepath.Join(served, "fieldpanel.js"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ride query: %v\n%s", err, output)
		}
	})
}
