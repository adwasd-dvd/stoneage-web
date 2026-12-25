package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// Synthetic connection epochs. None of them is a payment grant.
const (
	trio2710FirstEpoch  = "11111111111111111111111111111111."
	trio2710SecondEpoch = "22222222222222222222222222222222."
)

type trio2710NumberedSeal struct {
	oldClient *fakeClient
	at        data.Hometown
	assets    trio2710Assets
	ticket    int
	raw       string
}

func (r *trio2710Replay) applyTrio2710Settings(t *testing.T, id string) {
	t.Helper()
	r.w.ConfigureAssistFrom(r.id, r.cl, proto.AssistConfig{RecoveryPolicyID: id})
	assertTrainingRecoveryPolicyAck(t, r.cl, id, true)
}

func (r *trio2710Replay) sealNumberedLogout(t *testing.T, ticket int) trio2710NumberedSeal {
	t.Helper()
	seal := trio2710NumberedSeal{oldClient: r.cl, ticket: ticket}
	r.w.Do(func() {
		e := r.w.players[r.id]
		seal.at, seal.assets = (data.Hometown{Floor: e.floor, X: e.x, Y: e.y}), r.assets(e, ticket)
		if !e.assist.recoveryPolicy.permits(trio2710FirstEpoch+"1") || e.assistTask.start.RecoveryPolicyID != "" {
			t.Error("initial live policy was not applied exclusively on the original connection")
			return
		}
		cp := r.w.assistTaskCheckpoint(e, e.assistTask)
		if cp == nil || cp.Assist == nil || cp.Assist.Command.RecoveryPolicyID != "" {
			t.Error("original task has no checkpoint or its checkpoint carries a connection generation")
			return
		}
		// Freeze the expected original pair on the detached snapshot only.
		// Leave must independently capture and write this record to SQLite.
		cp.Assist.Pair = &r.pair
		raw, err := json.Marshal(cp)
		if err != nil {
			t.Error("could not freeze original checkpoint")
			return
		}
		seal.raw = string(raw)
	})
	if t.Failed() {
		t.FailNow()
	}
	return seal
}

func (r *trio2710Replay) requireNumberedCheckpointRow(t *testing.T, label, want string) {
	t.Helper()
	if !r.w.Flush(time.Second) {
		t.Fatalf("%s: checkpoint save barrier did not finish", label)
	}
	raw, err := r.db.GetKV(t.Context(), assistCheckpointKey(r.id))
	if err != nil || raw != want {
		t.Fatalf("%s: persisted checkpoint differs (read error=%t, present=%t)", label, err != nil, raw != "")
	}
}

// Verify both the untouched SQLite record and the original offered object,
// including its frozen cursor and pair contents, not just its pointer.
func (r *trio2710Replay) checkNumberedOffer(t *testing.T, seal trio2710NumberedSeal) string {
	t.Helper()
	w := r.w
	var offer *scriptCheckpoint
	w.Do(func() { offer = w.players[r.id].assistOffer })
	check := func(label string, wantPolicy string) {
		t.Helper()
		w.Do(func() {
			w.tickPlayerAssistTasks()
			e := w.players[r.id]
			p := e.assist.recoveryPolicy
			pair := w.selectedTrainingPair(e).checkpoint(e.pets)
			raw, err := json.Marshal(e.assistOffer)
			if e.client != r.cl || r.cl == seal.oldClient || p.applied != wantPolicy || e.assistOffer == nil || e.assistOffer != offer ||
				err != nil || string(raw) != seal.raw || e.assistTask != nil || e.fight != nil || e.window != nil ||
				pair == nil || *pair != r.pair || r.assets(e, seal.ticket) != seal.assets ||
				(data.Hometown{Floor: e.floor, X: e.x, Y: e.y}) != seal.at {
				t.Errorf("%s: dormant checkpoint, connection, position, original pair or assets changed", label)
			}
		})
		if t.Failed() {
			t.FailNow()
		}
		r.requireNumberedCheckpointRow(t, label, seal.raw)
	}
	check("Leave / SQLite / Enter", "")

	// Production control carries only the action and generation. A disconnected
	// sender must not be able to configure the current entity or consume its offer.
	control := func(id string) proto.AssistTaskControl {
		return proto.AssistTaskControl{Action: "resume_checkpoint", RecoveryPolicyID: id}
	}
	r.cl.take()
	w.ConfigureAssistFrom(r.id, seal.oldClient, proto.AssistConfig{RecoveryPolicyID: trio2710SecondEpoch + "1"})
	w.AssistTaskControlFrom(r.id, seal.oldClient, control(trio2710SecondEpoch+"1"))
	if len(r.cl.take()) != 0 {
		t.Fatal("old client elicited a response on the replacement connection")
	}
	check("old connection controls", "")

	reject := func(label, id, wantPolicy string) {
		t.Helper()
		r.cl.take()
		w.AssistTaskControlFrom(r.id, r.cl, control(id))
		assertTrainingRecoveryPolicyStatus(t, r.cl, "checkpoint")
		check(label, wantPolicy)
	}
	reject("unacknowledged first generation", trio2710SecondEpoch+"1", "")
	r.applyTrio2710Settings(t, trio2710SecondEpoch+"1")
	check("first ACK alone", trio2710SecondEpoch+"1")
	r.applyTrio2710Settings(t, trio2710SecondEpoch+"2")
	w.AssistTaskControlFrom(r.id, seal.oldClient, control(trio2710SecondEpoch+"2"))
	if len(r.cl.take()) != 0 {
		t.Fatal("old client elicited a response even with the new connection's ACKed number")
	}
	check("old sender with a currently applied generation", trio2710SecondEpoch+"2")
	for _, bad := range []struct{ label, id string }{
		{"empty generation after opt-in", ""},
		{"old connection generation", trio2710FirstEpoch + "1"},
		{"wrong connection epoch", "33333333333333333333333333333333.9"},
		{"superseded generation on the new connection", trio2710SecondEpoch + "1"},
		{"malformed generation", trio2710SecondEpoch + "02"},
	} {
		reject(bad.label, bad.id, trio2710SecondEpoch+"2")
	}
	const id = trio2710SecondEpoch + "3"
	reject("unacknowledged newer generation", id, "")
	reject("formerly applied generation after invalidation", trio2710SecondEpoch+"2", "")
	r.applyTrio2710Settings(t, id)
	check("final ACK alone is not continuation or consent", id)
	return id
}

func (r *trio2710Replay) checkNumberedContinue(t *testing.T, seal trio2710NumberedSeal, old *trioVillagePrompt) {
	t.Helper()
	// Even after a valid recovery control, this pre-logout reply is not a
	// confirmation for any new flight or hand-in. Do not advance the route here.
	r.reply(old, BtnYes)
	r.w.Do(func() {
		e := r.w.players[r.id]
		task := e.assistTask
		if e.window != nil || e.fight != nil || task == nil || task.training == nil || task.resumed == nil || task.resumed.Assist == nil ||
			task.training.step != task.resumed.Assist.TrainingStep || task.training.village.prompt != nil ||
			task.training.village.spent != 0 || r.assets(e, seal.ticket) != seal.assets ||
			(data.Hometown{Floor: e.floor, X: e.x, Y: e.y}) != seal.at {
			t.Error("valid recovery number or old reply advanced the saved step, opened a payment window, or changed assets")
		}
	})
	if t.Failed() {
		t.FailNow()
	}
	r.requireNumberedCheckpointRow(t, "successful continuation consumes the saved offer", "")
}
