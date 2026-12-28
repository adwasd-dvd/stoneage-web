package main

import "testing"

// A strike must find who stands in the place when it plays, also when he was
// called out, swapped in or recalled earlier in the same turn (#2751).
func TestClientAttackSummonedPets(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_attack_summon.mjs")
}
