package world

import (
	"strconv"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestCustomTrainingSelection(t *testing.T) {
	e := &entity{pets: &petBag{Ride: -1, Battle: -1}}
	e.char.Level = 48
	a, b := &Pet{Level: 7}, &Pet{Level: 9}
	e.pets.Pets[1], e.pets.Pets[3] = a, b
	g := trainingGoals{target: [1 + PetSlots]int{55, 0, 15, 0, 20, 0}}
	g.pets[1], g.pets[3] = a, b
	check := func(want, slot int) {
		t.Helper()
		if level, selected := g.next(e); level != want || selected != slot {
			t.Errorf("level %d slot %d, want %d/%d", level, selected, want, slot)
		}
	}
	check(7, 1)
	a.Level = 10
	check(9, 3)
	a.Level, b.Level = 15, 20
	check(48, -1)
	e.char.Level = 55
	check(MaxLevel, -1)
	e.pets.Pets[1] = &Pet{Level: 15}
	if g.check(new(World), e) == "" {
		t.Error("accepted a replacement in the same slot")
	}
}

func TestCustomTrainingPoints(t *testing.T) {
	w, e := new(World), new(entity)
	e.char.Level, e.char.Points = 48, 7
	cmd := proto.AssistTaskControl{TrainGoals: []int{55, 0, 0, 0, 0, 0}}
	g, why := w.bindTrainingGoals(e, cmd)
	if why != "" || g.allocate(e) {
		t.Fatal("manual points", why)
	}
	cmd.TrainStats = []int{1, 2, 0, 1}
	g, why = w.bindTrainingGoals(e, cmd)
	if why != "" {
		t.Fatal(why)
	}
	e.char.Points += 8
	g.pending = 8
	if !g.allocate(e) || e.char.Points != 7 || g.spent != [4]int{2, 4, 0, 2} || g.allocate(e) {
		t.Fatal("spent reserved points or incorrect ratio", e.char.Points, g.spent)
	}
	cmd.TrainSaved = 6
	if _, why := w.bindTrainingGoals(e, cmd); why == "" {
		t.Fatal("accepted stale consent")
	}
	cmd.TrainSaved, cmd.TrainStats = 7, []int{0, 0, 0, 1}
	e.char.Profession, e.char.Dex = professionFighter, 199
	g, why = w.bindTrainingGoals(e, cmd)
	if why != "" || !g.allocate(e) || e.char.Dex != 200 || e.char.Points != 6 {
		t.Fatal("profession cap", why)
	}
	for _, goals := range [][]int{{}, {1}, {47, 0, 0, 0, 0, 0}, {141, 0, 0, 0, 0, 0}, {0, 10, 0, 0, 0, 0}} {
		if _, why := w.bindTrainingGoals(e, proto.AssistTaskControl{TrainGoals: goals}); why == "" {
			t.Error("invalid goals", goals)
		}
	}
}

func TestCustomTrainingUnmounted(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	c := newChar(t, db, "unmounted", h.Floor, h.X, h.Y)
	c.Hometown, c.Elder, c.Level, c.Charm, c.Sprite = 1, -1, 34, 100, 100080
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		if pair.battle == nil || !w.requestPetRide(e, -1) || !w.requestPetState(e, 1, "rest") {
			t.Error("missing resting pet")
			return
		}
		cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", TrainGoals: []int{0, 0, 8, 0, 0, 0}}
		task, result := w.startAssistTask(e, cmd)
		if task == nil {
			t.Error(result.Detail)
			return
		}
		w.stepPlayerAssistTraining(e, task)
		if e.pets.Ride != -1 || e.pets.Battle != 1 || !e.trainingPets() {
			t.Error("did not select single pet", task.detail)
		}
		replacement := *pair.battle
		e.pets.Pets[1] = &replacement
		w.stepPlayerAssistTraining(e, task)
		if task.state != "paused" || !e.trainingPets() {
			t.Error("did not protect original pet during pause")
		}
		e.assistTask = &playerAssistTask{state: "running", after: &gapFollowUp{resume: task}}
		if !e.trainingPets() {
			t.Error("lost selected pet during temporary supply task")
		}
		e.assistTask = task
	})
}

func TestCustomTrainingDeparture(t *testing.T) {
	for _, floor := range []int{fishingVillage, fishingElderHouse} {
		t.Run(strconv.Itoa(floor), func(t *testing.T) {
			w, db, _ := trainingCampaignTestWorld(t)
			h := data.Hometowns[1]
			x, y := h.X, h.Y
			if floor == fishingVillage {
				x, y = 65, 58
			}
			c := newChar(t, db, "practice", floor, x, y)
			c.Hometown, c.Elder, c.Level = 1, -1, 34
			c.Vital, c.Str, c.Tgh, c.Dex = 100, 100, 100, 100
			w.Enter(c, &fakeClient{})
			w.Do(func() {
				e := w.players[int(c.ID)]
				e.noenemy = 1
				if e.floor != floor {
					t.Error("incorrect start", e.floor)
					return
				}
				cmd := proto.AssistTaskControl{ID: trainingCampaignID, Action: "start", TrainGoals: []int{38, 0, 0, 0, 0, 0}}
				task, result := w.startAssistTask(e, cmd)
				if task == nil {
					t.Error(result.Detail)
					return
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				for i := 0; i < 800 && task.state == "running" && task.training.area == 0; i++ {
					now = now.Add(time.Second)
					w.tickPlayerAssistTasks()
				}
				if task.training.area != 337 || e.floor != 31401 {
					t.Error("unexpected arrival", e.floor, task.training.area, task.detail)
				}
			})
		})
	}
}
