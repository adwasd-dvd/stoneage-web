package world

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"sa/server/internal/store"
)

// Same synthetic inputs can be copied to the parent revision to measure
// the old quotas. No production saves or model calls are needed.
func TestResidentBBSBurst64(t *testing.T) {
	w, db, _ := setup(t)
	put := func(k string, v any) {
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PutKV(t.Context(), k, string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	var arrivals []map[string]any
	for i := range 48 {
		key := fmt.Sprintf("ai-player:v1:1:arrival-bbs-%d", i)
		id := 504000000 + i
		arrivals = append(arrivals, map[string]any{"Key": key, "Template": aiActorTemplates[aiCompanionProfiles+i%16].key, "ID": id})
		put(key, aiActorSave{Character: store.Character{ID: int64(id), Name: fmt.Sprintf("试验%d", i), Level: 20}, PetCareInitialized: true})
	}
	put("resident-roster:v1:1", arrivals)
	w.Do(func() {
		w.UseAIDialogue(t.Context())
		if err := w.LoadUnifiedAIActors(t.Context(), 1, 16); err != nil {
			t.Error(err)
			return
		}
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(24 * time.Hour)
		var residents []*entity
		for i := range 64 {
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], fishingOutskirts, 118+i%8, 663+i/8)
			if e == nil {
				t.Error("could not place test resident")
				return
			}
			e.char.Level = 20
			residents = append(residents, e)
		}
		// A trade burst precedes independent requests for backup. Feed each
		// resident the same events again to exercise suppression and retries.
		stalls, requests, repeats := 0, 0, 0
		for round := range 3 {
			for _, e := range residents {
				if w.postResidentBBSEvent(e, residentBBSBoardTrade, stallEvent(e)) {
					if round == 0 {
						stalls++
					} else {
						repeats++
					}
				}
			}
			for _, e := range residents {
				ev := &ResidentBBSEvent{Kind: ResidentBBSEventBossHelp, Target: "布鲁德", Floor: e.floor, Until: now.Add(20 * time.Second).Unix()}
				if w.postResidentBBSEvent(e, residentBBSBoardHelp, ev) {
					if round == 0 {
						requests++
					} else {
						repeats++
					}
				}
			}
			for i, e := range residents {
				for range 2 {
					w.noteResidentBBSTraining(e, bbsWindow(i+1, 20, 100))
				}
			}
		}
		posts := bbsTrainingPosts(w)
		before := len(w.aiActors.bbs.posts)
		for i, p := range posts {
			for range 2 {
				if !w.recordResidentBBSAdoption(residents[(i+1)%64], p.ID, bbsWindow(i+1, 20, 105)) {
					t.Error("comparable independent trial rejected")
				}
			}
			if p.Adopted != 1 || p.Succeeded != 1 || w.recordResidentBBSAdoption(residents[i], p.ID, bbsWindow(i+1, 20, 105)) {
				t.Error("feedback attributed twice or to self")
			}
		}
		extra := len(w.aiActors.bbs.posts) - before
		t.Logf("residents=64 trade=%d help_requests=%d training=%d repeated_events=%d feedback_spawned=%d independent_trials=%d", stalls, requests, len(posts), repeats, extra, len(posts))
		if stalls != 64 || requests != 64 || len(posts) != 64 || repeats != 0 || extra != 0 {
			t.Error("distinct evidence suppressed or duplicate/feedback loop posted")
		}
	})
}
