package world

import (
	"testing"
	"time"

	"sa/server/internal/data"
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
		e.aiActor.mmCareOnly = true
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

// A defeated pair can have just enough MP for one field cast. Neither
// actor may pull the other into combat until the injured pet recovers.
func TestResidentMMShinzoRetry(t *testing.T) {
	w, _, g := trainingCampaignTestWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 3); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.EnableAIResidentExpeditions()
		w.EnableFixedResidentLevelingCampaign()
		w.EnableMMTrainingCampaign()
		place := func(i int) *entity {
			e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], 30605, 7, 10)
			e.char.Level = MaxLevel
			e.setEventDone(4)
			for _, id := range transNeedEvents {
				e.setEventDone(id)
			}
			e.inv = &inventory{}
			e.char.HP, e.char.MP = w.maxHPMP(e)
			return e
		}
		e, o := place(0), place(2)
		boss := w.shinzoNPC(30605)
		if boss == nil || w.partyCandidate(o, e) != e || w.guardAttackRisk(e, boss, boss.name) == "" {
			t.Error("expected a same-tile pair facing a risky boss")
			return
		}
		o.char.Gold = 50000
		for i := range 4 {
			o.inv[data.EquipSlots+i] = w.newItem(g.Items[1501])
		}
		if offer := w.shinzoRecoveryStock(o); offer.shop == nil || offer.count != 1 || offer.good.price <= 0 {
			t.Error("missing paid retry rations without a healing spirit")
			return
		}
		for i := data.EquipSlots + 4; i < data.ItemSlots-8; i++ {
			o.inv[i] = w.newItem(g.Items[19622])
		}
		if w.freeBagSlots(o) != 8 || w.shinzoRecoveryStock(o).shop != nil {
			t.Error("used space reserved for two tickets and six empty slots")
			return
		}
		o.inv = &inventory{}
		for _, def := range g.Items {
			m := g.Battle.Magics[def.MagicID]
			if m != nil && m.Func == "MAGIC_OtherRecovery" && m.Target == data.MagicTargetOther && m.Field == 0 && def.MagicMP > 0 &&
				def.MagicMP <= 50 && data.EquipSlot(def.Type) >= 0 && argNum(" "+m.Option, " ", 0) >= 20 {
				o.inv[data.EquipSlot(def.Type)] = w.newItem(def)
				break
			}
		}
		// energyShortfall is signed. With two 60-point bottles, only
		// one more belongs in a two-course stock. A third ends the quote.
		for i := 10; i <= 11; i++ {
			o.inv[i] = w.newItem(g.Items[1512])
		}
		if next := w.shinzoRecoveryStock(o); w.energyShortfall(o, 80) != -40 || next.shop == nil || next.count != 1 || !isEnergyRecovery(next.good.def) {
			t.Error("incorrect second-course quote")
		}
		o.inv[12] = w.newItem(g.Items[1512])
		if next := w.shinzoRecoveryStock(o); w.energyShortfall(o, 80) != -100 || next.shop != nil && isEnergyRecovery(next.good.def) {
			t.Error("purchasing beyond two courses")
		}
		o.inv[10], o.inv[11], o.inv[12] = nil, nil, nil
		for _, m := range []*entity{e, o} {
			m.setEventNow(69)
			w.addItem(m.inv, w.newItem(g.Items[19622]))
		}
		o.char.HP, o.char.MP = w.maxHPMP(o)
		_, cost, _ := w.healingSpirit(o, 100, o.char.MP, false, true, false)
		pet := w.petAt(o, o.pets.Battle)
		if cost <= 0 || pet == nil {
			t.Error("missing native field heal or battle pet")
			return
		}
		pet.HP = w.petMaxHP(pet) * 74 / 100
		o.char.MP = cost - 1
		if w.prepareShinzoParty(o) || !w.assembleShinzo(e, boss) || e.party != nil || o.party != nil ||
			o.char.MP != cost-1 || !w.belowEncounterHP(o, 75) {
			t.Error("joined without recovery or cast without paying")
			return
		}
		o.char.MP = cost
		if !w.prepareShinzoParty(o) || o.char.MP != 0 || w.belowEncounterHP(o, 75) || !w.hasItem(o, 19622) {
			t.Error("did not recover with the last affordable cast")
			return
		}
		if !w.assembleShinzo(e, boss) || e.fight == nil || o.fight == nil || e.fight.room != o.fight.room ||
			e.fight.room.npc != boss || !shinzoPairAvailable(e, o) {
			t.Error("healthy pair did not start the native frog king battle")
			return
		}
		caster, ally := o.fight.b.F[o.fight.slot], e.fight.b.F[e.fight.slot]
		if target := w.shinzoThreat(o, caster, 16); target != 15 {
			t.Error("missed the dangerous front row", target)
		}
		caster.MP = cost
		ally.HP = ally.MaxHP / 2
		cmd := w.shinzoPairAid(o, caster)
		if cmd == nil || cmd.Target != ally.Slot || cmd.MP != cost || cmd.Magic == nil {
			t.Error("missing paired rescue")
		}
		caster.MP = cost - 1
		if w.shinzoPairAid(o, caster) != nil {
			t.Error("unfunded cast")
		}
		caster.MP = cost
		ally.HP = ally.MaxHP
		if w.shinzoPairAid(o, caster) != nil {
			t.Error("healthy partner")
		}
		ally.HP = ally.MaxHP / 2
		o.fight.room.pvp = true
		if w.shinzoPairAid(o, caster) != nil {
			t.Error("duel")
		}
		if w.shinzoThreat(o, caster, 16) != 16 {
			t.Error("changed duel target")
		}
		o.fight.room.pvp = false
	})
	if w.Panics() != 0 {
		t.Fatal("retry panic")
	}
}
