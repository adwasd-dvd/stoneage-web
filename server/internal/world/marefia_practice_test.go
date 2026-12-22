package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// New initializes moving vehicles and time-dependent NPCs from the host clock.
// Align their initial state before starting a simulated login.
func setPracticeClock(w *World, at *time.Time) {
	w.now = func() time.Time { return *at }
	w.updateTimeMen()
	for _, n := range w.buses {
		b := n.bus
		b.at, b.lastLoop, b.nextLoop = *at, *at, at.Add(w.busInterval(b))
	}
}

func TestResidentMarefiaFirstPractice(t *testing.T) { residentFirstPractice(t, savedPoints) }
func TestResidentMarefiaPaidReturn(t *testing.T)    { residentFirstPractice(t, paidReturn) }

type quarryScenario int

const (
	savedPoints quarryScenario = iota
	paidReturn
	noSavings
	liveLedger
)

func TestResidentMarefiaQuarryLedger(t *testing.T) { residentFirstPractice(t, liveLedger) }

func (scenario quarryScenario) unfunded() bool {
	return scenario == noSavings || scenario == liveLedger
}

func (scenario quarryScenario) resumeLedger(t *testing.T, w *World) {
	t.Helper()
	if scenario == liveLedger {
		if w.aiActors.profiles[aiCompanionProfiles].resident.ledger.Score == nil {
			t.Fatal("missing saved behavior score before v2 startup")
		}
		w.EnableResidentScoreV2()
	}
}

func TestResidentMarefiaQuarryBudget(t *testing.T) { residentFirstPractice(t, noSavings) }
func residentFirstPractice(t *testing.T, scenario quarryScenario) {
	for _, tc := range []struct{ fixed, visitor, walk, loss bool }{
		{}, {fixed: true}, {walk: true}, {walk: true, fixed: true}, {walk: true, visitor: true}, {walk: true, loss: true},
	} {
		if scenario != savedPoints && (!tc.walk || tc.fixed || tc.loss || tc.visitor) {
			continue
		}
		fixed := tc.fixed
		w, db, g := setup(t)
		// Advance one clock through the simulated logins. A new World must
		// see the same instant when loading the saved resident.
		now := time.Date(2026, time.December, 18, 2, 0, 0, 0, time.UTC)
		var veteran int
		w.Do(func() { start := now; setPracticeClock(w, &start) })
		loadSealLibrary(t, w, true)
		w.Do(func() {
			clock := w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			w.Rules.EncounterRate = 1
			w.Rules.ShareExp = true
			w.rnd = rand.New(rand.NewPCG(2087, 1))
			p := w.aiActors.profiles[aiCompanionProfiles]
			for _, o := range w.aiActors.profiles {
				o.suspended = true
			}
			p.suspended = false
			if fixed {
				if !strings.HasSuffix(p.key, ":reef") {
					t.Error("unexpected profile")
					return
				}
				w.EnableFixedResidentLevelingCampaign()
			}
			e := w.placeAIActor(p, 2000, 49, 48)
			if tc.visitor {
				e.char.Hometown = 0
				p.resident.circuit = &samugirCircuit
			}
			e.char.Level = 80
			if fixed {
				e.char.Trans, e.char.Level = 1, 70
			}
			e.char.Points = 0
			e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
			e.char.Gold = 50000
			e.char.Charm = 100
			e.char.HP, e.char.MP = w.maxHPMP(e)
			e.inv = &inventory{}
			for j := 0; j < 10; j++ {
				w.addItem(e.inv, w.newItem(g.Items[1506]))
			}
			e.pets = parsePets("")
			pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
			pet.HP = w.petMaxHP(pet)
			pet.VariableAI = 10000
			veteran = pet.TempNo
			e.pets.Pets[2], e.pets.Battle = pet, 2
			w.publishPets(e)
			e.setEventDone(4)
			e.setEventDone(69)
			e.setEventNow(70)
			if scenario == liveLedger {
				// Start at the fixture's level. Do not award 79 artificial level-ups.
				p.char = e.char
				w.EnableResidentScoreV2()
				if r := p.resident; r.ledger.Score == nil || r.netPoints() != residentScoreStart || r.ledger.Score.Level != e.char.Level {
					t.Error("unexpected opening balance", r.netPoints())
					return
				}
			}
			battles, last := 0, 0
			training, ready, walking := false, false, false
			for i := 0; i < 14000; i++ {
				if e.fight != nil {
					battles++
					if q := w.petAt(e, e.pets.Battle); q != nil && q.TempNo == transPetRebel && p.resident.intent.Goal == "pet" {
						if !training && (residentSelectedBid(p.resident.intent).trainee != q || w.aiActorSnapshot(e, e.char).Intent != nil) {
							t.Error("practice requires a live decision")
							return
						}
						training = true
					}
					room := e.fight.room
					for turn := 0; turn < 80 && e.fight != nil; turn++ {
						w.aiBattleCommands(e)
						if e.fight != nil {
							w.tryResolve(room)
						}
					}
				}
				e.stepTokens = StepBurst
				now = now.Add(time.Second)
				w.tickPlayerAssistTasks()
				w.stepAIActors(now, true, false, false)
				if run := p.resident.sharedAssist; run != nil && run.id == mmSamugir {
					walking = true
				}
				var m *Pet
				for _, q := range e.pets.Pets {
					if q != nil && q.TempNo == transPetRebel {
						m = q
					}
				}
				if m != nil && (m.Level != last || m.Level == 10) {
					last = m.Level
					if last == 1 && (!w.residentMarefiaTrainee(e, m) || w.residentPetPracticeTarget(e, m) != 10) {
						t.Error("wrong first leg")
						return
					}
					if last == 1 {
						stale := *m
						if w.stepResidentPetPractice(e) || w.stepResidentPetPracticeFor(e, &stale) {
							t.Error("stale or generic practice selected MM")
							return
						}
					}
					if last == 10 && m.LimitLevel == 15 {
						if !tc.walk || !ready || !walking || e.floor != 1000 || m.Owner != e.char.ID || e.pets.Battle != 2 || e.pets.Pets[2] != pet || !w.hasItem(e, 19624) {
							t.Error("unexpected scenery result", e.floor, ready, walking, e.pets.Battle)
							return
						}
						t.Log("arrived", tc, battles, i)
						w.removeAIActor(p)
						return
					}
					if !ready && last == 10 && e.pets.Battle == 2 && e.fight == nil {
						floor, next := w.marefiaScenery(m.TempNo, m.Level, e.floor)
						if !training || battles == 0 || m.LimitLevel != 10 || floor != 1000 || next != 15 || !strings.Contains(w.residentMarefiaPlan(e), "1000") || w.residentMarefiaTrainee(e, m) || e.pets.Pets[2] != pet || !w.hasItem(e, 19624) {
							t.Error("bad handoff", battles, w.residentMarefiaPlan(e))
							return
						}
						t.Log("campaign", fixed, "encounters", battles, "steps", i)
						ready = true
						if tc.walk {
							continue
						}
						w.removeAIActor(p)
						return
					}
				}
			}
			t.Error("resident stalled", fixed, last, battles, e.floor, p.goal, e.pets.Battle)
		})
		if t.Failed() {
			return
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush failed")
		}
		next := New(g, db, slog.Default(), 1)
		setPracticeClock(next, &now)
		defer close(next.saves)
		defer next.Flush(8 * time.Second)
		if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		scenario.resumeLedger(t, next)
		profile := next.aiActors.profiles[aiCompanionProfiles]
		e := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
		if !next.hasItem(e, 19624) || e.pets.Battle != 2 || e.pets.Pets[2] == nil || e.pets.Pets[2].TempNo != veteran {
			t.Error("lost progress at resident reload", tc, e.pets.Battle, next.residentMarefiaPlan(e))
		}
		if tc.walk {
			found := false
			for _, m := range e.pets.Pets {
				if m != nil && m.TempNo == transPetRebel && m.Level == 10 && m.LimitLevel == 15 && m.Owner == e.char.ID {
					found = true
				}
			}
			if !found || e.floor != 1000 || tc.visitor && profile.resident.circuit.villageFloor != 1000 {
				t.Error("lost cap, location or hometown", tc)
			}
		} else if !strings.Contains(next.residentMarefiaPlan(e), "1000") {
			t.Error("lost destination")
		}
		if !tc.walk {
			continue
		}
		w = next
		if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		if fixed {
			w.EnableFixedResidentLevelingCampaign()
		}
		for _, o := range w.aiActors.profiles {
			o.suspended = true
		}
		profile.suspended = false
		w.Rules.EncounterRate = 1
		w.Rules.ShareExp = true
		w.rnd = rand.New(rand.NewPCG(2097, 1))

		var spirit *Pet
		for _, m := range e.pets.Pets {
			if m != nil && m.TempNo == transPetRebel {
				spirit = m
			}
		}
		r := profile.resident

		if spirit == nil {
			t.Fatal("missing MM")
		}
		guards, fights := 0, 0
		viaVillage := false
		var crowd []*entity
		cleared := false
		if tc.visitor || fixed {
			for range 81 {
				crowd = append(crowd, w.putGround(1400, 72, 107, "gold", "", 0, &ground{gold: 1}))
			}
		}
		interrupted := false
		injured := false
		bridgeWound := false
		steps := 11000
		if tc.loss {
			steps = 30000
		}
		var lostAt time.Time
		resumed := false
		for i := 0; i < steps && spirit.LimitLevel != 20; i++ {
			if !lostAt.IsZero() && r.sharedAssist != nil && r.sharedAssist.id == mmKatanFromCamp && e.char.HP != 1 && !resumed {
				if now.Before(lostAt.Add(residentSharedAssistCooldown)) || !w.hasItem(e, 19624) || spirit.Owner != e.char.ID || !e.eventDone(70) || e.party != nil {
					t.Fatal("unsafe Katan restart", i, e.floor, e.char.HP)
				}
				resumed = true
				t.Log("MM route selected again", i, e.floor, e.x, e.y)
			}
			if e.fight != nil {
				room := e.fight.room
				if room.npc != nil && isKatanBridgeGuard(room.npc) {
					guards++
					if tc.loss {
						t.Log("bridge challenge", guards, i, profile.goal, r.lastScript)
					}
					if tc.loss && guards == 1 {
						if r.sharedAssist == nil || r.sharedAssist.id != mmKatanFromCamp {
							t.Fatal("unexpected first guard objective")
						}
						weakenBridgeTeam(e)
					} else if tc.loss && (lostAt.IsZero() || now.Before(lostAt.Add(residentSharedAssistCooldown))) {
						t.Fatal("guard retried without recovery")
					}
					if !viaVillage || e.floor != 100 || e.x != 472 || e.y != 298 || room.npc.name != "坏心眼的愿藏" || spirit.Level != 15 || spirit.LimitLevel != 15 || e.pets.Battle != 2 {
						t.Fatal("unexpected crossing", tc, room.npc.name, e.floor, e.x, e.y, e.pets.Battle)
					}
				} else if w.petAt(e, e.pets.Battle) == spirit {
					fights++
				}
				for turn := 0; turn < 80 && e.fight != nil; turn++ {
					w.aiBattleCommands(e)
					if e.fight != nil {
						w.tryResolve(room)
					}
				}
			}
			if tc.loss && guards == 1 && lostAt.IsZero() && e.fight == nil {
				if !w.bridgeResting(e) || r.defeats != 1 || e.char.HP != 1 || spirit.LimitLevel != 15 {
					t.Fatal("missing defeat", e.floor, e.char.HP, r.defeats)
				}
				lostAt = now
			}
			if tc.visitor && !bridgeWound && guards == 0 && e.floor == 100 && e.x == 472 && e.y == 298 {
				e.char.HP = w.stats(e).MaxHP * 85 / 100
				bridgeWound = true
			}
			if fixed && !injured && spirit.Level == 15 && e.floor == 100 && e.pets.Battle == 2 {
				veteranPet := w.petAt(e, 2)
				veteranPet.HP = w.petMaxHP(veteranPet) * 85 / 100
				injured = true
			}
			if fixed && !cleared && r.katanTalk.crowded == sceneryCrowdLimit {
				if r.sharedAssist != nil || !profile.nextStep.Equal(now.Add(15*time.Second)) || spirit.LimitLevel != 15 {
					t.Fatal("shared timeout missing final observation", profile.nextStep.Sub(now))
				}
				for _, o := range crowd {
					w.removeGround(o)
				}
				cleared = true
			}
			if tc.visitor && r.katanTalk.crowded == 7 && !interrupted {
				if r.sharedAssist == nil || spirit.LimitLevel != 15 {
					t.Fatal("crowded landing abandoned or incorrectly raised")
				}
				w.removeAIActor(profile)
				if !w.Flush(8 * time.Second) {
					t.Fatal("interrupted flush")
				}
				w.startAIResident(profile)
				e = profile.entity
				if e == nil {
					t.Fatal("wake missing")
				}
				if r.katanTalk.pet != nil || !w.resumeSceneryTalk(e) || r.katanTalk.crowded != 1 {
					t.Fatal("roster wake lost pending Katan talk", e.floor, e.x, e.y)
				}
				w.RecordAIHistory = true
				for range sceneryCrowdLimit - 2 {
					if !w.resumeSceneryTalk(e) {
						t.Fatal("stopped before crowd limit")
					}
				}
				if w.resumeSceneryTalk(e) || w.resumeSceneryTalk(e) || len(profile.history) == 0 || profile.history[len(profile.history)-1].Kind != "卡坦解限未完成" {
					t.Fatal("crowd timeout unrecorded")
				}
				w.removeAIActor(profile)
				if !w.Flush(8 * time.Second) {
					t.Fatal("wake flush")
				}
				w = New(g, db, slog.Default(), 1)
				setPracticeClock(w, &now)
				defer close(w.saves)
				defer w.Flush(8 * time.Second)
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				scenario.resumeLedger(t, w)
				if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
					t.Fatal(err)
				}
				w.EnableAIResidentExpeditions()
				profile = w.aiActors.profiles[aiCompanionProfiles]
				r = profile.resident
				occupant := w.putGround(1400, 72, 107, "pet", "", 0, &ground{pet: w.petFromEnemy(g.Battle.Enemies[1])})
				w.startAIResident(profile)
				e = profile.entity
				if e == nil || e.x == 72 && e.y == 107 {
					t.Fatal("expected alternate landing")
				}
				w.removeAIActor(profile)
				if !w.Flush(8*time.Second) || profile.char.X == 72 && profile.char.Y == 107 {
					t.Fatal("fallback position not saved")
				}
				w.startAIResident(profile)
				e = profile.entity
				if e == nil {
					t.Fatal("second wake missing")
				}
				spirit = nil
				for _, m := range e.pets.Pets {
					if m != nil && m.TempNo == transPetRebel {
						spirit = m
					}
				}
				if spirit == nil || spirit.LimitLevel != 15 || e.floor != 1400 {
					t.Fatal("lost pending arrival")
				}
				testDisplacedKatan(t, w, e, spirit, occupant)
				interrupted = true
				break
			}
			if e.floor == 1000 && spirit.Level == 15 && spirit.LimitLevel == 15 {
				viaVillage = true
			}
			e.stepTokens = StepBurst
			now = now.Add(time.Second)
			w.tickPlayerAssistTasks()
			// tickPlayerAssistTasks may have opened the bridge fight. The loop
			// above must observe it before the AI can win in a single turn.
			observeGuard := e.fight != nil && isKatanBridgeGuard(e.fight.room.npc)
			w.stepAIActors(now, !observeGuard, false, false)
		}
		if fixed != cleared || tc.visitor != bridgeWound || fixed != injured || (!tc.loss && guards != 1) || tc.loss && (!resumed || guards < 2) || fights == 0 || tc.visitor != interrupted || !interrupted && r.lastScript != mmKatanFromCamp || e.floor != 1400 || e.x != 72 || e.y != 107 || spirit.Level != 15 || spirit.LimitLevel != 20 || e.pets.Battle != 2 {
			t.Fatal("Katan handoff", tc, guards, fights, r.lastScript, e.floor, e.x, e.y, spirit.Level, spirit.LimitLevel, e.pets.Battle)
		}
		w.removeAIActor(profile)
		if !w.Flush(8 * time.Second) {
			t.Fatal("Katan flush")
		}
		after := New(g, db, slog.Default(), 1)
		setPracticeClock(after, &now)
		defer close(after.saves)
		defer after.Flush(8 * time.Second)
		if err := after.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		scenario.resumeLedger(t, after)
		p := after.aiActors.profiles[aiCompanionProfiles]
		landed := after.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if landed.floor != 1400 || landed.x != 72 || landed.y != 107 || !after.hasItem(landed, 19624) || landed.pets.Battle != 2 || landed.pets.Pets[2] == nil || landed.pets.Pets[2].TempNo != veteran {
			t.Fatal("lost Katan arrival", tc)
		}
		mmSlot := -1
		for slot, m := range landed.pets.Pets {
			if m != nil && m.TempNo == transPetRebel && m.Owner == landed.char.ID && m.Level == 15 && m.LimitLevel == 20 {
				mmSlot = slot
			}
		}
		if mmSlot < 0 {
			t.Fatal("lost Katan cap", tc)
		}
		if !fixed && !tc.loss {
			practiceAfterKatan(t, after, landed, mmSlot, tc.visitor, scenario)
		}
	}
}

func practiceAfterKatan(t *testing.T, after *World, landed *entity, mmSlot int, walk bool, scenario quarryScenario) {
	t.Helper()
	p := landed.aiActor
	if _, err := after.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	after.EnableAIResidentExpeditions()
	for _, o := range after.aiActors.profiles {
		o.suspended = o != p
	}
	after.Rules.ShareExp = true
	after.Rules.EncounterRate = 1
	after.rnd = rand.New(rand.NewPCG(2113, 1))
	now := after.now()
	after.now = func() time.Time { return now }
	// Supply a feather or the walking accessory, never the landing.
	itemID := 13061
	if walk {
		itemID = 18546
	}
	ticket := after.addItem(landed.inv, after.newItem(after.game.Items[itemID]))
	if ticket < 0 {
		t.Fatal("no room for return item")
	}
	after.healPets(landed)
	landed.char.HP = after.stats(landed).MaxHP
	m := landed.pets.Pets[mmSlot]
	if m == nil || m.TempNo != transPetRebel {
		t.Fatal("missing spirit")
	}
	fights := 0
	returned, walking := false, false
	guardFights := 0
	for i := 0; i < 40000; i++ {
		if landed.fight != nil {
			if npc := landed.fight.room.npc; npc != nil && isKatanBridgeGuard(npc) {
				guardFights++
			}
			if after.petAt(landed, landed.pets.Battle) == m && m.Level >= 16 && p.resident.intent.Goal == "pet" {
				fights++
			}
			room := landed.fight.room
			for turn := 0; turn < 80 && landed.fight != nil; turn++ {
				after.aiBattleCommands(landed)
				if landed.fight != nil {
					after.tryResolve(room)
				}
			}
		}
		landed.stepTokens = StepBurst
		now = now.Add(time.Second)
		after.tickPlayerAssistTasks()
		after.stepAIActors(now, true, false, false)
		if run := p.resident.script; run != nil && run.entryID == katanSamugirWalk && run.travelQuest == katanPracticeTrip {
			walking = true
		}
		if !returned && (!walking || p.resident.script == nil) && landed.floor != 1400 && !(walking && landed.floor == 100) {
			if landed.floor != 1000 || walking != walk || m.Level != 15 || m.LimitLevel != 20 || !after.hasItem(landed, 19624) || (!walk && (landed.x != 92 || landed.y != 99 || landed.inv[ticket] != nil)) {
				t.Fatal("bad return", walk, i, landed.floor, landed.x, landed.y, p.goal, p.resident.intent.Goal, walking, guardFights)
			}
			if walk && (p.resident.lastScript != katanSamugirWalk || !after.hasItem(landed, 18546)) {
				t.Fatal("walk did not finish", p.resident.lastScript)
			}
			returned = true
			t.Log("returned", walk, i, p.goal, guardFights)
		}
		if m.Level == 20 && landed.pets.Battle == 2 && landed.fight == nil {
			break
		}
	}
	if !returned || walk && guardFights != 1 || fights == 0 || m.Level != 20 || m.LimitLevel != 20 || landed.pets.Battle != 2 || after.residentMarefiaTrainee(landed, m) {
		t.Fatal("20 training", fights, m.Level, m.HP, landed.floor, landed.x, landed.y, p.goal, landed.pets.Battle, after.residentPetPracticeOffer(landed))
	}
	if plan := after.residentMarefiaPlan(landed); !strings.Contains(plan, "1200") || !strings.Contains(plan, "25") {
		t.Fatal(plan)
	}
	t.Log("20 practice", fights, after.residentMarefiaPlan(landed))
	after.removeAIActor(p)
	if !after.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	reload := New(after.game, after.db, slog.Default(), 1)
	setPracticeClock(reload, &now)
	defer close(reload.saves)
	defer reload.Flush(8 * time.Second)
	if err := reload.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	scenario.resumeLedger(t, reload)
	pr := reload.aiActors.profiles[aiCompanionProfiles]
	back := reload.placeAIActor(pr, pr.char.Floor, pr.char.X, pr.char.Y)
	if q := back.pets.Pets[mmSlot]; q == nil || q.TempNo != transPetRebel || q.Owner != back.char.ID || q.Level != 20 || q.LimitLevel != 20 || back.pets.Battle != 2 || !reload.hasItem(back, 19624) {
		t.Fatal("lost 20 training")
	}
	if walk {
		if !reload.hasItem(back, 18546) {
			t.Fatal("lost walking accessory")
		}
		return
	}
	if _, err := reload.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	reload.EnableAIResidentExpeditions()
	for _, o := range reload.aiActors.profiles {
		o.suspended = o != pr
	}
	reload.Rules.ShareExp = true
	reload.Rules.EncounterRate = 1
	reload.rnd = rand.New(rand.NewPCG(2116, 1))

	spirit := back.pets.Pets[mmSlot]
	picked := false
	for i := 0; i < 6000 && spirit.LimitLevel == 20; i++ {
		if back.fight != nil {
			room := back.fight.room
			for turn := 0; turn < 80 && back.fight != nil; turn++ {
				reload.aiBattleCommands(back)
				if back.fight != nil {
					reload.tryResolve(room)
				}
			}
		}
		back.stepTokens = StepBurst
		now = now.Add(time.Second)
		reload.tickPlayerAssistTasks()
		reload.stepAIActors(now, true, false, false)
		if run := pr.resident.sharedAssist; run != nil && run.id == mmKelFromCamp {
			picked = true
		}
	}
	if !picked || back.floor != 1200 || back.x != 48 || back.y != 37 || spirit.Level != 20 || spirit.LimitLevel != 25 || back.pets.Pets[mmSlot] != spirit || back.pets.Battle != 2 {
		t.Fatal("Kel handoff", picked, back.floor, back.x, back.y, spirit.Level, spirit.LimitLevel, back.pets.Battle, pr.goal, pr.resident.lastScript)
	}
	reload.removeAIActor(pr)
	if !reload.Flush(8 * time.Second) {
		t.Fatal("Kel flush")
	}
	end := New(after.game, after.db, slog.Default(), 1)
	setPracticeClock(end, &now)
	defer close(end.saves)
	defer end.Flush(8 * time.Second)
	if err := end.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	scenario.resumeLedger(t, end)
	profile := end.aiActors.profiles[aiCompanionProfiles]
	arrived := end.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
	if q := arrived.pets.Pets[mmSlot]; arrived.floor != 1200 || q == nil || q.Owner != arrived.char.ID || q.TempNo != transPetRebel || q.Level != 20 || q.LimitLevel != 25 || arrived.pets.Battle != 2 || !end.hasItem(arrived, 19624) {
		t.Fatal("lost resident 20/25")
	}
	if _, err := end.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	end.EnableAIResidentExpeditions()
	for _, o := range end.aiActors.profiles {
		o.suspended = o != profile
	}
	end.Rules.ShareExp = true
	end.Rules.EncounterRate = 1
	end.rnd = rand.New(rand.NewPCG(2129, 1))
	end.healPets(arrived)
	arrived.char.HP = end.stats(arrived).MaxHP
	// Pack the onward solo feather with the Kel supplies, keeping room for drops.
	if end.addItem(arrived.inv, end.newItem(end.game.Items[13065])) < 0 {
		t.Fatal("no room for airport feather")
	}
	for range 15 {
		if end.freeBagSlots(arrived) <= 5 {
			break
		}
		end.addItem(arrived.inv, end.newItem(end.game.Items[1506]))
	}
	mm := arrived.pets.Pets[mmSlot]
	if end.residentPetPracticeOffer(arrived) != mmSlot {
		t.Fatal("missing practice after Kel")
	}
	checkKelPracticeAdmission(t, end, arrived, mmSlot)
	home := end.elderPos(arrived)
	count := 0
	for i := 0; i < 15000; i++ {
		if arrived.fight != nil {
			room := arrived.fight.room
			if arrived.pets.Battle == mmSlot && profile.resident.intent.Goal == "pet" {
				if arrived.floor != 10103 || room.practiceArea == nil || room.practiceArea.Index != 81 {
					t.Fatal("outside Kel encounters")
				}
				count++
			}
			for turn := 0; turn < 80 && arrived.fight != nil; turn++ {
				end.aiBattleCommands(arrived)
				if arrived.fight != nil {
					end.tryResolve(room)
				}
			}
		}
		now = now.Add(time.Second)
		arrived.stepTokens = StepBurst
		end.tickPlayerAssistTasks()
		end.stepAIActors(now, true, false, false)
		if mm.Level == 25 && arrived.pets.Battle == 2 && arrived.fight == nil || arrived.floor != 1200 && arrived.floor != 10103 {
			break
		}
	}
	// Once training ends the resident can use the usual return to its recorded home.
	if arrived.floor != home.Floor || arrived.x != home.X || arrived.y != home.Y || count == 0 || mm.Level != 25 || mm.LimitLevel != 25 || arrived.pets.Battle != 2 {
		t.Fatal("resident cave", count, mm.Level, mm.HP, arrived.char.HP, arrived.floor, arrived.x, arrived.y, profile.goal, arrived.pets.Battle)
	}
	t.Log("trained", count)
	if !strings.Contains(end.residentMarefiaPlan(arrived), "5542") {
		t.Fatal("wrong next stop")
	}
	end.removeAIActor(profile)
	if !end.Flush(8 * time.Second) {
		t.Fatal("practice flush")
	}
	last := New(end.game, end.db, slog.Default(), 1)
	setPracticeClock(last, &now)
	defer close(last.saves)
	defer last.Flush(8 * time.Second)
	if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	scenario.resumeLedger(t, last)
	done := last.aiActors.profiles[aiCompanionProfiles]
	e := last.placeAIActor(done, done.char.Floor, done.char.X, done.char.Y)
	if q := e.pets.Pets[mmSlot]; e.floor != home.Floor || e.x != home.X || e.y != home.Y || q == nil || q.Level != 25 || q.LimitLevel != 25 || q.TempNo != transPetRebel || q.Owner != e.char.ID || e.pets.Battle != 2 || !last.hasItem(e, 19624) || !strings.Contains(last.residentMarefiaPlan(e), "5542") {
		t.Fatal("lost resident 25/25")
	}
	if _, err := last.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	last.EnableAIResidentExpeditions()
	for _, o := range last.aiActors.profiles {
		o.suspended = o != done
	}
	if !last.hasItem(e, 13065) {
		t.Fatal("lost carried flight feather")
	}
	last.healPets(e)
	e.char.HP, e.char.MP = last.maxHPMP(e)
	last.Rules.EncounterRate = 0
	gold := e.char.Gold
	mm = e.pets.Pets[mmSlot]
	t.Log("airport departure", e.floor, e.x, e.y, gold, last.residentDiscretionaryGold(e), last.freeBagSlots(e), done.resident.intent.Goal)
	restarts := []int{5001, 31301, 40, 6000, 5540, 5542}
	prev := -1
	for i := 0; i < 2200 && mm.LimitLevel == 25; i++ {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		last.tickBuses()
		last.tickPlayerAssistTasks()
		// Drop the running controller, including at the last step before the
		// native conversation. Recovery must come from the same saved character.
		if len(restarts) > 0 && e.floor == restarts[0] && (e.floor != 5001 || last.hasItem(e, 13065)) && (e.floor != 6000 || e.x == 40 && e.y == 79) && (e.floor != 5542 || e.x == 31 && e.y == 22) {
			from, x, y, cash := e.floor, e.x, e.y, e.char.Gold
			last.removeAIActor(done)
			if !last.Flush(8 * time.Second) {
				t.Fatal("airport flush")
			}
			last = New(end.game, end.db, slog.Default(), 1)
			defer close(last.saves)
			defer last.Flush(8 * time.Second)
			setPracticeClock(last, &now)
			if err := last.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			scenario.resumeLedger(t, last)
			if _, err := last.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
				t.Fatal(err)
			}
			last.EnableAIResidentExpeditions()
			last.Rules.EncounterRate = 0
			done = last.aiActors.profiles[aiCompanionProfiles]
			for _, o := range last.aiActors.profiles {
				o.suspended = o != done
			}
			if from == 6000 {
				last.placeAIActor(last.aiActors.profiles[0], from, x, y)
			}
			last.startAIResident(done)
			e = done.entity
			if e == nil || e.floor != from || from == 6000 && e.x == x && e.y == y || e.char.Gold != cash || e.pets.Battle != 2 || !last.hasItem(e, 19624) {
				t.Fatal("airport wake", from)
			}
			mm = e.pets.Pets[mmSlot]
			if mm == nil || mm.Owner != e.char.ID || mm.Level != 25 || mm.LimitLevel != 25 || mm.TempNo != transPetRebel {
				t.Fatal("airport pet", from)
			}
			t.Log("airport wake", from, x, y, e.x, e.y, cash)
			restarts = restarts[1:]
		}
		last.stepAIActors(now, true, false, false)
		if e.floor == 5000 && prev != 5000 && prev != 5001 && prev != 5005 {
			gold = e.char.Gold
		}
		if prev != e.floor {
			prev = e.floor
			t.Log("airport leg", i, e.floor, e.x, e.y, last.freeBagSlots(e), e.char.Gold)
		}
	}
	if len(restarts) != 0 || mm.LimitLevel != 30 || e.floor != 5542 || gold-e.char.Gold != 3000 || last.countItem(e, 13065) != 1 || !last.hasItem(e, 19624) || e.pets.Battle != 2 || e.pets.Pets[mmSlot] != mm {
		t.Fatal("airport handoff", e.floor, e.x, e.y, mm.LimitLevel, gold-e.char.Gold, done.goal, done.resident.intent.Reason)
	}
	last.removeAIActor(done)
	if !last.Flush(8 * time.Second) {
		t.Fatal("final airport flush")
	}
	saved := New(end.game, end.db, slog.Default(), 1)
	setPracticeClock(saved, &now)
	defer close(saved.saves)
	defer saved.Flush(8 * time.Second)
	if err := saved.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	scenario.resumeLedger(t, saved)
	final := saved.aiActors.profiles[aiCompanionProfiles]
	saved.startAIResident(final)
	re := final.entity
	if re == nil || re.floor != 5542 || re.char.Gold != gold-3000 || saved.countItem(re, 13065) != 1 || re.pets.Battle != 2 || !saved.hasItem(re, 19624) {
		t.Fatal("lost airport arrival")
	}
	if m := re.pets.Pets[mmSlot]; m == nil || m.TempNo != transPetRebel || m.Owner != re.char.ID || m.Level != 25 || m.LimitLevel != 30 {
		t.Fatal("lost 25/30 after airport")
	}

	if _, err := saved.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	saved.EnableAIResidentExpeditions()
	for _, o := range saved.aiActors.profiles {
		o.suspended = o != final
	}
	saved.Rules.ShareExp = true
	saved.Rules.EncounterRate = 1
	saved.RecordAIHistory = true
	saved.healPets(re)
	// Start the return leg without a Kalu ticket. Keep the same medicine
	// load as the earlier replay and room for the purchase.
	// Reuse medicine carried from Kel. Top up a short pack only when there is room for drops.
	for range 14 {
		if saved.freeBagSlots(re) <= 2 {
			break
		}
		if saved.addItem(re.inv, saved.newItem(saved.game.Items[1506])) < 0 {
			t.Fatal("cannot pack island medicine")
		}
	}
	re.char.HP, re.char.MP = saved.maxHPMP(re)

	mm = re.pets.Pets[mmSlot]
	t.Log("island supplies", saved.freeBagSlots(re), saved.countItem(re, 1506), saved.residentPetPracticeOffer(re), saved.fieldPracticeReady(re, mmSlot), saved.residentTripCommitment(re))
	fights = 0
	resumed := false
	// A whole-second poll rounds every 1.6 s decision up to 2 s.
	// Keep the island deadline and tick budget, using the resident clock.
	deadline := now.Add(16000 * time.Second)
	for i := 0; i < 16000 && mm.Level < 30 && !now.Add(residentStepGap).After(deadline); i++ {
		if re.fight != nil {
			fights++
			room := re.fight.room
			for j := 0; j < 80 && re.fight != nil; j++ {
				saved.aiBattleCommands(re)
				if re.fight != nil {
					saved.tryResolve(room)
				}
			}
		}
		if !resumed && mm.Level == 26 && re.fight == nil && re.pets.Battle == mmSlot {
			xp := mm.Exp
			saved.removeAIActor(final)
			if !saved.Flush(8 * time.Second) {
				t.Fatal("island flush")
			}
			saved = New(end.game, end.db, slog.Default(), 1)
			defer close(saved.saves)
			defer saved.Flush(8 * time.Second)
			setPracticeClock(saved, &now)
			if err := saved.LoadAIActors(t.Context(), 1, 1); err != nil {
				t.Fatal(err)
			}
			scenario.resumeLedger(t, saved)
			if _, err := saved.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
				t.Fatal(err)
			}
			saved.EnableAIResidentExpeditions()
			saved.RecordAIHistory = true
			saved.Rules.ShareExp, saved.Rules.EncounterRate = true, 1
			final = saved.aiActors.profiles[aiCompanionProfiles]
			for _, o := range saved.aiActors.profiles {
				o.suspended = o != final
			}
			saved.startAIResident(final)
			re = final.entity
			if re == nil || re.floor != 5540 || saved.hasItem(re, 13064) || saved.hasItem(re, 13044) {
				t.Fatal("lost island departure")
			}
			mm = re.pets.Pets[mmSlot]
			if mm == nil || mm.Level != 26 || mm.Exp != xp || mm.LimitLevel != 30 || mm.Owner != re.char.ID {
				t.Fatal("lost island practice")
			}
			resumed = true
		}
		now = now.Add(residentStepGap)
		saved.tickPlayerAssistTasks()
		saved.stepAIActors(now, true, false, false)
		if re.floor != 5540 && re.floor != 5542 {
			for _, v := range final.history {
				if v.Kind == "补给" && !strings.Contains(v.Text, "恢复") {
					t.Log("supply decision", v.Text)
				}
			}
			t.Log("early return", saved.freeBagSlots(re), saved.countItem(re, 1506), re.char.HP, re.char.MP, final.resident.returning, final.resident.defeats)
			break
		}
	}
	t.Log("poru result", mm.Level, fights, re.floor, re.x, re.y, re.pets.Battle, mm.HP)
	if !resumed || mm.Level != 30 {
		t.Fatal("poru training", resumed, mm.Level, re.floor, re.pets.Battle, final.goal, final.resident.intent.Goal)
	}
	saved.Rules.EncounterRate = 0
	cashBefore := re.char.Gold
	t.Log("Kalu offer", saved.elderPos(re).Floor, cashBefore, saved.freeBagSlots(re), saved.kaluOffer().shop != nil, saved.residentMarefiaPlan(re))
	bought := false
	for i := 0; i < 1800 && mm.LimitLevel == 30; i++ {
		now = now.Add(time.Second)
		re.stepTokens = StepBurst
		saved.tickPlayerAssistTasks()
		saved.stepAIActors(now, true, false, false)
		if re.floor == fishingVillage && saved.hasItem(re, 13044) && re.char.Gold == cashBefore-7500 {
			bought = true
		}
	}
	if !bought || re.char.Gold != cashBefore-7500 || saved.hasItem(re, 13044) || mm.LimitLevel != 35 || re.floor != 4000 || saved.hasItem(re, 13064) || re.pets.Battle != 2 {
		t.Fatal("Kalu arrival", re.floor, re.x, re.y, mm.Level, mm.LimitLevel, re.pets.Battle)
	}
	saved.removeAIActor(final)
	if !saved.Flush(8 * time.Second) {
		t.Fatal("Kalu flush")
	}
	again := New(end.game, end.db, slog.Default(), 1)
	setPracticeClock(again, &now)
	defer close(again.saves)
	defer again.Flush(8 * time.Second)
	if err := again.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	scenario.resumeLedger(t, again)
	actor := again.aiActors.profiles[aiCompanionProfiles]
	again.startAIResident(actor)
	e2 := actor.entity
	if e2 == nil || e2.floor != 4000 || e2.char.Gold != cashBefore-7500 || again.hasItem(e2, 13044) || e2.pets.Battle != 2 || !again.hasItem(e2, 19624) || again.hasItem(e2, 13064) {
		t.Fatal("Kalu reload")
	}
	if m := e2.pets.Pets[mmSlot]; m == nil || m.Owner != e2.char.ID || m.Level != 30 || m.LimitLevel != 35 {
		t.Fatal("lost resident 30/35")
	}
	testResidentKelReturn(t, again, e2, mmSlot, scenario)
}
func testResidentKelReturn(t *testing.T, w *World, e *entity, slot int, scenario quarryScenario) {
	if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	for _, o := range w.aiActors.profiles {
		o.suspended = o != e.aiActor
	}
	w.Rules.ShareExp, w.Rules.EncounterRate = true, 1
	w.healPets(e)
	e.char.HP, e.char.MP = w.maxHPMP(e)
	if w.gemDoses(e) != 0 {
		t.Fatal("expected no medicine", w.gemDoses(e))
	}
	checkExistingKelTicket(t, w, e, slot)
	// Keep an unrelated Kalu ticket as a sentinel. No Samugir or Jaja tickets.
	if w.addItem(e.inv, w.newItem(w.game.Items[13064])) < 0 {
		t.Fatal("sentinel")
	}
	m := e.pets.Pets[slot]

	cash := e.char.Gold
	if p, leg := w.residentMarefiaLeg(e); p != m || leg != mmKelMedicine {
		a, q := w.kelMedicine(e)
		t.Fatal("medicine missing", leg, a.ID, q)
	}
	now := w.now()
	w.now = func() time.Time { return now }
	prev := 0
	for tick := 0; tick < 3600 && w.samugirPracticeTicket(e) < 0; tick++ {
		if prev != e.floor {
			prev = e.floor
			t.Log("stock leg", tick, e.floor, e.x, e.y, e.char.Gold, e.aiActor.goal)
		}
		if e.fight != nil {
			room := e.fight.room
			for j := 0; j < 80 && e.fight != nil; j++ {
				w.aiBattleCommands(e)
				if e.fight != nil {
					w.tryResolve(room)
				}
			}
		}
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
		w.stepAIActors(now, true, false, false)
	}
	if e.floor != 1000 || w.countItem(e, 13063) != 2 || w.countItem(e, 13061) != 1 || w.hasItem(e, 13041) || e.char.Gold != cash-13500-600 || w.countItem(e, 1501) != 12 {
		t.Fatal("stock failed", e.floor, e.x, e.y, e.char.Gold, e.aiActor.goal, w.countItem(e, 13063), w.countItem(e, 13061))
	}
	for i, k := range kinzoTrips {
		remaining := 1 - i
		w.Rules.EncounterRate = 1
		landed, walked := false, false
		restocked := false
		beforeShop := false
		fights := 0
		for tick := 0; tick < 40000 && m.Level < k.level; tick++ {
			if i == 1 && e.floor == 1005 {
				// Seven doses carried, five free slots: keep three slots for drops.
				if w.countItem(e, 1501) == 7 && e.char.Gold == cash-13500-600 && w.freeBagSlots(e) == 5 {
					beforeShop = true
				}
				if beforeShop && w.countItem(e, 1501) == 9 && e.char.Gold == cash-13500-600-2*50 && w.freeBagSlots(e) == 3 {
					restocked = true
				}
			}
			if e.floor == fishingVillage || e.floor == e.aiActor.resident.circuit.homeFloor {
				t.Fatal("unplanned return", tick, k.level, m.Level, e.aiActor.resident.intent.Goal, e.char.HP, m.HP, w.countItem(e, 1501))
			}
			if e.fight != nil {
				fights++
				room := e.fight.room
				for j := 0; j < 80 && e.fight != nil; j++ {
					w.aiBattleCommands(e)
					if e.fight != nil {
						w.tryResolve(room)
					}
				}
			}
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			w.stepAIActors(now, true, false, false)
			if e.floor == 1000 && w.countItem(e, 13061) == remaining {
				landed = true
			}
			if run := e.aiActor.resident.sharedAssist; run != nil && run.id == mmKelReturn && landed {
				walked = true
			}
		}
		if i == 1 && !restocked {
			t.Fatal("missing Samugir top-up")
		}
		if m.Level != k.level || e.floor != 10103 || !walked || fights == 0 {
			t.Fatal("kel practice", landed, walked, e.floor, e.x, e.y, e.aiActor.goal, m.Level, m.HP, e.char.HP, e.pets.Battle, fights, w.countItem(e, 1501))
		}
		t.Log("practice completed", k.level, fights, w.countItem(e, 1501))
		w.Rules.EncounterRate = 0
		// A strong team may win in the same tick in which dialogue starts.
		// Observe the native guard's death even when no room survives that tick.
		var guard *entity
		for _, o := range w.floors[200] {
			if o.npc != nil && o.name == kinzoBattle.name && o.x == 479 && o.y == 507 {
				guard = o
			}
		}
		if guard == nil || guard.hidden() {
			t.Fatal("missing guard")
		}
		fights = 0
		suppliesBefore := -1
		jaja := false
		for tick := 0; tick < 2200 && m.LimitLevel == k.level; tick++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			w.stepAIActors(now, true, false, false)
			// Model chip damage from an encounter just before the guard.
			// Neither member is below the usual field recovery threshold.
			if suppliesBefore < 0 && e.floor == 200 && e.x == 479 && e.y == 506 && e.fight == nil {
				suppliesBefore = w.countItem(e, 1501)
				hp, _ := w.maxHPMP(e)
				e.char.HP = hp * 85 / 100
				veteran := e.pets.Pets[2]
				veteran.HP = w.petMaxHP(veteran) * 85 / 100
			}
			if e.floor == 3000 && w.countItem(e, 13063) == remaining && e.pets.Battle == 2 {
				jaja = true
			}
			if e.fight != nil {
				room := e.fight.room
				if room.npc == nil || room.npc.name != kinzoBattle.name || e.fight.pet != 2 {
					t.Fatal("wrong guard fight", e.floor, e.fight.pet)
				}
				fights++
				for j := 0; j < 80 && e.fight != nil; j++ {
					w.aiBattleCommands(e)
					if e.fight != nil {
						w.tryResolve(room)
					}
				}
			}
		}
		if suppliesBefore < 2 || w.countItem(e, 1501) > suppliesBefore-2 {
			t.Fatal("bridge recovery", suppliesBefore, w.countItem(e, 1501))
		}
		if _, won := npcEnemyDied.Load(guard); !won || !guard.hidden() {
			t.Fatal("no native victory", k.level, fights)
		}
		if !jaja || fights > 1 || e.floor != k.floor || m.LimitLevel != k.level+5 || e.pets.Battle != 2 || !w.hasItem(e, 13064) {
			t.Fatal("resident stop", jaja, fights, e.floor, e.x, e.y, e.aiActor.goal, m.LimitLevel, e.pets.Battle)
		}
		w, e = reloadPracticeResident(t, w, e, &now)
		if e == nil || e.floor != k.floor || e.pets.Battle != 2 || w.countItem(e, 13063) != 1 || w.countItem(e, 13061) != remaining || !w.hasItem(e, 19624) || !w.hasItem(e, 13064) {
			t.Fatal("lost resident stop", k.level)
		}
		m = e.pets.Pets[slot]
		if m == nil || m.Owner != e.char.ID || m.Level != k.level || m.LimitLevel != k.level+5 {
			t.Fatal("lost MM", k.level)
		}
	}
	// Keep the entire journey continuous. Checking the starting stock and
	// both balances fixes the receipt independently of observed consumption.
	w, e, now = testResidentBlueLeg(t, w, e, slot, now, blueReceipt{
		meat1247: 29, meat1248: 4, hp: 1, sold: 21, free: 24,
		keep1247: 8, keep1248: 4, price: 3800, balance: 19240, remainingHP: 9,
	})
	testResidentForestLeg(t, w, e, slot, scenario, now, fordTrips[1:], forestReceipt{
		balance: 19240, doses: 9, forestBalance: 14040, forestDoses: 9,
		escortHP: 534, mmHP: 415,
		qinui: 9, qinuiBalance: 12840, crossingBalance: 12540,
	})
}

type blueReceipt struct {
	meat1247, meat1248, hp         int
	sold, free, keep1247, keep1248 int
	price, balance, remainingHP    int
}

type forestReceipt struct {
	balance, doses, forestBalance, forestDoses, qinui int
	escortHP, mmHP                                    int
	qinuiBalance, crossingBalance                     int
	weakPetExchange                                   bool
}

func testResidentBlueLeg(t *testing.T, w *World, e *entity, slot int, now time.Time, want blueReceipt) (*World, *entity, time.Time) {
	t.Helper()
	w.now = func() time.Time { return now }
	if w.countItem(e, 13065) != 1 {
		t.Fatal("lost Ford spare")
	}
	if _, leg := w.residentMarefiaLeg(e); leg != mmBlueStock {
		a, q := w.blueEntry(e)
		t.Fatal("missing blue", leg, a.ID, q, w.blueGood().shop != nil)
	}
	checkBlueDeparture(t, w, e, e.pets.Pets[slot])
	startGold := e.char.Gold
	if startGold != 24520-2000 {
		t.Fatal("forest ticket charge", startGold)
	}
	if w.countItem(e, 1247) != want.meat1247 || w.countItem(e, 1248) != want.meat1248 ||
		w.countItem(e, 1501) != want.hp || w.freeBagSlots(e) != 3 {
		t.Fatal("unexpected arrival inventory", w.countItem(e, 1247), w.countItem(e, 1248), w.countItem(e, 1501), w.freeBagSlots(e))
	}
	startMeat := w.countItem(e, 1247) + w.countItem(e, 1248)
	sold, bought, stocked := false, false, false
	m := e.pets.Pets[slot]
	trained, visited, departed := false, false, false
	injured, healed, low := false, false, false
	for i := 0; i < 14000 && m.LimitLevel == 45; i++ {
		if e.floor == 3400 && m.Level == 40 && w.freeBagSlots(e) == want.free && e.char.Gold == startGold+2520 {
			sold = startMeat-w.countItem(e, 1247)-w.countItem(e, 1248) == want.sold && w.countItem(e, 1247) >= 4 && w.countItem(e, 1248) >= 4 &&
				w.countItem(e, 1247) == want.keep1247 && w.countItem(e, 1248) == want.keep1248
		}
		if e.floor == 5000 && w.blueTicket(e) >= 0 && !w.hasItem(e, 13065) && e.char.Gold == startGold+2520-2000 {
			bought = true
		}
		if e.floor == 5000 && w.countItem(e, 13065) == 1 && w.countItem(e, 1501) == 20 && w.countItem(e, 1512) == 1 && e.char.Gold == startGold+2520-2000-want.price {
			stocked = true
		}
		trained = trained || e.floor == 30104 && e.pets.Battle == slot && m.Level == 44
		if trained && !injured && m.Level == 44 && e.floor == 30104 && e.fight == nil {
			m.HP = w.petMaxHP(m) * 49 / 100
			injured = true
		}
		if injured && m.Level == 44 && m.HP*4 >= w.petMaxHP(m)*3 && e.pets.Battle == slot {
			healed = true
		}
		if !low && m.Level == 45 && e.floor == 30104 && e.fight == nil {
			hp, mp := w.maxHPMP(e)
			e.char.HP, e.char.MP = hp*60/100, mp*45/100
			low = true
			// With no MP source even a healthy veteran cannot make the route viable.
			probe, bag, pets := *e, *e.inv, *e.pets
			probe.inv, probe.pets = &bag, &pets
			pets.Battle = 2
			for i, it := range bag {
				if it != nil && it.ID == 1512 {
					bag[i] = nil
				}
			}
			before := w.countItem(&probe, 1501)
			if before == 0 || w.prepareBlueDeparture(&probe, hp, mp) || w.countItem(&probe, 1501) != before || !w.hasItem(&probe, 13066) {
				t.Fatal("spent supplies without energy recovery")
			}
		}
		// Simulate a missing forest route at the blue cave. The resident must
		// keep both tickets until a reload restores the normal route library.
		if !visited && e.floor == 21201 {
			delete(w.importedAssistRoutes, fordTripFor(50).walk)
		}
		visited = visited || e.floor == 21201
		if e.floor == 3400 && trained {
			if m.Level != 45 || e.pets.Battle != 2 {
				t.Fatal("early crossing")
			}
			departed = true
		}
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
		if m.LimitLevel == 50 {
			break
		}
		w.stepAIActors(now, true, false, false)
		if e.fight != nil {
			room := e.fight.room
			for j := 0; j < 80 && e.fight != nil; j++ {
				w.aiBattleCommands(e)
				if e.fight != nil {
					w.tryResolve(room)
				}
			}
		}
	}
	if !sold || !bought || !stocked {
		t.Fatal("blue purchases", sold, bought, stocked, e.char.Gold)
	}
	if !low || w.hasItem(e, 1512) || !healed || !trained || !visited || !departed || m.LimitLevel != 50 || m.Level != 45 || !w.residentBattlePetAvailable(e, e.pets.Battle) || !w.hasItem(e, 13065) || w.hasItem(e, 13066) {
		t.Fatal("blue", trained, visited, departed, e.pets.Battle, e.floor, e.x, e.y, m.Level, m.LimitLevel)
	}
	// The resident can freely choose its battle pet again after the trip.
	stop, battle := e.floor, e.pets.Battle
	w, e = reloadPracticeResident(t, w, e, &now)
	if e == nil || e.floor != stop || e.pets.Battle != battle || !w.hasItem(e, 19624) || !w.hasItem(e, 13064) || !w.hasItem(e, 13065) || w.hasItem(e, 13066) {
		t.Fatal("lost blue stop")
	}
	if pet := e.pets.Pets[slot]; pet == nil || pet.Owner != e.char.ID || pet.Level != 45 || pet.LimitLevel != 50 {
		t.Fatal("lost 45/50")
	}
	if w.countItem(e, 13063) != 1 || w.countItem(e, 1501) != want.remainingHP || e.char.Gold != want.balance {
		t.Fatal("lost forest supplies", w.countItem(e, 13063), w.countItem(e, 1501), e.char.Gold)
	}
	return w, e, now
}

func checkQinuiDeparture(t *testing.T, w *World, e *entity, slot int, want forestReceipt) {
	t.Helper()
	escort, mm := e.pets.Pets[2], e.pets.Pets[slot]
	if e.floor != 2006 || escort == nil || mm == nil || escort.Level != 80 || mm.Level != 50 || escort.HP != want.escortHP || mm.HP != want.mmHP || e.aiActor.resident.ledger.Spent != 0 {
		t.Fatal("unexpected team before Qinui exchange", e.pets.Battle, e.aiActor.resident.ledger.Spent)
	}
	_, trigger := w.residentSpendTrigger(e)
	if want.weakPetExchange {
		if e.pets.Battle != slot || trigger != spendTriggerWeakPet {
			t.Fatal("missing weak pet at departure", e.pets.Battle, trigger)
		}
	} else if e.pets.Battle != 2 || trigger != spendTriggerNone {
		t.Fatal("healthy escort should not trigger a purchase", e.pets.Battle, trigger)
	}
	if w.countItem(e, 13065) != 2 || w.countItem(e, 1501) != want.forestDoses || w.hasItem(e, 1512) || e.char.Gold != want.forestBalance {
		t.Fatal("lost Qinui supplies", e.char.Gold, w.countItem(e, 1501), w.countItem(e, 13065))
	}
}

func testResidentForestLeg(t *testing.T, w *World, e *entity, slot int, scenario quarryScenario, now time.Time, trips []fordTrip, want forestReceipt) {
	t.Helper()
	w.now = func() time.Time { return now }
	var m *Pet
	if trips[0].cap == 50 && (w.countItem(e, 13063) != 1 || w.countItem(e, 1501) != want.doses || e.char.Gold != want.balance) {
		t.Fatal("forest supplies", w.countItem(e, 13063), w.countItem(e, 1501), e.char.Gold)
	}
	for _, trip := range trips {
		site := trip.site()
		spare := 0
		// The historic weak-pet departure with a v2 exchange reaches
		// Qinui with three fewer doses and pays for the difference in Ford.
		qinuiHP := want.qinui
		if scenario == liveLedger && want.weakPetExchange {
			qinuiHP = 11
		}
		if trip.cap == 50 {
			r := e.aiActor.resident
			old, until := r.lastScript, r.lastScriptUntil
			r.lastScript, r.lastScriptUntil = mmFordSupply, w.now().Add(time.Minute)
			if _, leg := w.residentMarefiaLeg(e); leg != mmFordTicket {
				t.Fatal("optional restock blocked supplied departure", leg)
			}
			landing := afterPracticeFlight(e, w.airportFeatherSlot(e), 5000, 45, 53)
			if _, leg := w.residentMarefiaLeg(&landing); leg != mmFordWalk {
				t.Fatal("optional restock blocked practice", leg)
			}
			r.lastScript, r.lastScriptUntil = old, until
			spare = 2 // Reserve both uses of the Ford ticket before the forest.
		} else if trip.cap == 55 {
			checkQinuiDeparture(t, w, e, slot, want)
		} else if trip.cap == 60 {
			if e.floor != 6000 || w.countItem(e, 13065) != 0 || w.countItem(e, 1501) != qinuiHP || w.hasItem(e, 1512) || e.char.Gold != want.qinuiBalance {
				t.Fatal("lost Qinui landing", e.floor, e.char.Gold, w.countItem(e, 1501), w.countItem(e, 13065))
			}
		} else if trip.cap >= 65 {
			stageFord(w, e, 13067)
		} else {
			stageFord(w, e, trip.item)
		}
		if trip.cap == 70 {
			// Supply pure necklaces at 65. The resident must choose the pet
			// and apply every item via normal use before resuming combat.
			for color, stat := range []int{2, 0, 1, 3} {
				for n := 0; n < 25 && e.pets.Pets[slot].Alloc[stat] < 50; n++ {
					if w.addItem(e.inv, w.newItem(w.game.Items[19629+color])) < 0 || !w.feedResidentMarefia(e) {
						t.Fatal("stone", stat, e.pets.Pets[slot].Alloc)
					}
				}
			}
			if e.pets.Pets[slot].Alloc != ([4]int{50, 50, 50, 50}) {
				t.Fatal("missing full growth")
			}
		}
		if trip.cap > 60 {
			equipCave(t, w, e)
		}
		if trip.walk == mmPool {
			// This longer route has meat drops but drains the resident's MP supplies.
			// Swap bag slots at the previous stop, never replenish in the field.
			left := 12
			for i := data.EquipSlots; i < data.ItemSlots && left > 0; i++ {
				if it := e.inv[i]; it != nil && it.ID == 1506 {
					e.inv[i] = w.newItem(w.game.Items[1513])
					left--
				}
			}
			if left != 0 {
				t.Fatal("missing travel rations")
			}
		}

		var itemSpendBefore float64
		m = e.pets.Pets[slot]
		if trip.cap == 60 {
			if _, leg := w.residentMarefiaLeg(e); leg != mmQuarryReturn {
				t.Fatal("quarry return", leg, e.floor, w.quarryReturnReady(e, m), w.fordTicketGap(e))
			}
			route := w.importedAssistRoutes[trip.walk]
			delete(w.importedAssistRoutes, trip.walk)
			used := w.takeResidentMarefiaLeg(e, residentBid{trainee: m, marefiaLeg: mmQuarryReturn})
			w.importedAssistRoutes[trip.walk] = route
			if used || e.char.Gold != want.qinuiBalance || e.assistTask != nil {
				t.Fatal("stale crossing")
			}
			poor := *e
			poor.char.Gold = 2299
			if _, leg := w.residentMarefiaLeg(&poor); leg != "" {
				t.Fatal("cannot afford onward ticket", leg)
			}
		}
		{
			// Keep checking the legacy two-ticket option on a separate inventory.
			probe, pack := *e, *e.inv
			if trip.cap == 60 {
				probe.inv = &pack
				for range 2 {
					w.addItem(probe.inv, w.newItem(w.game.Items[13065]))
				}
			}
			e := &probe
			if candidate, leg := w.residentMarefiaLeg(e); candidate != m || leg != mmFordTicket {
				t.Fatal("missing practice departure", trip.cap, leg)
			}
			if entry, ok := w.game.WarpAt(300, 444, 494); trip.walk == mineSceneryID && ok && entry.ToFloor == 31205 {
				weak := *e
				weak.char.Level = w.game.Battle.Enemies[1003].LvMax - 1
				if w.fordReturnReady(&weak, &trip, m) {
					t.Fatal("outbound despite unsupported mine fight")
				}
			}
			// The pet can be reclaimed today but would be too high after training.
			under := *e
			under.char.Level, under.char.Trans = trip.cap-21, 0
			if !w.canCareForPet(&under, m) || w.fordReturnReady(&under, &trip, m) {
				t.Fatal("unsafe future pickup", trip.cap)
			}
			name := m.FreeName
			m.FreeName = "*MM"
			_, boundLeg := w.residentMarefiaLeg(e)
			m.FreeName = name
			if boundLeg != "" {
				t.Fatal("cannot release bound MM", boundLeg)
			}
			// Losing the onward route between scoring and ticket use invalidates the bid.
			out := site.ticket(w, e)
			if out < 0 {
				t.Fatal("missing outbound ticket")
			}
			bid := residentBid{marefiaLeg: mmFordTicket, trainee: m, practiceFeather: e.inv[out]}
			if trip.walk == mmPool {
				dry, pack := *e, *e.inv
				dry.inv = &pack
				for i, it := range pack {
					if it != nil && it.ID == 1513 {
						pack[i] = nil
					}
				}
				if w.residentRecoverySlot(&dry, false, false) >= 0 || w.takeResidentMarefiaLeg(&dry, bid) || dry.floor != e.floor || pack[out] != bid.practiceFeather {
					t.Fatal("spent outbound feather without MP supplies")
				}
				gate := w.mmRedKeeper()
				if gate == nil {
					t.Fatal("missing red gate")
				}
				sprite := gate.sprite
				gate.sprite = timeManHidden
				used := w.takeResidentMarefiaLeg(e, bid)
				step, hint := w.marefiaJourney(e)
				gate.sprite = sprite
				if used || step != "" || !strings.Contains(hint, "守人") || e.inv[out] != bid.practiceFeather {
					t.Fatal("used stale gate", step, hint)
				}
				junior := *e
				junior.char.Level = 64
				if _, leg := w.residentMarefiaLeg(&junior); leg != "" {
					t.Fatal("underlevel departure", leg)
				}
			}
			route := w.importedAssistRoutes[trip.walk]
			delete(w.importedAssistRoutes, trip.walk)
			accepted := w.takeResidentMarefiaLeg(e, bid)
			w.importedAssistRoutes[trip.walk] = route
			if accepted || e.inv[out] != bid.practiceFeather || e.floor == site.village {
				t.Fatal("spent outbound ticket without return route", trip.cap)
			}
			// A missing return feather must not strand the resident. At 55 the
			// outbound and return tickets are the same item.
			partial, bag := *e, *e.inv
			partial.inv = &bag
			for i, it := range bag {
				if it != nil && it.ID == trip.item {
					if i == out {
						copy := *it
						copy.Pile = 1
						bag[i] = &copy
					} else {
						bag[i] = nil
					}
				}
			}
			if site.ticket(w, &partial) < 0 || w.takeResidentMarefiaLeg(&partial, residentBid{marefiaLeg: mmFordTicket, trainee: m, practiceFeather: bag[out]}) || partial.floor != e.floor || bag[out] == nil {
				t.Fatal("missing return ticket", trip.cap)
			}
		}
		// Trace actual drops, stacking and medicine use independently of the
		// final full-bag assertion. Count occupied meat slots separately.
		type supplies struct{ free, meat, stacks, hp, mp int }
		inventoryState := func() supplies {
			b := supplies{free: w.freeBagSlots(e), meat: w.countItem(e, 1238), hp: w.countItem(e, 1506), mp: w.countItem(e, 1513)}
			for _, it := range e.inv[data.EquipSlots:] {
				if it != nil && it.ID == 1238 {
					b.stacks++
				}
			}
			return b
		}
		previous := inventoryState()
		trace := func(stage string) {
			state := inventoryState()
			if state != previous || stage != "step" {
				t.Logf("cap=%d level=%d %s bag=%+v", trip.cap, m.Level, stage, state)
				previous = state
			}
		}
		trace("depart")
		woke := false
		var alloc [4]int
		mineHurt, challenged := false, false
		forestStocked, qinuiStocked := false, false
		var crossed, stocked, reloaded, resumed bool

		var visited, trained, departed bool
		steps := 40000
		if trip.walk == mmPool {
			steps = 60000
		}
		var localTraining bool
		// Match the native resident cadence for the Dana legs. Keep both
		// original limits. A one-second poll rounds each 1.6s action to
		// two seconds and incorrectly discards one fifth of the decisions.
		gap := time.Second
		if trip.cap >= 65 {
			gap = residentStepGap
		}
		deadline := now.Add(time.Duration(steps) * time.Second)
		for i := 0; i < steps && m.LimitLevel == trip.cap && !now.Add(gap).After(deadline); i++ {
			if scenario.unfunded() && trip.cap == 60 && woke {
				if w.airportFeatherSlot(e) < 0 || w.hasItem(e, quarryArmour) || e.floor >= 30301 && e.floor <= 30307 {
					t.Fatal("unfunded departure or lost ticket", i, e.floor)
				}
				if e.floor == fishingOutskirts {
					localTraining = true
				}
			}
			if trip.cap == 50 && e.floor == 5000 && w.countItem(e, 13063) == 1 && w.countItem(e, 13065) == 2 && w.countItem(e, 1501) == 20 && w.countItem(e, 1512) == 1 && e.char.Gold == want.balance-4000-375-(20-want.doses)*75 {
				forestStocked = true
			}
			if trip.cap == 55 && e.floor == 5000 && w.countItem(e, 13065) == 1 && w.countItem(e, 1501) == 20 && w.countItem(e, 1512) == 1 && e.char.Gold == want.forestBalance-(20-want.forestDoses)*75-375 {
				qinuiStocked = true
			}
			if trip.cap == 60 && e.floor == 5000 {
				if e.char.Gold == want.qinuiBalance-seaPassFare && !w.hasItem(e, 13065) {
					crossed = true
				}
				if crossed && e.char.Gold == want.qinuiBalance-seaPassFare-3425-(14-qinuiHP)*75 && w.countItem(e, 13065) == 1 && w.countItem(e, 1501) == 18 && w.countItem(e, 1512) == 3 {
					stocked = true
				}
			}
			if trip.cap == 60 && scenario == paidReturn {
				if e.floor == 31301 && !reloaded {
					now = now.Add(time.Hour)
					w, e = reloadPracticeResident(t, w, e, &now)
					if e == nil || e.floor != 31301 || e.char.Gold != want.crossingBalance || w.quarrySuffix(e) < 0 {
						t.Fatal("lost paid crossing")
					}
					hp, _ := w.maxHPMP(e)
					e.char.HP = hp * 74 / 100
					if residentGatePaid(e.aiActor.resident.nativeRouteFees, seaPasses[jiluPassID].tollKey(), now) {
						t.Fatal("gate cooldown should have expired")
					}
					if _, leg := w.residentMarefiaLeg(e); leg != mmQuarryReturn {
						t.Fatal("paid walk at travel health", leg)
					}
					m = e.pets.Pets[slot]
					reloaded = true
				}
				if reloaded && e.assistTask != nil && e.assistTask.start.ID == mmQuarryReturn {
					if e.assistTask.training.budget != 0 {
						t.Fatal("restored payment authority")
					}
					resumed = true
				}
				if e.floor == 5000 {
					if !reloaded || !resumed || !crossed || e.char.Gold != want.crossingBalance || e.aiActor.resident.quarryPaidRoute != "" {
						t.Fatal("paid continuation", reloaded, resumed, e.char.Gold)
					}
					return
				}
			}
			if trip.walk == mineSceneryID && !mineHurt && e.floor == 31204 && e.assistTask != nil && e.fight == nil && e.x == 45 && e.y == 27 {
				// Simulate a hit on approach above the ordinary care threshold.
				hp, _ := w.maxHPMP(e)
				e.char.HP = hp * 85 / 100
				mineHurt = true
			}
			trace("step")
			if !woke && e.floor == site.floor && m.Level == trip.cap && e.fight == nil {
				if e.pets.Battle != slot {
					t.Fatal("lost trainee before save")
				}
				hp, mp := w.maxHPMP(e)
				if trip.walk == mmPool {
					if e.char.MP < mp*45/100 || w.residentRecoverySlot(e, false, false) < 0 {
						t.Fatal("missing pool recovery")
					}
				}
				e.char.HP, e.char.MP = hp*60/100, mp*45/100
				if trip.walk == mineSceneryID {
					e.char.HP, e.char.MP = hp*85/100, mp
					// All eligible reserves need treatment, whichever slot wins.
					for j, v := range e.pets.Pets {
						if j != slot && w.residentBattlePetAvailable(e, j) {
							v.HP = w.petMaxHP(v) * 85 / 100
						}
					}
				}
				w, e = reloadPracticeResident(t, w, e, &now)
				if e == nil || e.floor != site.floor || e.pets.Battle != slot || e.aiActor.resident.practicePet != nil {
					t.Fatal("lost capped stop")
				}
				m = e.pets.Pets[slot]
				if m == nil || m.Level != trip.cap || m.LimitLevel != trip.cap || w.countItem(e, trip.item) != 1 {
					t.Fatal("missing return", trip.cap)
				}
				if loaded := inventoryState(); loaded != previous {
					t.Fatalf("cap=%d supplies changed at reload: before=%+v after=%+v", trip.cap, previous, loaded)
				}
				trace("reload")
				if trip.cap == 60 {
					if scenario == paidReturn || !crossed || !stocked || !trained || !w.hasItem(e, 13064) {
						t.Fatal("unstaged practice", trained, crossed, stocked)
					}
					// A fully healed team still risks a knockout before the first escape.
					probe := *residentWithBattlePet(e, 2)
					probe.char.HP, probe.char.MP = w.maxHPMP(&probe)
					_, hint := w.marefiaJourney(&probe)
					if _, leg := w.residentFordLeg(&probe); leg != "" || !strings.Contains(hint, quarrySafetyAdvice) {
						t.Fatal("unsafe quarry", leg, hint, w.quarryRisk(&probe))
					}
					ticket := trip.ticket(w, &probe)
					if ticket < 0 {
						t.Fatal("missing quarry ticket")
					}
					bid := residentBid{trainee: m, marefiaLeg: trip.leg, practiceFeather: probe.inv[ticket]}
					if w.takeResidentMarefiaLeg(&probe, bid) || probe.inv[ticket] != bid.practiceFeather {
						t.Fatal("stale quarry ticket bid")
					}
					protected := probe
					protected.eqRand = 100
					if w.quarryRisk(&protected) != 0 {
						t.Fatal("guaranteed encounter protection ignored")
					}
					protected.eqRand, protected.noenemy = 99, 6
					if w.quarryRisk(&protected) == 0 {
						t.Fatal("partial or temporary protection accepted")
					}
					gate := probe
					gate.floor, gate.x, gate.y = 300, 247, 223
					for _, floor := range []int{fishingOutskirts, 31401, 40, 31301, 5000, 300} {
						at := gate
						at.floor = floor
						if !w.quarryTrainingUnsafe(&at) {
							t.Fatal("unsafe training detour", floor)
						}
						at.eqRand = 100
						if w.quarryTrainingUnsafe(&at) {
							t.Fatal("protected training detour", floor)
						}
					}
					if !w.beforeQuarry(&gate) || w.residentSceneryReady(&gate, w.importedAssistRoutes[trip.walk].program, 60) {
						t.Fatal("unsafe quarry gate resume")
					}
					gate.x, gate.y = 178, 162
					if w.quarryTrainingUnsafe(&gate) || w.beforeQuarry(&gate) || !w.residentSceneryReady(&gate, w.importedAssistRoutes[trip.walk].program, 60) {
						t.Fatal("blocked after leaving cave")
					}
					// The journey alone has not earned enough. Keep the original
					// budget check separate from the pre-existing savings case.
					r := e.aiActor.resident
					offer := residentOffer(w, "item", quarryArmour)
					budget, _ := w.residentSpendBudgetFor(e, w.residentSpendRisk(e))
					if offer == nil || offer.price != 120 || w.residentSpendBlock(e, offer, budget) != "超出预算" || w.hasItem(e, quarryArmour) {
						t.Fatal("expected unfunded armour", budget)
					}
					// Quote from the village without changing the live bag or ticket.
					counter, bag := probe, *probe.inv
					counter.floor, counter.inv = r.circuit.villageFloor, &bag
					available := []*residentExchangeOffer{offer}
					if w.marefiaQuarryArmour(&counter, available) != offer {
						t.Fatal("no viable armour")
					}
					for _, floor := range []int{counter.floor, fishingOutskirts} {
						outside := counter
						outside.floor = floor
						if !w.reserveQuarryFeather(&outside, ticket) {
							t.Fatal("lost reservation", floor)
						}
						extra := *bag[ticket]
						extra.Pile = 2
						bag[ticket] = &extra
						if w.reserveQuarryFeather(&outside, ticket) || extra.Pile != 2 {
							t.Fatal("spare ticket blocked or consumed")
						}
						bag[ticket] = probe.inv[ticket]
					}
					bag[ticket] = nil
					if w.marefiaQuarryArmour(&counter, available) != nil {
						t.Fatal("lost ticket")
					}
					bag[ticket] = probe.inv[ticket]
					if w.addItem(&bag, residentEquipmentQuote(offer.item)) < 0 || w.marefiaQuarryArmour(&counter, available) != nil {
						t.Fatal("redundant armour")
					}
					// Simulate prior savings, never supply the item or force
					// an exchange, a return to town or a pet choice.
					if scenario == savedPoints {
						r.training.points += 1200
					}
					itemSpendBefore = r.ledger.ItemSpent
				}
				woke = true
				alloc = m.Alloc
				t.Log("wake", trip.cap, e.aiActor.resident.intent.Goal, e.char.HP, e.char.MP)
				if trip.cap == 65 && (w.freeBagSlots(e) != 0 || w.countItem(e, 1238) < 6) {
					t.Fatalf("expected meat-filled bag at wake, got %+v", inventoryState())
				}
			}
			// With both tickets the resident can depart on the very tick
			// the limit changes. Withhold the next route until the reload.
			if trip.cap == 50 && !visited && e.floor == trip.dest {
				delete(w.importedAssistRoutes, qinuiID)
			}
			if e.floor == trip.dest {
				visited = true
			}
			if e.floor == site.floor && e.pets.Battle == slot && m.Level == trip.cap-1 {
				trained = true
			}
			if e.floor == trip.start && m.Level == trip.cap && e.pets.Battle == 2 {
				if trip.cap == 60 && !departed {
					armour := e.inv[data.EquipSlot(w.game.Items[20739].Type)]
					if armour == nil || armour.ID != quarryArmour || w.quarryRisk(e) != 0 || e.aiActor.resident.ledger.ItemSpent != itemSpendBefore+120 {
						t.Fatal("unsafe departure")
					}
				}
				if trip.walk == mineSceneryID && !w.mineReady(e) {
					t.Fatal("unprepared departure")
				}
				departed = true
			}
			if e.floor == site.floor && m.Level < trip.cap && max(abs(e.x-site.anchor.x), abs(e.y-site.anchor.y)) <= 10 {
				if _, leg := w.residentMarefiaLeg(e); leg == site.walk {
					t.Fatal("repeated approach during practice")
				}
			}
			now = now.Add(gap)
			if trip.cap < 65 {
				e.stepTokens = StepBurst
			}
			w.tickPlayerAssistTasks()
			w.stepAIActors(now, true, false, false)
			if e.fight != nil {
				room := e.fight.room
				// Once this fight is won, ordinary encounters may choose another pet.
				if trip.walk == mineSceneryID && room.npc != nil && room.npc.name == mineBattle.name {
					if !departed || !mineHurt || challenged || e.floor != 31204 || e.fight.pet != 2 || !w.residentReadyForDangerRetry(e) {
						t.Fatal("unsafe mine challenge", e.fight.pet)
					}
					challenged = true
				}

				for j := 0; j < 80 && e.fight != nil; j++ {
					w.aiBattleCommands(e)
					if e.fight != nil {
						w.tryResolve(room)
					}
				}
			}
		}
		if scenario.unfunded() && trip.cap == 60 {
			checkQuarryLedger(t, e, scenario, want.weakPetExchange, itemSpendBefore)
			if !localTraining || m.LimitLevel != 60 || w.airportFeatherSlot(e) < 0 {
				t.Fatal("lost local fallback", e.floor, m.LimitLevel)
			}
			return
		}
		if entry, ok := w.game.WarpAt(300, 444, 494); trip.walk == mineSceneryID && ok && entry.ToFloor == 31205 && !challenged {
			t.Fatal("missed mine guard approach")
		}
		if trip.cap == 50 && (!forestStocked || w.hasItem(e, 1512) || !w.hasItem(e, 13064)) {
			t.Fatal("forest stock or recovery", forestStocked, e.char.Gold, w.countItem(e, 1501), w.countItem(e, 1512), w.countItem(e, 13065), e.floor, m.Level)
		}
		if trip.cap == 55 && (!qinuiStocked || w.hasItem(e, 1512) || !w.hasItem(e, 13064)) {
			t.Fatal("Qinui stock or recovery", qinuiStocked, e.char.Gold)
		}
		if trip.cap == 60 && (!crossed || !stocked || !w.hasItem(e, 13064)) {
			t.Fatal("quarry crossing or stock", crossed, stocked)
		}
		t.Log("resident visit", trip.cap, visited, departed, w.countItem(e, 1506))
		if trip.cap < 60 && w.hasItem(e, 1513) || !woke || !visited || !trained || !departed || m.Level != trip.cap || m.LimitLevel != min(trip.cap+5, 79) || w.countItem(e, 13065) != spare || w.hasItem(e, trip.item) {
			t.Fatal("trip end", trip.cap, trained, departed, visited, e.floor, m.Level, m.LimitLevel)
		}
		w, e = reloadPracticeResident(t, w, e, &now)
		if e == nil || !w.hasItem(e, 19624) || w.countItem(e, 13065) != spare || w.hasItem(e, trip.item) || trip.cap != 50 && w.hasItem(e, site.item) || trip.cap >= 65 && w.countItem(e, 19688) != 3 {
			t.Fatal("lost trip", trip.cap)
		}
		if trip.cap == 60 {
			it := e.inv[data.SlotBody]
			if it == nil || it.ID != quarryArmour || e.aiActor.resident.ledger.ItemSpent != itemSpendBefore+120 {
				t.Fatal("lost quarry armour or spend")
			}
		}
		if pet := e.pets.Pets[slot]; pet == nil || pet.Level != trip.cap || pet.LimitLevel != min(trip.cap+5, 79) || pet.Owner != e.char.ID || pet.Alloc != alloc {
			t.Fatal("lost raise", trip.cap)
		}
	}
	// The independent 45/50 checkpoint ends on the saved forest arrival.
	if trips[len(trips)-1].cap == 50 {
		checkQinuiDeparture(t, w, e, slot, want)
		return
	}
	stageFinalPractice(t, w, e)
	m = e.pets.Pets[slot]
	if candidate, leg := w.residentMarefiaLeg(e); candidate != m || leg != mmFordTicket {
		t.Fatal("no final flight", leg, e.floor, e.pets.Battle, w.finalMarefiaReady(e))
	}
	out := w.mmDanaTicket(e)
	for _, missing := range []int{13065, 24140, 1513, 1506} {
		partial, bag := *e, *e.inv
		partial.inv = &bag
		for i, it := range bag {
			if it != nil && it.ID == missing {
				bag[i] = nil
			}
		}
		if w.takeResidentMarefiaLeg(&partial, residentBid{marefiaLeg: mmFordTicket, trainee: m, practiceFeather: bag[out]}) || partial.floor != e.floor || bag[out] == nil {
			t.Fatal("unsafe final departure", missing)
		}
	}
	battles := 0
	for i := 0; i < 95000 && m.Level < 79; i++ {
		now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.tickPlayerAssistTasks()
		w.stepAIActors(now, true, false, false)
		if e.fight != nil {
			room := e.fight.room
			if e.floor == 30007 && e.fight.pet == slot {
				battles++
			}
			if room.npc != nil {
				t.Fatal("unexpected guard", e.floor)
			}
			for j := 0; j < 80 && e.fight != nil; j++ {
				w.aiBattleCommands(e)
				if e.fight != nil {
					w.tryResolve(room)
				}
			}
		}
	}
	t.Log("final practice", battles, m.Alloc)
	if m.Level != 79 || e.floor != 30007 || battles == 0 {
		t.Fatal("failed final", m.Level, e.floor)
	}
	w, e = reloadPracticeResident(t, w, e, &now)
	checkFinalPractice(t, w, e, slot, [4]int{50, 50, 50, 50})
}

// Both journeys earn points and retain the return ticket. Only the
// historical level-50 departure needs help for a weak active pet.
func checkQuarryLedger(t *testing.T, e *entity, scenario quarryScenario, weakPetExchange bool, itemSpendBefore float64) {
	t.Helper()
	r := e.aiActor.resident
	l := r.ledger
	if l.ItemSpent != itemSpendBefore {
		t.Fatal("unexpected spend during capped practice", l.ItemSpent, itemSpendBefore)
	}
	if scenario == liveLedger {
		b := l.Score
		if b == nil || b.ByKind[scorePetLevel] <= 0 || b.ByKind[scoreExplore] <= 0 || r.netPoints() != residentScoreStart+b.Points-l.Spent {
			t.Fatal("missing score or incorrect balance", r.netPoints(), l.Spent, b)
		}
		t.Log("quarry balance", r.netPoints(), l.Spent, b.ByKind, e.char.Gold)
	}
	if !weakPetExchange {
		if l.Spent != 0 || l.ItemSpent != 0 || len(l.Items) != 0 || len(l.Entries) != 0 {
			t.Fatal("unexpected exchange with a healthy escort", l.Spent, l.Items, l.Entries)
		}
		return
	}
	if len(l.Entries) != 1 {
		t.Fatal("expected one exchange", l.Entries)
	}
	entry := l.Entries[0]
	if entry.Before-entry.After != entry.Price || entry.Price != l.Spent {
		t.Fatal("incorrect exchange debit", entry)
	}
	if scenario == liveLedger {
		if l.Spent != 50 || entry.Kind != "pet" || entry.Before != 734 || entry.After != 684 || l.ItemSpent != 0 || len(l.Items) != 0 {
			t.Fatal("missing pet exchange", l.Spent, entry)
		}
		if l.Score.ByKind[scorePetLevel] != 88.5 || l.Score.ByKind[scoreExplore] != 100 || r.netPoints() != 713.5 {
			t.Fatal("incorrect score after resumed practice", l.Score.ByKind, r.netPoints())
		}
	} else if l.Spent != 10 || l.ItemSpent != 10 || !slices.Equal(l.Items, []int{1222}) || entry.Kind != "item" || entry.ID != 1222 {
		t.Fatal("missing item exchange", l.Spent, l.Items, entry)
	}
}

func checkFinalPractice(t *testing.T, w *World, e *entity, slot int, alloc [4]int) {
	if e == nil || !w.hasItem(e, 19624) || w.countItem(e, 19688) != 3 || w.hasItem(e, 13067) || w.countItem(e, 13065) != 1 {
		t.Error("lost final supplies")
		return
	}
	p := w.petAt(e, slot)
	if p == nil || p.Owner != e.char.ID || p.TempNo != transPetRebel || p.EnemyID != 1479 || p.Level != 79 || p.LimitLevel != 79 || p.Alloc != alloc {
		t.Error("lost final MM")
	}
}

func stageFinalPractice(t *testing.T, w *World, e *entity) {
	stageFord(w, e, 13067)
	equipCave(t, w, e)
	for _, number := range []int{24140, 18034} {
		gear := w.newItem(w.game.Items[number])
		slot := data.EquipSlot(w.itemDef(gear).Type)
		if err := w.canEquip(e, gear, slot); err != nil {
			t.Error("gear", err)
		}
		e.inv[slot] = gear
	}
}

func reloadPracticeResident(t *testing.T, w *World, e *entity, clock *time.Time) (*World, *entity) {
	t.Helper()
	v2 := w.aiActors.scoreV2
	net, spent := e.aiActor.resident.netPoints(), e.aiActor.resident.ledger.Spent
	w.removeAIActor(e.aiActor)
	if !w.Flush(8 * time.Second) {
		t.Fatal("save")
	}
	w = New(w.game, w.db, slog.Default(), 1)
	t.Cleanup(func() { w.Flush(8 * time.Second); close(w.saves) })

	setPracticeClock(w, clock)
	if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	if v2 {
		liveLedger.resumeLedger(t, w)
		if r := w.aiActors.profiles[aiCompanionProfiles].resident; r.netPoints() != net || r.ledger.Spent != spent {
			t.Fatal("quarry balance changed on reload", net, spent, r.netPoints(), r.ledger.Spent)
		}
	}
	if _, err := w.LoadAIResidentScripts(os.Getenv("STONEAGE_SCRIPT_TEST_DATA")); err != nil {
		t.Fatal(err)
	}
	w.EnableAIResidentExpeditions()
	w.Rules.ShareExp = true
	actor := w.aiActors.profiles[aiCompanionProfiles]
	for _, o := range w.aiActors.profiles {
		o.suspended = o != actor
	}
	w.startAIResident(actor)
	e = actor.entity
	return w, e
}

// Stage travel and recovery supplies between stations. Never grant XP or flags.
func stageFord(w *World, e *entity, ret int) {
	w.healPets(e)
	e.char.HP, e.char.MP = w.maxHPMP(e)
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		if it := e.inv[i]; it != nil && it.ID != 19624 && it.ID != 19688 && it.ID != 13065 && it.ID != 13064 {
			e.inv[i] = nil
		}
	}
	// The return leg can also require 13065. Only reuse the outbound feather.
	if !w.hasItem(e, 13065) {
		w.addItem(e.inv, w.newItem(w.game.Items[13065]))
	}
	for _, id := range []int{ret, 1513} {
		w.addItem(e.inv, w.newItem(w.game.Items[id]))
	}
	for range 17 {
		w.addItem(e.inv, w.newItem(w.game.Items[1506]))
	}
}

// Stage the training spot, veteran and travel, never MM levels or XP.
func TestMarefiaFirstPractice(t *testing.T) { testFirstPractice(t, false) }
func TestMarefiaFirstWalk(t *testing.T)     { testFirstPractice(t, true) }
func testFirstPractice(t *testing.T, walk bool) {
	t.Helper()
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 1
		e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
		e.char.Charm = 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		pet := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
		pet.HP = w.petMaxHP(pet)
		pet.VariableAI = 10000
		e.pets.Pets[2], e.pets.Battle = pet, 2
		w.publishPets(e)
		w.placeOnFloor(e, 100, 118, 663, 0)
		if walk && w.addItem(e.inv, w.newItem(g.Items[13061])) < 0 {
			t.Error("no room before training")
		}
		if !w.hasItem(e, 19624) || e.pets.Pets[0].Level != 1 {
			t.Error("claim")
		}
	})
	practiceToCap(t, w, cl, id, 10)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	var spirit *Pet
	w.Do(func() {
		e := w.players[id]
		m := e.pets.Pets[0]
		spirit = m
		if m == nil || m.TempNo != transPetRebel || m.Level != 10 || m.LimitLevel != 10 || m.Owner != c.ID || e.pets.Battle != 2 || e.pets.Pets[2] == nil || !w.hasItem(e, 19624) {
			t.Error("reload")
		}
	})
	if t.Failed() {
		return
	}
	if !walk {
		visitGrowthStation(t, w, g, cl, id, spirit, 10, 1000)
		return
	}
	// Stage recovery and the trailhead, never the village or the breakthrough.
	loadSealLibrary(t, w, false)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		w.healPets(e)
		e.char.HP = w.stats(e).MaxHP
		w.placeOnFloor(e, fishingOutskirts, residentPetTrailAnchor.x, residentPetTrailAnchor.y, 0)
		if k := w.sceneryKnowledge(e, mmSamugir); k == nil || k.Phase != "travel" {
			t.Error("missing first stop")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmSamugir, Action: "start"})
	var x, y, d int
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil {
			t.Error("no walk")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 1200 && e.assistTask != nil; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if task.result().State != assistTaskCompleted || e.floor != 1000 || spirit.LimitLevel != 10 || e.pets.Pets[0] != spirit || e.pets.Battle != 2 {
			t.Error("player handoff", e.floor, e.x, e.y, task.result())
			return
		}
		if k := w.sceneryKnowledge(e, mmSamugir); k == nil || k.Phase != "at-scenery" {
			t.Error("missing arrival")
		}
		x, y = e.x, e.y
		var ok bool
		d, ok = walkableStep(g, g.Floors[e.floor], x, y)
		if !ok {
			t.Error("no pet space")
			return
		}
		e.dir = d
	})
	if !t.Failed() {
		talkAtGrowthStation(t, w, cl, id, spirit, 10, 1000, x, y, d)
	}
	if t.Failed() {
		return
	}
	// Stage recovery and the same outdoor camp, not a level, victory or destination.
	w.Do(func() {
		e := w.players[id]
		w.healPets(e)
		e.char.HP = w.stats(e).MaxHP
		w.placeOnFloor(e, 100, 365, 440, 0)
		w.Rules.EncounterRate = 1
	})
	practiceToCap(t, w, cl, id, 15)
	guard := findNPC(t, w, "NPCEnemy", "sb_ganzo.arg")
	w.Do(func() {
		e := w.players[id]
		w.healPets(e)
		e.char.HP = w.stats(e).MaxHP
		w.Rules.EncounterRate = 0
		if step, hint := w.marefiaJourney(e); step != mmKatanFromCamp {
			t.Error("camp start", step, hint)
		}
		if k := w.sceneryKnowledge(e, mmKatanFromCamp); k == nil || k.Phase != "travel" {
			t.Error("missing Katan advice")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKatanFromCamp, Action: "start"})
	var crossing *playerAssistTask
	advance := func() {
		w.Do(func() {
			e := w.players[id]
			if crossing == nil {
				crossing = e.assistTask
			}
			if crossing == nil {
				t.Error("missing crossing")
				return
			}
			now, clock := w.now(), w.now
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for i := 0; i < 2200 && crossing.state == "running"; i++ {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
			if crossing.state == "paused" {
				if e.floor != 100 || e.x != 472 || e.y != 298 || crossing.result().Detail != katanBattle.prompt || e.fight != nil {
					t.Error("unexpected pause", e.floor, e.x, e.y, crossing.result())
					return
				}
				w.face(e, guard)
			}
		})
	}
	advance()
	if t.Failed() || crossing.state != "paused" {
		t.Fatal("manual challenge missing")
	}
	cl.take()
	talkYes(t, w, id, cl, guard)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	for i := 0; i < 80; i++ {
		target, skill := -1, -1
		w.Do(func() {
			e := w.players[id]
			if e.fight != nil {
				target, skill = trainingAim(e)
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
		w.BattlePetCommand(id, skill, target)
		cl.take()
	}
	w.Do(func() {
		e := w.players[id]
		if e.fight != nil || crossing.state != "paused" || !guard.hidden() {
			t.Error("guard or confirmation", e.floor, e.char.HP, crossing.state)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	advance()
	w.Do(func() {
		e := w.players[id]
		if crossing.result().State != assistTaskCompleted || e.floor != 1400 || e.x != 72 || e.y != 107 || spirit.LimitLevel != 15 || e.pets.Battle != 2 {
			t.Error("Katan", e.floor, e.x, e.y, crossing.result())
			return
		}
		x, y = e.x, e.y
		var ok bool
		d, ok = walkableStep(g, g.Floors[e.floor], x, y)
		if !ok {
			t.Error("no pet space")
			return
		}
		e.dir = d
	})
	if t.Failed() {
		return
	}
	talkAtGrowthStation(t, w, cl, id, spirit, 15, 1400, x, y, d)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	slot := -1
	var ticketGuard string
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		m := e.pets.Pets[0]
		if e.floor != 1400 || m == nil || m.TempNo != transPetRebel || m.Level != 15 || m.LimitLevel != 20 || m.Owner != c.ID || !w.hasItem(e, 19624) || e.pets.Battle != 2 {
			t.Error("lost Katan cap")
		}
		if k := w.sceneryKnowledge(e, mmKatanFromCamp); k == nil || k.Phase != "raised" || !strings.Contains(k.Next, "13061") {
			t.Error("return advice", k)
			return
		}
		e.party = &party{slots: [partyMax]*entity{e}}
		if k := w.sceneryKnowledge(e, mmKatanFromCamp); k == nil || !strings.Contains(k.Next, "组队时不能") {
			t.Error("party advice", k)
		}
		e.party = nil
		slot = residentFreightFeatherItemSlot(e, 13061)
		if slot < 0 {
			t.Error("missing return ticket")
			return
		}
		ticketGuard = e.inv[slot].dropGuard()
	})
	if t.Failed() {
		return
	}
	w.CheckedItemUse(id, slot, 0, ticketGuard)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 1000 || e.x != 92 || e.y != 99 || e.inv[slot] != nil || !w.hasItem(e, 19624) {
			t.Error("player return", e.floor, e.x, e.y)
			return
		}
		for range 13 {
			w.addItem(e.inv, w.newItem(g.Items[1506]))
		}
		w.Rules.EncounterRate = 0
		w.healPets(e)
		e.char.HP = w.stats(e).MaxHP
		for _, goal := range append([]aiWaypoint{samugirCircuit.leaveVillage[0]}, residentPetSamugirTrail[1:]...) {
			path := w.searchAIResidentPath(e, e.x, e.y, goal, 130)
			for _, dir := range path {
				e.stepTokens = StepBurst
				w.movePlayer(e, e.x, e.y, dir)
			}
			if goal.exitFloor != 0 && e.floor != goal.exitFloor || goal.exitFloor == 0 && !goal.reached(e.x, e.y) {
				t.Error("player trail", e.floor, e.x, e.y, goal)
				return
			}
		}
		w.Rules.EncounterRate = 1
	})
	if t.Failed() {
		return
	}
	practiceToCap(t, w, cl, id, 20)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if m := e.pets.Pets[0]; m == nil || m.TempNo != transPetRebel || m.Owner != c.ID || m.Level != 20 || m.LimitLevel != 20 || e.pets.Battle != 2 || !w.hasItem(e, 19624) {
			t.Error("lost player 20")
		}
		spirit = e.pets.Pets[0]
		w.Rules.EncounterRate = 0
		for e.char.HP >= 0 && e.char.HP*10 < w.stats(e).MaxHP*9 {
			before := e.char.HP
			slot := w.residentRecoverySlotFor(e, true, false, w.stats(e).MaxHP-before)
			if slot < 0 {
				t.Error("need supplies", before, w.stats(e).MaxHP)
				return
			}
			w.itemUse(e, slot, 0)
			if e.char.HP >= 0 && e.char.HP <= before {
				t.Error("failed to heal")
				return
			}
		}
		// An injured spirit can answer with a health hint instead of EVENTRUN25.
		for spirit.HP*100 < w.petMaxHP(spirit)*60 {
			before := spirit.HP
			slot := w.residentRecoverySlotFor(e, true, false, w.petMaxHP(spirit)-before)
			if slot < 0 {
				t.Error("no medicine left for MM", before, w.petMaxHP(spirit))
				return
			}
			item := e.inv[slot].ID
			w.itemUse(e, slot, 1)
			t.Log("MM recovery", item, before, spirit.HP, w.petMaxHP(spirit))
			if spirit.HP <= before {
				t.Error("failed to heal MM")
				return
			}
		}
		if k := w.sceneryKnowledge(e, mmKelFromCamp); k == nil || k.Phase != "travel" || k.SceneryFloor != 1200 {
			t.Error("missing Kel guide")
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKelFromCamp, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil {
			t.Error("missing walk")
			return
		}
		now, clock := w.now(), w.now
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 2400 && e.assistTask != nil; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if task.result().State != assistTaskCompleted || e.floor != 1200 || e.x != 48 || e.y != 37 || spirit.LimitLevel != 20 {
			t.Error("Kel walk", e.floor, e.x, e.y, task.result())
			return
		}
		x, y = e.x, e.y
		var ok bool
		d, ok = walkableStep(g, g.Floors[e.floor], x, y)
		if !ok {
			t.Error("no space")
			return
		}
		e.dir = d
	})
	if t.Failed() {
		return
	}
	talkAtGrowthStation(t, w, cl, id, spirit, 20, 1200, x, y, d)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if m := e.pets.Pets[0]; e.floor != 1200 || m == nil || m.TempNo != transPetRebel || m.Owner != c.ID || m.Level != 20 || m.LimitLevel != 25 || e.pets.Battle != 2 || !w.hasItem(e, 19624) {
			t.Error("lost player 20/25")
		}
		if k := w.sceneryKnowledge(e, mmKelFromCamp); k == nil || k.Phase != "raised" || !strings.Contains(k.Next, "10103") {
			t.Error("missing Kel practice", k)
		}
		w.healPets(e)
		e.char.HP = w.stats(e).MaxHP
		for _, id := range []int{13065, 13063} {
			if w.addItem(e.inv, w.newItem(g.Items[id])) < 0 {
				t.Error("ticket", id)
			}
		}
		for range 15 {
			if w.freeBagSlots(e) <= 3 {
				break
			}
			w.addItem(e.inv, w.newItem(g.Items[1506]))
		}
		w.Rules.EncounterRate = 0
		route := w.importedAssistRoutes[mmKelPractice]
		m := e.pets.Pets[0]
		copyPet := *m
		e.pets.Pets[1] = &copyPet
		if code, hint := w.script2StartBlock(e, route, true); code == "" || !strings.Contains(hint, "多只") {
			t.Error("ambiguous pet", code, hint)
		}
		e.pets.Pets[1] = nil
		m.Owner++
		if code, _ := w.script2StartBlock(e, route, true); code == "" {
			t.Error("wrong owner")
		}
		m.Owner--
		m.LimitLevel = 20
		if code, _ := w.script2StartBlock(e, route, true); code == "" {
			t.Error("stale practice")
		}
		m.LimitLevel = 25
		if step, hint := w.marefiaJourney(e); step != mmKelPractice {
			t.Error("journey", step, hint)
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKelPractice, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		task := e.assistTask
		if task == nil {
			t.Error("missing practice walk", w.importedAssistRoutes[mmKelPractice].script != nil)
			return
		}
		clock := w.now
		now := clock()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 240 && e.assistTask != nil; i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
		}
		if task.result().State != assistTaskCompleted {
			t.Error(task.result())
		}
		if e.floor != 10103 || !kelPracticeAnchor.reached(e.x, e.y) {
			t.Error("cave walk", e.floor, e.x, e.y)
		}
		w.Rules.EncounterRate = 1
	})
	if t.Failed() {
		return
	}
	practiceToCap(t, w, cl, id, 25)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if m := e.pets.Pets[0]; e.floor != 10103 || m == nil || m.Owner != c.ID || m.TempNo != transPetRebel || m.Level != 25 || m.LimitLevel != 25 || e.pets.Battle != 2 || !w.hasItem(e, 19624) {
			t.Error("lost player 25/25")
			return
		}
		if k := w.sceneryKnowledge(e, "s2-2716f66b1dc2"); k == nil || k.SceneryFloor != 5542 || k.Phase != "travel" {
			t.Error("airport", k)
		}
	})

	if t.Failed() {
		return
	}
	// Supply a solo feather and fare. The player explicitly uses the item.
	var feather int
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		w.healPets(e)
		e.char.Gold = 1500
		feather = w.airportFeatherSlot(e)
		if step, hint := w.marefiaJourney(e); feather < 0 || step != "" || !strings.Contains(hint, "13065") {
			t.Error("feather", feather, step, hint)
		}
	})
	if t.Failed() {
		return
	}
	runStep := marefiaWalkRunner(t, w, id)
	flyPlayerToMiranda(t, w, id, feather, runStep)
	if t.Failed() {
		return
	}
	runStep("s2-2716f66b1dc2", 5540)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		if e := w.players[id]; e.floor != 5540 || e.char.Gold != 500 {
			t.Error("lost island progress", e.floor, e.char.Gold)
		}
	})
	runStep("s2-2716f66b1dc2", 0)
	w.Do(func() {
		e := w.players[id]
		spirit = e.pets.Pets[0]
		x, y = e.x, e.y
		var ok bool
		d, ok = walkableStep(g, g.Floors[e.floor], x, y)
		e.dir = d
		if step, hint := w.marefiaJourney(e); !ok || e.floor != 5542 || step != "" || !strings.Contains(hint, "30") {
			t.Error("scenery", e.floor, step, hint)
		}
	})
	if t.Failed() {
		return
	}
	talkAtGrowthStation(t, w, cl, id, spirit, 25, 5542, x, y, d)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if m := e.pets.Pets[0]; e.floor != 5542 || m == nil || m.Owner != c.ID || m.TempNo != transPetRebel || m.Level != 25 || m.LimitLevel != 30 || e.pets.Battle != 2 || !w.hasItem(e, 19624) || e.char.Gold != 500 {
			t.Error("lost player 25/30")
		}
		if step, hint := w.marefiaJourney(e); step != mmPoruPractice || !strings.Contains(hint, "25/30") {
			t.Error("repeat airport", step, hint)
		}
	})
	runStep(mmPoruPractice, 0)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 1
		w.healPets(e)
		e.char.HP = w.stats(e).MaxHP
		for range 14 {
			w.addItem(e.inv, w.newItem(g.Items[1506]))
		}
	})
	practiceToCap(t, w, cl, id, 30)
	if t.Failed() {
		return
	}
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		// Stage rest between legs, as at the preceding airport departure.
		e.char.HP = 1
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "体力") || !w.hasItem(e, 13063) {
			t.Error("unsafe departure", step, hint)
		}
		e.char.HP = w.stats(e).MaxHP
		leg, i := w.kaluFeather(e)
		feather = i
		if step, hint := w.marefiaJourney(e); leg != mmKaluViaJaja || step != "" || !strings.Contains(hint, "13063") {
			t.Error("Jaja", leg, step, hint)
		}
	})
	if t.Failed() {
		return
	}
	w.ItemUse(id, feather, 0)
	runStep(mmKaluWalk, 200)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		if e := w.players[id]; e.floor != 200 || e.char.Gold != 500 {
			t.Error("lost Jaja progress", e.floor, e.char.Gold)
		}
	})
	runStep(mmKaluWalk, 0)
	w.Do(func() {
		e := w.players[id]
		spirit = e.pets.Pets[0]
		x, y = e.x, e.y
		var ok bool
		d, ok = walkableStep(g, g.Floors[e.floor], x, y)
		e.dir = d
		if step, hint := w.marefiaJourney(e); !ok || e.floor != 4000 || step != "" || !strings.Contains(hint, "35") {
			t.Error("scenery", e.floor, step, hint)
		}
	})
	if t.Failed() {
		return
	}
	talkAtGrowthStation(t, w, cl, id, spirit, 30, 4000, x, y, d)
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if m := e.pets.Pets[0]; e.floor != 4000 || m == nil || m.Owner != c.ID || m.TempNo != transPetRebel || m.Level != 30 || m.LimitLevel != 35 || e.pets.Battle != 2 || !w.hasItem(e, 19624) || e.char.Gold != 500 {
			t.Error("lost player 30/35")
		}
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "30/35") {
			t.Error("repeat Kalu", step, hint)
		}
	})
	// Keep all the practice drops and make room for four tickets and 14 doses.
	stackPracticeMeat(w, id, 18)
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		w.healPets(e)
		e.char.HP, e.char.MP = w.maxHPMP(e)
		slot = w.addItem(e.inv, w.newItem(g.Items[13061]))
		if slot < 0 {
			t.Error("ticket")
			return
		}
		if _, hint := w.marefiaJourney(e); !strings.Contains(hint, "13061") {
			t.Error("no ticket hint", hint)
		}
		checkKelFlightHazard(t, w, e, 2609)
		for _, item := range []int{13061, 13063, 13063} {
			if w.addItem(e.inv, w.newItem(g.Items[item])) < 0 {
				t.Error("travel supplies")
			}
		}
		ticketGuard = e.inv[slot].dropGuard()
		for range 14 {
			if w.addItem(e.inv, w.newItem(g.Items[1506])) < 0 {
				t.Error("stock")
				return
			}
		}
	})
	if t.Failed() {
		return
	}
	w.CheckedItemUse(id, slot, 0, ticketGuard)
	runStep(mmKelReturn, 10102)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	runStep(mmKelReturn, 0)
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); e.floor != 10103 || step != "" || !strings.Contains(hint, "已到坑道") || w.countItem(e, 13061) != 1 {
			t.Error("arrival", step, hint, e.floor, e.x, e.y)
		}
		w.Rules.EncounterRate = 1
	})
	kinzoGuard := findNPC(t, w, "NPCEnemy", "sb_kinzo.arg")
	for i, k := range kinzoTrips {
		if i > 0 {
			w.Do(func() {
				e := w.players[id]
				slot = w.samugirPracticeTicket(e)
				if slot < 0 {
					t.Error("missing ticket")
					return
				}
				ticketGuard = e.inv[slot].dropGuard()
			})
			w.CheckedItemUse(id, slot, 0, ticketGuard)
			runStep(mmKelReturn, 0)
			w.Do(func() { w.Rules.EncounterRate = 1 })
		}
		practiceToCap(t, w, cl, id, k.level)
		w.Do(func() {
			e := w.players[id]
			if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "13063") {
				t.Error("return", step, hint)
			}
			checkKelFlightHazard(t, w, e, 2704)
		})
		w.Do(func() {
			e := w.players[id]
			w.Rules.EncounterRate = 0
			if hp, _ := w.maxHPMP(e); e.char.HP >= 0 && e.char.HP*10 < hp*9 {
				medicine := w.residentRecoverySlotFor(e, true, false, hp-e.char.HP)
				if medicine < 0 {
					t.Error("no supplies before crossing")
					return
				}
				w.itemUse(e, medicine, 0)
			}
			slot = w.jajaFeather(e)
			if slot < 0 {
				t.Error("no Jaja ticket")
				return
			}
			ticketGuard = e.inv[slot].dropGuard()
		})
		if t.Failed() {
			return
		}
		w.CheckedItemUse(id, slot, 0, ticketGuard)
		walkGuardAfterPractice(t, w, cl, id, kinzoGuard, kinzoBattle, k.fullID(), k.floor)
		w.Do(func() {
			e := w.players[id]
			spirit = e.pets.Pets[0]
			x, y = e.x, e.y
			var ok bool
			d, ok = walkableStep(g, g.Floors[e.floor], x, y)
			if !ok {
				t.Error("no drop position")
			}
			e.dir = d
		})
		talkAtGrowthStation(t, w, cl, id, spirit, k.level, k.floor, x, y, d)
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			m := e.pets.Pets[0]
			if e.floor != k.floor || m == nil || m.Owner != e.char.ID || m.Level != k.level || m.LimitLevel != k.level+5 || e.pets.Battle != 2 || w.countItem(e, 13061) != 1-i || w.countItem(e, 13063) != 1-i || !w.hasItem(e, 19624) {
				t.Error("lost player stop", k.level)
			}
		})
	}
	use := func(item int) {
		w.Do(func() {
			e := w.players[id]
			if _, hint := w.marefiaJourney(e); !strings.Contains(hint, fmt.Sprint(item)) {
				t.Error("flight", hint, e.char.Level, e.eventDone(4))
			}
			slot = w.airportFeatherSlot(e)
			if item == 13063 {
				slot = w.jajaFeather(e)
			}
			if item == 13067 {
				slot = w.mmDanaTicket(e)
			}
			if item == 13066 {
				slot = w.blueTicket(e)
			}
			if slot < 0 {
				t.Error("ticket", item)
				return
			}
			ticketGuard = e.inv[slot].dropGuard()
		})
		if t.Failed() {
			t.FailNow()
		}
		w.CheckedItemUse(id, slot, 0, ticketGuard)
	}
	w.Do(func() { stageFord(w, w.players[id], 13066); w.Rules.EncounterRate = 0 })
	use(13065)
	runStep(mmFordWalk, 300)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	<-w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	runStep(mmFordWalk, 0)
	w.Do(func() { w.Rules.EncounterRate = 1 })
	practiceToCap(t, w, cl, id, 45)
	w.Do(func() { w.Rules.EncounterRate = 0 })
	w.Do(func() {
		e := w.players[id]
		for _, adult := range []bool{true, false} {
			probe := *e
			if adult {
				probe.char.Level = 64
			} else {
				probe.clearEvent(4)
			}
			if id, hint := w.marefiaJourney(&probe); id != "" || !strings.Contains(hint, "成人礼") || strings.Contains(hint, "13066") {
				t.Error("bad gate hint", hint)
			}
		}
		checkKelFlightHazard(t, w, e, 2704)
	})
	use(13066)
	runStep(blueSceneryID, 0)
	w.Do(func() {
		e := w.players[id]
		spirit = e.pets.Pets[0]
		x, y = e.x, e.y
		d, _ = walkableStep(g, g.Floors[e.floor], x, y)
		e.dir = d
	})
	talkAtGrowthStation(t, w, cl, id, spirit, 45, 21201, x, y, d)
	<-w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		pet := e.pets.Pets[0]
		if e.floor != 21201 || pet == nil || pet.Owner != e.char.ID || pet.Level != 45 || pet.LimitLevel != 50 || e.pets.Battle != 2 || !w.hasItem(e, 19624) || w.hasItem(e, 13065) || w.hasItem(e, 13066) {
			t.Error("lost blue stop")
		}
	})

	for _, trip := range fordTrips[1:3] {
		w.Do(func() { stageFord(w, w.players[id], trip.item); w.Rules.EncounterRate = 0 })
		w.Do(func() {
			e := *w.players[id]
			e.char.Level, e.char.Trans = trip.cap-21, 0
			if step, hint := w.marefiaJourney(&e); step != "" || !strings.Contains(hint, "无法收回") {
				t.Error("unsafe level", hint)
			}
		})
		use(13065)
		runStep(mmFordWalk, 0)
		w.Do(func() { w.Rules.EncounterRate = 1 })
		practiceToCap(t, w, cl, id, trip.cap)
		w.Do(func() {
			e := w.players[id]
			w.Rules.EncounterRate = 0
			checkKelFlightHazard(t, w, e, 2609)
			t.Log("remaining", trip.cap, w.countItem(e, 1506))
		})
		use(trip.item)
		mid := 20103
		if trip.cap == 55 {
			mid = 31301
		}
		runStep(trip.walk, mid)
		w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		runStep(trip.walk, 0)
		w.Do(func() {
			e := w.players[id]
			spirit = e.pets.Pets[0]
			x, y = e.x, e.y
			d, _ = walkableStep(g, g.Floors[e.floor], x, y)
			e.dir = d
		})
		talkAtGrowthStation(t, w, cl, id, spirit, trip.cap, trip.dest, x, y, d)
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			pet := e.pets.Pets[0]
			if e.floor != trip.dest || pet == nil || pet.Owner != e.char.ID || pet.Level != trip.cap || pet.LimitLevel != min(trip.cap+5, 79) || e.pets.Battle != 2 || !w.hasItem(e, 19624) || w.hasItem(e, 13065) || w.hasItem(e, trip.item) {
				t.Error("lost stop", trip.cap, e.floor)
			}
		})
	}
	for _, route := range []string{mmQuarry, mmDoor, mineSceneryID, mmPool} {
		level := sceneryLevel(route)
		w.Do(func() {
			e := w.players[id]
			if level >= 65 {
				stageFord(w, e, 13067)
			} else {
				stageFord(w, e, 13065)
			}
			equipCave(t, w, e)
			w.Rules.EncounterRate = 0
		})
		if level >= 65 {
			use(13067)
			runStep(fordTripFor(level).site().walk, 0)
		} else {
			use(13065)
			runStep(mmFordWalk, 0)
		}
		w.Do(func() { w.Rules.EncounterRate = 1 })
		practiceToCap(t, w, cl, id, level)
		w.Do(func() {
			e := w.players[id]
			w.Rules.EncounterRate = 0
			t.Log("stock", level, e.floor, w.countItem(e, 1506), w.freeBagSlots(e))
		})
		if level == 65 {
			stackPracticeMeat(w, id, 3)
		}
		use(13065)
		if entry, ok := g.WarpAt(300, 444, 494); route == mineSceneryID && ok && entry.ToFloor == 31205 {
			walkGuardAfterPractice(t, w, cl, id, findNPC(t, w, "NPCEnemy", "sb_hag.arg"), mineBattle, route, 31201)
		} else {
			runStep(fordTripFor(level).walk, 0)
		}
		var f int
		w.Do(func() {
			e := w.players[id]
			spirit = e.pets.Pets[0]
			x, y, f = e.x, e.y, e.floor
			d, _ = walkableStep(g, g.Floors[f], x, y)
			e.dir = d
		})
		talkAtGrowthStation(t, w, cl, id, spirit, level, f, x, y, d)
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			e := w.players[id]
			m := e.pets.Pets[0]
			if m == nil || m.Alloc != spirit.Alloc || m.Level != level || m.LimitLevel != min(level+5, 79) || m.Owner != e.char.ID || w.hasItem(e, 13065) || w.hasItem(e, 13067) || level >= 65 && w.countItem(e, 19688) != 3 {
				t.Error("lost cave", level)
			}
		})
	}

	w.Do(func() { stageFinalPractice(t, w, w.players[id]); w.Rules.EncounterRate = 0 })
	use(13067)
	w.PetRename(id, 0, "*MM")
	runStep(mmFinalWalk, 30005)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	<-w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if e.pets.Pets[0] == nil || e.pets.Pets[0].FreeName != "*MM" || e.floor != 30005 || w.hasItem(e, 13067) || w.countItem(e, 13065) != 1 {
			t.Error("lost fifth floor stop")
		}
	})
	runStep(mmFinalWalk, 0)
	w.Do(func() {
		if step, hint := w.marefiaJourney(w.players[id]); step != "" || !strings.Contains(hint, "已到深红洞窟七层") || strings.Contains(hint, "13067") {
			t.Error("repeat trip", step, hint)
		}
	})
	w.Do(func() { w.Rules.EncounterRate = 1 })
	practiceToCap(t, w, cl, id, 79)
	w.Do(func() {
		e := w.players[id]
		spirit = e.pets.Pets[0]
		if e.floor != 30007 {
			t.Error("missed seven")
		}
	})
	<-w.Leave(id, cl)
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		checkFinalPractice(t, w, e, 0, spirit.Alloc)
		if e == nil || e.pets.Pets[0] == nil || e.pets.Pets[0].FreeName != "*MM" {
			t.Error("lost binding")
		}
	})
}

func walkGuardAfterPractice(t *testing.T, w *World, cl *fakeClient, id int, n *entity, b *sceneryBattle, route string, dest int) {
	t.Helper()
	var now time.Time
	var clock func() time.Time
	w.Do(func() {
		clock = w.now
		now = clock()
		w.now = func() time.Time { return now }
		if n.hidden() {
			if death, ok := npcEnemyDied.Load(n); ok {
				now = death.(time.Time).Add(w.npcEnemyRevivalTime(n) + time.Second)
			}
			w.npcEnemyLoop(n)
		}
		if step, hint := w.marefiaJourney(w.players[id]); step != route {
			t.Error(route, step, hint)
		}
	})
	defer w.Do(func() { w.now = clock })
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: route, Action: "start"})
	var task *playerAssistTask
	tick := func() {
		w.Do(func() {
			e := w.players[id]
			if task == nil {
				task = e.assistTask
			}
			if task == nil {
				t.Error("missing guard walk")
				return
			}
			for i := 0; i < 2200 && task.state == "running"; i++ {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
	tick()
	w.Do(func() {
		e := w.players[id]
		if task.state != "paused" || task.detail != b.prompt || e.floor != b.floor || e.x != b.approach[0] || e.y != b.approach[1] {
			t.Error("guard", e.floor, e.x, e.y, task.result())
		}
		w.face(e, n)
	})
	if t.Failed() {
		t.FailNow()
	}
	cl.take()
	talkYes(t, w, id, cl, n)
	for turn := 0; turn < 80; turn++ {
		target, skill := -1, -1
		w.Do(func() {
			if e := w.players[id]; e.fight != nil {
				target, skill = trainingAim(e)
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
		w.BattlePetCommand(id, skill, target)
		cl.take()
	}
	w.Do(func() {
		if !n.hidden() {
			t.Error("guard still blocking")
		}
	})
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "resume"})
	tick()
	w.Do(func() {
		e := w.players[id]
		if task.state != "done" || e.floor != dest {
			t.Error("after guard", e.floor, task.result())
		}
	})
	if t.Failed() {
		t.FailNow()
	}

}
func stackPracticeMeat(w *World, id, target int) {
	// A player can stack ordinary meat through the inventory UI.
	for range target {
		from, to := -1, -1
		w.Do(func() {
			e := w.players[id]
			if w.freeBagSlots(e) >= target {
				return
			}
			for i := data.EquipSlots; i < data.ItemSlots; i++ {
				a := e.inv[i]
				if a == nil || !w.itemDef(a).CanPile || !residentMeat(w.itemDef(a)) && (a.ID < 1246 || a.ID > 1249) {
					continue
				}
				for j := data.EquipSlots; j < i; j++ {
					if b := e.inv[j]; b != nil && a.ID == b.ID && a.count()+b.count() <= w.inventoryPileLimit(e) {
						from, to = i, j
						return
					}
				}
			}
		})
		if from < 0 {
			break
		}
		w.ItemMove(id, from, to)
	}
}

func checkKelFlightHazard(t *testing.T, w *World, e *entity, id int) {
	t.Helper()
	// Training loot may fill the pack. Restore the slot before continuing.
	old := e.inv[len(e.inv)-1]
	defer func() { e.inv[len(e.inv)-1] = old }()
	e.inv[len(e.inv)-1] = w.newItem(w.game.Items[id])
	if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, kelNoFlight) {
		t.Error("unsafe flight", step, hint)
	}
}
func trainingAim(e *entity) (target, skill int) {
	target, skill = -1, -1
	ft := e.fight
	for i, f := range ft.b.F {
		if i >= 10 && f.Alive() {
			target = i
			break
		}
	}
	if pf := ft.b.F[ft.slot+5]; pf.Alive() {
		for i, s := range pf.Skills {
			if s != nil && s.Name == "攻击" {
				skill = i
				break
			}
		}
	}
	return
}

func practiceToCap(t *testing.T, w *World, cl *fakeClient, id, cap int) {
	t.Helper()
	w.PetState(id, 0, "battle")
	last, battles := 0, 0
	for i := 0; i < 35000 && !t.Failed(); i++ {
		target, skill := -1, -1
		w.Do(func() {
			e := w.players[id]
			m := e.pets.Pets[0]
			if m == nil || m.HP <= 0 || e.pets.Battle != 0 {
				t.Error("lost trainee", battles, e.char.HP, e.pets.Battle)
				return
			}
			if e.fight == nil {
				if cap == 79 {
					for j := 0; j < 6; j++ {
						target := -1
						if e.char.HP > 0 && e.char.HP*4 < w.stats(e).MaxHP*3 {
							target = 0
						} else if m.HP*4 < w.petMaxHP(m)*3 {
							target = 1
						}
						if target < 0 {
							break
						}
						w.magicUseField(e, data.EquipSlot(w.game.Items[24140].Type), target)
					}
				}
				if cap >= 35 && e.char.HP*2 < w.stats(e).MaxHP {
					slot := w.residentRecoverySlotFor(e, true, false, w.stats(e).MaxHP-e.char.HP)
					if slot < 0 {
						t.Error("no hero recovery")
						return
					}
					w.itemUse(e, slot, 0)
				}
				if cap >= 20 && m.Level < cap && m.HP*2 < w.petMaxHP(m) {
					slot := w.residentRecoverySlotFor(e, true, false, w.petMaxHP(m)-m.HP)
					if slot < 0 {
						t.Error("out of recovery")
						return
					}
					before := m.HP
					w.itemUse(e, slot, 1)
					if m.HP <= before {
						t.Error("player recovery failed")
						return
					}
				}
				if m.Level != last {
					last = m.Level
					t.Log(last, battles, m.HP, m.Exp)
				}
				if last >= cap {
					return
				}
				for j := 0; j < 3000 && e.fight == nil; j++ {
					w.rollEncounter(e)
				}
				if e.fight == nil {
					t.Error("no encounter")
					return
				}
				battles++
			}
			target, skill = trainingAim(e)

		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
		w.BattlePetCommand(id, skill, target)
		cl.take()
	}
	if last != cap {
		t.Fatal("level", last, battles)
	}
	w.PetState(id, 2, "battle")

}

func TestResidentMarefiaPracticeConditions(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		w.EnableFixedResidentLevelingCampaign()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], fishingVillage, 49, 48)
		e.char.Level = 70
		e.inv = &inventory{}
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.bindMarefiaOwner(e.char.ID)
		if w.residentMarefiaTrainee(e, m) {
			t.Error("a gift alone is not a quest")
		}
		e.setEventDone(70)
		if w.residentMarefiaTrainee(e, m) {
			t.Error("missing necklace")
		}
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		if !w.residentMarefiaTrainee(e, m) {
			t.Error("eligible after campaign")
		}
		m.Level, m.LimitLevel = 17, 20
		if w.residentMarefiaTrainee(e, m) {
			t.Error("wrong village")
		}
		w.placeOnFloor(e, 1000, 56, 109, 0)
		if !w.residentMarefiaTrainee(e, m) || w.residentPetPracticeTarget(e, m) != 20 || !strings.Contains(marefiaPracticeGoal(m), "柯尔克") {
			t.Error("missing third stage")
		}
		m.HP = w.petMaxHP(m)
		m.VariableAI = 10000
		e.pets = parsePets("")
		e.pets.Pets[0] = m
		if w.residentTrainee(e, true) != 0 || w.residentTrainee(e, false) != -1 {
			t.Error("only supervised practice may continue at 17")
		}
		m.HP = 1
		if w.residentTrainee(e, true) != -1 {
			t.Error("injured MM without supplies")
		}
		m.HP = w.petMaxHP(m)
		m.Level = 14
		if w.residentMarefiaTrainee(e, m) {
			t.Error("skipped stage")
		}
		m.Level = 17
		e.char.Level = 69
		if !w.fixedResidentLeveling(e) || w.residentMarefiaTrainee(e, m) {
			t.Error("fixed campaign interrupted")
		}
		e.char.Level = 70
		m.Owner++
		if w.residentMarefiaTrainee(e, m) {
			t.Error("foreign spirit")
		}
	})
}

func testDisplacedKatan(t *testing.T, w *World, e *entity, spirit *Pet, occupant *entity) {
	t.Helper()
	x, y := e.x, e.y
	spirit.Owner++
	if w.resumeSceneryTalk(e) {
		t.Fatal("foreign pet held a displaced landing")
	}
	spirit.Owner--
	for range sceneryCrowdLimit {
		w.stepAIResident(e)
		if e.x != x || e.y != y || spirit.LimitLevel != 15 {
			t.Fatal("did not hold displaced landing", x, y, e.x, e.y, spirit.LimitLevel)
		}
	}
	if !e.aiActor.nextStep.After(w.now()) || w.resumeSceneryTalk(e) {
		t.Fatal("occupied landing held indefinitely")
	}
	w.removeGround(occupant)
	// The direct diagonal is taken by another resident. The alternate path
	// is open, but a crowd at the fallback tile would prevent a drop there.
	direct := w.searchAIResidentPath(e, x, y, aiWaypoint{x: 72, y: 107}, 6)
	if len(direct) == 0 {
		t.Fatal("missing direct route")
	}
	first := MOVE[direct[0]]
	blocker := &entity{id: -2101, client: nopClient{}, visible: map[int]bool{}, kind: "player", floor: 1400, x: x + first[0], y: y + first[1], aiActor: &aiActorProfile{resident: &aiResident{}}}
	w.floors[1400][blocker.id] = blocker
	defer delete(w.floors[1400], blocker.id)
	for range 81 {
		w.putGround(1400, x-10, y, "gold", "", 0, &ground{gold: 1})
	}
	e.aiActor.nextStep = w.now()

	for range 6 {
		e.stepTokens = StepBurst
		w.stepAIResident(e)
		if e.x == blocker.x && e.y == blocker.y || spirit.LimitLevel != 15 || max(abs(e.x-x), abs(e.y-y)) != 1 {
			t.Fatal("expected one walk step before talk", x, y, e.x, e.y)
		}
		x, y = e.x, e.y
		if x == 72 && y == 107 {
			break
		}
	}
	if x != 72 || y != 107 {
		t.Fatal("did not walk back to landing", x, y)
	}
	var objects []*entity
	for _, m := range MOVE {
		objects = append(objects, w.putGround(1400, x+m[0], y+m[1], "gold", "", 0, &ground{gold: 1}))
	}
	for range sceneryCrowdLimit {
		w.stepAIResident(e)
		if spirit.LimitLevel != 15 {
			t.Fatal("no drop tile")
		}
	}
	if !e.aiActor.nextStep.After(w.now()) || w.resumeSceneryTalk(e) {
		t.Fatal("blocked drop held indefinitely")
	}
	for _, o := range objects {
		w.removeGround(o)
	}
	for range 6 {
		w.stepAIResident(e)
		if spirit.LimitLevel == 20 {
			return
		}
	}
	t.Fatal("clearing the landing did not reopen the conversation")
}

func checkKelPracticeAdmission(t *testing.T, w *World, e *entity, slot int) {
	t.Helper()
	m := e.pets.Pets[slot]
	if !strings.Contains(w.residentMarefiaPlan(e), "10103") || w.stepResidentPetPracticeFor(e, nil) {
		t.Fatal("missing plan or generic authorization")
	}
	for _, tc := range []struct {
		name string
		edit func(*Pet)
	}{
		{"second generation", func(p *Pet) { p.TempNo = transPetRebl2 }},
		{"wrong owner", func(p *Pet) { p.Owner++ }},
		{"wrong source", func(p *Pet) { p.EnemyID++ }},
		{"not raised", func(p *Pet) { p.LimitLevel = 20 }},
		{"at cap", func(p *Pet) { p.Level = 25 }},
		{"hurt", func(p *Pet) { p.HP = 1 }},
		{"guard", func(p *Pet) { p.Guard = true }},
	} {
		candidate := *m
		tc.edit(&candidate)
		e.pets.Pets[slot] = &candidate
		if w.residentPetPracticeOffer(e) >= 0 {
			t.Fatal(tc.name)
		}
	}
	other := *m
	e.pets.Pets[slot] = &other
	if w.stepResidentPetPracticeFor(e, m) {
		t.Fatal("stale bid")
	}
	e.pets.Pets[slot] = m
	guard := &e.aiActor.resident.downGuard
	old := guard.blocked
	guard.blocked = map[int]time.Time{81: w.now().Add(time.Hour)}
	if w.residentPetPracticeOffer(e) >= 0 {
		t.Fatal("closed area")
	}
	guard.blocked = old
	previous := e.eqRand
	e.eqRand = 100
	if w.residentPetPracticeOffer(e) >= 0 {
		t.Fatal("disabled encounters")
	}
	e.eqRand = previous
	hp := e.char.HP
	e.char.HP = 1
	if w.residentPetPracticeOffer(e) >= 0 {
		t.Fatal("injured player")
	}
	e.char.HP = hp
	e.party = &party{slots: [partyMax]*entity{e}}
	if w.residentPetPracticeOffer(e) >= 0 {
		t.Fatal("in party")
	}
	e.party = nil
	if w.residentPetPracticeOffer(e) != slot {
		t.Fatal("lost eligibility")
	}
}

func marefiaWalkRunner(t *testing.T, w *World, id int) func(string, int) {
	return func(want string, stopAt int) {
		t.Helper()
		w.Do(func() {
			e := w.players[id]
			if step, hint := w.marefiaJourney(e); step != want && !(want == mmGateRoad && (step == mmDoorFull || step == mmQuarryFull)) {
				t.Error("journey", step, hint, e.floor, e.x, e.y)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: want, Action: "start"})
		w.Do(func() {
			e := w.players[id]
			task := e.assistTask
			if task == nil {
				t.Error("missing step", want, w.playerTrainingBlock(e, w.importedAssistRoutes[want]))
				return
			}
			clock := w.now
			now := clock()
			defer func() { w.now = clock }()
			w.now = func() time.Time { return now }
			for i := 0; i < 2800 && e.assistTask != nil; i++ {
				now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.tickPlayerAssistTasks()
				if stopAt != 0 && e.floor == stopAt && (stopAt != 30301 || e.y <= 10) {
					return
				}
			}
			if stopAt != 0 || task.result().State != assistTaskCompleted {
				t.Error(task.result(), e.floor, e.x, e.y)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
	}
}
func equipCave(t *testing.T, w *World, e *entity) {
	for _, i := range []int{2358, 20738, 20739, 20615} {
		d := w.game.Items[i]
		s := data.EquipSlot(d.Type)
		it := w.newItem(d)
		if err := w.canEquip(e, it, s); err != nil {
			t.Error(i, err)
			return
		}
		e.inv[s] = it
	}
	for _, item := range []int{1513, 1506} {
		for range 7 {
			if w.addItem(e.inv, w.newItem(w.game.Items[item])) < 0 {
				t.Error("no room for staged supplies")
			}
		}
	}
}

func flyPlayerToMiranda(t *testing.T, w *World, id, feather int, runStep func(string, int)) {
	t.Helper()
	w.ItemUse(id, feather, 0)
	w.Do(func() {
		e := w.players[id]
		if e.floor != 5000 || e.x != 45 || e.y != 53 || w.hasItem(e, 13065) {
			t.Error("Ford landing", e.floor, e.x, e.y)
		}
	})

	runStep(flightStop, 31301)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	runStep(flightStop, 40)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	runStep(flightStop, 0)
	var plane *entity
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "1000") || e.floor != 6000 || e.x != 40 || e.y != 79 || e.char.Gold != 1500 {
			t.Error("station", step, hint, e.floor, e.x, e.y, e.char.Gold)
		}
		if poruRaised(e, e.pets.Pets[0]) {
			route := w.importedAssistRoutes[mmPoruReturn]
			delete(w.importedAssistRoutes, mmPoruReturn)
			step, hint := w.marefiaJourney(e)
			w.importedAssistRoutes[mmPoruReturn] = route
			if step != "" || !strings.Contains(hint, "暂勿") || e.char.Gold != 1500 {
				t.Error("missing landing route", step, hint)
			}
		}
		var ready bool
		plane, ready = w.activityVehicle(activities.Route{Floor: 6000, At: activities.Point{40, 78}, To: 5543, NPC: "chatroom/airplane6.arg"})
		if !ready {
			t.Error("no plane", len(w.buses), plane != nil)
		}
	})
	if t.Failed() {
		return
	}
	w.Talk(id, plane.id)
	w.Talk(id, plane.id)
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "到站") || e.char.Gold != 500 || e.party == nil || e.party.leader() != plane {
			t.Error("boarding", step, hint, e.char.Gold)
			return
		}
		clock := w.now
		now := clock()
		defer func() { w.now = clock }()
		w.now = func() time.Time { return now }
		for i := 0; i < 900 && e.party != nil; i++ {
			now = now.Add(time.Second)
			w.busLoop(plane)
		}
		if e.floor != 5543 || e.party != nil || e.char.Gold != 500 {
			t.Error("landing", e.floor, e.x, e.y, e.char.Gold)
		}
	})
	if t.Failed() {
		return
	}

}

func TestMarefiaPoruReturn(t *testing.T) {
	w, db, g := setup(t)
	facts := MarefiaReferences(g.PetTalk)
	if guide, ok := marefiaFieldGuide(marefiaQuestion("一代MM28级"), facts); !ok || !strings.Contains(guide.Text, poruReturnAdvice) {
		t.Error("return guide", guide)
	}
	if _, ok := marefiaFieldGuide(marefiaQuestion("二代MM28级"), facts); ok {
		t.Error("second generation received first return")
	}
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	var feather int
	w.Do(func() {
		e := w.players[id]
		w.Rules.EncounterRate = 0
		w.placeOnFloor(e, fishingVillage, 64, 58, 0)
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 28, 30
		w.publishPets(e)
		w.healPets(e)
		e.char.Gold = 999
		w.addItem(e.inv, w.newItem(g.Items[13065]))
		feather = w.airportFeatherSlot(e)
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "1000") {
			t.Error("short fare", step, hint)
		}
		e.char.Gold = 1500
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "药") {
			t.Error("short medicine", step, hint)
		}
		w.addItem(e.inv, w.newItem(g.Items[1506]))
		// 2402 is ordinary freight too. The bow is denied only by this flight.
		for _, tc := range []struct {
			id     int
			reason string
		}{{2402, "货物"}, {403, "禁运"}} {
			i := w.addItem(e.inv, w.newItem(g.Items[tc.id]))
			if i < 0 {
				t.Error("missing denied item", tc.id)
				return
			}
			if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, tc.reason) || !w.hasItem(e, 13065) {
				t.Error("denied cargo", tc.id, step, hint)
			}
			e.inv[i] = nil
		}
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "13065") || feather < 0 {
			t.Error("no return", step, hint)
		}
	})
	if t.Failed() {
		return
	}
	runStep := marefiaWalkRunner(t, w, id)
	flyPlayerToMiranda(t, w, id, feather, runStep)
	if t.Failed() {
		return
	}
	runStep(mmPoruReturn, 5540)
	w.AssistTaskControl(id, proto.AssistTaskControl{Action: "stop"})
	<-w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	runStep(mmPoruReturn, 0)
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "已到") || e.floor != 5540 || e.x != 226 || e.y != 430 || e.char.Gold != 500 || w.hasItem(e, 13065) || e.pets.Pets[0].Level != 28 || e.pets.Pets[0].LimitLevel != 30 {
			t.Error("practice", step, hint, e.floor, e.x, e.y, e.char.Gold)
		}
	})
}

// Keep the original already-equipped route checks separate from the no-ticket replay.
func checkExistingKelTicket(t *testing.T, w *World, actor *entity, slot int) {
	t.Helper()
	copyActor, inv := *actor, *actor.inv
	e := &copyActor
	e.inv = &inv
	// The ticket-only probes need a supplied actor; never add to the replay.
	for range campDoses {
		if w.addItem(e.inv, w.newItem(w.game.Items[1501])) < 0 {
			t.Fatal("probe medicine")
		}
	}
	ticket := w.addItem(e.inv, w.newItem(w.game.Items[13061]))
	m := e.pets.Pets[slot]
	if p, leg := w.residentMarefiaLeg(e); ticket < 0 || p != m || leg != mmKelFeather {
		t.Fatal("kel departure", leg, ticket, w.freeBagSlots(e), w.countItem(e, 1506), e.floor, m.Level, m.LimitLevel)
	}
	first := &w.importedAssistRoutes[mmKelReturn].script.Steps[0]
	old := first.At
	first.At = activities.Point{-1, -1}
	_, blockedLeg := w.residentMarefiaLeg(e)
	first.At = old
	if blockedLeg == mmKelFeather {
		t.Fatal("ticket for unreachable approach")
	}
	hazard := w.addItem(e.inv, w.newItem(w.game.Items[2609]))
	if hazard < 0 {
		t.Fatal("hazard setup")
	}
	if _, leg := w.residentMarefiaLeg(e); leg == mmKelFeather {
		t.Fatal("unsafe flight")
	}

	e.inv[hazard] = nil
	// Probe the next round on a copy without changing the replay's pet.
	probe := *e
	bag, next := *e.pets, *m
	probe.floor = 20301
	probe.pets = &bag
	next.Level, next.LimitLevel = 35, 40
	bag.Pets[slot] = &next
	if p, leg := w.residentMarefiaLeg(&probe); p != &next || leg != mmKelFeather {
		t.Error("next cap departure", leg)
	}
	held := e.inv[ticket]
	e.inv[ticket] = nil
	if _, leg := w.residentMarefiaLeg(e); leg == mmKelFeather {
		t.Fatal("travel without a ticket")
	}
	e.inv[ticket] = held
	stale := residentBid{trainee: m, marefiaLeg: mmKelFeather, practiceFeather: w.newItem(w.game.Items[13061])}
	if w.takeResidentMarefiaLeg(e, stale) || e.floor != 4000 || w.samugirPracticeTicket(e) != ticket {
		t.Fatal("stale kel ticket")
	}
}
