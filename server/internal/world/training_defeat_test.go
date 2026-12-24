package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Drive the same executor through the actual transport, battle settlement,
// record point and nurse. Force only the battle outcome, not the recovery.
func TestTrainingDefeat(t *testing.T) {
	for _, tc := range []struct {
		name     string
		resident bool
		level    int
		budget   int
		pause    string
	}{
		{"player", false, 34, trainingClinicLimit, ""},
		{"hp-only", false, 34, 0, ""},
		{"resident", true, 34, 0, ""},
		{"resident-no-yield", true, 34, 0, "没有可用的低等级"},
		{"repeated", false, 34, trainingClinicLimit, "连续三次"},
		{"unconfirmed", false, 34, 0, "未授权"},
		{"insufficient", false, 34, 1, "战败回诊需"},
		{"other-record", false, 34, trainingClinicLimit, "记录点"},
		{"lowest", false, 3, trainingClinicLimit, "没有可用的低等级"},
		{"with-pet", false, 34, trainingClinicLimit, ""},
		{"escape", false, 34, trainingClinicLimit, ""},
		{"manual-pause", false, 34, trainingClinicLimit, ""},
		{"scripted", false, 34, trainingClinicLimit, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, game := trainingCampaignTestWorld(t)
			h := data.Hometowns[1]
			var id int
			if !tc.resident {
				c := newChar(t, db, "training-loss", h.Floor, h.X, h.Y)
				w.Enter(c, &fakeClient{})
				id = int(c.ID)
			}
			w.Do(func() {
				e := w.players[id]
				if tc.resident {
					e = contractTestResident(t, w, fishingVillage, 65, 58)
					prepareSharedAssistResident(w, e)
				}
				e.char.Hometown, e.char.Elder = 1, -1
				if tc.name == "other-record" {
					e.char.Hometown = 0
				}
				e.char.Level, e.char.Charm, e.char.Gold = tc.level, 100, 20000
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 100, 100, 100, 100
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.noenemy = 10000
				e.pets = &petBag{Ride: -1, Battle: -1}
				nurse := w.careNurse(w.fishingResidentCircuit())
				price := healerCost(e, nurse, true, false)
				if tc.name == "hp-only" {
					if price <= 0 || healerCost(e, nurse, true, true) <= price || e.char.MP < 1 {
						t.Error("expected separate paid HP and MP treatments")
						return
					}
					tc.budget = price
				}
				cmd := proto.AssistTaskControl{Action: "start", ID: trainingCampaignID, TrainGoals: []int{38, 0, 0, 0, 0, 0},
					ConfirmGold: tc.budget > 0, GoldLimit: tc.budget}
				if tc.name == "with-pet" {
					for _, o := range w.residentPetCatalogFor(&aiActorRoster{}).offers {
						if o.enemy == nil || o.template == stoneExperiencePet {
							continue
						}
						p := w.residentLevelOnePet(o.enemy, e.char.ID)
						if petMaxLevel(p) < 30 || p.EventPet || residentKeepsMarefia(p) {
							continue
						}
						p.Level = 25
						p.HP = w.petMaxHP(p)
						if w.petLoyalty(e, p) >= residentSafeBattleLoyalty {
							e.pets.Pets[1], cmd.TrainGoals[2] = p, 30
							break
						}
					}
					if e.pets.Pets[1] == nil {
						t.Error("missing eligible pet")
						return
					}
				}
				now, clock := w.now(), w.now
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				if tc.name == "resident" {
					// Start at the sea passage. The previous Abu bans expire
					// during the stay, making both lower floors available again.
					until := now.Add(20 * time.Minute)
					e.aiActor.resident.downGuard.blocked = map[int]time.Time{72: until, 78: until}
				}
				if tc.resident {
					if !w.startResidentSharedGoal(e, cmd, "练级", nil) {
						t.Error("resident dispatch rejected")
						return
					}
				} else if task, result := w.startAssistTask(e, cmd); task == nil {
					t.Error(result.Detail)
					return
				}
				task := e.assistTask
				tr := task.training
				goals := tr.destination.goals
				if goals == nil {
					t.Error("missing goals")
					return
				}
				targets, pets := goals.target, goals.pets
				advance := func(prev int) bool {
					for range 900 {
						if e.assistTask != task || task.state != "running" {
							break
						}
						now = now.Add(time.Second)
						e.stepTokens = StepBurst
						w.tickPlayerAssistTasks()
						area := game.Battle.AreaAt(e.floor, e.x, e.y)
						if area != nil && tr.area != 0 && tr.area == area.Index && tr.area != prev && !tr.clinic && task.state == "running" {
							return true
						}
					}
					return false
				}
				battle := func(win bool) bool {
					e.noenemy = 0
					w.startBattle(e, game.Battle.AreaAt(e.floor, e.x, e.y))
					e.noenemy = 10000
					ft := e.fight
					if ft == nil || e.trainingBattle(ft) != task {
						t.Error("missing native training battle", tr.area)
						return false
					}
					if win {
						if f := ft.b.F[ft.slot]; f.HP != f.MaxHP || f.HP <= 0 {
							t.Error("resumed without full health", f.HP, f.MaxHP)
						}
						w.endBattle(ft.room, 0)
					} else {
						ft.b.F[ft.slot].HP = 0
						if tc.name == "hp-only" {
							ft.b.F[ft.slot].MP = 0
						}
						w.endBattle(ft.room, 1)
					}
					return true
				}
				if !advance(0) {
					t.Error("did not reach first area", task.state, task.detail, e.floor)
					return
				}
				switch tc.name {
				case "escape", "manual-pause", "scripted":
					gold := e.char.Gold
					w.startBattle(e, game.Battle.AreaAt(e.floor, e.x, e.y))
					ft := e.fight
					if ft == nil {
						t.Error("missing control battle")
						return
					}
					wantState, escapes := "paused", 0
					switch tc.name {
					case "escape":
						ft.b.F[ft.slot].Escaped = true
						wantState, escapes = "running", 1
					case "manual-pause":
						w.pausePlayerAssistTaskFor(e, assistReasonUser, "手动暂停")
						ft.b.F[ft.slot].HP = 0
					case "scripted":
						ft.room.onEnd = func(string, []*entity) {}
						ft.b.F[ft.slot].HP = 0
					}
					w.endBattle(ft.room, 1)
					if task.state != wantState || tr.session.escapes != escapes || tr.session.losses != 0 ||
						tr.clinic || tr.avoid != 0 || tr.retreats != 0 || e.char.Gold != gold ||
						tc.name == "manual-pause" && (task.reason != assistReasonUser || task.detail != "手动暂停") {
						t.Error("unrelated battle triggered recovery", task.state, task.reason, tr.session)
					}
					return
				case "resident":
					if tr.area != 337 {
						t.Error("expected sea passage before expiry", tr.area)
						return
					}
					now = now.Add(20 * time.Minute)
				}
				entryGold := e.char.Gold
				for loss := 1; loss <= 3; loss++ {
					prev := tr.area
					if !battle(false) {
						return
					}
					if tr.session.losses != loss || tr.wins != 0 || !strings.Contains(task.detail, "战斗入账") {
						t.Error("unreported defeat", tr.session.losses, task.detail)
						return
					}
					arrived := advance(prev)
					if task.training != tr || tr.destination.goals != goals || goals.target != targets || goals.pets != pets ||
						pets[1] != nil && (e.pets.Battle != 1 || e.pets.Pets[1] != pets[1]) {
						t.Error("changed training target or pet")
						return
					}
					if tc.pause != "" && (tc.name != "repeated" || loss == 3) {
						visits := loss - 1
						if tc.name == "lowest" || tc.name == "resident-no-yield" {
							visits = 1
						}
						if tc.name == "resident-no-yield" {
							// At level 34 the natural choice is Abu 1F. Lower
							// stops fail the native training yield requirement.
							if prev != 72 || !w.trainingBase(e) || e.char.HP != -1 || tr.avoid != prev || tr.retreats != 1 {
								t.Error("unsafe resident fallback", prev, e.floor, tr.avoid, tr.retreats)
								return
							}
						}
						if arrived || task.state != "paused" || !strings.Contains(task.detail, tc.pause) ||
							!strings.Contains(task.detail, w.trainingReport(e, tr)) || tr.visits != visits || tr.session.fees != visits*price ||
							tr.session.freeVisits+tr.session.paidVisits != visits || e.char.Gold != entryGold-visits*price {
							t.Error("unsafe pause", task.detail, tr.visits, e.char.Gold, price)
						}
						return
					}
					hp, _ := w.maxHPMP(e)
					if !arrived || tr.retreats != loss || tr.visits != loss || tr.session.paidVisits != loss ||
						price <= 0 || tr.session.fees != loss*price || (e.char.HP != -1 && e.char.HP != hp) || tr.avoid != prev ||
						!tc.resident && (tr.budget != tc.budget-loss*price || e.char.Gold != entryGold-loss*price) {
						t.Error("recovery failed", task.detail, prev, tr.area, tr.visits, tr.session.fees, price, e.char.Gold)
						return
					}
					if tc.name == "hp-only" && (tr.budget != 0 || e.char.MP != 0) {
						t.Error("spent beyond HP consent or refilled MP", tr.budget, e.char.MP)
						return
					}
					var before, after int
					for _, s := range trainingTransportStops {
						if s.encounter == prev {
							before = s.level
						}
						if s.encounter == tr.area {
							after = s.level
						}
					}
					if after == 0 || after >= before {
						t.Error("expected lower zone", before, after)
						return
					}
					t.Logf("defeat %d, training area %d -> %d, fee %d, visits %d", loss, prev, tr.area, price, tr.visits)
					if tc.name != "repeated" {
						if !battle(true) || tr.wins != 1 || tr.retreats != 0 || !strings.Contains(w.trainingReport(e, tr), "1胜 0逃 1败 · 回诊1次") {
							t.Error("win did not reset streak", w.trainingReport(e, tr))
						}
						return
					}
				}
			})
		})
	}
}

// The cutoff must exclude the failed stop and every higher stop, even
// after a second loss. An encounter ID must identify just one cutoff.
func TestTrainingDefeatCutoff(t *testing.T) {
	seen := map[int]bool{}
	last := 0
	for _, stop := range trainingTransportStops {
		if stop.level <= last || stop.encounter <= 0 || seen[stop.encounter] {
			t.Fatal("invalid training order or duplicate encounter", last, stop)
		}
		last, seen[stop.encounter] = stop.level, true
	}
	w, db, _ := trainingCampaignTestWorld(t)
	h := data.Hometowns[1]
	c := newChar(t, db, "training-cutoff", h.Floor, h.X, h.Y)
	c.Level, c.Hometown, c.Elder = 34, 1, -1
	w.Enter(c, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		task, result := w.startAssistTask(e, proto.AssistTaskControl{ID: trainingCampaignID, TrainGoals: []int{38, 0, 0, 0, 0, 0}})
		if task == nil {
			t.Error(result.Detail)
			return
		}
		tr := task.training
		tr.avoid, tr.avoidLevel, tr.avoidUntil = 78, 34, now.Add(25*time.Minute)
		check := func(level, want int) {
			e.char.Level = level
			if got := w.trainingCampaignStop(e, tr.destination).encounter; got != want {
				t.Error("wrong stop", level, tr.avoidUntil.Sub(now), got, want)
			}
		}
		now = tr.avoidUntil.Add(-time.Nanosecond)
		check(34, 72)
		check(35, 337)
		now = tr.avoidUntil
		check(34, 337)
	})
}

// Ordinary practice also has a training cursor. It counts its wins but
// does not acquire the campaign's clinic authorization on a defeat.
func TestTrainingDefeatOrdinaryPractice(t *testing.T) {
	w, _, game := trainingCampaignTestWorld(t)
	w.Do(func() {
		e := contractTestResident(t, w, fishingVillage, 65, 58)
		prepareSharedAssistResident(w, e)
		w.placeOnFloor(e, 10001, 34, 17, e.dir)
		area := game.Battle.AreaAt(e.floor, e.x, e.y)
		if area == nil || area.Index != 72 {
			t.Error("missing practice area")
			return
		}
		tr := &playerAssistTraining{area: area.Index, destination: residentTrainingDestination{floor: e.floor, anchor: aiWaypoint{x: e.x, y: e.y}}}
		task := &playerAssistTask{state: "running", training: tr}
		e.assistTask = task
		for _, winner := range []int{0, 1} {
			w.startBattle(e, area)
			ft := e.fight
			if ft == nil || e.soloTraining() != nil || e.trainingBattle(ft) != nil {
				t.Error("expected non-campaign encounter")
				return
			}
			if winner == 1 {
				ft.b.F[ft.slot].HP = 0
			}
			w.endBattle(ft.room, winner)
			if tr.wins != 1 || tr.clinic || tr.retreats != 0 || tr.avoid != 0 || tr.session.losses != 0 {
				t.Error("ordinary practice acquired campaign state", tr.wins, tr.clinic, tr.retreats)
			}
		}
		if task.state != "paused" || task.reason != assistReasonBattleLost || task.detail != "任务战斗未完成，请整备后继续" {
			t.Error("ordinary loss changed", task.state, task.reason, task.detail)
		}
	})
}
