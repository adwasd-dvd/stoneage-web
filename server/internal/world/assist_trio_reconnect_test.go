package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// #502: distinguish two same-species pets across serialization and check the
// actual first battle receipt after restoring the original formation.
func TestTrioSwapReconnect(t *testing.T) {
	for _, mode := range []string{"direct", "reload_original", "reload_substitute", "reload_mount"} {
		t.Run(mode, func(t *testing.T) {
			w, db, _ := trainingCampaignTestWorld(t)
			account, err := db.CreateAccount(t.Context(), "trio-swap", "pw", "")
			if err != nil {
				t.Fatal(err)
			}
			c, err := db.CreateCharacter(t.Context(), store.Character{
				AccountID: account.ID, Name: "trio-swap", Floor: 100, X: 145, Y: 632,
				Hometown: 1, Level: 1, Charm: 100, Sprite: 100080, Vital: 100, Str: 100, Tgh: 100, Dex: 80,
			})
			if err != nil {
				t.Fatal(err)
			}
			var before [3]int
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				e := w.players[id]
				e.noenemy = 80
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets = &petBag{Ride: -1, Battle: -1}
				pair := drawTrainingPair(t, w, e)
				if pair.battle == nil {
					return
				}
				pair.ride.FreeName = "mount"
				pair.battle.FreeName = "original"
				alt := *pair.battle
				alt.FreeName = "substitute"
				e.pets.Pets[2] = &alt
				for i := range before {
					before[i] = e.pets.Pets[i].Exp
				}
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: trioTrainingID, ConfirmGold: true, GoldLimit: 170})
			w.PetState(id, 2, "battle")
			w.Do(func() {
				e := w.players[id]
				task := e.assistTask
				if task == nil || task.training == nil || task.training.pair.battle != e.pets.Pets[1] || e.pets.Battle != 2 {
					t.Error("invalid start or swap")
					return
				}
				w.tickPlayerAssistTasks()
				if task.state != "paused" || e.fight != nil {
					t.Error("swap did not pause", task.state)
				}
			})
			if t.Failed() {
				return
			}
			if mode == "direct" {
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
				w.Do(func() {
					e := w.players[id]
					w.tickPlayerAssistTasks()
					if e.assistTask == nil || e.assistTask.state != "paused" || e.fight != nil || e.assistTask.training.pair.battle != e.pets.Pets[1] {
						t.Error("direct resume accepted substitute")
						return
					}
					t.Log("direct: substitute blocked before encounter")
				})
				if t.Failed() {
					return
				}
				w.PetState(id, 1, "battle")
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
			} else {
				reload := func() {
					t.Helper()
					<-w.Leave(id, cl)
					saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
					if err != nil {
						t.Fatal(err)
					}
					cl = &fakeClient{}
					w.Enter(saved, cl)
					offer := waitAssistCheckpointOffer(t, w, cl)
					if offer == nil || offer.State != "checkpoint" || offer.ID != trioTrainingID {
						t.Fatal("missing checkpoint")
					}
					w.Do(func() {
						e := w.players[id]
						if e.assistTask != nil || e.pets.Ride != 0 || e.pets.Battle != 2 || e.assistOffer.Assist.Command.GoldLimit != 170 {
							t.Error("unexpected login formation or auto-resume")
						}
						e.noenemy = 80
					})
				}
				reload()
				if t.Failed() {
					return
				}
				if mode == "reload_mount" {
					w.PetState(id, 1, "battle")
					w.Do(func() {
						e := w.players[id]
						// Even a byte-identical replacement after login is a different pet.
						other := *e.pets.Pets[0]
						e.pets.Pets[0] = &other
					})
				}
				if mode != "reload_original" {
					w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
					w.Do(func() {
						e := w.players[id]
						w.tickPlayerAssistTasks()
						if e.assistTask != nil || e.fight != nil || e.assistOffer == nil || e.assistOffer.Assist.Command.GoldLimit != 170 {
							t.Error("accepted replacement or lost checkpoint")
							return
						}
						if mode == "reload_mount" {
							e.pets.Pets[0] = e.assistOffer.Assist.boundPair.ride
						}
					})
					if t.Failed() {
						return
					}
					if status := waitAssistCheckpointOffer(t, w, cl); status == nil || status.State != "checkpoint" || !strings.Contains(status.Detail, "恢复原骑宠和战宠") {
						t.Fatal("missing formation prompt")
					}
					if mode == "reload_substitute" {
						reload() // refusing a replacement must survive another disconnect
					}
				}
				if mode != "reload_mount" {
					w.PetState(id, 1, "battle")
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume_checkpoint"})
			}
			w.Do(func() {
				e := w.players[id]
				task := e.assistTask
				if task == nil || task.training == nil {
					d, _ := w.playerTrainingDestination(trioTrainingID)
					t.Log("preflight", w.playerTrainingBlock(e, d))
					for _, msg := range cl.take() {
						if m, ok := msg.(*proto.AssistTaskStatus); ok {
							t.Log("status", m.State, m.Detail)
						}
					}
					t.Error("resume refused")
					return
				}
				if (mode != "direct") != (task.resumed != nil) || task.training.budget != 170 {
					t.Error("wrong resume path")
					return
				}
				pair := task.training.pair
				for slot, name := range []string{"mount", "original", "substitute"} {
					p := e.pets.Pets[slot]
					if p == nil || p.FreeName != name || p.Level != 1 || p.Exp != before[slot] {
						t.Errorf("unexpected starting pet %d", slot)
						return
					}
				}
				if pair.ride != e.pets.Pets[0] {
					t.Error("mount changed")
					return
				}
				now, clock := w.now(), w.now
				defer func() { w.now = clock }()
				w.now = func() time.Time { return now }
				cl.take()
				e.noenemy = 0
				fought := -1
				for range 300 {
					now = now.Add(time.Second)
					if task.state != "running" {
						t.Errorf("interrupted before settlement: %s %s", task.state, task.detail)
						return
					}
					if e.fight == nil {
						w.tickPlayerAssistTasks()
						continue
					}
					f := e.fight
					if fought < 0 {
						fought = f.pet
					}
					if f.pet != fought || fought != 1 || !f.b.F[f.slot+5].Alive() {
						t.Error("unexpected battle pet")
						return
					}
					for _, foe := range f.b.F[battle.SideOffset:] {
						if foe.Alive() {
							f.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
							f.petCmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
							w.tryResolve(f.room)
							break
						}
					}
					if e.fight != nil {
						continue
					}
					for _, msg := range cl.take() {
						res, ok := msg.(*proto.BattleEnd)
						if !ok {
							continue
						}
						var xp [3]int
						for _, p := range res.Pets {
							if p.Slot >= 0 && p.Slot < len(xp) {
								xp[p.Slot] += p.Exp
							}
						}
						t.Logf("bound=%s active=%s result=%s XP(mount,original,substitute)=%v", pair.battle.FreeName, e.pets.Pets[fought].FreeName, res.Result, xp)
						if res.Result != "win" || xp[1] <= 0 || xp[2] != 0 || task.training.session.xp[2] != int64(xp[1]) {
							t.Error("first battle did not establish XP recipient")
						}
						for i, gain := range xp {
							p := e.pets.Pets[i]
							delta := p.Exp - before[i]
							for lv := 1; lv < p.Level; lv++ {
								delta += w.game.Battle.NextLevelExp(lv)
							}
							if delta != gain {
								t.Errorf("stored XP disagrees at slot %d", i)
							}
						}
						if pair.battle != e.pets.Pets[1] || fought != 1 {
							t.Error("original battle pet replaced on resume")
						}
						return
					}
					t.Error("missing battle receipt")
					return
				}
				t.Error("no complete encounter")
			})
		})
	}
}

// Both legacy records and a stale slot must fail before startup, even with
// a valid-looking formation and an otherwise usable checkpoint.
func TestTrainingPairCheckpointInvalid(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	c := newChar(t, db, "pair-missing", 100, 145, 632)
	c.Hometown, c.Level, c.Charm, c.Sprite = 1, 140, 100, 100080
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		e := w.players[id]
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair := drawTrainingPair(t, w, e)
		if pair.battle == nil {
			return
		}
		saved := pair.checkpoint(e.pets)
		if saved == nil {
			t.Error("missing pair snapshot")
			return
		}
		other := *pair.battle
		other.Exp++
		e.pets.Pets[1] = &other
		if pair.checkpoint(e.pets) != nil {
			t.Error("recorded a pet no longer carried")
		}
		for _, proof := range []*trainingPairCheckpoint{nil, saved} {
			cp := w.newScriptCheckpoint(e, petTrainingID, "双宠练级", 1)
			cp.Assist = &assistTaskResume{Command: proto.AssistTaskControl{Action: "start", ID: petTrainingID}, TrainingStep: -1, Pair: proof}
			w.presentLoginCheckpoint(e, cp)
			cl.take()
			w.resumeAssistCheckpoint(e)
			found := false
			for _, msg := range cl.take() {
				if s, ok := msg.(*proto.AssistTaskStatus); ok && s.State == "stopped" && strings.Contains(s.Detail, "重新选择") {
					found = true
				}
			}
			if !found || e.assistTask != nil || e.assistOffer != nil || e.fight != nil {
				t.Error("did not require a fresh selection")
				return
			}
		}
	})
}

// The formation is selected before leaving battle. The saved HP and the
// checkpoint must agree even when logging out settles a fall or knockout.
func TestTrioBattleLogout(t *testing.T) {
	for _, mode := range []string{"battle_hit", "ride_hit", "knockout", "fall", "pending_offer"} {
		t.Run(mode, func(t *testing.T) {
			w, db, _ := trainingCampaignTestWorld(t)
			a, err := db.CreateAccount(t.Context(), "pair-logout", "pw", "")
			if err != nil {
				t.Fatal(err)
			}
			c, err := db.CreateCharacter(t.Context(), store.Character{
				AccountID: a.ID, Name: "pair-logout", Floor: 100, X: 145, Y: 632, Hometown: 1, Level: 1, Charm: 100, Sprite: 100080, Vital: 100, Str: 100, Tgh: 100, Dex: 80,
			})
			if err != nil {
				t.Fatal(err)
			}
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.aiActors.nextTick = w.now().Add(time.Hour)
				e := w.players[id]
				e.noenemy = 80
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.pets = &petBag{Ride: -1, Battle: -1}
				pair := drawTrainingPair(t, w, e)
				if pair.battle == nil {
					return
				}
				pair.battle.FreeName = "original"
				alt := *pair.battle
				alt.FreeName = "other"
				e.pets.Pets[2] = &alt
				e.char.Pets = e.pets.String()
			})
			if t.Failed() {
				return
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: trioTrainingID, ConfirmGold: true, GoldLimit: 170})
			reconnect := func() {
				t.Helper()
				<-w.Leave(id, cl)
				saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
				if err != nil {
					t.Fatal(err)
				}
				cl = &fakeClient{}
				w.Enter(saved, cl)
				if offer := waitAssistCheckpointOffer(t, w, cl); offer == nil || offer.ID != trioTrainingID || offer.State != "checkpoint" {
					t.Fatal("no offer")
				}
			}
			if mode == "pending_offer" {
				reconnect()
			}
			var rideHP, battleHP int
			w.Do(func() {
				e := w.players[id]
				w.startBattleWith(e, []*battle.Fighter{{Slot: battle.EnemySlot(0), HP: 1000, MaxHP: 1000}}, nil, nil)
				ft := e.fight
				if ft == nil || ft.pet != 1 || ft.b.F[ft.slot].Ride == nil || ft.b.F[ft.slot+5] == nil {
					t.Error("missing original formation")
					return
				}
				m, p := ft.b.F[ft.slot].Ride, ft.b.F[ft.slot+5]
				switch mode {
				case "ride_hit":
					m.HP--
				case "knockout":
					p.HP = 0
				case "fall":
					m.HP, m.Fell = 0, true
				default:
					p.HP--
				}
				rideHP, battleHP = max(1, m.HP), max(1, p.HP)
			})
			if t.Failed() {
				return
			}
			reconnect()
			w.Do(func() {
				e := w.players[id]
				if e.pets.Pets[0].HP != rideHP || e.pets.Pets[1].HP != battleHP {
					t.Error("incorrect HP settlement")
				}
				original := trainingPair{e.pets.Pets[0], e.pets.Pets[1]}
				if e.assistOffer.Assist.boundPair != original || original.battle.FreeName != "original" {
					t.Error("lost original pair after settlement")
					return
				}
				if mode == "fall" {
					if e.pets.Ride != -1 {
						t.Error("mount fall did not persist")
					}
				} else if !w.requestPetState(e, 2, "battle") {
					t.Error("cannot select replacement")
					return
				}
				w.resumeAssistCheckpoint(e)
				if e.assistTask != nil || e.assistOffer == nil || e.assistOffer.Assist.boundPair != original {
					t.Error("accepted missing or substitute pet, or lost offer")
					return
				}
				if mode == "fall" || mode == "knockout" {
					return
				}
				if !w.requestPetState(e, 1, "battle") {
					t.Error("cannot restore original")
					return
				}
				w.resumeAssistCheckpoint(e)
				if e.assistTask == nil || e.assistTask.training == nil || e.assistTask.training.pair != original || e.assistTask.training.budget != 170 {
					t.Error("cannot resume original pair or budget")
				}
			})
		})
	}
}
