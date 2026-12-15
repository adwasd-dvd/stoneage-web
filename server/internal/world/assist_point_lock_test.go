package world

import (
	"testing"

	"sa/server/internal/proto"
)

func TestScript2PointLock(t *testing.T) {
	w, cl, id, p, _ := gapPlayer(t, "point-lock")
	w.Do(func() {
		e := w.players[id]
		p.Code = [][]string{{"set", "原地保护", "1"}, {"walkpos", itoa(e.x), itoa(e.y)}, {"set", "原地保护", "0"}, {"walkpos", itoa(e.x), itoa(e.y)}, {"end"}}
		r, err := w.compileScript2Route(p, nil)
		if err != nil {
			t.Error(err)
			return
		}
		if len(r.Steps) != 2 || !r.Steps[0].ProtectPoint || r.Steps[1].ProtectPoint || r.ProtectDestination || r.Destination.Encounter != 0 {
			t.Error("wrong point protection or encounter mode")
		}
		d := w.importedAssistRoutes[p.ID]
		d.script = r
		task := &playerAssistTask{training: &playerAssistTraining{destination: d}}
		for _, test := range []struct {
			n     int
			state string
			want  bool
		}{{0, "running", true}, {0, "paused", false}, {0, "running", true}, {1, "running", false}} {
			cl.take()
			task.training.step = test.n
			task.sendStatus(e, test.state, "same", false)
			got, ok := find[*proto.AssistTaskStatus](cl.take())
			if !ok || got.ProtectPoint != test.want {
				t.Errorf("status %v for %v", got, test)
			}
		}
		p.Code[0][2] = "bad"
		if _, err := w.compileScript2Route(p, nil); err == nil {
			t.Error("invalid setting")
		}
	})
}
