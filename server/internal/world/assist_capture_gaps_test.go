package world

import (
	"os"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestCapturePreparation(t *testing.T) {
	catalog := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if catalog == "" {
		t.Skip("requires ASSA library")
	}
	w, db, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if _, err := w.LoadAIResidentScripts(catalog); err != nil {
			t.Error(err)
		}
	})
	c := newChar(t, db, "capture-prep", fishingVillage, 65, 58)
	client := &fakeClient{}
	w.Enter(c, client)
	id := int(c.ID)
	const script = "capture:812"
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Gold, e.char.HP = 119, 100000, -1
		w.Rules.EncounterRate = 1

	})
	check := func(want ...int) {
		t.Helper()
		entry := gapEntry(t, w, client, id, script)
		if len(entry.Gaps) != len(want) || entry.StartAnyway || len(entry.FillItems) != 0 || strings.Contains(entry.Reason, "建议") {
			t.Fatalf("gaps %+v, want %v, reason %s", entry.Gaps, want, entry.Reason)
		}
		for i, item := range want {
			gap := entry.Gaps[i]
			if item == 20148 && !strings.Contains(gap.Remedy, "团体") {
				t.Errorf("missing alternate: %s", gap.Remedy)
			}
			if item == 20259 {
				for _, part := range []string{"火魔法钻戒精工师", "102,106", "钻石 ×6", "火魔法戒指3 ×1", "1500"} {
					if !strings.Contains(gap.Remedy, part) {
						t.Errorf("missing %s in %s", part, gap.Remedy)
					}
				}
			}
			if gap.Name != game.Items[item].Name || gap.Need != 1 || gap.Have != 0 || gap.Remedy == "" {
				t.Errorf("item %d, got %+v", item, gap)
			}
		}
	}
	check(20148, 20259)
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: script, Action: "fill", FillItems: []int{20148, 20259}, StartAnyway: true, FillGold: 100000})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask != nil || e.char.Gold != 100000 {
			t.Error("unquoted fill started")
		}
		e.char.Level = 120
		w.addItem(e.inv, w.newItem(game.Items[20259]))
	})
	check(20148)
	w.Do(func() {
		e := w.players[id]
		e.floor, e.x, e.y = 60054, 45, 26
		e.inv = &inventory{}
	})
	check(20259)
}
