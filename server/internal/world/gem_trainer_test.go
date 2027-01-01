package world

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 风城的特殊技能饲育员只教克克尔系宠物镶宝石；学会后宠物能把宝石镶到精工装备上。
func TestGemTrainerTeachesInslayToKekeerFamily(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set live and reference game data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	if game.PetTrainingCode(7405, 102) != "" {
		t.Fatal("the running pack already lets 克克尔 train on 7405")
	}
	if added, err := game.RestoreGemTrainer(pack); err != nil || !added {
		t.Fatalf("restore: %v %v", added, err)
	}
	if again, err := game.RestoreGemTrainer(pack); err != nil || again {
		t.Fatalf("a second restore must change nothing: %v %v", again, err)
	}
	offer := game.SpecialTrainingSkill(7405, 572)
	if offer == nil || offer.Name != "镶宝石" || offer.Price != 3000 || game.PetTrainingCode(7405, 102) == "" ||
		game.PetTrainingCode(7400, 102) != "" {
		t.Fatalf("wrong 7405 training rules: %+v", offer)
	}

	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "gem.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()

	n := findNPC(t, w, "NPC_FreePetSkill", "freeshop03")
	if n.floor != 7405 || n.x != 16 || n.y != 16 {
		t.Fatalf("trainer at %d (%d,%d)", n.floor, n.x, n.y)
	}
	c, client := besideNPC(t, w, db, "gem trainer buyer", n)
	id := int(c.ID)
	other := givePet(t, w, id, petEnemy(t, game, 1), 20)
	kekeer := givePet(t, w, id, petEnemy(t, game, 102), 20)
	const initialGold = 10000
	w.Do(func() { w.players[id].char.Gold = initialGold })
	client.take()

	w.Talk(id, n.id)
	intro, _ := find[*proto.NpcWindow](client.take())
	if intro == nil || intro.Seq != seqFreePetSkillStart {
		t.Fatalf("wrong introduction: %+v", intro)
	}
	w.NpcWindowReply(id, n.id, intro.Seq, BtnNext, "")
	menu, _ := find[*proto.NpcWindow](client.take())
	if menu == nil || !menu.CancelOnClose || !strings.Contains(menu.Text, "|镶宝石|3000|") {
		t.Fatalf("wrong training menu: %+v", menu)
	}

	w.NpcWindowReply(id, n.id, windowWire2799(t, w, id, n.id, seqFreePetSkillTeach, menu.Seq), 0, fmt.Sprintf("1|%d|3|1", other+1))
	if msgs := fmtMsgs(client.take()); !strings.Contains(msgs, "条件不足!!") {
		t.Fatalf("a pet outside the 克克尔 family must be refused: %s", msgs)
	}
	w.NpcWindowReply(id, n.id, windowWire2799(t, w, id, n.id, seqFreePetSkillTeach, -1), 0, fmt.Sprintf("1|%d|3|1", kekeer+1))
	w.Do(func() {
		p := w.players[id]
		if p.char.Gold != initialGold-3000 || p.pets.Pets[kekeer].Skills[2] != 572 || p.pets.Pets[other].Skills[2] == 572 {
			t.Fatalf("training must charge 3000 and teach only 克克尔: gold=%d", p.char.Gold)
		}
	})
	client.take()

	bases := sortedItems(game, func(d *data.ItemDef) bool { return d.TypeCode == "INSLAY" && d.InlayCode == "" })
	ruby := game.Items[20288]
	if len(bases) == 0 || ruby == nil {
		t.Skip("data pack lacks precision equipment or rubies")
	}
	bag := data.EquipSlots
	var atk int
	w.Do(func() {
		e := w.players[id]
		e.inv[bag], e.inv[bag+1] = w.newItem(bases[0]), w.newItem(ruby)
		atk = e.inv[bag].Mods[data.ModAtk]
	})
	w.PetSkillUse(id, kekeer, 2, fmt.Sprintf("%d|%d", bag, bag+1))
	w.Do(func() {
		e := w.players[id]
		it := e.inv[bag]
		if it == nil || e.inv[bag+1] != nil || !strings.Contains(it.Inlay, ruby.TypeCode) ||
			it.Mods[data.ModAtk] != atk+ruby.Mods[data.ModAtk][0] || !strings.HasPrefix(it.Memo, "攻") {
			t.Fatalf("the trained 克克尔 must set the ruby: %+v", it)
		}
	})
	if result, ok := find[*proto.PetSkillResult](client.take()); !ok || !result.OK {
		t.Fatalf("socketing failed: %+v", result)
	}
}

// The trainer and its 镶宝石 rules are restored independently: a pack that
// already brings one of them must still get the other (#551).
func TestGemTrainerRestoresTrainerAndRulesIndependently(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set live and reference game data")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if err := game.ApplyFishingArea(pack); err != nil {
		t.Fatal(err)
	}
	if added, err := game.RestoreGemTrainer(pack); err != nil || !added {
		t.Fatalf("restore: %v %v", added, err)
	}
	isTrainer := func(n data.NPC) bool {
		return n.Floor == 7405 && n.X == 16 && n.Y == 16 && n.Function == "NPC_FreePetSkill"
	}
	trainers := func() int {
		count := 0
		for _, n := range game.NPCs[7405] {
			if isTrainer(n) {
				count++
			}
		}
		return count
	}
	teaches := func() bool {
		offer := game.SpecialTrainingSkill(7405, 572)
		return offer != nil && offer.Name == "镶宝石" && offer.Price == 3000 && game.PetTrainingCode(7405, 102) != ""
	}

	// The base pack already has the trainer, but nothing registered its rules.
	game.TrainingFloors = nil
	if teaches() {
		t.Fatal("without the rules 7405 must not teach 镶宝石")
	}
	if added, err := game.RestoreGemTrainer(pack); err != nil || !added {
		t.Fatalf("an existing trainer without rules must get the rules: %v %v", added, err)
	}
	if !teaches() || trainers() != 1 {
		t.Fatalf("rules installed %v, trainers %d (want 1)", teaches(), trainers())
	}

	// The rules are registered, but the trainer is missing.
	rules := game.TrainingFloors[7405]
	game.NPCs[7405] = slices.DeleteFunc(game.NPCs[7405], isTrainer)
	if added, err := game.RestoreGemTrainer(pack); err != nil || !added {
		t.Fatalf("existing rules without the trainer must get the trainer: %v %v", added, err)
	}
	if trainers() != 1 || game.TrainingFloors[7405] != rules || !teaches() {
		t.Fatalf("trainers %d (want 1), rules kept %v", trainers(), game.TrainingFloors[7405] == rules)
	}
	if again, err := game.RestoreGemTrainer(pack); err != nil || again {
		t.Fatalf("with both present a restore must change nothing: %v %v", again, err)
	}
}
