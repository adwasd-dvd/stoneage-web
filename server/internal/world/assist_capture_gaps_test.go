package world

import (
	"os"
	"testing"

	"sa/server/internal/activities"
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
		for _, item := range []int{20148, 20259, 20593} {
			def := game.Items[item]
			g, order := w.playerGaps(e, []scriptShortfall{itemShortfall(activities.ContractItem{ID: item, Name: def.Name}, 0)}, nil)
			t.Logf("%d %s %s %s order=%d", item, def.Name, def.Argument, g[0].remedy, len(order))
		}
	})
	check := func(want ...int) {
		t.Helper()
		entry := gapEntry(t, w, client, id, script)
		if len(entry.Gaps) != len(want) || entry.StartAnyway {
			t.Fatalf("gaps %+v, want %v, reason %s", entry.Gaps, want, entry.Reason)
		}
		for i, item := range want {
			gap := entry.Gaps[i]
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
