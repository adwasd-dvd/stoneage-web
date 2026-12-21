package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestResidentHeroGuide(t *testing.T) {
	const question = "英雄岛前传怎么走"
	brain := &AIActorBrain{}
	for _, q := range []string{
		question + "？",
		"英雄岛前传做完了，下一步去哪？",
		"英雄岛前传组队做完了下一步去哪？",
		"英雄岛前传下一步不组队的话该去哪？",
		"英雄岛前传组队做完了，下一步去哪？",
		"我刚把寻找失踪的孙女交了。那我接下来该去找谁呢？",
		"四颗圣石委托接到了, 然后怎么走",
		"四圣石委托怎么接？",
		"四颗圣石找谁",
		"寻找失踪的孙女找谁",
		heroCampaignTitle + "下一步",
	} {
		notes := brain.residentGuideFor(actorObservation{Message: q})
		if len(notes) != 1 || notes[0].Title != heroCampaignTitle || notes[0].Text != heroGuideBranches {
			t.Fatal(notes)
		}
	}
	for _, q := range []string{
		"英雄岛前传做完了",
		"英雄岛怎么抓金虎",
		"六转怎么走",
		"六转要做英雄岛前传吗？精灵王怎么走？",
		"英雄岛前传做完了，六转怎么走",
		"英雄岛前传做完了，六转后去哪练级？",
		"英雄岛前传做完了去哪练级",
		"英雄岛前传做完了，下一步去哪练级？",
		"英雄岛前传做完了，下一步怎么组队？",
		"英雄岛前传做完了下一步怎么组队？",
		"英雄岛前传做完了下一步去哪转宠？",
		"英雄岛前传做完了，下一步去哪转宠？",
		"下一步去哪？",
		"英雄岛前传做完了下一步去哪抓金虎？",
		"英雄岛前传做完了去哪抓金虎？",
		"我只想六转练级，不打算把英雄岛前传做完，下一步去哪？",
		"没把四圣石交完，下一步找谁？",
		"英雄岛前传做完了，四洞也过了，下一步去哪？",
	} {
		if heroGuideQuestion(q) {
			t.Fatal(q)
		}
	}
	w, db, g := setup(t)
	c := newChar(t, db, "heroGuide", 500, 30, 30)
	other := newChar(t, db, "observer", 500, 31, 30)
	client, observer := &fakeClient{}, &fakeClient{}
	w.Enter(c, client)
	w.Enter(other, observer)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		player := w.players[int(c.ID)]
		w.placeOnFloor(player, 500, 30, 30, 0)
		w.placeOnFloor(w.players[int(other.ID)], 500, 31, 30, 0)
		resident := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 500, 30, 31)
		if resident == nil || !player.visible[resident.id] {
			t.Error("missing speaker")
			return
		}
		for _, e := range []*entity{player, resident} {
			e.char.Level, e.char.Gold = 100, 25000
			e.inv = &inventory{}
			w.addItem(e.inv, w.newItem(g.Items[2414]))
			e.setEventDone(4)
		}
		for i, want := range []string{"老爷爷", "玛丽娜丝", "四圣石委托已完成"} {
			if i == 1 {
				player.setEventDone(63)
			}
			if i == 2 {
				player.setEventDone(64)
			}
			purpose := w.playerHeroCampaignEntry(player).Purpose
			if i < 2 && !strings.Contains(purpose, want) {
				t.Errorf("directory %q", purpose)
			}
			for _, near := range []bool{false, true} {
				client.take()
				observer.take()
				if near {
					player.nextResidentReply = time.Time{}
					w.chatLocked(player.id, "near", question, colorWhite, 10)
				} else {
					w.aiActorTell(player, resident, question+"？", colorWhite)
				}
				private, public := 0, 0
				for _, ev := range client.take() {
					if msg, ok := ev.(*proto.ChatMsg); ok && strings.Contains(msg.Text, heroCampaignTitle) {
						private++
						if !strings.Contains(msg.Text, want) || !strings.Contains(msg.Text, purpose) {
							t.Errorf("wrong step %s", msg.Text)
						}
					}
				}
				for _, ev := range observer.take() {
					if msg, ok := ev.(*proto.ChatMsg); ok {
						if strings.Contains(msg.Text, heroCampaignTitle) {
							t.Error("private route broadcast")
						}
						if msg.Text == heroGuideBranches {
							public++
						}
					}
				}
				if private != 1 || near && public != 1 || !near && public != 0 {
					t.Errorf("near=%t private=%d public=%d", near, private, public)
				}
				for _, e := range []*entity{player, resident} {
					if e.char.Gold != 25000 || e.assistTask != nil || !w.hasItem(e, 2414) {
						t.Error("side effect")
					}
				}
			}
		}
		for _, q := range []string{"四圣石委托怎么接，涛之圣石怎么拿？", "涛之圣石怎么拿，四圣石委托怎么接？", "四圣石委托怎么接，炎之圣石怎么拿？"} {
			want := "米兰达"
			if strings.Contains(q, "炎之圣石") {
				want = "考古家"
			}
			for _, near := range []bool{false, true} {
				client.take()
				observer.take()
				if near {
					player.nextResidentReply = time.Time{}
					player.chatAt = w.now().Add(-time.Minute) // Separate questions beyond the chat burst window.
					w.chatLocked(player.id, "near", q, colorWhite, 10)
				} else {
					w.aiActorTell(player, resident, q, colorWhite)
				}
				var stage, total int
				for _, ev := range client.take() {
					if msg, ok := ev.(*proto.ChatMsg); ok {
						if strings.Contains(msg.Text, want) {
							stage++
						}
						if strings.Contains(msg.Text, heroCampaignTitle) {
							total++
						}
					}
				}
				if stage != 1 || total != 1 {
					t.Errorf("%s near=%t stage=%d campaign=%d", q, near, stage, total)
				}
				for _, ev := range observer.take() {
					if msg, ok := ev.(*proto.ChatMsg); ok && (strings.Contains(msg.Text, want) || strings.Contains(msg.Text, heroCampaignTitle)) {
						t.Error("private answer broadcast")
					}
				}
			}
		}

	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}
