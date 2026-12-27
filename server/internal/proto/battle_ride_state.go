package proto

import "encoding/json"

// MarshalJSON keeps zero HP, slot zero and false Fell explicit on the wire.
// A value receiver covers both turn update elements and snapshot pointers.
func (s BattleRideState) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Slot int  `json:"slot"`
		HP   int  `json:"hp"`
		Fell bool `json:"fell"`
	}{Slot: s.Slot, HP: s.HP, Fell: s.Fell})
}
