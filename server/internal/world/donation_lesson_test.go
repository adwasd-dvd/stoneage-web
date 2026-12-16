package world

import (
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func donationLessonWorld(t *testing.T) (*World, *entity) {
	t.Helper()
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set game and regional data")
	}
	g, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	w, _, _ := setupWithGame(t, g)
	n := findNPC(t, w, "NPC_FreePetSkill", "freeshop05")
	if n.floor != 2000 || n.x != 72 || n.y != 38 {
		t.Fatalf("unexpected trainer %d %d %d", n.floor, n.x, n.y)
	}
	return w, n
}

// The live manual has no matching reference item. Record both entry
// points separately so a regional code is never mistaken for a global one.
func TestDonationLessonPair(t *testing.T) {
	w, n := donationLessonWorld(t)
	g := w.game
	if skill := w.cannedSkill(g.Items[26028]); skill == nil || skill.ID != 211 || skill.Func != "PETSKILL_StealMoney" {
		t.Fatal("unexpected manual")
	}
	for i, tc := range []struct {
		temp  int
		book  bool
		gold  int
		learn bool
	}{
		{725, true, 10000, true}, {725, false, 10000, true}, {1, true, 10000, true}, {1, false, 10000, false}, {725, false, 3499, false},
	} {
		t.Run(fmt.Sprintf("template%d-book%t-gold%d", tc.temp, tc.book, tc.gold), func(t *testing.T) {
			c, cl := besideNPC(t, w, w.db, fmt.Sprintf("lesson%d", i), n)
			id := int(c.ID)
			slot := givePet(t, w, id, enemyOfTemp(t, g, tc.temp), 20)
			exChar(w, id, func(e *entity) {
				w.placeOnFloor(e, n.floor, n.x-1, n.y, 6)
				e.char.Gold = tc.gold
				e.inv[53] = w.newItem(g.Items[26028])
				e.pets.Pets[slot].Skills[2] = -1
				w.itemsChanged(e)
				w.petsChanged(e)
			})
			cl.take()
			if tc.book {
				for _, choice := range []string{"-1", "2"} {
					w.ItemUse(id, 53, slot+1)
					win, ok := find[*proto.NpcWindow](cl.take())
					if !ok || win.Kind != "petskillslot" {
						t.Fatal("missing slot picker")
					}
					w.NpcWindowReply(id, 0, win.Seq, 0, choice)
					if choice == "-1" && exCount(w, id, 26028) != 1 {
						t.Fatal("cancel consumed book")
					}
					w.NpcWindowReply(id, 0, win.Seq, 0, choice)
					cl.take()
				}
			} else {
				intro, _ := exTalk(w, cl, id, n)
				if intro == nil || intro.Seq != seqFreePetSkillStart {
					t.Fatalf("intro %+v", intro)
				}
				menu, _ := exReply(w, cl, id, n, intro, BtnNext)
				if menu == nil || menu.Seq != seqFreePetSkillTeach {
					t.Fatalf("menu %+v", menu)
				}
				fields := strings.Split(menu.Text, "|")
				row := 0
				for j := 3; j+2 < len(fields); j += 3 {
					if fields[j] == "捐献" && fields[j+1] == "3500" {
						row = j / 3
						break
					}
				}
				if row == 0 {
					t.Fatal("missing donation price")
				}
				w.NpcWindowReply(id, n.id, menu.Seq, 0, fmt.Sprintf("%d|%d|3|1", row, slot+1))
				cl.take()
			}
			check := func(e *entity) {
				wantBooks, wantGold, wantSkill := 1, tc.gold, -1
				if tc.learn {
					wantSkill = 211
					if tc.book {
						wantBooks = 0
					} else {
						wantGold -= 3500
					}
				}
				if p := e.pets.Pets[slot]; p == nil || p.Skills[2] != wantSkill || e.char.Gold != wantGold || w.countItem(e, 26028) != wantBooks {
					t.Errorf("gold=%d books=%d pet=%+v", e.char.Gold, w.countItem(e, 26028), p)
				}
			}
			exChar(w, id, check)
			<-w.Leave(id, cl)
			w.Flush(5 * time.Second)
			saved, err := w.db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			w.Enter(saved, cl)
			exChar(w, id, check)
		})
	}
}

func TestDonationResidentChoice(t *testing.T) {
	w, n := donationLessonWorld(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		profile := w.aiActors.profiles[aiCompanionProfiles]
		profile.char.Level = 95
		e := w.placeAIActor(profile, 2000, n.x-1, n.y)
		profile.resident.intent.Goal = "pet"
		e.inv = &inventory{}
		e.char.Gold = 60000
		p := w.petFromEnemy(w.game.Battle.Enemies[1558])
		p.Owner = e.char.ID
		p.VariableAI = 10000
		slot := w.addPet(e, p)
		e.pets.Battle = slot
		e.inv[53] = w.newItem(w.game.Items[26028])
		if p.TempNo != 725 || p.Slot < 3 {
			t.Errorf("unexpected trainee %+v", p)
			return
		}
		p.TempNo = 1
		if w.stepResidentDonationLesson(e) {
			t.Error("wrong species")
		}
		p.TempNo = 725
		old := p.Skills
		for i := range p.Skills {
			p.Skills[i] = 1
		}
		if w.stepResidentDonationLesson(e) {
			t.Error("overwrote full bar")
		}
		p.Skills = old
		empty := slices.Index(p.Skills[:p.Slot], -1)
		if !w.stepResidentUsefulItems(e) || e.inv[53] != nil || e.char.Gold != 60000 || empty < 0 || p.Skills[empty] != 211 {
			t.Errorf("manual not preferred: skills=%v slot=%d gold=%d owner=%d npc=%v", p.Skills, p.Slot, e.char.Gold, p.Owner, n.npc.Args)
			return
		}
		if w.stepResidentDonationLesson(e) {
			t.Error("duplicate lesson")
		}
		p.Skills = old
		e.char.Gold = 3499
		if w.stepResidentDonationLesson(e) {
			t.Error("overspent")
		}
		e.char.Gold = 60000
		w.placeOnFloor(e, n.floor, n.x-2, n.y+1, 6)
		profile.resident.nextPetResourceCheck = time.Time{}
		if !w.stepResidentUsefulItems(e) || e.char.Gold != 60000 || !w.canUseFreePetSkillShop(e, n) {
			t.Errorf("did not approach trainer: %d %d gold=%d goal=%s", e.x, e.y, e.char.Gold, profile.goal)
			return
		}
		if !w.stepResidentUsefulItems(e) || e.char.Gold != 56500 || p.Skills[empty] != 211 || parsePets(profile.char.Pets).Pets[slot].Skills[empty] != 211 {
			t.Errorf("trainer did not teach: gold=%d skills=%v", e.char.Gold, p.Skills)
			return
		}
		foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 10, HP: 999999, MaxHP: 999999, Atk: 1, Def: 1, Tactics: "gu:1"}
		w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
		ft := e.fight
		if ft == nil {
			t.Error("no battle")
			return
		}
		owner, pet := ft.b.F[ft.slot], ft.b.F[ft.slot+5]
		owner.HP, pet.HP = owner.MaxHP, pet.MaxHP
		w.aiBattleCommands(e)
		if ft.petCmd == nil || ft.petCmd.Skill == nil || ft.petCmd.Skill.ID != 211 || ft.petCmd.Target != foe.Slot {
			t.Errorf("wrong battle choice: owner=%+v pet=%+v", ft.cmd, ft.petCmd)
			return
		}
		chosen := *ft.petCmd
		ft.b.Rnd = rand.New(rand.NewPCG(1, 1))
		ft.room.pvp = true
		if residentDonationSkill(e, ft, pet, foe.Slot) != nil {
			t.Error("donation selected against players")
		}
		ft.room.pvp = false
		gold := e.char.Gold
		// The native skill has a low success rate. Reuse the selected command
		// to exercise the successful settlement separately from the initial AI bid.
		for range 300 {
			if e.fight == nil || ft.pet < 0 || e.char.Gold != gold {
				break
			}
			ft.cmd = &battle.Command{Kind: battle.Guard, Target: -1}
			ft.petCmd = &chosen
			w.tryResolve(ft.room)
		}
		if e.char.Gold < gold+10 || e.char.Gold > gold+100 || e.pets.Battle != -1 {
			t.Errorf("donation did not settle: gold=%d battle=%d", e.char.Gold, e.pets.Battle)
		}
	})
}
