package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestTrainingPetCatalog(t *testing.T) {
	refs := PetTrainingReferences()
	if len(refs) != 18 || refs[0].ID != petTrainingID || refs[0].Until != 140 {
		t.Fatal("pair catalog")
	}
	seen := map[string]bool{}
	for _, d := range trainingDestinations() {
		id := playerTrainingID(d)
		if seen[id] {
			t.Fatal("duplicate", id)
		}
		seen[id] = true
	}
	for i, r := range refs[1:] {
		a := trainingStage(i)
		if a.Level != r.Level || a.Until != r.Until || !seen[r.ID] {
			t.Fatal(i)
		}
	}
	if r, ok := trainingHint("49级去哪练宠"); !ok || r.Title != refs[8].Title {
		t.Fatal(r)
	}
}

func TestTrainingPlayerPair(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	ch := newChar(t, db, "pair-budget", h.Floor, h.X, h.Y)
	ch.Hometown, ch.Elder, ch.Level, ch.Charm, ch.Sprite = 1, -1, 140, 100, 100080
	id := int(ch.ID)
	w.Enter(ch, &fakeClient{})
	var pair trainingPair
	w.Do(func() {
		e := w.players[id]
		e.noenemy = 1
		e.pets = &petBag{Ride: -1, Battle: -1}
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		pair = drawTrainingPair(t, w, e)
		d, ok := w.playerTrainingDestination(petTrainingID)
		if !ok || w.playerTrainingBlock(e, d) != "" {
			t.Error("failed preflight", w.playerTrainingBlock(e, d))
		}
		e.char.Level = 139
		if why := w.playerTrainingBlock(e, d); !strings.Contains(why, "人物与双宠同练") {
			t.Error("missing alternative for developing leader", why)
		}
		e.char.Level = 140
		hp := pair.ride.HP
		pair.ride.HP = 0
		if why := w.playerTrainingBlock(e, d); !strings.Contains(why, "骑宠") || !strings.Contains(why, "治疗") {
			t.Error("missing injured role or remedy", why)
		}
		pair.ride.HP = hp
		e.pets.Battle = e.pets.Ride
		if w.playerTrainingBlock(e, d) == "" {
			t.Error("one pet in both roles")
		}
		e.pets.Battle = 1
		pair.battle.LimitLevel = 25
		if why := w.playerTrainingBlock(e, d); !strings.Contains(why, "战宠") || !strings.Contains(why, "25") || !strings.Contains(why, "140") {
			t.Error("missing limited role, cap or goal", why)
		}
		pair.battle.LimitLevel = 0
		w.Rules.ShareExp = false
		if w.playerTrainingBlock(e, d) == "" {
			t.Error("no shared XP")
		}
		w.Rules.ShareExp = true
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: petTrainingID, ConfirmGold: true, GoldLimit: 78})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.training == nil || task.training.pair != pair || task.training.budget != 78 {
			t.Error("pair start or consent")
			return
		}
		// A player restores their own mount after a fall. Only unowned
		// residents receive the battle-result flag for automatic recovery.
		w.interruptRide(e)
		w.stepPlayerAssistTraining(e, task)
		if task.state != "paused" || task.training.pairDown || e.pets.Ride >= 0 {
			t.Error("player must decide whether to remount", task.state)
			return
		}
		if !w.requestPetRide(e, 0) {
			t.Error("manual remount")
			return
		}
		w.resumePlayerAssistTask(e, task, "继续")
		w.stepPlayerAssistTraining(e, task)
		if task.state != "running" || w.selectedTrainingPair(e) != pair {
			t.Error("restored player pair paused again", task.state, task.detail)
			return
		}
		pair.battle.Level = 140
		if s := w.trainingCampaignStop(e, task.training.destination); s.level != 1 {
			t.Error("should follow mount", s)
		}
		copy := *pair.ride
		copy.Level = 140
		e.pets.Pets[0] = &copy
		w.stepPlayerAssistTraining(e, task)
		if task.state != "paused" {
			t.Error("must not credit a substitute", task.state)
		}
		e.pets.Pets[0] = pair.ride
		pair.ride.Level = 140
		w.resumePlayerAssistTask(e, task, "")
		w.stepPlayerAssistTraining(e, task)
		if task.state != "done" {
			t.Error("missed completion", task.state)
		}
	})
}

func TestTrainingPairDecision(t *testing.T) {
	w, _, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadUnifiedAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 67, 62)
		e.char.Hometown, e.char.Elder, e.char.Sprite, e.char.Level, e.char.Charm, e.char.Gold = 1, -1, 100080, 140, 100, 500000
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		if !w.residentPairPractice(e) {
			t.Error("no opportunity")
			return
		}
		var b residentBid
		for _, bid := range w.rankResidentActions(e, w.residentDecisionState(e)) {
			if bid.Script == petTrainingID {
				b = bid
				break
			}
		}
		if b.Goal != "pet" {
			t.Error("not offered as a pet choice")
			return
		}
		r := e.aiActor.resident
		checkpoint := &scriptCheckpoint{}
		r.scriptCheckpoint = checkpoint
		if w.residentPairPractice(e) || w.runResidentScoredAction(e, b) || e.assistTask != nil || r.scriptCheckpoint != checkpoint {
			t.Error("pair training displaced a paused script")
			return
		}
		r.scriptCheckpoint = nil
		r.credit.FreightStake = 1
		if w.residentPairPractice(e) || w.runResidentScoredAction(e, b) || e.assistTask != nil || r.credit.FreightStake != 1 {
			t.Error("pair training displaced a paid freight commitment")
			return
		}
		r.credit.FreightStake = 0
		copy := *pair.battle
		e.pets.Pets[1] = &copy
		if w.runResidentScoredAction(e, b) {
			t.Error("accepted stale offer")
			return
		}
		e.pets.Pets[1] = pair.battle
		if !w.runResidentScoredAction(e, b) || e.assistTask == nil {
			t.Error("dispatch failed")
			return
		}
		task := e.assistTask
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		if w.selectedTrainingPair(e) != pair || w.tickAssistPetSwap(e) {
			t.Error("assigned pair changed")
		}
		stop := w.trainingCampaignStop(e, task.training.destination)
		w.placeOnFloor(e, stop.floor, stop.x, stop.y, e.dir)
		w.interruptRide(e)
		e.char.HP, pair.ride.HP, pair.battle.HP = 1, 1, 1
		task.training.pairDown, task.training.clinic = true, true
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for range 600 {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			if !task.training.pairDown || task.state != "running" {
				break
			}
		}
		if task.training.pairDown || w.selectedTrainingPair(e) != pair || w.belowEncounterHP(e, 85) || task.training.visits != 1 {
			t.Error("failed to treat and remount original after recovery", task.state, task.detail, e.floor)
			return
		}
		task.training.wins = assistTrainingWins
		w.stepPlayerAssistTraining(e, task)
		if task.state != "done" || pair.level() != 1 {
			t.Error("autonomous trial must return to planning without claiming level completion")
		}
	})
}
