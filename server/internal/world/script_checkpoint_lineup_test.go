package world

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// A parent locks its trainee, calls another script and later releases the
// trainee itself. The roster rotates while the child is still waiting.
func TestResidentNestedFormationCheckpoint(t *testing.T) {
	for _, mode := range []string{"resume", "same-name", "changed-slot", "away", "unlocked", "recall"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			done := false
			w.Do(func() {
				e, now, _ := decisionResident(t, w, "")
				w.EnableResidentPetSwap()
				w.placeOnFloor(e, 300, 356, 178, e.dir)
				r := e.aiActor.resident
				r.training.gateLayover = false
				rider, slot, spare := e.pets.Ride, e.pets.Battle, e.pets.free()
				pet := w.petAt(e, slot)
				if pet == nil || spare < 0 || rider < 0 || rider == slot {
					t.Error("need distinct battle, riding and spare slots")
					return
				}
				pet.Level, pet.VariableAI = 16, 10000
				pet.HP = w.petMaxHP(pet)
				backup := *pet
				backup.Level, backup.Str, backup.Vital, backup.Tgh, backup.Dex = 125, 1000000, 1000000, 1000000, 1000000
				backup.HP = w.petMaxHP(&backup)
				e.pets.Pets[spare] = &backup
				e.pets.Standby &^= 1 << spare
				e.pets.Battle = spare
				r.practicePet = nil
				first := []string{"set", "锁定战宠", strconv.Itoa(slot + 1)}
				if mode == "recall" {
					first = []string{"chpet", "0", "战宠"}
					slot = -1
				}
				child := &activities.Script{ID: "formation-child", Title: "临时任务", Code: [][]string{{"let", "@ticks", "+", "1"}, {"delay", "5000"}, {"end"}}}
				parent := &activities.Script{ID: "formation-parent", Title: "原任务", Code: [][]string{{"dim", "@ticks"}, {"let", "@ticks", "=", "0"}, first, {"run", child.ID}, {"set", "锁定战宠", "0"}, {"delay", "5000"}, {"end"}}}
				if mode == "unlocked" {
					parent.Code[2] = []string{"set", "锁定战宠", "0"}
				}
				w.aiActors.scripts = map[string]*activities.Script{parent.ID: parent, child.ID: child}
				w.startResidentScript(e, parent)
				for range 3 {
					w.stepResidentScript(e)
					if r.script != nil && r.script.script == child {
						break
					}
				}
				if run := r.script; run == nil || run.script != child || run.pc != 1 || len(run.stack) != 1 || run.stack[0].pc != 4 || run.vars["@ticks"] != "1" || run.battleChosen != (mode != "unlocked") {
					t.Errorf("failed to enter child at its wait, battle=%d", e.pets.Battle)
					return
				}
				if mode != "unlocked" && e.pets.Battle != slot {
					t.Error("parent did not select expected trainee")
					return
				}
				p := e.aiActor
				p.suspended = true
				w.removeAIActor(p)
				p.suspended = false
				if r.script != nil || r.scriptCheckpoint == nil || w.aiActors.activeScriptTrials != 0 {
					t.Error("suspension did not release one slot")
					return
				}
				raw, err := json.Marshal(r.scriptCheckpoint)
				r.scriptCheckpoint = nil
				if err != nil || json.Unmarshal(raw, &r.scriptCheckpoint) != nil {
					t.Error("checkpoint round trip")
					return
				}
				if mode == "same-name" || mode == "changed-slot" || mode == "away" {
					b := parsePets(p.char.Pets)
					switch mode {
					case "same-name":
						b.Pets[slot], b.Pets[spare] = b.Pets[spare], b.Pets[slot]
					case "changed-slot":
						b.Battle = spare
					case "away":
						b.Pets[slot].Away = true
					}
					p.char.Pets = b.String()
					e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
					if w.resumeResidentScript(e) || r.scriptCheckpoint != nil || r.script != nil || w.aiActors.activeScriptTrials != 0 || len(historyKinds(e, "断点失效")) != 1 {
						t.Error("invalid formation resumed a different pet")
						return
					}
					done = true
					return
				}
				e = w.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
				if mode == "unlocked" {
					if !w.resumeResidentScript(e) || r.script == nil || r.script.battleChosen {
						t.Error("an unpinned checkpoint must not acquire a lock")
						return
					}
					done = true
					return
				}
				w.aiActors.activeScriptTrials = 6
				if w.resumeResidentScript(e) || r.scriptCheckpoint == nil {
					t.Error("full roster displaced a script")
					return
				}
				w.tickConfiguredFieldRecovery()
				w.aiActors.activeScriptTrials = 0
				w.aiActors.nextTick = *now
				p.nextStep = *now
				w.tickAIActors()
				run := r.script
				if run == nil || run.script != child || run.pc != 1 || !run.battleChosen || run.vars["@ticks"] != "1" || e.pets.Battle != slot || w.aiActors.activeScriptTrials != 1 {
					t.Errorf("lost child formation on wake: battle=%d want=%d running=%t", e.pets.Battle, slot, run != nil)
					return
				}
				*now = now.Add(6 * time.Second)
				w.stepResidentScript(e)
				if r.script != run || run.script != parent || len(run.stack) != 0 || run.pc != 5 || run.battleChosen || run.vars["@ticks"] != "1" {
					t.Error("parent did not unlock after one child return")
					return
				}
				*now = now.Add(6 * time.Second)
				w.stepResidentScript(e)
				if r.script != nil || w.aiActors.activeScriptTrials != 0 || len(historyKinds(e, "脚本结束")) != 1 || len(historyKinds(e, "脚本续跑")) != 1 {
					t.Error("duplicate start, leaked slot or no completion")
					return
				}
				done = true
			})
			if !done || w.Panics() != 0 {
				t.Error("incomplete interpreter sequence")
			}
		})
	}
}

func TestResidentScriptOrderValidation(t *testing.T) {
	for _, mode := range []string{"ride", "on-foot", "missing", "duplicate", "replacement", "healed", "legacy", "legacy-returned", "expired", "commission"} {
		t.Run(mode, func(t *testing.T) {
			w, _, _ := setup(t)
			w.Do(func() {
				e, now, _ := decisionResident(t, w, "")
				slot := e.pets.Battle
				r := e.aiActor.resident
				target := w.petAt(e, slot)
				if target == nil || e.pets.Ride < 0 {
					t.Error("missing initial roster")
					return
				}
				program := checkpointScript(w)
				program.Code[0] = []string{"set", "锁定战宠", strconv.Itoa(slot + 1)}
				switch mode {
				case "ride":
					slot = e.pets.Ride
					program.Code[0] = []string{"set", "锁定骑宠", strconv.Itoa(slot + 1)}
				case "on-foot":
					program.Code[0] = []string{"chpet", "0", "骑宠"}
					slot = -1
				case "legacy-returned":
					child := &activities.Script{ID: "lock-then-return", Code: [][]string{program.Code[0], {"end"}}}
					w.aiActors.scripts[child.ID] = child
					program.Code[0] = []string{"run", child.ID}
				case "healed":
					target.HP = max(1, w.petMaxHP(target)-2)
				}
				w.startResidentScript(e, program)
				w.stepResidentScript(e)
				if r.script == nil || r.script.pc != 1 {
					t.Error("failed to select formation")
					return
				}
				e = pauseByRoster(w, e)
				cp := r.scriptCheckpoint
				if cp == nil || cp.Resident == nil {
					t.Error("missing checkpoint")
					return
				}
				switch mode {
				case "ride", "on-foot":
					if !w.resumeResidentScript(e) || !r.script.mountChosen || r.script.battleChosen || e.pets.Ride != slot {
						t.Error("mount order not restored")
					}
					return
				case "healed":
					e.pets.Pets[slot].HP++
					if !w.resumeResidentScript(e) || !r.script.battleChosen || e.pets.Battle != slot {
						t.Error("care changed the selected animal")
					}
					return
				case "missing":
					cp.Resident.BattleOrder.Digest = ""
				case "duplicate":
					clone := *e.pets.Pets[slot]
					e.pets.Pool = append(e.pets.Pool, &clone)
					cp.Resident.BattleOrder.bind(e.pets)
				case "replacement":
					clone := *e.pets.Pets[slot]
					e.pets.Pets[slot] = &clone
				case "legacy", "legacy-returned":
					if cp.Resident.BattleOrder == nil || len(cp.Resident.Frames) != 1 {
						t.Error("lock was not established before legacy conversion")
					}
					cp.Resident.OrdersKnown = false
					cp.Resident.BattleOrder = nil
				case "expired":
					*now = now.Add(3 * time.Hour)
				case "commission":
					e.pets.Pets[slot].CommissionID = 77
				}
				if w.pendingScriptFormation(e) || w.resumeResidentScript(e) || r.script != nil || r.scriptCheckpoint != nil || w.aiActors.activeScriptTrials != 0 {
					t.Error("invalid order held or occupied a slot")
				}
			})
			if w.Panics() != 0 {
				t.Error("panicked resolving formation")
			}
		})
	}
}

// A cold login runs an extra automatic battle-pet choice before the
// ordinary roster wake-up. A script's explicit recall must survive both.
func TestResidentScriptOrderValidationLogin(t *testing.T) {
	w, _, _ := setup(t)
	fresh, db, _ := setup(t)
	var key string
	var raw []byte
	var program *activities.Script
	w.Do(func() {
		e, _, _ := decisionResident(t, w, "")
		if e.pets.Battle < 0 {
			t.Error("missing original battle pet")
			return
		}
		program = checkpointScript(w)
		program.Code[0] = []string{"chpet", "0", "战宠"}
		w.startResidentScript(e, program)
		w.stepResidentScript(e)
		w.saveAIActor(e)
		key = e.aiActor.key
		var err error
		raw, err = json.Marshal(w.aiActorSnapshot(e, e.aiActor.char))
		if err != nil || e.pets.Battle != -1 {
			t.Error("failed to save recall")
		}
	})
	if w.Panics() != 0 || len(raw) == 0 {
		t.Fatal("failed to create snapshot")
	}
	if err := db.PutKV(t.Context(), key, string(raw)); err != nil {
		t.Fatal(err)
	}
	fresh.Do(func() {
		if err := fresh.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		fresh.EnableAIResidentExpeditions()
		fresh.aiActors.scripts = map[string]*activities.Script{program.ID: program}
		p := fresh.aiActors.profiles[aiCompanionProfiles]
		e := fresh.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if e.pets.Battle != -1 || !fresh.resumeResidentScript(e) || !p.resident.script.battleChosen || p.resident.script.pc != 1 {
			t.Error("cold login overrode the script's recall")
		}
	})
	if fresh.Panics() != 0 {
		t.Error("cold login failed")
	}
}
