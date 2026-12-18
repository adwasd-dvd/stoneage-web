package world

import (
	"fmt"
	"strings"
	"time"
)

// Event posts (#651). The help, team and trade boards carry what residents
// actually did: asked others for help, formed a party, or opened a stall.
// Each post is written at the moment of the event from the world's own
// state, so it cannot claim more than happened. The same limits as the
// training board apply: one event post per resident per author gap, a
// matching recent post by the same author suppresses a new one, and event
// posts use at most half the line's hourly cap so training intel keeps room.
//
// Event posts are not scored yet: #525 scores the help, team and trade
// boards by their outcomes, and those outcome votes are left to that rule.
const (
	fareCompletionEvent   = "quest_fare_v1"
	residentBBSBoardHelp  = "help"
	residentBBSBoardTeam  = "team"
	residentBBSBoardTrade = "trade"

	ResidentBBSEventBossHelp = "boss_help" // help: asked nearby residents to join a boss fight
	ResidentBBSEventSupplies = "supplies"  // help: out of recovery items, asked the leader for supplies
	ResidentBBSEventPair     = "pair"      // team: started a two-person training party
	ResidentBBSEventAssembly = "assembly"  // team: gathered a three-person training party
	ResidentBBSEventStall    = "stall"     // trade: opened a stall
)

// A fare report is evidence of completion, never a purchase instruction.
type residentFareReport struct {
	Quest    string `json:"quest"`
	Revision string `json:"revision"`
}

// ResidentBBSEvent is the payload of a help, team or trade post.
type ResidentBBSEvent struct {
	Fare      *residentFareReport   `json:"fare,omitempty"`
	Camp      *residentCampEvidence `json:"camp,omitempty"`
	Aid       string                `json:"aid,omitempty"`
	AidClosed bool                  `json:"aidClosed,omitempty"`
	Kind      string                `json:"kind"`
	Floor     int                   `json:"floor"`
	FloorName string                `json:"floorName"`
	X         int                   `json:"x"`
	Y         int                   `json:"y"`
	Level     int                   `json:"level"` // author's level
	LevelMin  int                   `json:"levelMin,omitempty"`
	LevelMax  int                   `json:"levelMax,omitempty"`
	Party     int                   `json:"party,omitempty"`
	Target    string                `json:"target,omitempty"` // boss or the item asked for
	Items     []ResidentBBSItem     `json:"items,omitempty"`
	Until     int64                 `json:"until,omitempty"` // Unix seconds the offer or call lasts
}

// ResidentBBSItem is one entry of a stall post.
type ResidentBBSItem struct {
	Name  string `json:"name"`
	Price int    `json:"price"`
	Pet   bool   `json:"pet,omitempty"`
}

// postResidentBBSEvent publishes an event post by e on board. It reports
// whether the post went out.
func (w *World) postResidentBBSEvent(e *entity, board string, event *ResidentBBSEvent) bool {
	if !w.residentBBSEnabled() || e == nil || e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.owner != nil {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	if _, ok := w.residentBBSSlot(board); !ok || now.Before(r.nextBBSEvent) || w.residentBBSEventsBusy(now) {
		return false
	}
	for _, post := range w.aiActors.bbs.posts {
		if post.Board == board && post.Author == e.aiActor.key && post.Event != nil && post.Event.Kind == event.Kind &&
			now.Sub(time.Unix(post.Created, 0)) < residentBBSDedupe {
			return false
		}
	}
	event.FloorName = w.assistFloorName(event.Floor)
	if event.Level == 0 {
		event.Level = e.char.Level
	}
	r.nextBBSEvent = now.Add(residentBBSAuthorGap)
	post := &ResidentBBSPost{Board: board, Author: e.aiActor.key, AuthorName: e.name, Created: now.Unix(), Event: event}
	if event.Kind == fareCompletionEvent {
		post.AuthorName = "匿名居民"
		event.FloorName = ""
		event.Level = 0
	}
	w.publishResidentBBS(post)
	w.recordAIProfile(e.aiActor, "论坛发帖", residentBBSEventText(event))
	return true
}

// residentBBSEventsBusy reports whether event posts used their share of
// the line's hourly cap, or the line is at the cap.
func (w *World) residentBBSEventsBusy(now time.Time) bool {
	all, events := 0, 0
	for _, post := range w.aiActors.bbs.posts {
		if now.Sub(time.Unix(post.Created, 0)) < time.Hour {
			all++
			if post.Event != nil {
				events++
			}
		}
	}
	return all >= residentBBSLineHourly || events >= residentBBSLineHourly/2
}

func residentBBSEventText(event *ResidentBBSEvent) string {
	place := fmt.Sprintf("%s (%d,%d)", strings.TrimSpace(event.FloorName), event.X, event.Y)
	switch event.Kind {
	case fareCompletionEvent:
		return "筹款后接回并完成" + event.Target
	case campEvent:
		return fmt.Sprintf("练宠：在%s带%s", place, event.Target)
	case ResidentBBSEventBossHelp:
		return fmt.Sprintf("求助：在%s挑战%s，请附近居民来帮忙", place, event.Target)
	case ResidentBBSEventSupplies:
		return fmt.Sprintf("求助：在%s，%s用完了，请求补给", place, event.Target)
	case ResidentBBSEventPair, ResidentBBSEventAssembly:
		return fmt.Sprintf("组队：在%s组成 %d 人练级队，Lv%d–%d", place, event.Party, event.LevelMin, event.LevelMax)
	case ResidentBBSEventStall:
		names := make([]string, 0, len(event.Items))
		for _, item := range event.Items {
			names = append(names, fmt.Sprintf("%s %d 石币", item.Name, item.Price))
		}
		return fmt.Sprintf("交易：在%s摆摊，%s", place, strings.Join(names, "、"))
	}
	return "论坛发帖"
}

// residentBBSPartyEvent describes a training party e just formed.
func residentBBSPartyEvent(kind string, e *entity, members ...*entity) *ResidentBBSEvent {
	event := &ResidentBBSEvent{Kind: kind, Floor: e.floor, X: e.x, Y: e.y, Level: e.char.Level,
		LevelMin: e.char.Level, LevelMax: e.char.Level, Party: 1 + len(members)}
	for _, m := range members {
		event.LevelMin, event.LevelMax = min(event.LevelMin, m.char.Level), max(event.LevelMax, m.char.Level)
	}
	return event
}

// residentBBSStallEvent lists what e's stall actually offers.
func (w *World) residentBBSStallEvent(e *entity) *ResidentBBSEvent {
	if e.stall == nil || len(e.stall.entries) == 0 {
		return nil
	}
	event := &ResidentBBSEvent{Kind: ResidentBBSEventStall, Floor: e.floor, X: e.x, Y: e.y, Level: e.char.Level}
	for _, entry := range e.stall.entries {
		item := ResidentBBSItem{Price: entry.price}
		switch {
		case entry.kind == 1 && entry.pet != nil:
			item.Name, item.Pet = entry.pet.Name, true
		case entry.kind == 0:
			if def := w.game.Items[entry.itemID]; def != nil {
				item.Name = def.Name
			}
		}
		if item.Name != "" {
			event.Items = append(event.Items, item)
		}
	}
	if len(event.Items) == 0 {
		return nil
	}
	return event
}
