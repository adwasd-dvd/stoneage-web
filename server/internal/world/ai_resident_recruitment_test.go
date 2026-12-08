package world

import (
	"testing"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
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
		if w.residentScriptSetting(residentLeader, &residentScriptRun{}, []string{"召集居民", "2", "陪任务"}) ||
			w.residentRecruitments[residentLeader] == nil || w.residentRecruitments[residentLeader].purpose != "quest" {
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
				chat.Text == "我的回复药用完了，手头也没有能动用的石币。能用普通交易支援一点补给吗？" {
				fundingRequests++
			}
		}
		if !ready {
			t.Error("player did not receive the real recruitment completion")
		}
		if fundingRequests != 1 || leader.char.Gold != 1000 {
			t.Errorf("resident should ask once without deducting gold; asks=%d gold=%d", fundingRequests, leader.char.Gold)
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
