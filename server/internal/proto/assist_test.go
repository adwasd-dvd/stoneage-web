package proto

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestClientAssistWireRoundTrip(t *testing.T) {
	for _, want := range []Message{
		&AssistCatalogReq{},
		&AssistConfig{RegularEncounters: true, HealHP: 60, PetHP: 50, KeepMP: 20, Spirits: true},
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
