package world

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestNativeAccountPetDepot(t *testing.T) {
	for _, tc := range []struct {
		name          string
		sameCharacter bool
		reborn        bool
	}{
		{name: "same character at +20", sameCharacter: true},
		{name: "other character at +21"},
		{name: "other character at +21 after rebirth", reborn: true},
	} {
		t.Run(tc.name, func(t *testing.T) { testAccountPetDepot(t, tc.sameCharacter, tc.reborn) })
	}
}

func testAccountPetDepot(t *testing.T, sameCharacter, reborn bool) {
	t.Helper()
	w, db, g := setup(t)
	n := findNPC(t, w, "PetShop", "ps_1003_12_13")
	depositor, dc := besideNPC(t, w, db, "仓库存入者", n)
	other, oc := besideNPC(t, w, db, "其他账号", n)
	ctx := t.Context()
	did := int(depositor.ID)
	var borrower store.Character
	var bid int
	bc := &fakeClient{}
	enterBorrower := func() {
		bid = int(borrower.ID)
		w.Enter(borrower, bc)
		w.Do(func() { w.placeOnFloor(w.players[bid], n.floor, n.x+1, n.y, 2) })
		bc.take()
	}
	if !sameCharacter {
		// Keep the second character online while the first deposits.
		var err error
		borrower, err = db.CreateCharacter(ctx, store.Character{AccountID: depositor.AccountID, Name: "仓库领取者",
			Floor: depositor.Floor, X: depositor.X, Y: depositor.Y, Sprite: depositor.Sprite, Level: 20, Gold: 500})
		if err != nil {
			t.Fatal(err)
		}
		if borrower.Gold != 500 {
			t.Fatal("withdrawal fee check requires a funded borrower")
		}
		enterBorrower()
	}

	expect := func(cl *fakeClient, seq int, phrase string) {
		t.Helper()
		win, _ := find[*proto.NpcWindow](cl.take())
		if win == nil || win.Seq != seq || !strings.Contains(win.Text, phrase) {
			t.Fatalf("expected window %d containing %q, received %+v", seq, phrase, win)
		}
	}
	reply := func(id, seq, btn int, sel string) { w.NpcWindowReply(id, n.id, seq, btn, sel) }
	open := func(id int, cl *fakeClient) {
		t.Helper()
		w.Talk(id, n.id)
		expect(cl, seqPetShopStart, "使用宠物仓库")
		reply(id, seqPetShopStart, 0, "4")
		expect(cl, seqPetDepotMenu, "公共仓库")
	}

	petLevel := 41
	if sameCharacter {
		petLevel = 40
	}
	slot := givePet(t, w, did, petEnemy(t, g, 1), petLevel)
	w.Do(func() {
		e := w.players[did]
		e.char.Level, e.char.Gold = 20, 1000
		e.pets.Pets[slot].FreeName = "共享宠物"
		e.pets.Battle = slot
		e.pets.Pool = []*Pet{{Name: "个人寄放"}}
	})
	open(did, dc)
	reply(did, seqPetDepotMenu, 0, "1")
	pick, _ := find[*proto.NpcWindow](dc.take())
	if pick == nil || pick.Kind != "petselect" || !pick.CancelOnClose {
		t.Fatalf("expected pet selection: %+v", pick)
	}
	reply(did, windowWire2799(t, w, did, n.id, seqPetDepotAdd, pick.Seq), 0, "1")
	expect(dc, seqPetDepotAskAdd, "130 stone")
	reply(did, seqPetDepotAskAdd, BtnYes, "")
	expect(dc, seqPetShopEnd, "希望你再度光临")
	w.Leave(did, dc)
	if !w.Flush(3 * time.Second) {
		t.Fatal("save queue did not drain")
	}
	saved, err := db.GetCharacter(ctx, depositor.AccountID, depositor.ID)
	if err != nil {
		t.Fatal(err)
	}
	bag := parsePets(saved.Pets)
	if saved.Gold != 870 || bag.Pets[slot] != nil || bag.Battle != -1 ||
		len(bag.Pool) != 1 || bag.Pool[0].Name != "个人寄放" {
		t.Fatal("deposit did not persist its fee and pet changes alongside the untouched personal pool")
	}

	raw, err := db.GetPetDepot(ctx, depositor.AccountID)
	if err != nil || !strings.Contains(raw, "共享宠物") {
		t.Fatalf("account vault did not persist the pet: %v", err)
	}
	// A stale account transaction must roll back both the account and the character write.
	bad := saved
	bad.Gold, bad.Pets = 1, ""
	if err := db.CommitPetDepot(ctx, bad, "", "[]"); !errors.Is(err, store.ErrExists) {
		t.Fatalf("stale write should fail, got %v", err)
	}
	if check, err := db.GetCharacter(ctx, saved.AccountID, saved.ID); err != nil ||
		check.Gold != saved.Gold || check.Pets != saved.Pets {
		t.Fatalf("stale write touched the character: %v", err)
	}
	if foreign, err := db.GetPetDepot(ctx, other.AccountID); err != nil || foreign != "" {
		t.Fatal("another account must not see the deposit")
	}
	open(int(other.ID), oc)
	reply(int(other.ID), seqPetDepotMenu, 0, "2")
	expect(oc, seqPetDepotGet, "请选择")

	if sameCharacter {
		borrower = saved
		enterBorrower()
	}
	w.Do(func() {
		e := w.players[bid]
		if e.char.Level != 20 || e.char.Trans != 0 || w.pickAllPets(e) {
			t.Error("expected a level 20 character without a pet level exemption")
		}
	})
	withdraw := func() {
		t.Helper()
		open(bid, bc)
		reply(bid, seqPetDepotMenu, 0, "2")
		expect(bc, seqPetDepotGet, "共享宠物")
		reply(bid, seqPetDepotGet, 0, "1")
		expect(bc, seqPetDepotAskGet, "共享宠物")
		reply(bid, seqPetDepotAskGet, BtnYes, "")
	}
	if !sameCharacter {
		withdraw()
		expect(bc, seqPetShopEnd, "无法照顾")
		w.Do(func() {
			e := w.players[bid]
			if e.char.Gold != borrower.Gold || e.pets.freeCount() != len(e.pets.Pets) {
				t.Error("refused withdrawal changed the online borrower")
			}
		})
		if !w.Flush(3 * time.Second) {
			t.Fatal("save queue did not drain after refusal")
		}
		if after, err := db.GetPetDepot(ctx, depositor.AccountID); err != nil || after != raw {
			t.Fatalf("refused withdrawal changed the shared depot: %v", err)
		}
		check, err := db.GetCharacter(ctx, borrower.AccountID, borrower.ID)
		if err != nil || check.Gold != borrower.Gold || check.Pets != borrower.Pets {
			t.Fatalf("refused withdrawal changed the saved borrower: %v", err)
		}
		if reborn {
			// The depot transaction persists only gold and pets. Load the
			// exemption from a saved character before trying again.
			w.Do(func() { w.players[bid].char.Trans = 1 })
			w.Leave(bid, bc)
			if !w.Flush(3 * time.Second) {
				t.Fatal("save queue did not drain before reentry")
			}
			borrower, err = db.GetCharacter(ctx, borrower.AccountID, borrower.ID)
			if err != nil || borrower.Trans != 1 || borrower.Level != 20 || borrower.Gold != 500 {
				t.Fatalf("expected saved reborn borrower with unchanged level and gold: %v", err)
			}
			enterBorrower()
			w.Do(func() {
				if w.pickAllPets(w.players[bid]) {
					t.Error("reborn borrower must not have a ring exemption")
				}
			})
		} else {
			giveItem(w, bid, 20130)
			w.ItemMove(bid, data.EquipSlots, data.SlotDeco1)
		}
	}
	withdraw()
	expect(bc, seqPetShopEnd, "希望你再度光临")

	saved, err = db.GetCharacter(ctx, borrower.AccountID, borrower.ID)
	if err != nil {
		t.Fatal(err)
	}
	if reborn && (saved.Trans != 1 || saved.Level != 20) {
		t.Fatalf("expected reborn level 20 borrower, got trans=%d level=%d", saved.Trans, saved.Level)
	}
	bag = parsePets(saved.Pets)
	if sameCharacter && (len(bag.Pool) != 1 || bag.Pool[0].Name != "个人寄放") {
		t.Fatal("withdrawal changed the personal pool")
	}
	pet := bag.Pets[0]
	if bag.freeCount() != len(bag.Pets)-1 || saved.Gold != borrower.Gold || pet == nil || pet.Level != petLevel || pet.FreeName != "共享宠物" {
		t.Fatal("the character must receive the same pet without a withdrawal fee")
	}
	if n := w.Panics(); n != 0 {
		t.Fatalf("world recovered %d panics during depot test", n)
	}
	if raw, err := db.GetPetDepot(ctx, depositor.AccountID); err != nil || raw != "[]" {
		t.Fatal("withdrawn pet is still present in the depot")
	}
}

func TestNativeAccountPetDepotFullAndPaged(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "PetShop", "ps_1003_12_13")
	c, client := besideNPC(t, w, db, "仓库分页", n)
	charID := int(c.ID)

	pets := make([]Pet, petDepotSlots)
	for i := range pets {
		pets[i] = Pet{Level: 1, Name: fmt.Sprintf("仓库宠物%02d", i+1)}
	}
	raw, err := json.Marshal(pets)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.CommitPetDepot(t.Context(), c, "", string(raw)); err != nil {
		t.Fatal(err)
	}
	window := func(seq int, label string) *proto.NpcWindow {
		t.Helper()
		win, _ := find[*proto.NpcWindow](client.take())
		if win == nil || win.Seq != seq || !strings.Contains(win.Text, label) {
			t.Fatalf("expected window %d with %q, got %+v", seq, label, win)
		}
		return win
	}
	w.Talk(charID, n.id)
	window(seqPetShopStart, "使用宠物仓库")
	w.NpcWindowReply(charID, n.id, seqPetShopStart, 0, "4")
	window(seqPetDepotMenu, "公共仓库")
	w.NpcWindowReply(charID, n.id, seqPetDepotMenu, 0, "1")
	window(seqPetShopEnd, "宠物仓库已满")
	w.NpcWindowReply(charID, n.id, seqPetShopEnd, BtnOK, "")
	window(seqPetShopStart, "使用宠物仓库")
	w.NpcWindowReply(charID, n.id, seqPetShopStart, 0, "4")
	window(seqPetDepotMenu, "公共仓库")
	w.NpcWindowReply(charID, n.id, seqPetDepotMenu, 0, "2")
	win := window(seqPetDepotGet, "仓库宠物01")
	if win.Buttons != BtnCancel|BtnNext || strings.Contains(win.Text, "仓库宠物06") {
		t.Fatal("the first page must show five rows and allow next only")
	}
	for i := poolPerPage; i < petDepotSlots; i += poolPerPage {
		w.NpcWindowReply(charID, n.id, seqPetDepotGet, BtnNext, "")
		win = window(seqPetDepotGet, fmt.Sprintf("仓库宠物%02d", i+1))
	}
	if win.Buttons != BtnCancel|BtnPrev || !strings.Contains(win.Text, "仓库宠物30") {
		t.Fatal("the last page must include slot 30 and allow previous only")
	}
	w.NpcWindowReply(charID, n.id, seqPetDepotGet, 0, "5")
	window(seqPetDepotAskGet, "仓库宠物30")
}
