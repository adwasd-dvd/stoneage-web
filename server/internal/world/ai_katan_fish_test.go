package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestKatanFishResident(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	for _, tc := range []struct {
		floor, x, y, temp int
		second            bool
	}{
		{3400, 63, 48, 224, false}, {3400, 63, 48, 221, true}, {1100, 48, 95, 223, false}, {1000, 92, 99, 222, true},
	} {
		t.Run(testWorldGame(t).Battle.Temps[tc.temp].Name, func(t *testing.T) {
			g := testWorldGame(t)
			db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "fish.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			w := New(g, db, slog.Default(), 1)
			defer close(w.saves)
			defer w.Flush(8 * time.Second)
			if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			if _, err := w.LoadAIResidentScripts(lib); err != nil {
				t.Fatal(err)
			}
			w.EnableAIResidentExpeditions()
			w.aiActors.adaptiveTraining = true
			w.Rules.EncounterRate = 1
			w.rnd = rand.New(rand.NewPCG(88, uint64(tc.temp)))
			a := w.aiActors.profiles[aiCompanionProfiles]
			e := w.placeAIActor(a, tc.floor, tc.x, tc.y)
			prepareSharedAssistResident(w, e)
			e.noenemy = 0 // Allow native encounters throughout the walk.
			e.char.Level, e.char.Charm, e.char.Gold = 80, 90, 100000
			e.char.Str, e.char.Vital, e.char.Dex, e.char.Tgh = 25, 70, 90, 60
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.pets.Pets[0] = nil
			e.pets.Pets[1] = nil
			e.setEventNow(35)
			if tc.second {
				ring := w.newItem(g.Items[2607])
				slot := data.EquipSlot(g.Items[2607].Type)
				if slot < 0 {
					t.Fatal("missing ring")
				}
				e.inv[slot] = ring
				if !residentReservesQuestItem(e, 2607) || !w.packResidentQuestEquipment(e) || !w.exItemCheck(e, 2607, exEq) {
					t.Fatal("equipped receipt was not packed")
				}
			}
			if tc.floor == 3400 && tc.second {
				w.addItem(e.inv, w.newItem(g.Items[13066]))
			}
			now := w.now()
			w.now = func() time.Time { return now }
			r := a.resident
			p, score := w.residentScriptOffer(e, w.residentDecisionState(e))
			if p == nil {
				t.Fatal("no offer")
			}
			k := w.katanTarget(e, p)
			if k == nil || k.temp != tc.temp || score <= 0 {
				t.Fatalf("choice=%s score=%v", p.ID, score)
			}
			// An unknown owner in storage or a matching carried fish blocks
			// capture. A name alone is not a species match.
			e.pets.Pets[2] = &Pet{TempNo: tc.temp, Owner: e.char.ID, Level: 25, HP: 10}
			if !w.residentPetSaleProtected(e, 2) || w.residentFusionSpare(e, 2) {
				t.Fatal("eligible fish offered for disposal")
			}
			e.pets.Pets[2].Level = 26
			if w.residentPetSaleProtected(e, 2) || w.katanTarget(e, p) == nil {
				t.Fatal("overlevel fish is not accepted by Katan")
			}
			e.pets.Pets[2] = nil
			spare := &Pet{TempNo: tc.temp, Level: 25, FreeName: "留用"}
			e.pets.Pool = append(e.pets.Pool, spare)
			if w.katanTarget(e, p) != nil {
				t.Error("unknown owner in storage ignored")
			}
			spare.EventPet = true
			if w.katanTarget(e, p) == nil {
				t.Error("event pet cannot fulfill ordinary PET=25")
			}
			spare.EventPet = false
			e.pets.Pool = e.pets.Pool[:len(e.pets.Pool)-1]
			e.pets.Pets[0] = spare
			if w.katanTarget(e, p) != nil {
				t.Error("renamed target ignored")
			}
			spare.TempNo, spare.FreeName = 171, k.pet
			if w.katanTarget(e, p) == nil {
				t.Error("unrelated name suppressed hunt")
			}
			e.pets.Pets[0] = nil
			// Preserve a personally stored fish without commission provenance.
			// It cannot be offered to the NPC and must not suppress the real catch.
			// Loading a pre-existing pet must not consume the seeded encounter rolls.
			legacy := &Pet{TempNo: tc.temp, HP: 100, Name: k.pet}
			legacy.Level, legacy.Owner, legacy.FreeName = 25, e.char.ID, "旧伙伴"
			e.pets.Pool = append(e.pets.Pool, legacy)
			legacy.Owner++
			if w.katanTarget(e, p) != nil {
				t.Fatal("another owner's stored fish ignored")
			}
			legacy.Owner = e.char.ID
			legacy.KatanCatch = true
			if w.katanTarget(e, p) != nil {
				t.Fatal("stored verified catch ignored")
			}
			legacy.KatanCatch = false
			if w.katanTarget(e, p) == nil {
				t.Fatal("stored unrelated fish blocked hunt")
			}
			saved := e.pets.Pets
			for i := range e.pets.Pets {
				e.pets.Pets[i] = &Pet{TempNo: 171}
			}
			if w.katanTarget(e, p) != nil {
				t.Fatal("hunt with no free slot")
			}
			e.pets.Pets = saved
			var selected residentBid
			for _, bid := range w.rankResidentActions(e, w.residentDecisionState(e)) {
				if bid.Goal == "script" && bid.Script == p.ID {
					selected = bid
					break
				}
			}
			if selected.Script == "" {
				t.Fatal("fish not eligible in normal ranking")
			}
			if !w.runResidentScoredAction(e, selected) {
				t.Fatal("refused scored action")
			}
			if tc.floor == 3400 && !tc.second {
				if p.ID != airlineFishPrepared || r.sharedAssist == nil {
					t.Fatalf("missing preparation %s", p.ID)
				}
				runResidentSupply(t, w, e)
				now = w.now()
				w.now = func() time.Time { return now }
				for range 30 {
					if r.afterSupply == nil {
						break
					}
					now = now.Add(500 * time.Millisecond)
					e.stepTokens = StepBurst
					w.stepAIResident(e)
				}
				if w.countItem(e, 13066) != 1 || e.char.Gold != 98000 {
					t.Fatalf("supply %d %d", w.countItem(e, 13066), e.char.Gold)
				}
			}
			if r.script == nil {
				t.Fatalf("did not start %s goal=%s why=%s", p.ID, a.goal, w.arrivalTargetDeparture(e, k.arrivalTarget))
			}
			run := r.script
			travel := 0
			if residentScriptCheckpointable(run) {
				t.Error("an old selection must not authorize a later catch")
			}
			checked := false
			for range 4000 {
				if r.script == nil && e.fight == nil {
					break
				}
				now = now.Add(500 * time.Millisecond)
				e.stepTokens = StepBurst
				if e.fight != nil {
					ft := e.fight
					if run.arrival == nil && ft.b.Turn == 0 {
						travel++
					}
					if !checked && run.arrival != nil {
						checked = true
						if !w.katanHuntValid(e, run) {
							t.Error("valid arrival rejected")
						}
						e.pets.Pool = append(e.pets.Pool, &Pet{TempNo: k.temp, Level: 25})
						if w.katanHuntValid(e, run) {
							t.Error("duplicate allowed in combat")
						}
						e.pets.Pool = e.pets.Pool[:len(e.pets.Pool)-1]
						if !tc.second {
							inv := e.inv
							backup := *inv
							e.inv = &backup
							w.addItem(e.inv, w.newItem(g.Items[2607]))
							if w.katanHuntValid(e, run) {
								t.Error("continued outdated pair")
							}
							e.inv = inv
						}
					}
					w.aiBattleCommands(e)
					if ft.cmd != nil && ft.cmd.Kind == battle.Capture && (!k.matches(ft.cmd.CaptureOnly) || ft.cmd.CaptureOnly != ft.b.F[ft.cmd.Target]) {
						t.Fatal("unlocked capture")
					}
					w.resolveTurn(ft.room)
				} else {
					w.stepAIResident(e)
				}
			}
			t.Log("travel battles", travel, p.ID, e.floor, e.x, e.y, run.huntBattles, run.huntSightings, run.huntAttempts, run.huntCaught, a.goal)
			if !checked || r.script != nil || !run.huntCaught || run.huntAttempts < 1 || e.pets.freeCount() != PetSlots-1 || w.katanTarget(e, p) != nil {
				t.Fatalf("catch failed, remaining slots %d", e.pets.freeCount())
			}
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			next := New(g, db, slog.Default(), 1)
			defer close(next.saves)
			defer func() {
				if !next.Flush(8 * time.Second) {
					t.Error("reload flush")
				}
			}()
			if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			a = next.aiActors.profiles[aiCompanionProfiles]
			e = next.placeAIActor(a, a.char.Floor, a.char.X, a.char.Y)
			if !e.eventNow(35) || next.hasItem(e, 2607) != tc.second {
				t.Error("lost stage")
			}
			checkStoredFish(t, e, tc.temp)
			for _, pet := range e.pets.Pets {
				if pet != nil && pet.TempNo == tc.temp && pet.GetLevel >= k.low && pet.GetLevel <= k.high {
					// A newly captured fish often fills slot zero, which has its own
					// protection. Verify the quest guard in an ordinary slot too.
					probe, roster := *e, *e.pets
					probe.pets = &roster
					roster.Pets[2] = pet
					if !next.residentPetSaleProtected(&probe, 2) || next.residentFusionSpare(&probe, 2) {
						t.Error("lost protection on reload")
					}
					if !pet.KatanCatch {
						t.Error("lost catch provenance")
					}
					t.Log("reloaded", pet.Name, pet.Level, pet.EnemyID)
					checkKatanPractice(t, next, e, pet, lib, now)
					return
				}
			}
			t.Error("missing catch")
		})
	}
}

func TestKatanFishRequest(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	w, _, _ := setup(t)
	n := findNPC(t, w, "ExChangeMan", "seimu/event/event02_1")
	w.Do(func() {
		e := contractTestResident(t, w, 100, n.x+1, n.y)
		prepareSharedAssistResident(w, e)
		// Start several steps away, as the NPC may spawn anywhere in the strip.
		for _, d := range MOVE {
			x, y := n.x+4*d[0], n.y+4*d[1]
			if w.game.Tiles.Walkable(w.game.Floors[100], x, y) && !npcStandsAt(w, 100, x, y) {
				w.placeOnFloor(e, 100, x, y, 2)
				if w.residentScriptStartDistance(e, aiWaypoint{x: n.x, y: n.y, radius: 1}) >= 0 {
					break
				}
			}
		}
		if max(abs(e.x-n.x), abs(e.y-n.y)) <= 1 {
			t.Error("not testing approach")
			return
		}
		e.char.Level, e.char.Charm = 80, 90
		w.aiActors.adaptiveTraining = true
		w.Rules.EncounterRate = 1
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Error(err)
			return
		}
		if w.katanRequest(e) != n {
			t.Error("no request")
			return
		}
		ranking := w.rankResidentActions(e, w.residentDecisionState(e))
		for _, bid := range ranking {
			if bid.Quest != katanFishQuest {
				continue
			}
			now, clock := w.now(), w.now
			w.now = func() time.Time { return now }
			defer func() { w.now = clock }()
			for range 40 {
				if e.eventNow(35) {
					break
				}
				now = now.Add(500 * time.Millisecond)
				e.stepTokens = StepBurst
				if !w.runResidentScoredAction(e, bid) {
					break
				}
			}
			if !e.eventNow(35) || e.window != nil || e.residentNPC != nil || w.stepKatanRequest(e) || !e.eventNow(35) {
				t.Error("did not accept exactly once")
			}
			return
		}
		t.Errorf("no bid, top=%s %s", ranking[0].Goal, ranking[0].Quest)
	})
}

// The walk/capture test checks the persisted origin separately. Start
// here at the collector with the exact levels required by the NPC.
func TestKatanFishDelivery(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	g := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "katan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for stage := 0; stage <= 2; stage++ {
		w := New(g, db, slog.Default(), 1)
		defer close(w.saves)
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.adaptiveTraining = true
		w.Rules.EncounterRate = 1
		a := w.aiActors.profiles[aiCompanionProfiles]
		n := w.residentActivityNPC(activities.Route{Floor: 100, Action: "exchange", Mobile: true, NPC: "seimu/event/event02_1"})
		if n == nil {
			t.Fatal("missing collector")
		}
		e := w.placeAIActor(a, 100, n.x+1, n.y)
		if stage == 0 {
			prepareSharedAssistResident(w, e)
			e.char.Level, e.char.Charm = 80, 90
			// Keep three unrelated pets throughout. A completely empty
			// roster receives a starter at login, and a full roster must still
			// admit the reward after the two selected slots have been released.
			e.pets.Pets = [PetSlots]*Pet{}
			for i := 2; i < PetSlots; i++ {
				e.pets.Pets[i] = w.petFromEnemy(g.Battle.Enemies[93])
				e.pets.Pets[i].FreeName = "留用"
			}
			e.setEventNow(35)
			legacy := &Pet{TempNo: 224, HP: 100, Name: "邦恩吉"}
			legacy.Level, legacy.Owner, legacy.FreeName = 25, e.char.ID, "旧伙伴"
			e.pets.Pool = append(e.pets.Pool, legacy)
		}
		checkStoredFish(t, e, 224)
		for i := 2; i < PetSlots; i++ {
			if p := e.pets.Pets[i]; p == nil || p.FreeName != "留用" {
				t.Fatal("lost unrelated pet", stage, i)
			}
		}
		if stage == 2 {
			if !e.eventDone(35) || w.hasItem(e, 2607) || w.stepKatanDelivery(e) || e.pets.freeCount() != 1 {
				t.Fatal("final reload")
			}
			for _, p := range e.pets.Pets[:2] {
				if p != nil && (p.TempNo != 171 || p.Level != 1 || p.EnemyID != 93 || p.KatanCatch || p.Owner != e.char.ID) {
					t.Fatal("wrong reward")
				}
			}
			// Placement itself queues a profile snapshot on the final reload.
			if !w.Flush(8 * time.Second) {
				t.Fatal("final reload flush")
			}
			return
		}
		if !e.eventNow(35) || e.eventDone(35) || w.countItem(e, 2607) != stage || e.pets.freeCount() != 2 {
			t.Fatal("stage", stage, e.eventNow(35), e.eventDone(35), w.countItem(e, 2607), w.hasItem(e, 2607), e.pets.freeCount())
		}
		for i, temp := range [2]int{223 - stage*2, 224 - stage*2} {
			p := w.petFromEnemy(enemyOfTemp(t, g, temp))
			p.KatanCatch, p.Level, p.GetLevel, p.Owner = true, 25, 16, e.char.ID
			if temp == 223 || temp == 222 {
				p.GetLevel = 19
			}
			e.pets.Pets[i] = p
		}
		d := w.planKatanDelivery(e)
		if d == nil {
			t.Fatalf("no plan stage=%d near=%v reward=%+v", stage, w.nearKatan(e, katanDeliveryQuest) != nil, g.Battle.Enemies[93])
		}
		var bid residentBid
		for _, b := range w.rankResidentActions(e, w.residentDecisionState(e)) {
			if b.Quest == katanDeliveryQuest {
				bid = b
				break
			}
		}
		if bid.Quest == "" {
			t.Fatal("no ranked exchange")
		}
		p := e.pets.Pets[0]
		for name, change := range map[string]func(*Pet){
			"old save":    func(p *Pet) { p.KatanCatch = false },
			"event":       func(p *Pet) { p.EventPet = true },
			"over":        func(p *Pet) { p.Level++ },
			"under":       func(p *Pet) { p.Level-- },
			"named":       func(p *Pet) { p.FreeName = "留用" },
			"mail":        func(p *Pet) { p.MailItem = &Item{ID: 1501} },
			"guard":       func(p *Pet) { p.Guard = true },
			"commission":  func(p *Pet) { p.CommissionID = 1 },
			"auto":        func(p *Pet) { p.AutoSwap = true },
			"other owner": func(p *Pet) { p.Owner++ },
			"gear":        func(p *Pet) { p.Items = []*Item{{ID: 1501}} },
		} {
			saved := *p
			change(p)
			if w.runResidentScoredAction(e, bid) {
				t.Fatal("stale bid", name)
			}
			*p = saved
		}
		spare := e.pets.Pets[2]
		dup := *p
		e.pets.Pets[2] = &dup
		if w.stepKatanDelivery(e) {
			t.Fatal("duplicate")
		}
		e.pets.Pets[2] = spare
		e.pets.Battle = 0
		if w.stepKatanDelivery(e) {
			t.Fatal("active")
		}
		e.pets.Battle = -1
		e.pets.Ride = 0
		if w.stepKatanDelivery(e) {
			t.Fatal("mount")
		}
		e.pets.Ride = -1
		e.pets.Standby = 1
		if w.stepKatanDelivery(e) {
			t.Fatal("standby")
		}
		e.pets.Standby = 0
		if stage == 0 {
			inv := *e.inv
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				e.inv[i] = w.newItem(g.Items[1501])
			}
			if w.stepKatanDelivery(e) {
				t.Fatal("full inventory")
			}
			*e.inv = inv
		}
		if stage == 1 {
			slot := data.EquipSlot(g.Items[2607].Type)
			e.inv[slot] = w.newItem(g.Items[2607])
			if w.stepKatanDelivery(e) {
				t.Fatal("extra worn receipt")
			}
			e.inv[slot] = nil
		}
		result := e.captureResidentNPC()
		result.katan = d
		w.talkNPC(e, n)
		if e.window == nil || e.window.seq != seqExAccMain {
			t.Fatal("offer", result.refused)
		}
		w.npcWindowReply(e.id, n.id, e.window.seq, BtnYes, "")
		if e.window == nil || e.window.seq != seqExAccThankNew {
			t.Fatal("confirm", result.refused)
		}
		e.pets.Pets[0] = &dup
		w.npcWindowReply(e.id, n.id, e.window.seq, BtnOK, "")
		if result.refused == "" || e.pets.Pets[0] != &dup || e.pets.Pets[1] == nil || w.countItem(e, 2607) != stage || e.eventDone(35) {
			t.Fatal("replacement accepted")
		}
		e.pets.Pets[0] = p
		e.residentNPC = nil
		// Let the scheduler choose the actual delivery without injecting a bid.
		w.maintainAIActorMount(e)
		w.improveResidentBattlePet(e)
		w.stepAIResident(e)
		if e.window != nil || e.residentNPC != nil || w.countItem(e, 2607) != 1-stage || e.eventDone(35) != (stage == 1) {
			t.Fatalf("exchange %d goal=%q selected=%q reason=%q", stage, a.goal, residentSelectedBid(a.resident.intent).Quest, a.resident.intent.Reason)
		}
		t.Log("after", stage, e.eventNow(35), e.eventDone(35), w.countItem(e, 2607), e.pets.freeCount())
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func TestKatanFishPlayerExchange(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "seimu/event/event02_1")
	if n == nil {
		t.Fatal("missing")
	}

	c := newChar(t, db, "fish35", n.floor, n.x+1, n.y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	w.Do(func() {
		p := w.players[id]
		w.placeOnFloor(p, n.floor, n.x+1, n.y, 2)
		p.setEventNow(35)
		p.char.Level = 80
	})
	for k, pair := range [][2]int{{223, 224}, {221, 222}} {
		for _, a := range pair {
			givePet(t, w, id, enemyOfTemp(t, g, a), 25)
		}
		w.Do(func() {
			hint := w.katanFishHint(w.players[id])
			if !strings.Contains(hint, []string{"第一批", "第二批"}[k]) || strings.Count(hint, "25级匹配") != 2 {
				t.Errorf("stage %d unexpected preview %q", k, hint)
			}
		})
		cl.take()
		offer, _ := exTalk(w, cl, id, n)
		if offer == nil || !strings.Contains(offer.Text, "交出以下 2 只") {
			t.Fatalf("offer %d %+v", k, offer)
		}
		if !strings.Contains(offer.Text, "Lv25") || !strings.Contains(offer.Text, "第") {
			t.Fatal("missing preview")
		}
		if k == 0 {
			exReply(w, cl, id, n, offer, BtnNo)
			w.Do(func() {
				if w.countItem(w.players[id], 2607) != 0 {
					t.Error("cancel consumed fish")
				}
			})
			offer, _ = exTalk(w, cl, id, n)
			if offer == nil || !strings.Contains(offer.Text, "交出以下 2 只") {
				t.Fatal("cancel changed offer")
			}
		}
		win, _ := exReply(w, cl, id, n, offer, BtnYes)
		if win == nil || win.Seq == offer.Seq {
			t.Fatal("no reply")
		}
		exReply(w, cl, id, n, win, BtnOK)
		w.Do(func() {
			p := w.players[id]
			t.Log(k, p.eventNow(35), p.eventDone(35), w.countItem(p, 2607), p.pets.freeCount())
			if (k == 0) != (w.countItem(p, 2607) == 1) {
				t.Error("token")
			}
		})
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		p := w.players[id]
		if !strings.Contains(w.katanFishHint(p), "捉鱼已完成") {
			t.Error("guide regressed after reload")
		}
		if !p.eventDone(35) || w.hasItem(p, 2607) {
			t.Error("flag")
		}
		for _, pet := range p.pets.Pets {
			if pet != nil && pet.TempNo == 171 && pet.Level == 1 && pet.EnemyID == 93 && pet.Owner == p.char.ID && !pet.EventPet && !pet.KatanCatch {
				t.Log("reward", pet.Name)
				return
			}
		}
		t.Error("no 93")
	})
}

func checkStoredFish(t *testing.T, e *entity, temp int) {
	t.Helper()
	if len(e.pets.Pool) != 1 {
		t.Fatal("stored roster changed")
	}
	p := e.pets.Pool[0]
	if p == nil || p.Owner != e.char.ID || p.TempNo != temp || p.Level != 25 || p.FreeName != "旧伙伴" || p.KatanCatch {
		t.Fatal("lost or reassigned stored companion")
	}
}
