package world

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestTrioCatalog(t *testing.T) {
	refs := TrioTrainingReferences()
	if len(refs) != 18 || refs[0].ID != trioTrainingID {
		t.Fatal("incomplete catalog")
	}
	for level := 1; level <= 140; level++ {
		q := fmt.Sprintf("%d级人宠同练", level)
		answer, ok := trainingHint(q)
		if level == 140 {
			if ok {
				t.Fatal("finished trio offered a stage")
			}
			continue
		}
		hits := 0
		for _, r := range refs[1:] {
			if level >= r.Level && level < r.Until && r.Title == answer.Title && ok {
				hits++
			}
		}
		if hits != 1 {
			t.Fatal(q, hits)
		}
	}
}

func TestTrioPlayer(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	c := newChar(t, db, "trio-player", h.Floor, h.X, h.Y)
	c.Hometown, c.Elder, c.Level, c.Charm, c.Sprite = 1, -1, 1, 100, 100080
	id := int(c.ID)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e := w.players[id]
		e.noenemy = 1
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		d, ok := w.playerTrainingDestination(trioTrainingID)
		if !ok || !d.trio || !d.petPair || w.playerTrainingBlock(e, d) != "" {
			t.Error("trio unavailable", w.playerTrainingBlock(e, d))
			return
		}
		old, _ := w.playerTrainingDestination(petTrainingID)
		if w.playerTrainingBlock(e, old) == "" {
			t.Error("lost max level guard")
		}
		if pair.level() != 1 {
			t.Error("missing pair")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: TrioTrainingReferences()[1].ID, ConfirmGold: true, GoldLimit: 170})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.training == nil || task.training.budget != 170 {
			t.Error("start/budget")
			return
		}
		tr := task.training
		a, b := tr.pair.ride, tr.pair.battle
		for _, l := range [][3]int{{1, 4, 4}, {4, 1, 4}, {4, 4, 1}} {
			e.char.Level, a.Level, b.Level = l[0], l[1], l[2]
			if w.trainingLevel(e, tr.destination) != 1 {
				t.Error("missed slow trainee", l)
			}
		}
		e.char.Level, a.Level, b.Level = 4, 4, 4
		copy := *b
		e.pets.Pets[1] = &copy
		w.stepPlayerAssistTraining(e, task)
		if task.state != "paused" {
			t.Error("credited substitute")
			return
		}
		e.pets.Pets[1] = b
		w.resumePlayerAssistTask(e, task, "继续")
		tr.session.started = w.now().Add(-time.Minute * 2)
		tr.session.xp = [3]int64{40, 20, 32}
		w.stepPlayerAssistTraining(e, task)
		if task.state != "done" || !strings.Contains(task.detail, "20/10/16") || !strings.Contains(task.detail, "三者均已达标") {
			t.Error(task.state, task.detail)
		}
		completions := 0
		for _, message := range client.take() {
			if m, ok := message.(*proto.AssistTaskStatus); ok && m.State == "done" {
				completions++
			}
		}
		if completions != 1 || e.assistTask != nil {
			t.Errorf("got %d completion messages, active=%v", completions, e.assistTask != nil)
		}
	})
}

func TestTrioRestart(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	var snap aiActorSave
	var key string
	w.Do(func() {
		if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 67, 62)
		e.char.Hometown, e.char.Elder, e.char.Sprite, e.char.Level, e.char.Charm = 1, -1, 100080, 1, 100
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		e.char.Level = 121
		if w.trainingYieldAtLevel(e, w.trainingTransportArea(trainingTransportStops[0]), 119, 20, 1, 2) ||
			!w.trainingYieldAtLevel(e, w.trainingTransportArea(trainingTransportStops[13]), 119, 20, 1, 2) {
			t.Error("expected experience at the first fallback but not the starting field")
		}
		e.char.Level = 1
		bid := residentBid{Goal: "pet", Script: trioTrainingID, trainingPets: pair}
		stale := bid
		stale.trainingPets.ride = nil
		if w.runResidentScoredAction(e, stale) || !w.runResidentScoredAction(e, bid) {
			t.Error("dispatch")
			return
		}
		e.char.HP, e.char.MP = w.maxHPMP(e)
		if !w.residentTrioVillageAuthorised(e, e.assistTask) {
			t.Error("fresh scored trio did not grant current-task travel authority")
			return
		}
		key = p.key
		c := e.char
		c.Floor, c.X, c.Y = e.floor, e.x, e.y
		c.Pets, c.Items = e.pets.String(), residentSavedInventory(e).String()
		snap = w.aiActorSnapshot(e, c)
		if snap.Trio == nil {
			t.Error("missing goal")
		}
	})
	if t.Failed() {
		return
	}
	for _, variant := range []string{"original", "outer record", "expired", "different pets", "no sharing", "different level", "disabled"} {
		t.Run(variant, func(t *testing.T) {
			state, cp := snap, *snap.Trio
			state.Trio = &cp
			if variant == "outer record" {
				state.Character.Hometown, state.Character.Elder = 0, -1
			}
			if variant == "expired" {
				cp.Until = time.Unix(1, 0)
			}
			if variant == "different pets" {
				cp.Pets[0] ^= 1
			}
			if variant == "different level" {
				cp.Level++
			}
			encoded, err := json.Marshal(state)
			if err != nil {
				t.Fatal(err)
			}
			db, err := store.OpenSQLite(":memory:")
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			if err = db.PutKV(t.Context(), key, string(encoded)); err != nil {
				t.Fatal(err)
			}
			v := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
			defer close(v.saves)
			defer close(v.fam.saves)
			if err = v.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			if variant != "disabled" {
				v.EnableAIResidentExpeditions()
			}
			if variant == "no sharing" {
				v.Rules.ShareExp = false
			}
			p := v.aiActors.profiles[aiCompanionProfiles]
			v.startAIResident(p)
			e := p.entity
			if e == nil || p.resident.trio != nil || e.char.Gold != snap.Gold {
				t.Fatal("relogin")
			}
			if variant != "original" && variant != "outer record" {
				if e.assistTask != nil {
					t.Fatal("unsafe restart")
				}
				return
			}
			task := e.assistTask
			if !e.trainingPets() || task == nil || !task.training.destination.trio || task.training.pair != v.selectedTrainingPair(e) {
				t.Fatal("lost trio")
			}
			if v.residentTrioVillageAuthorised(e, task) || v.trioTravelBudget(e, task) != 0 || task.training.village.mode != trioVillageUndecided {
				t.Fatal("relogin recreated travel authority from a saved training goal")
			}
			if variant == "outer record" {
				at, before := v.elderPos(e), e.inv.String()
				if v.trioFishingRecord(e) || !v.stepTrioVillage(e, task) || task.state != "paused" || task.reason != assistReasonConfirmation ||
					v.elderPos(e) != at || e.char.Gold != snap.Gold || e.inv.String() != before || e.window != nil {
					t.Fatalf("relogin with an outer record did not pause before changing assets: %s %s", task.state, task.reason)
				}
			}
		})
	}
}
