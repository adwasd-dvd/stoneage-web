package world

import (
	"strings"
	"testing"
)

func TestDoctorJourneyDecisions(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e := &entity{floor: 2000, inv: &inventory{}, pets: parsePets("")}
		e.char.ID = 41
		check := func(id, text string) {
			t.Helper()
			got, msg := w.doctorJourney(e)
			if got != id || !strings.Contains(msg, text) {
				t.Errorf("%s %s, want %s %s", got, msg, id, text)
			}
		}
		e.char.Level = 9
		check("", "10 级")
		e.char.Level = 10
		check(doctorReturn, "接取")
		e.setEventNow(15)
		check("capture:74", "鲁尼帖斯")
		p := &Pet{TempNo: 74, Owner: 41, Level: 15, HP: 10}
		e.pets.Pets[2] = p
		check(doctorReturn, "第3栏")
		old := *p
		old.Level = 30
		e.pets.Pets[0] = &old
		check("", "第1栏")
		e.pets.Pets[0] = nil
		p.Owner = 42
		check("", "归属")
		e.setEventDone(15)
		check("", "16 级")
		e.char.Level = 16
		check(doctorReturn, "贝鲁卡")
		e.setEventNow(16)
		check("", "乌鲁力村")
		e.floor = 3300
		check(doctorCapture, "1 级")
		e.floor = 2000
		p.TempNo, p.Level, p.Owner = 191, 1, 41
		check(doctorCamps[0].id, "20 级")
		p.Level = 20
		check(doctorCamps[1].id, "25 级")
		p.Level = 25
		check(doctorCamps[2].id, "30 级")
		p.Level = 30
		check(doctorReturn, "第3栏")
		p.Guard = true
		check("", "保护")
		p.Guard = false
		old.TempNo = 191
		e.pets.Pets[0] = &old
		check("", "第1栏")
		e.setEventDone(16)
		check("", "完成")
	})
	b := &AIActorBrain{}
	for _, q := range []string{"恐龙博士", "哈鲁怎么交宠？"} {
		hits := b.QueryGuide(q)
		if len(hits) != 1 || hits[0].Excerpt != doctorGuide {
			t.Error("guide", q, hits)
		}
	}
}
