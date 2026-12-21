package world

import (
	"encoding/json"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func TestBattleGoldSettlement(t *testing.T) {
	for _, tc := range []struct {
		name       string
		reward     int
		trans      int
		before     int
		want       int
		wantCapped int
		pvp        bool
		duelPoints bool
		escaped    bool
		knockedOut bool
	}{
		{name: "win without XP and with battle pet", reward: 100, before: 900, want: 1000},
		{name: "purse cap", reward: 35, trans: 2, before: 4_999_990, want: 5_000_000, wantCapped: 25},
		{name: "full purse", reward: 35, trans: 2, before: 5_000_000, want: 5_000_000, wantCapped: 35},
		{name: "disabled", before: 900, want: 900},
		{name: "escaped", reward: 35, before: 900, want: 900, escaped: true},
		{name: "knocked out", reward: 35, before: 900, want: 900, knockedOut: true},
		{name: "PvP", reward: 35, before: 900, want: 900, pvp: true},
		{name: "duel points enemy", reward: 35, before: 900, want: 900, duelPoints: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, db, _ := setup(t)
			h := data.Hometowns[0]
			char := newChar(t, db, "fighter", h.Floor, h.X, h.Y)
			cl := &fakeClient{}
			w.Enter(char, cl)
			cl.take()
			w.Do(func() {
				w.Rules.BattleGold = tc.reward
				e := w.players[int(char.ID)]
				e.char.Gold, e.char.Trans, e.char.HP = tc.before, tc.trans, -1
				e.pets.Battle = 0
				e.pets.Pets[0] = &Pet{Name: "战宠", HP: 20, Level: 1, Vital: 500, VariableAI: 10000}
				foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 1, HP: 10, MaxHP: 10}
				if tc.duelPoints {
					foe.DuelPoints = 1
				}
				w.startBattleWith(e, []*battle.Fighter{foe}, nil, nil)
				room := e.fight.room
				room.pvp = tc.pvp
				room.practiceArea = &data.EncountArea{Index: 28}
				train := &playerAssistTraining{area: room.practiceArea.Index, destination: residentTrainingDestination{campaign: true}}
				e.assistTask = &playerAssistTask{training: train, state: "running"}
				if f := room.b.F[0]; tc.knockedOut {
					f.HP = 0
				} else if tc.escaped {
					f.Escaped = true
					room.b.F[5].Escaped = true
				} else {
					foe.HP = 0
				}
				w.resolveTurn(room)
				e.assistTask = nil
				if s := train.session; s.earned != tc.want-tc.before || s.capped != tc.wantCapped {
					t.Errorf("training earned = %d, capped = %d, want %d, %d", s.earned, s.capped, tc.want-tc.before, tc.wantCapped)
				}
				if e.fight != nil || e.char.Gold != tc.want {
					t.Errorf("battle finished = %t, stone coins = %d, want %d", e.fight == nil, e.char.Gold, tc.want)
				}
			})
			if tc.before != tc.want {
				inv, ok := find[*proto.Inventory](cl.take())
				if !ok || inv.Gold != tc.want {
					t.Errorf("inventory should receive the new balance: %+v", inv)
				}
			}
			flushSaves(w)
			row, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
			if err != nil || row.Gold != tc.want {
				t.Errorf("stored stone coins = %d, want %d, err = %v", row.Gold, tc.want, err)
			}
		})
	}
}

func TestBattleGoldResidentLedger(t *testing.T) {
	w, db, _ := setup(t)
	var key string
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		key = e.aiActor.key
		w.Rules.BattleGold = 100
		e.char.Gold = maxGold(e.char.Trans) - 110
		w.saveAIActor(e)
		for _, gap := range []int{10, 0, 0} {
			foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 1, HP: 10, MaxHP: 10}
			w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
			foe.HP = 0
			w.resolveTurn(e.fight.room)
			if e.fight != nil || maxGold(e.char.Trans)-e.char.Gold != gap {
				t.Errorf("after battle: gold = %d, want %d below cap", e.char.Gold, gap)
				return
			}
		}
	})
	flushSaves(w)
	raw, err := db.GetKV(t.Context(), key)
	var saved aiActorSave
	if err != nil || json.Unmarshal([]byte(raw), &saved) != nil || saved.Character.Gold != maxGold(saved.Character.Trans) {
		t.Fatalf("saved balance = %d, err = %v", saved.Character.Gold, err)
	}
	var credits []int
	for _, event := range saved.History {
		if event.Kind == "石币流水" && event.Text == "战斗奖励" {
			credits = append(credits, event.GoldDelta)
		}
	}
	if len(credits) != 2 || credits[0] != 100 || credits[1] != 10 {
		t.Fatalf("battle credits = %v, want [100 10]", credits)
	}
}

func TestBattleGoldResidentMixedAndDeferred(t *testing.T) {
	w, _, _ := setup(t)
	w.Do(func() {
		e, _, _ := waitCapResident(t, w, false)
		w.Rules.BattleGold = 100
		w.saveAIActor(e)
		win := func() {
			foe := &battle.Fighter{Slot: battle.EnemySlot(0), Level: 1, HP: 10, MaxHP: 10}
			w.startBattleWith(e, []*battle.Fighter{foe}, nil, func(string, []*entity) {})
			foe.HP = 0
			w.resolveTurn(e.fight.room)
		}
		before := e.char.Gold
		e.char.Gold -= 5
		win()
		if e.aiActor.char.Gold != before+95 {
			t.Fatal("missing mixed settlement")
		}
		e.savingFollowTalk = true
		win()
		e.savingFollowTalk = false
		if e.residentGoldReason != "" || e.aiActor.char.Gold != before+95 {
			t.Fatal("deferred save kept a battle label or saved early")
		}
		e.char.Gold -= 10
		w.saveAIActor(e)
		if e.aiActor.char.Gold != before+185 {
			t.Fatal("incorrect deferred balance")
		}
		for _, ev := range e.aiActor.history {
			if ev.Kind == "石币流水" && ev.Text == "战斗奖励" {
				t.Error("mixed income counted as a pure battle reward")
			}
		}
	})
}
