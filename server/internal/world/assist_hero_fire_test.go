package world

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestHeroFireStoneUsesNativeKeyAndAirplane(t *testing.T) {
	t.Run("player", func(t *testing.T) { replayHeroFireStone(t, false, false) })
	t.Run("resident", func(t *testing.T) { replayHeroFireStone(t, true, false) })
	t.Run("player-resumes-at-chinui-with-key", func(t *testing.T) { replayHeroFireStone(t, false, true) })
	t.Run("resident-resumes-at-chinui-with-double-key", func(t *testing.T) { replayHeroFireStone(t, true, true) })
}

func replayHeroFireStone(t *testing.T, resident, resume bool) {
	t.Helper()
	w, db, game := trainingCampaignTestWorld(t)
	const startingGold = 40000
	catalog := filepath.Join(t.TempDir(), "scripts.json")
	if err := os.WriteFile(catalog, []byte(`{"version":1,"programs":[]}`), 0600); err != nil {
		t.Fatal(err)
	}
	floor, x, y := 5532, 31, 14
	if resident {
		floor, x, y = 5511, 17, 13
	}
	if resume {
		floor, x, y = 6000, 38, 79
	}
	want, key := 1, 18561
	wantFlights, wantFare := 2, 2500
	if resume {
		wantFlights, wantFare = 1, 1000
	}
	if resident {
		want, key = 2, 18562
	}
	c := newChar(t, db, "hero-fire-stone-flight", floor, x, y)
	client := &fakeClient{}
	var e *entity
	var profile *aiActorProfile
	var quote int
	plan, _ := playerAssistPlan(playerQuestPrefix + heroFireStonePlan)
	w.Enter(c, client)
	w.Do(func() {
		w.Rules.EncounterRate = 0
		e = w.players[int(c.ID)]
		if resident {
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Error(err)
				return
			}
			w.EnableAIResidentExpeditions()
			if _, err := w.LoadAIResidentScripts(catalog); err != nil {
				t.Error(err)
				return
			}
			profile = w.aiActors.profiles[aiCompanionProfiles]
			e = w.placeAIActor(profile, floor, x, y)
		}
		e.char.Level, e.char.Gold = 120, startingGold
		e.setEventDone(63)
		e.setEventNow(64)
		w.addItem(e.inv, w.newItem(game.Items[2414]))
		w.addItem(e.inv, w.newItem(game.Items[18553]))
		if resume {
			w.addItem(e.inv, w.newItem(game.Items[key]))
			quote = w.playerAssistQuestGoldQuote(e, plan)
			return
		}
		if !resident {
			w.addItem(e.inv, w.newItem(game.Items[18544]))
		}
		for _, def := range game.Items {
			if playerFeatherFits(e, def, 2000) {
				quote = w.playerAssistQuestGoldQuote(e, plan)
				w.addItem(e.inv, w.newItem(def))
				return
			}
		}
		t.Error("original game data has no usable feather to the fishing village")
	})
	if t.Failed() {
		return
	}
	if !resident {
		material := 18544
		if resume {
			material = key
		}
		command := proto.AssistTaskControl{ID: playerQuestPrefix + heroFireStonePlan, Action: "start",
			ConfirmItems: []int{material}, ConfirmTicket: !resume}
		w.AssistTaskControl(e.id, command)
		w.Do(func() {
			if e.assistTask != nil || !w.hasItem(e, material) || e.char.Gold != startingGold {
				t.Error("a missing fare confirmation should stop before consuming quest materials")
			}
		})
		command.ConfirmGold, command.GoldLimit = true, quote
		w.AssistTaskControl(e.id, command)
	}
	w.Do(func() {
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		if resident && !w.startResidentActivityScript(e, w.aiActors.activityScripts[heroFireStonePlan], heroFireStonePlan) {
			t.Error("resident could not start the catalog activity")
			return
		}
		var waited, sawKey, sawBlessing bool
		rode := make(map[string]bool)
		for range 4500 {
			if w.hasItem(e, 18558) {
				break
			}
			now = now.Add(time.Second)
			for _, bus := range w.buses {
				w.busLoop(bus)
			}
			sawKey = sawKey || w.hasItem(e, key)
			sawBlessing = sawBlessing || w.hasItem(e, 18544)
			waited = waited || e.floor == 6000 && e.party == nil && e.char.Gold > startingGold-quote
			if e.party != nil && e.party.leader().bus != nil {
				for _, file := range []string{"chatroom/airplane.arg", "chatroom/airplane6.arg"} {
					if slices.Contains(e.party.leader().npc.Args, "file:"+file) {
						rode[file] = true
					}
				}
			}
			if resident {
				if profile.resident.script == nil {
					break
				}
				if e.party == nil && !now.Before(profile.nextStep) {
					w.stepResidentScript(e)
				}
			} else {
				w.tickPlayerAssistTasks()
				client.take()
				if e.assistTask == nil || e.assistTask.state == "paused" {
					break
				}
			}
		}
		if resume && (sawBlessing || !rode["chatroom/airplane6.arg"]) {
			t.Errorf("resume repeated a material step or missed the remaining flight: blessing=%t flights=%v", sawBlessing, rode)
		}
		if !waited || len(rode) != wantFlights || e.char.Gold != startingGold-quote || quote != wantFare || !resume && !sawBlessing || !sawKey || w.countItem(e, 18558) != want ||
			w.hasItem(e, key) || w.hasItem(e, 18544) || !e.eventNow(64) || !w.nativeActivityComplete(e, plan) {
			step, _ := w.nativeActivityStep(e, plan)
			var detail string
			if resident {
				detail = profile.resident.review
			} else if e.assistTask != nil {
				detail = e.assistTask.detail
			}
			t.Errorf("route ended on %d (%d,%d), step %q, status %q, stone count=%d, key=%t, blessing=%t, waited=%t, flights=%d, gold=%d/%d",
				e.floor, e.x, e.y, step.Task, detail, w.countItem(e, 18558), sawKey, sawBlessing, waited, len(rode), e.char.Gold, quote)
		}
		if resident {
			w.saveAIActor(e)
		}
	})
	if w.Panics() != 0 || t.Failed() {
		if w.Panics() != 0 {
			t.Errorf("world panics: %d", w.Panics())
		}
		return
	}
	var items string
	if resident {
		if !w.Flush(8 * time.Second) {
			t.Fatal("resident save did not flush")
		}
		raw, err := db.GetKV(t.Context(), profile.key)
		var saved aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &saved) != nil {
			t.Fatalf("invalid saved resident: %v", err)
		}
		items = saved.Items
	} else {
		select {
		case <-w.Leave(e.id, client):
		case <-time.After(8 * time.Second):
			t.Fatal("player logout did not save")
		}
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		items = saved.Items
	}
	bag := &entity{inv: parseInventory(items)}
	if w.hasItem(bag, key) || w.hasItem(bag, 18544) {
		t.Error("saved bag still contains a consumed quest material")
	}
	if w.countItem(bag, 18558) != want {
		t.Errorf("saved bag did not contain %d fire stones", want)
	}
}
