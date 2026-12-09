package main

import (
	"testing"
	"time"
)

func TestParseResidentWaitCap(t *testing.T) {
	remedy, alternative, model, err := parseResidentWaitCap("10, 20,40")
	if err != nil || remedy != 10*time.Minute || alternative != 20*time.Minute || model != 40*time.Minute {
		t.Fatalf("got %v %v %v %v", remedy, alternative, model, err)
	}
	if remedy, _, _, err := parseResidentWaitCap("off"); err != nil || remedy >= 0 {
		t.Fatal("off should disable the ladder")
	}
	for _, bad := range []string{"10,20", "10,10,40", "0,20,40", "a,b,c"} {
		if _, _, _, err := parseResidentWaitCap(bad); err == nil {
			t.Fatalf("%q should be rejected", bad)
		}
	}
}
