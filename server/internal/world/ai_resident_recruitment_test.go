package world

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestResidentRecruitmentHumanPriorityAndNativePartyCapacity(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, "招募甲", fishingVillage, x, y)
	char.Level = 30
	client := &fakeClient{}
	w.Enter(char, client)
	id := int(char.ID)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 7); err != nil {
			t.Error(err)
			return
		}
		w.RecordAIHistory = true
		w.aiActors.adaptiveTraining = true
		now := w.now()
		w.now = func() time.Time { return now }
		w.aiActors.nextTick = now.Add(time.Hour)
		leader := w.players[id]
		leader.fs |= fsParty | fsTell
		leader.char.Gold = 1000
		var peers []*entity
		for i := range 7 {
			peer := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles+i], leader, 4)
			if peer == nil {
				t.Error("fixture needs seven nearby residents")
				return
			}
			peer.char.Level, peer.char.HP, peer.char.Gold = 31, -1, 0
			_, peer.char.MP = w.maxHPMP(peer)
			peer.aiActor.medic = false
			peer.fs |= fsTell | fsParty
			peers = append(peers, peer)
		}
		residentLeader := peers[0]
		w.startResidentScript(residentLeader, &activities.Script{ID: "recruit-quest", Code: [][]string{
			{"set", "召集居民", "2", "陪任务"}, {"set", "原地保护", "1"}, {"delay", "1000"},
		}})
		if !w.stepResidentScript(residentLeader) || w.residentRecruitments[residentLeader] == nil ||
			w.residentRecruitments[residentLeader].purpose != "quest" {
			t.Error("ordinary resident script did not reach the shared recruitment")
		}
		if reason := w.startResidentRecruitment(leader, 5, "train"); reason == "" {
			t.Error("recruitment accepted more than the four empty native slots")
		}
		peers[1].char.Level = 60
		w.startResidentScript(peers[2], &activities.Script{ID: "keep-task", Code: [][]string{{"delay", "1000"}}})
	})
	w.AssistPartyRecruit(id, proto.AssistPartyRecruit{Action: "start", Count: 4, Purpose: "train"})
	w.Do(func() {
		checkJoin := func(peer *entity, human bool) {
			t.Helper()
			var joins []string
			for _, event := range peer.aiActor.history {
				if event.Kind == "组队" && strings.HasSuffix(event.Text, "级召集并在渔村入队") {
					joins = append(joins, event.Text)
				}
			}
			// The same responders join the player first, then a resident leader.
			if len(joins) == 0 || joins[0] != "响应真人第 1 级召集并在渔村入队" || human && len(joins) != 1 || !human && (len(joins) != 2 || !strings.HasPrefix(joins[1], "响应第 ")) {
				t.Errorf("wrong join receipts for human=%v: %v", human, joins)
			}
		}
		leader := w.players[id]
		req := w.residentRecruitments[leader]
		if req == nil {
			t.Error("human native message entry failed to start")
			return
		}
		leader.trade = &trade{}
		w.tickResidentRecruitments(w.now())
		leader.trade = nil
		if w.residentRecruitments[leader] != req {
			t.Error("native trading must not discard an active recruitment")
			return
		}
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		busy := w.aiActors.profiles[aiCompanionProfiles+2].entity
		farLevel := w.aiActors.profiles[aiCompanionProfiles+1].entity
		if w.chooseResidentRecruitment(busy) != nil || w.chooseResidentRecruitment(farLevel) != nil {
			t.Error("resident task or level mismatch was ignored")
		}
		for i := 3; i < 7; i++ {
			peer := w.aiActors.profiles[aiCompanionProfiles+i].entity
			if i == 3 {
				peer.aiActor.medic = true
				peer.inv = &inventory{}
			}
			if best := w.chooseResidentRecruitment(peer); best != leader {
				t.Error("an eligible human invitation did not outrank the resident invitation")
				return
			}
			for j := 0; j < 20 && peer.party == nil; j++ {
				now = now.Add(2 * time.Second)
				peer.stepTokens = StepBurst
				w.stepResidentRecruitment(peer)
			}
			if peer.party == nil || peer.party != leader.party || peer.aiActor.owner != leader {
				t.Errorf("resident %d did not reach and join the original native party", i)
				return
			}
			checkJoin(peer, true)
		}
		if req.joined != 4 || residentRecruitmentSlots(leader) != 0 || w.residentRecruitments[leader] != nil ||
			busy.aiActor.resident.script == nil {
			t.Error("expected full native party, a finished recruitment and unchanged unrelated script")
		}
		ready, fundingRequests := false, 0
		for _, msg := range client.take() {
			if state, ok := msg.(*proto.AssistPartyRecruitStatus); ok && state.State == "ready" && state.Joined == 4 {
				ready = true
			}
			if chat, ok := msg.(*proto.ChatMsg); ok && chat.Channel == "tell" &&
				chat.Text == "我的回复药用完了。能在辅助的队伍页支援一点补给吗？" {
				fundingRequests++
			}
		}
		if !ready {
			t.Error("player did not receive the real recruitment completion")
		}
		if fundingRequests != 1 || leader.char.Gold != 1000 {
			t.Errorf("resident should ask once without deducting gold; asks=%d gold=%d", fundingRequests, leader.char.Gold)
		}

		residentLeader := w.aiActors.profiles[aiCompanionProfiles].entity
		run := residentLeader.aiActor.resident.script
		if run == nil || !w.stepResidentScript(residentLeader) || run.pc != 1 || run.protect {
			t.Error("resident script should wait at the following line until its own recruits have arrived")
			return
		}
		for i := 4; i <= 5; i++ {
			peer := w.aiActors.profiles[aiCompanionProfiles+i].entity
			w.releaseCompanion(peer.aiActor)
			peer.aiActor.resident.intent.Goal = "social"
			for j := 0; j < 20 && peer.party == nil; j++ {
				now = now.Add(time.Second)
				peer.stepTokens = StepBurst
				w.stepResidentRecruitment(peer)
			}
			if peer.party == nil || peer.party != residentLeader.party || peer.aiActor.owner != residentLeader {
				t.Error("the resident script did not assemble a native resident-led party")
				return
			}
			checkJoin(peer, false)
		}
		if w.residentRecruitments[residentLeader] != nil || !w.stepResidentScript(residentLeader) || !run.protect {
			t.Error("the same resident script must resume behind the completed native gathering")
		}
	})
}

func TestHumanRecruitmentLearnsNativeWalkOnlyAfterPracticeExperience(t *testing.T) {
	w, db, game := setup(t)
	start := assistRoutePoint{100, 509, 592}
	char := newChar(t, db, "带队学习", start.Floor, start.X, start.Y)
	char.Level, char.Vital, char.Str, char.Tgh, char.Dex = 5, 500, 500, 500, 500
	w.Enter(char, &fakeClient{})
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		clock := w.now
		now := clock()
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		leader := w.players[int(char.ID)]
		leader.char.HP = -1
		peer := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], leader, 1)
		if peer == nil {
			t.Error("could not place a nearby resident")
			return
		}
		w.attachCompanion(leader, peer.aiActor)
		peer.aiActor.resident.recruitmentLearning = true
		peer.char.Level, peer.char.Vital, peer.char.Str, peer.char.Tgh, peer.char.Dex = 5, 500, 500, 500, 500
		peer.char.HP = -1
		steps := w.searchAIResidentPath(leader, leader.x, leader.y, aiWaypoint{x: 534, y: 604}, 64)
		if len(steps) < 4 {
			t.Error("expected a real public walking path")
			return
		}
		var area *data.EncountArea
		for i, dir := range steps {
			now = now.Add(time.Second)
			leader.stepTokens = StepBurst
			w.movePlayer(leader, leader.x, leader.y, dir)
			if i >= 3 {
				area = game.Battle.AreaAt(leader.floor, leader.x, leader.y)
				if area != nil {
					break
				}
			}
		}
		if len(w.learnedJourneys) != 0 || len(w.learnedRoutes) != 0 {
			t.Error("an unverified walk must not be added to the shared catalogue")
		}
		if area == nil {
			t.Error("walk must end inside an original encounter region")
			return
		}
		w.Rules.ShareExp = true
		before := peer.char.Exp
		w.startWildBattle(leader, area, wildEncounterWalking)
		if leader.fight == nil || peer.fight == nil || leader.fight.room != peer.fight.room {
			t.Error("native encounter must include the human and recruited resident")
			return
		}
		for i := 0; i < 20 && leader.fight != nil; i++ {
			room := leader.fight.room
			for _, foe := range room.b.F[battle.SideOffset:] {
				if !foe.Alive() {
					continue
				}
				for _, member := range room.members {
					member.fight.cmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
					member.fight.petCmd = &battle.Command{Kind: battle.Attack, Target: foe.Slot}
				}
				w.tryResolve(room)
				break
			}
		}
		if leader.fight != nil || peer.char.Exp <= before || len(w.learnedJourneys) != 1 || len(w.learnedRoutes) != 1 {
			t.Error("native team victory must award experience and publish a route reusable by both entries")
		}
	})
}

func TestResidentRecruitmentPreservesNativeRecallAndExpires(t *testing.T) {
	w, db, game := setup(t)
	x, y := walkableAt(t, game, fishingVillage)
	char := newChar(t, db, "招募乙", fishingVillage, x, y)
	char.Level = 30
	client := &fakeClient{}
	w.Enter(char, client)
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		now := w.now()
		clock := w.now
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		leader := w.players[int(char.ID)]
		leader.fs |= fsParty
		peer := w.placeAIActor(w.aiActors.profiles[aiCompanionProfiles], 10006, 25, 50)
		if peer == nil {
			t.Error("could not place remote resident")
			return
		}
		peer.char.Level, peer.char.Hometown, peer.char.Elder = 30, 1, -1
		paper := game.Items[2507]
		peer.inv[9] = w.newItem(paper)
		if reason := w.startResidentRecruitment(leader, 2, "quest"); reason != "" {
			t.Error(reason)
			return
		}
		if w.stepResidentRecruitment(peer) || peer.floor != 10006 || w.countItem(peer, paper.ID) != 1 {
			t.Error("remote recruitment bypassed the protected paper")
			return
		}
		peer.inv[9] = nil
		if !w.stepResidentRecruitment(peer) || peer.floor != fishingElderHouse {
			t.Errorf("legal recall should go to the recorded fishing elder, floor %d", peer.floor)
			return
		}
		now = now.Add(residentRecruitmentWindow)
		w.tickResidentRecruitments(now)
		if w.residentRecruitments[leader] != nil || peer.aiActor.resident.recruitmentLeader != nil || peer.party != nil {
			t.Error("expired recruitment held the resident or forced a remote join")
		}
	})
}

func TestResidentRecruitmentAidUsesNativeTradeAndPersistsOnlyOnConfirmation(t *testing.T) {
	for _, mode := range []string{"forum burst", "approach", "cancel", "full before", "full after lock", "expired after lock", "gap", "covered", "funds after lock"} {
		t.Run(mode, func(t *testing.T) {
			w, db, _ := setup(t)
			verifyResidentRecruitmentAid(t, w, db, mode)
			if w.Panics() != 0 {
				t.Fatal("world recovered during aid scenario")
			}
		})
	}
	t.Run("original", func(t *testing.T) {
		w, db, _ := setup(t)
		verifyResidentRecruitmentAid(t, w, db, "")
	})
	t.Run("fishing_area_pack", func(t *testing.T) {
		w, db, _ := trainingCampaignTestWorld(t)
		verifyResidentRecruitmentAid(t, w, db, "")
	})
}

func verifyResidentRecruitmentAid(t *testing.T, w *World, db store.Store, mode string) {
	t.Helper()
	shop := findNPC(t, w, "ItemShop", "ss_2005_15_7")
	door := w.fishingResidentCircuit().enterClinic[0]
	char := newChar(t, db, "资助验收", fishingVillage, door.x, door.y-1)
	char.Level, char.Gold = 30, 1000
	client := &fakeClient{}
	w.Enter(char, client)
	var peerID int
	initial := 0
	var post *ResidentBBSPost
	priorPosts := 0
	checkReceipts := func(peer *entity, n int) {
		t.Helper()
		want := []string{"应真人召集，在论坛发帖求助回复药", "真人队长的购药支援已到账", "收到真人队长支援后买到回复药", "带着回复药加入真人队长的队伍"}
		i := 0
		for _, ev := range peer.aiActor.history {
			if ev.Kind != "真人合作" {
				continue
			}
			if i >= n || ev.Text != want[i] {
				t.Fatalf("unexpected cooperation receipt at %d", i)
			}
			i++
		}
		if i != n {
			t.Fatalf("got %d cooperation receipts, want %d", i, n)
		}
	}
	w.Do(func() {
		w.RecordAIHistory = true
		if err := w.LoadAIActors(t.Context(), 1, 1); err != nil {
			t.Error(err)
			return
		}
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = w.now().Add(time.Hour)
		leader := w.players[int(char.ID)]
		leader.fs |= fsParty
		leader.fs &^= fsTell
		radius := 1
		if mode == "approach" {
			radius = 3
		}
		peer := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], leader, radius)
		if peer == nil {
			t.Error("could not place a nearby resident")
			return
		}
		peerID = peer.id
		peer.char.Level, peer.char.HP, peer.char.Gold = char.Level, -1, 0
		_, peer.char.MP = w.maxHPMP(peer)
		peer.aiActor.medic, peer.inv = true, &inventory{}
		if reason := w.startResidentRecruitment(leader, 2, "train"); reason != "" {
			t.Error(reason)
			return
		}
		if mode == "gap" || mode == "covered" || mode == "funds after lock" {
			cost := w.recruitmentMedicinePrice(peer)
			if cost < 2 {
				t.Fatal("need a priced medicine")
			}
			initial = w.residentProtectedGold(peer) + cost - 1
			peer.char.Gold = initial
			if mode == "covered" {
				peer.char.Gold++
				w.stepResidentRecruitment(peer)
				if !peer.aiActor.resident.recruitmentFundsUntil.IsZero() || len(w.aiActors.bbs.posts) != 0 {
					t.Error("solvent resident asked for funds")
				}
				return
			}
		}
		if mode == "full before" {
			fillAidBag(w, peer)
			w.stepResidentRecruitment(peer)
			if !peer.aiActor.resident.recruitmentFundsUntil.IsZero() || len(w.aiActors.bbs.posts) != 0 || w.recruitmentAidAllowed(leader, peer) {
				t.Error("full bag requested medicine money")
			}
			checkReceipts(peer, 0)
			return
		}
		if mode == "forum burst" {
			// Simulate a resident who just advertised a stall on a busy line.
			if !w.postResidentBBSEvent(peer, residentBBSBoardTrade, stallEvent(peer)) {
				t.Error("failed to publish a trade event before the aid request")
				return
			}
			for range 12 {
				w.publishResidentBBS(&ResidentBBSPost{Board: residentBBSBoardTeam, Created: w.now().Unix(), Author: "other", Event: &ResidentBBSEvent{Kind: ResidentBBSEventPair}})
			}
			priorPosts = len(w.aiActors.bbs.posts)
		}
		w.stepResidentRecruitment(peer)
		req := w.residentRecruitments[leader]
		post = req.aidPosts[peer].post
		if post == nil || post.Event == nil || post.Event.Aid != "" {
			t.Error("no pending aid post")
			peerID = 0
			return
		}
		if mode == "approach" {
			until := peer.aiActor.resident.recruitmentFundsUntil
			if chebyshev(peer, leader) != 3 || until.IsZero() {
				t.Error("expected request three tiles away")
				return
			}
			ox, oy := leader.x, leader.y
			for range 8 {
				peer.stepTokens = StepBurst
				w.stepResidentRecruitment(peer)
				if chebyshev(peer, leader) <= 1 {
					break
				}
			}
			if chebyshev(peer, leader) != 1 || leader.x != ox || leader.y != oy || leader.trade != nil || peer.trade != nil || peer.party != nil || leader.char.Gold != 1000 || peer.aiActor.resident.recruitmentFundsUntil != until || req.aidPosts[peer].post != post {
				t.Errorf("did not approach in original aid window: distance=%d", chebyshev(peer, leader))
				peerID = 0
				return
			}
			checkReceipts(peer, 1)
		}
		before := peer.char.Trans
		peer.char.Trans++
		w.noteRecruitmentAid(leader, peer, aidFunded)
		peer.char.Trans = before
		delete(req.coming, peer)
		w.noteRecruitmentAid(leader, peer, aidFunded)
		req.coming[peer] = w.now().Add(summonArrivalWait)
		clock := w.now
		w.now = func() time.Time { return peer.aiActor.resident.recruitmentFundsUntil }
		w.noteRecruitmentAid(leader, peer, aidFunded)
		w.now = clock
		w.noteRecruitmentAid(leader, peer, aidJoined)
		if post.Event.Aid != "" {
			t.Error("stale or out-of-order receipt accepted")
		}
	})
	if peerID == 0 {
		t.Fatal("recruitment aid fixture did not start")
	}
	if mode == "full before" || mode == "covered" {
		return
	}
	hasAidStatus := false
	for _, msg := range client.take() {
		if status, ok := msg.(*proto.AssistPartyRecruitStatus); ok && status.AidResidentID == peerID {
			hasAidStatus = true
			break
		}
	}
	if !hasAidStatus {
		t.Fatal("the team panel must receive the aid prompt even with private messages disabled")
	}
	id := int(char.ID)
	if mode == "cancel" {
		w.Do(func() {
			leader, peer := w.players[id], w.players[peerID]
			req := w.residentRecruitments[leader]
			// The same leader and resident cannot update an old post from a new call.
			w.residentRecruitments[leader] = &residentRecruitment{coming: req.coming, until: req.until}
			w.noteRecruitmentAid(leader, peer, aidFunded)
			w.residentRecruitments[leader] = req
			w.finishResidentRecruitment(leader, "cancelled", "")
			w.noteRecruitmentAid(leader, peer, aidFunded)
			checkReceipts(peer, 1)
			if post.Event.Aid != "" || !post.Event.AidClosed || len(req.aidPosts) != 0 || post.Scored || post.Failed != 0 || leader.char.Gold != 1000 {
				t.Error("cancellation should close the listing without an outcome")
			}
		})
		return
	}
	open := proto.AssistPartyRecruit{Action: "aid", ResidentID: peerID}
	w.AssistPartyRecruit(id, open)
	price := 0
	w.Do(func() {
		peer := w.players[peerID]
		price = w.recruitmentMedicinePrice(peer)
		if price <= 0 || price > residentRecruitmentAidMax || peer.char.Gold != initial || w.recoveryItemSlot(peer) >= 0 {
			t.Fatal("missing or mutating medicine quote")
		}
		village, clinic := w.floors[fishingVillage], w.floors[fishingClinic]
		w.floors[fishingVillage], w.floors[fishingClinic] = nil, nil
		empty := w.recruitmentMedicinePrice(peer)
		w.floors[fishingVillage], w.floors[fishingClinic] = village, clinic
		if empty != 0 {
			t.Fatal("quoted absent pharmacy")
		}
	})
	quoted := false
	for _, m := range client.take() {
		if chat, ok := m.(*proto.ChatMsg); ok && strings.Contains(chat.Text, fmt.Sprintf("最低 %d 石币", price)) {
			quoted = true
			if initial > 0 && !strings.Contains(chat.Text, "还差 1 石币") {
				t.Error("missing gap hint")
			}
			if strings.Contains(chat.Text, "论坛") {
				t.Error("pending post treated as success")
			}
		}
	}
	if !quoted {
		t.Error("no private price message")
	}
	w.Trade(id, "gold", 0, residentRecruitmentAidMax+1)
	w.Do(func() {
		leader, peer := w.players[id], w.players[peerID]
		if leader.trade != nil || peer.char.Gold != initial || leader.char.Gold != 1000 {
			t.Error("oversized aid should be rejected without changing either balance")
		}
	})
	w.AssistPartyRecruit(id, open)
	gift := 50
	if initial > 0 {
		gift = 1
	}
	w.Trade(id, "gold", 0, gift)
	w.Trade(id, "ok", 0, 0)
	w.Trade(id, "lock", 0, 0)
	w.Do(func() {
		leader, peer := w.players[id], w.players[peerID]
		if post.Event.Aid != "" {
			t.Error("lock alone marked funded")
		}
		checkReceipts(peer, 1)
		if leader.trade == nil || peer.char.Gold != initial || leader.char.Gold != 1000 {
			t.Error("locking the correct aid should not deduct any funds")
		}
	})
	if mode == "full after lock" || mode == "expired after lock" || mode == "funds after lock" {
		w.Do(func() {
			leader, peer := w.players[id], w.players[peerID]
			if mode == "funds after lock" {
				initial++
				peer.char.Gold++
			} else if mode == "full after lock" {
				fillAidBag(w, peer)
			} else {
				w.residentRecruitments[leader].coming[peer] = w.now()
			}
		})
		w.Trade(id, "ok", 0, 0)
		w.Do(func() {
			leader, peer := w.players[id], w.players[peerID]
			if leader.trade != nil || peer.char.Gold != initial || leader.char.Gold != 1000 || post.Event.Aid != "" {
				t.Error("invalidated aid settled or left trade open")
			}
			checkReceipts(peer, 1)
		})
		return
	}
	w.Trade(id, "ok", 0, 0)
	w.AssistPartyRecruit(id, open)
	w.Do(func() {
		leader, peer := w.players[id], w.players[peerID]
		if post.Event.Aid != aidFunded || post.Event.AidClosed {
			t.Error("settlement must record funding only")
		}
		if leader.trade != nil || leader.char.Gold != 1000-gift || peer.char.Gold != initial+gift ||
			peer.aiActor.resident.recruitmentAidBudget != gift {
			t.Errorf("expected one completed gift, player=%d resident=%d", leader.char.Gold, peer.char.Gold)
		}
	})
	saved, err := db.GetCharacter(t.Context(), char.AccountID, char.ID)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Gold != 1000-gift {
		t.Errorf("completed gift was not saved, gold=%d", saved.Gold)
	}
	w.Do(func() {
		leader, peer := w.players[id], w.players[peerID]
		_, offer := w.aiMedicineOffer(peer, []*entity{shop})
		if offer.price <= 0 || offer.price > max(gift, w.residentDiscretionaryGold(peer)) || initial == 0 && w.residentDiscretionaryGold(peer) != 0 {
			t.Error("expected a pharmacy offer within the available budget")
			return
		}
		clock := w.now
		// The donation window has elapsed. The same summon is still active.
		now := clock().Add(31 * time.Second)
		w.now = func() time.Time { return now }
		defer func() { w.now = clock }()
		w.Rules.EncounterRate = 0
		stocked := false
		visitedClinic := false
		for i := 0; i < 130 && peer.party == nil; i++ {
			now = now.Add(time.Second)
			peer.stepTokens = StepBurst
			w.stepResidentRecruitment(peer)
			visitedClinic = visitedClinic || peer.floor == fishingClinic
			if post.Event.Aid == aidStocked {
				if w.recoveryItemSlot(peer) < 0 || peer.party != nil {
					t.Error("wrong medicine receipt")
				}
				stocked = true
			}
		}
		if offer.price != price {
			t.Errorf("quoted %d bought %d", price, offer.price)
		}
		t.Logf("quoted=%d bought=%d stage=%s", price, offer.price, post.Event.Aid)
		if w.recentRecruitmentAid(peer) {
			t.Error("read own precedent")
		}
		reader, profile := *peer, *peer.aiActor
		profile.key = "another-reader"
		reader.aiActor = &profile
		if !w.recentRecruitmentAid(&reader) {
			t.Error("peer did not see verified precedent")
		}
		reader.char.Level++
		if w.recentRecruitmentAid(&reader) {
			t.Error("wrong level")
		}
		reader.char.Level--
		reader.floor++
		if w.recentRecruitmentAid(&reader) {
			t.Error("wrong map")
		}
		reader.floor--
		for _, stage := range []string{"", aidFunded, aidStocked} {
			post.Event.Aid = stage
			if w.recentRecruitmentAid(&reader) {
				t.Errorf("accepted incomplete %s", stage)
			}
		}
		post.Event.Aid = aidJoined
		now = now.Add(residentBBSFresh)
		if w.recentRecruitmentAid(&reader) {
			t.Error("expired precedent")
		}
		now = now.Add(-residentBBSFresh)
		checkReceipts(peer, 4)
		if !stocked || post.Event.Aid != aidJoined || !post.Event.AidClosed || post.Scored || len(w.aiActors.bbs.posts) != priorPosts+1 {
			t.Errorf("missing forum receipts stocked=%t event=%+v", stocked, post.Event)
		}
		if initial > 0 && peer.char.Gold != w.residentProtectedGold(peer) {
			t.Error("spent reserve")
		}
		if !visitedClinic || peer.floor != fishingVillage || peer.party == nil || peer.party != leader.party ||
			peer.char.Gold != initial+gift-offer.price || w.recoveryItemSlot(peer) < 0 ||
			peer.aiActor.resident.recruitmentAidBudget != max(0, gift-offer.price) {
			t.Errorf("expected native clinic purchase then village join: clinic=%v floor=%d gold=%d medicine=%t joined=%t",
				visitedClinic, peer.floor, peer.char.Gold, w.recoveryItemSlot(peer) >= 0, peer.party != nil)
		}
	})
	if !w.Flush(time.Minute) {
		t.Fatal("aid post flush")
	}
	raw, err := db.GetKV(t.Context(), residentBBSKey(post.Line, post.Board, post.Seq))
	var savedPost ResidentBBSPost
	if err != nil || json.Unmarshal([]byte(raw), &savedPost) != nil || savedPost.Event == nil || savedPost.Event.Aid != aidJoined || strings.Contains(raw, char.Name) {
		t.Fatal("missing or nonprivate receipt")
	}
}

func fillAidBag(w *World, peer *entity) {
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		peer.inv[i] = w.newItem(w.game.Items[11899])
		peer.inv[i].QuestReward = true
	}
}

func TestResidentRecruitmentAidTarget(t *testing.T) {
	w, db, _ := setup(t)
	door := w.fishingResidentCircuit().enterClinic[0]
	char := newChar(t, db, "队长", fishingVillage, door.x, door.y-1)
	char.Level, char.Gold = 30, 1000
	client := &fakeClient{}
	w.Enter(char, client)
	done := false
	w.Do(func() {
		if err := w.LoadAIActors(t.Context(), 1, 2); err != nil {
			t.Error(err)
			return
		}
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		w.aiActors.adaptiveTraining = true
		w.aiActors.nextTick = w.now().Add(time.Hour)
		leader := w.players[int(char.ID)]
		leader.char.Gold = 1000
		leader.fs |= fsParty
		leader.fs &^= fsTell
		if len(w.aiActors.profiles) < aiCompanionProfiles+2 {
			t.Error("missing responders")
			return
		}
		a := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles], leader, 1)
		b := w.spawnAIActor(w.aiActors.profiles[aiCompanionProfiles+1], leader, 1)
		if a == nil || b == nil {
			t.Error("two responders required")
			return
		}
		if a.id > b.id {
			a, b = b, a
		}
		for _, p := range []*entity{a, b} {
			p.char.Level, p.char.HP = char.Level, -1
			_, p.char.MP = w.maxHPMP(p)
			p.aiActor.medic, p.inv = true, &inventory{}
		}
		price := w.recruitmentMedicinePrice(a)
		if price < 2 || w.recruitmentMedicinePrice(b) != price {
			t.Error("missing reachable quote")
			return
		}
		a.char.Gold = w.residentProtectedGold(a) + price - 1
		b.char.Gold = w.residentProtectedGold(b) + price - 2
		w.publishResidentBBS(&ResidentBBSPost{Board: residentBBSBoardHelp, Author: "unrelated-medic", AuthorName: "先例作者", Created: w.now().Unix(), Event: &ResidentBBSEvent{Kind: ResidentBBSEventSupplies, Target: "回复药", Floor: fishingVillage, Level: char.Level, Aid: aidJoined, AidClosed: true}})
		if reason := w.startResidentRecruitment(leader, 2, "train"); reason != "" {
			t.Error(reason)
			return
		}
		req := w.residentRecruitments[leader]
		for _, p := range []*entity{a, b} {
			if !w.stepResidentRecruitment(p) || !w.recruitmentAidAllowed(leader, p) {
				t.Error("missing request")
				return
			}
		}
		lastStatus := func() *proto.AssistPartyRecruitStatus {
			var last *proto.AssistPartyRecruitStatus
			for _, m := range client.take() {
				if status, ok := m.(*proto.AssistPartyRecruitStatus); ok {
					last = status
				}
			}
			if last == nil || last.AidResidentID != req.status.AidResidentID || last.Detail != req.status.Detail {
				t.Error("team panel did not receive latest status")
				return &proto.AssistPartyRecruitStatus{}
			}
			return last
		}
		check := func(p *entity, gap int, prior bool) {
			t.Helper()
			s := lastStatus()
			if s.AidResidentID != p.id || !strings.Contains(s.Detail, p.name) || !strings.Contains(s.Detail, fmt.Sprintf("差 %d 石币", gap)) || strings.Contains(s.Detail, "同村同级") != prior || strings.Contains(s.Detail, "先例作者") {
				t.Errorf("button and aid hint disagree: %s", s.Detail)
			}
		}
		check(a, 1, true)
		w.aiActors.bbs.posts[0].Event.Aid = aidFunded
		a.char.Gold++
		w.reportResidentRecruitment(leader, "gathering", "集合中")
		check(b, 2, false)
		b.char.Gold += 2
		w.reportResidentRecruitment(leader, "gathering", "集合中")
		if s := lastStatus(); s.AidResidentID != 0 || s.Detail != "集合中" || leader.char.Gold != 1000 {
			t.Error("stale aid or unauthorized payment")
			return
		}
		done = true
	})
	if !done || w.Panics() != 0 {
		t.Fatalf("incomplete scenario: done=%t panics=%d", done, w.Panics())
	}
}
