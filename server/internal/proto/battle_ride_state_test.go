package proto

import "testing"

func TestBattleRideUpdatesWire2754(t *testing.T) {
	// Assert the raw packet, before a decoder can fill omitted values. Both
	// legacy values and the other event must be identical without the update.
	const before = `{"t":"BattleTurn","turn":1,"events":[{"kind":"normal","target":10,"damage":11,"petDamage":2,"rideHp":60,"fall":true`
	const after = `},{"actor":10,"kind":"normal","target":15}]}`
	for _, tc := range []struct {
		name    string
		updates []BattleRideState
		extra   string
	}{
		{name: "nil_omitted"},
		{name: "empty_omitted", updates: []BattleRideState{}},
		{name: "zero_still_mounted", updates: []BattleRideState{{}},
			extra: `,"rideUpdates":[{"slot":0,"hp":0,"fell":false}]`},
		{name: "multiple_slots_same_event", updates: []BattleRideState{{Fell: true}, {Slot: 7, HP: 259, Fell: true}, {Slot: 9, HP: 41}},
			extra: `,"rideUpdates":[{"slot":0,"hp":0,"fell":true},{"slot":7,"hp":259,"fell":true},{"slot":9,"hp":41,"fell":false}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assertRideWire2754(t, &BattleTurn{Turn: 1, Events: []BattleEvent{
				{Kind: "normal", Target: 10, Damage: 11, PetDamage: 2, RideHp: 60, Fall: true, RideUpdates: tc.updates},
				{Actor: 10, Kind: "normal", Target: 15},
			}}, before+tc.extra+after)
		})
	}
}

func TestBattleRideSnapshotWire2754(t *testing.T) {
	const before = `"fighters":[{"name":"Rider","hp":100,"rideHp":60,"rideMaxHp":420,"fallSprite":8`
	const after = `},{"slot":9,"name":"Other"}]`
	for _, tc := range []struct {
		name  string
		state *BattleRideState
		extra string
	}{
		{name: "nil_omitted"},
		{name: "zero_still_mounted", state: &BattleRideState{}, extra: `,"rideState":{"slot":0,"hp":0,"fell":false}`},
		{name: "zero_fallen", state: &BattleRideState{Fell: true}, extra: `,"rideState":{"slot":0,"hp":0,"fell":true}`},
		{name: "positive_fallen", state: &BattleRideState{HP: 259, Fell: true}, extra: `,"rideState":{"slot":0,"hp":259,"fell":true}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fighters := []BattleFighter{
				{Name: "Rider", HP: 100, RideHp: 60, RideMaxHp: 420, FallSprite: 8, RideState: tc.state},
				{Slot: 9, Name: "Other"},
			}
			t.Run("start", func(t *testing.T) {
				assertRideWire2754(t, &BattleStart{MySlot: -1, Fighters: fighters, Watch: true}, `{"t":"BattleStart","mySlot":-1,`+before+tc.extra+after+`,"watch":true}`)
			})
			t.Run("join", func(t *testing.T) {
				assertRideWire2754(t, &BattleJoin{Fighters: fighters}, `{"t":"BattleJoin",`+before+tc.extra+after+`}`)
			})
		})
	}
}

func assertRideWire2754(t *testing.T, msg Message, want string) {
	t.Helper()
	got, err := Encode(msg)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != want {
		t.Fatalf("%s original wire bytes:\n got %s\nwant %s", msg.MsgType(), got, want)
	}
}
