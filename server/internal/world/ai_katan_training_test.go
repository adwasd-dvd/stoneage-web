package world

import (
	"encoding/json"
	"math/rand/v2"
	"testing"
	"time"
)

func checkKatanPractice(t *testing.T, w *World, e *entity, p *Pet, lib string, now time.Time) {
	t.Helper()
	if _, err := w.LoadAIResidentScripts(lib); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.aiActors.adaptiveTraining = true
	w.Rules.EncounterRate = 1
	w.Rules.ShareExp = true
	w.rnd = rand.New(rand.NewPCG(234, uint64(p.TempNo)))
	w.now = func() time.Time { return now }
	camp := 10001
	if p.Level == 15 {
		camp = fishingOutskirts
		w.placeOnFloor(e, camp, residentPetTrailAnchor.x, residentPetTrailAnchor.y, 0)
	} else {
		w.placeOnFloor(e, camp, 40, 7, 0)
	}
	for range 40 {
		w.addItem(e.inv, w.newItem(w.game.Items[1501]))
	}
	e.noenemy = 0
	slot := e.pets.Battle
	if w.petAt(e, slot) != p || !w.katanTrainee(e, slot) {
		t.Fatal("missing trainee after reload")
	}
	w.Rules.ShareExp = false
	if w.katanTrainee(e, slot) {
		t.Fatal("training without shared experience")
	}
	w.Rules.ShareExp = true
	for name, change := range map[string]func(*Pet){
		"not assigned":     func(p *Pet) { p.KatanCatch = false },
		"renamed":          func(p *Pet) { p.FreeName = "保留" },
		"dead":             func(p *Pet) { p.HP = 0 },
		"unrelated origin": func(p *Pet) { p.GetLevel = 1 },
		"other owner":      func(p *Pet) { p.Owner++ },
		"on commission":    func(p *Pet) { p.CommissionID = 5 },
		"not trainable":    func(p *Pet) { p.LimitLevel = 23 },
	} {
		saved := *p
		change(p)
		if w.katanTrainee(e, slot) {
			t.Fatal("accepted", name)
		}
		*p = saved
	}
	start, battles := p.Level, 0
	for step := 0; step < 5000 && p.Level < 25 && e.floor == camp; step++ {
		now = now.Add(time.Second)
		if e.fight != nil {
			battles++
			for turn := 0; e.fight != nil && turn < 80; turn++ {
				now = now.Add(time.Second)
				ft := e.fight
				w.aiBattleCommands(e)
				w.resolveTurn(ft.room)
			}
			if e.fight != nil {
				t.Fatal("battle did not settle")
			}
			continue
		}
		e.stepTokens = StepBurst
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		w.stepAIResident(e)
	}
	t.Log("practice", p.TempNo, "level", start, p.Level, "battles", battles, "remaining", w.countItem(e, 1501), "floor", e.floor, "hp", p.HP)
	if battles == 0 || p.Level <= start || p.Level > 25 || p.HP <= 0 || w.countItem(e, 1501) >= 40 {
		t.Fatal("no safe progress")
	}
	if !w.Flush(8 * time.Second) {
		t.Fatal("practice flush")
	}
	raw, err := w.db.GetKV(t.Context(), e.aiActor.key)
	if err != nil {
		t.Fatal(err)
	}
	var state aiActorSave
	if err := json.Unmarshal([]byte(raw), &state); err != nil {
		t.Fatal(err)
	}
	bag := parsePets(state.Character.Pets)
	got := bag.Pets[slot]
	if got == nil || !got.KatanCatch || got.TempNo != p.TempNo || got.Level != p.Level || got.Exp != p.Exp || got.Level == 25 && bag.Battle == slot {
		t.Fatal("practice not saved")
	}
}
