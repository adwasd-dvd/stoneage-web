package world

import (
	"testing"
	"time"
)

// Exercise the original nearby keywords and NPC windows. Positions and the
// four crafting materials are supplied, but no branch flags or quest items.
func TestLoveBracelets(t *testing.T) {
	for _, route := range []string{"power", "heart"} {
		t.Run(route, func(t *testing.T) {
			w, db := setupQuestChains(t)
			npc := func(name string) *entity { return findNPC(t, w, "ExChangeMan", "love/love-"+name) }
			k, l, m, c, letter := npc("kurs"), npc("lina"), npc("matt"), npc("carmeier"), npc("letter")
			char, cl := besideNPC(t, w, db, route, k)
			id := int(char.ID)
			w.Do(func() { e := w.players[id]; e.char.Level = 100; e.setEventDone(81) })
			step := func(n *entity, key string, now, done, item int) {
				t.Helper()
				if key == "" {
					talkThrough(w, cl, id, n)
				} else {
					moveBeside(w, cl, id, n)
					w.Do(func() { w.players[id].chatAt = time.Time{} })
					w.Chat(id, "near", key, 0, 3)
					answerWindows(w, cl, id, n, cl.take())
				}
				w.Do(func() {
					e := w.players[id]
					if now != 0 && !e.eventNow(now) || done != 0 && !e.eventDone(done) || item != 0 && !w.hasItem(e, item) {
						t.Errorf("%s %q expected active=%d done=%d item=%d", n.name, key, now, done, item)
					}
				})
				if t.Failed() {
					t.FailNow()
				}
			}
			step(k, "", 92, 0, 0)
			step(l, "喀尔斯", 92, 0, 20134)
			step(k, "莉娜", 0, 92, 0)
			if route == "power" {
				step(l, "卡蜜儿", 93, 0, 0)
				step(k, "花贝项炼", 93, 0, 20135)
			} else {
				step(m, "卡蜜儿", 94, 0, 0)
				step(l, "卡蜜儿", 95, 0, 20135)
			}
			materials := []int{11899, 11881, 11903, 13085}
			for _, num := range materials {
				giveItem(w, id, num)
			}
			reward, other, flag, final := 20142, 20145, 107, c
			if route == "power" {
				step(k, "", 93, 0, 20136)
				step(m, "卡蜜儿", 90, 0, 20136)
				step(k, "", 90, 93, 20137)
				step(c, "", 0, 90, 20138)
				step(k, "", 0, 90, 20139)
				step(c, "", 91, 0, 20141)
				step(m, "", 0, 91, 0)
			} else {
				step(l, "", 0, 95, 20136)
				step(letter, "", 96, 0, 20136)
				step(c, "", 0, 96, 20143)
				step(k, "", 0, 94, 20144)
				step(l, "", 97, 0, 20146)
				reward, other, flag, final = 20145, 20142, 97, k
			}
			step(final, "", 0, flag, reward)
			<-w.Leave(id, cl)
			if !w.Flush(8 * time.Second) {
				t.Fatal("flush")
			}
			saved, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
			if err != nil {
				t.Fatal(err)
			}
			cl = &fakeClient{}
			w.Enter(saved, cl)
			w.Do(func() {
				e := w.players[id]
				if !e.eventDone(flag) || !w.hasItem(e, reward) {
					t.Error("lost reward on login")
				}
				for _, num := range append(materials, 20135, 20136, 20137, 20138, 20139, 20140, 20141, 20143, 20144, 20146, other) {
					if w.hasItem(e, num) {
						t.Errorf("unexpected item %d", num)
					}
				}
			})
			step(final, "", 0, flag, reward)
			w.Do(func() {
				if count := w.countItem(w.players[id], reward); count != 1 {
					t.Errorf("after repeat got %d bracelets", count)
				}
			})
		})
	}
}
