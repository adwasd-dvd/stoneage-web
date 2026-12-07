package proto

import (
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
