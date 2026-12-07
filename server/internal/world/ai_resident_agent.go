package world

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"hash/fnv"
	"slices"
	"time"
)

// The profile key survives display-name edits, reloads, and roster reordering.
type residentDisposition struct {
	Style             string `json:"style"`
	Risk, Sociability int
	Personality       residentPersonality `json:"personality,omitzero"`
}

type residentPersonality struct {
	MBTI      string `json:"mbti"`
	Zodiac    string `json:"zodiac"`
	BloodType string `json:"bloodType"`
}

// Draw each label from the resident's immutable identity so old saves and renamed residents retain the same assignment.
func newResidentPersonality(key string) residentPersonality {
	seed := sha256.Sum256([]byte("resident-personality:v1:" + key))
	var mbti [4]byte
	for i, pair := range [...]string{"IE", "SN", "TF", "JP"} {
		mbti[i] = pair[(seed[0]>>i)&1]
	}
	zodiac := [...]string{"白羊座", "金牛座", "双子座", "巨蟹座", "狮子座", "处女座", "天秤座", "天蝎座", "射手座", "摩羯座", "水瓶座", "双鱼座"}
	blood := [...]string{"A", "B", "AB", "O"}
	return residentPersonality{
		MBTI: string(mbti[:]), Zodiac: zodiac[(int(seed[1])*256+int(seed[2]))%len(zodiac)], BloodType: blood[seed[3]%4],
	}
}

func (p residentPersonality) fillMissing(defaults residentPersonality) residentPersonality {
	return residentPersonality{MBTI: cmp.Or(p.MBTI, defaults.MBTI), Zodiac: cmp.Or(p.Zodiac, defaults.Zodiac),
		BloodType: cmp.Or(p.BloodType, defaults.BloodType)}
}

func newResidentDisposition(key string) residentDisposition {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	n := h.Sum32()
	styles := [...]string{"冲级", "养宠", "做任务", "经商", "结伴"}
	return residentDisposition{Style: styles[n%5], Risk: int(n>>8) % 5, Sociability: int(n>>16) % 5,
		Personality: newResidentPersonality(key)}
}

type residentContact struct {
	Runs, Help, Trades int
	Last               time.Time
}

func (r *aiResident) rememberContact(key, kind string, now time.Time) {
	if key == "" {
		return
	}
	if r.contacts == nil {
		r.contacts = make(map[string]residentContact)
	}
	c := r.contacts[key]
	if c.Last.IsZero() && len(r.contacts) >= 96 {
		return
	}
	switch kind {
	case "battle":
		c.Runs++
	case "help":
		c.Help++
	case "trade":
		c.Trades++
	}
	c.Last = now
	r.contacts[key] = c
}

func (r *aiResident) familiarity(key string) int {
	c := r.contacts[key]
	return min(5, c.Runs+c.Help+min(c.Trades, 2))
}

func (s *aiActorSave) rememberResidentExchange(key string, now time.Time) {
	r := aiResident{contacts: s.Contacts}
	r.rememberContact(key, "trade", now)
	s.Contacts = r.contacts
}

type residentChoice struct {
	goal, reason string
	value        float64
}

func (d residentDisposition) priority(goal string) float64 {
	preferred := map[string]string{"冲级": "train", "养宠": "quest", "做任务": "quest", "经商": "market", "结伴": "team"}
	value := 0.0
	if preferred[d.Style] == goal {
		value = 2.5
	}
	switch goal {
	case "explore":
		value += float64(d.Risk-2) * .55
	case "team":
		value += float64(d.Sociability-2) * .55
	case "craft":
		if d.Style == "养宠" || d.Style == "经商" {
			value++
		}
	}
	if mbti := d.Personality.MBTI; len(mbti) == 4 {
		switch {
		case goal == "team" && mbti[0] == 'E', goal == "explore" && mbti[1] == 'N',
			goal == "quest" && mbti[3] == 'J', goal == "train" && mbti[1] == 'S':
			value += .5
		}
	}
	return value
}

func (d residentDisposition) scoreAdjustment(goal string) float64 {
	return .15 * d.priority(goal)
}

func rankResidentChoices(disposition residentDisposition, choices []residentChoice) {
	for i := range choices {
		choices[i].value += disposition.scoreAdjustment(choices[i].goal)
	}
	slices.SortStableFunc(choices, func(a, b residentChoice) int {
		return cmp.Compare(b.value, a.value)
	})
}

type residentContribution struct {
	Kind, Receipt string
	At            time.Time
	Points        int
}

func residentContributionHeadroom(kindPoints, totalPoints int) int {
	return min(max(0, 12-kindPoints), max(0, 30-totalPoints))
}

// Only recurring positive contributions are capped. Preserve recent receipt
// IDs across saves so reversing, splitting and retrying cannot mint points.
func (s *aiActorSave) settleContribution(kind, receipt string, points int, now time.Time) int {
	if receipt == "" || points == 0 {
		return 0
	}
	used, total := 0, 0
	duplicate := false
	recent := s.Contributions[:0]
	for _, record := range s.Contributions {
		age := now.Sub(record.At)
		if age >= 24*time.Hour {
			continue
		}
		recent = append(recent, record)
		duplicate = duplicate || record.Kind == kind && record.Receipt == receipt
		if age < time.Hour && record.Points > 0 {
			total += record.Points
			if record.Kind == kind {
				used += record.Points
			}
		}
	}
	s.Contributions = recent
	if duplicate {
		return 0
	}
	if points > 0 {
		points = min(points, residentContributionHeadroom(used, total))
	}
	if points != 0 {
		s.Contributions = append(recent, residentContribution{kind, receipt, now, points})
	}
	return points
}

func (w *World) settleResidentAid(e *entity, receipt string, points int) int {
	r := e.aiActor.resident
	state := aiActorSave{Contributions: r.contributions}
	points = state.settleContribution("互助", receipt, points, w.now())
	r.contributions = state.Contributions
	r.helpPoints += points
	return points
}

func residentActionReceipt(kind string, peerID int, now time.Time) string {
	return fmt.Sprintf("%s:%d:%d", kind, peerID, now.UnixNano())
}
