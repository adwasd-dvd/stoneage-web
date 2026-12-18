package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMarefiaKatanApproach(t *testing.T) {
	w, db, g := setup(t)
	c, cl := claimGrowthSpirit(t, w, db, g, findNPC(t, w, "ExChangeMan", "king/event69_7"), transPetRebel)
	loadSealLibrary(t, w, false)
	if guide, ok := marefiaFieldGuide(marefiaQuestion("一代MM15级"), MarefiaReferences(g.PetTalk)); !ok || !strings.Contains(guide.Text, mmKatanApproachHint) {
		t.Error("missing route", guide)
	}
	id := int(c.ID)
	w.Do(func() {
		e := w.players[id]
		m := e.pets.Pets[0]
		m.Level, m.LimitLevel = 15, 15
		w.publishPets(e)
		w.placeOnFloor(e, fishingOutskirts, 386, 470, 0)
		if step, hint := w.marefiaJourney(e); step != mmKatanApproach {
			t.Error("last trail waypoint", step, hint)
		}
		w.placeOnFloor(e, fishingVillage, 64, 58, 0)
		if step, hint := w.marefiaJourney(e); step != mmKatanApproach || !strings.Contains(hint, "365,440") {
			t.Error(step, hint)
		}
	})
	w.AssistCatalog(id)
	cat, ok := findLast[*proto.AssistCatalog](cl.take())
	if !ok {
		t.Fatal("catalog")
	}
	found := false
	for _, h := range cat.Handoffs {
		if h.Group == "marefia" && h.Script == mmKatanApproach {
			found = true
		}
	}
	if !found {
		t.Fatal("missing camp handoff")
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKatanApproach, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("no approach")
			return
		}
		runGemTest(t, w, e, 100)
	})
	if t.Failed() {
		return
	}
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		e := w.players[id]
		if step, hint := w.marefiaJourney(e); e.floor != 100 || step != mmKatanApproach {
			t.Error("resume", e.floor, e.x, e.y, step, hint)
		}
	})
	if t.Failed() {
		return
	}
	w.AssistTaskControl(id, proto.AssistTaskControl{ID: mmKatanApproach, Action: "start"})
	w.Do(func() {
		e := w.players[id]
		if e.assistTask == nil {
			t.Error("failed to resume")
			return
		}
		gold := e.char.Gold
		runGemTest(t, w, e, 0)
		if e.floor != 100 || e.x != 365 || e.y != 440 || e.char.Gold != gold || e.pets.Pets[0].LimitLevel != 15 {
			t.Error("camp arrival", e.floor, e.x, e.y)
		}
		if step, hint := w.marefiaJourney(e); step != mmKatanFromCamp {
			t.Error(step, hint)
		}
	})
}

func TestResidentMarefiaKatanApproach(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 64, 58)
		prepareSharedAssistResident(w, e)
		e.char.Level, e.char.Charm = 80, 100
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.pets = parsePets("")
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel = e.char.ID, 15, 15
		m.HP = w.petMaxHP(m)
		veteran := petFromFighter(enemyFighter(w, g.Battle.Enemies[1], 80, 10), e.char.ID)
		veteran.HP, veteran.VariableAI = w.petMaxHP(veteran), 10000
		e.pets.Pets[0], e.pets.Pets[2], e.pets.Battle = m, veteran, 2
		e.setEventDone(70)
		w.addItem(e.inv, w.newItem(g.Items[19624]))
		check := func(want bool) {
			t.Helper()
			pet, leg := w.residentMarefiaLeg(e)
			if (leg == mmKatanApproach && pet == m) != want {
				t.Errorf("camp offer %t, got %q", want, leg)
			}
		}
		check(true)
		r := p.resident
		b0 := residentBid{Goal: "pet", marefiaLeg: mmKatanApproach, trainee: m}
		r.intent = residentIntent{Goal: "pet", Until: w.now().Add(time.Minute), Ranking: &[13]residentBid{b0}}
		if k := w.actorObservation(e).QuestKnowledge; k == nil || !strings.Contains(k.Next, "365,440") {
			t.Error("missing offer guide", k)
		}
		r.intent = residentIntent{}
		r.nativeRouteFees = map[string]time.Time{bridgeLossKey: w.now().Add(time.Minute)}
		check(false)
		delete(r.nativeRouteFees, bridgeLossKey)
		veteran.HP = 1
		check(false)
		veteran.HP = w.petMaxHP(veteran)
		e.pets.Pets[1] = m
		check(false)
		e.pets.Pets[1] = nil
		b := residentBid{Goal: "pet", marefiaLeg: mmKatanApproach, trainee: m}
		m.Guard = true
		if w.takeResidentMarefiaLeg(e, b) {
			t.Error("stale guarded pet")
		}
		m.Guard = false
		if !w.takeResidentMarefiaLeg(e, b) {
			t.Error("missing walk")
			return
		}
		if k := w.actorObservation(e).QuestKnowledge; k == nil || !strings.Contains(k.Next, "365,440") {
			t.Error("missing guide", k)
		}
		runGemTest(t, w, e, 0)
		if e.floor != 100 || e.x != 365 || e.y != 440 || m.LimitLevel != 15 || r.lastScript != mmKatanApproach {
			t.Error("camp arrival", e.floor, e.x, e.y, r.lastScript)
		}
		camp := w.importedAssistRoutes[mmKatanFromCamp].program
		if !w.residentScriptReady(e, camp) {
			t.Error("missing camp connection")
		}
		r.followUpUntil = time.Time{}
		if w.residentScriptReady(e, camp) {
			t.Error("expired connection")
		}
	})
}
