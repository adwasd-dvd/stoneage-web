package world

import (
	"strings"
	"testing"
)

func TestResidentMarefiaReturnChecks(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 1400, 72, 107)
		prepareSharedAssistResident(w, e)
		e.char.Level, e.char.Charm = 80, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		w.Rules.ShareExp = true
		w.Rules.EncounterRate = 1
		e.pets = parsePets("")
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.bindMarefiaOwner(e.char.ID)
		m.Level, m.LimitLevel = 17, 20
		m.HP = w.petMaxHP(m)
		m.VariableAI = 10000
		e.pets.Pets[0] = m
		slot := w.addItem(e.inv, w.newItem(g.Items[13061]))
		ticket := e.inv[slot]
		bid := residentBid{Goal: "pet", trainee: m, practiceFeather: ticket}
		reject := func(reason string) {
			t.Helper()
			if w.flyToPractice(e, bid) || e.floor != 1400 || e.inv[slot] != ticket {
				t.Error(reason)
			}
		}
		reject("no quest")
		// Player-facing help follows the native cap, not the autonomous admission policy.
		player := *e
		player.aiActor = nil
		for _, level := range []int{15, 17, 19, 20} {
			m.Level = level
			k := w.sceneryKnowledge(&player, mmKatanFromCamp)
			if k == nil || strings.Contains(k.Next, "愿藏桥") != (level < 20) {
				t.Error("player without necklace", level, k)
			}
		}
		m.Level = 17
		e.setEventDone(70)
		reject("no necklace")
		if strings.Contains(w.residentMarefiaPlan(e), "愿藏桥") {
			t.Error("missing necklace")
		}
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		check := func(want string) {
			t.Helper()
			msg := w.residentMarefiaPlan(e)
			k := w.sceneryKnowledge(e, mmKatanFromCamp)
			if k == nil || k.Phase != "raised" || !strings.Contains(k.Next, msg) {
				t.Error("17/20 script", k, msg)
			}
			if !strings.Contains(msg, want) || !strings.Contains(msg, "365,440") || strings.Contains(msg, "13061") != (want == "13061") {
				t.Error(want, msg)
			}
		}
		check("13061")
		e.party = &party{slots: [partyMax]*entity{e}}
		check("组队时不能")
		e.party = nil
		e.inv[slot] = nil
		check("愿藏桥")
		e.inv[slot] = ticket
		if pet, i := w.katanPracticeReturn(e); pet != m || i != slot {
			t.Error("no valid offer", i)
			return
		}
		for _, id := range []int{2609, 2704, 1528, fishingFreight.cargo, samugirFreight.cargo} {
			i := w.addItem(e.inv, &Item{ID: id})
			check("暂勿使用")
			reject("hazard or freight")
			e.inv[i] = nil
		}
		ticket.QuestReward = true
		reject("reserved")
		check("愿藏桥")
		ticket.QuestReward = false
		owner := m.Owner
		m.Owner++
		reject("wrong owner")
		m.Owner = owner
		m.Level = 20
		reject("at cap")
		m.Level = 17
		w.Rules.ShareExp = false
		reject("no training")
		w.Rules.ShareExp = true
		other := *m
		e.pets.Pets[0] = &other
		reject("pet changed")
		e.pets.Pets[0] = m
		if w.flyToPractice(e, residentBid{Goal: "pet"}) {
			t.Error("generic bid")
		}
		for _, id := range []int{13041, 13061} {
			e.inv[slot] = w.newItem(g.Items[id])
			if w.flyToPractice(e, bid) || e.floor != 1400 || e.inv[slot] == nil {
				t.Error("ticket changed", id)
			}
			if _, i := w.katanPracticeReturn(e); id == 13041 && i >= 0 {
				t.Error("group flight")
			}
		}
	})
}
