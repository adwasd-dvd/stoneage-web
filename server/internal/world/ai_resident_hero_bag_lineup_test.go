package world

import (
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/activities"
)

// Independent controls of the two native lineup decisions, at the observed
// post-discharge boundary. The longer A/B replay still owns proof of how the
// visit got here, the original checkout, and island entry.
func TestResidentHeroBagClinicLineupReview2178(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Fatal("required isolated game data unavailable; lineup controls not run")
	}
	for _, branch := range []string{"mount", "battle"} {
		t.Run(branch, func(t *testing.T) {
			cases := []string{"live_same_return", "intent_expired", "changed_patient", "no_clinic", "return_released", "low_hp"}
			if branch == "battle" {
				cases = append(cases, "unsafe_loyalty", "unsafe_no_replacement", "unavailable")
			}
			for _, name := range cases {
				t.Run(name, func(t *testing.T) {
					w, _, _ := setup(t)
					w.Do(func() { checkHeroBagClinicLineupReview2178(t, w, branch, name) })
					if w.Panics() != 0 {
						t.Fatal("world panicked; not a lineup result")
					}
				})
			}
		})
	}
}

func checkHeroBagClinicLineupReview2178(t *testing.T, w *World, branch, name string) {
	t.Helper()
	w.now = func() time.Time { return time.Unix(saEra+3600, 0) }
	w.rnd = rand.New(rand.NewPCG(2178, 155))
	e, now, _ := waitCapResident(t, w, false)
	if err := w.EnableResidentWorkLedger("on"); err != nil {
		t.Fatal(err)
	}
	r := e.aiActor.resident
	r.circuit, r.returning = &fishingCircuit, true
	e.char.Level, e.char.Charm = 102, 100
	e.char.Str, e.char.Tgh, e.char.Dex = 180, 180, 100
	e.char.HP, e.char.MP = w.maxHPMP(e)
	e.setEventDone(4)
	e.setEventNow(2)
	e.inv = &inventory{}
	if w.game.Items[2414] == nil || w.game.Battle == nil || w.game.Ride == nil {
		t.Fatal("requires native shell, pet and ride data")
	}
	e.inv[len(*e.inv)-1] = w.newItem(w.game.Items[2414])
	enemyID := w.aiActorMountEnemy(e)
	if enemyID <= 0 {
		t.Fatal("requires a native compatible pet")
	}
	makePet := func(raw int) *Pet {
		p := w.petFromEnemy(w.game.Battle.Enemies[enemyID])
		p.Owner, p.Level, p.VariableAI = e.char.ID, 10, 10000
		p.Str, p.Tgh, p.Dex = raw, raw, raw
		p.HP = w.petMaxHP(p)
		return p
	}
	e.pets.Pets, e.pets.Standby, e.pets.Ride, e.pets.Battle, e.pets.LearnRide = [PetSlots]*Pet{}, 0, -1, 2, 100
	current, other := makePet(100), makePet(15000)
	e.pets.Pets[2], e.pets.Pets[0] = current, other
	if branch == "mount" {
		// The native path wants to go on foot even though it can still ride.
		// No other mount candidate can obscure this particular comparison.
		e.pets.Pets[1], e.pets.Pets[0] = current, nil
		e.pets.Pets[2] = other
		w.setMountedPet(e, 1)
		if w.rideInfo(e, current) != "ok" || w.residentMountValue(e, nil)*100 < w.residentMountValue(e, current)*108 {
			t.Fatal("fixture must exercise comparison down from a legal mount, not invalidation")
		}
	} else {
		// The synthetic combat stats aren't earned growth from the native
		// birth roll. Rebase the measurement so this *optional* swap fixture
		// tests combat strength, not a negative measured-growth penalty.
		for _, pet := range []*Pet{current, other} {
			pet.Born = &[4]int{pet.Vital, pet.Str, pet.Tgh, pet.Dex}
		}
		currentOK, otherOK := w.residentBattlePetAvailable(e, 2), w.residentBattlePetAvailable(e, 0)
		currentValue, otherValue := w.residentBattlePetValue(e, current), w.residentBattlePetValue(e, other)
		if !currentOK || !otherOK || currentValue <= 0 || otherValue*100 < currentValue*115 {
			t.Fatalf("fixture must offer an optional upgrade over a usable current battle pet: available=%t/%t value=%d/%d", currentOK, otherOK, currentValue, otherValue)
		}
	}

	program := &residentHeroIslandEntryScript
	w.aiActors.scripts = map[string]*activities.Script{program.ID: program}
	w.aiActors.activityScripts = map[string]*activities.Script{heroBagReturnQuest: program}
	plan := activityPlanByID(t, heroBagReturnQuest)
	offer := w.residentFeatherOffer(e, fishingVillage, heroBagReturnFeather, maxGold(e.char.Trans))
	target := offer.good.price + w.residentProtectedGold(e) + w.residentTravelWorkingGold(e, plan) + heroStorageReserve(e, plan)
	deadline, intentUntil := now.Add(time.Minute), now.Add(30*time.Second)
	fare := w.quoteHeroBagFare(e, program, deadline, target)
	if fare == nil {
		t.Fatal("fixture lacks the original native fare quote")
	}
	bid := residentBid{Goal: "quest", Quest: heroBagReturnQuest, Script: program.ID}
	res := &residentWorkResume{Key: residentBidWorkKey(bid), Bid: bid, Tries: 1, Deadline: deadline, heroBagFare: fare}
	bid.fundedDispatch = res
	ranking := &[13]residentBid{bid}
	r.intent = residentIntent{Goal: "quest", Ranking: ranking, Until: intentUntil}
	l := &residentWorkLedger{Life: e.char.ID, Resume: res, wasReturning: true}
	r.workLedger = l
	clinic := &residentHeroBagClinic{pets: e.pets.Pets, battle: e.pets.Battle, ride: e.pets.Ride, phase: heroBagClinicExited}
	trip := &residentHeroBagReturn{ranking: ranking, until: intentUntil, deadline: deadline, clinic: clinic}
	res.heroBagReturn = trip
	if !w.canKeepHeroBagFare(e, l, res) {
		t.Fatalf("invalid same-return fixture: %s", continuityBagReturnState2178(w, e, l, res, plan))
	}

	switch name {
	case "intent_expired":
		*now = intentUntil // Intent expires strictly before the original fare.
	case "changed_patient":
		copyPet := *e.pets.Pets[2]
		e.pets.Pets[2] = &copyPet // identical stats, different patient.
	case "no_clinic":
		trip.clinic = nil
	case "return_released":
		l.Resume = nil
	case "low_hp":
		current.HP = 1
	case "unsafe_loyalty", "unsafe_no_replacement":
		current.VariableAI, e.char.Charm = 0, 0
		if w.petLoyalty(e, current) >= residentSafeBattleLoyalty {
			t.Fatal("unsafe-loyalty control still has a safe pet")
		}
		if name == "unsafe_no_replacement" {
			other.Guard = true
		}
	case "unavailable":
		current.Guard = true
	}
	head, gold, nextReview := l.Resume, e.char.Gold, r.nextMountReview
	if branch == "mount" {
		w.maintainAIActorMount(e)
		want := -1
		if name == "live_same_return" {
			want = 1
			if r.nextMountReview != nextReview {
				t.Fatal("deferring an optional review must not advance its clock")
			}
		}
		if e.pets.Ride != want || e.pets.Battle != 2 {
			t.Fatalf("mount decision: got battle/ride %d/%d, want 2/%d", e.pets.Battle, e.pets.Ride, want)
		}
	} else {
		w.improveResidentBattlePet(e)
		want := 0
		if name == "live_same_return" {
			want = 2
		} else if name == "unsafe_no_replacement" {
			want = -1
		}
		if e.pets.Battle != want || e.pets.Ride != -1 {
			t.Fatalf("battle decision: got battle/ride %d/%d, want %d/-1", e.pets.Battle, e.pets.Ride, want)
		}
	}
	if l.Resume != head || e.char.Gold != gold || res.ticketPaid || w.residentQuestFeatherCount(e, heroBagReturnFeather) != 0 ||
		!res.Deadline.Equal(deadline) || !r.intent.Until.Equal(intentUntil) || !res.NextTry.IsZero() || res.Tries != 1 {
		t.Fatal("lineup review changed the unpaid dispatch, deadlines or fare assets")
	}
	if name == "live_same_return" && !w.canKeepHeroBagFare(e, l, res) {
		t.Fatal("unchanged lineup should keep the live original unpaid return eligible")
	}
}
