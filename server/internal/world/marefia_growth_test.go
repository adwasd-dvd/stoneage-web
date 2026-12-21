package world

import (
	"math/rand/v2"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestMarefiaGrowthPair(t *testing.T) {
	checkMarefiaGrowthPair(t, transPetRebel, 0)
}

func TestSecondMarefiaGrowthPair(t *testing.T) {
	checkMarefiaGrowthPair(t, transPetRebl2, 1)
}

// Stage prerequisites, materials, travel, XP and recipient.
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
		c, cl := claimGrowthSpirit(t, w, db, g, grandma, template)
		id := int(c.ID)
		w.Do(func() {
			p := w.players[id]
			for _, slot := range []int{data.EquipSlots + 2, data.EquipSlots + 3} {
				p.inv[slot] = w.newItem(g.Items[19625])
			}
			w.rnd = rand.New(rand.NewPCG(816, seed))
		})
		talkThrough(w, cl, id, grandma)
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
		levelMarefia(t, w, g, cl, id, template)
		var total int
		w.Do(func() {
			p := w.players[id]
			m := p.pets.Pets[0]
			if m.Alloc != want || m.Level != 79 {
				t.Error("growth changed during leveling")
			}
			s.raw = [4]int{m.Vital, m.Str, m.Tgh, m.Dex}
			for _, v := range m.Alloc {
				total += max(1, v)
			}
			total = min(150, total)
		})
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
		s.result = settleGrowthSpirit(t, w, cl, id, king, target, priorTransfers, expected)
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

// ptalk01 / ptalk06: stage travel, healing and XP, never the cap. The owner drops
// the actual reward, talks to it on the map, closes its window and picks it up.
func levelMarefia(t *testing.T, w *World, g *data.Game, cl *fakeClient, id, template int) {
	t.Helper()
	floors := []int{1000, 1400, 1200, 5542, 4000, 20301, 3300, 21201, 20105, 6000, 31901, 30703, 31201, 40}
	if template == transPetRebl2 {
		floors[0], floors[1], floors[3] = 3000, 3400, 5577
	}
	// Preserve the matched rolls across both samples, independent of dialogue RNG.
	growth := rand.New(rand.NewPCG(816, 3))
	var pet *Pet
	w.Do(func() {
		pet = w.players[id].pets.Pets[0]
		if pet == nil || pet.Level != 1 || pet.LimitLevel != 10 {
			pet = nil
		}
	})
	if pet == nil {
		t.Fatal("unexpected starting level or cap")
	}
	for i, floor := range append(floors, 0) {
		level := min(10+5*i, 79)
		w.Do(func() {
			p := w.players[id]
			prev := w.rnd
			w.rnd = growth
			defer func() { w.rnd = prev }()
			for pet.Level < level {
				if w.petGainExp(p, pet, g.Battle.NextLevelExp(pet.Level)-pet.Exp) != 1 {
					t.Errorf("stuck at %d before %d", pet.Level, level)
					return
				}
			}
			w.petsChanged(p)
			if pet.LimitLevel != level || pet.Level != level {
				t.Errorf("level %d cap %d want %d", pet.Level, pet.LimitLevel, level)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
		if level == 79 {
			break
		}
		visitGrowthStation(t, w, g, cl, id, pet, level, floor)
	}
}

// Stage arrival and clinic recovery. Unlock only through the normal pet dialogue.
func visitGrowthStation(t *testing.T, w *World, g *data.Game, cl *fakeClient, id int, pet *Pet, level, floor int) {
	t.Helper()
	x, y, d := petTalkSpot(t, g, floor)
	w.Do(func() {
		p := w.players[id]
		// BOTH2..6 can also match a wounded owner or spirit.
		p.char.HP = w.stats(p).MaxHP
		w.healPets(p)
		w.placeOnFloor(p, floor, x, y, d)
	})
	talkAtGrowthStation(t, w, cl, id, pet, level, floor, x, y, d)
}

func talkAtGrowthStation(t *testing.T, w *World, cl *fakeClient, id int, pet *Pet, level, floor, x, y, d int) {
	t.Helper()
	cl.take()
	w.PetDrop(id, 0)
	var object int
	w.Do(func() {
		for _, o := range w.groundAt(floor, x+MOVE[d][0], y+MOVE[d][1]) {
			if o.ground.pet == pet && w.players[id].visible[o.id] {
				object = o.id
			}
		}
	})
	if object == 0 {
		t.Fatalf("no visible dropped spirit at %d on %d: %s", level, floor, fmtMsgs(cl.take()))
	}
	cl.take()
	w.Talk(id, object)
	win, ok := find[*proto.NpcWindow](cl.take())
	if !ok || win.ID != object || win.Buttons != BtnOK {
		t.Fatalf("no pet dialogue at %d on %d", level, floor)
	}
	w.NpcWindowReply(id, object, win.Seq, BtnOK, "")
	w.PickUp(id, d)
	w.Do(func() {
		p := w.players[id]
		if p.pets.Pets[0] != pet || pet.Owner != p.char.ID || pet.LimitLevel != min(level+5, 79) {
			t.Errorf("failed pickup or cap at %d on %d (cap %d): %q", level, floor, pet.LimitLevel, win.Text)
		}
		if level == 65 && w.countItem(p, 19688) != 3 {
			t.Error("missing three flowers")
		}
	})
	if t.Failed() {
		t.FailNow()
	}
}

func claimGrowthSpirit(t *testing.T, w *World, db store.Store, g *data.Game, grandma *entity, template int) (store.Character, *fakeClient) {
	t.Helper()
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
	talkThrough(w, cl, id, source)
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

		m := p.pets.Pets[0]
		if m == nil || m.TempNo != template || m.Owner != c.ID || m.Alloc != [4]int{24, 25, 23, 27} || !p.eventDone(70) {
			t.Error("unexpected spirit reward")
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	return c, cl
}

// Supply pure necklaces directly. These counts are specific to the seeded
// reward and the deployed +2 definitions, not a prediction of socket draws.
func TestMarefiaFullStones(t *testing.T) {
	for name, template := range map[string]int{"first": transPetRebel, "second": transPetRebl2} {
		t.Run(name, func(t *testing.T) {
			w, db, g := setup(t)
			grandma := findNPC(t, w, "ExChangeMan", "king/event69_7")
			c, cl := claimGrowthSpirit(t, w, db, g, grandma, template)
			id := int(c.ID)
			want := [4]int{24, 25, 23, 27}
			for color, stat := range []int{2, 0, 1, 3} {
				for want[stat] < 50 {
					slot := bagSlot(w, id, g.Items[19629+color])
					if slot < data.EquipSlots {
						t.Fatal("no necklace slot")
					}
					w.ItemUse(id, slot, 1)
					want[stat] = min(50, want[stat]+2)
					w.Do(func() {
						p := w.players[id]
						if p.inv[slot] != nil || p.pets.Pets[0].Alloc != want {
							t.Errorf("necklace %d got %v want %v", 19629+color, p.pets.Pets[0].Alloc, want)
						}
					})
					if t.Failed() {
						t.FailNow()
					}
				}
			}
			levelMarefia(t, w, g, cl, id, template)
			<-w.Leave(id, cl)
			flushSaves(w)
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(row, cl)
			w.Do(func() {
				m := w.players[id].pets.Pets[0]
				if m == nil || m.TempNo != template || m.Level != 79 || m.LimitLevel != 79 || m.Owner != c.ID || m.Alloc != [4]int{50, 50, 50, 50} {
					t.Error("full spirit did not survive relog")
				}
			})

			if t.Failed() {
				t.FailNow()
			}
			prior := 0
			if template == transPetRebl2 {
				prior = 1
			}
			target := enemyPet(t, w, petEnemy(t, g, 2).ID, 100, c.ID)
			target.Alloc = [4]int{20, 22, 14, 23}
			target.Trans = prior
			target.Rank = 5
			// npc_transmigration.c caps the sum at 150, while each numerator
			// still uses 50. Ans = 79 + floor(1.5^5 * 1.3) = 88.
			// 88 * [130,138,106,142] / 466, then rolls [-2,+2,-1,+2].
			expected := [4]int{22, 28, 19, 28}
			settleGrowthSpirit(t, w, cl, id, transNPC(t, w), target, prior, expected)
			<-w.Leave(id, cl)
			flushSaves(w)
			row, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			bag := parsePets(row.Pets)
			saved := bag.Pets[1]
			if bag.Pets[0] != nil || saved == nil || saved.Owner != c.ID || saved.TempNo != target.TempNo || saved.Alloc != expected || saved.Level != 1 || saved.Trans != prior+1 {
				t.Fatal("unexpected persisted pet settlement")
			}
		})
	}
}

func settleGrowthSpirit(t *testing.T, w *World, cl *fakeClient, id int, king *entity, target *Pet, priorTransfers int, expected [4]int) [4]int {
	t.Helper()
	w.Do(func() {
		p := w.players[id]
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
	var result [4]int
	w.Do(func() {
		w.rnd = rand.New(rand.NewPCG(816, 4))
		w.answerNpcWindow(id, king.id, win.Seq, BtnYes, "")
	})
	transWin(t, cl, "宠物转生成功了")
	w.Do(func() {
		p := w.players[id]
		result = target.Alloc
		if result != expected || target.Level != 1 || target.Trans != priorTransfers+1 || p.pets.Pets[0] != nil || !p.eventNow(71) || w.hasItem(p, 19625) {
			t.Errorf("settlement %v want %v, level=%d trans=%d event71=%t", result, expected, target.Level, target.Trans, p.eventNow(71))
		}
	})
	return result
}
