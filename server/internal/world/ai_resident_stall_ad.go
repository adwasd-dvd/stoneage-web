package world

import (
	"slices"
	"time"

	"sa/server/internal/data"
)

// The only binding between an ad and a native stall lives on that stall.
// A reloaded post, a recycled board slot or a new stall at the same
// coordinates cannot authorize a purchase. No ad extends the stall timer.
type residentStallAd struct {
	due   time.Time
	post  *ResidentBBSPost
	steps map[string]int // bounded per visitor and discarded with the stall
}

func (w *World) residentStallStockValid(e *entity) bool {
	for _, v := range e.stall.entries {
		if v.sold {
			continue
		}
		if v.price <= 0 {
			return false
		}
		if v.kind == 1 {
			if e.pets.Ride == v.slot || vendorPetOffer(e, v) == nil {
				return false
			}
		} else if it := e.inv[v.slot]; it == nil || it.ID != v.itemID || it.count() != v.pile || it.QuestReward {
			return false
		}
	}
	return !w.vendorSoldOut(e)
}

func (w *World) advertiseResidentStall(e *entity, now time.Time) {
	ad := e.stall.ad
	if ad.due.IsZero() || now.Before(ad.due) {
		return
	}
	ad.due = time.Time{}
	if !w.residentBBSEnabled() || !isResidentVendorActor(e) || e.aiActor.owner != nil || !w.residentStallStockValid(e) {
		return
	}
	until := e.aiActor.resident.vendorUntil.Unix()
	if until <= now.Unix() {
		return
	}
	ev := w.residentBBSStallEvent(e)
	if ev == nil || len(ev.Items) != len(e.stall.entries) {
		return
	}
	ev.Until, ev.StallState, ev.Advertised = until, "open", true
	bbs := w.aiActors.bbs
	// Reopening an identical unsold listing can refresh the original notice
	// in place. It doesn't bump its date, clear deduplication or award points.
	for i := len(bbs.posts) - 1; i >= 0; i-- {
		p := bbs.posts[i]
		if p.Board != residentBBSBoardTrade || p.Author != e.aiActor.key {
			continue
		}
		old := p.Event
		age := now.Sub(time.Unix(p.Created, 0))
		if p.Version == 1 && p.Seq >= 0 && age >= 0 && age < residentBBSDedupe && bbs.uniquePostID(i) && p.Line == w.aiActors.line &&
			old != nil && old.Kind == ResidentBBSEventStall && old.Advertised && old.StallState == "closed" && slices.Equal(old.Items, ev.Items) {
			ev.FloorName = w.assistFloorName(ev.Floor)
			p.Event = ev
			ad.post = p
			w.saveResidentBBSPost(p)
			return
		}
		break
	}
	if w.postResidentBBSEvent(e, residentBBSBoardTrade, ev) {
		ad.post = bbs.posts[len(bbs.posts)-1]
	}
}

func (w *World) liveResidentStallPost(e *entity) *ResidentBBSPost {
	ad := e.stall.ad
	if ad == nil || ad.post == nil {
		return nil
	}
	p := ad.post
	if w.residentBBSPost(p.ID) != p || p.Event.StallState != "open" {
		return nil
	}
	return p
}

func (w *World) closeResidentStallAd(e *entity) {
	if e.stall.ad != nil {
		e.stall.ad.due = time.Time{}
	}
	if p := w.liveResidentStallPost(e); p != nil {
		p.Event.StallState = "closed"
		w.saveResidentBBSPost(p)
	}
}

func (w *World) updateResidentStallAd(e *entity) {
	if p := w.liveResidentStallPost(e); p != nil {
		for i, v := range e.stall.entries {
			p.Event.Items[i].Sold = v.sold
		}
		if w.vendorSoldOut(e) {
			p.Event.StallState = "sold"
		}
		w.saveResidentBBSPost(p)
	}
}

// Keep nearby browsing independent of the forum. Only a live notice may
// expand the radius. Recheck the actual offer on every step, including
// the last one, before the ordinary adjacent vendor handshake.
const residentAdSteps = 20

func (w *World) residentVendorPathLimit(buyer, seller *entity, now time.Time) int {
	if seller == buyer || seller.stall == nil || seller.stall.who != nil || seller.hidden() || seller.floor != buyer.floor || activeWalkGear(seller).item != nil {
		return 0
	}
	d := chebyshev(buyer, seller)
	if d == 0 || d > residentAdSteps || isResidentVendorActor(seller) && !now.Before(seller.aiActor.resident.vendorUntil) {
		return 0
	}
	ad := seller.stall.ad
	if ad == nil || ad.post == nil {
		if d > 5 {
			return 0
		}
		return 8
	}
	p := w.liveResidentStallPost(seller)
	if p == nil || p.Author != seller.aiActor.key || p.Line != w.aiActors.line || p.Board != residentBBSBoardTrade {
		return 0
	}
	ev := p.Event
	if !ev.Advertised || ev.Kind != ResidentBBSEventStall || ev.Floor != seller.floor || ev.X != seller.x || ev.Y != seller.y ||
		now.Unix() < p.Created || now.Unix() >= ev.Until || seller.aiActor.resident.vendorUntil.Unix() != ev.Until ||
		!w.residentStallStockValid(seller) {
		return 0
	}
	if current := w.residentBBSStallEvent(seller); current == nil || !slices.Equal(current.Items, ev.Items) {
		return 0
	}
	// Leave time to settle after reaching the adjacent tile.
	remaining := time.Unix(ev.Until, 0).Sub(now)
	limit := min(residentAdSteps-ad.steps[buyer.aiActor.key], 1+int(remaining/residentStepGap))
	if d > limit {
		return 0
	}
	return limit
}

// Do not pay twice for an upgrade that is already waiting to be equipped.
func residentOwnsStallUpgrade(buyer *entity, v vendorEntry) bool {
	if v.kind != 0 {
		return false
	}
	for _, it := range buyer.inv[data.EquipSlots:] {
		if it != nil && it.ID == v.itemID {
			return true
		}
	}
	return false
}
