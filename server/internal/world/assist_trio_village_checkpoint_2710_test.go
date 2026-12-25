package world

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

const (
	trio2710Gold  = 50000
	trio2710Meat  = 1612
	trio2710Totem = 5
	trio2710Fare  = 7500
)

// Keep the real world command queue and SQLite save worker but advance the
// executor only when the test asks. In particular, don't let an ambient tick
// advance the task between the registration reply and the logout command.
type trio2710Replay struct {
	w            *World
	db           store.Store
	now          time.Time
	id           int
	cl           *fakeClient
	char         store.Character
	pair         trainingPairCheckpoint
	livePair     trainingPair // original pointers within this login; rebound only after exact persisted validation
	firstFight   *fight
	petFields    [2]map[string]json.RawMessage // test-only; report changed field names, never values
	sawTransport bool
}

func trio2710Game(t *testing.T) *data.Game {
	t.Helper()
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("requires original data and fishing area fixture")
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	return g
}

func newTrio2710Replay(t *testing.T, g *data.Game) *trio2710Replay {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "trio-2710.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 2710)
	r := &trio2710Replay{w: w, db: db, now: w.now()}
	w.now = func() time.Time { return r.now }
	done := make(chan struct{})
	go func() {
		defer close(done)
		for cmd := range w.cmds {
			cmd()
		}
	}()
	t.Cleanup(func() {
		if !w.Flush(5 * time.Second) {
			t.Error("save queue did not flush")
		}
		close(w.cmds)
		<-done
		close(w.saves)
		close(w.fam.saves)
		if err := db.Close(); err != nil {
			t.Error(err)
		}
		if n := w.Panics(); n != 0 {
			t.Errorf("world recovered %d panic(s)", n)
		}
	})
	w.Do(func() {
		w.updateFeatureNPCs()
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	return r
}

func (r *trio2710Replay) startAt(t *testing.T, at data.Hometown, record, meat, clinic int) {
	t.Helper()
	w := r.w
	account, err := r.db.CreateAccount(t.Context(), "trio2710", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	// The base sprite participates in riding eligibility and is not written
	// by SaveProgress. Set it at character creation, not only on first Enter.
	c, err := r.db.CreateCharacter(t.Context(), store.Character{
		AccountID: account.ID, Name: "trio2710", Floor: at.Floor, X: at.X, Y: at.Y,
		Level: 1, Hometown: record, Gold: trio2710Gold,
		Charm: 100, Sprite: 100080, Vital: 100, Str: 100, Tgh: 100, Dex: 80,
	})
	if err != nil {
		t.Fatal(err)
	}
	c.Elder = -1 // preserve the original preset-record condition, without a totem registration
	r.id, r.char, r.cl = int(c.ID), c, &fakeClient{}
	w.Enter(c, r.cl)
	w.Do(func() {
		e := w.players[r.id]
		if e.floor != at.Floor || e.x != at.X || e.y != at.Y {
			t.Errorf("login did not preserve initial location %+v; got %d:%d,%d", at, e.floor, e.x, e.y)
			return
		}
		e.noenemy = 10_000 // isolate transit from combat until the actual level-1 area is reached
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pair := drawTrainingPair(t, w, e)
		if mark := pair.checkpoint(e.pets); mark != nil {
			r.pair, r.livePair = *mark, pair
			r.petFields = trio2710PetFields(pair)
		}
		if def := w.game.Items[trio2710Meat]; meat != 0 {
			if def == nil {
				t.Error("missing native registration material")
				return
			}
			for range meat {
				if w.addItem(e.inv, w.newItem(def)) < 0 {
					t.Error("failed to stage registration material")
					return
				}
			}
		}
	})
	if t.Failed() || r.pair.Digest == "" {
		t.Fatal("invalid training fixture")
	}
	w.AssistTaskControl(r.id, proto.AssistTaskControl{ID: trioTrainingID, Action: "start", ConfirmGold: clinic > 0, GoldLimit: clinic})
	w.Do(func() {
		e := w.players[r.id]
		if !r.boundTask(e, clinic) {
			t.Errorf("protocol did not start with the original formation and clinic allowance: %v", r.cl.take())
		}
	})
	if t.Failed() {
		t.FailNow()
	}
}

func (r *trio2710Replay) trainingBinding(e *entity, clinic int) bool {
	task := e.assistTask
	return task != nil && task.state == "running" && task.start.ID == trioTrainingID && task.training != nil &&
		task.training.budget == clinic && task.training.pair == r.w.selectedTrainingPair(e)
}

func (r *trio2710Replay) boundTask(e *entity, clinic int) bool {
	if !r.trainingBinding(e, clinic) {
		return false
	}
	pair := e.assistTask.training.pair.checkpoint(e.pets)
	return pair != nil && *pair == r.pair
}

// The durable fingerprint stays exact until battle. petFighter makes an
// empty magic record on the original active pet when the first room opens.
// Check that exact transition on copies; never normalize pet state in World.
func (r *trio2710Replay) firstEncounterPair(e *entity, pair trainingPair) bool {
	if e.fight == nil || e.fight.room.turn != 0 || pair != r.livePair || e.pets == nil ||
		e.pets.Ride != r.pair.Ride || e.pets.Battle != r.pair.Battle || e.fight.pet != r.pair.Battle {
		return false
	}
	if mark := pair.checkpoint(e.pets); mark != nil && *mark == r.pair {
		return true
	}
	if _, hadMagic := r.petFields[1]["mag"]; hadMagic || r.petFields[1] == nil ||
		pair.battle.Mag == nil || *pair.battle.Mag != (battle.MagicSkill{}) {
		return false
	}
	bag, active := *e.pets, *pair.battle
	active.Mag = nil
	bag.Pets[r.pair.Battle], pair.battle = &active, &active
	mark := pair.checkpoint(&bag)
	return mark != nil && *mark == r.pair
}

func trio2710PetFields(pair trainingPair) (fields [2]map[string]json.RawMessage) {
	for i, pet := range [2]*Pet{pair.ride, pair.battle} {
		if pet != nil {
			raw, err := json.Marshal(pet)
			if err == nil {
				_ = json.Unmarshal(raw, &fields[i])
			}
		}
	}
	return fields
}

func trio2710ChangedFields(before, after map[string]json.RawMessage) []string {
	var fields []string
	for k, v := range before {
		if !bytes.Equal(v, after[k]) {
			fields = append(fields, k)
		}
	}
	for k := range after {
		if _, exists := before[k]; !exists {
			fields = append(fields, k)
		}
	}
	slices.Sort(fields)
	return fields
}

func (r *trio2710Replay) bindingFaults(e *entity, clinic int) string {
	task := e.assistTask
	if task == nil {
		return "task missing"
	}
	var faults []string
	if task.state != "running" {
		faults = append(faults, fmt.Sprintf("state=%s reason=%s", task.state, task.reason))
	}
	if task.start.ID != trioTrainingID {
		faults = append(faults, "task ID changed")
	}
	if tr := task.training; tr == nil {
		faults = append(faults, "training missing")
	} else {
		if tr.budget != clinic {
			faults = append(faults, fmt.Sprintf("clinic=%d want=%d", tr.budget, clinic))
		}
		active := r.w.selectedTrainingPair(e)
		if tr.pair != active {
			faults = append(faults, fmt.Sprintf("selected objects match ride=%t battle=%t", tr.pair.ride == active.ride, tr.pair.battle == active.battle))
		}
		mark := tr.pair.checkpoint(e.pets)
		if mark == nil {
			faults = append(faults, "pet checkpoint missing")
		} else {
			if mark.Ride != r.pair.Ride || mark.Battle != r.pair.Battle {
				faults = append(faults, fmt.Sprintf("slots=%d/%d want=%d/%d", mark.Ride, mark.Battle, r.pair.Ride, r.pair.Battle))
			}
			if mark.Digest != r.pair.Digest {
				fields := trio2710PetFields(tr.pair)
				faults = append(faults, fmt.Sprintf("full pet digest changed: ride fields=%v battle fields=%v",
					trio2710ChangedFields(r.petFields[0], fields[0]), trio2710ChangedFields(r.petFields[1], fields[1])))
			}
		}
	}
	if len(faults) == 0 {
		return "all binding checks match"
	}
	return strings.Join(faults, "; ")
}

// Compare the old one-tile walk target with the native two-tile
// straight-line talk range after a registration failure. Probe paths without moving,
// changing the player's facing, opening a window or authorizing hand-in.
func (r *trio2710Replay) logTotemApproach(t *testing.T, e *entity) {
	t.Helper()
	w := r.w
	n, _, ready := w.trioRecordMaterials(e)
	if n == nil || n.floor != e.floor || e.assistTask == nil || e.assistTask.training == nil ||
		e.assistTask.training.village.mode != trioVillageRegister {
		return
	}
	f := w.game.Floors[e.floor]
	if f == nil {
		return
	}
	var standable, openReach, terrainReach [3]int
	canTalkHere := false
	for d := 1; d <= 2; d++ {
		for _, delta := range MOVE {
			x, y := n.x-d*delta[0], n.y-d*delta[1]
			if x == e.x && y == e.y {
				canTalkHere = true // Talk faces the NPC before the native range check.
			}
			if !f.In(x, y) || !w.game.Tiles.Walkable(f, x, y) {
				continue
			}
			if _, warp := w.game.WarpAt(e.floor, x, y); warp {
				continue
			}
			standable[d]++
			goal := aiWaypoint{x: x, y: y}
			if goal.reached(e.x, e.y) || len(w.findAIResidentPath(e, e.x, e.y, goal, 0, true)) > 0 {
				openReach[d]++
			}
			if goal.reached(e.x, e.y) || len(w.findAIResidentPath(e, e.x, e.y, goal, 0, false)) > 0 {
				terrainReach[d]++
			}
		}
	}
	t.Logf("registration path: totem=(%d,%d) distance=%d materials-ready=%t native-can-face-and-talk-here=%t; standable(1/2)=%v reachable-now=%v reachable-without-occupants=%v",
		n.x, n.y, chebyshev(e, n), ready, canTalkHere, standable[1:], openReach[1:], terrainReach[1:])
}

func trio2710BattlePhase(e *entity) string {
	if e.fight == nil {
		return "not in battle"
	}
	area := -1
	if a := e.fight.room.practiceArea; a != nil {
		area = a.Index
	}
	return fmt.Sprintf("in battle turn=%d practiceArea=%d", e.fight.room.turn, area)
}

func (r *trio2710Replay) arriveOrPrompt(t *testing.T, clinic int, expectFight bool) *trioVillagePrompt {
	t.Helper()
	w := r.w
	var prompt *trioVillagePrompt
	var fought bool
	w.Do(func() {
		e := w.players[r.id]
		stop := trainingTransportStops[0]
		var lastBound string
		for tick := range 450 {
			if !r.boundTask(e, clinic) && !(expectFight && lastBound != "" && r.trainingBinding(e, clinic) &&
				r.firstEncounterPair(e, e.assistTask.training.pair)) {
				r.cl.mu.Lock()
				started, ok := find[*proto.BattleStart](r.cl.msgs)
				r.cl.mu.Unlock()
				t.Logf("binding divergence: %s; tick=%d %s; last intact=%s; visited transport=%t; BattleStart=%t wild=%t assist=%t",
					r.bindingFaults(e, clinic), tick, trio2710BattlePhase(e), lastBound, r.sawTransport,
					ok, ok && started.Wild, ok && started.AssistTraining)
				if task := e.assistTask; task != nil {
					if task.reason == assistReasonPath {
						r.logTotemApproach(t, e)
					}
					t.Errorf("first routing divergence at %d:%d,%d: %s / %s / %s", e.floor, e.x, e.y, task.state, task.reason, task.detail)
				} else {
					t.Error("original trio task disappeared")
				}
				return
			}
			lastBound = fmt.Sprintf("%d:%d,%d area=%d %s", e.floor, e.x, e.y, e.assistTask.training.area, trio2710BattlePhase(e))
			if p := e.assistTask.training.village.prompt; p != nil && p.win == e.window {
				prompt = p
				return
			}
			area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
			atStop := e.floor == stop.floor && area != nil && area.Index == stop.encounter && e.assistTask.training.area == stop.encounter
			if e.floor == fishingVillage && trainingTransportNearby(e, w.fishingTrainingTransport()) {
				r.sawTransport = true
			}
			if e.fight != nil {
				a := e.fight.room.practiceArea
				started, ok := find[*proto.BattleStart](r.cl.take())
				fought = expectFight && atStop && r.sawTransport && a != nil && a.Index == stop.encounter &&
					e.trainingBattle(e.fight) == e.assistTask && ok && started.Wild && started.AssistTraining &&
					r.firstEncounterPair(e, e.assistTask.training.pair)
				if fought {
					r.firstFight = e.fight
				} else {
					t.Errorf("unexpected fight at %d:%d,%d: practice area=%v, visited transport=%t, BattleStart=%t", e.floor, e.x, e.y, a, r.sawTransport, ok)
				}
				return
			}
			if expectFight && atStop {
				e.noenemy = 0
			}
			r.now = r.now.Add(time.Second)
			w.tickPlayerAssistTasks()
		}
		t.Errorf("no encounter or expected confirmation before timeout at %d:%d,%d: %s", e.floor, e.x, e.y, e.assistTask.detail)
	})
	if t.Failed() || prompt == nil && !fought {
		t.FailNow()
	}
	return prompt
}

func (r *trio2710Replay) prompt(t *testing.T, clinic int, action trioVillageAction) *trioVillagePrompt {
	t.Helper()
	p := r.arriveOrPrompt(t, clinic, false)
	if p == nil || p.action != action {
		t.Fatalf("wanted confirmation action %d, got %v", action, p)
	}
	return p
}

func (r *trio2710Replay) reply(p *trioVillagePrompt, button int) {
	r.w.NpcWindowReply(r.id, 0, p.win.seq, button, "")
}

type trio2710Assets struct {
	gold, tickets, meat, elder int
	flags                      int64
	record                     data.Hometown
}

func (r *trio2710Replay) assets(e *entity, ticket int) trio2710Assets {
	return trio2710Assets{e.char.Gold, r.w.countItem(e, ticket), r.w.countItem(e, trio2710Meat), e.char.Elder, e.char.SavePoints, r.w.elderPos(e)}
}

func (r *trio2710Replay) check(t *testing.T, phase string, floor, ticket int, want trio2710Assets) {
	t.Helper()
	r.w.Do(func() {
		e := r.w.players[r.id]
		selected := r.w.selectedTrainingPair(e)
		pair := selected.checkpoint(e.pets)
		same := pair != nil && *pair == r.pair
		if r.firstFight != nil && e.fight == r.firstFight {
			same = r.firstEncounterPair(e, selected)
		}
		if got := r.assets(e, ticket); got != want || e.floor != floor || !same {
			t.Errorf("%s: floor=%d (want %d) assets=%+v (want %+v), same formation=%t", phase, e.floor, floor, got, want, same)
		}
	})
	if t.Failed() {
		t.FailNow()
	}
}

// Use the ordinary shop protocol, where purchase and item use are separate
// commands. The trio's own confirm-to-buy-and-fly reply has no logout between
// the two operations on the world queue; do not fabricate that intermediate.
func (r *trio2710Replay) buyHeldTicket(t *testing.T, q residentSupplyPurchase) {
	t.Helper()
	w := r.w
	r.cl.take()
	w.Talk(r.id, q.shop.id)
	menu, ok := find[*proto.ShopWindow](r.cl.take())
	if !ok || menu.Mode != "menu" {
		t.Fatal("native feather merchant did not open the buy menu")
	}
	w.NpcWindowReply(r.id, q.shop.id, menu.Seq, BtnOK, "1")
	list, ok := find[*proto.ShopWindow](r.cl.take())
	if !ok || list.Mode != "buy" {
		t.Fatal("native feather merchant did not list goods")
	}
	for i, item := range list.Items {
		if item.Name == q.good.def.Name && item.Price == trio2710Fare && item.Fame <= 0 {
			w.NpcWindowReply(r.id, q.shop.id, list.Seq, BtnOK, fmt.Sprintf("%d|1", i+1))
			current, ok := find[*proto.ShopWindow](r.cl.take())
			if !ok || current.Mode != "buy" {
				t.Fatal("native merchant did not return to the buy list")
			}
			w.NpcWindowReply(r.id, q.shop.id, current.Seq, BtnCancel, "0")
			closed, ok := find[*proto.ShopWindow](r.cl.take())
			if !ok || closed.Mode != "menu" {
				t.Fatal("native merchant did not return to the menu")
			}
			w.NpcWindowReply(r.id, q.shop.id, closed.Seq, BtnCancel, "0")
			return
		}
	}
	t.Fatal("native shop did not quote the expected feather and price")
}

func (r *trio2710Replay) reenter(t *testing.T, clinic int, old *trioVillagePrompt) {
	t.Helper()
	w := r.w
	var at data.Hometown
	w.Do(func() {
		e := w.players[r.id]
		at = data.Hometown{Floor: e.floor, X: e.x, Y: e.y}
		if !r.boundTask(e, clinic) || e.fight != nil || e.assistTask.training.area != 0 {
			t.Error("logout did not occur before the first training area or without the original task")
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	<-w.Leave(r.id, r.cl)
	saved, err := r.db.GetCharacter(t.Context(), r.char.AccountID, r.char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Sprite != r.char.Sprite {
		t.Fatalf("saved base sprite changed: got %d, want %d", saved.Sprite, r.char.Sprite)
	}
	if (data.Hometown{Floor: saved.Floor, X: saved.X, Y: saved.Y}) != at {
		t.Fatalf("saved position differs from logout: %d:%d,%d vs %+v", saved.Floor, saved.X, saved.Y, at)
	}
	r.cl = &fakeClient{}
	w.Enter(saved, r.cl)
	offer := waitAssistCheckpointOffer(t, w, r.cl)
	if offer == nil || offer.ID != trioTrainingID || offer.State != "checkpoint" {
		t.Fatalf("missing saved trio checkpoint: %+v", offer)
	}
	r.reply(old, BtnYes) // replay the old flight or registration reply before accepting the saved goal
	w.Do(func() {
		e := w.players[r.id]
		cp := e.assistOffer
		if cp == nil || cp.Assist == nil || e.assistTask != nil || e.fight != nil || e.window != nil ||
			cp.Assist.Command.GoldLimit != clinic || cp.Assist.boundPair != w.selectedTrainingPair(e) {
			t.Error("relogin did not offer a dormant trio goal with only the original clinic allowance and pair")
		}
		e.noenemy = 10_000
	})
	if t.Failed() {
		t.FailNow()
	}
}

func (r *trio2710Replay) resumeSaved(t *testing.T, clinic int) {
	t.Helper()
	var offered *scriptCheckpoint
	var before int
	r.w.Do(func() {
		offered = r.w.players[r.id].assistOffer
		r.cl.mu.Lock()
		before = len(r.cl.msgs)
		r.cl.mu.Unlock()
	})
	r.w.AssistTaskControl(r.id, proto.AssistTaskControl{Action: "resume_checkpoint"})
	r.w.Do(func() {
		e := r.w.players[r.id]
		bound := r.boundTask(e, clinic)
		task := e.assistTask
		resumed := task != nil && task.resumed != nil
		if !bound || !resumed {
			var statuses []string
			r.cl.mu.Lock()
			for _, msg := range r.cl.msgs[before:] {
				if status, ok := msg.(*proto.AssistTaskStatus); ok {
					// State/code only; no full status, checkpoint or pet serialization in the log.
					statuses = append(statuses, fmt.Sprintf("%s/%s trio=%t", status.State, status.PauseKind, status.ID == trioTrainingID))
				}
			}
			r.cl.mu.Unlock()
			admission := assistTaskReason("")
			if task == nil {
				if d, ok := r.w.playerTrainingDestination(trioTrainingID); ok {
					admission, _ = r.w.playerTrainingObstruction(e, d)
				}
			}
			offerBound, offerConfirmed := false, false
			if offered != nil && offered.Assist != nil {
				offerBound = offered.Assist.boundPair == r.w.selectedTrainingPair(e)
				offerConfirmed = offered.Assist.Command.ConfirmGold
			}
			t.Errorf("continue did not bind the persisted checkpoint and original formation: resumed=%t same-offer=%t offer-retained=%t offered-pair=%t clinic-confirmed=%t admission=%s binding=%s status-sequence=%v",
				resumed, resumed && offered != nil && task.resumed == offered, offered != nil && e.assistOffer == offered,
				offerBound, offerConfirmed, admission, r.bindingFaults(e, clinic), statuses)
			return
		}
		if task.resumed != offered {
			t.Error("continue bound a different checkpoint than the one offered")
			return
		}
		r.livePair = task.training.pair // exact saved fingerprint and offer already verified
		v := e.assistTask.training.village
		if v.mode != trioVillageUndecided || v.prompt != nil || v.spent != 0 || v.residentAuthorised || v.residentCap != 0 || e.window != nil {
			t.Error("continue reused old travel consent, confirmation or ledger")
		}
	})
	if t.Failed() {
		t.FailNow()
	}
}

func TestTrioVillageCheckpointTransactions2710(t *testing.T) {
	g := trio2710Game(t)
	home := data.Hometowns[0]
	village := home.Floor - 6
	if got := g.Elders[trio2710Totem]; got != (data.Hometown{Floor: fishingVillage, X: 65, Y: 58}) {
		t.Fatalf("unexpected native fishing record: %+v", got)
	}
	const clinic = 10000
	for _, phase := range []string{"purchased_not_flown", "flown_not_registered", "registered_not_training"} {
		t.Run(phase, func(t *testing.T) {
			r := newTrio2710Replay(t, g)
			var at data.Hometown
			r.w.Do(func() {
				if door, ok := r.w.trainingDoor(home.Floor, village); ok {
					at = data.Hometown{Floor: door.ToFloor, X: door.ToX, Y: door.ToY}
				}
			})
			if at.Floor != village {
				t.Fatal("missing native village entrance")
			}
			r.startAt(t, at, 0, 2, clinic)
			r.reply(r.prompt(t, clinic, trioChoose), BtnYes) // choose registration without purchasing or handing in
			flight := r.prompt(t, clinic, trioFly)
			q := flight.offer
			if flight.item != nil || q.shop == nil || q.good.price != trio2710Fare {
				t.Fatalf("expected native paid flight quote, got %v", flight)
			}
			ticket := q.good.def.ID
			want := trio2710Assets{gold: trio2710Gold, meat: 2, elder: -1, record: home}
			r.check(t, "before first purchase", village, ticket, want)
			want.gold -= trio2710Fare
			old, atLogout := flight, village
			if phase == "purchased_not_flown" {
				r.reply(flight, BtnNo) // do not invoke the atomic buy-and-fly action
				r.buyHeldTicket(t, q)
				want.tickets = 1
				r.w.AssistTaskControl(r.id, proto.AssistTaskControl{ID: trioTrainingID, Action: "resume"})
				old = r.prompt(t, clinic, trioFly)
				if old.item == nil || old.item.ID != ticket || old.offer.shop != nil {
					t.Fatal("bought ticket was not offered as a held, zero-gold flight")
				}
			} else {
				r.reply(flight, BtnYes)
				atLogout = fishingVillage
				r.check(t, "landed before registration", atLogout, ticket, want)
				old = r.prompt(t, clinic, trioRegister)
				if phase == "registered_not_training" {
					r.reply(old, BtnYes)
					want.meat, want.elder, want.flags, want.record = 1, trio2710Totem, 1<<trio2710Totem, g.Elders[trio2710Totem]
				}
			}
			r.check(t, "before logout", atLogout, ticket, want)
			r.reenter(t, clinic, old)
			r.check(t, "after reload and stale reply", atLogout, ticket, want)
			r.resumeSaved(t, clinic)
			r.check(t, "after explicit checkpoint continue", atLogout, ticket, want)
			if phase != "registered_not_training" {
				strategy := r.prompt(t, clinic, trioChoose)
				r.reply(old, BtnYes)
				r.check(t, "stale reply against new strategy prompt", atLogout, ticket, want)
				r.reply(strategy, BtnYes)
				if phase == "purchased_not_flown" {
					fresh := r.prompt(t, clinic, trioFly)
					if fresh.win.seq == old.win.seq || fresh.item == nil || fresh.item.ID != ticket || fresh.offer.shop != nil {
						t.Fatal("reconnect requoted a purchase or reused the old flight confirmation")
					}
					r.reply(old, BtnYes)
					r.check(t, "stale reply against fresh flight prompt", village, ticket, want)
					r.reply(fresh, BtnYes)
					r.reply(fresh, BtnYes)
					want.tickets = 0
					r.check(t, "held ticket spent once without buying again", fishingVillage, ticket, want)
				}
				fresh := r.prompt(t, clinic, trioRegister)
				r.reply(old, BtnYes)
				r.check(t, "no hand-in before fresh registration consent", fishingVillage, ticket, want)
				r.reply(fresh, BtnYes)
				r.reply(fresh, BtnYes)
				want.meat, want.elder, want.flags, want.record = 1, trio2710Totem, 1<<trio2710Totem, g.Elders[trio2710Totem]
				r.check(t, "fresh registration handed in exactly once", fishingVillage, ticket, want)
			}
			if p := r.arriveOrPrompt(t, clinic, true); p != nil {
				t.Fatalf("registered character asked for another confirmation before encounter: %d", p.action)
			}
			r.check(t, "first real encounter with original pair", trainingTransportStops[0].floor, ticket, want)
		})
	}
}

// The existing EightStartFloorsAdmission ends at task creation. This test
// drives each route from its native entrance all the way to the actual first
// practice battle, with an unrelated current record and no injected landing.
func TestTrioVillageEightStartsFirstEncounter2710(t *testing.T) {
	g := trio2710Game(t)
	for i, home := range data.Hometowns {
		village := home.Floor - 6
		for _, inside := range []bool{false, true} {
			t.Run(fmt.Sprintf("village_%d_indoors_%t", village, inside), func(t *testing.T) {
				r := newTrio2710Replay(t, g)
				at := home
				if !inside {
					r.w.Do(func() {
						if door, ok := r.w.trainingDoor(home.Floor, village); ok {
							at = data.Hometown{Floor: door.ToFloor, X: door.ToX, Y: door.ToY}
						}
					})
					if at.Floor != village {
						t.Fatal("missing native village entrance")
					}
				}
				record := (i + 1) % len(data.Hometowns)
				original := data.Hometowns[record]
				r.startAt(t, at, record, 0, 0)
				want := trio2710Assets{gold: trio2710Gold, elder: -1, record: original}
				ticket := 0
				if original.Floor != fishingElderHouse {
					r.reply(r.prompt(t, 0, trioChoose), BtnNo)
					if village != fishingVillage {
						p := r.prompt(t, 0, trioFly)
						var native residentSupplyPurchase
						r.w.Do(func() { native = r.w.playerFeatherOfferAt(r.w.players[r.id], village, fishingVillage) })
						if p.item != nil || native.shop == nil || p.offer != native || native.good.price <= 0 ||
							!strings.Contains(p.win.text, fmt.Sprintf("%d 石币", native.good.price)) {
							t.Fatal("missing native per-leg fare")
						}
						ticket = native.good.def.ID
						r.check(t, "no charge for strategy alone", village, ticket, want)
						r.reply(p, BtnYes)
						want.gold -= native.good.price
						r.check(t, "single authorized outbound flight", fishingVillage, ticket, want)
					}
				}
				if p := r.arriveOrPrompt(t, 0, true); p != nil {
					t.Fatalf("unexpected additional confirmation before encounter: %d", p.action)
				}
				r.check(t, "actual practice encounter, unchanged record and pair", trainingTransportStops[0].floor, ticket, want)
			})
		}
	}
}
