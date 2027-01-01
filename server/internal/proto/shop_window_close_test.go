package proto

import (
	"encoding/json"
	"testing"
)

func TestShopWindowCloseFlag2799(t *testing.T) {
	for _, marked := range []bool{false, true} {
		b, err := Encode(&ShopWindow{ID: 42, Seq: 100000001, Mode: "buy", CancelOnClose: marked})
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		if err := json.Unmarshal(b, &got); err != nil {
			t.Fatal(err)
		}
		flag, exists := got["cancelOnClose"]
		if exists != marked || marked && flag != true || got["t"] != "ShopWindow" || got["seq"] != float64(100000001) || got["id"] != float64(42) {
			t.Fatalf("marked=%v wire=%s", marked, b)
		}
	}
}
