package world

import (
	"log/slog"
	"math/rand/v2"
	"os"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestShinzoPartyVictory(t *testing.T) {
	path := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if path == "" {
		t.Skip("requires script library")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "shinzoparty", 30605, 7, 10)
	id, cl := int(c.ID), &fakeClient{}
	w.Enter(c, cl)
	var lead, peer, helper, boss *entity
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		if _, err := w.LoadAIResidentScripts(path); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		w.Rules.EncounterRate = 0
		w.rnd = rand.New(rand.NewPCG(2329, 1))
		boss = w.shinzoNPC(30605)
		lead = w.players[id]
		peer = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 30605, 8, 10)
		helper = w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+1], 30605, 6, 10)
		for _, m := range []*entity{lead, peer, helper} {
			m.char.Level = 100
			m.char.Str, m.char.Tgh, m.char.Vital, m.char.Dex = 3500, 3500, 600, 1400
			m.char.HP, m.char.MP = w.maxHPMP(m)
			m.inv = &inventory{}
			m.setEventDone(4)
			if m != helper {
				m.setEventNow(69)
				w.addItem(m.inv, w.newItem(g.Items[19622]))
			}
			if m != lead {
				w.joinPartyMain(m, lead)
			}
		}
		if boss == nil || w.npcEnemyCheck(helper, boss.npc.Arg) {
			t.Error("bead check")
		}
	})
	if t.Failed() {
		return
	}
	cl.take()
	talkYes(t, w, id, cl, boss)
	w.Do(func() {
		if lead.fight == nil || len(lead.fight.room.members) != 3 || peer.fight == nil || helper.fight == nil {
			t.Error("missing participants")
		}
	})
	for range 100 {
		target := -1
		w.Do(func() {
			if lead.fight != nil {
				for _, m := range []*entity{peer, helper} {
					if m.fight != nil {
						w.aiBattleCommands(m)
					}
				}
				for _, f := range lead.fight.b.F {
					if f != nil && f.Enemy() && f.Alive() {
						target = f.Slot
						break
					}
				}
			}
		})
		if target < 0 {
			break
		}
		w.BattleCommand(id, "attack", target, -1)
	}
	if end, ok := find[*proto.BattleEnd](cl.take()); !ok || end.Result != "win" {
		t.Fatal("boss not defeated")
	}
	var king *entity
	w.Do(func() {
		for _, m := range []*entity{lead, peer, helper} {
			if m.floor != 30607 || m.x != 7 || m.y != 11 || m.party != nil || m.fight != nil {
				t.Errorf("landing floor=%d x=%d y=%d grouped=%v", m.floor, m.x, m.y, m.party != nil)
			}
		}
		king = w.shinzoNPC(30607)
		if king == nil || w.shinzoLeg(peer) != shinzoJade || w.shinzoLeg(helper) != "" {
			t.Error("party eligibility")
		}
	})
	if t.Failed() {
		return
	}
	win, _ := exTalk(w, cl, id, king)
	if win == nil {
		t.Fatal("missing native exchange")
	}
	exFinish(w, cl, id, king, win)
	w.Do(func() {
		for range 8 {
			peer.stepTokens = StepBurst
			w.chooseResidentIntent(peer)
			if !w.stepResidentSelectedSkill(peer) || w.hasItem(peer, 19623) {
				break
			}
		}
		for _, m := range []*entity{lead, peer} {
			if w.countItem(m, 19623) != 1 || w.hasItem(m, 19622) {
				t.Error("individual exchange", m == peer, m.aiActor != nil)
			}
		}
		if w.hasItem(helper, 19623) || w.hasItem(helper, 19622) || helper.eventNow(69) {
			t.Error("unearned reward")
		}
	})
	<-w.Leave(id, cl)
	w.Do(func() { w.removeAIActor(peer.aiActor); w.removeAIActor(helper.aiActor) })
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		if m := w.players[id]; m.floor != 30607 || m.party != nil || w.countItem(m, 19623) != 1 || w.hasItem(m, 19622) {
			t.Error("human rejoin")
		}
	})
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 2); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		p := next.aiActors.profiles[aiCompanionProfiles+i]
		m := next.placeAIActor(p, p.char.Floor, p.char.X, p.char.Y)
		if m == nil || m.floor != 30607 || m.party != nil || next.countItem(m, 19623) != 1-i || next.hasItem(m, 19622) {
			t.Fatal("resident rejoin", i)
		}
	}
}

// The party at settlement can include a nonparticipant. A participant
// who has already flown home must not get moved back into the cave.
func TestShinzoPartyTravelers(t *testing.T) {
	w, db, _ := setup(t)
	var group []*entity
	for _, name := range []string{"lead", "peer", "helper", "absent", "flown"} {
		c := newChar(t, db, name, 30605, 7, 10)
		w.Enter(c, &fakeClient{})
		w.Do(func() { group = append(group, w.players[int(c.ID)]) })
	}
	w.Do(func() {
		lead, peer, helper, absent, flown := group[0], group[1], group[2], group[3], group[4]
		w.joinPartyMain(peer, lead)
		w.joinPartyMain(absent, lead)
		w.placeOnFloor(flown, 2000, 64, 58, 0)
		boss := w.shinzoNPC(30605)
		if boss == nil {
			t.Error("boss")
			return
		}
		w.npcEnemyDying(lead, boss, []*entity{lead, peer, helper, flown})
		if absent.floor != 30605 || flown.floor != 2000 || absent.party != nil {
			t.Error("nonparticipant or flown moved", absent.floor, flown.floor)
		}
		for _, e := range []*entity{lead, peer, helper} {
			if e.floor != 30607 || e.party != nil {
				t.Error("missed participant", e.floor, e.party != nil)
			}
		}
	})
}
