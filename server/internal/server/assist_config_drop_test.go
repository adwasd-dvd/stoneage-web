package server

import "testing"

func TestDroppedAssistConfigCanonicalType(t *testing.T) {
	for _, tc := range []struct {
		wire string
		want bool
	}{
		{`{"t":"AssistConfig","recoveryPolicyId":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.2","medicine":false}`, true},
		{`{"t":"AssistConfig"}`, true},
		{`{"t":"AssistConfig","recoveryPolicyId":42}`, true},
		{`{"t":"AssistCatalogReq"}`, false},
		{`{"t":"AssistConfigOther"}`, false},
		{`{"t":"AssistConfig"`, false},
		{`{"t":"Chat","text":"AssistConfig"}`, false},
		{`{"medicine":false,"t":"AssistConfig"}`, false}, // not the shipped canonical frame
	} {
		if got := isAssistConfig([]byte(tc.wire)); got != tc.want {
			t.Errorf("isAssistConfig(%s) = %t, want %t", tc.wire, got, tc.want)
		}
	}
}
