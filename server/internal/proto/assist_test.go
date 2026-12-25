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

func TestAssistTaskControlEarlyFieldRecoveryWire(t *testing.T) {
	for _, tc := range []struct {
		name, field   string
		want, rejects bool
	}{
		{"legacy", "", false, false},
		{"declined", `,"earlyFieldRecovery":false`, false, false},
		{"approved", `,"earlyFieldRecovery":true,"earlyFieldRecoveryId":"fixture-offer"`, true, false},
		{"string", `,"earlyFieldRecovery":"true"`, false, true},
		{"number", `,"earlyFieldRecovery":1`, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := DecodeClient([]byte(`{"t":"AssistTaskControl","id":"fishing-training-140","action":"start","confirmGold":true` + tc.field + `}`))
			if tc.rejects {
				if err == nil {
					t.Fatal("non-boolean consent decoded")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			c, ok := msg.(*AssistTaskControl)
			if !ok || c.EarlyFieldRecovery != tc.want || !c.ConfirmGold || (c.EarlyFieldRecoveryID == "fixture-offer") != tc.want {
				t.Fatalf("lost or inferred consent: %#v", msg)
			}
			wire, err := Encode(c)
			if err != nil {
				t.Fatal(err)
			}
			var fields map[string]json.RawMessage
			if err := json.Unmarshal(wire, &fields); err != nil {
				t.Fatal(err)
			}
			if value, found := fields["earlyFieldRecovery"]; found != tc.want || tc.want && string(value) != "true" {
				t.Fatalf("optional consent wire = %s", wire)
			}
		})
	}
}

func TestAssistCatalogOfferIDIsOptional(t *testing.T) {
	wire, err := Encode(&AssistCatalog{Scripts: []AssistScript{{ID: "fishing-training-140", EarlyFieldRecoveryID: "fixture-offer"}, {ID: "other"}}})
	if err != nil {
		t.Fatal(err)
	}
	var msg struct{ Scripts []map[string]json.RawMessage }
	if err := json.Unmarshal(wire, &msg); err != nil {
		t.Fatal(err)
	}
	if len(msg.Scripts) != 2 || string(msg.Scripts[0]["earlyFieldRecoveryId"]) != `"fixture-offer"` || msg.Scripts[1]["earlyFieldRecoveryId"] != nil {
		t.Fatalf("catalog offer wire = %s", wire)
	}
}
