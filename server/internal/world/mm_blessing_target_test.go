package world

import (
	"testing"
	"time"
)

func TestMMCampaignBlessingTarget(t *testing.T) {
	w, _, g := setup(t)
	loadSealLibrary(t, w, true)
	king := transNPC(t, w)
	en := petEnemy(t, g, 2)
	w.Do(func() {
		p := w.aiActors.profiles[aiCompanionProfiles]
		p.suspended = false
		p.key = "ai-player:v1:1:reef"
		w.EnableFixedResidentLevelingCampaign()
		w.aiActors.petFirstCampaign = true
		e := w.placeAIActor(p, spiritKingFloor, king.x+1, king.y)
		e.char.Level, e.char.Points = MaxLevel, 0
		e.char.HP, e.char.MP = w.maxHPMP(e)
		e.inv, e.pets = &inventory{}, parsePets("")
		target := w.petFromEnemy(en)
		target.Owner, target.Level, target.VariableAI = e.char.ID, MaxLevel, 10000
		other := *target
		m := w.petFromEnemy(g.Battle.Enemies[1479])
		m.Owner, m.Level, m.LimitLevel, m.Alloc = e.char.ID, 79, 79, [4]int{50, 50, 50, 50}
		e.pets.Pets[1], e.pets.Pets[2], e.pets.Pets[3], e.pets.Battle = m, target, &other, 3
		for _, flag := range []int{4, 69, 70, 39, 40, 42, 46} {
			e.setEventDone(flag)
		}
		if w.residentPetBlessing(e) != nil {
			t.Error("allowed an unbound target")
		}
		p.mmTarget = target
		if w.residentPetBlessing(e) != nil {
			t.Error("accepted other battle pet")
		}
		e.pets.Battle = 1
		if !w.resumeMMBlessing(e) || e.pets.Battle != 2 {
			t.Error("did not restore original veteran")
			return
		}
		m.Alloc[3]--
		if w.residentPetBlessing(e) != nil {
			t.Error("premature blessing without full stones")
		}
		m.Alloc[3]++
		w.chooseResidentIntent(e)
		bid := residentSelectedBid(p.resident.intent)
		if bid.blessing == nil || bid.blessing.target != target || bid.blessing.mm != m {
			t.Error("missing selected pair")
			return
		}
		p.mmTarget = &other
		if w.stepPetBlessing(e, bid) || target.Trans != 0 || other.Trans != 0 || w.marefia(e, 0) != m || e.char.Trans != 0 {
			t.Error("confirmed a revoked target")
			return
		}
		p.mmTarget = target
		if !w.stepPetBlessing(e, bid) || target.Trans != 1 || target.Level != 1 || other.Trans != 0 ||
			e.pets.Pets[1] != nil || e.pets.Pets[2] != target || !e.eventNow(71) || e.char.Level != MaxLevel || e.char.Trans != 0 {
			t.Error("unexpected exchange")
		}
	})
	if w.Panics() != 0 || !w.Flush(5*time.Second) {
		t.Fatal("incomplete blessing")
	}
}
