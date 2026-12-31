package world

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestHumanFishingCampaignFieldRecovery(t *testing.T) {
	w, db, g := trainingCampaignTestWorld(t)
	stop := trainingTransportStops[3] // Abu floor 1, level 16–24.
	const cash, allowance = 6000, 1500
	const spiritID, bottleID, otherBottleID, magicID = 990001, 990002, 990003, 990004
	const bag = data.EquipSlots
	feather := g.Items[13062]
	if feather == nil {
		t.Fatal("missing native village feather")
	}
	spirit := &data.ItemDef{ID: spiritID, Type: data.ItemNecklace, MagicID: magicID, MagicMP: 20}
	bottle := &data.ItemDef{ID: bottleID, Type: data.ItemOther, Name: "指定测试气瓶", UseFunc: "ITEM_useRecovery", Argument: "气60"}
	otherBottle := &data.ItemDef{ID: otherBottleID, Type: data.ItemOther, Name: "气力回复药", UseFunc: "ITEM_useRecovery", Argument: "气60"}
	w.Do(func() {
		w.Rules.EncounterRate = 1
		g.Items[spiritID], g.Items[bottleID], g.Items[otherBottleID] = spirit, bottle, otherBottle
		g.Battle.Magics[magicID] = &data.Magic{ID: magicID, Func: "MAGIC_OtherRecovery", Field: 2}
	})
	for i, tc := range []struct {
		name, script, role, want string
		hp, mp, heal             int
		med, magic, paid, hold   bool
		delayed, early           bool
	}{
		{"default band", trainingCampaignID, "owner", "pause", 80, 100, 35, false, true, true, false, false, false},
		{"partial in default band", trainingCampaignID, "owner", "pause", 60, 100, 18, false, true, true, false, false, false},
		{"specified bottle then spirit", trainingCampaignID, "owner", "fight", 60, 0, 35, true, true, true, false, false, false},
		{"no consent needed for configured field care", trainingCampaignID, "owner", "fight", 60, 0, 35, true, true, false, false, false, false},
		{"explicit resume and repeated recovery", trainingCampaignID, "owner", "fight", 56, 100, 19, false, true, true, true, false, false},
		{"other campaign uses battle pet", "fishing-training-zone-72", "battle", "fight", 60, 100, 35, false, true, true, false, false, false},
		{"ride uses its own threshold", trainingCampaignID, "ride", "fight", 60, 100, 35, false, true, true, false, false, false},
		{"temporary no-repeat delay", trainingCampaignID, "owner", "fight", 60, 100, 35, false, true, true, false, true, false},
		{"necessary visit when disabled", trainingCampaignID, "owner", "clinic", 60, 100, 35, false, false, true, false, false, false},
		{"necessary visit when selected bottle is missing", trainingCampaignID, "owner", "clinic", 60, 0, 35, false, true, true, false, false, false},
		{"no fee or battle without authorization and supplies", trainingCampaignID, "owner", "pause", 60, 0, 35, false, true, false, false, false, false},
		{"approved from default band", trainingCampaignID, "owner", "fight", 80, 100, 35, false, true, true, false, false, true},
		{"approved dead zone uses exact bottle", trainingCampaignID, "owner", "fight", 50, 31, 45, true, true, true, false, false, true},
		{"declined dead zone stays put", trainingCampaignID, "owner", "pause", 50, 31, 45, true, true, true, false, false, false},
		{"approved battle pet", "fishing-training-zone-72", "battle", "fight", 80, 100, 35, false, true, true, false, false, true},
		{"approved riding pet", trainingCampaignID, "ride", "fight", 80, 100, 35, false, true, true, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := newChar(t, db, "training-recovery-"+strconv.Itoa(i), stop.floor, stop.x, stop.y)
			c.Hometown, c.Elder, c.Level, c.Vital, c.Charm, c.Gold = 1, -1, 20, 80, 100, cash
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			t.Cleanup(func() { <-w.Leave(id, cl) })
			petSlot := -1
			if tc.role != "owner" {
				petSlot = givePet(t, w, id, petByTemp(t, g, 193), 20)
				w.Do(func() { w.players[id].pets.Pets[petSlot].VariableAI = 10000 })
				if tc.role == "ride" {
					w.PetRide(id, petSlot)
				} else {
					w.PetState(id, petSlot, "battle")
				}
			}
			var key string
			w.Do(func() {
				e := w.players[id]
				e.char.HP, e.char.MP = -1, tc.mp
				maxHP, _ := w.maxHPMP(e)
				if petSlot >= 0 {
					if tc.role == "ride" && e.pets.Ride != petSlot || tc.role == "battle" && e.pets.Battle != petSlot {
						t.Error("the native command did not select the requested pet")
						return
					}
					pet := w.petAt(e, petSlot)
					maxHP = w.petMaxHP(pet)
					pet.HP = tc.hp * maxHP / 100
				} else {
					e.char.HP = tc.hp * maxHP / 100
				}
				g.Battle.Magics[magicID].Option = strconv.Itoa(maxHP * tc.heal / 100)
				e.inv[data.EquipSlot(spirit.Type)] = w.newItem(spirit)
				e.inv[bag], e.inv[bag+1], e.inv[bag+2] = w.newItem(otherBottle), w.newItem(bottle), w.newItem(feather)
				key = fieldMedicineKey(e.inv[bag+1], bottle, false)
				if !tc.med {
					e.inv[bag+1] = nil
				}
			})
			if t.Failed() {
				return
			}
			cfg := proto.AssistConfig{StwField: true, StwMP: 30, KeepMP: 25, HealHP: 65, PetHP: 70, SeparateRideHP: true, RideHP: 70, Spirits: tc.magic}
			if tc.med || tc.want == "clinic" && tc.magic {
				cfg.FieldMPKey = key
			}
			if tc.hold {
				cfg.PauseEncounterHP, cfg.ResumeEncounterHP = 65, 85
			}
			w.ConfigureAssist(id, cfg)
			cmd := proto.AssistTaskControl{ID: tc.script, Action: "start", ConfirmGold: tc.paid, GoldLimit: allowance, EarlyFieldRecovery: tc.early}
			if tc.early {
				cmd.EarlyFieldRecoveryID = catalogTrainingEarlyID(t, w, id, cl, tc.script)
			}
			w.AssistTaskControl(id, cmd)
			w.Do(func() {
				e := w.players[id]
				task := e.assistTask
				if task == nil || task.training == nil || task.state != "running" {
					t.Errorf("start rejected: %+v", cl.take())
					return
				}
				clock := w.now
				now := clock()
				w.now = func() time.Time { return now }
				defer func() { w.now = clock }()
				if tc.delayed {
					w.allowStwRecovery(e, nil, 0, e.char.HP)
					w.advanceAssistTask(e, task)
					if e.floor != stop.floor || task.training.clinic || e.char.MP != tc.mp {
						t.Error("a temporary delay should neither treat nor start a clinic trip")
						return
					}
				}
				beforeSpell := e.char.MP
				if tc.med && (tc.mp < 30 || tc.early) {
					hp := e.char.HP
					w.advanceAssistTask(e, task)
					if e.inv[bag+1] != nil || e.inv[bag] == nil || e.char.MP < 30 || e.char.HP != hp || task.training.clinic {
						t.Errorf("first action must only use the specified bottle: HP %d→%d, MP=%d, clinic=%t", hp, e.char.HP, e.char.MP, task.training.clinic)
						return
					}
					beforeSpell = e.char.MP
				}
				for range 500 {
					if e.fight != nil || task.state != "running" || task.training.visits > 0 {
						break
					}
					now = now.Add(time.Second)
					e.stepTokens = 2
					w.advanceAssistTask(e, task)
				}
				t.Logf("HP=%d MP=%d floor=%d battle=%t gold=%d→%d fees=%d visits=%d", e.char.HP, e.char.MP, e.floor, e.fight != nil, cash, e.char.Gold, task.training.session.fees, task.training.visits)
				switch tc.want {
				case "fight":
					castCost := 20
					if tc.hold {
						castCost = 40
					}
					if e.fight == nil || e.fight.room.practiceArea == nil || e.fight.room.practiceArea.Index != stop.encounter ||
						w.belowEncounterHP(e, 85) || beforeSpell-e.char.MP != castCost {
						t.Error("field recovery did not reach the safety line and start the next native battle")
					}
				case "pause":
					if task.state != "paused" || e.fight != nil || tc.paid && (task.resume.encounterHP != 85 || !strings.Contains(task.detail, "原地暂停")) {
						t.Errorf("expected safe field pause, got %s: %s", task.state, task.detail)
					}
					if tc.name == "declined dead zone stays put" && (e.char.MP != 31 || e.inv[bag+1] == nil || !strings.Contains(task.detail, "保留25%")) {
						t.Error("declined early recovery expended a supply, cast a spirit, or omitted the reason")
					}
				case "clinic":
					fee := cash - e.char.Gold
					if e.floor != fishingClinic || fee <= 0 || fee > allowance || task.training.budget != allowance-fee || task.training.session.fees != fee || task.training.visits != 1 || w.belowEncounterHP(e, 85) {
						t.Errorf("necessary clinic visit did not heal and charge exactly once (state %s: %s)", task.state, task.detail)
					}
				}
				if tc.want != "clinic" && (e.char.Gold != cash || e.floor != stop.floor || task.training.clinic || task.training.visits != 0 || task.training.session.fees != 0) {
					t.Error("local recovery or a safe pause must not return to the village or spend clinic fees")
				}
				if tc.name == "default band" && e.char.MP != tc.mp || tc.name == "partial in default band" && e.char.MP != tc.mp-20 {
					t.Error("healing did not respect the saved trigger")
				}
				if e.inv[bag] == nil || e.inv[bag+2] == nil {
					t.Error("the unrelated bottle and village feather must not be consumed")
				}
			})
		})
	}
	if w.Panics() != 0 {
		t.Fatal("human training tick panicked")
	}
}

func TestHumanTrainingEncounterCareDoesNotEnableDisabledRoles(t *testing.T) {
	for _, policy := range []fieldRecovery{
		{healHP: 65, petHP: 0, rideHP: 70, separateRideHP: true, resumeAt: 85},
		{healHP: 0, petHP: 70, rideHP: 0, separateRideHP: true, resumeAt: 85},
		{healHP: 65, petHP: 70, rideHP: 0, separateRideHP: false, resumeAt: 85},
	} {
		p := encounterCareGoals(policy, true)
		want := func(trigger int) int {
			if trigger == 0 {
				return 0
			}
			return max(trigger, policy.resumeAt)
		}
		if p.healHP != want(policy.healHP) || p.petHP != want(policy.petHP) || p.mountThreshold() != want(policy.mountThreshold()) {
			t.Errorf("encounter resume switched a disabled role on: saved %+v, effective %+v", policy, p)
		}
	}
}
