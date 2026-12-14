package world

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestResidentScriptSwapDispatch(t *testing.T) {
	w, _, game := setup(t)
	file := filepath.Join(t.TempDir(), "lock.json")
	done := false
	w.Do(func() {
		e, now, _ := decisionResident(t, w, "")
		p := e.aiActor
		w.placeOnFloor(e, 300, 356, 178, e.dir)
		slot := e.pets.Battle
		pet := w.petAt(e, slot)
		if pet == nil || game.Battle.AreaAt(e.floor, e.x, e.y) == nil {
			t.Error("need battle pet and Danna encounter")
			return
		}
		spare := -1
		for i, x := range e.pets.Pets {
			if x == nil && i != e.pets.Ride {
				spare = i
				break
			}
		}
		if spare < 0 {
			t.Error("need spare slot")
			return
		}
		reserve := *pet
		reserve.Items = nil
		e.pets.Pets[spare] = &reserve
		e.pets.Standby &^= 1 << spare
		for _, x := range []*Pet{pet, &reserve} {
			x.Level, x.Vital, x.Str, x.Tgh, x.Dex = 120, 1000000, 1000000, 1000000, 1000000
			x.HP, x.VariableAI = w.petMaxHP(x), 10000
		}
		p.resident.practicePet = nil
		w.EnableResidentPetSwap()
		e.pets.Battle = spare
		ride := e.pets.Ride
		if ride < 0 || ride == slot || w.petAt(e, ride) == nil {
			t.Error("need a distinct riding pet")
			return
		}
		src := fmt.Sprintf(`{"version":2,"programs":[{"id":"lock","title":"锁定后换宠","floor":300,"anchor":[356,178],"steps":[["pet.keep_battle_pet","%d"],["flow.wait_time","5000"],["pet.keep_battle_pet","0"],["flow.wait_time","5000"],["flow.finish"]]}]}`, slot+1)
		if err := os.WriteFile(file, []byte(src), 0600); err != nil {
			t.Error(err)
			return
		}
		if n, err := w.LoadAIResidentScripts(file); err != nil || n != 1 || w.aiActors.scripts["lock"] == nil {
			t.Errorf("load %d %v", n, err)
			return
		}
		w.startResidentScript(e, w.aiActors.scripts["lock"])
		run := p.resident.script
		w.aiActors.nextTick = *now
		actor := func() {
			*now = now.Add(3 * time.Second)
			w.tickAIActors()
		}
		swaps := func() int {
			count := 0
			for _, m := range p.history {
				if m.Kind == "战宠" && strings.HasPrefix(m.Text, "自动换宠：") && strings.Contains(m.Text, "换上") {
					count++
				}
			}
			return count
		}
		check := func(phase string, pc int, locked bool, battle, count int) {
			t.Logf("%s step=%d lock=%t battle=%d ride=%d swap receipts=%d", phase, run.pc+1, run.battleChosen, e.pets.Battle, e.pets.Ride, swaps())
			if p.resident.script != run || run.pc != pc || run.battleChosen != locked || e.pets.Battle != battle || e.pets.Ride != ride || swaps() != count {
				t.Errorf("%s pc=%d locked=%t battle=%d ride=%d swaps=%d goal=%s", phase, run.pc, run.battleChosen, e.pets.Battle, e.pets.Ride, swaps(), p.goal)
			}
		}
		actor()
		check("lock", 1, true, slot, 0)
		setPetHP(w, pet, 5)
		w.tickConfiguredFieldRecovery()
		actor()
		w.tickConfiguredFieldRecovery()
		check("held", 1, true, slot, 0)
		actor()
		check("released", 3, false, slot, 0)
		w.tickConfiguredFieldRecovery()
		check("relief", 3, false, spare, 1)
		actor()
		w.tickConfiguredFieldRecovery()
		check("next", 3, false, spare, 1)
		actor()
		w.tickConfiguredFieldRecovery()
		finished := slices.ContainsFunc(p.history, func(m aiActorMilestone) bool {
			return m.Kind == "脚本结束" && strings.HasPrefix(m.Text, "锁定后换宠 · ")
		})
		if !finished || p.resident.script != nil || swaps() != 1 || e.pets.Ride != ride || e.pets.Battle != spare {
			t.Error("script did not finish with one swap")
			return
		}
		done = true
	})
	if !done || w.Panics() != 0 {
		t.Fatal("incomplete dispatch")
	}
}
