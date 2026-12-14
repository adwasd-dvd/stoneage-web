package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestMarefiaGrowthPair(t *testing.T) {
	checkMarefiaGrowthPair(t, transPetRebel, 0)
}

func TestSecondMarefiaGrowthPair(t *testing.T) {
	checkMarefiaGrowthPair(t, transPetRebl2, 1)
}

// Stage prerequisites, materials, travel, level cap, XP and recipient.
// Both arms obtain the spirit and the socketed necklace via NPC dialogue.
func checkMarefiaGrowthPair(t *testing.T, template, priorTransfers int) {
	t.Helper()
	type sample struct {
		item                             int
		mods, before, after, raw, result [4]int
	}
	run := func(seed uint64, feed bool) sample {
		var s sample
		w, db, g := setup(t)
		grandma := findNPC(t, w, "ExChangeMan", "king/event69_7")
		king := transNPC(t, w)
		source := grandma
		var materials []int
		if template == transPetRebl2 {
			source = findNPC(t, w, "ExChangeMan", "spirit30026_11_14.arg")
			materials = []int{19292, 3900, 19305, 19306, 19307, 19308}
		}
		c, cl := besideNPC(t, w, db, "mmgrow", source)
		id := int(c.ID)
		w.Do(func() {
			p := w.players[id]
			p.char.Level = 80
			p.setEventDone(4)
			p.setEventDone(69)
			if template == transPetRebl2 {
				p.setEventDone(70)
				p.setEventDone(178)
				for _, item := range materials {
					w.addItem(p.inv, w.newItem(g.Items[item]))
				}
			} else {
				p.setEventNow(70)
			}
			w.rnd = rand.New(rand.NewPCG(816, 1))
		})
		talk := func(n *entity) {
			win, _ := exTalk(w, cl, id, n)
			if win == nil {
				t.Fatal("missing exchange dialogue")
			}
			exFinish(w, cl, id, n, win)
		}
		talk(source)
		w.Do(func() {
			p := w.players[id]
			if template == transPetRebl2 {
				if !p.eventDone(180) || p.eventDone(178) {
					t.Error("second spirit reward flags not applied")
				}
				for _, item := range materials {
					if w.hasItem(p, item) {
						t.Errorf("reward did not consume %d", item)
					}
				}
				w.placeOnFloor(p, grandma.floor, grandma.x+1, grandma.y, 1)
				p.inv[data.EquipSlots] = w.newItem(g.Items[19624])
			}
			for _, slot := range []int{data.EquipSlots + 2, data.EquipSlots + 3} {
				p.inv[slot] = w.newItem(g.Items[19625])
			}
			w.rnd = rand.New(rand.NewPCG(816, seed))
		})
		talk(grandma)
		slot := -1
		w.Do(func() {
			p := w.players[id]
			m := p.pets.Pets[0]
			if m == nil || m.TempNo != template || m.Owner != c.ID || !p.eventDone(70) {
				t.Error("missing owned Marefia")
				return
			}
			s.before = m.Alloc
			for i, it := range p.inv {
				if it != nil && (it.ID == 19629 || it.ID >= 19672 && it.ID <= 19675) {
					slot = i
					s.item = it.ID
					s.mods = [4]int{it.Mods[data.ModHP], it.Mods[data.ModAtk], it.Mods[data.ModDef], it.Mods[data.ModQuick]}
				}
			}
		})
		if slot < 0 || s.mods == [4]int{} {
			t.Fatalf("missing modified necklace: %+v", s)
		}
		if feed {
			w.ItemUse(id, slot, 1)
		}
		w.Do(func() {
			p := w.players[id]
			s.after = p.pets.Pets[0].Alloc
			if (p.inv[slot] == nil) != feed {
				t.Error("unexpected necklace consumption")
			}
		})
		want := s.before
		if feed {
			for i, d := range s.mods {
				want[i] = min(50, max(0, want[i]+d))
			}
		}
		<-w.Leave(id, cl)
		w.Flush(5 * time.Second)
		row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		saved := parsePets(row.Pets).Pets[0]
		if saved == nil || saved.Owner != c.ID || saved.TempNo != template || saved.Alloc != want || s.after != want {
			t.Fatalf("growth before/after reload: %+v want %v", s, want)
		}
		cl = &fakeClient{}
		w.Enter(row, cl)
		target := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
		target.Alloc = [4]int{20, 22, 14, 23}
		target.Trans = priorTransfers
		target.Rank = 5
		var total int
		w.Do(func() {
			p := w.players[id]
			m := p.pets.Pets[0]
			m.LimitLevel = 79
			w.rnd = rand.New(rand.NewPCG(816, 3))
			for m.Level < 79 {
				if w.petGainExp(p, m, g.Battle.NextLevelExp(m.Level)-m.Exp) != 1 {
					t.Error("level progression stalled")
					return
				}
			}
			if m.Alloc != want || m.Level != 79 {
				t.Error("growth changed during leveling")
			}
			s.raw = [4]int{m.Vital, m.Str, m.Tgh, m.Dex}
			for _, v := range m.Alloc {
				total += max(1, v)
			}
			total = min(150, total)
			w.addPet(p, target)
			w.placeOnFloor(p, king.floor, king.x+1, king.y, 1)
		})
		cl.take()
		w.Talk(id, king.id)
		win := transWin(t, cl, "和精灵王重聚")
		w.NpcWindowReply(id, king.id, win.Seq, BtnNext, "")
		win = transWin(t, cl, "准备好要转生")
		w.NpcWindowReply(id, king.id, win.Seq, BtnYes, "")
		win, _ = find[*proto.NpcWindow](cl.take())
		if win == nil || win.Kind != "petselect" {
			t.Fatal("expected pet selection")
		}
		w.NpcWindowReply(id, king.id, win.Seq, 0, "2")
		win = transWin(t, cl, "["+target.Name+"]没错吧")
		// GMSV NPC_PetTransManGetAns gives 79 below 100 and 80 at 100.
		// With recipient 20/22/14/23 and rolls -2,+2,-1,+2 the bonus
		// changes the first stat even after integer division.
		expected := [4]int{17, 23, 14, 24}
		raw := [4]int{10359, 10698, 9719, 11526}
		if seed == 2 {
			if s.item != 19674 || s.mods != [4]int{0, 0, -1, 0} {
				t.Fatalf("wrong penalty necklace: %+v", s)
			}
			if feed {
				expected = [4]int{17, 23, 13, 24}
				raw[2] = 9348
			}
		} else {
			if s.item != 19672 || s.mods != [4]int{0, -1, 2, 0} {
				t.Fatalf("wrong mixed necklace: %+v", s)
			}
			if feed {
				expected = [4]int{18, 23, 14, 24}
				raw = [4]int{10359, 10334, 10458, 11526}
			}
		}
		if s.before != [4]int{24, 25, 23, 27} || s.raw != raw {
			t.Fatalf("unexpected level growth: %+v want %v", s, raw)
		}
		w.Do(func() {
			w.rnd = rand.New(rand.NewPCG(816, 4))
			w.answerNpcWindow(id, king.id, win.Seq, BtnYes, "")
		})
		transWin(t, cl, "宠物转生成功了")
		w.Do(func() {
			p := w.players[id]
			s.result = target.Alloc
			if s.result != expected || target.Level != 1 || target.Trans != priorTransfers+1 || p.pets.Pets[0] != nil || !p.eventNow(71) || w.hasItem(p, 19625) {
				t.Errorf("settlement %v want %v, level=%d trans=%d event71=%t", s.result, expected, target.Level, target.Trans, p.eventNow(71))
			}
		})
		t.Logf("feed=%t %+v reload=%v total=%d", feed, s, saved.Alloc, total)
		return s
	}
	// Two real reward draws: a penalty and a mixed modifier crossing total 100.
	for _, seed := range []uint64{2, 3} {
		a, b := run(seed, false), run(seed, true)
		if a.before != b.before || a.item != b.item || a.mods != b.mods || a.after == b.after || a.raw == b.raw {
			t.Fatalf("unmatched pair: %+v %+v", a, b)
		}
	}
}
