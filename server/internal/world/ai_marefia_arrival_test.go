package world

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/store"
)

func TestResidentMarefiaArrival(t *testing.T) {
	path := os.Getenv("STONEAGE_SHARED_TEST_LIBRARY")
	if path == "" {
		t.Skip("set STONEAGE_SHARED_TEST_LIBRARY")
	}
	scripts, err := activities.LoadScripts(path)
	if err != nil {
		t.Fatal(err)
	}
	levels := map[string]int{"s2-32c89d275b5a": 30, "s2-43befbcd4f6b": 75, "s2-fd2538a07c3b": 60, "s2-8dcb8360e7ed": 65}
	for _, s := range scripts {
		level, ok := levels[s.ID]
		if !ok {
			continue
		}
		delete(levels, s.ID)
		t.Run(s.ID, func(t *testing.T) {
			w, db, _ := setup(t)
			var key string
			var owner int64
			w.Do(func() {
				e := contractTestResident(t, w, s.Floor, s.Anchor[0], s.Anchor[1])
				prepareSharedAssistResident(w, e)
				key, owner = e.aiActor.key, e.char.ID
				e.char.Level = 90
				e.char.HP, _ = w.maxHPMP(e)
				pet := w.petFromEnemy(w.game.Battle.Enemies[1479])
				pet.Owner, pet.Level, pet.LimitLevel = owner, level, level
				if level == 65 || level == 75 {
					pet.TempNo = 401
				}
				pet.HP = w.petMaxHP(pet)
				e.pets.Pets[2] = pet
				if _, err := w.LoadAIResidentScripts(path); err != nil {
					t.Error(err)
					return
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				w.aiActors.adaptiveTraining = true
				r := e.aiActor.resident
				if msg := w.assignResidentScript(e, s.ID); r.script == nil {
					t.Error(msg)
					return
				}
				for i := 0; i < 4000 && r.script != nil; i++ {
					now = now.Add(200 * time.Millisecond)
					e.stepTokens = StepBurst
					w.stepResidentScript(e)
				}
				if r.script != nil || e.floor != s.Contract.Produces.At.Floor || e.pets.Pets[2] != pet || pet.Owner != owner || e.window != nil || pet.LimitLevel != min(level+5, 79) {
					t.Errorf("arrival %d (%d,%d) cap=%d owner=%t last=%+v", e.floor, e.x, e.y, pet.LimitLevel, owner == pet.Owner, e.aiActor.history[len(e.aiActor.history)-1])
				}
				for _, o := range w.floors[e.floor] {
					if o.ground != nil && o.ground.pet == pet {
						t.Error("MM left on ground")
					}
				}
				if level == 65 && w.countItem(e, 19688) != 3 {
					t.Error("missing flowers")
				}
				if !strings.Contains(e.aiActor.history[len(e.aiActor.history)-1].Text, "上限升至") {
					t.Error("missing cap result")
				}
			})
			if !w.Flush(5 * time.Second) {
				t.Fatal("flush")
			}
			raw, err := db.GetKV(t.Context(), key)
			var saved store.Character
			if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
				t.Fatal("missing saved profile")
			}
			pet := parsePets(saved.Pets).Pets[2]
			if pet == nil || pet.Owner != owner || pet.LimitLevel != min(level+5, 79) {
				t.Error("reloaded pet or cap mismatch")
			}
		})
	}
	if len(levels) != 0 {
		t.Fatalf("missing %v", levels)
	}
}
