package world

import (
	"testing"
	"time"
)

func kinzoReserveTeam(t *testing.T, w *World, level int) (*entity, *Pet) {
	t.Helper()
	e, m := kaluTestResident(w)
	e.char.Str, e.char.Tgh, e.char.Vital, e.char.Dex = 90, 65, 60, 40
	e.char.Gold, e.char.Charm = 50000, 100
	e.char.HP, e.char.MP = w.maxHPMP(e)
	m.Level, m.LimitLevel = level, level
	m.HP = w.petMaxHP(m)
	weak := w.petFromEnemy(w.game.Battle.Enemies[1])
	weak.Owner, weak.Level, weak.VariableAI = e.char.ID, 1, 10000
	weak.HP = w.petMaxHP(weak)
	e.pets.Pets[1], e.pets.Battle = weak, 1
	if !w.residentReadyForDangerRetry(e) || kinzoBattle.ready(w, e) || !kinzoBattle.ready(w, residentWithBattlePet(e, 2)) {
		t.Error("expected healthy fragile active pet and safe reserve")
	}
	return e, m
}

func TestKinzoReserveDeparture(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kinzoReserveTeam(t, w, 35)
		w.placeOnFloor(e, 10103, 43, 43, 0)
		i := w.addItem(e.inv, w.newItem(g.Items[13063]))
		b := residentBid{trainee: m, marefiaLeg: mmKinzoFeather, practiceFeather: e.inv[i]}
		for range 2 {
			p, leg := w.residentMarefiaLeg(e)
			if p != m || leg != mmKinzoFeather || e.pets.Battle != 1 || e.floor != 10103 || e.inv[i] != b.practiceFeather || e.char.Gold != 50000 {
				t.Errorf("preflight leg=%q battle=%d slot=%d protected=%t", leg, e.pets.Battle, w.kinzoReserve(e), w.kinzoPetReserved(e, 2))
				return
			}
		}
		e.pets.Pets[2].Away = true
		if w.takeResidentMarefiaLeg(e, b) || e.pets.Battle != 1 || e.inv[i] != b.practiceFeather {
			t.Error("accepted stale team")
		}
		e.pets.Pets[2].Away = false
		e.inv[i] = w.newItem(g.Items[13063])
		if w.takeResidentMarefiaLeg(e, b) || e.pets.Battle != 1 || e.inv[i] == nil {
			t.Error("accepted stale ticket")
		}
		b.practiceFeather = e.inv[i]
		if !w.takeResidentMarefiaLeg(e, b) || e.pets.Battle != 2 || e.floor != 10103 || e.inv[i] != b.practiceFeather || e.char.Gold != 50000 || m.LimitLevel != 35 {
			t.Error("switch must be its own action")
			return
		}
		if !w.takeResidentMarefiaLeg(e, b) || e.floor != 3000 || e.pets.Battle != 2 || w.countItem(e, 13063) != 0 || e.char.Gold != 50000 || w.takeResidentMarefiaLeg(e, b) {
			t.Error("expected only one use of the held ticket after recheck")
		}
	})
}

func TestKinzoReserveGuards(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kinzoReserveTeam(t, w, 40)
		w.placeOnFloor(e, 200, 479, 506, 0)
		r := e.aiActor.resident
		p := e.pets.Pets[2]
		if w.kinzoReserve(e) != 2 {
			t.Error("safe reserve missing")
			return
		}
		block := func(why string) {
			t.Helper()
			if w.kinzoReserve(e) != -1 || e.pets.Battle != 1 {
				t.Errorf("ignored %s", why)
			}
		}
		e.pets.Ride = 2
		block("mount")
		e.pets.Ride = -1
		e.assist.lockedRide = p
		block("locked mount")
		e.assist.lockedRide = nil
		p.Trans = 2
		block("elder hand-in")
		p.Trans = 0
		p.KatanCatch = true
		block("quest catch")
		p.KatanCatch = false
		e.pets.Standby = 4
		block("standby")
		e.pets.Standby = 0
		p.EventPet = true
		block("event pet")
		p.EventPet = false
		p.CommissionID = 1
		block("commission")
		p.CommissionID = 0
		oldHP := p.HP
		p.HP = oldHP * 4 / 5
		block("wounded reserve")
		p.HP = oldHP
		r.petSwap = &residentPetSwapHold{pet: e.pets.Pets[1], until: w.now().Add(time.Hour)}
		block("resident hold")
		r.petSwap = nil
		e.assist.petSwap.last = w.now()
		block("assist hold")
		e.assist.petSwap.last = time.Time{}
		r.script = &residentScriptRun{battleChosen: true}
		block("script choice")
		r.script = nil
		actor := e.aiActor
		e.aiActor = nil
		block("human")
		e.aiActor = actor
		r.downGuard.noteFloorDown(200, w.now())
		block("recent defeat")
		delete(r.downGuard.floorDowns, 200)
		if trainee, leg := w.residentMarefiaLeg(e); trainee != m || leg != kinzoTrips[1].fullID() || e.pets.Battle != 1 {
			t.Error("north bank", leg)
		}
		w.placeOnFloor(e, 200, 479, 508, 0)
		if trainee, leg := w.residentMarefiaLeg(e); trainee != m || leg != kinzoTrips[1].id || e.pets.Battle != 1 {
			t.Error("south bank", leg)
		}
	})
}

func TestKinzoReserveNativeChallenge(t *testing.T) {
	w, _, _ := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kinzoReserveTeam(t, w, 35)
		w.placeOnFloor(e, 200, 479, 506, 0)
		guard := kinzoBattle.guard(w, e, kinzoBattle.point)
		d := w.importedAssistRoutes[kinzoTrips[0].fullID()]
		if guard == nil || d.program == nil {
			t.Error("missing guard or route")
			return
		}
		if !w.recoverAtSceneryGuard(e, guard, d.program, kinzoBattle) || e.pets.Battle != 2 || e.fight != nil || guard.hidden() || e.y != 506 || m.LimitLevel != 35 || e.char.Gold != 50000 {
			t.Error("expected one switch, no movement or fight")
			return
		}
		attempted := false
		if w.recoverAtSceneryGuard(e, guard, d.program, kinzoBattle) || !kinzoBattle.challenge(w, e, guard, &attempted) || !attempted || e.fight == nil || e.fight.pet != 2 || e.fight.b.F[5] == nil {
			t.Error("reserve not used in native fight")
			return
		}
		e.fight.b.F[0].HP, e.fight.b.F[5].HP = 0, 0
		w.tryResolve(e.fight.room)
		if e.fight != nil || guard.hidden() || e.floor == 200 && e.y > 507 || m.LimitLevel != 35 || kinzoBattle.challenge(w, e, guard, &attempted) {
			t.Error("loss crossed bridge, advanced MM or retried")
		}
	})
}
