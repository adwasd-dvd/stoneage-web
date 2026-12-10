package petfusion

import (
	"bufio"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// seq 是按顺序回传固定值的 Rand（值超出范围时取余）。
type seq struct {
	vals []int
	i    int
}

func (s *seq) IntN(n int) int {
	v := s.vals[s.i%len(s.vals)]
	s.i++
	return v % n
}

func parent(slot, code int, attr [4]int) Parent {
	return Parent{Slot: slot, TempNo: 1, Code: code, Level: 140, Attr: attr, Alloc: [4]int{30, 30, 25, 25},
		Skills: [7]int{1, 2, -1, -1, -1, -1, -1}}
}

var earth = [4]int{80, 20, 0, 0}

func TestResultFollowsTheThreeTables(t *testing.T) {
	// 两只乌力（种族码 0、地）：PetTable[0][0] = 1、PropertyTable[地][地] = 0 → FusionTable[1][0] = 1001 法兹蒙特
	if got, ok := Result(parent(0, 0, earth), parent(1, 0, earth)); !ok || got != 1001 {
		t.Fatalf("乌力 + 乌力 = %d %v, want 1001", got, ok)
	}
	// 主宠种族码当栏、副宠1 当列：PetTable[28][0] = 6；主宠风、副宠1 水 → PropertyTable[3][1] = 14 → FusionTable[6][14] = 1012
	if got, _ := Result(parent(0, 0, [4]int{0, 0, 0, 100}), parent(1, 28, [4]int{0, 60, 40, 0})); got != 1012 {
		t.Fatalf("main code 0 wind + sub code 28 water = %d, want 1012", got)
	}
	for main := 0; main < codeLimit; main++ {
		for sub := 0; sub < codeLimit; sub++ {
			for e1 := 0; e1 < 4; e1++ {
				for e2 := 0; e2 < 4; e2++ {
					var a1, a2 [4]int
					a1[e1], a2[e2] = 100, 100
					got, ok := Result(parent(0, main, a1), parent(1, sub, a2))
					if !ok || got < 989 || got > 1033 {
						t.Fatalf("codes %d/%d elements %d/%d → %d %v, want 989..1033", main, sub, e1, e2, got, ok)
					}
				}
			}
		}
	}
	for _, code := range []int{-1, 29, 41} {
		if _, ok := Result(parent(0, code, earth), parent(1, 0, earth)); ok {
			t.Fatalf("main code %d should not fuse", code)
		}
		if _, ok := Result(parent(0, 0, earth), parent(1, code, earth)); ok {
			t.Fatalf("sub code %d should not fuse", code)
		}
	}
	if _, ok := Result(parent(0, 0, [4]int{}), parent(1, 0, earth)); ok {
		t.Fatal("a pet without elements has no property row")
	}
}

func TestElementKeepsTheFirstOne(t *testing.T) {
	for attr, want := range map[[4]int]int{{80, 20, 0, 0}: 0, {0, 30, 70, 0}: 1, {0, 0, 10, 90}: 2, {0, 0, 0, 100}: 3, {}: -1} {
		if got := Element(attr); got != want {
			t.Errorf("Element(%v) = %d, want %d", attr, got, want)
		}
	}
}

func TestRefuseAndPrepare(t *testing.T) {
	ok := parent(0, 0, earth)
	cases := []struct {
		name string
		edit func(*Parent)
		want string
	}{
		{"二转", func(p *Parent) { p.Trans = 2 }, MsgTrans},
		{"一转可以", func(p *Parent) { p.Trans = 1 }, ""},
		{"骑乘", func(p *Parent) { p.Riding = true }, MsgRiding},
		{"不能融合的种族", func(p *Parent) { p.Code = -1 }, MsgSpecies},
		{"原版表外的种族码", func(p *Parent) { p.Code = 35 }, MsgSpecies},
		{"商业宠种族码 28", func(p *Parent) { p.Code = 28 }, ""},
		{"宠物蛋", func(p *Parent) { p.Egg = true }, MsgFusedPet},
		{"融合宠", func(p *Parent) { p.Fused = true }, MsgFusedPet},
		{"家族守护兽", func(p *Parent) { p.Guard = true }, MsgGuard},
		{"任务宠物", func(p *Parent) { p.Quest = true }, MsgQuest},
		{"有装备", func(p *Parent) { p.Equipped = true }, MsgEquipped},
		{"寄宠物邮件中", func(p *Parent) { p.Away = true }, MsgAway},
		{"二转又骑着：先说二转", func(p *Parent) { p.Trans, p.Riding = 2, true }, MsgTrans},
	}
	for _, c := range cases {
		p := ok
		c.edit(&p)
		if got := Refuse(p); got != c.want {
			t.Errorf("%s: Refuse = %q, want %q", c.name, got, c.want)
		}
		for i := 0; i < 3; i++ { // 三个位置都要挡
			ps := []Parent{parent(0, 0, earth), parent(1, 0, earth), parent(2, 0, earth)}
			p.Slot = i
			ps[i] = p
			_, msg := Prepare(ps[0], ps[1:])
			if msg != c.want {
				t.Errorf("%s at position %d: Prepare = %q, want %q", c.name, i, msg, c.want)
			}
		}
	}
	if _, msg := Prepare(ok, nil); msg != MsgNeedTwo {
		t.Fatalf("one pet: %q", msg)
	}
	if _, msg := Prepare(ok, []Parent{parent(0, 0, earth)}); msg != MsgSameSlot {
		t.Fatalf("same slot twice: %q", msg)
	}
	if _, msg := Prepare(ok, []Parent{parent(1, 0, [4]int{})}); msg != MsgFailed {
		t.Fatalf("no property row: %q", msg)
	}
	plan, msg := Prepare(ok, []Parent{parent(1, 0, earth), parent(2, 5, earth)})
	if msg != "" || plan.Result != 1001 || len(plan.Subs) != 2 {
		t.Fatalf("prepare = %+v %q", plan, msg)
	}
}

func fields(t *testing.T, s string) []int {
	t.Helper()
	var out []int
	for _, f := range strings.Fields(s) {
		if n, err := strconv.Atoi(f); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// testdata/gmsv_golden.txt 由一支小 C 程序产生：PET_getEvolutionAns（char/enemy.c:2056-2110）原样照抄，
// 成长折算照抄 char/char_data.c:1745-1833 与 npc/npc_petfusion.c:197-207（主宠 140 级以上，这时原版和修正后一致）。
func TestMatchesGMSVArithmetic(t *testing.T) {
	f, err := os.Open("testdata/gmsv_golden.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var evo, grow int
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		n := fields(t, line)
		switch {
		case strings.HasPrefix(line, "evo "):
			nut, base, want := [4]int(n[0:4]), [4]int(n[4:8]), [4]int(n[8:12])
			if got := HatchAlloc(base, nut); got != want {
				t.Fatalf("HatchAlloc(%v, %v) = %v, GMSV %v", base, nut, got, want)
			}
			evo++
		case strings.HasPrefix(line, "grow "):
			k := n[0]
			var subs []Parent
			for i := 0; i < k; i++ {
				v := n[1+i*5 : 6+i*5]
				subs = append(subs, Parent{Level: v[0], Alloc: [4]int(v[1:5])})
			}
			rest := n[1+k*5:]
			main := Parent{Level: 140, Alloc: [4]int(rest[0:4])}
			if got, want := Growth(main, subs), [4]int(rest[4:8]); got != want {
				t.Fatalf("Growth(%+v, %+v) = %v, GMSV %v", main, subs, got, want)
			}
			grow++
		}
	}
	if evo < 100 || grow < 100 {
		t.Fatalf("golden vectors: %d evolution, %d growth", evo, grow)
	}
}

func TestGrowthCountsALowLevelMainPet(t *testing.T) {
	sub := Parent{Level: 150, Alloc: [4]int{30, 30, 30, 30}}
	low := Parent{Level: 100, Alloc: [4]int{30, 30, 30, 30}}
	// 副宠 30 × 0.4 = 12；主宠 100 级打七折 21 × 0.6 = 12.6 → 24（原版这里只有 12）
	if got := Growth(low, []Parent{sub}); got != [4]int{24, 24, 24, 24} {
		t.Fatalf("Growth with a level 100 main = %v", got)
	}
	mid := Parent{Level: 130, Alloc: [4]int{30, 30, 30, 30}}
	// 主宠 130 级打八折 24 × 0.6 = 14.4 → 26
	if got := Growth(mid, []Parent{sub}); got != [4]int{26, 26, 26, 26} {
		t.Fatalf("Growth with a level 130 main = %v", got)
	}
	// 两只副宠取平均：(30 + 21) / 2 = 25 × 0.4 = 10；主宠 150 级 30 × 0.6 = 18 → 28
	if got := Growth(sub, []Parent{sub, low}); got != [4]int{28, 28, 28, 28} {
		t.Fatalf("Growth with two subs = %v", got)
	}
}

func TestNewEggIsSeeded(t *testing.T) {
	main := parent(0, 0, earth)
	main.Skills = [7]int{1, 2, 601, 618, -1, -1, -1}
	sub := parent(1, 0, earth)
	sub.Skills = [7]int{1, 7, 650, 641, 659, -1, -1}
	plan, msg := Prepare(main, []Parent{sub})
	if msg != "" {
		t.Fatal(msg)
	}
	// ±2 依次取 4,0,2,1 → +2,−2,0,−1；技能逐格 0 取副宠、1 留主宠：0,1,1,0,0,1,0
	r := &seq{vals: []int{4, 0, 2, 1, 0, 1, 1, 0, 0, 1, 0}}
	egg := NewEgg(r, plan)
	if want := [4]int{plan.Work[0] + 2, plan.Work[1] - 2, plan.Work[2], plan.Work[3] - 1}; egg.Alloc != want {
		t.Fatalf("egg alloc = %v, want %v (work %v)", egg.Alloc, want, plan.Work)
	}
	if want := [7]int{1, 2, -1, -1, 659, -1, -1}; egg.Skills != want {
		t.Fatalf("egg skills = %v, want %v", egg.Skills, want)
	}
	if sum := egg.Alloc[0] + egg.Alloc[1] + egg.Alloc[2] + egg.Alloc[3]; sum >= 100 && egg.Rank != 1 || sum < 100 && sum >= 95 && egg.Rank != 2 {
		t.Fatalf("rank %d for total %d", egg.Rank, sum)
	}
	if got := NewEgg(&seq{vals: []int{0}}, Plan{Main: main, Subs: []Parent{sub}}).Alloc; got != [4]int{} {
		t.Fatalf("growth must not go below 0: %v", got)
	}
}

func TestEggRanks(t *testing.T) {
	for total, want := range map[int]int{140: 0, 130: 0, 129: 1, 100: 1, 99: 2, 95: 2, 90: 3, 85: 3, 84: 4, 80: 4, 79: 5, 0: 5} {
		q := total / 4
		work := [4]int{q, q, q, total - 3*q}
		egg := NewEgg(&seq{vals: []int{2}}, Plan{Work: work, Subs: []Parent{{}}})
		if egg.Rank != want {
			t.Errorf("total %d → rank %d, want %d", total, egg.Rank, want)
		}
	}
}

func TestFilterSkillsDropsTheFifteen(t *testing.T) {
	for _, id := range IllegalSkills {
		if got := FilterSkills([7]int{id, 1, 2, -1, -1, -1, -1}); got[0] != -1 || got[1] != 1 {
			t.Fatalf("skill %d kept: %v", id, got)
		}
	}
	if got := FilterSkills([7]int{618, 650, 659, 609, 610, 611, 1}); got != [7]int{618, 650, 659, 609, 610, 611, 1} {
		t.Fatalf("inheritable skills changed: %v", got)
	}
}

func TestAddPointsAndStats(t *testing.T) {
	got := AddPoints(&seq{vals: []int{0, 1, 2, 3, 3, 3, 0, 0, 1, 2}}, [4]int{30, 30, 25, 25})
	if got != [4]int{33, 32, 27, 28} {
		t.Fatalf("AddPoints = %v", got)
	}
	if s := Stats(1, 26, 4, [4]int{30, 30, 25, 25}); s != [4]int{780, 780, 650, 650} {
		t.Fatalf("Stats = %v", s)
	}
}

func TestNourish(t *testing.T) {
	n, msgs := Nourish([4]int{}, [4]int{0, 25, 0, 0})
	if n != [4]int{0, 25, 0, 0} || !reflect.DeepEqual(msgs, []string{"腕力成长率 大幅提高 。"}) {
		t.Fatalf("attack tier 1: %v %v", n, msgs)
	}
	n, msgs = Nourish([4]int{5990, 0, 0, 0}, [4]int{125, 0, 2, 0})
	if n != [4]int{6000, 0, 2, 0} || !reflect.DeepEqual(msgs, []string{"耐久力成长率 略为提高 。", "体力成长率 已经达到最高了。"}) {
		t.Fatalf("cap: %v %v", n, msgs)
	}
	n, msgs = Nourish([4]int{0, 0, 0, 3}, [4]int{0, 0, 0, -5})
	if n != [4]int{0, 0, 0, 0} || !reflect.DeepEqual(msgs, []string{"速度成长率 已经为零了。"}) {
		t.Fatalf("floor: %v %v", n, msgs)
	}
}

func TestFeedWaitAndIncubate(t *testing.T) {
	const t0 = int64(1_000_000)
	if w := FeedWait(t0, t0+FeedInterval-1); w != 1 {
		t.Fatalf("one second early: %d", w)
	}
	if w := FeedWait(t0, t0+FeedInterval); w > 0 {
		t.Fatalf("feedable at exactly one hour: %d", w)
	}
	egg := IncubatingEgg{Last: t0, Feeds: 12, Alloc: [4]int{30, 5, 20, 20}}
	if got, ev := Incubate(egg, t0+FeedInterval); ev != IncubateNone || got != egg {
		t.Fatalf("exactly one hour: %v %v", got, ev)
	}
	if _, ev := Incubate(egg, t0+FeedInterval+1); ev != IncubateFeedable {
		t.Fatalf("after one hour: %v", ev)
	}
	if _, ev := Incubate(egg, t0+NeglectAfter); ev != IncubateFeedable {
		t.Fatalf("exactly 2.5 hours: %v", ev)
	}
	got, ev := Incubate(egg, t0+NeglectAfter+1)
	if ev != IncubateNeglect || got.Feeds != 13 || got.Last != t0+NeglectAfter+1+FeedInterval-1 || got.Alloc != [4]int{24, 0, 14, 14} {
		t.Fatalf("neglect: %+v %v", got, ev)
	}
	full := IncubatingEgg{Last: t0, Feeds: FeedTimes - 1}
	if got, _ := Incubate(full, t0+NeglectAfter+1); got.Feeds != 30 {
		t.Fatalf("40 or more resets to 30: %d", got.Feeds)
	}
	if got, ev := Incubate(IncubatingEgg{Last: t0 + 10}, t0); ev != IncubateNone || got.Last != t0 {
		t.Fatalf("future timer resets to now: %+v", got)
	}
}

func TestHatchAllocExamples(t *testing.T) {
	// 没喂营养：成长不变
	if got := HatchAlloc([4]int{30, 30, 25, 25}, [4]int{}); got != [4]int{30, 30, 25, 25} {
		t.Fatalf("no nutrient: %v", got)
	}
	// 喂满：单项 60、总和 145 封顶
	got := HatchAlloc([4]int{40, 40, 40, 40}, [4]int{6000, 6000, 6000, 6000})
	sum := 0
	for _, v := range got {
		if v < 1 || v > 60 {
			t.Fatalf("out of range: %v", got)
		}
		sum += v
	}
	if sum > 145 {
		t.Fatalf("total over 145: %v", got)
	}
}
