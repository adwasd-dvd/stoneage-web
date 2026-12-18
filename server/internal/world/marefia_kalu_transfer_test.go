package world

import (
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestMarefiaKaluTransfer(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		w.placeOnFloor(e, 5540, 226, 430, 0)
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 30, 30
		w.healPets(e)
		w.publishPets(e)
		e.char.Gold = 7500
		e.char.Elder = -1
		e.char.Hometown = 0
		reject := func(why string) {
			if a, _ := w.kaluEntry(e); a.ID != "" {
				t.Error("unsafe offer", why)
			}
		}
		reject("another village")
		e.char.Pool = poolString([]*Item{w.newItem(g.Items[13064])})
		e.char.Hometown = 1
		reject("already stored")
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "寄放店") {
			t.Error("stored ticket", step, hint)
		}
		e.char.Pool = ""
		hp := e.char.HP
		e.char.HP = 1
		reject("low health")
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "体力") {
			t.Error("low health hint", step, hint)
		}
		e.char.HP = hp
		e.char.Gold--
		reject("poor")
		e.char.Gold++
		m.TempNo = transPetRebl2
		reject("second generation")
		m.TempNo = transPetRebel
		e.party = &party{}
		reject("group")
		e.party = nil
		other := *m
		other.TempNo = transPetRebl2
		o := w.putGround(e.floor, e.x+1, e.y, "pet", "", 0, &ground{pet: &other, owner: e.char.ID})
		reject("second MM on ground")
		if step, hint := w.marefiaJourney(e); step != "" || !strings.Contains(hint, "收回") {
			t.Error("ground MM hint", step, hint)
		}
		w.removeGround(o)
		for _, item := range []int{13063, 13064, 2609, 2704} {
			i := w.addItem(e.inv, w.newItem(g.Items[item]))
			reject("alternate or protected")
			e.inv[i] = nil
		}
		if step, hint := w.marefiaJourney(e); step != mmKaluTransfer || !strings.Contains(hint, "回渔村") {
			t.Error("transfer", step, hint)
		}
		if k := w.sceneryKnowledge(e, mmKaluWalk); k == nil || !strings.Contains(k.Next, "13044") {
			t.Error("knowledge", k)
		}
		if a, ok := marefiaFieldGuide(marefiaQuestion("一代MM30级"), MarefiaReferences(g.PetTalk)); !ok || !strings.Contains(a.Text, "7500") {
			t.Error("guide", a)
		}
	})
	if t.Failed() {
		return
	}
	start := func(consent bool, limit int) {
		w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKaluTransfer, Action: "start", ConfirmGold: limit > 0, GoldLimit: limit, ConfirmTicket: consent})
	}
	for _, n := range []int{0, 7499, 7500, 7501} {
		start(n != 7500, n)
		w.Do(func() {
			if e := w.players[id]; e.assistTask != nil || e.floor != 5540 || e.char.Gold != 7500 {
				t.Error("no consent", n)
			}
		})
	}
	start(true, 7500)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("start")
			return
		}
		runHuntTest(t, w, e, 0, 13044, 1)
		if e.floor != fishingVillage || e.char.Gold != 0 || w.countItem(e, 13044) != 1 {
			t.Error("receipt", e.floor, e.char.Gold)
		}
	})
	if t.Failed() {
		return
	}
	reload := func() {
		<-w.Leave(id, cl)
		flushSaves(w)
		saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
	}
	reload()
	w.Do(func() {
		e := w.players[id]
		if a, q := w.kaluEntry(e); a.ID != mmKaluTransfer || a.GoldBudget != 0 || q.ticket == nil || e.char.Gold != 0 || e.assistTask != nil {
			t.Error("resume", a, e.floor)
		}
	})
	start(true, 0)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("resume start")
			return
		}
		e.party = &party{}
		e.party.slots[0] = e
		w.tickPlayerAssistTasks()
		e.party = nil
		if e.floor != fishingVillage || !w.hasItem(e, 13044) || e.assistTask != nil {
			t.Error("party should stop flight")
		}
	})
	start(true, 0)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("low health start")
			return
		}
		hp := e.char.HP
		e.char.HP = 1
		w.tickPlayerAssistTasks()
		e.char.HP = hp
		if e.floor != fishingVillage || !w.hasItem(e, 13044) || e.assistTask != nil {
			t.Error("injury should stop flight")
		}
	})
	start(true, 0)
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("retry")
			return
		}
		runGemTest(t, w, e, 0)
	})
	if t.Failed() {
		return
	}
	reload()
	w.Do(func() {
		e := w.players[id]
		if e.floor != 4000 || e.char.Gold != 0 || w.hasItem(e, 13044) || e.pets.Pets[0].LimitLevel != 30 || !w.hasItem(e, 19624) {
			t.Error("landing", e.floor, e.char.Gold)
		}
	})
}

func TestResidentMarefiaKaluBudget(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		e, m := kaluTestResident(w)
		e.char.Hometown, e.char.Elder = 1, -1
		e.char.Gold = w.residentProtectedGold(e) + 7500
		if _, leg := w.residentMarefiaLeg(e); leg != mmKaluTransfer {
			t.Error("missing return", leg)
			return
		}
		b := residentBid{Goal: "pet", trainee: m, marefiaLeg: mmKaluTransfer, marefiaCost: 7500}
		e.aiActor.resident.credit.Principal = 1
		if w.takeResidentMarefiaLeg(e, b) {
			t.Error("spent debt reserve")
		}
		e.aiActor.resident.credit.Principal = 0
		i := w.addItem(e.inv, w.newItem(g.Items[13044]))
		if w.takeResidentMarefiaLeg(e, b) {
			t.Error("changed order")
		}
		b.marefiaCost, b.practiceFeather = 0, e.inv[i]
		e.inv[i] = w.newItem(g.Items[13044])
		if w.takeResidentMarefiaLeg(e, b) || e.floor != 5540 || e.inv[i] == nil {
			t.Error("changed ticket")
		}
	})
}
