package world

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestFishingAreaSpecialPetTraining(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set the original and fishing-area data directories")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "training.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.Default(), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()

	offer := game.SpecialTrainingSkill(2000, 602)
	if offer == nil || offer.Name != "水灵滋润" || offer.Price != 2500 || offer.TrainingCode == "" ||
		offer.Option != game.Battle.Skills[602].Option || game.SpecialTrainingSkill(2000, 650) != nil {
		t.Fatalf("wrong regional training offer: %+v", offer)
	}
	n := findNPC(t, w, "NPC_FreePetSkill", "freeshop05")
	c, client := besideNPC(t, w, db, "special trainer buyer", n)
	id := int(c.ID)
	slot := givePet(t, w, id, petEnemy(t, game, 1), 20)
	const initialGold = 10000
	w.Do(func() { w.players[id].char.Gold = initialGold })
	client.take()

	w.Chat(id, "near", "想学特殊技能", 0, 1)
	intro, _ := find[*proto.NpcWindow](client.take())
	if intro == nil || intro.Seq != seqFreePetSkillStart || intro.Buttons != BtnNext {
		t.Fatalf("wrong training introduction: %+v", intro)
	}
	w.NpcWindowReply(id, n.id, intro.Seq, BtnNext, "")
	window, _ := find[*proto.NpcWindow](client.take())
	if window == nil || !window.CancelOnClose {
		t.Fatalf("wrong training menu: %+v", window)
	}
	windowWire2799(t, w, id, n.id, seqFreePetSkillTeach, window.Seq)
	fields := strings.Split(window.Text, "|")
	row := 0
	for i := 3; i+2 < len(fields); i += 3 {
		if fields[i] == offer.Name && fields[i+1] == "2500" {
			row = (i-3)/3 + 1
			break
		}
	}
	if row == 0 {
		t.Fatalf("training menu missed regional price: %s", window.Text)
	}
	purchase := fmt.Sprintf("%d|%d|2|1", row, slot+1)
	w.NpcWindowReply(id, n.id, window.Seq, 0, purchase)
	refused := false
	for _, msg := range client.take() {
		if chat, ok := msg.(*proto.ChatMsg); ok && chat.Text == "条件不足!!" {
			refused = true
		}
	}
	if !refused {
		t.Fatal("an incompatible pet should get the original training refusal")
	}
	w.Do(func() {
		p := w.players[id]
		pet := p.pets.Pets[slot]
		if p.char.Gold != initialGold || pet.Skills[1] == 602 {
			t.Error("special training accepted an incompatible pet species")
		}
		for _, tc := range []struct{ temp, skill int }{{1132, 600}, {1132, 541}, {1280, 602}} {
			pet.TempNo = tc.temp
			s := game.SpecialTrainingSkill(n.floor, tc.skill)
			if s == nil || w.canLearnSpecialPetSkill(pet, n, s) {
				t.Errorf("village species mismatch: %+v", tc)
			}
		}
		pet.TempNo = 1047
		pet.Skills[0] = 0
		gated := *offer
		gated.TrainingCondition = "FREE:LV>20|SK=0"
		if w.canLearnSpecialPetSkill(pet, n, &gated) {
			t.Error("level gate should be strict")
		}
		pet.Level = 21
		if !w.canLearnSpecialPetSkill(pet, n, &gated) {
			t.Error("qualified pet with the prior skill should pass")
		}
		pet.Skills[0] = -1
		if w.canLearnSpecialPetSkill(pet, n, &gated) {
			t.Error("the prior skill is required")
		}
	})
	w.NpcWindowReply(id, n.id, intro.Seq, BtnNext, purchase)
	w.Do(func() {
		if w.players[id].char.Gold != initialGold {
			t.Error("a stale introduction packet should not purchase a skill")
		}
	})
	w.NpcWindowReply(id, n.id, window.Seq, 0, purchase)
	w.Do(func() {
		p := w.players[id]
		if p.char.Gold != initialGold-2500 || p.pets.Pets[slot].Skills[1] != 602 {
			t.Errorf("training did not charge the regional price and teach the registered skill: gold=%d, pet=%+v", p.char.Gold, p.pets.Pets[slot])
		}
	})
	if !w.Flush(2 * time.Second) {
		t.Fatal("world failed to flush the training purchase")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || saved.Gold != initialGold-2500 {
		t.Fatalf("training fee was not saved: %d, %v", saved.Gold, err)
	}
	if pet := parsePets(saved.Pets).Pets[slot]; pet == nil || pet.Skills[1] != 602 {
		t.Fatal("the learned skill was not saved")
	}
}
