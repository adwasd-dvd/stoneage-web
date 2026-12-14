package proto

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestClientAssistWireRoundTrip(t *testing.T) {
	for _, want := range []Message{
		&AssistCatalogReq{},
		&AssistConfig{FieldHPKey: "hp", FieldMPKey: "mp", FieldSpiritKey: "spirit"},
		&AssistConfig{PetHP: 70, SeparateRideHP: true},
		&AssistConfig{LimitMedicineHP: true, MedicineHP: 40, LimitedHPKey: "hp", LimitedMPKey: "mp"},
		&AssistConfig{PetHP: 70, SeparateRideHP: true, RideHP: 40},
		&AssistConfig{RegularEncounters: true, HealHP: 60, PetHP: 50, KeepMP: 20, Spirits: true, PauseEncounterHP: 25, ResumeEncounterHP: 70},
		&AssistPartyRecruit{Action: "start", Count: 4, Purpose: "quest"},
		&AssistPartyRecruit{Action: "aid", ResidentID: 123},
		&AssistTaskControl{ID: "test-route", Action: "start", ConfirmGold: true, GoldLimit: 200, ConfirmItems: []int{1511}},
	} {
		data, err := Encode(want)
		if err != nil {
			t.Fatal(err)
		}
		got, err := DecodeClient(data)
		if err != nil || !reflect.DeepEqual(want, got) {
			t.Errorf("%s round trip: got %#v, err %v", want.MsgType(), got, err)
		}
	}
}

func TestAssistEncounterRecoveryWire(t *testing.T) {
	for _, state := range []AssistEncounterRecovery{
		{Paused: true, Reason: "no_recovery"},
		{},
	} {
		data, err := Encode(&state)
		if err != nil {
			t.Fatal(err)
		}
		var frame struct {
			Type string `json:"t"`
			AssistEncounterRecovery
		}
		if err := json.Unmarshal(data, &frame); err != nil {
			t.Fatal(err)
		}
		if frame.Type != "AssistEncounterRecovery" || frame.AssistEncounterRecovery != state {
			t.Errorf("unexpected encounter recovery frame: %s", data)
		}
	}
}

func TestAssistTaskStatusWireOmitsUnneededTicket(t *testing.T) {
	for _, ticket := range []string{"", "前往福尔德的精灵羽毛"} {
		data, err := Encode(&AssistTaskStatus{ID: "test-route", State: "paused", Ticket: ticket})
		if err != nil {
			t.Fatal(err)
		}
		var frame map[string]string
		if err := json.Unmarshal(data, &frame); err != nil {
			t.Fatal(err)
		}
		got, present := frame["ticket"]
		if frame["t"] != "AssistTaskStatus" || got != ticket || present != (ticket != "") {
			t.Errorf("unexpected paused task frame: %s", data)
		}
	}
}
