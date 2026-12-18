package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

// newSummonFixture places a human in the fishing village with residents
// nearby at the given levels. Tests freeze the clock and advance it by hand.
func newSummonFixture(t *testing.T, leaderLevel int, levels ...int) (*World, int, *fakeClient) {
	t.Helper()
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, "召集分级", fishingVillage, x, y)
	char.Level = leaderLevel
	client := &fakeClient{}
	w.Enter(char, client)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, max(1, len(levels))); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = w.now().Add(24 * time.Hour)
		leader := w.players[int(char.ID)]
		leader.fs |= fsParty | fsTell
		for i, level := range levels {
			peer := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles+i], leader, 5)
			if peer == nil {
				t.Error("fixture needs nearby residents")
				return
			}
			peer.char.Level, peer.char.HP = level, -1
			_, peer.char.MP = w.maxHPMP(peer)
			peer.aiActor.medic = false
			peer.fs |= fsTell | fsParty
		}
	})
	return w, int(char.ID), client
}

func freezeClock(w *World) (*time.Time, func()) {
	clock := w.now
	now := clock()
	w.now = func() time.Time { return now }
	return &now, func() { w.now = clock }
}

func lastSummonStatus(client *fakeClient) *proto.AssistPartyRecruitStatus {
	var last *proto.AssistPartyRecruitStatus
	for _, msg := range client.take() {
		if status, ok := msg.(*proto.AssistPartyRecruitStatus); ok {
			last = status
		}
	}
	return last
}

// respondWithoutMoving binds a responder the way stepResidentRecruitment does,
// without walking it, so slot and deadline accounting can be inspected.
func respondWithoutMoving(w *World, leader *entity, req *residentRecruitment, peer *entity) {
	peer.aiActor.resident.recruitmentLeader = leader
	w.bindSummonResponder(leader, req, peer)
}

func residentAt(w *World, i int) *entity {
	return w.aiActors.profiles[aiCompanionProfiles+i].entity
}

func TestPartySummonTiersWidenOnlyWhileSlotsAreOpen(t *testing.T) {
	// Leader Lv.30: tier 1 is ±5, tier 2 ±20, tier 3 ±40.
	w, id, client := newSummonFixture(t, 30, 33, 47, 66, 12)
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 4, Purpose: "train"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		if req == nil {
			t.Fatal("assist panel summon did not start")
		}
		status := lastSummonStatus(client)
		if status == nil || status.Tier != 1 || status.LevelMin != 25 || status.LevelMax != 35 {
			t.Fatalf("tier 1 must report the same-level range 25–35, got %+v", status)
		}
		same, mid, far, weak := residentAt(w, 0), residentAt(w, 1), residentAt(w, 2), residentAt(w, 3)
		if w.chooseResidentRecruitment(same) != leader {
			t.Error("tier 1: a same-level resident must answer")
		}
		for _, peer := range []*entity{mid, far, weak} {
			if w.chooseResidentRecruitment(peer) != nil {
				t.Errorf("tier 1: Lv.%d must not answer a Lv.30 summon", peer.char.Level)
			}
		}

		req.started = now.Add(-summonTierStep)
		w.tickResidentRecruitments(*now)
		if status := lastSummonStatus(client); req.tier != 2 || status == nil || status.LevelMin != 10 || status.LevelMax != 50 {
			t.Fatalf("tier 2 must widen to Lv.10–50, tier=%d status=%+v", req.tier, status)
		}
		if w.chooseResidentRecruitment(mid) != leader || w.chooseResidentRecruitment(far) != nil {
			t.Error("tier 2 must accept Lv.47 and still refuse Lv.66")
		}

		req.started = now.Add(-2 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if req.tier != 3 || w.chooseResidentRecruitment(far) != leader {
			t.Errorf("tier 3 must accept Lv.66, tier=%d", req.tier)
		}
		// Lv.12 is inside ±40 but under half the requester's level: it declines
		// a training summon it could not survive.
		if w.chooseResidentRecruitment(weak) != nil {
			t.Error("a resident far below the requester must decline a widened training summon")
		}
		if !summonLevelFits(30, 12, summonTierWidest, false) {
			t.Error("the same resident may accept a quest summon in range")
		}
	})
}

func TestPartySummonSlotAccountingStopsWideningWhenFull(t *testing.T) {
	w, id, _ := newSummonFixture(t, 30, 31, 32, 29)
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 2, Purpose: "quest"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		a, b, c := residentAt(w, 0), residentAt(w, 1), residentAt(w, 2)
		if w.chooseResidentRecruitment(a) != leader {
			t.Fatal("same-level resident must answer")
		}
		respondWithoutMoving(w, leader, req, a)
		if _, ok := req.coming[a]; !ok || req.openFor(nil) != 1 {
			t.Fatalf("first responder must hold one of two slots, open=%d", req.openFor(nil))
		}
		// A paused-roster reservation also holds a slot, but not against itself.
		req.waking[b.aiActor] = now.Add(time.Minute)
		if req.openFor(nil) != 0 || req.openFor(b.aiActor) != 1 {
			t.Errorf("reservation accounting wrong: open=%d self=%d", req.openFor(nil), req.openFor(b.aiActor))
		}
		if w.chooseResidentRecruitment(c) != nil {
			t.Error("a third resident must not answer when both slots are taken")
		}
		if w.chooseResidentRecruitment(b) != leader {
			t.Error("the reserved resident must still answer its own reservation")
		}
		req.started = now.Add(-3 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if req.tier != 1 {
			t.Errorf("a summon with no open slots must not widen, tier=%d", req.tier)
		}
		w.stepResidentRecruitment(b)
		if _, ok := req.waking[b.aiActor]; ok || len(req.coming)+req.joined != 2 {
			t.Error("a responding reserved resident must move from waking to coming")
		}
	})
}

func TestPartySummonWakesPausedResidentClosestInLevel(t *testing.T) {
	w, id, client := newSummonFixture(t, 30, 70, 44, 41)
	w.Do(func() {
		w.EnableResidentPacing()
		for _, i := range []int{1, 2} {
			p := w.aiActors.profiles[aiCompanionProfiles+i]
			w.removeAIActor(p)
			p.suspended = true
		}
	})
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 2, Purpose: "train"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		close, closer := w.aiActors.profiles[aiCompanionProfiles+1], w.aiActors.profiles[aiCompanionProfiles+2]
		w.tickResidentRecruitments(*now)
		if !close.suspended || !closer.suspended {
			t.Fatal("tier 1 must not wake paused residents")
		}
		req.started = now.Add(-summonTierStep)
		w.tickResidentRecruitments(*now)
		// Tier 2 (±20) admits both Lv.44 and Lv.41; only open slots are woken.
		if closer.suspended || close.suspended || req.woken != 2 || len(req.waking) != 2 {
			t.Errorf("tier 2 must wake both in-range paused residents, woken=%d", req.woken)
		}
		if w.residentCanPause(closer) {
			t.Error("the admission pass must not pause a resident woken for a summon")
		}
		if status := lastSummonStatus(client); status == nil || status.Woken != 2 || status.Coming != 2 {
			t.Errorf("panel must show the woken residents, got %+v", status)
		}
		// A woken resident that never answers releases its slot after the wait.
		*now = now.Add(summonArrivalWait)
		w.tickResidentRecruitments(*now)
		if len(req.waking) != 0 || !req.refused[closer] {
			t.Error("an unanswered wake reservation must expire and not be retried")
		}
	})
}

func TestPartySummonArrivalTimeoutAndDecline(t *testing.T) {
	w, id, client := newSummonFixture(t, 30, 31, 30)
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 2, Purpose: "quest"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		slow, declining := residentAt(w, 0), residentAt(w, 1)
		declining.aiActor.resident.intent.Goal = "market"
		if w.chooseResidentRecruitment(declining) != nil {
			t.Error("a resident with a market commitment must decline")
		}
		// The responder gets stuck (never reaches the leader) past its deadline.
		if w.chooseResidentRecruitment(slow) != leader {
			t.Fatal("same-level resident did not respond")
		}
		respondWithoutMoving(w, leader, req, slow)
		*now = now.Add(summonArrivalWait)
		req.started = *now // keep tier 1 so only the timeout is under test
		w.tickResidentRecruitments(*now)
		if _, ok := req.coming[slow]; ok || slow.aiActor.resident.recruitmentLeader != nil || !req.refused[slow.aiActor] {
			t.Error("a responder past its arrival wait must be released and not asked again")
		}
		if w.chooseResidentRecruitment(slow) != nil {
			t.Error("a released responder must not answer the same summon again")
		}
		if status := lastSummonStatus(client); status == nil || !strings.Contains(status.Detail, "未能按时会合") {
			t.Errorf("panel must explain the timeout, got %+v", status)
		}
		*now = req.until
		w.tickResidentRecruitments(*now)
		if w.residentRecruitments[leader] != nil {
			t.Fatal("the summon must end at its window")
		}
		final := req.status
		if final.State != "expired" || !strings.Contains(final.Detail, "在线居民") {
			t.Errorf("expired summon must keep a readable status with reasons, got %+v", final)
		}
	})
}

func TestPartySummonSparringFlagOff(t *testing.T) {
	w, id, _ := newSummonFixture(t, 30, 80)
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 2, Purpose: "train"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		req.started = now.Add(-3 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if req.tier != summonTierExtreme || req.sparring != 0 || len(w.aiActors.sparring) != 0 {
			t.Errorf("with the flag off no sparring resident may be created, tier=%d", req.tier)
		}
		if !strings.Contains(req.status.Detail, "未开启陪练补员") {
			t.Errorf("panel must say sparring is off, got %q", req.status.Detail)
		}
	})
}

func TestPartySummonSparringFlagOnCreatesJoinsAndRecalls(t *testing.T) {
	w, id, client := newSummonFixture(t, 42)
	w.Do(func() { w.EnableSummonSparring() })
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 3, Purpose: "train"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		w.Rules.EncounterRate = 0
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		profiles := len(w.aiActors.profiles)
		req.started = now.Add(-3 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if req.sparring != summonSparringMax || len(w.aiActors.sparring) != summonSparringMax ||
			len(w.aiActors.profiles) != profiles {
			t.Fatalf("expected two sparring residents outside the roster, req=%d live=%d", req.sparring, len(w.aiActors.sparring))
		}
		if status := lastSummonStatus(client); status == nil || status.Sparring != 2 || status.Tier != summonTierExtreme {
			t.Errorf("panel must show sparring residents, got %+v", status)
		}
		for _, p := range w.aiActors.sparring {
			e := p.entity
			if e == nil || !p.sparring || e.char.Level != 42 || e.pets.Battle < 0 || e.pets.Pets[e.pets.Battle].Level != 42 {
				t.Fatal("sparring resident must be level-matched with a level-matched battle pet")
			}
			if raw, _ := w.db.GetKV(t.Context(), p.key); raw != "" {
				t.Error("sparring residents must never be saved")
			}
		}
		// A second human cannot exceed the global cap of two.
		w.createSummonSparring(leader, req, *now)
		if len(w.aiActors.sparring) != summonSparringMax {
			t.Error("sparring cap exceeded")
		}
		for _, p := range w.aiActors.sparring {
			e := p.entity
			for j := 0; j < 120 && e.party == nil; j++ {
				*now = now.Add(time.Second)
				e.stepTokens = StepBurst
				w.stepResidentRecruitment(e)
			}
			if e.party == nil || e.party != leader.party || p.owner != leader {
				t.Fatalf("sparring resident did not travel to and join the requester (floor %d)", e.floor)
			}
		}
		if req.joined != 2 || req.joinedBy[summonTierExtreme] != 2 {
			t.Errorf("joins must be accounted to tier 4, joined=%d", req.joined)
		}
		w.noteSparringPractice(w.aiActors.sparring[0].entity, 7)
		if w.aiActors.summons.SparringBattles != 1 || w.aiActors.summons.SparringXP != 7 {
			t.Error("human-led sparring battles must be counted for research")
		}
		// Dismissing the party starts the linger period; recall follows it.
		for _, p := range append([]*aiActorProfile(nil), w.aiActors.sparring...) {
			w.releaseCompanion(p)
		}
		w.tickSummonSparring(*now)
		if len(w.aiActors.sparring) != summonSparringMax {
			t.Fatal("released sparring residents must linger for their human first")
		}
		w.aiActors.sparring[0].resident.decision.pending = &residentDecisionPending{asked: true, replied: true, metered: true}
		w.residentDecisionStats().ModelMetered++
		*now = now.Add(summonSparringLinger)
		w.tickSummonSparring(*now)
		if w.residentDecisionStats().MeteredReplies != (residentMeteredReplies{DroppedAfterDelivery: 1}) {
			t.Error("recall must retire a delivered decision reply once")
		}
		if len(w.aiActors.sparring) != 0 || w.aiActors.summons.SparringRecalled != 2 {
			t.Fatal("sparring residents must be recalled once the linger period ends")
		}
		for i := range summonSparringMax {
			if w.players[summonSparringBase+i] != nil {
				t.Error("recalled sparring resident still online")
			}
		}
	})
}

func TestPartySummonSparringNotForResidentRequesters(t *testing.T) {
	w, _, _ := newSummonFixture(t, 30, 30)
	w.Do(func() {
		w.EnableSummonSparring()
		now, restore := freezeClock(w)
		defer restore()
		residentLeader := residentAt(w, 0)
		req, reason := w.startPartySummon(residentLeader, 2, "train")
		if reason != "" {
			t.Fatal(reason)
		}
		req.started = now.Add(-3 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if req.tier != summonTierExtreme || len(w.aiActors.sparring) != 0 {
			t.Error("sparring residents are created only for human requesters")
		}
	})
}

// lingeringSparring creates one sparring resident for the human, lets it
// join, then releases it so it lingers.
func lingeringSparring(t *testing.T, w *World, leader *entity, now *time.Time) *aiActorProfile {
	t.Helper()
	req, reason := w.startPartySummon(leader, 2, "train")
	if reason != "" {
		t.Fatal(reason)
	}
	req.count = 2
	req.started = now.Add(-3 * summonTierStep)
	w.tickResidentRecruitments(*now)
	if len(req.coming) == 0 {
		t.Fatal("no sparring resident was created")
	}
	var p *aiActorProfile
	for e := range req.coming {
		p = e.aiActor
	}
	// Keep just one so the cap can be tested with a second human.
	for e := range req.coming {
		if e.aiActor != p {
			w.dropSummonResponder(leader, req, e, "")
		}
	}
	w.tickSummonSparring(*now)
	*now = now.Add(summonSparringLinger)
	w.tickSummonSparring(*now)
	e := p.entity
	for j := 0; j < 120 && e.party == nil; j++ {
		*now = now.Add(time.Second)
		e.stepTokens = StepBurst
		w.stepResidentRecruitment(e)
	}
	if e.party == nil || p.owner != leader {
		t.Fatal("sparring resident did not join")
	}
	w.finishResidentRecruitment(leader, "cancelled", "")
	w.releaseCompanion(p)
	w.tickSummonSparring(*now)
	if p.entity == nil || p.lingerUntil.IsZero() || len(w.aiActors.sparring) != 1 {
		t.Fatal("released sparring resident must linger")
	}
	return p
}

func TestPartySummonSparringLingerReuseRecallAndCap(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	first := newChar(t, db, "陪练甲方", fishingVillage, x, y)
	first.Level = 36
	second := newChar(t, db, "陪练乙方", fishingVillage, x, y)
	second.Level = 36
	w.Enter(first, &fakeClient{})
	w.Enter(second, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Fatal(err)
		}
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = w.now().Add(24 * time.Hour)
		w.EnableSummonSparring()
		w.Rules.EncounterRate = 0
		now, restore := freezeClock(w)
		defer restore()
		a, b := w.players[int(first.ID)], w.players[int(second.ID)]
		a.fs |= fsParty | fsTell
		b.fs |= fsParty | fsTell
		w.aiActors.profiles[aiCompanionProfiles].suspended = true // no ordinary residents

		p := lingeringSparring(t, w, a, now)
		e := p.entity

		// Another human cannot take a lingering sparring resident.
		if w.canRecruitResident(b, e) || w.partyCandidate(b, e) != nil {
			t.Error("a lingering sparring resident must wait only for its own human")
		}
		// The cap holds while one lingers: the second human gets one, not two.
		reqB, _ := w.startPartySummon(b, 2, "train")
		reqB.started = now.Add(-3 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if reqB.sparring != 1 || len(w.aiActors.sparring) != summonSparringMax {
			t.Fatalf("lingering resident must count against the cap: new=%d live=%d", reqB.sparring, len(w.aiActors.sparring))
		}
		w.finishResidentRecruitment(b, "cancelled", "")
		w.tickSummonSparring(*now)

		// Re-summon within the linger period reuses the same resident at once.
		created := w.aiActors.summons.SparringCreated
		*now = now.Add(summonSparringLinger / 2)
		reqA, reason := w.startPartySummon(a, 2, "train")
		if reason != "" {
			t.Fatal(reason)
		}
		if _, ok := reqA.coming[e]; !ok || p.entity != e || !p.lingerUntil.IsZero() ||
			w.aiActors.summons.SparringCreated != created {
			t.Fatal("a re-summon within 90 s must reuse the lingering resident, not create one")
		}
		for j := 0; j < 30 && e.party == nil; j++ {
			*now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.stepResidentRecruitment(e)
		}
		if e.party == nil || p.owner != a {
			t.Fatal("the reused sparring resident must rejoin its human")
		}
		w.finishResidentRecruitment(a, "cancelled", "")

		// A direct re-invite within the period also reuses it.
		w.releaseCompanion(p)
		w.tickSummonSparring(*now)
		*now = now.Add(summonSparringLinger - time.Second)
		w.tickSummonSparring(*now)
		if p.entity != e || !w.canRecruitResident(a, e) {
			t.Fatal("the human must be able to re-invite within 90 s")
		}
		w.recruitResident(a, e)
		w.tickSummonSparring(*now)
		if p.owner != a || !p.lingerUntil.IsZero() {
			t.Fatal("re-invite must cancel the linger period")
		}

		// After 90 s without a re-invite the resident is recalled.
		w.releaseCompanion(p)
		w.tickSummonSparring(*now)
		*now = now.Add(summonSparringLinger)
		w.tickSummonSparring(*now)
		if p.entity != nil || w.players[e.id] != nil {
			t.Fatal("a sparring resident must be recalled 90 s after leaving the party")
		}
	})
}

// activeResidents counts roster residents that are not paused, the quantity
// the admission limit caps.
func activeResidents(w *World) int {
	active := 0
	for _, p := range w.aiActors.profiles {
		if p.resident != nil && !p.suspended {
			active++
		}
	}
	return active
}

func TestPartySummonWakeRespectsAdmissionLimit(t *testing.T) {
	// Resident 0 (Lv.80) is online but cannot be paused; resident 1 (Lv.44)
	// is paused and in the tier-2 range of a Lv.30 summon.
	w, id, client := newSummonFixture(t, 30, 80, 44)
	w.Do(func() {
		w.EnableResidentPacing()
		sleeper := w.aiActors.profiles[aiCompanionProfiles+1]
		w.removeAIActor(sleeper)
		sleeper.suspended = true
		w.residentPace.admissionLimit = activeResidents(w)
	})
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 2, Purpose: "quest"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		busy, sleeper := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		busy.planning = true // working on a decision, like a battle, party or task
		limit := w.residentPace.admissionLimit
		if w.residentCanPause(busy) {
			t.Fatal("fixture: the online resident must be unpausable")
		}

		req.started = now.Add(-summonTierStep)
		w.tickResidentRecruitments(*now)
		if !sleeper.suspended || len(req.waking) != 0 || req.woken != 0 {
			t.Error("a full roster with nobody to yield must not wake a paused resident")
		}
		if active := activeResidents(w); active > limit {
			t.Errorf("active roster %d exceeds admission limit %d", active, limit)
		}
		if w.residentRecruitments[leader] != req {
			t.Fatal("the summon must keep waiting")
		}
		if status := lastSummonStatus(client); status == nil || !strings.Contains(status.Detail, "暂无可让位") {
			t.Errorf("panel must explain the wait, got %+v", status)
		}
		// The admission pass cannot fix an overshoot either: it still finds
		// nobody to pause, so the roster must not have been overfilled.
		w.residentPace.hostLimit = 1
		w.adjustResidentAdmission()
		if active := activeResidents(w); active > w.residentPace.admissionLimit {
			t.Errorf("active roster %d exceeds admission limit %d after admission", active, w.residentPace.admissionLimit)
		}
		w.residentPace.admissionLimit = limit

		// Once a resident can yield, it is paused and the summon fills the slot.
		busy.planning = false
		w.removeAIActor(busy) // offline between steps: the admission pass may pause it
		if !w.residentCanPause(busy) {
			t.Fatal("fixture: the resident must now be pausable")
		}
		*now = now.Add(time.Second)
		w.tickResidentRecruitments(*now)
		if sleeper.suspended || len(req.waking) != 1 || req.woken != 1 {
			t.Fatalf("a yieldable resident must make room for the summon, woken=%d", req.woken)
		}
		if !busy.suspended {
			t.Error("the yielding resident must be paused")
		}
		if active := activeResidents(w); active > limit {
			t.Errorf("active roster %d exceeds admission limit %d after yielding", active, limit)
		}
	})
}

func TestPartySummonExpiryReleasesBusyResponder(t *testing.T) {
	w, id, _ := newSummonFixture(t, 30, 31, 30)
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 2, Purpose: "quest"})
	w.Do(func() {
		now, restore := freezeClock(w)
		defer restore()
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		if req == nil {
			t.Fatal("summon did not start")
		}
		req.count = 1 // one open slot makes the hand-over visible
		stuck, other := residentAt(w, 0), residentAt(w, 1)
		if w.chooseResidentRecruitment(stuck) != leader {
			t.Fatal("same-level resident did not respond")
		}
		respondWithoutMoving(w, leader, req, stuck)
		if w.chooseResidentRecruitment(other) != nil {
			t.Fatal("the only slot must be held by the first responder")
		}
		interaction := &trade{}
		stuck.trade = interaction // still in an interaction at the deadline

		*now = now.Add(summonArrivalWait)
		req.started = *now // keep tier 1 so only the timeout is under test
		w.tickResidentRecruitments(*now)
		if _, ok := req.coming[stuck]; ok || stuck.aiActor.resident.recruitmentLeader != nil || !req.refused[stuck.aiActor] {
			t.Fatal("a responder still busy at its deadline must release the slot")
		}
		if stuck.trade != interaction || w.players[stuck.id] != stuck {
			t.Error("releasing the slot must not end the responder's interaction")
		}
		if w.chooseResidentRecruitment(other) != leader {
			t.Error("another resident must be able to take the released slot")
		}
		stuck.trade = nil
		if w.chooseResidentRecruitment(stuck) != nil {
			t.Error("the released responder must not answer the same summon again")
		}
		w.stepResidentRecruitment(stuck)
		if _, ok := req.coming[stuck]; ok {
			t.Error("the released responder must not rebind after its interaction ends")
		}
	})
}

func TestPartySummonExpiredSparringIsNotRebound(t *testing.T) {
	for _, tc := range []struct {
		name   string
		offset time.Duration // relative to lingerUntil
		reuse  bool
	}{
		{"inside window", -time.Second, true},
		{"exactly 90 s", 0, false},
		{"past 90 s", time.Second, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, game := setup(t)
			x, y := walkableAt(t, game, fishingVillage)
			char := newChar(t, db, "陪练过期", fishingVillage, x, y)
			char.Level = 36
			w.Enter(char, &fakeClient{})
			w.Do(func() {
				if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
					t.Fatal(err)
				}
				w.aiActors.adaptiveTraining = true
				w.aiActors.nextTick = w.now().Add(24 * time.Hour)
				w.EnableSummonSparring()
				w.Rules.EncounterRate = 0
				now, restore := freezeClock(w)
				defer restore()
				leader := w.players[int(char.ID)]
				leader.fs |= fsParty | fsTell
				w.aiActors.profiles[aiCompanionProfiles].suspended = true

				p := lingeringSparring(t, w, leader, now)
				e := p.entity
				lingerUntil := p.lingerUntil
				*now = lingerUntil.Add(tc.offset)
				// The summon arrives before the reclaim tick runs.
				req, reason := w.startPartySummon(leader, 2, "train")
				if reason != "" {
					t.Fatal(reason)
				}
				_, bound := req.coming[e]
				if bound != tc.reuse {
					t.Fatalf("rebound=%v, want %v", bound, tc.reuse)
				}
				if !tc.reuse {
					// A same-tick summon advance at tier 4 also runs before the reclaim.
					req.started = now.Add(-3 * summonTierStep)
					w.tickResidentRecruitments(*now)
					if _, ok := req.coming[e]; ok || p.resident.recruitmentLeader != nil || !p.lingerUntil.Equal(lingerUntil) {
						t.Fatal("an expired sparring resident must not be rebound before its recall")
					}
					w.tickSummonSparring(*now)
					if p.entity != nil || w.players[e.id] != nil {
						t.Error("the expired sparring resident must be recalled")
					}
					return
				}
				if p.resident.recruitmentLeader != leader || !p.lingerUntil.IsZero() {
					t.Error("a re-summon inside the window must reuse the original sparring resident")
				}
				w.tickSummonSparring(*now)
				if p.entity != e {
					t.Error("the reused sparring resident must stay online")
				}
			})
		})
	}
}

func TestPartySummonExpiredSparringRefusesInviteAndPartyJoin(t *testing.T) {
	for _, path := range []string{"direct invite", "party join"} {
		for _, tc := range []struct {
			name   string
			offset time.Duration // relative to lingerUntil
			bind   bool
		}{
			{"inside window", -time.Second, true},
			{"exactly 90 s", 0, false},
			{"past 90 s", time.Second, false},
		} {
			t.Run(path+"/"+tc.name, func(t *testing.T) {
				w, db, game := setup(t)
				x, y := walkableAt(t, game, fishingVillage)
				char := newChar(t, db, "陪练邀请", fishingVillage, x, y)
				char.Level = 36
				w.Enter(char, &fakeClient{})
				w.Do(func() {
					if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
						t.Fatal(err)
					}
					w.aiActors.adaptiveTraining = true
					w.aiActors.nextTick = w.now().Add(24 * time.Hour)
					w.EnableSummonSparring()
					w.Rules.EncounterRate = 0
					now, restore := freezeClock(w)
					defer restore()
					leader := w.players[int(char.ID)]
					leader.fs |= fsParty | fsTell
					w.aiActors.profiles[aiCompanionProfiles].suspended = true

					p := lingeringSparring(t, w, leader, now)
					e := p.entity
					if e.floor != leader.floor {
						t.Fatal("fixture: the sparring resident must stay on the human's floor")
					}
					e.x, e.y = leader.x, leader.y // adjacent for the party entry
					*now = p.lingerUntil.Add(tc.offset)

					// The human acts before the reclaim tick runs.
					var allowed bool
					if path == "direct invite" {
						allowed = w.canRecruitResident(leader, e)
						if allowed {
							w.recruitResident(leader, e)
						}
					} else {
						allowed = w.partyCandidate(leader, e) == e
						if allowed {
							w.joinPartyCandidate(leader, e)
						}
					}
					if allowed != tc.bind {
						t.Fatalf("bind allowed=%v, want %v", allowed, tc.bind)
					}
					w.tickSummonSparring(*now)
					if tc.bind {
						if p.owner != leader || p.entity != e || !p.lingerUntil.IsZero() {
							t.Error("inside the window the human must get the original sparring resident back")
						}
						return
					}
					if p.owner != nil || p.entity != nil || w.players[e.id] != nil {
						t.Error("an expired sparring resident must not be bound and must be recalled")
					}
				})
			})
		}
	}
}

func TestPartySummonSparringIsNotAResidentSupportPeer(t *testing.T) {
	w, id, _ := newSummonFixture(t, 36, 36)
	w.Do(func() {
		w.EnableSummonSparring()
		now, restore := freezeClock(w)
		defer restore()
		w.Rules.EncounterRate = 0
		leader := w.players[id]
		resident := residentAt(w, 0)
		req, reason := w.startPartySummon(leader, 2, "train")
		if reason != "" {
			t.Fatal(reason)
		}
		req.started = now.Add(-3 * summonTierStep)
		w.tickResidentRecruitments(*now)
		if len(w.aiActors.sparring) == 0 {
			t.Fatal("no sparring resident was created")
		}
		e := w.aiActors.sparring[0].entity
		w.finishResidentRecruitment(leader, "cancelled", "")
		w.tickSummonSparring(*now) // released: now lingering for its human
		if residentSupportPeerAvailable(resident, e) || w.canRecruitResident(resident, e) || w.partyCandidate(resident, e) != nil {
			t.Error("another resident must not recruit a sparring resident")
		}
	})
}
