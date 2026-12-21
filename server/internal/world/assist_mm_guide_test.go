package world

import (
	"strings"
	"testing"
)

func TestRebirthMilestoneMMRouteChoice(t *testing.T) {
	w, _, id, _, _ := gapPlayer(t, "king-choice")
	w.Do(func() {
		e := w.players[id]
		e.char.Level, e.char.Points, e.char.Trans = 140, 0, 4
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.setEventDone(4)
		for _, event := range transNeedEvents {
			e.setEventDone(event)
		}
		if entry := w.playerCaveCampaignEntry(e); !strings.Contains(entry.Progress, darkChainTitle) || entry.Reason == "" {
			t.Errorf("finished caves should suggest the next script without restarting: %+v", entry)
		}
		m := &Pet{TempNo: transPetRebel, Level: 79, Owner: e.char.ID}
		e.pets.Pets[0] = m
		first := w.characterRebirthQualification(e)
		if !strings.Contains(first, "若先转宠") || !strings.Contains(first, "寄放") || w.playerCaveCampaignEntry(e).Progress != first {
			t.Errorf("missing pet/character fork: %s", first)
		}
		if entry := w.darkChainEntry(e); entry.Ticket != "" || entry.Reason != first {
			t.Errorf("must resolve the fork before budgeting a ticket: %+v", entry)
		}
		// An earlier valid MM must not mask a second one at risk of deletion.
		over := &Pet{TempNo: transPetRebl2, Level: 80}
		e.pets.Pets[2] = over
		w.placeOnFloor(e, 32008, 10, 10, 0)
		warning := w.darkDepartureReason(e)
		if !strings.Contains(warning, "清除") || guardianStop(e) != "" {
			t.Errorf("capture stop masked over-level risk: %q", warning)
		}
		if k := w.darkKnowledgeFor(e); k == nil || k.Next != warning {
			t.Errorf("resident knowledge disagrees with player chain: %+v", k)
		}
		if entry := w.playerAssistRebirthEntry(e); entry.Reason != warning || entry.Rebirth != "" || e.pets.Pets[0] != m || e.pets.Pets[2] != over {
			t.Errorf("unsafe character consent or roster change: %+v", entry)
		}
		e.pets.Pets[2] = nil
		if w.darkDepartureReason(e) != first {
			t.Error("remaining 79-level material should still block character rebirth")
		}
		m.Level = 78
		if reason := w.darkDepartureReason(e); !strings.Contains(reason, "地、水、火、风守护兽") {
			t.Errorf("normal fifth rebirth capture stop lost: %s", reason)
		}
	})
	if w.Panics() != 0 {
		t.Fatal("incomplete rebirth checks")
	}
}

func TestRebirthMilestoneOrderGuide(t *testing.T) {
	for _, line := range []string{petFirstKing, petThenCharacter} {
		if len([]rune(line))+19 > MaxChatRunes {
			t.Error("order guide exceeds player message limit")
		}
	}
	for _, q := range []string{"五转先转宠再转人吗", "四洞做完先宠后人", "先转人还是转宠"} {
		g := rebirthTopic(q)
		if len(g) != 2 || petRebirthAnswer(q) != g[0].Text+g[1].Text || !strings.Contains(g[0].Text, "再走一次漆黑") || !strings.Contains(g[1].Text, "目标宠至少80级") {
			t.Errorf("missing ordering or handover conditions for %q: %+v", q, g)
		}
	}
}
