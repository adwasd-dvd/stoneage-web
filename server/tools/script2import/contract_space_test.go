package main

import (
	"testing"

	"sa/server/internal/activities"
)

func TestImportedSpaceInference(t *testing.T) {
	for _, tc := range []struct {
		name           string
		existing, want int
		code           [][]string
	}{
		{"direct", 0, 1, [][]string{{"set", "捉宠名称", "绿龟|石龟"}, {"buy", "饲料", "10"}}},
		{"explicit", 3, 3, [][]string{{"set", "捉宠名称", "绿龟"}, {"buy", "饲料", "10"}}},
		{"branch", 0, 0, [][]string{{"ifitem", "?", "!=", "鱼鳃草", "购买"}, {"set", "捉宠名称", "绿龟"}, {"buy", "饲料", "10"}}},
		{"empty", 0, 0, [][]string{{"set", "捉宠名称", " | "}, {"buy", "饲料", "0"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := activities.ContractRequires{FreeBag: tc.existing, FreePetSlots: tc.existing}
			applySteps(&req, &activities.ContractConsumes{}, &activities.ContractProduces{}, tc.code)
			if req.FreeBag != tc.want || req.FreePetSlots != tc.want || len(req.Items) != 0 {
				t.Errorf("inferred %+v", req)
			}
		})
	}
}
