package world

import (
	"encoding/json"
	"strings"
	"testing"

	"sa/server/internal/store"
)

func TestAIActorLegacyHistoryAndLevelAreSaved(t *testing.T) {
	w, db, _ := setup(t)
	ctx := t.Context()
	const key = "ai-player:v1:1:samugir-maple"
	const id = aiActorIDBase + 2400000
	var legacy []byte
	w.Do(func() {
		legacy, _ = json.Marshal(aiActorSave{Character: store.Character{
			ID: id, Level: 4, Hometown: 0, Pets: w.StarterPetBag(310, id),
		}, PetCareInitialized: true})
	})
	if err := db.PutKV(ctx, key, string(legacy)); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(ctx, 1, DefaultAIResidents); err != nil {
			t.Error(err)
			return
		}
		for _, p := range w.aiActors.profiles {
			if p.key == key {
				w.startAIResident(p)
				if p.entity == nil {
					t.Error("could not place resident")
					return
				}
				p.entity.char.Level++
				w.saveAIActor(p.entity)
			}
		}
	})
	flushSaves(w)
	raw, err := db.GetKV(ctx, key)
	var saved aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
		t.Fatalf("read resident: %v", err)
	}
	if len(saved.History) != 3 || saved.History[0].At != 0 ||
		!strings.Contains(saved.History[0].Text, "金格萨贝鲁") ||
		saved.History[1].Kind != "存档基线" || saved.History[2].Text != "Lv.4 → Lv.5" {
		t.Fatalf("unexpected history: %#v", saved.History)
	}
}
