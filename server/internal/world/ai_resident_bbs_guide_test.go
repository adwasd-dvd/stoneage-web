package world

import (
	"encoding/json"
	"testing"
	"time"
)

func TestResidentSupplyReloadIdentity(t *testing.T) {
	w, db, _ := setup(t)
	var at time.Time
	w.Do(func() { _, now := bbsResidents(t, w, 1, false); at = *now })
	put := func(slot int, p ResidentBBSPost) {
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PutKV(t.Context(), residentBBSKey(1, p.Board, slot), string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	guide := func(id int) ResidentBBSPost {
		return ResidentBBSPost{ID: id, Seq: id, Line: 1, Board: residentExperienceBoard, Created: at.Unix(), Succeeded: 2, Experience: &residentSupplyExperiencePost{Key: residentSupplyExperienceKey{Step: id}, Reliable: true}}
	}
	put(1, guide(1))
	put(10, guide(1))
	put(2, guide(2))
	withdrawn := guide(2)
	withdrawn.Failed = 2
	put(11, withdrawn)
	put(12, guide(2))
	mixed := guide(3)
	mixed.Event = &ResidentBBSEvent{}
	put(3, mixed)
	wrong := guide(4)
	wrong.Board = "help"
	put(4, wrong)
	put(5, guide(5))
	put(5, ResidentBBSPost{ID: 5, Seq: 5, Line: 1, Board: "chat", Created: at.Unix()})
	put(6, guide(6))
	conflict := guide(6)
	conflict.Experience.MinCost = 1
	put(13, conflict)
	put(19, guide(7)) // orphan copy without the live slot
	mixed = guide(8)
	mixed.Training = &ResidentBBSTraining{}
	put(8, mixed)
	mixed = guide(9)
	mixed.Seq = residentBBSRing
	mixed.Training = &ResidentBBSTraining{}
	put(0, mixed)
	// A malformed withdrawal must not leave its clean-looking twin trusted.
	put(15, guide(15))
	mixed = guide(15)
	mixed.Failed, mixed.Event = 2, &ResidentBBSEvent{}
	put(16, mixed)
	put(14, guide(14))
	if err := db.PutKV(t.Context(), residentBBSKey(1, residentExperienceBoard, 18), `{"line":1,"id":14,"failed":2,"event":"invalid"}`); err != nil {
		t.Fatal(err)
	}
	// An intact ID in an unreadable post must not collide with the next publication.
	if err := db.PutKV(t.Context(), residentBBSKey(1, residentExperienceBoard, 20), `{"line":1,"id":21,"event":"invalid"}`); err != nil {
		t.Fatal(err)
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		b := w.aiActors.bbs
		if len(b.posts) != 2 || b.nextID != 22 || b.nextSeq[residentExperienceBoard] != residentBBSRing+1 {
			t.Errorf("posts=%d next=%d seq=%d", len(b.posts), b.nextID, b.nextSeq[residentExperienceBoard])
		}
		if p := w.residentBBSPost(5); p == nil || p.Board != "chat" {
			t.Error("unrelated board lost")
		}
		if p := w.residentSupplyExperiencePost(guide(1).Experience.Key, at); p == nil || p.Experience.Reliable || p.Experience.goodFloor != 2 {
			t.Error("duplicate did not reload as one unverified guide")
		}
		for id := 2; id <= 15; id++ {
			if w.residentSupplyExperiencePost(guide(id).Experience.Key, at) != nil {
				t.Errorf("unsafe guide %d still available to planner", id)
			}
		}
		b.experienceWitnesses = map[int]map[string]string{1: {"test": ResidentBBSResultGood}}
		next := guide(22)
		w.publishResidentBBS(&next)
		if w.residentBBSPost(1) != nil || b.experienceWitnesses[1] != nil || w.residentBBSPost(22) != &next {
			t.Error("old guide survived ring slot replacement")
		}
	})
	if !w.Flush(time.Minute) {
		t.Fatal("new post not saved")
	}
	w.Do(func() {
		if err := w.EnableResidentBBS(); err != nil {
			t.Error(err)
			return
		}
		if w.residentBBSPost(1) != nil || w.residentBBSPost(22) == nil {
			t.Error("orphan guide returned after restart")
		}
	})
}

func TestResidentSupplyReloadRetainsWithdrawalThroughWrap(t *testing.T) {
	w, db, _ := setup(t)
	var now *time.Time
	w.Do(func() { _, now = bbsResidents(t, w, 1, false) })
	p := ResidentBBSPost{ID: 1, Seq: residentBBSRing - 1, Line: 1, Board: residentExperienceBoard, Created: now.Unix(), Succeeded: 2, Experience: &residentSupplyExperiencePost{}}
	for _, slot := range []int{p.Seq, 0} {
		if slot == 0 {
			p.Failed = 2
		}
		raw, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PutKV(t.Context(), residentBBSKey(1, p.Board, slot), string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	for cycle := range 2 {
		w.Do(func() {
			if err := w.EnableResidentBBS(); err != nil {
				t.Error(err)
				return
			}
			if w.residentBBSPost(1) != nil {
				t.Error("withdrawal lost", cycle)
			}
			if cycle == 0 {
				next := &ResidentBBSPost{Board: p.Board, Created: now.Unix(), Experience: &residentSupplyExperiencePost{}}
				w.publishResidentBBS(next)
				if next.Seq != residentBBSRing+1 {
					t.Error("overwrote conflicting slot", next.Seq)
				}
			} else {
				*now = now.Add(residentBBSFresh)
				w.aiActors.bbs.nextSeq[p.Board] = 2 * residentBBSRing
				if seq, ok := w.residentBBSSlot(p.Board); !ok || seq != 2*residentBBSRing {
					t.Error("expired slots still protected")
				}
			}
		})
		if !w.Flush(time.Minute) {
			t.Fatal("flush")
		}
	}
}

func TestResidentSupplyReloadProtectsWithdrawalFromMisplacedUpdates(t *testing.T) {
	w, db, _ := setup(t)
	var now *time.Time
	w.Do(func() { _, now = bbsResidents(t, w, 1, false) })
	post := ResidentBBSPost{ID: 1, Seq: 1, Line: 1, Board: residentExperienceBoard, Created: now.Unix(), Succeeded: 2, Experience: &residentSupplyExperiencePost{}}
	put := func(board string, slot int) {
		raw, err := json.Marshal(post)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PutKV(t.Context(), residentBBSKey(1, board, slot), string(raw)); err != nil {
			t.Fatal(err)
		}
	}
	put(post.Board, 1)
	post.Failed = 2
	put(residentBBSBoardTrain, 2)
	post = ResidentBBSPost{ID: 2, Seq: 2, Line: 1, Board: residentBBSBoardTrain, Created: now.Unix(), Training: &ResidentBBSTraining{}}
	put(post.Board, 3)
	post.ID, post.Seq = 3, 4
	put(post.Board, 4)
	for range 2 {
		w.Do(func() {
			if err := w.EnableResidentBBS(); err != nil {
				t.Error(err)
				return
			}
			if w.residentBBSPost(1) != nil || w.residentBBSPost(2) != nil || w.residentBBSPost(3) == nil {
				t.Error("invalid guide or displaced training post survived, or valid post lost")
			}
			for _, p := range w.aiActors.bbs.posts {
				w.saveResidentBBSPost(p)
			}
		})
		if !w.Flush(time.Minute) {
			t.Fatal("flush")
		}
	}
}
