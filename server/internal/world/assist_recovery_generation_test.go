package world

import "testing"

func TestAssistRecoveryGeneration(t *testing.T) {
	const epoch = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa."
	const other = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb."
	p := assistRecoveryPolicy{}
	if !p.accept("") || !p.permits("") || p.permits(epoch+"1") {
		t.Fatal("legacy accepts only omitted generations, not uncommitted ids")
	}
	for _, bad := range []string{epoch, epoch + "0", epoch + "01", epoch + "+1", epoch + "-1", epoch + "2147483648", "A" + epoch[1:] + "1", epoch + "1.2"} {
		var untouched assistRecoveryPolicy
		if untouched.accept(bad) || !untouched.waiting() || untouched.permits("") {
			t.Errorf("invalid id %q did not fail closed", bad)
		}
	}
	if !p.accept(epoch+"1") || !p.waiting() || p.permits(epoch+"1") {
		t.Fatal("seeing config must not authorize use before application")
	}
	p.applied = epoch + "1"
	if !p.permits(epoch+"1") || p.permits(epoch+"2") || p.permits("") {
		t.Fatal("only the applied generation may be used after negotiation")
	}
	if p.accept("") || p.accept(epoch+"1") || p.accept(other+"2") || !p.accept(epoch+"3") {
		t.Fatal("missing, duplicate, other epoch or skipped generation dealt with incorrectly")
	}
	p.applied = epoch + "3"
	if p.accept(epoch+"2") || p.permits(epoch+"1") || !p.permits(epoch+"3") {
		t.Fatal("delayed edit must not become the latest")
	}
	reconnected := assistRecoveryPolicy{}
	if reconnected.permits(epoch+"3") || !reconnected.accept(other+"1") {
		t.Fatal("replacement connection inherited a generation")
	}
	reconnected.applied = other + "1"
	if reconnected.permits(epoch+"1") || !reconnected.permits(other+"1") {
		t.Fatal("matching ordinal from a previous connection must not match")
	}
}

func TestAssistRecoveryGenerationSignalsUnappliedEdit(t *testing.T) {
	const epoch = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa."
	const other = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb."
	var p assistRecoveryPolicy
	if !p.newer(epoch+"1") || p.newer(epoch+"0") || p.newer("bad") || p.newer("") {
		t.Fatal("only a valid ID is evidence of an unseen initial edit")
	}
	if !p.accept(epoch + "2") {
		t.Fatal("fixture must accept A")
	}
	p.applied = epoch + "2"
	if !p.newer(epoch+"3") || p.newer(epoch+"1") || p.newer(epoch+"2") || p.newer(other+"3") || p.newer(epoch+"2147483648") {
		t.Fatal("only a later ordinal from this connection signals an unseen edit")
	}
}
