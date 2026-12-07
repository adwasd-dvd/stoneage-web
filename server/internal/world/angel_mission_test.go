package world

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestAngelMissionAutomaticInvitation(t *testing.T) {
	w, db, game := setup(t)
	home := data.Hometowns[0]
	angel := newChar(t, db, "angel-auto", home.Floor, home.X, home.Y)
	hero := newChar(t, db, "hero-auto", home.Floor, home.X, home.Y)
	client := &fakeClient{}
	w.Enter(angel, client)
	w.Enter(hero, &fakeClient{})

	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = map[int]data.AngelMission{
			1: {ID: 1, MinLevel: 100, Required: []int{4, 81}},
			2: {ID: 2, MinLevel: 100, Required: []int{4, 82}},
		}
		w.game = &localGame
		w.Rules.AngelPlayerMin = 1
		w.Rules.AngelPlayerTime = 0
		a, h := w.players[int(angel.ID)], w.players[int(hero.ID)]
		a.char.Level, a.char.Points, a.char.EndEvents = 30, 2, "4"
		h.char.Level, h.char.EndEvents = 100, "4,81"
		now := w.now
		defer func() { w.now = now }()
		w.now = func() time.Time { return w.started.Add(59 * time.Second) }
		w.tickAngelSummons()
		if w.angelReady {
			t.Error("summons opened before the original startup delay")
		}
		w.now = func() time.Time { return w.started.Add(time.Minute) }
		w.tickAngelSummons()
		if !w.angelReady || w.angelNext.Sub(w.now()) != 100*time.Minute {
			t.Error("summons did not open with the original capped interval")
		}
	})
	w.StatUp(int(angel.ID), 0)
	m, err := db.FindAngelMission(t.Context(), angel.ID)
	if err != nil || m.ID != 0 {
		t.Fatalf("spending a point with more remaining triggered a summons: %+v, %v", m, err)
	}
	for range 32 {
		w.StatUp(int(angel.ID), 0)
		m, err = db.FindAngelMission(t.Context(), angel.ID)
		if err != nil || m.ID != 0 {
			break
		}
		w.Do(func() { w.players[int(angel.ID)].char.Points = 1 })
	}
	if err != nil || m.State != store.AngelMissionOffered || m.HeroID != hero.ID || m.Mission != 1 {
		t.Fatalf("expected the eligible hero and original mission: %+v, %v", m, err)
	}
	window, _ := find[*proto.NpcWindow](client.take())
	if window == nil || window.Seq != angelAskSeq {
		t.Fatalf("automatic summons did not open the invitation window: %+v", window)
	}
}

func TestAngelMissionConditionsUseAssignedRoleAndBoundToken(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	h := data.Hometowns[0]
	angel := newChar(t, db, "angel-condition", h.Floor, h.X, h.Y)
	hero := newChar(t, db, "hero-condition", h.Floor, h.X, h.Y)
	other := newChar(t, db, "other-condition", h.Floor, h.X, h.Y)
	for _, c := range []store.Character{angel, hero, other} {
		w.Enter(c, &fakeClient{})
	}
	offer, err := db.OfferAngelMission(t.Context(), store.AngelMission{
		AngelID: angel.ID, HeroID: hero.ID, Mission: 2, Deadline: 1200,
	}, [2]store.AngelMissionEvents{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AcceptAngelMission(t.Context(), offer.ID, angel.ID, 1000, 2000, "[]"); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = missions
		w.game = &localGame
		now := w.now
		w.now = func() time.Time { return time.Unix(1600, 0) }
		defer func() { w.now = now }()
		a, b, unrelated := w.players[int(angel.ID)], w.players[int(hero.ID)], w.players[int(other.ID)]
		slot := data.EquipSlots
		a.inv[slot] = &Item{ID: angelTokenID, AngelMissionID: offer.ID}
		b.inv[slot] = &Item{ID: heroTokenID}
		if !w.passCheck(a, "ANGEL_I_NOW=2") || !w.passCheck(b, "HERO_NOW=2") ||
			w.passCheck(a, "HERO_NOW=2") || w.passCheck(b, "HERO_I_NOW=2") {
			t.Error("conditions did not distinguish roles and unbound tokens")
		}
		b.inv[slot].AngelMissionID = offer.ID
		unrelated.inv[slot] = &Item{ID: heroTokenID, AngelMissionID: offer.ID}
		if !w.passCheck(b, "HERO_I_NOW=2") || w.passCheck(unrelated, "HERO_I_NOW=2") ||
			w.passCheck(b, "HERO_I_NOW=1") || w.passCheck(b, "HERO_I_OVER=2") {
			t.Error("bound token did not enforce role, mission and active state")
		}
		b.inv[0], b.inv[slot] = b.inv[slot], nil
		if w.passCheck(b, "HERO_I_NOW=2") {
			t.Error("original condition checks bag slots only")
		}
		b.inv[slot], b.inv[0] = b.inv[0], nil
		w.now = func() time.Time { return time.Unix(2000, 0) }
		if w.passCheck(b, "HERO_I_NOW=2") || !w.passCheck(b, "HERO_I_OUT=2") {
			t.Error("deadline did not switch NPC checks to the expired branch")
		}
	})
}

func TestAngelMissionInvitationAndTokenIssue(t *testing.T) {
	pack := os.Getenv("STONEAGE_MISSION_PACK")
	if pack == "" {
		t.Skip("set the reference mission pack and original game data")
	}
	missions, err := data.LoadAngelMissions(filepath.Join(pack, "mission.txt"))
	if err != nil {
		t.Fatal(err)
	}
	w, db, game := setup(t)
	h := data.Hometowns[0]
	angel := newChar(t, db, "angel-invite", h.Floor, h.X, h.Y)
	hero := newChar(t, db, "hero-invite", h.Floor, h.X, h.Y)
	gm := newChar(t, db, "gm-invite", h.Floor, h.X, h.Y)
	angelClient, heroClient, gmClient := &fakeClient{}, &fakeClient{}, &fakeClient{}
	w.Enter(angel, angelClient)
	w.Enter(hero, heroClient)
	w.Enter(gm, gmClient)
	id := int(angel.ID)
	w.Do(func() {
		localGame := *game
		localGame.AngelMissions = missions
		w.game = &localGame
		a, h, g := w.players[id], w.players[int(hero.ID)], w.players[int(gm.ID)]
		a.account, h.account, g.gm = "angel-account", "hero-account", true
		a.char.EndEvents, h.char.EndEvents = "4,224", "81,255"
		a.char.NowEvents, h.char.NowEvents = "15,226", "88,229"
		for slot := data.EquipSlots; slot < len(a.inv)-1; slot++ {
			a.inv[slot] = &Item{ID: 2414}
		}
	})
	gmClient.take()
	angelClient.take()
	w.GmCommand(int(gm.ID), "/angelcreate angel-account hero-account 2")
	prompt, _ := find[*proto.NpcWindow](angelClient.take())
	if prompt == nil || prompt.Seq != angelAskSeq || prompt.Buttons != BtnYesNo {
		t.Fatalf("expected the angel to get the original offer: %+v", prompt)
	}
	m, err := db.FindAngelMission(t.Context(), hero.ID)
	if err != nil || m.State != store.AngelMissionOffered || m.Mission != 2 {
		t.Fatalf("hero should share the pending assignment: %+v, %v", m, err)
	}
	a, err := db.GetCharacter(t.Context(), angel.AccountID, angel.ID)
	if err != nil || a.EndEvents != "4" || a.NowEvents != "15" {
		t.Fatalf("offering should clear the angel's reserved bank only: %+v, %v", a, err)
	}
	hc, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || hc.EndEvents != "81" || hc.NowEvents != "88" {
		t.Fatalf("offering should clear the hero's reserved bank only: %+v, %v", hc, err)
	}
	w.NpcWindowReply(id, 0, angelAskSeq, BtnYes, "")
	prompt, _ = find[*proto.NpcWindow](angelClient.take())
	if prompt == nil || prompt.Seq != angelAskSeq {
		t.Fatal("one free slot should keep the offer open")
	}
	m, err = db.FindAngelMission(t.Context(), hero.ID)
	if err != nil || m.State != store.AngelMissionOffered {
		t.Fatalf("inventory refusal should preserve pending state: %+v, %v", m, err)
	}
	w.Do(func() {
		p := w.players[id]
		p.inv[len(p.inv)-2] = nil
	})
	w.NpcWindowReply(id, 0, angelAskSeq, BtnYes, "")
	after, err := db.FindAngelMission(t.Context(), hero.ID)
	if err != nil || after.State != store.AngelMissionActive || after.ID != m.ID {
		t.Fatalf("acceptance did not activate the original offer: %+v, %v", after, err)
	}
	a, err = db.GetCharacter(t.Context(), angel.AccountID, angel.ID)
	if err != nil {
		t.Fatal(err)
	}
	bag := parseInventory(a.Items)
	if first, second := bag[len(bag)-2], bag[len(bag)-1]; first == nil || second == nil ||
		first.ID != angelTokenID || second.ID != heroTokenID || first.AngelMissionID != m.ID || second.AngelMissionID != m.ID {
		t.Fatalf("offer did not persist exactly two bound tokens: %+v, %+v", first, second)
	}
	w.NpcWindowReply(id, 0, angelAskSeq, BtnYes, "")
	heroState, err := db.GetCharacter(t.Context(), hero.AccountID, hero.ID)
	if err != nil || heroState.Items != hc.Items {
		t.Fatalf("original behavior leaves both tokens with the angel until handoff: %q, %v", heroState.Items, err)
	}
	w.Do(func() {
		if !w.passCheck(w.players[id], "ANGEL_I_NOW=2") || w.passCheck(w.players[int(hero.ID)], "HERO_I_NOW=2") {
			t.Error("original condition should recognize the angel, and await the hero token handoff")
		}
	})
	angelClient.take()
	w.ItemUse(id, len(bag)-2, 0)
	briefing, _ := find[*proto.ChatMsg](angelClient.take())
	if briefing == nil || !strings.Contains(briefing.Text, missions[2].Detail) {
		t.Fatalf("expected the angel's own token to present the assigned mission: %+v", briefing)
	}
	w.Do(func() {
		angelEntity, heroEntity := w.players[id], w.players[int(hero.ID)]
		heroEntity.x, heroEntity.y = angelEntity.x+1, angelEntity.y
	})
	w.ItemUse(id, len(bag)-1, 0)
	w.Do(func() {
		angelEntity, heroEntity := w.players[id], w.players[int(hero.ID)]
		if angelEntity.x != heroEntity.x || angelEntity.y != heroEntity.y {
			t.Error("using the counterpart's token should warp near the bound hero")
		}
		token := angelEntity.inv[len(bag)-2]
		if w.canEquip(heroEntity, token, data.SlotDeco1) == nil {
			t.Error("another player must not equip the angel's token")
		}
	})
	w.ItemMove(id, len(bag)-2, data.SlotDeco1)
	w.Do(func() {
		p := w.players[id]
		if p.inv[data.SlotDeco1] == nil || p.inv[data.SlotDeco1].ID != angelTokenID || !w.encounterBlocked(p) {
			t.Error("equipping the angel token must block encounters")
		}
	})
	w.ItemMove(id, data.SlotDeco1, len(bag)-2)

	heroID := int(hero.ID)
	w.Do(func() {
		a, b := w.players[id], w.players[heroID]
		a.dir = 5
		b.x, b.y = a.x+1, a.y
		b.fs |= fsTrade
	})
	w.Trade(id, "request", 0, 0)
	w.Trade(id, "item", len(bag)-1, 1)
	w.Trade(id, "lock", 0, 0)
	w.Trade(heroID, "lock", 0, 0)
	w.Trade(id, "ok", 0, 0)
	w.Trade(heroID, "ok", 0, 0)
	w.Do(func() {
		a, b := w.players[id], w.players[heroID]
		if !w.passCheck(b, "HERO_I_NOW=2") || !w.passCheck(a, "ANGEL_I_NOW=2") {
			t.Error("native handoff did not deliver the bound hero token")
		}
	})
}
