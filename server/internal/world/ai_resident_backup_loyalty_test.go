package world

import (
	"fmt"
	"log/slog"
	"math/rand/v2"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/store"
)

func TestResidentAbuKeepsOneUsableBackupWhileLoyaltyRecovers(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
		e.char.Level, e.char.Charm, e.char.HP = 55, 30, -1
		e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 40, 62, 75, 95
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.inv = &inventory{}
		foe := enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0))
		provisional := petFromFighter(foe, e.char.ID)
		if w.petLoyalty(e, provisional) != 36 || !w.residentCanRecruitBackup(e) || !w.residentBackupProspectFits(e, provisional, 0) {
			t.Error("first usable recruit must remain eligible")
		}
		e.char.Charm = 15
		if w.residentBackupProspectFits(e, provisional, 0) {
			t.Error("unsafe first recruit")
		}
		e.char.Charm = 30
		e.pets.Pets[0], e.pets.Battle = provisional, 0
		if !w.residentNeedsReplacementPet(e) || w.residentCanRecruitBackup(e) {
			t.Error("loyalty gap remains, but this area cannot fill it")
		}
		foe.HP = 12
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil || ft.pet != 0 {
			t.Error("the provisional recruit should join")
			return
		}
		player := ft.b.F[ft.slot]
		if got := w.residentBackupCaptureTarget(e, player); got != -1 {
			t.Errorf("duplicate target %d", got)
		}
		// Keep the target constant and isolate the generic capture gate
		// on the approach as well as on the recruitment floor.
		player.CaptureUp = 99
		for i := 1; i < len(e.pets.Pets)-1; i++ {
			spare := *provisional
			spare.Level = 1
			e.pets.Pets[i] = &spare
		}
		for _, floor := range []int{10005, 10006} {
			e.floor = floor
			if cmd := w.residentCaptureCommand(e, player); cmd != nil || ft.backupCaptureAttempts != 0 {
				t.Errorf("floor %d: generic capture used the last slot for an unreliable backup", floor)
			}
		}
		// A new recruit at the same level can clear the cutoff now, but
		// the current one has lost loyalty. Keep the opportunity open.
		e.char.Charm = 38
		provisional.VariableAI = -1000
		if !w.residentNeedsReplacementPet(e) || !w.residentCanRecruitBackup(e) || w.residentBackupCaptureTarget(e, player) != foe.Slot {
			t.Errorf("missed reliable recruit: old %d new %d", w.petLoyalty(e, provisional), w.petLoyalty(e, petFromFighter(foe, e.char.ID)))
		}
		provisional.VariableAI = 0
		if w.residentNeedsReplacementPet(e) {
			t.Error("loyalty restored but still seeking a backup")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic in loyalty test")
	}
}

func TestResidentAbuChecksLoyaltyBeforePayingForStorage(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, p.resident.circuit.villageFloor, 75, 56)
		e.char.Level, e.char.Charm, e.char.Gold, e.char.HP = 55, 30, 2500, -1
		e.pets = &petBag{Battle: 0, Ride: -1}
		for i := range e.pets.Pets {
			e.pets.Pets[i] = petFromFighter(enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0)), e.char.ID)
			e.pets.Pets[i].VariableAI = -1000
		}
		spare := w.petFromEnemy(game.Battle.Enemies[140])
		spare.Owner = e.char.ID
		e.pets.Pets[4] = spare
		if !w.residentNeedsReplacementPet(e) || w.residentBackupStorageSlot(e) != -1 {
			t.Error("no reliable recruit in Abu, keep the roster")
		}
		e.char.Charm = 38
		if w.residentBackupStorageSlot(e) != 4 {
			t.Error("a level 28 recruit now clears the cutoff")
		}
		if e.pets.Pets[4] != spare || e.char.Gold != 2500 {
			t.Error("a storage quote changed the roster or gold")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic in backup storage check")
	}
}

func TestResidentAbuBackupLoyaltyCutoffs(t *testing.T) {
	w, _, game := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
		e.char.Level, e.char.HP = 55, -1
		e.inv = &inventory{}
		for _, tc := range []struct {
			charm, loyalty    int
			first, additional bool
		}{
			{16, 19, false, false},
			{17, 20, true, false},
			{37, 44, true, false},
			{38, 45, true, true},
		} {
			e.char.Charm = tc.charm
			e.pets = &petBag{Battle: -1, Ride: -1}
			candidate := petFromFighter(enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0)), e.char.ID)
			if got := w.petLoyalty(e, candidate); got != tc.loyalty {
				t.Errorf("charm %d: loyalty %d, want %d", tc.charm, got, tc.loyalty)
				continue
			}
			if got := w.residentBackupProspectFits(e, candidate, 0); got != tc.first {
				t.Errorf("loyalty %d: first recruit accepted = %t", tc.loyalty, got)
			}
			if !tc.first {
				continue
			}
			current := *candidate
			e.pets.Pets[0], e.pets.Battle = &current, 0
			if got := w.residentNeedsReplacementPet(e); got != (tc.loyalty < 45) {
				t.Errorf("loyalty %d: replacement needed = %t", tc.loyalty, got)
			}
			// Keep the existing pet usable but below the reliable cutoff so
			// the replacement path is still open for a loyalty-45 prospect.
			if tc.loyalty == 45 {
				current.VariableAI -= 100
			}
			if !w.residentNeedsReplacementPet(e) || !w.residentHasBackup(e, 20) {
				t.Errorf("loyalty %d: expected a usable but unreliable incumbent", tc.loyalty)
				continue
			}
			if got := w.residentBackupProspectFits(e, candidate, 0); got != tc.additional {
				t.Errorf("loyalty %d: additional prospect accepted = %t", tc.loyalty, got)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic in loyalty cutoff test")
	}
}

func TestResidentAbuBackupFeedsBeforeBattle(t *testing.T) {
	checkAbuBackupCare(t, true)
}

func TestResidentAbuBackupWithoutFood(t *testing.T) {
	checkAbuBackupCare(t, false)
}

func checkAbuBackupCare(t *testing.T, withFood bool) {
	t.Helper()
	for _, tc := range []struct{ charm, loyalty int }{{17, 20}, {37, 44}, {38, 45}} {
		t.Run(fmt.Sprintf("loyalty%d", tc.loyalty), func(t *testing.T) {
			w, _, game := setup(t)
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Error(err)
					return
				}
				w.EnableAIResidentExpeditions()
				e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
				e.char.Level, e.char.Charm, e.char.HP = 55, tc.charm, -1
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 40, 62, 75, 95
				e.inv = &inventory{}
				e.pets = &petBag{Battle: -1, Ride: -1}
				foe := enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0))
				pet := petFromFighter(foe, e.char.ID)
				if got := w.petLoyalty(e, pet); got != tc.loyalty || !w.residentBackupProspectFits(e, pet, 0) {
					t.Errorf("expected eligible first recruit at loyalty %d, got %d", tc.loyalty, got)
					return
				}
				// Begin after recruitment with the new pet selected for battle.
				e.pets.Pets[0], e.pets.Battle = pet, 0
				if withFood {
					food := game.Items[1598] // 安抚之素 (忠30)
					if residentPetFoodLoyalty(food) != 30 {
						t.Error("missing native loyalty food 1598")
						return
					}
					e.inv[data.EquipSlots] = w.newItem(food)
					if !w.stepResidentPetCare(e) || e.inv[data.EquipSlots] != nil {
						t.Error("did not consume the carried pet food")
						return
					}
					after := w.petLoyalty(e, pet)
					if after < residentReliableBackupLoyalty || after <= tc.loyalty || w.residentNeedsReplacementPet(e) {
						t.Errorf("loyalty %d -> %d, replacement needed = %t", tc.loyalty, after, w.residentNeedsReplacementPet(e))
					}
				} else {
					// Give the resident enough money so lack of funds cannot
					// explain a refusal to seek charm treatment.
					e.char.Gold = 50000
					if w.residentDiscretionaryGold(e)/4 < charmCost(&e.char) {
						t.Error("expected funds for a charm treatment")
						return
					}
					if w.stepResidentPetCare(e) || w.petLoyalty(e, pet) != tc.loyalty {
						t.Error("empty bag in Abu should leave loyalty unchanged")
					}
					if w.residentUsefulCharmTreatment(e) || w.residentLoyaltyCharmPet(e) != nil {
						t.Error("unexpected charm treatment for an already obedient recruit")
					}
					if got := w.residentNeedsReplacementPet(e); got != (tc.loyalty < 45) {
						t.Errorf("loyalty %d: replacement needed = %t", tc.loyalty, got)
					}
				}
				w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
				if e.fight == nil || e.fight.pet != 0 || e.pets.Pets[0] != pet {
					t.Error("selected recruit did not join the battle")
				}
			})
			if w.Panics() != 0 {
				t.Fatal("panic during backup care")
			}
		})
	}
}

func TestResidentAbuBackupLoyaltyReload(t *testing.T) {
	game := testWorldGame(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "backup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cases := []struct{ charm, loyalty int }{{17, 20}, {37, 44}, {38, 45}}
	for pass := 0; pass < 2; pass++ {
		w := New(game, db, slog.Default(), 1)
		defer close(w.saves)
		if err := w.LoadAIActors(t.Context(), 1, len(cases)); err != nil {
			t.Fatal(err)
		}
		w.EnableAIResidentExpeditions()
		for i, tc := range cases {
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], 10006, 25+i, 50)
			if pass == 0 {
				e.char.Level, e.char.Charm, e.char.HP = 55, tc.charm, -1
				e.char.Vital, e.char.Str, e.char.Tgh, e.char.Dex = 40, 62, 75, 95
				e.char.HP, e.char.MP = w.maxHPMP(e)
				e.inv = &inventory{}
				e.pets = &petBag{Battle: 0, Ride: -1}
				e.pets.Pets[0] = petFromFighter(enemyFighter(w, game.Battle.Enemies[275], 28, battle.EnemySlot(0)), e.char.ID)
				w.saveAIActor(e)
			}
			p := e.pets.Pets[0]
			if p == nil || e.pets.freeCount() != PetSlots-1 || e.pets.Battle != 0 || p.Owner != e.char.ID || p.Level != 28 || w.petLoyalty(e, p) != tc.loyalty {
				t.Fatalf("pass %d loyalty %d: unexpected roster or loyalty", pass, tc.loyalty)
			}
			if need, can := w.residentNeedsReplacementPet(e), w.residentCanRecruitBackup(e); need != (tc.loyalty < 45) || can {
				t.Errorf("pass %d loyalty %d: needs replacement=%t, can recruit=%t", pass, tc.loyalty, need, can)
			}
			if pass == 1 {
				checkReloadedBackupEncounter(t, w, e, tc.loyalty)
			}
		}
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
	}
}

func checkReloadedBackupEncounter(t *testing.T, w *World, e *entity, loyalty int) {
	t.Helper()
	p := e.pets.Pets[0]
	w.chooseResidentIntent(e)
	intent := e.aiActor.resident.intent
	if intent.Ranking == nil || intent.Goal != "pet" || w.residentAbuPetPractice(e).target <= p.Level {
		t.Fatalf("loyalty %d: expected practice, got %q (%s)", loyalty, intent.Goal, intent.Reason)
	}
	area := w.game.Battle.AreaAt(e.floor, e.x, e.y)
	if area == nil || area.Index != 78 {
		t.Fatalf("not in Abu recruitment area at %d,%d", e.x, e.y)
	}
	// Match the native encounter and combat streams across loyalty bands.
	w.rnd = rand.New(rand.NewPCG(47, 1))
	w.startBattle(e, area)
	ft := e.fight
	if ft == nil || ft.pet != 0 {
		t.Fatal("no encounter with the reloaded pet")
	}
	ft.b.Rnd = rand.New(rand.NewPCG(1, 1))
	commands, captures := 0, 0
	for e.fight == ft && commands < 40 {
		w.aiBattleCommands(e)
		if ft.cmd == nil {
			t.Fatal("missing AI command")
		}
		commands++
		if ft.cmd.Kind == battle.Capture {
			captures++
		}
		w.resolveTurn(ft.room)
	}
	// A reliable pet leaves ordinary captures enabled. Count those separately
	// from attempts to recruit a replacement.
	added := PetSlots - 1 - e.pets.freeCount()
	t.Logf("loyalty %d goal %s commands %d captures %d backup attempts %d added %d", loyalty, intent.Goal, commands, captures, ft.backupCaptureAttempts, added)
	if e.fight != nil || commands == 0 || ft.backupCaptureAttempts != 0 || e.pets.Pets[0] != p {
		t.Errorf("loyalty %d: expected completed encounter without replacing the active pet", loyalty)
	}
	if loyalty < residentReliableBackupLoyalty && (captures != 0 || added != 0) {
		t.Errorf("loyalty %d: unexpected capture with a usable backup", loyalty)
	}
}
