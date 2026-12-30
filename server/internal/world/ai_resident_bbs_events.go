package world

import (
	"fmt"
	"strings"
	"time"
)

// Event posts (#651). The help, team and trade boards carry what residents
// actually did: asked others for help, formed a party, or opened a stall.
// Each post is written at the moment of the event from the world's own
// state. Routine announcements share a personal cooldown. Help is
// time-sensitive and is suppressed only for a repeated request. No
// resident's activity can consume another resident's posting allowance.
//
// Event posts are not scored.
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
	QuestHelp *residentQuestHelp    `json:"questHelp,omitempty"`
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

	StallState string `json:"stallState,omitempty"`
	Advertised bool   `json:"advertised,omitempty"`
}

// ResidentBBSItem is one entry of a stall post.
type ResidentBBSItem struct {
	Name     string `json:"name"`
	Price    int    `json:"price"`
	Pet      bool   `json:"pet,omitempty"`
	Quantity int    `json:"quantity,omitempty"`
	Sold     bool   `json:"sold,omitempty"`
}

// The identity deliberately excludes coordinates, prices and timestamps.
// Neither a step nor an offer refresh makes a repeated request new.
type residentBBSEventKey struct {
	board, kind, quest, reason, item string
	guard                            string // two guardians of one quest share a name
	life                             int
}

func (event *ResidentBBSEvent) dedupeKey(board string) residentBBSEventKey {
	k := residentBBSEventKey{board: board, kind: event.Kind}
	if q := event.QuestHelp; event.Kind == questHelpEvent && q != nil {
		k.quest, k.reason, k.item = q.Quest, q.Reason, q.Item
		k.guard, k.life = q.Guard, q.Life
	}
	return k
}

// postResidentBBSEvent publishes an event post by e on board. It reports
// whether the post went out.
func (w *World) postResidentBBSEvent(e *entity, board string, event *ResidentBBSEvent) bool {
	if event == nil || !w.residentBBSEnabled() || e == nil || e.aiActor == nil || e.aiActor.resident == nil || e.aiActor.owner != nil {
		return false
	}
	r, now := e.aiActor.resident, w.now()
	key := event.dedupeKey(board)
	if (board != residentBBSBoardHelp && now.Before(r.nextBBSEvent)) || now.Before(r.bbsEventExpiry[key]) {
		return false
	}
	if _, ok := w.residentBBSSlot(board); !ok {
		return false
	}
	for _, post := range w.aiActors.bbs.posts {
		if post.Board == board && post.Author == e.aiActor.key && post.Event != nil && post.Event.dedupeKey(board) == key &&
			now.Sub(time.Unix(post.Created, 0)) < residentBBSDedupe {
			return false
		}
	}
	event.FloorName = w.assistFloorName(event.Floor)
	if event.Level == 0 {
		event.Level = e.char.Level
	}
	post := &ResidentBBSPost{Board: board, Author: e.aiActor.key, AuthorName: e.name, Created: now.Unix(), Event: event}
	if event.Kind == fareCompletionEvent || event.Kind == questHelpEvent {
		post.AuthorName = "匿名居民"
		event.FloorName = ""
		event.Floor, event.X, event.Y, event.Level = 0, 0, 0, 0
	}
	w.publishResidentBBS(post)
	if post.ID == 0 {
		return false
	}
	if board != residentBBSBoardHelp {
		r.nextBBSEvent = now.Add(residentBBSAuthorGap)
	}
	// A burst can replace the board slot before the dedupe window closes.
	// Keep only recent event keys on this resident, never receipts or posts.
	if r.bbsEventExpiry == nil {
		r.bbsEventExpiry = make(map[residentBBSEventKey]time.Time)
	}
	for k, until := range r.bbsEventExpiry {
		if !now.Before(until) {
			delete(r.bbsEventExpiry, k)
		}
	}
	r.bbsEventExpiry[key] = now.Add(residentBBSDedupe)
	w.recordAIProfile(e.aiActor, "论坛发帖", residentBBSEventText(event))
	return true
}

func residentBBSEventText(event *ResidentBBSEvent) string {
	place := fmt.Sprintf("%s (%d,%d)", strings.TrimSpace(event.FloorName), event.X, event.Y)
	switch event.Kind {
	case questHelpEvent:
		if q := event.QuestHelp; q != nil && q.Reason == questHelpDefeat {
			return "求助：" + event.Target + "单人挑战" + q.Item + "战败，询问同伴的取胜条件"
		}
		return "求助：" + event.Target + "的任务准备"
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
			if item.Sold {
				continue
			}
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
		item := ResidentBBSItem{Price: entry.price, Quantity: max(1, entry.pile), Sold: entry.sold}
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
