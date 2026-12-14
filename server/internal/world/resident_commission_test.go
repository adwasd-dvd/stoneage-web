package world

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"strings"
	"testing"
	"time"
)

func TestResidentCaptureAgreement(t *testing.T) {
	w, db, _ := setup(t)
	player, _ := petOwner(t, w, db, "collector", 10, 60)
	actor, _ := petOwner(t, w, db, "fisher", 10, 60)
	w.Do(func() {
		p, a := w.players[int(player.ID)], w.players[int(actor.ID)]
		a.aiActor = &aiActorProfile{key: "test:fisher"}
		defer func() { a.aiActor = nil }()
		a.x, a.y = p.x, p.y+1
		p.fs &^= fsCard
		var chat nearbyResidentConversation
		for _, step := range [][2]string{{"帮我抓一只乌力", "250石币"}, {"便宜点", "200石币"}, {"成交", "交换名片开关关着"}} {
			if msg := w.residentCommissionReply(p, a, &chat, step[0]); !strings.Contains(msg, step[1]) {
				t.Errorf("reply to %s: %s", step[0], msg)
			}
		}
		c, err := db.ActiveCommission(t.Context(), a.aiActor.key)
		if err != nil || c.Player != player.ID || c.Gold != 200 || c.Target != 1 || c.State != "accepted" {
			t.Errorf("wrong terms: %+v %v", c, err)
		}
		if msg := w.residentCommissionReply(p, a, &chat, "成交"); msg != "" {
			t.Errorf("consumed quote accepted twice: %s", msg)
		}
		if msg := w.residentCommissionReply(a, a, &chat, "取消委托"); !strings.Contains(msg, "没有你的委托") {
			t.Error(msg)
		}
		if msg := w.residentCommissionReply(p, a, &chat, "查询委托"); !strings.Contains(msg, "进行") {
			t.Error(msg)
		}
		if msg := w.residentCommissionReply(p, a, &chat, "取消委托"); !strings.Contains(msg, "取消了") {
			t.Error(msg)
		}
		if active, err := db.ActiveCommission(t.Context(), a.aiActor.key); err != nil || active.ID != 0 {
			t.Errorf("after cancellation: %+v %v", active, err)
		}

	})
}

type commissionCancelStore struct {
	store.Store
	order store.Commission
	err   error
}

func (s commissionCancelStore) ActiveCommission(context.Context, string) (store.Commission, error) {
	return s.order, nil
}

func (s commissionCancelStore) AdvanceCommission(context.Context, int64, string, string) (bool, error) {
	return false, s.err
}

func TestResidentCommissionCancelDistinguishesStorageFailure(t *testing.T) {
	order := store.Commission{ID: 1, Player: 2, State: "accepted"}
	player := &entity{char: store.Character{ID: order.Player, Gold: 1000}}
	resident := &entity{aiActor: &aiActorProfile{key: "resident", commission: order}}
	for _, tc := range []struct {
		name string
		err  error
		want string
	}{
		{"deadline", context.DeadlineExceeded, "暂时没能取消委托，请稍后再试。"},
		{"changed state", nil, "委托状态有变，再查一下吧。"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := &World{
				db:  commissionCancelStore{order: order, err: tc.err},
				log: slog.New(slog.NewTextHandler(io.Discard, nil)),
			}
			if got := w.residentCommissionReply(player, resident, nil, "取消委托"); got != tc.want {
				t.Fatalf("reply = %q, want %q", got, tc.want)
			}
			if resident.aiActor.commission != order || player.char.Gold != 1000 {
				t.Fatal("a failed cancellation changed the local order or charged the player")
			}
		})
	}
}

func TestResidentCommissionMeetingMail(t *testing.T) {
	w, db, _ := setup(t)
	player, client := petOwner(t, w, db, "recipient", 10, 60)
	actor, _ := petOwner(t, w, db, "sender", 10, 60)
	w.Do(func() {
		p, a := w.players[int(player.ID)], w.players[int(actor.ID)]
		a.aiActor = &aiActorProfile{resident: &aiResident{}, commission: store.Commission{ID: 2, Kind: "capture", Player: p.char.ID, State: "ready", Gold: 200}}
		p.book[0], a.book[0] = cardOf(a), cardOf(p)
	})
	client.take()
	w.MailSend(int(player.ID), 0, "约见")
	w.Do(func() {
		a := w.players[int(actor.ID)]
		defer func() { a.aiActor = nil }()
		if m := a.aiActor.meeting; m == nil || m.order != 2 || m.floor != a.floor {
			t.Error("appointment missing")
		}
	})
	if mail, ok := find[*proto.MailRecv](client.take()); !ok || mail.Index != 0 || !strings.Contains(mail.Text, "十分钟") {
		t.Fatalf("missing appointment reply: %+v", mail)
	}
}

func TestCommissionBarterSettlement(t *testing.T) {
	w, db, g := setup(t)
	ch, client := petOwner(t, w, db, "barter", 10, 60)
	id := int(ch.ID)
	var order store.Commission
	var slot, before int
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		player := w.players[id]
		profile := w.aiActors.profiles[aiCompanionProfiles]
		actor := w.spawnAIActor(profile, player, 1)
		if actor == nil {
			t.Error("no resident")
			return
		}
		order = store.Commission{Player: ch.ID, Resident: profile.key, Kind: "request", Target: 1}
		var err error
		order.ID, err = db.AcceptCommission(t.Context(), order)
		if err != nil {
			t.Error(err)
			return
		}
		if ok, err := db.ReadyCommission(t.Context(), order.ID, ""); !ok || err != nil {
			t.Error("ready", err)
			return
		}
		order.State = "ready"
		profile.commission = order
		reward := &Pet{Name: "约定乌力", TempNo: 1, Owner: actor.char.ID, Level: 5, HP: 32, CommissionID: order.ID}
		if w.addPet(actor, reward) < 0 {
			t.Error("no free pet slot")
			return
		}
		before = w.countItem(actor, 1)
		slot = w.addItem(player.inv, w.newItem(g.Items[1]))
		player.fs |= fsTrade
		w.residentCommissionReply(player, actor, nil, "交货")
	})
	if _, ok := find[*proto.TradeOpen](client.take()); !ok {
		t.Fatal("trade didn't open")
	}
	w.Trade(id, "lock", 0, 0)
	if msg, ok := find[*proto.TradeState](client.take()); ok && msg.State == "locked" {
		t.Fatal("empty payment accepted")
	}
	w.Trade(id, "item", slot, 0)
	w.Trade(id, "lock", 0, 0)
	if msg, ok := find[*proto.TradeState](client.take()); !ok || msg.State != "locked" {
		t.Fatal("agreed item refused")
	}
	w.Trade(id, "ok", 0, 0)
	w.Trade(id, "ok", 0, 0)
	if active, err := db.ActiveCommission(t.Context(), order.Resident); err != nil || active.ID != 0 {
		t.Fatal("order not settled", err)
	}
	saved, err := db.GetCharacter(t.Context(), ch.AccountID, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, pet := range parsePets(saved.Pets).Pets {
		if pet != nil && pet.Name == "约定乌力" && pet.Owner == ch.ID && pet.CommissionID == 0 {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("received %d reserved pets", found)
	}
	raw, err := db.GetKV(t.Context(), order.Resident)
	var resident aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &resident) != nil {
		t.Fatal("missing saved resident", err)
	}
	after := 0
	for _, it := range *parseInventory(resident.Items) {
		if it != nil && it.ID == 1 {
			after += it.count()
		}
	}
	if after != before+1 {
		t.Fatalf("resident stock %d -> %d", before, after)
	}
	for _, p := range parsePets(resident.Pets).Pets {
		if p != nil && p.Name == "约定乌力" {
			t.Fatal("resident kept transferred pet")
		}
	}
	if parseInventory(saved.Items)[slot] != nil {
		t.Fatal("player kept payment")
	}
}

func TestCommissionWalksToNativeWuliEncounter(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		gate := w.fishingResidentCircuit().leaveVillage[0]
		actor := w.placeAIActor(profile, fishingVillage, gate.x-1, gate.y)
		if actor == nil {
			t.Error("could not place resident")
			return
		}
		actor.char.Level = 30
		actor.char.HP = -1
		profile.commission = store.Commission{ID: 1, Kind: "capture", Target: 1, State: "accepted"}
		for step := 0; step < 12 && actor.floor == fishingVillage; step++ {
			actor.stepTokens = StepBurst
			if !w.stepCommissionHunt(actor) {
				t.Error("resident abandoned gate approach")
				return
			}
		}
		if actor.floor != fishingOutskirts {
			t.Errorf("still on floor %d", actor.floor)
			return
		}
		area := w.game.Battle.AreaAt(actor.floor, actor.x, actor.y)
		if area == nil || !w.residentAreaOffersCapture(actor, *area, 1, false) {
			t.Error("village exit did not reach capturable Wuli")
			return
		}
		actor.stepTokens = StepBurst
		if !w.stepCommissionHunt(actor) {
			t.Error("didn't walk to seek an encounter")
		}
	})
}

func TestCommissionRecoveryAfterCancellation(t *testing.T) {
	w, db, _ := setup(t)
	player, _ := petOwner(t, w, db, "recovery", 10, 60)
	w.Do(func() {
		ctx := t.Context()
		if err := w.LoadAIActors(ctx, 1, 2); err != nil {
			t.Error(err)
			return
		}
		profile := w.aiActors.profiles[aiCompanionProfiles]
		id, err := db.AcceptCommission(ctx, store.Commission{Player: player.ID, Resident: profile.key, Kind: "capture", Target: 1, Gold: 200})
		if err != nil {
			t.Error(err)
			return
		}
		bag := parsePets(profile.char.Pets)
		slot := bag.free()
		if slot < 0 {
			t.Error("missing spare slot")
			return
		}
		bag.Pets[slot] = &Pet{Name: "乌力", TempNo: 1, HP: 32, Owner: profile.char.ID, CommissionID: id}
		bag.Battle = slot
		profile.char.Pets = bag.String()
		raw, err := json.Marshal(aiActorSave{Character: profile.char, PetCareInitialized: true})
		if err != nil {
			t.Error(err)
			return
		}
		if err = db.PutKV(ctx, profile.key, string(raw)); err != nil {
			t.Error(err)
			return
		}
		reload := func() *petBag {
			if err := w.LoadAIActors(ctx, 1, 2); err != nil {
				t.Error(err)
				return &petBag{}
			}
			return parsePets(w.aiActors.profiles[aiCompanionProfiles].char.Pets)
		}
		loaded := reload()
		if !loaded.hasCommissionPet(id) || loaded.Battle == slot {
			t.Error("active order lost reservation or sent reward into battle")
		}
		if ok, err := db.AdvanceCommission(ctx, id, "accepted", "cancelled"); err != nil || !ok {
			t.Error("cancel", err)
			return
		}
		loaded = reload()
		if loaded.hasCommissionPet(id) || loaded.Pets[slot] == nil || loaded.Pets[slot].Name != "乌力" {
			t.Error("stale reservation was not released safely")
		}
	})
}

func TestCommissionProtectsTargetInMixedEncounter(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingOutskirts, 118, 663)
		if e == nil {
			t.Error("could not place resident")
			return
		}
		for _, enemy := range game.Battle.Enemies {
			if enemy.TempNo != 1 || enemy.PetFlag == 0 {
				continue
			}
			target := enemyFighter(w, enemy, 2, battle.EnemySlot(0))
			other := enemyFighter(w, enemy, 2, battle.EnemySlot(1))
			target.HP, target.Seed.Get, target.Seed.LimitLevel = 1, 90, 0
			other.Seed.Capture = false
			p.commission = store.Commission{ID: 1, Kind: "capture", State: "accepted", Target: 1}
			e.char.Charm = 100
			w.startBattleWith(e, []*battle.Fighter{target, other}, nil, nil)
			w.aiBattleCommands(e)
			if cmd := e.fight.cmd; cmd == nil || cmd.Target != other.Slot || cmd.Kind != battle.Attack {
				t.Errorf("expected attack on other enemy, got %+v", cmd)
			}
			p.resident.script = &residentScriptRun{entryID: goldCaptureScriptID, catch: true, catchLevel: 1, catchNames: "斑尼迪克"}
			player := e.fight.b.F[e.fight.slot]
			if w.residentCommissionCaptureTarget(e, player) != target.Slot {
				t.Error("expected an eligible commission target before filling the roster")
			}
			for e.pets.freeCount() > 1 {
				e.pets.Pets[e.pets.free()] = &Pet{Name: "布克布克"}
			}
			if w.residentCommissionCaptureTarget(e, player) >= 0 {
				t.Error("the commission must leave the final slot for the directed catch")
			}
			return
		}
		t.Error("missing native Wuli enemy")
	})
}

func TestCommissionCaptureOfflineDelivery(t *testing.T) {
	w, db, game := setup(t)
	ch, client := petOwner(t, w, db, "buyer", 20, 100)
	id := int(ch.ID)
	var actor *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		player := w.players[id]
		player.char.Gold = 500
		player.fs |= fsCard | fsTrade
		actor = w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], player, 1)
		if actor == nil {
			t.Error("missing resident")
			return
		}
		var chat nearbyResidentConversation
		for _, step := range [][2]string{{"帮我抓乌力", "250石币"}, {"便宜点", "200石币"}, {"成交", "收好我的名片"}} {
			if msg := w.residentCommissionReply(player, actor, &chat, step[0]); !strings.Contains(msg, step[1]) {
				t.Errorf("reply %s: %s", step[0], msg)
			}
		}
	})
	if t.Failed() {
		return
	}
	w.Leave(id, client)
	enemy := petEnemy(t, game, 1)
	w.Do(func() {
		actor.char.Charm, actor.char.Level = 100, 25
		target := enemyFighter(w, enemy, 1, battle.EnemySlot(0))
		target.HP = 1
		w.startBattleWith(actor, []*battle.Fighter{target}, nil, nil)
		for round := 0; actor.fight != nil && round < 4; round++ {
			w.aiBattleCommands(actor)
			if cmd := actor.fight.cmd; cmd == nil || cmd.Kind != battle.Capture {
				t.Errorf("resident selected %+v", cmd)
				return
			}
			w.resolveTurn(actor.fight.room)
		}
		if !actor.pets.hasCommissionPet(actor.aiActor.commission.ID) {
			t.Error("resident did not capture commissioned pet")
		}
	})
	if t.Failed() {
		return
	}
	flushSaves(w)
	order, err := db.ActiveCommission(t.Context(), actor.aiActor.key)
	if err != nil || order.State != "ready" {
		t.Fatalf("after capture: %+v %v", order, err)
	}
	saved, err := db.GetCharacter(t.Context(), ch.AccountID, ch.ID)
	if err != nil {
		t.Fatal(err)
	}
	client = &fakeClient{}
	w.Enter(saved, client)
	var mail *proto.MailRecv
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && mail == nil; {
		w.Do(func() { mail, _ = find[*proto.MailRecv](client.take()) })
		if mail == nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if mail == nil || !strings.Contains(mail.Text, "200石币") {
		t.Fatalf("missing offline capture notice: %+v", mail)
	}
	w.MailSend(id, mail.Index, "约见")
	if m, ok := find[*proto.MailRecv](client.take()); !ok || !strings.Contains(m.Text, "十分钟") {
		t.Fatal("missing rendezvous")
	}
	w.SetFlags(id, fsTrade|fsCard)
	w.Do(func() { w.stepCommissionMeeting(actor) })
	if _, ok := find[*proto.TradeOpen](client.take()); !ok {
		t.Fatal("resident did not open trade at rendezvous")
	}
	w.Trade(id, "gold", 0, 200)
	w.Trade(id, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	saved, err = db.GetCharacter(t.Context(), ch.AccountID, ch.ID)
	if err != nil || saved.Gold != 300 {
		t.Fatalf("settlement: %d %v", saved.Gold, err)
	}
	count := 0
	for _, p := range parsePets(saved.Pets).Pets {
		if p != nil && p.TempNo == 1 && p.Owner == ch.ID && p.CommissionID == 0 {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("delivered %d Wuli", count)
	}
}

func TestCommissionResidentRequestFromShopNeed(t *testing.T) {
	w, db, game := setup(t)
	ch, client := petOwner(t, w, db, "helper", 20, 80)
	id := int(ch.ID)
	var slot int
	var actor *entity
	var agreed store.Commission
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		p := w.players[id]
		actor = w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], p, 1)
		if actor == nil {
			t.Error("missing resident")
			return
		}
		actor.char.Level, actor.char.Gold, actor.pets = 35, 50000, marketPets(actor.char.ID)
		spare := actor.pets.Pets[1]
		spare.TempNo, spare.Sprite, spare.Name = 1, game.Battle.Temps[1].Image, "乌力"
		spare.Level, spare.GetLevel = 7, 2
		p.fs |= fsCard | fsTrade
		var chat nearbyResidentConversation
		msg := w.residentCommissionReply(p, actor, &chat, "有活干吗")
		if chat.request == nil {
			supply := w.residentSupplyAt(actor, actor.aiActor.resident.circuit.gearShopFloor, false)
			t.Errorf("resident could not offer a job: %s (gear %d, pet %+v)", msg, supply.good.price, w.residentPetMarketOffer(actor))
			return
		}
		request := chat.request
		if !strings.Contains(msg, game.Items[request.item].Name) || !strings.Contains(msg, request.offer.pet.displayName()) {
			t.Errorf("missing terms %s", msg)
			return
		}
		msg = w.residentCommissionReply(p, actor, &chat, "接下委托")
		if !strings.Contains(msg, "名片") {
			t.Error(msg)
			return
		}
		agreed = actor.aiActor.commission
		slot = w.addItem(p.inv, w.newItem(game.Items[agreed.Target]))
	})
	if t.Failed() {
		return
	}
	flushSaves(w)
	var readyMail *proto.MailRecv
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline) && readyMail == nil; {
		w.Do(func() {
			if mail, ok := find[*proto.MailRecv](client.take()); ok && strings.Contains(mail.Text, "约好的宠物已经留给你了") {
				readyMail = mail
			}
		})
		if readyMail == nil {
			time.Sleep(10 * time.Millisecond)
		}
	}
	if readyMail == nil {
		t.Fatal("missing readiness notice for the reserved pet")
	}
	w.MailSend(id, readyMail.Index, "约见")
	if reply, ok := find[*proto.MailRecv](client.take()); !ok || !strings.Contains(reply.Text, "十分钟") {
		t.Fatal("resident did not confirm an appointment after the readiness notice")
	}
	w.Do(func() { w.stepCommissionMeeting(actor) })
	if _, ok := find[*proto.TradeOpen](client.take()); !ok {
		t.Fatal("no trade after appointment")
	}
	w.Trade(id, "item", slot, 0)
	w.Trade(id, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	saved, err := db.GetCharacter(t.Context(), ch.AccountID, ch.ID)
	if err != nil || !hasPetOwnedBy(parsePets(saved.Pets), "乌力", ch.ID) || parseInventory(saved.Items)[slot] != nil {
		t.Fatal("promised exchange missing", err)
	}
	w.Do(func() {
		if w.countItem(actor, agreed.Target) != 1 || actor.pets.Pets[0] == nil || actor.pets.Pets[1] != nil {
			t.Error("resident inventory mismatch")
		}
	})
}
