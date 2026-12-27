package world

import (
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
)

func TestManorOccupancyWindow2764(t *testing.T) {
	const heading = "               『庄园占据时间表』\n\n"
	// · makes an ideographic space visible; _ is one half-width space.
	const unowned = `萨姆吉尔庄园·没有任何家族
玛丽娜丝庄园·没有任何家族
加加庄园···没有任何家族
卡鲁它那庄园·没有任何家族
伊甸庄园···没有任何家族
塔耳塔庄园··没有任何家族
尼克斯庄园··没有任何家族
弗烈顿庄园··没有任何家族
亚伊欧庄园··没有任何家族
瑞尔亚斯庄园·没有任何家族`
	type holding struct {
		manor int
		name  string
		age   time.Duration
	}
	for _, tc := range []struct {
		name     string
		holdings []holding
		want     string
	}{
		{"screenshot", []holding{{1, "测试家族", 187 * time.Hour}}, strings.Replace(unowned,
			"玛丽娜丝庄园·没有任何家族", "玛丽娜丝庄园·测试家族·····已占据 7 天 19 小时", 1)},
		{"long_names_and_day_rollover", []holding{
			{0, "八个汉字家族全名", (10000*24 + 23) * time.Hour},
			{2, "WWWWWWWWWWWWWWWW", 1<<63 - 1},
			{4, "I家", 24*time.Hour - time.Second},
			{6, "Ié家", 24 * time.Hour},
		}, `萨姆吉尔庄园·八个汉字家族全名·已占据 10000 天 23 小时
玛丽娜丝庄园·没有任何家族
加加庄园···WWWWWWWWWWWWWWWW·已占据 106751 天 23 小时
卡鲁它那庄园·没有任何家族
伊甸庄园···I家·······_已占据 0 天 23 小时
塔耳塔庄园··没有任何家族
尼克斯庄园··Ié家·······已占据 1 天 0 小时
弗烈顿庄园··没有任何家族
亚伊欧庄园··没有任何家族
瑞尔亚斯庄园·没有任何家族`},
		{"unowned", nil, unowned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(1798329600, 0)
			fam := &Families{list: map[int]*family{}}
			for i, h := range tc.holdings {
				if !fmNameOK(h.name) {
					t.Fatalf("fixture name %q is not legal", h.name)
				}
				fam.list[i+1] = &family{Name: h.name}
				fam.manors[h.manor] = manorState{Owner: i + 1, Since: now.Add(-h.age).Unix()}
			}
			// A dangling owner still displays as vacant, just like owner 0.
			fam.manors[9] = manorState{Owner: 99, Since: now.Unix()}
			cl := &fakeClient{}
			p := &entity{client: cl}
			w := &World{fam: fam, now: func() time.Time { return now }, players: map[int]*entity{1: p}}
			w.fmSelect(p, nil, nil, "7")
			msgs := cl.take()
			win, ok := find[*proto.NpcWindow](msgs)
			if !ok || len(msgs) != 1 || win.ID != 0 || win.Kind != "widemessage" || win.Buttons != BtnOK || win.Seq != seqNone {
				t.Fatalf("menu 7 window = %#v (%d messages)", win, len(msgs))
			}
			want := heading + strings.NewReplacer("·", "　", "_", " ").Replace(tc.want)
			if win.Text != want {
				t.Errorf("menu 7 text:\n got %q\nwant %q", win.Text, want)
			}
			lines := strings.Split(win.Text, "\n")
			if len(lines) != 12 {
				t.Fatalf("wide window line count = %d, want 12 on one page", len(lines))
			}
			for i, line := range lines {
				// Match npcWindowLines in both H5 renderers (not Go rune count).
				width := 0
				for _, r := range line {
					width++
					if r > 0xff {
						width++
					}
				}
				if width > 58 {
					t.Errorf("wide window line %d has width %d > 58: %q", i+1, width, line)
				}
			}
			w.answerNpcWindow(1, win.ID, win.Seq, BtnOK, "")
			if p.window != nil || len(cl.take()) != 0 {
				t.Fatal("OK did not silently close the menu 7 window")
			}
		})
	}
}
