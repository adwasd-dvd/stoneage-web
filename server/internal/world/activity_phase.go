package world

// Count one observable phase per online player or resident. These are
// snapshot counts, not time spent or a history of previously paused tasks.
type activityPhases struct {
	Humans    phaseCounts `json:"humans"`
	Residents phaseCounts `json:"residents"`
}

type phaseCounts struct {
	Battle   int `json:"battle"`
	Waiting  int `json:"waiting"`
	Trading  int `json:"trading"`
	Supply   int `json:"supply"`
	Dialogue int `json:"dialogue"`
	Route    int `json:"route"`
	Script   int `json:"script"`
	Unknown  int `json:"unknown"`
}

func (c *phaseCounts) observe(e *entity, status *ResidentStatus, native bool) {
	task := e.assistTask
	switch {
	case e.fight != nil:
		c.Battle++
	case e.stall != nil || e.trade != nil || e.buying != nil:
		c.Trading++
	case task != nil && task.state == "paused":
		c.Waiting++
	case task != nil && task.state == "running" && task.care != nil:
		c.Supply++
	case e.window != nil:
		c.Dialogue++
	case task != nil && task.state == "running" && len(task.path) > 0:
		c.Route++
	case task != nil && task.state == "running":
		c.Script++
	case status != nil && status.TrainingWait != nil:
		c.Waiting++
	case status != nil && status.ActiveScript != nil:
		if native {
			c.Route++
		} else {
			c.Script++
		}
	default:
		// A planner's intent or old handback does not establish current action.
		c.Unknown++
	}
}
