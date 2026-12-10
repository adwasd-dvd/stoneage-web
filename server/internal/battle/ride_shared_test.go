package battle

import "testing"

// One pet as both the mount and the battle pet (#623) has one HP, as in the
// original, where a single character stands behind both roles.

// sharedMount is an owner riding the pet that also fights at slot 5, facing
// one enemy. The pet has 100 HP and the same defence as its owner, so the
// two halve a blow between them.
func sharedMount(seed uint64) (b *Battle, owner, pet, enemy *Fighter) {
	b = New(rnd(seed))
	owner = player(0)
	owner.HP, owner.MaxHP, owner.Def = 5000, 5000, 50
	pet = &Fighter{Slot: 5, Name: "pet", Pet: true, Level: 20, HP: 100, MaxHP: 100, Atk: 50, Def: 50, Quick: 10}
	owner.Ride = &Mount{Name: "pet", Level: 20, HP: 100, MaxHP: 100, Atk: 50, Def: 50, Quick: 10}
	enemy = &Fighter{Slot: EnemySlot(0), Name: "foe", Level: 20, HP: 100000, MaxHP: 100000, Exp: 100, Tactics: "gu:1"}
	b.Add(owner)
	b.Add(pet)
	b.Add(enemy)
	owner.Ride.ShareHP(pet)
	return b, owner, pet, enemy
}

func petDown(events []Event, slot int) bool {
	for _, e := range events {
		if e.Actor == slot && e.Dead && e.HP == 0 {
			return true
		}
	}
	return false
}

func TestSharedMountGoesDownFromItsShareAlone(t *testing.T) {
	b, owner, pet, _ := sharedMount(3)
	dmg := 400
	share, fell := owner.rideSplit(&dmg)
	if share < 100 || !fell || !owner.Ride.Fell {
		t.Fatalf("the mount should fall under its share: share=%d fell=%v", share, fell)
	}
	var events []Event
	b.syncSharedMounts(&events)
	if pet.HP != 0 || pet.Alive() || !petDown(events, pet.Slot) || owner.riding() || owner.mounted() {
		t.Fatalf("the pet must be down as a fighter too: hp=%d events=%+v", pet.HP, events)
	}
}

func TestSharedMountGoesDownFromDirectDamageAlone(t *testing.T) {
	b, owner, pet, _ := sharedMount(4)
	pet.HP = 0 // struck down as a fighter
	var events []Event
	b.syncSharedMounts(&events)
	if owner.rideHP() != 0 || owner.riding() {
		t.Fatalf("the mount has the same HP and takes no more share: rideHP=%d", owner.rideHP())
	}
	// As in the original the owner stays in the saddle until the next blow,
	// which lands whole and throws them off.
	if !owner.mounted() || owner.Ride.Fell {
		t.Fatal("the owner is thrown off by the next blow, not before")
	}
	dmg := 90
	share, fell := owner.rideSplit(&dmg)
	if share != 0 || dmg != 90 || !fell || !owner.Ride.Fell || owner.mounted() {
		t.Fatalf("the blow should land whole and unseat the owner: share=%d dmg=%d fell=%v", share, dmg, fell)
	}
}

func TestSharedMountGoesDownFromBothTogether(t *testing.T) {
	b, owner, pet, _ := sharedMount(5)
	// Neither loss alone is enough: about half of 120 as the mount, 50 as
	// the fighter.
	dmg := 120
	share, fell := owner.rideSplit(&dmg)
	if fell || share <= 0 || share >= 100 {
		t.Fatalf("the share alone must not down the pet: share=%d fell=%v", share, fell)
	}
	pet.HP -= 50
	if pet.HP <= 0 {
		t.Fatal("the direct damage alone must not down the pet")
	}
	var events []Event
	b.syncSharedMounts(&events)
	if pet.HP != 0 || pet.Alive() || owner.rideHP() != 0 || owner.riding() || !petDown(events, pet.Slot) {
		t.Fatalf("both losses come off one HP: pet=%d ride=%d events=%+v", pet.HP, owner.rideHP(), events)
	}
}

func TestSharedMountLossesAddUpWhileItStands(t *testing.T) {
	b, owner, pet, _ := sharedMount(6)
	dmg := 40
	share, _ := owner.rideSplit(&dmg)
	pet.HP -= 30
	var events []Event
	b.syncSharedMounts(&events)
	want := 100 - share - 30
	if pet.HP != want || owner.rideHP() != want || !pet.Alive() || !owner.riding() {
		t.Fatalf("HP should be %d in both roles: pet=%d ride=%d", want, pet.HP, owner.rideHP())
	}
	if len(events) != 1 || events[0].Actor != pet.Slot || events[0].Damage != share || events[0].HP != want {
		t.Fatalf("the clients should see what the fighter lost as the mount: %+v", events)
	}
	// Healing meant for the mount reaches the fighter as well.
	owner.Ride.HP += 10
	b.syncSharedMounts(&events)
	if pet.HP != want+10 || owner.rideHP() != want+10 {
		t.Fatalf("a heal should show in both roles: pet=%d ride=%d", pet.HP, owner.rideHP())
	}
}

func TestDownedSharedMountNeitherActsNorAbsorbs(t *testing.T) {
	b, owner, pet, enemy := sharedMount(7)
	b.ShareExp = true
	dmg := 400
	owner.rideSplit(&dmg)
	events := b.Resolve(map[int]Command{0: {Kind: Guard, Target: -1}, 5: {Kind: Attack, Target: enemy.Slot}})
	for _, e := range events {
		if e.Actor == pet.Slot && e.Kind == Attack {
			t.Fatalf("a downed pet must not act: %+v", e)
		}
	}
	if !petDown(events, pet.Slot) || pet.Alive() {
		t.Fatalf("the pet should be reported down: %+v", events)
	}
	before := owner.HP
	dmg = 80
	if share, _ := owner.rideSplit(&dmg); share != 0 || dmg != 80 {
		t.Fatalf("a downed mount absorbs nothing: share=%d dmg=%d", share, dmg)
	}
	if owner.HP != before || owner.rideAtk() != float64(owner.Atk) || owner.rideDef() != float64(owner.Def) {
		t.Fatal("after the fall the owner fights on foot")
	}
	// Later defeats pay neither role of the downed pet.
	enemy.HP, enemy.KilledBy = 0, owner.Slot
	b.settleEnemyRewards(nil)
	if pet.SharedExp != 0 || owner.Ride.SharedExp != 0 || owner.SharedExp == 0 {
		t.Fatalf("only the owner earns: owner=%d pet=%d mount=%d", owner.SharedExp, pet.SharedExp, owner.Ride.SharedExp)
	}
	// Healing aimed at the mount does not stand the fighter up again.
	owner.Ride.HP = 60
	b.syncSharedMounts(&events)
	if pet.HP != 0 || pet.Alive() || owner.rideHP() != 0 {
		t.Fatalf("the downed pet stays down: pet=%d ride=%d", pet.HP, owner.rideHP())
	}
}
