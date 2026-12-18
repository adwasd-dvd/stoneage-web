package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestMarefiaReferences(t *testing.T) {
	w, _, g := setup(t)
	rows := MarefiaReferences(g.PetTalk)
	if len(rows) != 29 {
		t.Fatal("expected 14+15 increases", len(rows))
	}
	common := map[int]int{20: 1200, 30: 4000, 35: 20301, 40: 3300, 45: 21201, 50: 20105, 55: 6000, 60: 31901, 65: 30703, 70: 31201, 75: 40}
	for gen, template := range []int{718, 401} {
		for level := 10; level <= 75; level += 5 {
			floors := []int{common[level]}
			switch level {
			case 10:
				floors = []int{1000 + gen*2000}
			case 15:
				floors = []int{1400 + gen*2000}
			case 25:
				if gen == 0 {
					floors = []int{5542}
				} else {
					floors = []int{5577, 5578}
				}
			}
			for _, floor := range floors {
				r := rows[0]
				rows = rows[1:]
				dest, next := w.marefiaScenery(template, level, floor)
				if gen == 0 && (level == 30 || level == 35) {
					if r.Practice != (MarefiaPractice{SoloItem: 13061, ReturnSoloItem: 13063, Floor: 10103, X: 43, Y: 43}) {
						t.Error("wrong practice itinerary", r)
					}
				} else if gen == 0 && (level == 40 || level == 45 || level == 50 || level == 55 || level == 60 || level == 65 || level == 70) {
					trip := fordTripFor(level + 5)
					expected := MarefiaPractice{SoloItem: 13065, ReturnSoloItem: trip.item, Floor: 30104, X: 20, Y: 40}
					if level == 60 {
						expected = MarefiaPractice{SoloItem: 13067, ReturnSoloItem: 13065, Floor: 31701, X: 29, Y: 45}
					}
					if level == 65 {
						expected = MarefiaPractice{SoloItem: 13067, ReturnSoloItem: 13065, Floor: 31705, X: 13, Y: 63}
					}
					if level == 70 {
						expected = MarefiaPractice{SoloItem: 13067, ReturnSoloItem: 13065, Floor: 30003, X: 6, Y: 42}
					}
					if strings.Contains(r.Action, forestStockAdvice) != (level == 40) {
						t.Error("wrong prebooking", r)
					}
					if r.Practice != expected || !strings.Contains(r.Action, trip.publicAdvice()) {
						t.Error("wrong Ford advice", r)
					}
				} else if gen == 0 && level == 75 {
					if r.Practice != (MarefiaPractice{SoloItem: 13067, ReturnSoloItem: 13065, Floor: 30007, X: 15, Y: 5}) || !strings.Contains(r.Action, mmFinalAdvice) || r.Practice.publicAdvice(79) != mmFinalAdvice {
						t.Error("missing final practice", r)
					}
				} else if r.Practice.ReturnSoloItem != 0 {
					t.Error("unexpected return ticket", r)
				}
				if strings.Contains(r.Action, kelReturnAdvice) != (gen == 0 && (level == 30 || level == 35)) {
					t.Error("wrong cave advice", r)
				}
				if strings.Contains(r.Action, kinzoAdvice) != (level == 35 || level == 40) {
					t.Error("wrong crossing", r)
				}
				if strings.Contains(r.Action, poruPracticeAdvice+kaluAdvice) != (gen == 0 && level == 25) {
					t.Errorf("wrong island advice %+v", r)
				}
				if dest != floor || r.Generation != gen+1 || r.Floor != floor || r.Level != level || r.NextLimit != min(level+5, 79) || r.NextLimit != next || (r.FreeBag == 3) != (level == 65) || r.Action == "" {
					t.Fatalf("unexpected %d %d %d %+v", gen+1, level, floor, r)
				}
			}
		}
	}
}

func TestMarefiaGuideNearby(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "mm-guide", 1000, 47, 82)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e := w.players[int(c.ID)]
		w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], e.floor, e.x, e.y)
		note, ok := w.publicFieldGuide("MM15级看风景")
		if !ok || !strings.Contains(note.Text, "1400") || !strings.Contains(note.Text, "3400") {
			t.Error(note)
		}
		if note, ok := w.publicFieldGuide("一代MM65"); !ok || !strings.Contains(note.Text, "三个道具空位") {
			t.Error(note)
		}
	})
	client.take()
	w.Chat(int(c.ID), "near", "二代玛蕾菲雅25级去哪看风景？", 0, 3)
	for _, event := range client.take() {
		if msg, ok := event.(*proto.ChatMsg); ok && msg.Channel == "near" && msg.FromID != int(c.ID) && strings.Contains(msg.Text, "5577 或 5578") && strings.Contains(msg.Text, "再对话") && !strings.Contains(msg.Text, "5542") {
			w.Do(func() { w.players[int(c.ID)].nextResidentReply = time.Time{} })
			w.Chat(int(c.ID), "near", "MM满石？", 0, 3)
			for _, answer := range client.take() {
				if chat, ok := answer.(*proto.ChatMsg); ok && chat.Channel == "near" && chat.FromID != int(c.ID) && strings.Contains(chat.Text, "19624") && strings.Contains(chat.Text, "11201") && strings.HasSuffix(chat.Text, "看坐标。") {
					return
				}
			}
			t.Fatal("missing or clipped stone reply")
		}
	}
	t.Fatal("missing generation-specific reply")
}

func TestMarefiaUnsupportedTalk(t *testing.T) {
	const rule = "EVENTRUN27:|FREE:LV>0|PET:LV=15|FLOOR:1400|LimitLevel:20"
	for _, bad := range []string{
		strings.Replace(rule, "FREE:LV>0|", "", 1),
		strings.Replace(rule, "FREE:LV>0", "FREE:LV>60", 1),
		strings.Replace(rule, "FLOOR:1400", "FLOOR:!1400", 1),
		rule + "|RandItem:1",
		rule + "|AddItem:1",
		rule + "|TalkMsg:private|DelItem:123",
		"EVENTRUN7:|FREE:LV>0|PET:LV=65|FLOOR:30703|LimitLevel:70",
	} {
		if rows := MarefiaReferences(map[int]string{718: bad}); len(rows) != 0 {
			t.Error("unsupported rule", bad)
		}
	}
}

func TestMarefiaBrainGuide(t *testing.T) {
	w, _, g := setup(t)
	brain := new(AIActorBrain)
	if got := brain.LoadMarefiaGuide(g.PetTalk); got != 29 {
		t.Fatalf("got %d rows", got)
	}
	for _, q := range []string{"一代MM15", "二代MM15", "一代MM20", "二代MM20", "一代MM25", "二代 MM 25 级去哪看风景？", "MM25", "一代MM30", "二代MM30", "一代MM35", "二代MM35", "一代MM40", "二代MM40", "一代MM45", "二代MM45", "一代MM50", "二代MM50", "一代MM55", "一代MM60", "玛蕾菲雅65级", "MM75", "一代MM75", "MM二代75解限"} {
		note, ok := w.publicFieldGuide(q)
		hits := brain.QueryGuide(q)
		model := brain.residentGuideFor(actorObservation{Message: q})
		final := q == "MM75" || q == "一代MM75"
		if strings.Contains(note.Text, "30007") != final || strings.Contains(note.Text, "仅适用于水池解限后的一代 MM") != final {
			t.Error("wrong generation for final training", q, note)
		}
		if strings.Contains(note.Text, kinzoAdvice) != (q == "一代MM35" || q == "二代MM35" || q == "一代MM40" || q == "二代MM40") {
			t.Error("wrong crossing", q, note)
		}
		if strings.Contains(note.Text, "30104") != (q == "一代MM40" || q == "一代MM45" || q == "一代MM50" || q == "一代MM55") {
			t.Error("wrong Ford itinerary", q, note)
		}
		if strings.Contains(note.Text, quarrySafetyAdvice) != (q == "一代MM55" || q == "一代MM60") {
			t.Error("quarry safety", q)
		}
		if strings.Contains(note.Text, mmQuarryReturnAdvice) != (q == "一代MM55") {
			t.Error("quarry advice", q)
		}
		if strings.Contains(note.Text, qinuiStockAdvice) != (q == "一代MM45") {
			t.Error("Qinui stock advice", q, note)
		}
		if strings.Contains(note.Text, forestStockAdvice) != (q == "一代MM40") || strings.Contains(note.Text, "先查加加单人羽毛 13063") != (q == "一代MM45") {
			t.Error("forest guide", q, note)
		}
		kelReturn := q == "一代MM30" || q == "一代MM35"
		if strings.Contains(note.Text, kelReturnAdvice) != kelReturn {
			t.Errorf("wrong kel return %s %+v", q, note)
		}
		if strings.Contains(note.Text, "13061") != (q == "一代MM15" || kelReturn) {
			t.Errorf("%s wrong practice %+v", q, note)
		}
		if strings.Contains(note.Text, poruPracticeAdvice+kaluAdvice) != (q == "一代MM25" || q == "MM25") {
			t.Errorf("wrong island advice %s %+v", q, note)
		}
		if strings.Contains(note.Text, "10103") != (q == "一代MM20" || kelReturn) {
			t.Errorf("wrong tunnel %s %+v", q, note)
		}
		if !ok || len(hits) != 1 || len(model) != 1 || model[0] != note || hits[0].Excerpt != note.Text || hits[0].Section != note.Title {
			t.Errorf("%s inconsistent nearby=%+v model=%+v query=%+v", q, note, model, hits)
		}
	}
	brain.guide = []residentGuideExcerpt{{Title: "玛蕾菲雅", Text: "玛蕾菲雅旧地点", legacy: true}}
	for _, q := range []string{"一代玛蕾菲雅二代25级", "玛蕾菲雅26级"} {
		if got := brain.QueryGuide(q); len(got) != 0 {
			t.Errorf("ambiguous or unknown: %+v", got)
		}
	}
	if brain.LoadMarefiaGuide(nil) != 0 || len(brain.QueryGuide("二代玛蕾菲雅25级")) != 0 || len(brain.QueryGuide("MM")) == 0 {
		t.Error("missing data or general MM fallback")
	}
}
