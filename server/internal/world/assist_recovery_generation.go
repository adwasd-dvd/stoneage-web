package world

import "strconv"

const maxRecoveryPolicyIDLength = 32 + 1 + 10

// This is a correlation value, not authority to use supplies or start early
// recovery. It only names an applied snapshot on this live entity. An opted-in
// client cannot fall back to the legacy path by omitting the field.
type assistRecoveryPolicy struct {
	enabled bool
	epoch   string
	seq     uint64
	applied string
}

func (p *assistRecoveryPolicy) accept(id string) bool {
	if id == "" {
		return !p.enabled
	}
	p.enabled = true
	epoch, seq, ok := parseRecoveryPolicyID(id)
	if !ok || seq <= p.seq || p.epoch != "" && p.epoch != epoch {
		return false
	}
	// Clear before applying. No ACK (nor a usable generation) if application
	// fails to complete. Only the world loop may commit the replacement.
	p.epoch, p.seq, p.applied = epoch, seq, ""
	return true
}

// A protected action can be the first server-visible hint of a lost edit.
// Only a well-formed newer ID in this epoch (or the initial negotiation)
// can fence recovery. A late command must not invalidate an applied edit.
func (p assistRecoveryPolicy) newer(id string) bool {
	epoch, seq, ok := parseRecoveryPolicyID(id)
	return ok && seq > p.seq && (p.epoch == "" || p.epoch == epoch)
}

func parseRecoveryPolicyID(id string) (string, uint64, bool) {
	if len(id) < 34 || len(id) > maxRecoveryPolicyIDLength || id[32] != '.' || id[33] == '0' {
		return "", 0, false
	}
	epoch, seqText := id[:32], id[33:]
	for _, c := range epoch {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", 0, false
		}
	}
	for _, c := range seqText {
		if c < '0' || c > '9' {
			return "", 0, false
		}
	}
	seq, err := strconv.ParseUint(seqText, 10, 31)
	return epoch, seq, err == nil
}

func (p assistRecoveryPolicy) permits(id string) bool {
	if !p.enabled {
		return id == ""
	}
	return id != "" && id == p.applied
}

func (p assistRecoveryPolicy) waiting() bool { return p.enabled && p.applied == "" }
