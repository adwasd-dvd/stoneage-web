package world

import (
	"slices"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func runLegacyHidaoOriginal(t *testing.T, g *data.Game) {
	t.Helper()
	const floor, npcX, npcY = 3400, 44, 55
	if g.Floors[floor] == nil {
		t.Fatal("verified original pack has no floor 3400")
	}
	const wine, firstKey, secondKey = 20213, 1718, 1719
	for _, no := range []int{wine, firstKey, secondKey} {
		if g.Items[no] == nil {
			t.Fatalf("pack missing item %d", no)
		}
	}
	type ledger struct {
		items, pets, now, done string
		gold                   int
		counts                 [3]int
	}
	for _, name := range []string{"not_started", "decline_offer", "condition_changed_before_ok", "full_bag_refused", "one_empty_bag_slot_settles", "settle_and_replay"} {
		t.Run(name, func(t *testing.T) {
			w, db, _ := setupWithGame(t, g)
			var n *entity
			matches := 0
			w.Do(func() {
				for _, v := range w.floors[floor] {
					if v.npc != nil && v.npc.Source == hidaoPlacement && v.x == npcX && v.y == npcY {
						n, matches = v, matches+1
					}
				}
			})
			if matches != 1 || n.npc.Type != "changeevent" || n.npc.Function != "ExChangeMan" ||
				n.npc.Arg == "" || !slices.Contains(n.npc.Args, "file:"+hidaoArgument) {
				t.Fatalf("expected one original .creata placement with resolved ExChangeMan args, found %d", matches)
			}
			// Start on a walkable adjacent tile in the loaded original map.
			// This is a dialogue fixture, not proof of natural quest access.
			x, y, found := 0, 0, false
			for _, d := range MOVE {
				nx, ny := npcX+d[0], npcY+d[1]
				if g.Tiles.Walkable(g.Floors[floor], nx, ny) {
					if _, warp := g.WarpAt(floor, nx, ny); !warp {
						x, y, found = nx, ny, true
						break
					}
				}
			}
			if !found {
				t.Fatal("no walkable, non-warp tile adjacent to the original NPC")
			}
			c := newChar(t, db, "legacyhero", floor, x, y)
			cl := &fakeClient{}
			w.Enter(c, cl)
			cl.take()
			id := int(c.ID)
			validStand := false
			exChar(w, id, func(p *entity) { validStand = p.floor == floor && p.x == x && p.y == y })
			if !validStand {
				t.Fatal("World did not place test player on the verified tile")
			}
			exChar(w, id, func(p *entity) {
				p.char.Level, p.char.Gold = 80, 1234
				for _, bit := range []int{4, 81, 126} {
					p.setEventDone(bit)
				}
				if name != "not_started" {
					p.setEventNow(133)
				}
			})
			if name == "settle_and_replay" {
				intro, _ := exTalk(w, cl, id, n)
				if intro == nil || !strings.Contains(intro.Text, "与众不同") {
					t.Fatalf("expected in-progress instructions without offerings: %+v", intro)
				}
			}
			seedOfferings := func() {
				exChar(w, id, func(p *entity) {
					for i, no := range []int{91, 94, 92} {
						p.pets.Pets[i] = &Pet{Owner: p.char.ID, TempNo: no, Level: 80, Name: "fixture", HP: 100, Vital: 1000}
					}
				})
				giveItem(w, id, wine)
				cl.take()
			}
			exChar(w, id, func(p *entity) {
				p.pets.Pets[3] = &Pet{Owner: p.char.ID, TempNo: 1, Level: 80, Name: "control", HP: 100, Vital: 1000}
			})
			seedOfferings()
			if name == "full_bag_refused" || name == "one_empty_bag_slot_settles" {
				wantFree := 0
				if name == "one_empty_bag_slot_settles" {
					wantFree = 1
				}
				filler := -1
				for no, def := range g.Items {
					if def != nil && no > 0 && no != wine && no != firstKey && no != secondKey && (filler < 0 || no < filler) {
						filler = no
					}
				}
				if filler < 0 {
					t.Fatal("pack has no unrelated filler item")
				}
				free := -1
				exChar(w, id, func(p *entity) {
					for slot := data.EquipSlots; slot < data.ItemSlots-wantFree; slot++ {
						if p.inv[slot] == nil {
							p.inv[slot] = &Item{ID: filler, Pile: 1}
						}
					}
					free = w.freeBagSlots(p)
				})
				if free != wantFree {
					t.Fatalf("bag fixture: free=%d want %d", free, wantFree)
				}
			}
			read := func() (s ledger) {
				exChar(w, id, func(p *entity) {
					s = ledger{p.inv.String(), p.pets.String(), p.char.NowEvents, p.char.EndEvents, p.char.Gold,
						[3]int{w.countItem(p, wine), w.countItem(p, firstKey), w.countItem(p, secondKey)}}
				})
				return
			}
			unchanged := func(stage string, want ledger) {
				t.Helper()
				if got := read(); got != want {
					t.Fatalf("%s changed ledger: counts=%v want=%v gold=%d want=%d pets_changed=%t items_changed=%t flags_changed=%t",
						stage, got.counts, want.counts, got.gold, want.gold, got.pets != want.pets, got.items != want.items, got.now != want.now || got.done != want.done)
				}
			}
			step := func(win *proto.NpcWindow, button int) *proto.NpcWindow {
				t.Helper()
				if win == nil || win.Buttons&button == 0 {
					t.Fatalf("expected button %d got %+v", button, win)
				}
				next, _ := exReply(w, cl, id, n, win, button)
				return next
			}
			before := read()
			if before.counts != [3]int{1, 0, 0} {
				t.Fatalf("wrong initial wine/keys: %v", before.counts)
			}
			win, _ := exTalk(w, cl, id, n)
			if name == "not_started" {
				if win == nil || !strings.Contains(win.Text, "特殊锁") || win.Buttons&(BtnYes|BtnNo) != 0 {
					t.Fatalf("unstarted event did not show gate dialog: %+v", win)
				}
				unchanged("unstarted dialog", before)
				return
			}
			win = step(win, BtnNext)
			unchanged("offer preview", before)
			if name == "decline_offer" {
				step(win, BtnNo)
				unchanged("decline", before)
				return
			}
			confirm := step(win, BtnYes)
			if confirm == nil || confirm.Buttons&BtnOK == 0 {
				t.Fatalf("expected final confirmation: %+v", confirm)
			}
			unchanged("before OK", before)
			if name == "condition_changed_before_ok" {
				// Do not change the NPC's definition; remove one required pet from the test character.
				exChar(w, id, func(p *entity) { p.pets.Pets[2] = nil })
				changed := read()
				if changed.pets == before.pets || changed.items != before.items {
					t.Fatal("condition control failed to remove just the test pet")
				}
				_, msgs := exReply(w, cl, id, n, confirm, BtnOK)
				if !strings.Contains(fmtMsgs(msgs), "重新交谈") {
					t.Fatal("missing changed-condition refusal")
				}
				unchanged("stale eligibility rejected", changed)
				exReply(w, cl, id, n, confirm, BtnOK)
				unchanged("replayed rejected confirmation", changed)
				return
			}

			if name == "full_bag_refused" {
				// If the original offer defines a failure message, require it as
				// well as an unchanged ledger. Never add or change an NPC field.
				var fullText string
				active := false
				exChar(w, id, func(p *entity) {
					if p.window == nil {
						return
					}
					_, block, _, _, ok := w.exSelect(p, n, p.window.cost)
					active = ok
					fullText, _ = data.ArgField(block, "ItemFullMsg")
				})
				if !active {
					t.Fatal("full bag control did not reach an otherwise eligible offer")
				}
				refusal := step(confirm, BtnOK)
				if fullText != "" && (refusal == nil || !strings.Contains(refusal.Text, npcText(fullText))) {
					t.Fatal("missing original ItemFullMsg after confirming with a full bag")
				}
				unchanged("full bag confirmation", before)
				exReply(w, cl, id, n, confirm, BtnOK)
				unchanged("full bag old OK", before)
				t.Log("zero free slots: wine, pets, keys, gold and event flags preserved")
				return
			}

			assertSettled := func(before, after ledger) {
				t.Helper()
				if after.counts != [3]int{0, 1, 1} || after.gold != before.gold {
					t.Fatalf("settled wine/keys/gold: %v / %d, want [0 1 1] / %d", after.counts, after.gold, before.gold)
				}
				expectedPets := parsePets(before.pets)
				for i := range 3 {
					expectedPets.Pets[i] = nil
				}
				if after.pets != expectedPets.String() {
					t.Fatal("wrong surrendered pets or unrelated pet changed")
				}
				ignoreExchangeItems := func(items string) string {
					inv := parseInventory(items)
					for i, it := range inv {
						if it != nil && (it.ID == wine || it.ID == firstKey || it.ID == secondKey) {
							inv[i] = nil
						}
					}
					return inv.String()
				}
				if ignoreExchangeItems(after.items) != ignoreExchangeItems(before.items) {
					t.Fatal("exchange changed unrelated inventory")
				}
				if hasFlag(after.done, 133) {
					t.Fatal("hand-in prematurely completed event 133")
				}
			}
			step(confirm, BtnOK)
			after := read()
			assertSettled(before, after)
			if name == "one_empty_bag_slot_settles" {
				t.Log("one free slot: surrendered wine frees the other slot; two keys granted")
				return
			}
			exReply(w, cl, id, n, confirm, BtnOK)
			unchanged("same-session old OK", after)
			<-w.Leave(id, cl)
			if !w.Flush(5 * time.Second) {
				t.Fatal("flush settlement")
			}
			row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
			if err != nil {
				t.Fatal(err)
			}
			if row.Items != after.items || row.Pets != after.pets || row.Gold != after.gold || row.NowEvents != after.now || row.EndEvents != after.done {
				t.Fatal("persisted settlement differs from World ledger")
			}
			cl = &fakeClient{}
			w.Enter(row, cl)
			cl.take()
			unchanged("after reconnect", after)
			exReply(w, cl, id, n, confirm, BtnOK)
			unchanged("old OK after reconnect", after)
			win, _ = exTalk(w, cl, id, n)
			if win == nil || !strings.Contains(win.Text, "二把钥匙") {
				t.Fatalf("expected key-holder dialog: %+v", win)
			}
			exReply(w, cl, id, n, confirm, BtnOK)
			unchanged("old OK with key-holder dialog open", after)
			// Only a seeded dialogue branch check; not a natural completion of event 133.
			exChar(w, id, func(p *entity) { p.setEventDone(133) })
			win, _ = exTalk(w, cl, id, n)
			if win == nil || !strings.Contains(win.Text, "留下来的宝藏") {
				t.Fatalf("expected completed dialogue after seeding completion flag: %+v", win)
			}

			// Restore eligibility, including all three pets and the wine. An old
			// OK now competes with a genuinely settleable, freshly opened offer.
			exChar(w, id, func(p *entity) {
				p.char.NowEvents, p.char.EndEvents = before.now, before.done
				for i, it := range p.inv {
					if it != nil && (it.ID == firstKey || it.ID == secondKey) {
						p.inv[i] = nil
					}
				}
			})
			seedOfferings()
			rearmed := read()
			if rearmed.counts != [3]int{1, 0, 0} || rearmed.pets != before.pets || rearmed.now != before.now || rearmed.done != before.done {
				t.Fatal("replay fixture did not restore all consumables and event flags")
			}
			win, _ = exTalk(w, cl, id, n)
			fresh := step(step(win, BtnNext), BtnYes)
			if fresh == nil || fresh.Buttons&BtnOK == 0 || fresh.Seq == confirm.Seq {
				t.Fatalf("missing distinct final OK on the replenished offer: %+v", fresh)
			}
			unchanged("reopened confirmation", rearmed)
			exReply(w, cl, id, n, confirm, BtnOK)
			unchanged("old OK against a rearmed offer", rearmed)
			step(fresh, BtnOK)
			second := read()
			assertSettled(rearmed, second)
			for _, stale := range []*proto.NpcWindow{confirm, fresh} {
				exReply(w, cl, id, n, stale, BtnOK)
				unchanged("replay after fresh OK", second)
			}
			t.Logf("wine/key counts %v -> %v; gold delta=%d; surrendered slots=1,2,3; persisted; old OK inert with replenished offer; fresh OK settled exactly once", before.counts, after.counts, after.gold-before.gold)
		})
	}
}
