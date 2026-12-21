package world

import (
	"log/slog"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestNPCEnemySpiritMixed(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "NPCEnemy", "spirit30019_42_87.arg")
	c, cl := besideNPC(t, w, db, "spiritmix", n)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.nextTick = w.now().Add(time.Hour)
		lead := w.players[int(c.ID)]
		team := []*entity{lead}
		for i := range 2 {
			m := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles+i], lead.floor, lead.x, lead.y)
			team = append(team, m)
			w.joinPartyMain(m, lead)
		}
		for i, m := range team {
			m.char.Level = 80
			m.setEventDone(177)
			m.inv = &inventory{}
			if i != 2 {
				w.addItem(m.inv, w.newItem(g.Items[19292]))
			}
		}
		if !w.npcEnemyBattleIn(lead, n) || len(lead.fight.room.members) != 3 {
			t.Error("entry")
			return
		}
		cl.take()
		w.endBattle(lead.fight.room, 0)
		packets := cl.take()
		if f, ok := find[*proto.EnterFloor](packets); !ok || f.Floor != 30022 {
			t.Error("missing player exit")
		}
		if _, ok := find[*proto.PartyResult](packets); !ok {
			t.Error("missing party update")
		}
		for i, m := range team {
			if m.party != nil || (m.floor == 30022) != (i != 2) || hasFlag(m.char.NowEvents, 178) != (i != 2) {
				t.Errorf("seat %d floor %d flag %v", i, m.floor, hasFlag(m.char.NowEvents, 178))
			}
		}
		for _, m := range team[1:] {
			w.removeAIActor(m.aiActor)
		}
	})
	if t.Failed() {
		return
	}
	<-w.Leave(int(c.ID), cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		m := w.players[int(c.ID)]
		if m.floor != 30022 || !hasFlag(m.char.NowEvents, 178) {
			t.Error("player rejoin")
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
		if m == nil || (m.floor == 30022) != (i == 0) || hasFlag(m.char.NowEvents, 178) != (i == 0) {
			t.Errorf("resident rejoin %d", i)
		}
	}
}

// Test-only branches make the action count and early return observable.
func TestNPCEnemyNewBranches(t *testing.T) {
	for _, mode := range []string{"individual", "leader escaped", "flown", "team", "solo"} {
		t.Run(mode, func(t *testing.T) {
			w, db, _ := setup(t)
			n := findNPC(t, w, "NPCEnemy", "spirit30019_42_87.arg")
			boss, def := *n, *n.npc
			boss.npc = &def
			def.Arg = strings.Split(def.Arg, "OVER")[0] + "|OVER|NEWEVENT1:|FREE:LV>90|WARP:30022,43,7|AddItem:11826|endmsg:first|"
			if mode == "team" || mode == "solo" {
				def.Arg += "CHECKPARTY:FALSE|"
			}
			def.Arg += "OVER|NEWEVENT2:|FREE:LV>0|WARP:30696,16,14|AddItem:11826|endmsg:second|OVER"
			a, ac := besideNPC(t, w, db, "newlead", n)
			b, bc := besideNPC(t, w, db, "newpeer", n)
			w.Do(func() {
				l, m := w.players[int(a.ID)], w.players[int(b.ID)]
				l.char.Level, m.char.Level = 100, 80
				if mode != "solo" {
					w.joinPartyMain(m, l)
				}
				if !w.npcEnemyBattleIn(l, &boss) || mode != "solo" && m.fight == nil {
					t.Error("entry")
					return
				}
				room := l.fight.room
				if mode == "leader escaped" {
					room.b.F[l.fight.slot].Escaped = true
				}
				if mode == "flown" {
					f := room.b.F[m.fight.slot]
					f.HP = 0
					f.Flown = true
				}
				ac.take()
				bc.take()
				w.endBattle(room, 0)
				check := func(e *entity, cl *fakeClient, floor, items int, msg string) {
					t.Helper()
					var got []string
					for _, p := range cl.take() {
						if talk, ok := p.(*proto.NpcTalk); ok && talk.ID == n.id {
							got = append(got, talk.Text)
						}
					}
					if floor != 0 && e.floor != floor || w.countItem(e, 11826) != items || strings.Join(got, ",") != msg || (e.party != nil) != (mode == "team") {
						t.Errorf("floor=%d items=%d msgs=%v party=%v", e.floor, w.countItem(e, 11826), got, e.party != nil)
					}
				}
				switch mode {
				case "solo":
					check(l, ac, n.floor, 0, "first")
				case "team":
					check(l, ac, 30022, 0, "first")
					check(m, bc, 30022, 0, "")
				case "leader escaped":
					check(l, ac, n.floor, 0, "")
					check(m, bc, 30696, 1, "second")
				case "flown":
					check(l, ac, 30022, 1, "first")
					check(m, bc, 0, 0, "")
				default:
					check(l, ac, 30022, 1, "first")
					check(m, bc, 30696, 1, "second")
				}
			})
			if mode == "team" {
				flushSaves(w)
				saved, err := db.GetCharacter(t.Context(), b.AccountID, b.ID)
				if err != nil || saved.Floor != 30022 {
					t.Error("lost team warp")
				}
			}
		})
	}
}

// Unlike the spirit map, the seal maze allows a resident to answer a help call.
func TestNPCEnemyDarkRescue(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "NPCEnemy", "king/event69_13.arg")
	c, cl := besideNPC(t, w, db, "darkhelp", n)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		lead := w.players[int(c.ID)]
		lead.char.Level = 100
		for _, bit := range []int{4, 69, 70} {
			lead.setEventDone(bit)
		}
		lead.setEventNow(71)
		lead.inv[data.EquipSlot(g.Items[1292].Type)] = w.newItem(g.Items[1292])
		helper := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], lead.floor, lead.x+1, lead.y)
		helper.char.HP = -1
		if !w.npcEnemyBattleIn(lead, n) || !w.setBattleHelp(lead, true) || !w.answerResidentHelpCall(helper) || helper.fight == nil {
			t.Error("rescue")
			return
		}
		room := lead.fight.room
		w.activateBattleRescues(room)
		cl.take()
		w.endBattle(room, 0)
		if lead.floor != 30691 || lead.x != 87 || lead.y != 68 || helper.floor != 117 || helper.x != 180 || helper.y != 99 {
			t.Errorf("exits %d/%d", lead.floor, helper.floor)
		}
	})
}
