package world

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestMarefiaStoneProgress(t *testing.T) {
	w, db, g := setup(t)
	c := newChar(t, db, "mm-stones", 5000, 45, 53)
	e := &entity{char: c, inv: &inventory{}, pets: &petBag{Battle: -1, Ride: -1}, floor: 5000}
	const values = "49/47/46/50"
	for _, temp := range []int{transPetRebel, transPetRebl2} {
		m := &Pet{TempNo: temp, Owner: c.ID, Level: 73, LimitLevel: 75, HP: 10, Alloc: [4]int{49, 47, 46, 50}}
		e.pets.Pets[0] = m
		for _, level := range []int{73, 74, 79} {
			m.Level = level
			if level == 79 {
				m.LimitLevel = 79
			}
			_, hint := w.marefiaJourney(e)
			if !strings.Contains(hint, values) || strings.Contains(hint, "只会消耗") != (level >= 74) || strings.Contains(hint, "补到 50") != (level < 74) {
				t.Fatal(level, hint)
			}
		}
		m.Owner++
		if _, h := w.marefiaJourney(e); strings.Contains(h, values) {
			t.Fatal("foreign pet")
		}
		m.Owner--
		m.Alloc = [4]int{50, 50, 50, 50}
		if _, h := w.marefiaJourney(e); !strings.Contains(h, "已满石") {
			t.Fatal(h)
		}
	}
	var b AIActorBrain
	b.LoadMarefiaGuide(g.PetTalk)
	for _, q := range []string{"mm 满石？", "玛蕾菲雅怎么吃石", "二代MM成长项链", "一代MM70级去哪", "MM75级"} {
		note, ok := w.publicFieldGuide(q)
		hits := b.QueryGuide(q)
		if !ok || len(hits) != 1 || hits[0].Excerpt != note.Text || !strings.Contains(note.Text, mmStoneRule) || strings.Contains(note.Text, values) {
			t.Fatal(q, note, hits)
		}
	}
	for _, r := range b.marefiaGuide {
		if strings.Contains(r.Action, mmStoneRule) != (r.Level >= 65) {
			t.Fatal(r)
		}
	}
}

func TestMarefiaStoneSources(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "king/event69_7")
	e := &entity{char: newChar(t, db, "stone-route", 2000, 49, 48), pets: &petBag{Battle: -1, Ride: -1}, inv: &inventory{}, floor: 2000}
	var brain AIActorBrain
	brain.LoadMaterialGuide(g)
	for _, flag := range []int{4, 69, 70} {
		e.setEventDone(flag)
	}
	e.inv[9] = w.newItem(g.Items[19624])
	m := &Pet{TempNo: transPetRebel, Owner: e.char.ID, Level: 73, LimitLevel: 75, HP: 10, Alloc: [4]int{49, 47, 46, 50}}
	e.pets.Pets[0] = m
	for i, s := range MarefiaStoneReferences() {
		if a := g.Battle.AreaAt(s.Floor, s.X, s.Y); a == nil || a.Index != []int{435, 573, 480, 504}[i] {
			t.Fatal("area", s)
		}
		if g.Battle.Groups[830+i].Enemies[0] != s.Enemy || g.Battle.Enemies[s.Enemy].Items[0] != s.Item || g.Battle.Enemies[s.Enemy].ItemProbs[0] != 150 {
			t.Fatal("source", s)
		}
		e.inv[10] = w.newItem(g.Items[s.Item])
		if h := w.mmStoneNext(e, m); !strings.Contains(h, s.Name) {
			t.Fatal(h)
		}
		_, block, _, _, ok := w.exSelect(e, n, 0)
		spec, _ := data.ArgField(block, "GetRandItem")
		cost, _ := data.ArgField(block, "DelItem")
		if !ok || cost != strconv.Itoa(s.Item)+"*1" || len(strings.Split(spec, ",")) != 9 || strings.Count(spec, strconv.Itoa(s.Pure)) != 1 {
			t.Fatal("socket", s, spec, cost)
		}
		it := w.newItem(g.Items[s.Pure])
		want := [4]int{}
		want[[]int{2, 0, 1, 3}[i]] = 2
		if necklaceMods(it) != want || s.Stat != []string{"防御", "体力", "攻击", "敏捷"}[i] {
			t.Fatal("wrong pure stone", s)
		}
		e.inv[11] = it
		_, held, _, _, _ := w.exSelect(e, n, 0)
		if _, ok := data.ArgField(held, "GetRandItem"); ok {
			t.Fatal("existing necklace did not block another exchange")
		}
		e.inv[11] = nil
		for _, q := range []string{s.Name + "哪里打？", "#" + strconv.Itoa(s.Item), "MM满石", "一代MM灵石哪里打", "灵石哪里打？", "ＭＭ满石？", "#" + strconv.Itoa(s.Item) + "？"} {
			short, ok := stoneGuide(q, true)
			if !ok || len([]rune(short.Text)) > MaxChatRunes || !strings.Contains(short.Text, "73") || !strings.Contains(short.Text, strconv.Itoa(s.Floor)) {
				t.Fatal(q, short)
			}
			note, ok := w.publicFieldGuide(q)
			hits := brain.QueryGuide(q)
			if !ok || len(hits) != 1 || hits[0].Excerpt != note.Text || !strings.Contains(note.Text, s.Carrier) || !strings.Contains(note.Text, "1/9") || strings.Contains(note.Text, "49/47/46/50") {
				t.Fatal(q, note, hits)
			}
		}
	}
	e.inv[10] = w.newItem(g.Items[19625])
	e.setEventNow(71)
	if h := w.mmStoneNext(e, m); !strings.Contains(h, "未确认") {
		t.Fatal("blocked socket", h)
	}
	e.inv[10] = nil
	e.inv[9] = nil
	if h := w.mmStoneNext(e, m); !strings.Contains(h, "未确认") {
		t.Fatal("blocked replacement", h)
	}
	e.clearEventNow(71)
	if h := w.mmStoneNext(e, m); !strings.Contains(h, "补任务项链") {
		t.Fatal(h)
	}
	e.inv[9] = w.newItem(g.Items[19624])
	e.inv[10] = w.newItem(g.Items[19625])
	e.inv[11] = w.newItem(g.Items[19629])
	if h := w.mmStoneNext(e, m); !strings.Contains(h, "净增 2") {
		t.Fatal(h)
	}
	e.inv[11].Mods[data.ModAtk] = -1
	if h := w.mmStoneNext(e, m); !strings.Contains(h, "不会再镶嵌") || necklaceChange(m, e.inv[11]).safeGain() >= 0 || !strings.Contains(h, "攻-1、防+2") {
		t.Fatal(h)
	}
	e.inv[12] = w.newItem(g.Items[19630])
	if h := w.mmStoneNext(e, m); !strings.Contains(h, "净增 1") || !strings.Contains(h, "体+1") {
		t.Fatal(h)
	}
	m.Level = 74
	if h := w.mmStoneNext(e, m); h != "" {
		t.Fatal(h)
	}
}

func TestMarefiaStoneGates(t *testing.T) {
	w, db, _ := setup(t)
	for i, s := range MarefiaStoneReferences() {
		gate := s.Gate
		n := findNPC(t, w, "WarpMan", fmt.Sprintf("genout/wpm_%d_%d_%d", gate.Floor, gate.X, gate.Y))
		if n.floor != gate.Floor || n.x != gate.X || n.y != gate.Y {
			t.Fatal("wrong stone gate", s)
		}
		c, cl := besideNPC(t, w, db, "stone-gate"+strconv.Itoa(i), n)
		id := int(c.ID)
		crossing := func(level int, allowed bool) {
			t.Helper()
			exChar(w, id, func(e *entity) { e.char.Level = level; e.dir = 1 })
			cl.take()
			w.Talk(id, n.id)
			win, ok := find[*proto.NpcWindow](cl.take())
			if ok {
				w.NpcWindowReply(id, n.id, win.Seq, BtnYes, "")
			}
			ef, moved := find[*proto.EnterFloor](cl.take())
			if allowed != moved || moved && ef.Floor != s.Floor {
				t.Fatal(s.Name, level, allowed, ef)
			}
		}
		crossing(gate.MinLevel, false)
		exChar(w, id, func(e *entity) { e.setEventDone(4) })
		crossing(gate.MinLevel-1, false)
		exChar(w, id, func(e *entity) { e.party = &party{}; e.party.slots[0] = e })
		crossing(gate.MinLevel, false)
		exChar(w, id, func(e *entity) { e.party = nil })
		crossing(gate.MinLevel, true)
	}
}
