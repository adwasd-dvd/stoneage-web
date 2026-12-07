package world

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestProfessionTeachersUseReferenceCatalog(t *testing.T) {
	base, pack := os.Getenv("STONEAGE_TEST_DATA"), os.Getenv("STONEAGE_FISHING_AREA_TEST_DATA")
	if base == "" || pack == "" {
		t.Skip("set the original and reference data directories")
	}
	game, err := data.Load(base)
	if err != nil {
		t.Fatal(err)
	}
	if added, err := game.RestoreProfessionTeachers(pack); err != nil || added != 9 || len(game.ProfessionSkills) != 72 {
		t.Fatalf("expected 9 instructors and 72 skills: added=%d skills=%d error=%v", added, len(game.ProfessionSkills), err)
	}
	if added, err := game.RestoreProfessionTeachers(pack); err != nil || added != 0 {
		t.Fatalf("reapplying the reference should not replicate teachers: %d, %v", added, err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "profession.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	w := New(game, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); w.Run(ctx) }()
	defer func() { cancel(); <-done }()

	start := findNPC(t, w, "welfare", "file:sa70/warsk")
	advanced := findNPC(t, w, "welfare", "file:sa70/warsk2")
	hunterAdvanced := findNPC(t, w, "welfare", "file:sa70/hunsk2")
	wizardAdvanced := findNPC(t, w, "welfare", "file:sa70/wizsk2")
	hunter := findNPC(t, w, "welfare", "file:sa70/hunsk3")
	// findNPC matches substrings, so resolve the starter teacher by its training hall.
	if start.floor != 8216 {
		w.Do(func() {
			for _, n := range w.floors[8216] {
				if n.npc != nil && n.npc.Function == "welfare" {
					start = n
					break
				}
			}
		})
	}
	c, cl := besideNPC(t, w, db, "profession student", start)
	id := int(c.ID)
	w.Do(func() {
		p := w.players[id]
		p.char.Gold, p.char.ProfessionPoints = 250000, 3
	})
	place := func(n *entity) {
		w.Do(func() { w.placeOnFloor(w.players[id], n.floor, n.x+1, n.y, 2) })
		cl.take()
	}
	open := func(n *entity) *proto.NpcWindow {
		t.Helper()
		w.Talk(id, n.id)
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Seq != seqProfessionShop {
			t.Fatalf("expected a profession catalog: %+v", win)
		}
		return win
	}
	buy := func(n *entity, row, want, reply string) {
		t.Helper()
		win := open(n)
		w.NpcWindowReply(id, n.id, win.Seq, 0, row)
		confirm, ok := find[*proto.NpcWindow](cl.take())
		if !ok || !strings.Contains(confirm.Text, want) {
			t.Fatalf("expected a confirmation for %s: %+v", want, confirm)
		}
		w.NpcWindowReply(id, n.id, confirm.Seq, BtnYes, "")
		say, ok := find[*proto.ChatMsg](cl.take())
		if !ok || !strings.Contains(say.Text, reply) {
			t.Fatalf("expected %s, got %+v", reply, say)
		}
	}
	buy(start, "1", "暴击", "尚未就职")
	w.Do(func() { w.players[id].char.Profession = professionWizard })
	buy(start, "1", "暴击", "不能学")
	w.Do(func() { w.players[id].char.Profession = professionFighter })
	buy(start, "1", "暴击", "您学习了")
	buy(start, "1", "暴击", "已经学习")
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	var list []learnedProfessionSkill
	if err != nil || json.Unmarshal([]byte(saved.ProfessionSkills), &list) != nil ||
		len(list) != 1 || list[0] != (learnedProfessionSkill{ID: 22, Proficiency: 1000}) ||
		saved.ProfessionPoints != 2 || saved.Gold != 249000 {
		t.Fatalf("unexpected purchase state: skills=%q gold=%d points=%d error=%v", saved.ProfessionSkills, saved.Gold, saved.ProfessionPoints, err)
	}
	place(advanced)
	buy(advanced, "1", "双重攻击", "尚未学会连环攻击")
	w.Do(func() {
		w.players[id].char.ProfessionSkills = `[{"ID":22,"Proficiency":1000},{"ID":23,"Proficiency":7000}]`
	})
	buy(advanced, "1", "双重攻击", "转生")
	place(hunterAdvanced)
	w.Do(func() {
		p := w.players[id]
		p.char.Profession, p.char.Trans = professionHunter, 1
		p.char.ProfessionSkills = `[{"ID":56,"Proficiency":7000}]`
	})
	buy(hunterAdvanced, "2", game.ProfessionSkills[52].Name, "您学习了")
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || json.Unmarshal([]byte(saved.ProfessionSkills), &list) != nil ||
		len(list) != 2 || list[1] != (learnedProfessionSkill{ID: 52, Proficiency: 1000}) ||
		saved.Gold != 149000 || saved.ProfessionPoints != 1 {
		t.Fatalf("wrong instigation purchase: skills=%q gold=%d points=%d error=%v", saved.ProfessionSkills, saved.Gold, saved.ProfessionPoints, err)
	}
	place(wizardAdvanced)
	w.Do(func() {
		p := w.players[id]
		p.char.Profession = professionWizard
		p.char.ProfessionSkills = `[{"ID":12,"Proficiency":7000}]`
	})
	buy(wizardAdvanced, "3", game.ProfessionSkills[14].Name, "您学习了")
	flushSaves(w)
	saved, err = db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil || json.Unmarshal([]byte(saved.ProfessionSkills), &list) != nil ||
		len(list) != 2 || list[1] != (learnedProfessionSkill{ID: 14, Proficiency: 1000}) ||
		saved.Gold != 49000 || saved.ProfessionPoints != 0 {
		t.Fatalf("wrong Ice Mirror purchase: skills=%q gold=%d points=%d error=%v", saved.ProfessionSkills, saved.Gold, saved.ProfessionPoints, err)
	}
	place(hunter)
	win := open(hunter)
	if win.Buttons&BtnNext == 0 {
		t.Fatal("expected a second page for the ten-offer instructor")
	}
	w.NpcWindowReply(id, hunter.id, win.Seq, BtnNext, "")
	second, ok := find[*proto.NpcWindow](cl.take())
	if !ok || second.Buttons&BtnPrev == 0 || !strings.Contains(second.Text, game.ProfessionSkills[72].Name) {
		t.Fatalf("missing second-page offers: %+v", second)
	}
}
