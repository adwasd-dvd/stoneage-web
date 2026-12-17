package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

const combinedPetQuestion = "我的二代MM已经79级了，准备给另一只宠物二转，去哪找谁、双方几级、什么会被消耗、转完能再领二代吗？"

func TestResidentGuidePetCombined(t *testing.T) {
	b := &AIActorBrain{}
	for _, q := range []string{combinedPetQuestion, "宠物二转需要人物达到几级，能再领MM吗", "宠物二转去哪，去哪再领MM", "宠物二转需要人物几级，转完能再领MM吗", "宠物二转去哪，能再领MM吗", "宠物二转消耗什么，怎么再领玛蕾菲雅？"} {
		notes := b.residentGuideFor(actorObservation{Message: q})
		want := petRebirthGuide + marefiaBox + marefiaAfterPet
		if q == combinedPetQuestion {
			want = petRebirthNext + petRebirthCost + marefiaBox + marefiaAfterPet
		}
		if len(notes) != 1 || notes[0].Text != want || petRebirthAnswer(q) != want {
			t.Fatal(q, notes)
		}
		for _, term := range []string{"人物至少80级，须已完成成人礼", "目标宠至少80级", "材料宠", "同一轮不能重复领", "须等人物转生", "到水晶柱", "开宠物包也不算任务领宠"} {
			if !strings.Contains(want, term) {
				t.Fatal(term)
			}
		}
	}
}

func TestResidentPetGuide(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "petGuide", 500, 30, 30)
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

		w.aiActorTell(player, resident, "二代玛蕾菲雅能再领吗？", colorWhite)
		var reply string
		for _, ev := range client.take() {
			if m, ok := ev.(*proto.ChatMsg); ok {
				reply += m.Text
			}
		}
		if !strings.Contains(reply, marefiaRepeat) || !strings.Contains(reply, marefiaBox) || strings.Contains(reply, petRebirthNext) {
			t.Error(reply)
		}
		for _, near := range []bool{false, true} {
			const q = "人物二转需要再领玛蕾菲雅吗"
			if near {
				w.chatLocked(player.id, "near", q, colorWhite, 10)
			} else {
				w.aiActorTell(player, resident, q, colorWhite)
			}
			var messages string
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok {
					messages += m.Text
				}
			}
			if !strings.Contains(messages, marefiaCharacter) {
				t.Error(messages)
			}
			player.nextResidentReply = time.Time{}
		}
		for _, near := range []bool{false, true} {
			client.take()
			observer.take()
			if near {
				w.chatLocked(player.id, "near", "有了79级玛蕾菲雅之后呢？", colorWhite, 10)
			} else {
				w.aiActorTell(player, resident, "想给宠物转生怎么办", colorWhite)
			}
			var got string
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok {
					got += m.Text
				}
			}
			if !strings.Contains(got, petRebirthNext) || !strings.Contains(got, petRebirthCost) || strings.Contains(got, petRebirthStart) == near {
				t.Error(got)
			}
			for _, ev := range observer.take() {
				if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "精灵王") {
					t.Error("broadcast")
				}
			}
			const follow = "那作为材料的这只用掉以后，还能不做任务再拿一只吗？"
			if near {
				player.nextResidentReply = time.Time{}
				w.chatLocked(player.id, "near", follow, colorWhite, 10)
			} else {
				w.aiActorTell(player, resident, follow, colorWhite)
			}
			var followReply string
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok {
					followReply += m.Text
				}
			}
			if !strings.Contains(followReply, marefiaBox) || !strings.Contains(followReply, marefiaRepeat) {
				t.Errorf("near=%v: %s", near, followReply)
			}
			for _, ev := range observer.take() {
				if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "24818") {
					t.Error("follow-up broadcast")
				}
			}
			player.nextResidentReply = time.Time{}
		}
		for _, near := range []bool{false, true} {
			player.nextResidentReply = time.Time{}
			client.take()
			observer.take()
			if near {
				w.chatLocked(player.id, "near", combinedPetQuestion, colorWhite, 10)
			} else {
				w.aiActorTell(player, resident, combinedPetQuestion, colorWhite)
			}
			var reply string
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok {
					reply += m.Text
				}
			}
			for _, part := range []string{petRebirthNext, petRebirthCost, marefiaBox, marefiaAfterPet} {
				if strings.Count(reply, part) != 1 {
					t.Fatalf("near=%v missing or repeated %s: %s", near, part, reply)
				}
			}
			for _, ev := range observer.take() {
				if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "同一轮不能重复领") {
					t.Error("broadcast")
				}
			}
		}
		// A nearby conversation remains active while these private tells
		// change speaker, expire or switch topics. It must never supply context.
		for _, prior := range []petGuideThread{
			{actor: resident, until: w.now()},
			{actor: player, until: w.now().Add(time.Minute)},
			{},
		} {
			player.petGuideTell = prior
			client.take()
			w.aiActorTell(player, resident, "还能再领吗？", colorWhite)
			for _, ev := range client.take() {
				if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "24818") {
					t.Error("reused unrelated context")
				}
			}
		}
		w.aiActorTell(player, resident, "宠物转生怎么做？", colorWhite)
		if player.petGuideTell.actor != resident {
			t.Error("missing tell context")
		}
		w.aiActorTell(player, resident, "人物二转需要再领玛蕾菲雅吗", colorWhite)
		if player.petGuideTell.actor != nil {
			t.Error("character question retained pet topic")
		}

		w.aiActorTell(player, resident, "宠物转生怎么做？", colorWhite)
		w.tell(player, w.players[int(other.ID)].name+" 你好", colorWhite)
		if player.petGuideTell.actor != nil {
			t.Error("private conversation changed recipient")
		}
		conv := &player.residentConversation
		if !marefiaTopic(conv.reply) {
			t.Error("missing nearby context")
		}
		player.chatTokens = chatBurst // Exercise reply cooldown independently of the chat rate limiter.
		player.nextResidentReply = w.now().Add(time.Second)
		w.chatLocked(player.id, "near", "能再领羽毛吗？", colorWhite, 10)
		if conv.reply != "" || conv.question != "" || conv.actor != resident {
			t.Error("topic changed during cooldown")
		}
		player.nextResidentReply = time.Time{}
		client.take()
		w.chatLocked(player.id, "near", "还能再领吗？", colorWhite, 10)
		for _, ev := range client.take() {
			if m, ok := ev.(*proto.ChatMsg); ok && strings.Contains(m.Text, "24818") {
				t.Error("stale guide after cooldown")
			}
		}

	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentGuideMarefia(t *testing.T) {
	b := &AIActorBrain{}
	for _, q := range []string{"人物转生后怎么再拿二代玛蕾菲雅", "宠物二转怎么再拿二代玛蕾菲雅", "宠物二转去哪再领MM", "人物转生后怎么再领二代玛蕾菲雅", "宠物二转怎么再领二代玛蕾菲雅", "二代玛蕾菲雅怎么重复获取？", "MM宠物包", "能不做任务再拿玛雷菲雅吗"} {
		notes := b.residentGuideFor(actorObservation{Message: q})
		if len(notes) != 1 || notes[0].Text != marefiaBox+marefiaRepeat || petRebirthAnswer(q) != notes[0].Text {
			t.Error(q, notes)
		}
	}
	for _, q := range []string{"人物二转需要再领玛蕾菲雅吗", "角色五转需要再领玛蕾菲雅吗", "六转需要再领玛蕾菲雅吗"} {
		if notes := rebirthTopic(q); len(notes) == 0 || petRebirthAnswer(q) != marefiaCharacter {
			t.Error(q, notes)
		}
	}
	if petRebirthAnswer("四洞要再领玛蕾菲雅吗") != "" {
		t.Error("four caves")
	}
	for _, text := range []string{marefiaBox, marefiaRepeat, marefiaAfterPet, marefiaCharacter, petRebirthStart, petRebirthNext, petRebirthCost} {
		if len([]rune(text))+19 > MaxChatRunes {
			t.Error("too long")
		}
	}
}

func TestMarefiaBoxWithoutQuest(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "box", 500, 30, 30)
	w.Enter(c, &fakeClient{})
	exChar(w, int(c.ID), func(e *entity) {
		e.char.Level = 80
		e.inv = &inventory{}
		for i, tc := range []struct{ box, temp int }{{24800, 718}, {24818, 401}, {24818, 401}} {
			e.inv[data.EquipSlots] = w.newItem(w.game.Items[tc.box])
			w.itemUse(e, data.EquipSlots, 0)
			m := e.pets.Pets[i]
			if m == nil || m.Level != 1 || m.TempNo != tc.temp || m.Owner != c.ID || e.inv[data.EquipSlots] != nil || e.eventDone(69) || e.eventDone(70) || e.eventDone(180) || w.petTransCheck(e) {
				t.Errorf("box %d failed at %d", tc.box, i)
			}
		}
	})
	if w.Panics() != 0 {
		t.Fatal("world panic")
	}
}

func TestResidentGuideMarefiaNameLookup(t *testing.T) {
	b := &AIActorBrain{guide: []residentGuideExcerpt{{Title: "玛蕾菲雅任务", Text: "旧攻略", legacy: true}}}
	for _, q := range []string{"祖母领玛蕾菲雅", "祖母 领取 玛蕾菲雅", "祖母领玛蕾菲雅？", "祖母领宠?", " 玛蕾菲雅 ", "玛雷菲雅", "马雷菲亚", "二代玛蕾菲雅", "一代MM", "mm"} {
		h := b.QueryGuide(q)
		if len(h) != 2 || h[0].Source != "本版内置攻略" || h[0].Excerpt != marefiaBox+marefiaRepeat || h[1].Excerpt != petRebirthGuide {
			t.Fatalf("%q: %+v", q, h)
		}
	}
	if petRebirthAnswer("玛蕾菲雅") != "" || len((&AIActorBrain{}).QueryGuide("今天带着玛蕾菲雅散步")) != 0 {
		t.Fatal("unrelated chat should not trigger a pet guide")
	}
}

func TestMarefiaFollowupSubject(t *testing.T) {
	for _, q := range []string{"那我记得某种情况下，还可以在不完成任务的情况下重复获取？", "还能再领吗？", "再拿一只呢", "还能再领吗？！", "还能再领吗?!", "再拿一只！"} {
		if !implicitMarefiaQuestion(q) {
			t.Error(q)
		}
	}
	for _, q := range []string{"再拿一只乌力", "可以再领羽毛吗", "那守护兽还能再领吗", "不做任务", "取消委托"} {
		if implicitMarefiaQuestion(q) {
			t.Error(q)
		}
	}
	if marefiaTopic(marefiaCharacter) || marefiaTopic("") {
		t.Fatal("unrelated reply")
	}
}

func TestMarefiaAcquisitionAndQuestLimits(t *testing.T) {
	for _, q := range []string{"祖母领宠？", "玛蕾菲雅", "不做任务怎么再拿MM"} {
		hits := (&AIActorBrain{}).QueryGuide(q)
		if len(hits) == 0 {
			t.Fatal(q)
		}
		for _, fact := range []string{"免任务再拿一只玛蕾菲雅：可以", "有宠物包并留一个宠位", "24800", "24818", "普通1级宠", "开包不补任务进度", "一代找祖母不能重领", "二代水晶柱每轮限领一次", "宠物转生不重置"} {
			if !strings.Contains(hits[0].Excerpt, fact) {
				t.Errorf("%s missing %s", q, fact)
			}
		}
	}
}

func TestMarefiaCombinedGuideQuery(t *testing.T) {
	hits := (&AIActorBrain{}).QueryGuide("已有79级玛蕾菲雅，下一步去哪里？作为材料的这只用掉以后，还能不做任务再拿一只吗？")
	if len(hits) == 0 {
		t.Fatal("missing guide")
	}
	for _, fact := range []string{"精灵王（31,28）", "24800", "24818", "留一个宠位", "普通1级宠", "开包不补任务进度", "同一轮不能重复领"} {
		if strings.Count(hits[0].Excerpt, fact) != 1 {
			t.Errorf("missing or repeated %s: %s", fact, hits[0].Excerpt)
		}
	}
}
