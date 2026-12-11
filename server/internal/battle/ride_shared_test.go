package battle

import (
	"testing"

	"sa/server/internal/data"
)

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
	// the fighter. The share shows on the fighter at once, not at the end of
	// the action.
	dmg := 120
	share, fell := owner.rideSplit(&dmg)
	if fell || share <= 0 || share >= 100 || pet.HP != 100-share || !pet.Alive() {
		t.Fatalf("the share alone must not down the pet: share=%d fell=%v pet=%d", share, fell, pet.HP)
	}
	if share+50 < 100 {
		t.Fatalf("fixture: the two losses should add up to the pet's HP, share=%d", share)
	}
	pet.HP -= 50
	if owner.riding() || owner.rideHP() != 0 || pet.HP != 0 || pet.Alive() {
		t.Fatalf("both losses come off one HP: pet=%d ride=%d", pet.HP, owner.rideHP())
	}
	var events []Event
	b.syncSharedMounts(&events)
	if !petDown(events, pet.Slot) {
		t.Fatalf("the clients should be told the fighter is down: %+v", events)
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

// downedAsFighter is sharedMount with the pet already struck down as a
// fighter: the owner is still in the saddle, on a ride pet with no HP.
func downedAsFighter(t *testing.T, seed uint64) (b *Battle, owner, pet, enemy *Fighter) {
	t.Helper()
	b, owner, pet, enemy = sharedMount(seed)
	owner.Luck = 0
	pet.HP = 0
	if owner.riding() || !owner.mounted() || owner.Ride.Fell {
		t.Fatal("fixture: the owner should still be mounted on a ride pet with no HP")
	}
	return b, owner, pet, enemy
}

// The original's spell routines treat a ride pet without HP as no ride pet:
// the owner takes the whole spell and is not thrown off. Only the physical
// routines and the skills that unseat by the ride slot drop the owner.
func TestSpellOnDeadSharedMountHitsOwnerWholeAndLeavesThemMounted(t *testing.T) {
	b, owner, _, enemy := downedAsFighter(t, 11)
	enemy.Mag = &MagicSkill{Lv: [4]int{100, 100, 100, 100}}
	b.AttMagics = make([]data.AttMagic, 2)
	b.AttMagics[0].Field[1][2] = true
	before := owner.HP
	var events []Event
	b.attackMagic(enemy, Command{Target: owner.Slot, Magic: &data.Magic{Name: "火系精灵", Option: "火|100|1"}}, &events)
	if len(events) != 1 || events[0].Result != MagicDamage || events[0].Damage <= 0 {
		t.Fatalf("expected one spell impact: %+v", events)
	}
	e := events[0]
	if e.PetDamage != 0 || e.Fall || owner.Ride.Fell || !owner.mounted() || before-owner.HP != e.Damage {
		t.Fatalf("the spell should land whole on the owner and leave them mounted: %+v", e)
	}
	// The next physical blow does throw them off.
	dmg := 30
	if _, fell := owner.rideSplit(&dmg); !fell || dmg != 30 || owner.mounted() {
		t.Fatal("a physical blow should unseat the owner")
	}
}

func TestItemSpellOnDeadSharedMountLeavesOwnerMounted(t *testing.T) {
	b, owner, _, enemy := downedAsFighter(t, 12)
	enemy.Atk = 400
	before := owner.HP
	var events []Event
	b.toCallDragon(enemy, Command{Target: owner.Slot, Magic: &data.Magic{Name: "召唤", Option: "0|400"}}, &events)
	if len(events) != 1 || events[0].Result != MagicDamage {
		t.Fatalf("expected one summoned strike: %+v", events)
	}
	e := events[0]
	if e.PetDamage != 0 || e.Fall || owner.Ride.Fell || !owner.mounted() || before-owner.HP != e.Damage || e.Damage <= 0 {
		t.Fatalf("the strike should land whole on the owner and leave them mounted: %+v", e)
	}
}

func TestProfessionSpellOnDeadSharedMountLeavesOwnerMounted(t *testing.T) {
	b, owner, _, enemy := downedAsFighter(t, 13)
	before := owner.HP
	var e Event
	b.applyProfessionMagicDamage(enemy, owner, 100, &e)
	if e.PetDamage != 0 || e.Fall || owner.Ride.Fell || !owner.mounted() || before-owner.HP != 100 {
		t.Fatalf("the profession spell should land whole and leave the owner mounted: %+v hp=%d", e, before-owner.HP)
	}
	// The blood-worm tick is still halved for the owner and does not unseat.
	owner.professionWormCaster = enemy
	before = owner.HP
	var events []Event
	b.tickProfessionWorms(owner, &events)
	if len(events) == 0 || events[0].Damage != 20 || events[0].PetDamage != 20 || events[0].Fall ||
		before-owner.HP != 20 || !owner.mounted() {
		t.Fatalf("the worm tick should take half from the owner and leave them mounted: %+v", events)
	}
}

// The physical routines drop the rider of a ride pet with no HP, whoever
// ends up taking the blow.
func TestProfessionStrikeUnseatsOwnerOfDeadSharedMount(t *testing.T) {
	b, owner, _, enemy := downedAsFighter(t, 14)
	before := owner.HP
	e := b.finishProfessionCavalry(enemy, owner, 100, 80, Event{Result: Normal})
	if !e.Fall || !owner.Ride.Fell || e.PetDamage != 0 || before-owner.HP != 100 {
		t.Fatalf("the profession strike should land whole and unseat: %+v lost=%d", e, before-owner.HP)
	}

	// A sprung trap turns the blow on the mounted attacker.
	_, owner, _, enemy = downedAsFighter(t, 15)
	enemy.professionTrapTurns, enemy.professionTrapDamage = 3, 50
	before = owner.HP
	var trap Event
	springProfessionTrap(owner, enemy, &trap)
	if !trap.Fall || !owner.Ride.Fell || trap.PetDamage != 0 || before-owner.HP != 50 {
		t.Fatalf("the trap should hit the attacker whole and unseat them: %+v lost=%d", trap, before-owner.HP)
	}

	// So does the recoil from needle skin.
	_, owner, _, enemy = downedAsFighter(t, 16)
	before = owner.HP
	recoil := owner.needleRecoil(enemy, 40)
	if !recoil.Fall || !owner.Ride.Fell || recoil.PetDamage != 0 || before-owner.HP != 20 {
		t.Fatalf("the recoil should hit the attacker whole and unseat them: %+v", recoil)
	}
}

func TestBarrierReactionsUnseatOwnerOfDeadSharedMount(t *testing.T) {
	// A nullified blow still drops the rider.
	b, owner, _, enemy := downedAsFighter(t, 17)
	enemy.Atk, enemy.FixAtk = 400, 400
	var e Event
	for range 100 {
		owner.Vanish = 1
		if e, _ = b.attackOnce(enemy, owner, attackOpts{}, false); e.Result == Vanished {
			break
		}
	}
	if e.Result != Vanished || !e.Fall || !owner.Ride.Fell || owner.HP != owner.MaxHP {
		t.Fatalf("a nullified blow should still unseat: %+v", e)
	}

	// A reflected blow lands on the mounted attacker and drops them.
	b, owner, _, enemy = downedAsFighter(t, 18)
	owner.Atk, owner.FixAtk = 400, 400
	for range 100 {
		enemy.Reflect = 1
		if e, _ = b.attackOnce(owner, enemy, attackOpts{}, false); e.Result == Reflected {
			break
		}
	}
	if e.Result != Reflected || !e.Fall || !owner.Ride.Fell || owner.HP >= owner.MaxHP {
		t.Fatalf("a reflected blow should unseat the attacker: %+v", e)
	}
}

func TestDrainSkillUnseatsOwnerOfDeadSharedMount(t *testing.T) {
	b, owner, _, enemy := downedAsFighter(t, 19)
	before := owner.HP
	var events []Event
	b.drainAll(enemy, &data.Skill{Name: "群蝠四窜", Func: "PETSKILL_BatFly"}, &events)
	var hit *Event
	for i := range events {
		if events[i].Target == owner.Slot {
			hit = &events[i]
		}
	}
	// The owner loses the riding share (a twentieth), not the tenth of a
	// fighter on foot.
	if hit == nil || !hit.Fall || !owner.Ride.Fell || hit.PetDamage != 1 || before-owner.HP != before/20 {
		t.Fatalf("the drain should take the riding share and unseat: %+v lost=%d", hit, before-owner.HP)
	}
}

// An area spell reaches the owner and the pet in one action. Whichever is
// struck first can bring the shared HP to 0; the rest of the same action
// already sees the pet down.
func TestAreaSpellSeesSharedMountDownWithinTheSameAction(t *testing.T) {
	b, owner, pet, enemy := sharedMount(21)
	owner.Luck, pet.Level = 0, 1
	owner.Ride.HP = 1
	owner.Ride.Sync()
	if pet.HP != 1 {
		t.Fatalf("fixture: shared HP should be 1, got %d", pet.HP)
	}
	enemy.Mag = &MagicSkill{Lv: [4]int{100, 100, 100, 100}}
	b.AttMagics = make([]data.AttMagic, 2)
	for i := range b.AttMagics[0].Field {
		for j := range b.AttMagics[0].Field[i] {
			b.AttMagics[0].Field[i][j] = true
		}
	}
	before := owner.HP
	var events []Event
	b.attackMagic(enemy, Command{Target: 20, Magic: &data.Magic{Name: "火系精灵", Option: "火|100|1"}}, &events)
	if len(events) != 2 {
		t.Fatalf("the spell should reach the owner and the pet: %+v", events)
	}
	first, second := events[0], events[1]
	switch {
	case first.Target == owner.Slot && second.Target == pet.Slot:
		// The owner's hit takes the pet's last HP as the mount's share and
		// throws the owner off. The pet's own entry then finds it at 0.
		if !first.Fall || first.PetDamage <= 0 || !owner.Ride.Fell {
			t.Fatalf("the mount's share should down the pet and unseat: %+v", first)
		}
		if !second.Dead || second.HP != 0 {
			t.Fatalf("the pet's own entry should already find it down: %+v", second)
		}
	case first.Target == pet.Slot && second.Target == owner.Slot:
		// The pet falls to its own hit. The owner's hit, later in the same
		// action, finds a ride pet with no HP: whole damage, still mounted.
		if !first.Dead || first.HP != 0 {
			t.Fatalf("the pet should fall to its own hit: %+v", first)
		}
		if second.PetDamage != 0 || second.Fall || owner.Ride.Fell || before-owner.HP != second.Damage {
			t.Fatalf("the owner's hit should already see the pet down: %+v", second)
		}
	default:
		t.Fatalf("unexpected targets: %+v", events)
	}
	if pet.HP != 0 || pet.Alive() || owner.rideHP() != 0 || owner.riding() {
		t.Fatalf("the pet must be down in both roles: pet=%d ride=%d", pet.HP, owner.rideHP())
	}
	// Its fall was already reported inside the action; no second report.
	n := len(events)
	b.syncSharedMounts(&events)
	if len(events) != n {
		t.Fatalf("the fall should be reported once: %+v", events[n:])
	}
}

// downReports counts how often the events show the slot going down, by a hit
// aimed at it or by the notice for what it lost as the mount.
func downReports(events []Event, slot int) (n int) {
	for _, e := range events {
		if e.Dead && e.HP == 0 && (e.Target == slot || e.Actor == slot && e.Kind == Poison) {
			n++
		}
	}
	return n
}

// Within one turn the pet can be struck down, revived, and brought down
// again by its share as the mount. Each fall is its own report: the notice
// for the second one is not hidden by the first.
func TestSharedMountSecondFallInOneTurnIsReportedAgain(t *testing.T) {
	b, owner, pet, enemy := sharedMount(23)
	var events []Event
	b.syncSharedMounts(&events)

	// First action: a direct hit downs the pet and says so itself.
	pet.HP = 0
	events = append(events, Event{Actor: enemy.Slot, Kind: Attack, Target: pet.Slot, Damage: 100, Dead: true, Guardian: -1})
	b.syncSharedMounts(&events)
	if n := downReports(events, pet.Slot); n != 1 {
		t.Fatalf("one action, one fall, one report: got %d in %+v", n, events)
	}

	// Second action: it is revived as a fighter, which stands it up in both roles.
	pet.HP = 50
	events = append(events, Event{Actor: owner.Slot, Kind: Revive, Target: pet.Slot, Damage: 50, HP: 50, Guardian: -1})
	b.syncSharedMounts(&events)
	if owner.rideHP() != 50 || !owner.riding() || downReports(events, pet.Slot) != 1 {
		t.Fatalf("revived in both roles, nothing new reported: ride=%d %+v", owner.rideHP(), events)
	}

	// Third action: a blow on the owner takes the rest as the mount's share.
	// No event of this action is aimed at the pet, so the notice must come.
	dmg := 400
	if _, fall := owner.rideSplit(&dmg); !fall {
		t.Fatal("the share should down the mount and unseat the owner")
	}
	events = append(events, Event{Actor: enemy.Slot, Kind: Attack, Target: owner.Slot, Damage: dmg, HP: owner.HP, Fall: true, Guardian: -1})
	b.syncSharedMounts(&events)
	if n := downReports(events, pet.Slot); n != 2 {
		t.Fatalf("the second fall of the turn must be reported too: got %d in %+v", n, events)
	}
	last := events[len(events)-1]
	if last.Actor != pet.Slot || last.Kind != Poison || !last.Dead || last.HP != 0 || pet.Alive() {
		t.Fatalf("the notice should show the pet down: %+v", last)
	}
	// Still once per fall: syncing again adds nothing.
	n := len(events)
	b.syncSharedMounts(&events)
	if len(events) != n {
		t.Fatalf("no repeat of the same fall: %+v", events[n:])
	}
}

// The dedupe looks at where the action left the pet, not at whether it fell
// at some point: down, revived and down again by the mount's share inside
// one action still ends with a report of the last fall.
func TestSharedMountFallAfterReviveInsideOneActionIsReported(t *testing.T) {
	b, owner, pet, enemy := sharedMount(25)
	var events []Event
	b.syncSharedMounts(&events)
	pet.HP = 0
	events = append(events, Event{Actor: enemy.Slot, Kind: Attack, Target: pet.Slot, Damage: 100, Dead: true, Guardian: -1})
	owner.Ride.Sync()
	pet.HP = 50
	events = append(events, Event{Actor: owner.Slot, Kind: Revive, Target: pet.Slot, Damage: 50, HP: 50, Guardian: -1})
	dmg := 400
	owner.rideSplit(&dmg)
	b.syncSharedMounts(&events)
	if n := downReports(events, pet.Slot); n != 2 || pet.Alive() {
		t.Fatalf("both falls should be shown: got %d in %+v", n, events)
	}
}
