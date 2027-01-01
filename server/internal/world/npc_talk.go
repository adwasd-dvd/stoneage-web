package world

import (
	"strings"
	"time"
	"unicode/utf8"

	"sa/server/internal/proto"
)

const directedTalkGap = 500 * time.Millisecond // client85 FIELD_BTN_PUSH_WAIT: strictly greater than 500 ms

// npcTalkResult reports effects of this invocation, not quest success. A
// reply, a new window and a landing can all occur without a transaction.
type npcTalkResult struct {
	Dispatched bool
	Text       bool
	Notice     bool
	Window     bool
	Landed     bool
}

type npcTalkObservation struct {
	target *entity
	result npcTalkResult
}

func (p *entity) sendNPCTalk(n *entity, text string) {
	p.client.Send(&proto.NpcTalk{ID: n.id, Name: n.name, Text: text})
	if obs := p.npcTalk; obs != nil && obs.target == n && strings.TrimSpace(text) != "" {
		obs.result.Text = true
	}
}

// TalkFromClient handles both wire forms. Legacy clicks still go through their
// own path. A directed click cannot be paired with a second legacy click in
// the same debounce interval, in either arrival order.
func (w *World) TalkFromClient(charID, npcID int, text string) {
	w.Do(func() { w.talkFromClient(w.players[charID], npcID, text) })
}

func (w *World) talkFromClient(p *entity, npcID int, text string) {
	if p == nil {
		return
	}
	now := w.now()
	if (text != "" || p.lastTalkDirected) && !p.lastTalkAt.IsZero() && now.Sub(p.lastTalkAt) <= directedTalkGap {
		return
	}
	if text == "" {
		p.lastTalkAt, p.lastTalkDirected = now, false
		w.legacyTalk(p, npcID)
		return
	}
	if !p.visible[npcID] {
		return
	}
	if n := w.npcTalkTarget(p, npcID, text); n != nil {
		// Admit before calling the handler: a failure after a side effect
		// must not also reopen this click's debounce interval.
		p.lastTalkAt, p.lastTalkDirected = now, true
		w.invokeNPCTalk(p, n, text)
	}
}

// talkToNPC is synchronous and must be called on the world goroutine. It does
// not announce the words to nearby players or offer them to any other NPC.
// Only the selected native handler decides whether to execute its action.
func (w *World) talkToNPC(p *entity, npcID int, text string) npcTalkResult {
	if n := w.npcTalkTarget(p, npcID, text); n != nil {
		return w.invokeNPCTalk(p, n, text)
	}
	return npcTalkResult{}
}

func (w *World) npcTalkTarget(p *entity, npcID int, text string) *entity {
	if p == nil || w.players[p.id] != p || p.client == nil || p.busy() || p.window != nil || p.npcTalk != nil || w.battleScreenOpen(p) {
		return nil
	}
	n := w.floors[p.floor][npcID]
	if n == nil || n.npc == nil || n.npc.Function == "" || n.hidden() || n.floor != p.floor {
		return nil
	}
	dist := chebyshev(p, n)
	if dist > 2 || text != "" && (dist == 0 || !utf8.ValidString(text) || utf8.RuneCountInString(text) > MaxChatRunes || w.now().Before(p.muteUntil)) {
		return nil
	}
	return n
}

func (w *World) invokeNPCTalk(p, n *entity, text string) npcTalkResult {
	entry := p.moveEpoch
	obs := npcTalkObservation{target: n, result: npcTalkResult{Dispatched: true}}
	p.npcTalk = &obs
	defer func() { p.npcTalk = nil }()
	p.cancelBridgeOffer()
	w.dispatchTalk(p, n, text)
	obs.result.Window = p.window != nil && p.window.npc == n.id
	obs.result.Landed = p.moveEpoch != entry
	return obs.result
}
