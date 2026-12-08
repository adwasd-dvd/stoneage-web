package world

import (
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
