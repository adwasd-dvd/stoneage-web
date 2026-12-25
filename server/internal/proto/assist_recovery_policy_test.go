package proto

import (
	"encoding/json"
	"testing"
)

func TestAssistRecoveryPolicyWire(t *testing.T) {
	const id = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1"
	config, err := DecodeClient([]byte(`{"t":"AssistConfig","recoveryPolicyId":"` + id + `","medicine":false}`))
	if err != nil || config.(*AssistConfig).RecoveryPolicyID != id || config.(*AssistConfig).Medicine {
		t.Fatalf("config %v: %v", config, err)
	}
	start, err := DecodeClient([]byte(`{"t":"AssistTaskControl","action":"start","recoveryPolicyId":"` + id + `","earlyFieldRecoveryId":"catalog-only"}`))
	if err != nil || start.(*AssistTaskControl).RecoveryPolicyID != id || start.(*AssistTaskControl).EarlyFieldRecoveryID != "catalog-only" {
		t.Fatalf("start %v: %v", start, err)
	}
	old, err := DecodeClient([]byte(`{"t":"AssistConfig","medicine":true}`))
	if err != nil || old.(*AssistConfig).RecoveryPolicyID != "" || !old.(*AssistConfig).Medicine {
		t.Fatalf("legacy config %v: %v", old, err)
	}
	if _, err := DecodeClient([]byte(`{"t":"AssistConfig","recoveryPolicyId":42}`)); err == nil {
		t.Fatal("numeric id must not decode as a valid generation")
	}
	for _, tc := range []AssistConfigApplied{{RecoveryPolicyID: id, Applied: true}, {RecoveryPolicyID: id, Reason: "recovery_policy"}} {
		b, err := Encode(&tc)
		var got struct {
			T string `json:"t"`
			AssistConfigApplied
		}
		if err != nil || json.Unmarshal(b, &got) != nil || got.T != "AssistConfigApplied" || got.AssistConfigApplied != tc {
			t.Fatalf("application acknowledgement %s: %v", b, err)
		}
	}
}
