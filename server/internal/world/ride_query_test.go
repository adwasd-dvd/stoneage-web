package world

import (
	"fmt"
	"log/slog"
	"time"

	"strings"
	"testing"

	"sa/server/internal/proto"
)

// Read the same paged windows that the field client receives.
func rideQueryList(t *testing.T, w *World, id int, cl *fakeClient) string {
	t.Helper()
	cl.take()
	w.RideQuery(id)
	var rows []string
	for {
		win, ok := find[*proto.NpcWindow](cl.take())
		if !ok || win.Kind != "widemessage" || win.ID != 0 || win.Buttons&BtnOK == 0 {
			t.Fatal("missing ride query page")
		}
		lines := strings.Split(win.Text, "\n")
		if len(lines) > 17 || len(lines) < 4 {
			t.Fatal("page height", len(lines))
		}
		for _, line := range lines {
			width := 0
			for _, ch := range line {
				width++
				if ch > 255 {
					width++
				}
			}
			if width > 58 {
				t.Fatal("wrapped row", line)
			}
		}
		for _, line := range lines[3:] {
			i := len(rows)
			r := w.rideRoster
			if i >= len(r) || !strings.HasPrefix(line, fmt.Sprintf("%d  ", r[i].Sprite)) || !strings.HasSuffix(line, "  "+r[i].Name) {
				t.Fatalf("entry %d: %s", i, line)
			}
			rows = append(rows, line)
		}
		if win.Buttons&BtnNext == 0 {
			w.NpcWindowReply(id, 0, win.Seq, BtnOK, "")
			break
		}
		w.NpcWindowReply(id, 0, win.Seq, BtnNext, "")
		w.NpcWindowReply(id, 0, win.Seq, BtnOK, "") // late reply must not close the next page
	}
	if len(rows) != len(w.rideRoster) {
		t.Fatal("incomplete list", len(rows))
	}
	return strings.Join(rows, "\n")
}

func TestRideQuery(t *testing.T) {
	w, db, g := setup(t)
	c, cl := petOwner(t, w, db, "ridequery", 20, 100)
	id := int(c.ID)
	if got := rideQueryList(t, w, id, cl); !strings.Contains(got, "100374  无资格") || strings.Contains(got, "随身") {
		t.Fatal("initial list", got)
	}
	slot := givePet(t, w, id, petByTemp(t, g, 304), 1)
	w.Do(func() {
		p := w.players[id]
		p.pets.Pets[slot].Level = 100
		p.pets.Licence[0] |= 1
		w.petsChanged(p)
		w.save(p)
	})
	if got := rideQueryList(t, w, id, cl); !strings.Contains(got, "100374  有资格  随身") {
		t.Fatal("licensed pet", got)
	}
	w.PetRide(id, slot)
	w.Do(func() {
		if p := w.players[id]; p.pets.Ride >= 0 || p.window != nil {
			t.Error("query bypassed level check or left modal open")
		}
	})
	<-w.Leave(id, cl)
	flushSaves(w)
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(saved, cl)
	if !strings.Contains(rideQueryList(t, w, id, cl), "100374  有资格  随身") {
		t.Fatal("licence after rejoin")
	}
	w.RideQuery(id)
	first, _ := find[*proto.NpcWindow](cl.take())
	if first == nil || first.Buttons&BtnNext == 0 {
		t.Fatal("first")
	}
	w.NpcWindowReply(id, 0, first.Seq, BtnNext, "")
	second, _ := find[*proto.NpcWindow](cl.take())
	if second == nil || second.Buttons&BtnPrev == 0 {
		t.Fatal("second")
	}
	w.NpcWindowReply(id, 0, second.Seq, BtnPrev, "")
	back, _ := find[*proto.NpcWindow](cl.take())
	if back == nil || back.Text != first.Text || back.Seq == first.Seq {
		t.Fatal("back")
	}
	if len(w.rideRoster) < len(g.Ride.RidePets) {
		t.Fatal("missing base rows")
	}
	for i, sprite := range g.Ride.RidePets {
		if w.rideRoster[i].Sprite != sprite || w.rideRoster[i].Name != g.Ride.PetNames[i] {
			t.Fatal("Lua order", i)
		}
	}
	t.Logf("roster=%d", len(w.rideRoster))
}

func TestResidentRideQueryLicence(t *testing.T) {
	w, db, g := setup(t)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.EnableAIResidentExpeditions()
		w.aiActors.nextTick = w.now().Add(time.Hour)
		e := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 200, 432, 630)
		e.char.Sprite = 100000
		e.char.Level = 100
		e.pets = &petBag{Battle: -1, Ride: -1}
		e.inv = &inventory{}
		const sprite = 105956
		w.addItem(e.inv, w.newItem(g.Items[25035]))
		if w.useResidentRideLicence(e) {
			t.Error("used certificate without corresponding pet")
		}
		p := &Pet{Sprite: sprite, Name: "沙漠之牛", Level: 1, HP: 100, VariableAI: 10000}
		w.addPet(e, p)
		if w.mountSprite(e, sprite) != 0 || !w.stepResidentPetCare(e) || w.mountSprite(e, sprite) != 105957 || w.countItem(e, 25035) != 0 {
			t.Error("resident did not learn matching licence")
		}
		w.removeAIActor(e.aiActor)
	})
	if t.Failed() {
		return
	}
	flushSaves(w)
	next := New(g, db, slog.Default(), 1)
	defer close(next.saves)
	defer next.Flush(8 * time.Second)
	if err := next.LoadAIActors(t.Context(), 1, 1); err != nil {
		t.Fatal(err)
	}
	profile := next.aiActors.profiles[aiCompanionProfiles]
	e := next.placeAIActor(profile, profile.char.Floor, profile.char.X, profile.char.Y)
	if e == nil || next.mountSprite(e, 105956) != 105957 || next.countItem(e, 25035) != 0 {
		t.Fatal("resident licence after relog")
	}
}
