package world

import (
	"testing"
	"time"
)

// A victory can leave both residents with a jade and no active walk. Each
// must turn in its own jade and finish both conversations, even if the
// rejected walk cannot be started again until its ordinary cooldown expires.
func TestResidentMMShinzoJadeRetry(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.EnableFixedResidentLevelingCampaign()
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 30607, 7, 10)
		e.char.Level = MaxLevel
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.setEventDone(4)
		for _, id := range transNeedEvents {
			e.setEventDone(id)
		}
		e.setEventNow(69)
		e.inv = &inventory{}
		w.addItem(e.inv, w.newItem(g.Items[19623]))
		if w.prepareShinzoParty(e) {
			t.Error("ordinary actor took the MM trial")
			return
		}
		w.EnableMMTrainingCampaign()
		r := e.aiActor.resident
		r.lastScript, r.lastScriptUntil = shinzoJade, now.Add(residentSharedAssistCooldown)
		if !w.prepareShinzoParty(e) || !w.hasItem(e, 19623) || e.floor != 30607 || e.assistTask != nil {
			t.Error("did not hold the unresolved jade during cooldown")
			return
		}
		now = r.lastScriptUntil
		if !w.prepareShinzoParty(e) || r.sharedAssist == nil || r.sharedAssist.id != shinzoJade {
			t.Error("missed retry after cooldown", w.shinzoLeg(e))
			return
		}
		handed := false
		for i := 0; i < 1000 && !e.eventDone(69); i++ {
			now = now.Add(time.Second)
			e.stepTokens = StepBurst
			w.tickPlayerAssistTasks()
			w.stepAIResident(e)
			if e.eventNow(70) && !e.eventDone(69) && !w.hasItem(e, 19623) && e.floor == 30602 {
				handed = true
			}
		}
		if !handed || !e.eventDone(69) || !e.eventNow(70) || e.eventDone(70) || w.hasItem(e, 19623) || hasShinzoMarefia(e) {
			t.Error("incomplete or premature handoff", handed, e.floor, e.aiActor.goal)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("jade retry panic")
	}
}

func TestResidentMMShinzoPair(t *testing.T) {
	e, o, other := &entity{}, &entity{}, &entity{}
	if !shinzoPairAvailable(e, o) {
		t.Fatal("two independent participants")
	}
	p := &party{}
	p.slots[0], p.slots[1] = e, o
	o.party = p
	if shinzoPairAvailable(e, o) {
		t.Fatal("partner already in another party")
	}
	e.party = p
	if !shinzoPairAvailable(e, o) {
		t.Fatal("missing two-member formation")
	}
	p.slots[partyMax-1] = other
	if shinzoPairAvailable(e, o) {
		t.Fatal("ignored non-contiguous party member")
	}
	p.slots[partyMax-1], p.delegator = nil, other
	if shinzoPairAvailable(e, o) {
		t.Fatal("accepted delegated party")
	}
}

// Exercise the actual scheduler. A party member with no owner normally
// receives no solo ticks, even after both battle handles have been cleared.
func TestResidentMMShinzoDefeat(t *testing.T) {
	w, _, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		for _, p := range w.aiActors.profiles {
			p.suspended = true
		}
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableMMTrainingCampaign()
		now := w.now()
		place := func(i int) *entity {
			p := w.aiActors.profiles[aiCompanionProfiles+i]
			p.suspended, p.nextStep = false, now
			e := w.placeAIActor(p, 30605, 7, 10)
			e.char.Level, e.char.HP = MaxLevel, 1
			e.setEventDone(4)
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.setEventNow(69)
			e.inv = &inventory{}
			w.addItem(e.inv, w.newItem(g.Items[19622]))
			return e
		}
		e, o := place(0), place(2)
		o.aiActor.nextStep = now.Add(time.Minute)
		w.joinPartyMain(o, e)
		o.aiActor.commission.State = "accepted"
		w.stepAIActors(now, false, false, false)
		if e.party == nil || o.party != e.party {
			t.Error("commandeered a commissioned partner")
			return
		}
		o.aiActor.commission.State = ""
		w.stepAIActors(now, false, false, false)
		for _, m := range []*entity{e, o} {
			if m.party != nil || m.floor != 30605 || !w.hasItem(m, 19622) || w.hasItem(m, 19623) || m.char.HP != 1 {
				t.Error("failed release or granted recovery after defeat")
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("defeat release panic")
	}
}
