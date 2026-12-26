//go:build stoneage_recovery_2703_baseline_red

package world

import "testing"

// Historical assertions, deliberately red until their respective contract is
// implemented. Never part of normal focus/full or a release regression run.
func TestResidentRecoveryCheckpointBaselineRed2703(t *testing.T) {
	runResidentRecoveryCheckpointRed2703(t)
}
