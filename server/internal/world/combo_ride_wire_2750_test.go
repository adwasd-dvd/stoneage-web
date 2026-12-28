package world

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

func TestJointFinalTrapRideWire2750(t *testing.T) {
	// D's typed mapper input, not a replay or a captured frame. The Battle
	// regression independently generates these two strikes and their deltas.
	strikes := []battle.Event{
		{Actor: 0, Target: 10, Kind: battle.Attack, Result: battle.Normal, Joint: 1, HP: 3000, Damage: 40, PetDamage: 41},
		{Actor: 1, Target: 10, Kind: battle.Attack, Result: battle.Trapped, Joint: 1, HP: 2960, Damage: 51, PetDamage: 50,
			ActorHP: 2949, RideHP: 150, RideUpdates: []battle.RideUpdate{{Slot: 1, HP: 150}, {Slot: 10, HP: 0, Fell: true}}},
	}
	t.Run("D_explicit_target_zero_and_fell", func(t *testing.T) {
		if err := checkJointFinalTrapRideWire2750(strikes); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("D_reject_missing_target_slot", func(t *testing.T) {
		bad := slices.Clone(strikes)
		bad[1].RideUpdates = slices.DeleteFunc(slices.Clone(bad[1].RideUpdates), func(update battle.RideUpdate) bool {
			return update.Slot == 10
		})
		if err := checkJointFinalTrapRideWire2750(bad); err == nil || err.Error() != "final trap missing ride update for slot 10" {
			t.Fatalf("deleting only the target update must fail the same wire check: %v", err)
		}
	})
}

func checkJointFinalTrapRideWire2750(strikes []battle.Event) error {
	raw, err := proto.Encode(&proto.BattleTurn{Turn: 1, Events: battleTurnEvents(strikes)})
	if err != nil {
		return err
	}
	var turn struct {
		Type   string `json:"t"`
		Events []struct {
			Actor, Target, Joint, HP, RideHP int
			Kind, Result                     string
			Fall                             bool
			RideUpdates                      json.RawMessage `json:"rideUpdates"`
		}
	}
	if err := json.Unmarshal(raw, &turn); err != nil {
		return err
	}
	if turn.Type != "BattleTurn" || len(turn.Events) != 2 {
		return fmt.Errorf("expected two joint strikes in BattleTurn: %s", raw)
	}
	first, last := turn.Events[0], turn.Events[1]
	if first.Actor != 0 || first.Kind != string(battle.Attack) || first.Result != string(battle.Normal) || first.Target != 10 ||
		first.Joint != 1 || first.HP != 3000 || first.RideUpdates != nil ||
		last.Actor != 1 || last.Kind != string(battle.Attack) || last.Target != 10 || last.Joint != first.Joint ||
		last.Result != string(battle.Trapped) || last.HP != 2960 || last.RideHP != 150 || last.Fall {
		return fmt.Errorf("invalid strike order, target settlement or legacy trap fields: %s", raw)
	}
	var updates []rideStateWire2754 // Pointer fields distinguish absent/null from explicit 0/false.
	if err := json.Unmarshal(last.RideUpdates, &updates); err != nil {
		return fmt.Errorf("invalid final trap ride updates: %w", err)
	}
	want := map[int]battle.RideUpdate{1: {HP: 150}, 10: {HP: 0, Fell: true}}
	for _, u := range updates {
		if u.Slot == nil || u.HP == nil || u.Fell == nil {
			return fmt.Errorf("final trap ride update lacks an explicit field: %s", last.RideUpdates)
		}
		expected, ok := want[*u.Slot]
		if !ok || *u.HP != expected.HP || *u.Fell != expected.Fell {
			return fmt.Errorf("unexpected or duplicate final trap ride update: %s", last.RideUpdates)
		}
		delete(want, *u.Slot)
	}
	for _, slot := range []int{1, 10} {
		if _, missing := want[slot]; missing {
			return fmt.Errorf("final trap missing ride update for slot %d", slot)
		}
	}
	return nil
}
