package world

import (
	"crypto/rand"
	"time"

	"sa/server/internal/proto"
)

const trainingEarlyOfferLifetime = 90 * time.Second

// The live player's fieldAssist owns one catalog round. A new connection
// gets a new entity, and these offers are never copied to a checkpoint.
type trainingEarlyOffers struct {
	until time.Time
	ids   map[string]string // native campaign script -> token for this round
}

// Spend the whole round on the first start attempt, even if it fails or
// arrives while a task is already active. Never make a rejected token reusable.
func (o *trainingEarlyOffers) take(now time.Time, script, id string) bool {
	valid := id != "" && now.Before(o.until) && o.ids[script] == id
	*o = trainingEarlyOffers{}
	return valid
}

func (w *World) canOfferTrainingEarly(e *entity, script string) bool {
	a := e.assist.fieldRecovery
	if e.aiActor != nil || e.assist.recoveryPolicy.waiting() || !a.stwField || a.pauseBelow != 0 || (!a.medicine && !a.spirits) ||
		(a.healHP == 0 && a.petHP == 0 && a.mountThreshold() == 0) {
		return false
	}
	d, found := w.playerTrainingDestination(script)
	return found && d.campaign
}

func (w *World) issueTrainingEarlyOffers(e *entity, entries []proto.AssistScript) {
	o := trainingEarlyOffers{}
	for i := range entries {
		s := &entries[i]
		if e.assistTask != nil || s.Reason != "" || !w.canOfferTrainingEarly(e, s.ID) {
			continue
		}
		if o.ids == nil {
			o.ids = make(map[string]string)
			o.until = w.now().Add(trainingEarlyOfferLifetime)
		}
		id := o.ids[s.ID]
		if id == "" {
			id = rand.Text()
			o.ids[s.ID] = id
		}
		s.EarlyFieldRecoveryID = id
	}
	e.assist.trainingEarlyOffers = o // a refresh also invalidates an empty round
}
