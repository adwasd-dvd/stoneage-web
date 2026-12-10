package world

import (
	"encoding/json"
	"strings"
	"testing"

	"sa/server/internal/battle"
)

func TestBattleTurnKeepsRedirectedWakeOutsideAttackGroup(t *testing.T) {
	awake := battle.StNone
	got := battleTurnEvents([]battle.Event{
		{Actor: 0, Kind: battle.Attack, Combo: true, Target: 10, Result: battle.Reflected,
			Status: battle.StSleep, ActorHP: 21, ActorWakeStatus: &awake},
		{Actor: 0, Kind: battle.Attack, Target: 11},
		{Actor: 10, Kind: battle.Guard},
	})
	if len(got) != 4 || !got[0].Combo || got[0].Status != battle.StSleep || got[1].Target != 11 ||
		got[2].Kind != string(battle.Cure) || got[2].Actor != 0 || got[2].Status != battle.StNone ||
		got[3].Kind != string(battle.Guard) {
		t.Fatalf("expected intact attack group, then the attacker's wake event: %+v", got)
	}
}

// A multi-fighter combo reaches the client as adjacent attack events with one
// "joint" number (BATTLE_Combo's single BY block); a woken attacker's status
// event waits until the whole group has played.
func TestBattleTurnSendsJointComboAsOneGroup(t *testing.T) {
	awake := battle.StNone
	got := battleTurnEvents([]battle.Event{
		{Actor: 0, Kind: battle.Attack, Target: 10, Skill: "合击", Joint: 3, Result: battle.Reflected,
			Status: battle.StSleep, ActorHP: 21, ActorWakeStatus: &awake},
		{Actor: 5, Kind: battle.Attack, Target: 10, Skill: "合击", Joint: 3, Dead: true},
		{Actor: 1, Kind: battle.Attack, Target: 11},
	})
	if len(got) != 4 || got[0].Joint != 3 || got[1].Joint != 3 || got[1].Actor != 5 ||
		got[2].Kind != string(battle.Cure) || got[2].Actor != 0 || got[3].Joint != 0 {
		t.Fatalf("joint group: %+v", got)
	}
	body, err := json.Marshal(got[0])
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(body, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["joint"] != float64(3) || wire["kind"] != "attack" || wire["skill"] != "合击" || wire["target"] != float64(10) {
		t.Fatalf("wire event: %s", body)
	}
	if plain, _ := json.Marshal(got[3]); strings.Contains(string(plain), "joint") {
		t.Fatalf("a single attack must not carry joint: %s", plain)
	}
}
