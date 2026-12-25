package world

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// A player born elsewhere can already be bound to the real fishing totem.
// The protocol directory and start command must honor that point, and changing
// encounter zones must return to it without consuming a feather or a clinic fee.
func TestTrioVillageFishingTotemProtocol(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	const totem = 5
	h, ok := game.Elders[totem]
	if !ok || h.Floor != 2000 || h.X != 65 || h.Y != 58 {
		t.Fatalf("wrong fishing record fixture: %v, mapped=%t", h, ok)
	}
	c := newChar(t, db, "trio-totem", h.Floor, h.X, h.Y)
	c.Hometown, c.Elder, c.SavePoints = 0, totem, 1<<totem
	c.Level, c.Charm, c.Sprite, c.Gold = 1, 100, 100080, 20000
	c.Vital, c.Str, c.Tgh, c.Dex = 100, 100, 100, 80
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var pair trainingPair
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
		pair = drawTrainingPair(t, w, e)
	})
	if t.Failed() {
		return
	}
	w.AssistCatalog(id)
	catalog, ok := find[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("missing protocol script directory")
	}
	found := false
	for _, entry := range catalog.Scripts {
		if entry.ID == trioTrainingID {
			found = true
			if entry.Reason != "" {
				t.Errorf("trio unavailable at the fishing totem: %s", entry.Reason)
			}
		}
	}
	if !found {
		t.Error("trio absent from protocol script directory")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "start", ID: trioTrainingID})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil || task.training == nil || task.training.pair != pair || task.state != "running" {
			t.Errorf("trio did not start with the original pair at the fishing totem: %v", cl.take())
			return
		}
		now, clock := w.now(), w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		step := func() {
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		arrive := func(encounter int) bool {
			for range 360 {
				if e.assistTask != task || task.state != "running" {
					return false
				}
				if task.training.area == encounter {
					return true
				}
				step()
			}
			return false
		}
		if !arrive(trainingTransportStops[0].encounter) {
			t.Errorf("did not reach first zone: %s", task.detail)
			return
		}
		// Simulate only the experience threshold; routing and warp are real.
		e.char.Level, pair.ride.Level, pair.battle.Level = 4, 4, 4
		returned := false
		for range 360 {
			if e.assistTask != task || task.state != "running" || task.training.area == trainingTransportStops[1].encounter {
				break
			}
			step()
			returned = returned || (e.floor == h.Floor && e.x == h.X && e.y == h.Y)
		}
		if !returned || task.training.area != trainingTransportStops[1].encounter {
			t.Errorf("did not reach second zone via the totem: returned=%t area=%d status=%s", returned, task.training.area, task.detail)
		}
		if e.char.Gold != 20000 || e.char.Elder != totem || task.training.pair != pair || w.selectedTrainingPair(e) != pair {
			t.Error("free recall changed money, bind point or the original pets")
		}
	})
}

func TestTrioVillageRecordConsentProtocol(t *testing.T) {
	for _, registered := range []bool{false, true} {
		name := "first_registration"
		if registered {
			name = "already_registered"
		}
		t.Run(name, func(t *testing.T) {
			w, db, game := trainingCampaignTestWorld(t)
			const totem, meat = 5, 1612
			var near data.Hometown
			w.Do(func() {
				n, _ := w.residentRecordPointTotem(fishingVillage)
				if n == nil {
					return
				}
				// Native SavePoint accepts a facing line within two tiles. The
				// original totem has no standable tile on the one-tile ring.
				for distance := 1; distance <= 2 && near.Floor == 0; distance++ {
					for _, delta := range [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {-1, -1}, {-1, 1}, {1, -1}, {1, 1}} {
						x, y := n.x+distance*delta[0], n.y+distance*delta[1]
						if _, warp := game.WarpAt(n.floor, x, y); !warp && game.Tiles.Walkable(game.Floors[n.floor], x, y) {
							near = data.Hometown{Floor: n.floor, X: x, Y: y}
							break
						}
					}
				}
			})
			if near.Floor != fishingVillage {
				t.Fatal("no tile within native dialogue distance of totem")
			}
			c := newChar(t, db, "trio-consent", near.Floor, near.X, near.Y)
			c.Hometown, c.Elder, c.Level, c.Gold = 0, -1, 1, 50000
			c.Charm, c.Sprite, c.Vital, c.Str, c.Tgh, c.Dex = 100, 100080, 100, 100, 100, 80
			if registered {
				c.SavePoints = 1 << totem
			}
			id := int(c.ID)
			cl := &fakeClient{}
			w.Enter(c, cl)
			var pair trainingPair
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
				pair = drawTrainingPair(t, w, e)
				if game.Items[meat] == nil || w.addItem(e.inv, w.newItem(game.Items[meat])) < 0 {
					t.Error("missing fixture meat")
				}
			})
			if t.Failed() {
				return
			}
			nextWindow := func() *proto.NpcWindow {
				t.Helper()
				w.Do(w.tickPlayerAssistTasks)
				for _, m := range cl.take() {
					if win, ok := m.(*proto.NpcWindow); ok && win.ID == 0 && win.Kind == "widemessage" {
						return win
					}
				}
				t.Fatal("missing fresh prerequisite confirmation")
				return nil
			}
			read := func(wantElder, wantMeat int) {
				t.Helper()
				w.Do(func() {
					e := w.players[id]
					if e.assistTask == nil || e.assistTask.training.pair != pair || e.char.Elder != wantElder || w.countItem(e, meat) != wantMeat || e.char.Gold != 50000 {
						t.Errorf("unexpected pair, record, fee or meat: elder=%d gold=%d meat=%d", e.char.Elder, e.char.Gold, w.countItem(e, meat))
					}
				})
			}
			w.AssistTaskControl(id, proto.AssistTaskControl{ID: trioTrainingID, Action: "start", ConfirmGold: true, GoldLimit: 10000})
			choice := nextWindow()
			read(-1, 1)
			w.NpcWindowReply(id, 0, choice.Seq, BtnYes, "")
			register := nextWindow()
			read(-1, 1) // Neither a clinic budget nor the first decision is a SavePoint authorisation.
			w.NpcWindowReply(id, 0, choice.Seq, BtnYes, "")
			read(-1, 1) // a stale confirmation does not answer the new window
			w.NpcWindowReply(id, 0, register.Seq, BtnYes, "")
			w.NpcWindowReply(id, 0, register.Seq, BtnYes, "")
			want := 0
			if registered {
				want = 1
			}
			read(totem, want)
		})
	}
}

func TestTrioVillagePaidReturnProtocol(t *testing.T) {
	w, db, game := trainingCampaignTestWorld(t)
	home := data.Hometowns[0]
	village := home.Floor - 6
	var arrival data.Hometown
	w.Do(func() {
		if door, ok := w.trainingDoor(home.Floor, village); ok {
			arrival = data.Hometown{Floor: door.ToFloor, X: door.ToX, Y: door.ToY}
		}
	})
	if arrival.Floor != village || game.Items[13042] == nil {
		t.Fatal("missing native village door or group feather fixture")
	}
	c := newChar(t, db, "trio-fare", arrival.Floor, arrival.X, arrival.Y)
	c.Hometown, c.Elder, c.Level, c.Gold = 0, -1, 1, 50000
	c.Charm, c.Sprite, c.Vital, c.Str, c.Tgh, c.Dex = 100, 100080, 100, 100, 100, 80
	id := int(c.ID)
	cl := &fakeClient{}
	w.Enter(c, cl)
	var pair trainingPair
	var fare residentSupplyPurchase
	var task *playerAssistTask
	var now time.Time
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		now, w.aiActors.nextTick = w.now(), w.now().Add(24*time.Hour)
		e := w.players[id]
		e.noenemy = 80
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets = &petBag{Ride: -1, Battle: -1}
		pair = drawTrainingPair(t, w, e)
		// Find the quote using the baseline selector. It is an original
		// group feather, which the native warp accepts only here while solo.
		fare = w.playerFeatherOfferAt(e, village, fishingVillage)
	})
	if t.Failed() || fare.shop == nil || fare.good.price != 7500 {
		t.Fatalf("native fare fixture: %v", fare)
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: trioTrainingID, Action: "start", ConfirmGold: true, GoldLimit: 10000})
	w.Do(func() { task = w.players[id].assistTask })
	if task == nil {
		t.Fatal("outer-village protocol start did not start the same campaign")
	}
	waitForWindow := func() *proto.NpcWindow {
		t.Helper()
		var result *proto.NpcWindow
		w.Do(func() {
			clock := w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			for range 320 {
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
				for _, m := range cl.take() {
					if win, ok := m.(*proto.NpcWindow); ok && win.ID == 0 && win.Kind == "widemessage" {
						result = win
						return
					}
				}
				if task.state != "running" {
					break
				}
			}
			if result == nil {
				t.Errorf("missing respective confirmation: %s", task.detail)
			}
		})
		if result == nil {
			t.FailNow()
		}
		return result
	}
	balance := func(want int, landed bool) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if e.assistTask != task || task.training.pair != pair || w.selectedTrainingPair(e) != pair ||
				task.training.budget != 10000 || e.char.Gold != want || task.training.village.spent != 50000-want ||
				e.char.Elder != -1 || w.elderPos(e) != home || w.countItem(e, fare.good.def.ID) != 0 || landed != (e.floor == fishingVillage) {
				t.Errorf("paid return changed budget/formation/record or fare: floor=%d gold=%d clinic=%d elder=%d feathers=%d", e.floor, e.char.Gold, task.training.budget, e.char.Elder, w.countItem(e, fare.good.def.ID))
			}
		})
	}
	choice := waitForWindow()
	w.NpcWindowReply(id, 0, choice.Seq, BtnNo, "") // retaining the old record is not a purchase
	first := waitForWindow()
	balance(50000, false)
	w.NpcWindowReply(id, 0, first.Seq, BtnYes, "")
	w.NpcWindowReply(id, 0, first.Seq, BtnYes, "")
	balance(42500, true)
	arrive := func(index int) {
		t.Helper()
		w.Do(func() {
			clock := w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			e := w.players[id]
			stop, ok := w.trainingTransportLanding(trainingTransportStops[index])
			if !ok {
				t.Errorf("test route has no landing for stop %d", index)
				return
			}
			for range 360 {
				if e.assistTask != task || task.state != "running" || e.window != nil {
					break
				}
				if task.training.area == stop.encounter && w.game.Battle.AreaAt(e.floor, e.x, e.y) == w.trainingTransportArea(stop) {
					return
				}
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
			}
			t.Errorf("did not resume in training area %d (map=%d): %s", stop.encounter, e.floor, task.detail)
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	arrive(0)
	latest := first
	for _, index := range []int{1, 2} {
		var returned bool
		w.Do(func() {
			e := w.players[id]
			clock := w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			// Synthesize XP thresholds only. Real ticks must recall to the
			// native record, walk to the shop, and take the training transport.
			level := trainingTransportStops[index].level
			e.char.Level, pair.ride.Level, pair.battle.Level = level, level, level
			for range 16 {
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
				if e.floor == home.Floor && e.x == home.X && e.y == home.Y {
					returned = true
					break
				}
			}
		})
		if !returned {
			t.Fatalf("leg %d did not recall to the old native record", index)
		}
		quote := waitForWindow()
		if quote.Seq == latest.Seq || !strings.Contains(quote.Text, "7500 石币") {
			t.Fatalf("leg %d missing fresh fare: %v", index, quote)
		}
		gold := 50000 - index*fare.good.price
		w.NpcWindowReply(id, 0, latest.Seq, BtnYes, "") // an old payment cannot answer the next visit
		balance(gold, false)
		w.NpcWindowReply(id, 0, quote.Seq, BtnYes, "")
		w.NpcWindowReply(id, 0, quote.Seq, BtnYes, "")
		balance(gold-fare.good.price, true)
		arrive(index)
		latest = quote
	}
}

// No fixture map is required to prove a clinic-only resident cannot enter
// either choice or flight, even before an available ticket could be used.
func TestTrioVillageResidentClinicCannotPayTravel(t *testing.T) {
	for _, leg := range []string{"choice", "flight", "commit"} {
		t.Run(leg, func(t *testing.T) {
			clinic := proto.AssistTaskControl{ID: trioTrainingID, ConfirmGold: true, GoldLimit: 10000}
			task := &playerAssistTask{state: "running", start: clinic, training: &playerAssistTraining{
				destination: residentTrainingDestination{campaign: true, petPair: true, trio: true}, budget: clinic.GoldLimit,
			}}
			e := &entity{id: 1, floor: 1000, assistTask: task, client: nopClient{}, inv: &inventory{}, char: store.Character{Gold: 50000, Elder: -1}}
			e.aiActor = &aiActorProfile{resident: &aiResident{circuit: &samugirCircuit}}
			e.aiActor.resident.sharedAssist = &residentSharedAssist{entity: e, task: task, id: trioTrainingID}
			w := &World{players: map[int]*entity{e.id: e}, now: time.Now}
			ticket := &Item{ID: 13042}
			e.inv[data.EquipSlots] = ticket
			if budget := w.trioTravelBudget(e, task); budget != 0 {
				t.Fatalf("clinic approval became a travel budget of %d", budget)
			}
			switch leg {
			case "choice":
				w.trioVillageChoice(e, task)
			case "flight":
				task.training.village.mode = trioVillageKeep
				w.trioVillageFlight(e, task, returnHomeAllowed)
			case "commit":
				w.commitTrioVillageFlight(e, task, trioVillagePrompt{action: trioFly, item: ticket})
			}
			if task.state != "paused" || task.reason != assistReasonConfirmation || e.char.Gold != 50000 ||
				task.training.budget != clinic.GoldLimit || e.char.Elder != -1 || e.floor != 1000 || e.inv[data.EquipSlots] != ticket || e.window != nil {
				t.Fatalf("clinic-only task did not pause without effects: %s %s gold=%d floor=%d", task.state, task.reason, e.char.Gold, e.floor)
			}
		})
	}
}

func TestTrioVillageEightStartFloorsAdmission(t *testing.T) {
	w, db, _ := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
	})
	if t.Failed() {
		return
	}
	for i, home := range data.Hometowns {
		for _, indoors := range []bool{false, true} {
			name := fmt.Sprintf("village-%d-indoors-%t", i, indoors)
			t.Run(name, func(t *testing.T) {
				at := home
				if !indoors {
					w.Do(func() {
						if door, ok := w.trainingDoor(home.Floor, home.Floor-6); ok {
							at = data.Hometown{Floor: door.ToFloor, X: door.ToX, Y: door.ToY}
						}
					})
					if at.Floor != home.Floor-6 {
						t.Fatal("missing native exit")
					}
				}
				cl := &fakeClient{}
				c := newChar(t, db, name, at.Floor, at.X, at.Y)
				c.Hometown, c.Elder, c.Level = (i+1)%len(data.Hometowns), -1, 1 // deliberately not the village occupied
				c.Charm, c.Sprite, c.Vital, c.Str, c.Tgh, c.Dex = 100, 100080, 100, 100, 100, 80
				id := int(c.ID)
				w.Enter(c, cl)
				defer func() { <-w.Leave(id, cl) }()
				var pair trainingPair
				w.Do(func() {
					e := w.players[id]
					e.noenemy = 80
					e.char.HP, e.char.MP = w.maxHPMP(e)
					e.pets = &petBag{Ride: -1, Battle: -1}
					pair = drawTrainingPair(t, w, e)
				})
				if t.Failed() {
					return
				}
				w.AssistCatalog(id)
				catalog, _ := find[*proto.AssistCatalog](cl.take())
				if catalog == nil || !slices.ContainsFunc(catalog.Scripts, func(s proto.AssistScript) bool { return s.ID == trioTrainingID && s.Reason == "" }) {
					t.Errorf("trio unavailable at %d with unrelated record", at.Floor)
				}
				w.AssistTaskControl(id, proto.AssistTaskControl{ID: trioTrainingID, Action: "start"})
				w.Do(func() {
					e := w.players[id]
					if e.assistTask == nil || e.assistTask.training.pair != pair || e.char.Elder != -1 || e.char.Gold != c.Gold {
						t.Errorf("protocol start did not preserve assets/formation at %d", at.Floor)
					}
				})
			})
		}
	}
}
