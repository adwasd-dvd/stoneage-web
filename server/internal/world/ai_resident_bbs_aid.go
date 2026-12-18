package world

import "time"

// The link lives only on this summon. Persist outcomes, never the donor,
// amount, private dialogue or an authorization to spend again.
type recruitmentAidPost struct {
	post     *ResidentBBSPost
	life     residentExperienceLife
	deadline time.Time
}

const (
	aidFunded  = "funded"
	aidStocked = "stocked"
	aidJoined  = "joined"
)

func (w *World) postRecruitmentAid(peer, leader *entity) {
	req := w.residentRecruitments[leader]
	if req == nil || leader.aiActor != nil || !w.recruitmentAidAllowed(leader, peer) {
		return
	}
	until := peer.aiActor.resident.recruitmentFundsUntil
	event := &ResidentBBSEvent{Kind: ResidentBBSEventSupplies, Floor: peer.floor, X: peer.x, Y: peer.y, Target: "回复药", Until: until.Unix()}
	if !w.postResidentBBSEvent(peer, residentBBSBoardHelp, event) {
		return
	}
	posts := w.aiActors.bbs.posts
	if req.aidPosts == nil {
		req.aidPosts = make(map[*entity]recruitmentAidPost)
	}
	req.aidPosts[peer] = recruitmentAidPost{post: posts[len(posts)-1], life: residentExperienceLifeOf(peer), deadline: until}
	w.recordAIProfile(peer.aiActor, "真人合作", "应真人召集，在论坛发帖求助回复药")
}

func (w *World) noteRecruitmentAid(leader, peer *entity, stage string) {
	req := w.residentRecruitments[leader]
	if req == nil {
		return
	}
	link, ok := req.aidPosts[peer]
	if !ok {
		return
	}
	p := link.post
	now := w.now()
	if w.residentBBSPost(p.ID) != p || peer.aiActor == nil || peer.aiActor.resident == nil || p.Author != peer.aiActor.key ||
		peer.aiActor.resident.recruitmentLeader != leader || w.players[peer.id] != peer || w.players[leader.id] != leader ||
		residentExperienceLifeOf(peer) != link.life || p.Event.AidClosed || !now.Before(req.until) || !now.Before(req.coming[peer]) {
		return
	}
	var receipt string
	switch stage {
	case aidFunded:
		receipt = "真人队长的购药支援已到账"
		if p.Event.Aid != "" || !now.Before(link.deadline) || !link.deadline.Equal(peer.aiActor.resident.recruitmentFundsUntil) {
			return
		}
	case aidStocked:
		receipt = "收到真人队长支援后买到回复药"
		if p.Event.Aid != aidFunded || w.recoveryItemSlot(peer) < 0 {
			return
		}
	case aidJoined:
		receipt = "带着回复药加入真人队长的队伍"
		if p.Event.Aid != aidStocked || peer.party == nil || peer.party != leader.party || peer.aiActor.owner != leader || w.recoveryItemSlot(peer) < 0 {
			return
		}
		p.Event.AidClosed = true
	default:
		return
	}
	p.Event.Aid = stage
	w.recordAIProfile(peer.aiActor, "真人合作", receipt)
	w.saveResidentBBSPost(p)
}

// End the listing even if a summons was cancelled. Lack of a receipt is
// unknown, not evidence that buying medicine or helping a teammate failed.
func (w *World) closeRecruitmentAid(req *residentRecruitment, peer *entity) {
	link, ok := req.aidPosts[peer]
	if !ok {
		return
	}
	delete(req.aidPosts, peer)
	if p := link.post; w.residentBBSPost(p.ID) == p && !p.Event.AidClosed {
		p.Event.AidClosed = true
		w.saveResidentBBSPost(p)
	}
}

// A previous outcome is evidence about cooperation only. Never infer
// today's price, a transfer, or the identity of a donor from a post.
func (w *World) recentRecruitmentAid(peer *entity) bool {
	if !w.residentBBSEnabled() {
		return false
	}
	now := w.now()
	for _, post := range w.aiActors.bbs.posts {
		if post == nil || post.Version != 1 || post.ID <= 0 || post.Line != w.aiActors.line || post.Board != residentBBSBoardHelp ||
			post.Author == "" || post.Author == peer.aiActor.key || post.Failed != 0 || post.Poor != 0 {
			continue
		}
		ev := post.Event
		age := now.Sub(time.Unix(post.Created, 0))
		if age >= 0 && age < residentBBSFresh && ev != nil && ev.Kind == ResidentBBSEventSupplies && ev.Target == "回复药" &&
			ev.AidClosed && ev.Aid == aidJoined && ev.Floor == peer.floor && ev.Level == peer.char.Level {
			return true
		}
	}
	return false
}
