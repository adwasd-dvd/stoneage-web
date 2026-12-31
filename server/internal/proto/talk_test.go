package proto

import (
	"encoding/json"
	"testing"
)

func TestTalkWireCompatibility2799(t *testing.T) {
	for _, tc := range []struct {
		name, wire, word string
	}{
		{"legacy_omitted", `{"t":"Talk","id":42}`, ""},
		{"legacy_empty", `{"t":"Talk","id":42,"text":""}`, ""},
		{"greeting", `{"t":"Talk","id":42,"text":"hi"}`, "hi"},
		{"literal_keyword", `{"t":"Talk","id":42,"text":" 走私的 "}`, " 走私的 "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := DecodeClient([]byte(tc.wire))
			if err != nil {
				t.Fatal(err)
			}
			if talk, ok := msg.(*Talk); !ok || talk.ID != 42 {
				t.Fatalf("wrong Talk target: %#v", msg)
			}
			encoded, err := Encode(msg)
			if err != nil {
				t.Fatal(err)
			}
			var out map[string]json.RawMessage
			if err := json.Unmarshal(encoded, &out); err != nil {
				t.Fatal(err)
			}
			if tc.word == "" {
				if _, ok := out["text"]; ok {
					t.Fatalf("legacy Talk gained a word: %s", encoded)
				}
				return
			}
			var word string
			if err := json.Unmarshal(out["text"], &word); err != nil || word != tc.word {
				t.Fatalf("lost or changed directed word: %s; want %q", encoded, tc.word)
			}
		})
	}
	if _, err := DecodeClient([]byte(`{"t":"Talk","id":42,"text":42}`)); err == nil {
		t.Fatal("invalid text type must not fall back to a legacy click")
	}
}
