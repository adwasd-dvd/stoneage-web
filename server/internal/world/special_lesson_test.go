package world

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func specialLessonWorld(t *testing.T) *World {
	t.Helper()
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("requires both packs")
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	if n, err := g.RestoreSpecialTrainers(pack); err != nil || n != 5 {
		t.Fatal(n, err)
	}
	w, _, _ := setupWithGame(t, g)
	return w
}

func TestSpecialLessonWindows(t *testing.T) {
	w := specialLessonWorld(t)
	for i, tc := range []struct {
		file                      string
		temp, skill, price, count int
	}{
		{"01", 304, 12, 15000, 7}, {"02", 291, 210, 3000, 1}, {"04", 957, 503, 2000, 2}, {"06", 301, 615, 10000, 8}, {"08", 768, 543, 1000, 11},
		{"05", 981, 600, 1000, 15}, {"05", 969, 595, 1000, 15}, {"05", 985, 601, 2500, 15},
		{"05", 1047, 602, 2500, 15}, {"05", 986, 603, 2500, 15}, {"05", 1048, 604, 2500, 15},
		{"05", 918, 506, 2000, 15}, {"05", 1052, 606, 3000, 15}, {"05", 725, 211, 3500, 15},
		{"05", 968, 542, 1000, 15}, {"05", 969, 580, 1000, 15}, {"05", 169, 541, 1000, 15},
		{"05", 170, 631, 20000, 15}, {"05", 1133, 830, 2000, 15},
		{"05", 1060, 612, 3000, 15},
		{"08", 1133, 830, 2000, 11}, {"06", 1178, 831, 10000, 8}, {"08", 1186, 832, 10000, 11}, {"08", 1179, 833, 10000, 11},
	} {
		n := findNPC(t, w, "NPC_FreePetSkill", "freeshop"+tc.file+".arg")
		list := w.petSkillShopList(n)
		if len(list) != tc.count {
			t.Fatal(tc, len(list))
		}
		row := 0
		for j, s := range list {
			if s.ID == tc.skill {
				row = j + 1
			}
		}
		if row == 0 {
			t.Fatal(tc)
		}
		c, cl := besideNPC(t, w, w.db, fmt.Sprintf("teach%d", i), n)
		id := int(c.ID)
		other := givePet(t, w, id, enemyOfTemp(t, w.game, 1), 20)
		student := givePet(t, w, id, enemyOfTemp(t, w.game, tc.temp), 20)
		w.Do(func() {
			p := w.players[id]
			p.char.Gold = 60000
			for _, j := range []int{student, other} {
				pet := p.pets.Pets[j]
				for k := range pet.Skills {
					pet.Skills[k] = -1
				}
			}
			if tc.file == "05" {
				// The player can deliberately replace a different skill.
				p.pets.Pets[student].Skills[0] = 1
			}
			w.petsChanged(p)
		})
		cl.take()
		w.Talk(id, n.id)
		intro, _ := find[*proto.NpcWindow](cl.take())
		if intro == nil || intro.Seq != seqFreePetSkillStart {
			t.Fatal(tc, "intro")
		}
		w.NpcWindowReply(id, n.id, intro.Seq, BtnNext, "")
		menu, _ := find[*proto.NpcWindow](cl.take())
		if menu == nil || !menu.CancelOnClose || len(strings.Split(menu.Text, "|")) != 3+3*tc.count || !strings.Contains(menu.Text, fmt.Sprintf("|%s|%d|", list[row-1].Name, tc.price)) {
			t.Fatal(tc, "menu", menu)
		}
		windowWire2799(t, w, id, n.id, seqFreePetSkillTeach, menu.Seq)
		w.NpcWindowReply(id, n.id, menu.Seq, 0, fmt.Sprintf("%d|%d|1|1", row, other+1))
		seq := windowWire2799(t, w, id, n.id, seqFreePetSkillTeach, -1)
		if seq == menu.Seq {
			t.Fatal("refusal reused the first lesson presentation")
		}
		for range 2 { // repeat the same packet, including after a successful warp
			w.NpcWindowReply(id, n.id, seq, 0, fmt.Sprintf("%d|%d|1|1", row, student+1))
		}
		<-w.Leave(id, cl)
		if !w.Flush(8 * time.Second) {
			t.Fatal("flush")
		}
		saved, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		w.Enter(saved, cl)
		w.Do(func() {
			p := w.players[id]
			if p.char.Gold != 60000-tc.price || p.pets.Pets[student].Skills[0] != tc.skill || p.pets.Pets[other].Skills[0] != -1 {
				t.Error(tc, p.char.Gold, p.pets.Pets[student].Skills)
			}
		})
		if villageControl(list[row-1]) || villageBoost(list[row-1]) || tc.skill == 612 || tc.skill == 541 || tc.skill == 542 {
			checkLearnedAttack(t, w, id, student, cl, tc.skill, list[row-1].Name)
		}
	}
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func checkLearnedAttack(t *testing.T, w *World, id, slot int, cl *fakeClient, skill int, name string) {
	t.Helper()
	cl.take()
	w.Do(func() {
		e := w.players[id]
		e.pets.Battle = slot
		e.pets.Pets[slot].VariableAI = 10000
		foe := &battle.Fighter{Slot: 10, Level: 12, HP: 2000, MaxHP: 2000, Atk: 2, Def: 5, Quick: 1, Tactics: "gu:1"}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
	})
	start, ok := find[*proto.BattleStart](cl.take())
	if !ok {
		t.Fatal("missing battle after reload")
	}
	w.BattleCommand(id, "guard", -1, -1)
	target := 10
	if skill == 612 || boostStat(skill) != 0 {
		target = start.MySlot + 5
	}
	w.BattlePetCommand(id, 0, target)
	turn, ok := find[*proto.BattleTurn](cl.take())
	if !ok {
		t.Fatal("no turn")
	}
	if stat := boostStat(skill); stat != 0 {
		seen := map[int]bool{}
		for _, ev := range turn.Events {
			if ev.Kind == string(battle.StatChange) && ev.Stat == stat && ev.StatVal > 0 {
				seen[ev.Target] = true
			}
		}
		if !seen[target] || (skill != 595) != seen[start.MySlot] || seen[10] {
			t.Fatal(skill, turn.Events)
		}
		return
	}
	for _, ev := range turn.Events {
		if skill == 580 && ev.Actor == start.MySlot+5 && ev.Skill == name && ev.Kind == string(battle.Magic) && ev.Target == 10 {
			return
		}
		if ev.Actor == start.MySlot+5 && ev.Skill == name && (skill == 612 && ev.Kind == string(battle.None) || skill != 612 && ev.Kind == string(battle.Attack) && ev.Target == target) {
			return
		}
	}
	t.Fatal("missing learned attack", name, turn.Events)
}

func TestResidentSpecialLesson(t *testing.T) {
	for _, tc := range []struct {
		file               string
		temp, skill, price int
	}{
		{"05", 918, 506, 2000}, {"05", 1052, 606, 3000}, {"05", 969, 580, 1000}, {"05", 170, 631, 20000},
		{"05", 969, 595, 1000}, {"05", 985, 601, 2500}, {"05", 986, 603, 2500}, {"05", 1048, 604, 2500},
		{"05", 169, 541, 1000}, {"05", 968, 542, 1000}, {"05", 1047, 602, 2500}, {"05", 981, 600, 1000}, {"05", 1133, 830, 2000},
		{"05", 1060, 612, 3000},
		{"04", 957, 503, 2000}, {"08", 1133, 830, 2000}, {"06", 1178, 831, 10000}, {"08", 1186, 832, 10000}, {"08", 1179, 833, 10000},
	} {
		t.Run(fmt.Sprintf("%s-%d", tc.file, tc.skill), func(t *testing.T) { testResidentLesson(t, tc.file, tc.temp, tc.skill, tc.price) })
	}
}

func testResidentLesson(t *testing.T, file string, temp, skill, price int) {
	w := specialLessonWorld(t)
	n := findNPC(t, w, "NPC_FreePetSkill", "freeshop"+file+".arg")
	en := enemyOfTemp(t, w.game, temp)
	control := villageControl(w.game.Battle.Skills[skill])
	var opponent int
	if control {
		other, _ := petOwner(t, w, w.db, "opponent", 95, 100)
		opponent = int(other.ID)
		if skill == 606 {
			j := givePet(t, w, opponent, enemyOfTemp(t, w.game, 1), 20)
			w.Do(func() { w.players[opponent].pets.Battle = j })
		}
	}
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level = 95
		e := w.placeAIActor(profile, n.floor, n.x-1, n.y)
		e.inv = &inventory{}
		profile.resident.intent.Goal = "pet"
		p := w.petFromEnemy(en)
		p.Owner = e.char.ID
		p.VariableAI = 10000
		slot := w.addPet(e, p)
		e.pets.Battle = slot
		for i := range p.Skills {
			p.Skills[i] = 1
		}
		// Mongi is eligible for both lessons. Leave only the tested skill missing.
		if skill == 580 {
			p.Skills[1] = 595
		} else if skill == 595 {
			p.Skills[1] = 580
		}
		if skill == 503 {
			// A previously learned transformation must not block another trainer.
			p.Skills[1], p.Skills[2], p.Skills[3] = 600, 541, 542
		}
		learn := w.stepResidentSpecialLesson
		if skill == 602 {
			learn = w.stepResidentHealingTrainer
		}
		e.char.Gold = 140000
		if learn(e) {
			t.Error("full bar")
		}
		p.Skills[0] = -1
		if control && skill != 580 {
			e.fs &^= fsDuel
			if learn(e) {
				t.Error("duel lesson while disabled")
			}
			e.fs |= fsDuel
		}
		if control || boostStat(skill) != 0 || skill == 600 || skill == 602 || skill == 541 || skill == 542 {
			p.Skills[2] = skill
			if learn(e) || e.char.Gold != 140000 || p.Skills[0] != -1 {
				t.Error("innate skill repurchased")
			}
			p.Skills[2] = 1
		}
		e.char.Gold = price - 1
		if learn(e) {
			t.Error("overspent")
		}
		e.char.Gold = 140000
		if !w.stepResidentUsefulItems(e) || e.char.Gold != 140000-price || p.Skills[0] != skill || learn(e) {
			t.Error("lesson", p.TempNo, p.Slot, p.Skills, e.char.Gold, profile.goal)
			return
		}
		barrier := make(chan struct{})
		w.saves <- func() { close(barrier) }
		<-barrier
		raw, err := w.db.GetKV(t.Context(), profile.key)
		var saved aiActorSave
		if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.Gold != 140000-price || parsePets(saved.Pets).Pets[slot].Skills[0] != skill {
			t.Error("save")
			return
		}
		w.rnd = rand.New(rand.NewPCG(2370, 503))
		if control {
			checkControlDuel(t, w, e, w.players[opponent], skill)
			return
		}
		foe := &battle.Fighter{Slot: 10, Level: 12, HP: 2000, MaxHP: 2000, Atk: 2, Def: 5, Quick: 1, Tactics: "gu:1"}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil || ft.b.F[ft.slot+5] == nil {
			t.Error("battle")
			return
		}
		player, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		player.HP, player.MaxHP, player.Def = 800, 800, 300
		pet.HP, pet.MaxHP, pet.Atk, pet.FixAtk, pet.Def, pet.Quick = 60, 100, 250, 250, 150, 100
		if skill == 541 || skill == 542 {
			pet.HP, pet.MaxHP, pet.FixDef, pet.FixQuick = 500, 500, 150, 100
			foe.Quick, foe.FixQuick = 119, 119
		}
		if skill == 600 {
			pet.HP, pet.MaxHP, pet.FixDef = 500, 500, 150
			foe.HP, foe.MaxHP = 50000, 50000
		}
		if skill == 612 {
			pet.HP = pet.MaxHP
			pet.Attr, foe.Attr = [4]int{0, 0, 100}, [4]int{0, 100}
			foe.HP, foe.MaxHP = 10000, 10000
		}
		if boostStat(skill) != 0 {
			player.HP, player.MaxHP, player.FixDef = 3000, 3000, 300
			pet.HP, pet.MaxHP, pet.Def, pet.FixDef, pet.FixQuick = 1000, 1000, 300, 300, 100
			pet.Atk, pet.FixAtk = 35, 35
			foe.HP, foe.MaxHP, foe.Quick, foe.FixQuick = 50000, 50000, 119, 119
			if skill == 601 || skill == 595 {
				foe.Atk, foe.FixAtk = 260, 260
			}
			if skill == 595 {
				// At 260 attack the expected hit is below a tenth of HP.
				if worthwhileVillageBoost(ft, pet, foe, pet.Skills[0]) {
					t.Error("negligible dodge benefit")
				}
				foe.Atk, foe.FixAtk = 330, 330
			}
		}
		w.aiBattleCommands(e)
		if ft.petCmd == nil || ft.petCmd.Skill == nil || ft.petCmd.Skill.ID != skill {
			t.Errorf("lesson command %+v %+v", ft.cmd, ft.petCmd)
			return
		}
		if skill == 541 || skill == 542 {
			ft.cmd.Kind = battle.Capture
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("capture")
			}
			ft.cmd.Kind = battle.Attack
			pet.HP = 100
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("low HP")
			}
			pet.HP = 500
			foe.Atk = 500
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("incoming damage")
			}
			foe.Atk = 2
			if skill == 542 {
				foe.Quick = 80
				if residentFieldAttack(e, ft, pet, 10) != nil {
					t.Error("already faster")
				}
				foe.Quick = 119
			}
		}
		if boostStat(skill) != 0 {
			if ft.petCmd.Target != pet.Slot {
				t.Error("boost target", ft.petCmd)
			}
			ft.cmd.Kind = battle.Capture
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("boost while capturing")
			}
			ft.cmd.Kind = battle.Attack
			foe.HP = 1
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("wasted turn")
			}
			foe.HP = foe.MaxHP
		}
		before := ft.b.EstimateNormalHit(pet, foe)
		if skill == 612 {
			if ft.petCmd.Target != pet.Slot {
				t.Error("must target self")
			}
			foe.HP = 1
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("finishing hit")
			}
			foe.HP = foe.MaxHP
			pet.Attr = [4]int{100}
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("already counters")
			}
			pet.Attr = [4]int{0, 0, 100}
			ft.cmd.Kind = battle.Capture
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("capture")
			}
			ft.cmd.Kind = battle.Attack
		}
		events := ft.b.Resolve(map[int]battle.Command{ft.slot: *ft.cmd, pet.Slot: *ft.petCmd})
		if stat := boostStat(skill); stat != 0 {
			seen := map[int]bool{}
			for _, ev := range events {
				if ev.Kind == battle.StatChange && ev.Stat == stat && ev.StatVal > 0 {
					seen[ev.Target] = true
				}
			}
			if !seen[pet.Slot] || (skill != 595) != seen[player.Slot] || seen[10] || residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("boost recipient or repeated cast", skill, events)
			}
			return
		}
		if skill == 612 {
			if after := ft.b.EstimateNormalHit(pet, foe); after <= before || residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("property", before, after, events)
			}
			return
		}
		if skill == 602 {
			if pet.HP <= 60 {
				t.Error("no healing", events)
			}
			return
		}
		if skill == 600 {
			if !pet.WolfForm() || ft.petCmd.Target != pet.Slot {
				t.Error("wolf", events)
			}
			return
		}
		if skill != 503 {
			hits := 0
			for _, ev := range events {
				if ev.Actor == pet.Slot && ev.Kind == battle.Attack {
					hits++
				}
			}
			if foe.HP >= 2000 || hits == 0 || skill == 541 && (hits < 3 || hits > 10) || skill == 542 && hits != 1 || skill == 830 && (hits < 3 || hits > 5 && hits != 8) || (skill == 831 || skill == 833) && hits != 4 || skill == 832 && hits != 1 {
				t.Error("skill attack", skill, hits, foe.HP)
			}
			foe.HP = foe.MaxHP / 2
			if residentFieldAttack(e, ft, pet, 10) != nil {
				t.Error("low HP target")
			}
			return
		}
		if pet.HP <= 60 {
			t.Error("drain did not restore HP", pet.HP)
		}
		pet.HP = 60
		if residentFieldAttack(e, ft, pet, 10) != pet.Skills[0] {
			t.Error("drain")
		}
		pet.HP = 100
		// At full HP, a second known physical attack can take over from drain.
		if got := residentFieldAttack(e, ft, pet, 10); got == nil || got.ID != 541 {
			t.Error("full HP alternative", got)
		}
		pet.Skills[2], pet.Skills[3] = nil, nil
		if residentFieldAttack(e, ft, pet, 10) != nil {
			t.Error("full HP")
		}
		pet.HP = 60
		ft.cmd.Kind = battle.Capture
		if residentFieldAttack(e, ft, pet, 10) != nil {
			t.Error("capture")
		}
	})
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestSpecialLessonManorDoors(t *testing.T) {
	w := specialLessonWorld(t)
	for i, tc := range []struct {
		key           string
		ticket, floor int
	}{{"wpm3_2", 19003, 3036}, {"wpm3_2", 19332, 3036}, {"wpm4_2", 19004, 4035}, {"wpm4_2", 19333, 4035}} {
		gate := findNPC(t, w, "WarpMan", "family/npc/"+tc.key)
		c, cl := besideNPC(t, w, w.db, fmt.Sprintf("door%d", i), gate)
		id := int(c.ID)
		talkThrough(w, cl, id, gate)
		w.Do(func() {
			e := w.players[id]
			if e.floor != gate.floor {
				t.Error("entered without ticket")
			}
			w.addItem(e.inv, w.newItem(w.game.Items[tc.ticket]))
		})
		talkThrough(w, cl, id, gate)
		w.Do(func() {
			e := w.players[id]
			if e.floor != tc.floor || w.hasItem(e, tc.ticket) {
				t.Error("pass", tc, e.floor)
				return
			}
			for _, n := range w.floors[e.floor] {
				if n.npc == nil || !n.npc.IsSpecialTrainer() {
					continue
				}
				path := w.findAIResidentPath(e, e.x, e.y, specialLessonGoal(n), 0, true)
				for _, dir := range path {
					e.stepTokens = StepBurst
					w.movePlayer(e, e.x, e.y, dir)
				}
				w.face(e, n)
				w.talkNPC(e, n)
				if chebyshev(e, n) != 2 || e.window == nil || e.window.seq != seqFreePetSkillStart {
					t.Error("trainer inaccessible", tc, e.x, e.y)
				}
				return
			}
			t.Error("no trainer")
		})
		<-w.Leave(id, cl)
	}
	if w.Panics() != 0 {
		t.Fatal("panic")
	}
}

func TestVillageSkillInnate(t *testing.T) {
	w := specialLessonWorld(t)
	n := findNPC(t, w, "NPC_FreePetSkill", "freeshop05.arg")
	c, cl := besideNPC(t, w, w.db, "native-water", n)
	id := int(c.ID)
	slot := givePet(t, w, id, enemyOfTemp(t, w.game, 1047), 20)
	w.Do(func() {
		p := w.players[id]
		p.char.Gold = 40000
		pet := p.pets.Pets[slot]
		if pet.Slot < 4 || pet.Skills[2] != 602 || pet.Skills[3] != -1 {
			t.Error("native water pet", pet.Skills)
			return
		}
		before := pet.Skills
		for _, k := range []int{3, 4} {
			if w.buyFreePetSkill(p, n, fmt.Sprintf("4|%d|%d|2500", slot+1, k)) || p.char.Gold != 40000 || pet.Skills != before {
				t.Error("already known", k, p.char.Gold, pet.Skills)
			}
		}
	})
	<-w.Leave(id, cl)
	if !w.Flush(8 * time.Second) {
		t.Fatal("flush")
	}
	saved, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	w.Do(func() {
		p := w.players[id]
		pet := p.pets.Pets[slot]
		if p.char.Gold != 40000 || pet.Skills[2] != 602 || pet.Skills[3] != -1 {
			t.Error("reload", p.char.Gold, pet.Skills)
		}
		// A missing technique still requires an available pet and an unlocked slot.
		pet.Skills[2] = -1
		pet.Slot = 3
		for _, tc := range []struct {
			guard      bool
			commission int64
			field      int
		}{{true, 0, 3}, {false, 1, 3}, {false, 0, 4}} {
			pet.Guard, pet.CommissionID = tc.guard, tc.commission
			if w.buyFreePetSkill(p, n, fmt.Sprintf("4|%d|%d|2500", slot+1, tc.field)) || p.char.Gold != 40000 || pet.Skills[tc.field-1] != -1 {
				t.Error("invalid lesson", tc)
			}
		}
	})
}

func TestVillagePhysicalGuide(t *testing.T) {
	checkNearbyGuide(t, "疾速攻击怎么学？", "狂暴攻击怎么用？")
	var brain AIActorBrain
	for q, want := range map[string]string{"疾速攻击": "艾迪希洛", "狂暴攻击": "35%"} {
		hits := brain.QueryGuide(q)
		if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, want) || len([]rune(hits[0].Excerpt)) > MaxChatRunes {
			t.Error(q, hits)
		}
	}
}

func boostStat(id int) int { return map[int]int{595: 37, 601: 39, 603: 38, 604: 40}[id] }

func TestVillageBoostGuide(t *testing.T) {
	checkNearbyGuide(t, "闪避术怎么学？", "大地铠甲怎么用", "火焰威能怎么学", "风之吹息怎么用？")
	var brain AIActorBrain
	for q, want := range map[string]string{"闪避术": "蒙奇", "大地铠甲": "赫拉克勒斯", "火焰威能": "翟贝里恩", "风之吹息": "缪那"} {
		hits := brain.QueryGuide(q)
		if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, want) || len([]rune(hits[0].Excerpt)) > MaxChatRunes {
			t.Error(q, hits)
		}
	}
}

func checkControlDuel(t *testing.T, w *World, e, other *entity, skill int) {
	t.Helper()
	if !w.startDuel(e, other) {
		t.Error("duel")
		return
	}
	ft := e.fight
	pet := ft.b.F[ft.slot+5]
	if !pet.Alive() {
		t.Error("battle pet")
		return
	}
	player, foe := ft.b.F[0], ft.b.F[10]
	player.Atk, player.FixAtk = 30, 30
	foe.HP, foe.MaxHP, foe.MP = 50000, 50000, 101
	pet.HP, pet.MaxHP, pet.Atk, pet.FixAtk, pet.FixDef = 3000, 3000, 200, 200, 100
	target := 10
	if skill == 606 {
		target = 15
		enemy := ft.b.F[target]
		if !enemy.Alive() {
			t.Error("enemy pet")
			return
		}
		enemy.HP, enemy.MaxHP, enemy.Atk = 10000, 10000, 20
	}
	if skill == 631 {
		foe.Ride = &battle.Mount{HP: 500, MaxHP: 500}
	}
	w.aiBattleCommands(e)
	if ft.petCmd == nil || ft.petCmd.Target != target || ft.petCmd.Skill == nil || ft.petCmd.Skill.ID != skill {
		t.Error("duel skill", skill, ft.cmd, ft.petCmd)
		return
	}
	ft.cmd.Kind = battle.Capture
	if residentDuelControl(e, ft, pet, target) != nil {
		t.Error("capture")
	}
	ft.cmd.Kind = battle.Attack
	foe.MP, foe.Ride = 0, nil
	if skill == 606 {
		ft.b.F[target].Atk = 2000
	}
	if residentDuelControl(e, ft, pet, target) != nil {
		t.Error("no benefit", skill)
	}
}

func TestControlGuide(t *testing.T) {
	checkNearbyGuide(t, "MP攻击怎么用？", "怯战怎么用", "沉默怎么学", "乌力化怎么学")
	var brain AIActorBrain
	for q, want := range map[string]string{"MP攻击": "凯恩", "怯战": "捕捉", "沉默": "宠物免疫", "乌力化": "60秒"} {
		hits := brain.QueryGuide(q)
		if len(hits) != 1 || !strings.Contains(hits[0].Excerpt, want) || len([]rune(hits[0].Excerpt)) > MaxChatRunes {
			t.Error(q, hits)
		}
	}
}

func TestControlWild(t *testing.T) {
	w := specialLessonWorld(t)
	e := &entity{aiActor: &aiActorProfile{resident: &aiResident{}}}
	b := battle.New(rand.New(rand.NewPCG(2437, 580)))
	ft := &fight{b: b, room: &battleRoom{b: b, members: []*entity{e}}, cmd: &battle.Command{Kind: battle.Attack, Target: 10}}
	b.Add(&battle.Fighter{Player: true, Slot: 0, HP: 500, Atk: 20})
	pet := &battle.Fighter{Pet: true, Slot: 5, HP: 500, MaxHP: 500, Atk: 50}
	foe := &battle.Fighter{Slot: 10, HP: 5000, MaxHP: 5000, Tactics: "at:1|wa:0;0;0"}
	b.Add(pet)
	b.Add(foe)
	for i, id := range []int{506, 606, 631, 580} {
		pet.Skills[i] = w.game.Battle.Skills[id]
	}
	foe.Skills[0] = pet.Skills[3]
	if residentFieldAttack(e, ft, pet, 10) != nil {
		t.Fatal("non-caster")
	}
	foe.Tactics = "at:1|wa:3;0;0"
	if s := residentFieldAttack(e, ft, pet, 10); s == nil || s.ID != 580 {
		t.Fatal("caster", s)
	}
	foe.Resist[battle.StNocast] = 100
	if residentFieldAttack(e, ft, pet, 10) != nil {
		t.Fatal("immune")
	}
	foe.Resist[battle.StNocast] = 0
	ft.cmd.Kind = battle.Capture
	if residentFieldAttack(e, ft, pet, 10) != nil {
		t.Fatal("capture")
	}
}
