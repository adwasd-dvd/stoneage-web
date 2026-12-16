package world

import (
	"os"
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func TestRanchWalkCatalog(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("set script library")
	}
	w, db := setupQuestChains(t)
	c := newChar(t, db, "ranch", 201, 11, 23)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
		}
	})
	w.AssistCatalog(int(c.ID))
	catalog, ok := findLast[*proto.AssistCatalog](client.take())
	if !ok {
		t.Fatal("missing catalog")
	}
	want := map[string][]string{
		"s2-b4f2b0f77452":      {"1/3", "打工介绍信", "宠物空位", "30 级"},
		"s2-b4f2b0f77452-p94":  {"2/3", "蓝手环", "自行捕捉", "第 3 段"},
		"s2-b4f2b0f77452-p154": {"3/3", "换证会交出克克洛斯", "寄存", "领工钱"},
	}
	for _, entry := range catalog.Scripts {
		if !strings.HasPrefix(entry.ID, "s2-b4f2b0f77452") {
			continue
		}
		words, ok := want[entry.ID]
		if !ok {
			t.Errorf("unexpected ranch leg %s", entry.ID)
			continue
		}
		delete(want, entry.ID)
		d := w.importedAssistRoutes[entry.ID]
		if !entry.Native || entry.Title != d.name || !strings.Contains(entry.Title, "卡鲁它那牧场 · "+words[0]) || !strings.HasPrefix(entry.Purpose, "仅带路") || d.program.Title == entry.Title || d.script.Title != d.program.Title {
			t.Errorf("unexpected route %s %s", entry.ID, entry.Title)
		}
		for _, word := range words[1:] {
			if !strings.Contains(entry.Purpose, word) {
				t.Errorf("%s missing %s", entry.ID, word)
			}
		}
		route := *d.script
		route.Destination.At[0]++
		d.script = &route
		var changed proto.AssistScript
		describeClassicWalk(d, &changed)
		if changed.Title != "" || changed.Purpose != "" {
			t.Error("changed endpoint retained ranch directions")
		}
	}
	if len(want) != 0 || w.Panics() != 0 {
		t.Fatalf("missing %v, panics %d", want, w.Panics())
	}
}
