package world

import (
	"slices"
	"testing"

	"sa/server/internal/proto"
)

func TestResidentDecisionUsesLedgerAndCurrentBuild(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		p := w.aiActors.profiles[aiCompanionProfiles]
		e := w.placeAIActor(p, fishingVillage, 91, 90)
		e.char.Level, e.char.Points = 35, 16
		hp, _ := w.maxHPMP(e)
		e.char.HP = hp / 2
		p.resident.training.points = 10
		p.resident.helpPoints = 20
		p.resident.tradeMerit.Points = 5
		p.resident.milestones = map[string]int{"quest:4": 25}

		w.chooseResidentIntent(e)
		intent := &p.resident.intent
		if intent.State == nil || intent.State.Total != 60 || intent.State.Level != 35 ||
			intent.State.Unspent != 16 || intent.Goal != "build" {
			t.Errorf("decision ignored recorded points or the current build: %+v", intent)
			return
		}
		idx := slices.IndexFunc(intent.Ranking[:], func(bid residentBid) bool { return bid.Goal == "train" })
		if idx < 0 {
			t.Error("missing training option")
			return
		}
		bid := intent.Ranking[idx]
		if !slices.ContainsFunc(bid.Factors, func(f residentScoreFactor) bool {
			return f.Label == "累计积分进度" && f.Delta > 0
		}) || !slices.ContainsFunc(bid.Factors, func(f residentScoreFactor) bool {
			return f.Label == "人宠续航不足" && f.Delta < 0
		}) {
			t.Errorf("training estimate ignored ledger or combat readiness: %+v", bid)
		}
		if !w.stepResidentSelectedSkill(e) || e.char.Points != 0 {
			t.Error("the selected build action did not spend the resident's saved ability points")
		}
	})
}

func TestResidentNegotiatesTrainingPartyInGame(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "hearsresidents", fishingElderHouse, 21, 17)
	listener := &fakeClient{}
	w.Enter(c, listener)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.RecordAIHistory = true
		p, q := w.aiActors.profiles[aiCompanionProfiles], w.aiActors.profiles[aiCompanionProfiles+1]
		p.char.Level, q.char.Level = 8, 8
		a, b := w.placeAIActor(p, fishingElderHouse, 20, 16), w.placeAIActor(q, fishingElderHouse, 21, 16)
		if a == nil || b == nil {
			t.Error("could not place residents beside the listener")
			return
		}
		if w.setResidentIntent(a, "craft", "没有材料") {
			t.Error("resident should reject an unavailable action")
		}
		if !w.setResidentIntent(a, "team", "附近有人，试试一起练") || !w.residentSocialStep(a) {
			t.Error("resident should announce and negotiate a party")
			return
		}
		if !residentOwnTeam(a) || b.party != a.party || q.owner != a || p.resident.helpPoints != 0 {
			t.Error("expected native party ownership and no score for merely joining")
		}
		for _, actor := range []*aiActorProfile{p, q} {
			if !slices.ContainsFunc(actor.history, func(event aiActorMilestone) bool { return event.Kind == "私信" }) ||
				!slices.ContainsFunc(actor.history, func(event aiActorMilestone) bool { return event.Kind == "组队" }) {
				t.Error("both sides of the conversation and completed party should be recorded")
			}
		}
		human := w.players[int(c.ID)]
		if w.partyCandidate(human, b) != a {
			t.Fatal("a human facing a party member should be able to join its resident leader")
		}
		w.joinPartyCandidate(human, a)
		if human.party != a.party || a.party.leader() != a || !residentOwnTeam(a) {
			t.Error("human join must preserve the resident-led party and its ability to move")
		}
	})
	var heard bool
	for _, msg := range listener.take() {
		if chat, ok := msg.(*proto.ChatMsg); ok && chat.Channel == "near" && chat.Text == "附近有人一起练级吗？" {
			heard = true
		}
	}
	if !heard {
		t.Error("nearby human should receive the ordinary public chat message")
	}
}
