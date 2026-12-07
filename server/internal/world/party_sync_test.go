package world

import (
	"testing"

	"sa/server/internal/proto"
)

func TestPartyClearsBothClientsWhenOnlyMemberLeaves(t *testing.T) {
	w, db, _ := setup(t)
	leader, leaderClient := petOwner(t, w, db, "sync leader", 10, 60)
	member, memberClient := petOwner(t, w, db, "sync member", 10, 60)
	a, b := int(leader.ID), int(member.ID)
	w.Do(func() { w.joinPartyMain(w.players[b], w.players[a]) })
	leaderClient.take()
	memberClient.take()
	w.PartyRequest(b, 0)
	for i, cl := range []*fakeClient{leaderClient, memberClient} {
		result, ok := find[*proto.PartyResult](cl.take())
		if !ok || result.Request != 0 || !result.OK {
			t.Errorf("client %d did not receive a complete party reset", i)
		}
	}
	w.PartyRequest(a, 0)
	if result, ok := find[*proto.PartyResult](leaderClient.take()); !ok || result.Request != 0 || !result.OK {
		t.Fatal("existing client could not resynchronize an already absent party")
	}
	w.Do(func() {
		lead, join := w.players[a], w.players[b]
		if lead.party != nil || join.party != nil {
			t.Error("a player still belongs to the disbanded party")
		}
		join.x, join.y, join.dir = lead.x-MOVE[0][0], lead.y-MOVE[0][1], 0
	})
	w.PartyRequest(b, 1)
	if result, ok := find[*proto.PartyResult](memberClient.take()); !ok || result.Request != 1 || !result.OK {
		t.Fatal("the former member could not join a fresh party")
	}
}

func TestPartyJoinRequestRepairsRosterAndPreservesRealTeam(t *testing.T) {
	w, db, _ := setup(t)
	leader, leaderClient := petOwner(t, w, db, "sync leader", 10, 60)
	member, _ := petOwner(t, w, db, "sync member", 10, 60)
	a, b := int(leader.ID), int(member.ID)
	w.Do(func() {
		lead, peer := w.players[a], w.players[b]
		lead.party = &party{slots: [partyMax]*entity{lead}}
		peer.x, peer.y = lead.x+MOVE[lead.dir][0], lead.y+MOVE[lead.dir][1]
	})
	leaderClient.take()
	w.PartyRequest(a, 1)
	messages := leaderClient.take()
	if roster, ok := find[*proto.PartyMember](messages); !ok || roster.Slot != 0 || roster.Used {
		t.Fatal("join should clear the stale roster")
	}
	if result, ok := find[*proto.PartyResult](messages); !ok || result.Request != 0 || !result.OK {
		t.Fatal("singleton should disband before processing join")
	}
	w.Do(func() {
		if w.players[a].party == nil || w.players[a].party.leader() != w.players[b] {
			t.Error("formerly stuck leader did not join the new team")
		}
	})
	w.PartyRequest(a, 1)
	messages = leaderClient.take()
	var members []*proto.PartyMember
	for _, msg := range messages {
		if roster, ok := msg.(*proto.PartyMember); ok {
			members = append(members, roster)
		}
	}
	if len(members) != 3 || members[0].Used || !members[1].Used || members[1].ID != b ||
		!members[2].Used || members[2].ID != a {
		t.Fatalf("rejected join did not refresh the existing team: %+v", members)
	}
	if result, ok := find[*proto.PartyResult](messages); !ok || result.Request != 1 || result.OK {
		t.Fatal("existing team should reject joining a different team")
	}
}
