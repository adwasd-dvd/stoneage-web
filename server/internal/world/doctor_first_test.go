package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

var firstDoctorRewards = []int{1350, 1351, 1352, 1354, 700, 1455, 1102, 1122}

func TestDoctorFirstExchange(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "sainasu/event/event15_1")
	for i, reward := range firstDoctorRewards {
		t.Run(fmt.Sprint(reward), func(t *testing.T) {
			c, cl := besideNPC(t, w, db, fmt.Sprintf("haru%d", i), n)
			id := int(c.ID)
			exChar(w, id, func(p *entity) { p.char.Level = 30 })
			win, _ := exTalk(w, cl, id, n)
			if win == nil || win.Seq != seqExReqMain {
				t.Fatalf("first request %+v", win)
			}
			exReply(w, cl, id, n, win, BtnYes)
			exChar(w, id, func(p *entity) {
				if !p.eventNow(15) || p.eventDone(15) {
					t.Error("not accepted")
				}
			})
			young := givePet(t, w, id, g.Battle.Enemies[172], 14)
			slot := givePet(t, w, id, g.Battle.Enemies[173], 15)
			old := givePet(t, w, id, g.Battle.Enemies[173], 18)
			offer := func() {
				win, _ = exTalk(w, cl, id, n)
				if win == nil || !strings.Contains(win.Text, fmt.Sprintf("第%d栏", slot+1)) || !strings.Contains(win.Text, "Lv15") {
					t.Fatalf("wrong hand-in preview %+v", win)
				}
			}
			check := func(done bool) {
				exChar(w, id, func(p *entity) {
					if p.eventDone(15) != done || p.eventNow(15) == done || (p.pets.Pets[slot] == nil) != done || p.pets.Pets[young] == nil || p.pets.Pets[young].Level != 14 || p.pets.Pets[old] == nil || p.pets.Pets[old].Level != 18 {
						t.Error("pet selection or event flags changed")
					}
					for _, item := range firstDoctorRewards {
						if w.countItem(p, item) != boolInt(done && item == reward) {
							t.Errorf("reward %d got %d", item, w.countItem(p, item))
						}
					}
				})
			}
			offer()
			exReply(w, cl, id, n, win, BtnNo)
			check(false)
			confirm := func() {
				offer()
				thanks, _ := exReply(w, cl, id, n, win, BtnYes)
				if thanks == nil {
					t.Fatal("missing thanks")
				}
				check(false)
				var seed uint64
				for rand.New(rand.NewPCG(seed, 0)).IntN(len(firstDoctorRewards)) != i {
					seed++
				}
				w.Do(func() { w.rnd = rand.New(rand.NewPCG(seed, 0)) })
				exReply(w, cl, id, n, thanks, BtnOK)
			}
			if i == 0 {
				exChar(w, id, func(p *entity) {
					for j := data.EquipSlots; j < data.ItemSlots; j++ {
						p.inv[j] = w.newItem(g.Items[2752])
					}
					w.itemsChanged(p)
				})
				confirm()
				check(false)
				exChar(w, id, func(p *entity) { p.inv[data.ItemSlots-1] = nil; w.itemsChanged(p) })
			}
			confirm()
			check(true)
			<-w.Leave(id, cl)
			if !w.Flush(5 * time.Second) {
				t.Fatal("flush")
			}
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(row, cl)
			check(true)
			exChar(w, id, func(p *entity) { w.placeOnFloor(p, n.floor, n.x+1, n.y, 2) })
			win, _ = exTalk(w, cl, id, n)
			if win == nil || win.Seq != seqExReqMain {
				t.Fatalf("second request %+v", win)
			}
			exReply(w, cl, id, n, win, BtnYes)
			exChar(w, id, func(p *entity) {
				if !p.eventNow(16) || !p.eventDone(15) {
					t.Error("missing second assignment")
				}
			})
			<-w.Leave(id, cl)
		})
	}
}

func TestDoctorFirstResident(t *testing.T) {
	for _, mode := range []string{"both", "old", "interrupted", "katan", "local"} {
		t.Run(mode, func(t *testing.T) { replayFirstDoctor(t, mode) })
	}
}
func replayFirstDoctor(t *testing.T, mode string) {
	if os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA") == "" || os.Getenv("STONEAGE_SCRIPT_TEST_DATA") == "" {
		t.Skip("requires fishing and script packs")
	}
	g, err := data.Load(os.Getenv("STONEAGE_TEST_DATA"))
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "haru.db"))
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
	w.EnableAIResidentExpeditions()
	w.RecordAIHistory = true
	w.EnableResidentPetSwap()
	if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	a := w.aiActors.profiles[aiCompanionProfiles]
	e := w.placeAIActor(a, 2000, 65, 58)
	r := a.resident
	r.circuit = &fishingCircuit
	now := w.now()
	w.now = func() time.Time { return now }
	w.Rules.ShareExp = true
	e.char.Level, e.char.Charm, e.char.Gold = 120, 100, 36000
	e.char.Str, e.char.Vital, e.char.Tgh, e.char.Dex = 350, 100, 200, 100
	e.char.HP, e.char.MP = w.maxHPMP(e)
	en := 308
	if mode == "old" {
		en = 307
	}
	pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[en], 65, 15), e.char.ID)
	pet.HP = w.petMaxHP(pet)
	pet.VariableAI = 10000
	pet.Skills[0] = 626
	e.pets.Pets[0] = pet
	e.pets.Battle = 0
	e.pets.Ride = -1
	e.char.Gold = w.residentProtectedGold(e) + 9499
	if w.firstDoctorChoice(e).value > 0 {
		t.Fatal("insufficient fare")
	}
	e.char.Gold = 36000
	e.pets.Pets[PetSlots-1] = petFromFighter(enemyFighter(w, g.Battle.Enemies[173], 17, 15), e.char.ID)
	if w.firstDoctorChoice(e).value > 0 {
		t.Fatal("recruited with an eligible old pet")
	}
	e.pets.Pets[PetSlots-1] = nil
	n := w.doctorNPC()
	if n == nil {
		t.Fatal("missing Haru")
	}
	original := n.npc
	for _, event := range []string{"EVENT:LV>9", "EVENT:LV>15&ENDEV=15", "DelPet:PET>29-191*1"} {
		def := *original
		def.Arg = strings.Replace(def.Arg, event, event+"|DelStone:10000", 1)
		n.npc = &def
		if def.Arg == original.Arg || w.doctorNPC() != nil || w.firstDoctorChoice(e).value > 0 {
			t.Fatal("authorized changed doctor", event)
		}
	}
	n.npc = original
	if mode == "katan" {
		w.addItem(e.inv, w.newItem(g.Items[13070]))
	} else if mode == "local" {
		w.placeOnFloor(e, 1400, 74, 104, 0)
		e.setEventNow(15)
		w.addItem(e.inv, w.newItem(g.Items[13062]))
	}
	w.chooseResidentIntent(e)
	bid := residentSelectedBid(r.intent)
	if bid.Quest != doctorQuest || !w.runResidentScoredAction(e, bid) {
		t.Fatalf("bid %s/%s choice %v", bid.Goal, bid.Quest, w.residentDoctorChoice(e))
	}
	var caught *Pet
	fights := 0
	for i := 0; i < 10000; i++ {
		now = now.Add(time.Second)
		e.stepTokens = 2
		ft := e.fight
		floor := e.floor
		w.stepAIActors(now, true, false, false)
		w.tickConfiguredFieldRecovery()
		w.tickPlayerAssistTasks()
		if ft != nil && e.fight == nil {
			fights++
		}
		if floor != e.floor {
			t.Log("travel", i, e.floor, e.x, e.y, e.char.Gold)
		}
		if r.doctorFirst != nil && r.doctorFirst.caught != nil && caught == nil {
			caught = r.doctorFirst.caught
			t.Log("captured", caught.TempNo, caught.Level, fights)
		}
		if mode == "interrupted" && caught != nil && e.floor == 11006 && chebyshev(e, w.doctorNPC()) == 1 && r.doctorFirst != nil && e.fight == nil {
			if w.firstDoctorTalk(e, &doctorFirstTrip{caught: pet}) {
				t.Fatal("authorized the wrong pet")
			}
			n := w.doctorNPC()
			original := n.npc
			for _, change := range []string{"700", doctorFirstPool + "|DelStone:10000", doctorFirstPool + "|GetItem:700"} {
				def := *original
				def.Arg = strings.Replace(def.Arg, doctorFirstPool, change, 1)
				if def.Arg == original.Arg {
					t.Fatal("unchanged reward fixture")
				}
				n.npc = &def
				gold := e.char.Gold
				if w.firstDoctorTalk(e, r.doctorFirst) || e.eventDone(15) || !e.eventNow(15) || e.char.Gold != gold {
					t.Fatal("accepted changed reward or payment")
				}
			}
			n.npc = original
			break
		}
		if r.doctorFirst == nil {
			break
		}
	}
	rewards := 0
	for _, id := range firstDoctorRewards {
		rewards += w.countItem(e, id)
	}
	t.Log("result", e.floor, e.x, e.y, e.char.Gold, e.eventNow(15), e.eventDone(15), e.eventNow(16), rewards, r.doctorFirst, a.goal, fights)
	if mode == "interrupted" {
		if caught == nil || e.floor != 11006 || !e.eventNow(15) || e.eventDone(15) || rewards != 0 {
			t.Fatal("invalid interruption")
		}
	} else if caught == nil || caught.TempNo != 74 || caught.GetLevel < 15 || !e.eventDone(15) || e.eventNow(15) || !e.eventNow(16) || rewards != 1 || e.pets.Pets[0] != pet || e.floor != 11006 {
		t.Log("diagnostic", e.char.HP, e.pets.Battle, e.pets.Ride, pet.HP, w.petLoyalty(e, pet), w.freeBagSlots(e), e.pets.freeCount(), w.doctorFirstHuntReady(e))
		for _, h := range a.history {
			if h.Kind == "恐龙博士①" {
				t.Log(h.Text)
			}
		}
		t.Fatal("first assignment incomplete")
	}
	if mode == "katan" || mode == "local" {
		if caught.GetLevel > 16 || w.hasItem(e, 13070) || e.char.Gold < 34000 {
			t.Fatal("wrong area or fare", caught.GetLevel, e.char.Gold)
		}
	}
	if mode == "interrupted" && r.doctorFirst == nil {
		t.Fatal("missed hand-in interruption")
	}
	if mode == "old" && (r.doctorOut != nil || w.doctorOutboundReady(e)) {
		t.Fatal("risked existing Beluka")
	}
	if mode == "both" {
		var baby *Pet
		for i := 0; i < 20000 && !e.eventDone(16); i++ {
			now = now.Add(time.Second)
			e.stepTokens = 2
			ft := e.fight
			w.stepAIActors(now, true, false, false)
			w.tickConfiguredFieldRecovery()
			w.tickPlayerAssistTasks()
			if ft != nil && e.fight == nil {
				fights++
			}
			if r.doctorPet != nil {
				baby = r.doctorPet
			}
			if r.doctorOut == nil && r.doctorTraining == nil && r.sharedAssist == nil && e.assistTask == nil {
				break
			}
		}
		t.Log("both", e.floor, e.x, e.y, e.char.Gold, e.eventDone(16), fights, w.freeBagSlots(e))
		if !e.eventDone(16) || e.eventNow(16) || baby == nil || baby.GetLevel != 1 || baby.Level < 30 || e.floor != 11006 || e.pets.Pets[0] != pet {
			t.Fatal("second incomplete")
		}
	}
	w.saveAIActor(e)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	next.EnableAIResidentExpeditions()
	profile := next.aiActors.profiles[aiCompanionProfiles]
	saved := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
	if saved.char.Gold != e.char.Gold || saved.eventDone(15) != (mode != "interrupted") || saved.eventNow(15) != (mode == "interrupted") || saved.eventDone(16) != (mode == "both") || saved.eventNow(16) != (mode == "old" || mode == "katan" || mode == "local") || saved.aiActor.resident.doctorFirst != nil {
		t.Fatal("progress changed after reload")
	}
	if saved.pets.Pets[0] == nil || saved.pets.Pets[0].TempNo != pet.TempNo {
		t.Fatal("original battle pet lost")
	}
	for _, id := range firstDoctorRewards {
		if w.countItem(e, id) != next.countItem(saved, id) {
			t.Fatalf("reward changed after reload %d", id)
		}
	}
	first, second := 0, 0
	for i, p := range saved.pets.Pets {
		if p != nil && p.TempNo == 74 {
			first++
			if !next.residentPetSaleProtected(saved, i) {
				t.Fatal("unprotected first catch")
			}
		}
		if p != nil && p.EnemyID == 95 {
			second++
		}
	}
	if first != boolInt(mode == "interrupted") || second != boolInt(mode == "both") {
		t.Fatalf("unexpected pets after reload %d %d", first, second)
	}
}
