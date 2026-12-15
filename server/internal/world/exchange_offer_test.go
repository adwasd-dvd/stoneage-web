package world

import (
	"strings"
	"testing"
	"time"
)

func TestExchangePetOfferChanged(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	c, cl := besideNPC(t, w, db, "offerchange", n)
	id := int(c.ID)
	en := enemyOfTemp(t, g, 524)
	for _, level := range []int{15, 16} {
		givePet(t, w, id, en, level)
	}
	exChar(w, id, func(p *entity) {
		p.char.Level = 95
		for _, bit := range []int{4, 81, 112, 121} {
			p.setEventDone(bit)
		}
		p.setEventNow(113)
		p.pets.Battle = 0
		w.petsChanged(p)
	})
	w.PetRename(id, 0, "加特力奴")
	w.PetRename(id, 1, "乙")
	cl.take()
	offer, _ := exTalk(w, cl, id, n)
	if offer == nil || offer.Seq != seqExAccMain || !strings.Contains(offer.Text, "快把") {
		t.Fatalf("expected named pet offer: %+v", offer)
	}
	thanks, _ := exReply(w, cl, id, n, offer, BtnYes)
	if thanks == nil || thanks.Seq != seqExAccThankNew {
		t.Fatalf("missing confirmation: %+v", thanks)
	}
	w.PetRename(id, 0, "甲")
	cl.take()
	_, msgs := exReply(w, cl, id, n, thanks, BtnOK)
	unchanged := func(p *entity) {
		if p.pets.Pets[0] == nil || p.pets.Pets[1] == nil || p.pets.Pets[0].FreeName != "甲" || p.pets.Battle != 0 || w.countItem(p, 2455) != 0 || !p.eventNow(113) {
			t.Errorf("stale reply changed pets, reward or progress: battle=%d reward=%d", p.pets.Battle, w.countItem(p, 2455))
		}
	}
	exChar(w, id, unchanged)
	if !strings.Contains(fmtMsgs(msgs), "重新交谈") {
		t.Fatal("missing retry prompt")
	}
	<-w.Leave(id, cl)
	w.Flush(5 * time.Second)
	row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(row, cl)
	exChar(w, id, unchanged)
	cl.take()
	offer, _ = exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, "改了名字") {
		t.Fatalf("expected updated offer: %+v", offer)
	}
	exReply(w, cl, id, n, offer, BtnNo)
	exChar(w, id, unchanged)
	offer, _ = exTalk(w, cl, id, n)
	exFinish(w, cl, id, n, offer)
	exChar(w, id, func(p *entity) {
		if p.pets.Pets[0] != nil || p.pets.Pets[1] != nil || w.countItem(p, 2455) != 1 {
			t.Error("fresh confirmation did not exchange the matching pets")
		}
	})
}

// Both alternatives use the same event number and window sequence. EVDEL
// must not take a different ticket because the first alternative disappeared.
func TestExchangeOfferGroup(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "giiru/event/ev28_21")
	c, cl := besideNPC(t, w, db, "groupchange", n)
	id := int(c.ID)
	exChar(w, id, func(p *entity) {
		def := *n.npc
		def.Arg = "EventNo:-1|TYPE:ACCEPT|EVENT:ITEM=2515,ITEM=2516|AcceptMsg:确认|ThanksMsg:谢谢|DelItem:EVDEL|GetItem:2455|EventEnd"
		n.npc = &def
		p.inv[9] = w.newItem(g.Items[2515])
		p.inv[10] = w.newItem(g.Items[2516])
	})
	cl.take()
	win, _ := exTalk(w, cl, id, n)
	if win == nil || win.Seq != seqExAccMain {
		t.Fatalf("offer: %+v", win)
	}
	exChar(w, id, func(p *entity) { p.inv[9] = nil })
	next, msgs := exReply(w, cl, id, n, win, BtnYes)
	if next != nil || !strings.Contains(fmtMsgs(msgs), "重新交谈") || exCount(w, id, 2516) != 1 || exCount(w, id, 2455) != 0 {
		t.Fatalf("changed group was accepted: %+v", next)
	}
	win, _ = exTalk(w, cl, id, n)
	exFinish(w, cl, id, n, win)
	if exCount(w, id, 2516) != 0 || exCount(w, id, 2455) != 1 {
		t.Fatal("new group did not settle")
	}
}

func TestExchangeOfferPetSlots(t *testing.T) {
	p, n := &entity{pets: &petBag{}}, &entity{}
	a, b := &Pet{TempNo: 524, Level: 15}, &Pet{TempNo: 524, Level: 16}
	p.pets.Pets[0] = a
	const block = "EVENT:PET>14-524|DelPet:EVDEL"
	initial := currentExchangeOffer(p, n, 0, block, 1)
	if initial.pets[0] != a {
		t.Fatal("missing selected pet")
	}
	p.pets.Pets[1] = b
	if initial == currentExchangeOffer(p, n, 0, block, 1) {
		t.Fatal("additional matching pet was ignored")
	}
	p.pets.Pets[0], p.pets.Pets[1] = b, nil
	if initial == currentExchangeOffer(p, n, 0, block, 1) {
		t.Fatal("replacement pet was ignored")
	}
	p.pets.Pets[1] = a
	slots, ok := exPetSlots(p, n, "", "PET>14-524*1,PET>14-524*1", "")
	if !ok || len(slots) != 2 || slots[0] != 0 || slots[1] != 1 {
		t.Fatalf("sequential hand-in: %v", slots)
	}
}
func TestExchangeCrossesDawn(t *testing.T) {
	w, db, _ := setup(t)
	n := findNPC(t, w, "ExChangeMan", "sa60/tear/tear.arg")
	c, cl := besideNPC(t, w, db, "tearclock", n)
	id := int(c.ID)
	night := time.Unix(saEra+500*saDay/1024+1, 0)
	day := time.Unix(saEra+800*saDay/1024+1, 0)
	exChar(w, id, func(p *entity) {
		w.now = func() time.Time { return night }
		p.char.Level = 80
		p.setEventDone(4)
		p.setEventNow(136)
	})
	giveItem(w, id, 1677)
	giveItem(w, id, 1679)
	win, _ := exTalk(w, cl, id, n)
	for pages := 0; win != nil && win.Seq == seqExAccMain && win.Buttons&BtnNext != 0 && pages < 10; pages++ {
		win, _ = exReply(w, cl, id, n, win, BtnNext)
	}
	if win == nil || win.Seq != seqExAccMain || win.Buttons&BtnYes == 0 {
		t.Fatalf("missing last offer page: %+v", win)
	}
	win, _ = exReply(w, cl, id, n, win, BtnYes)
	if win == nil || win.Seq != seqExAccThankNew || win.Buttons != BtnOK {
		t.Fatalf("missing final confirmation: %+v", win)
	}
	w.Do(func() {
		prev := w.now
		defer func() { w.now = prev }()
		reads := 0
		w.now = func() time.Time {
			reads++
			if reads == 1 {
				return night
			}
			return day
		}
		w.answerNpcWindow(id, n.id, win.Seq, BtnOK, "")
	})
	done, now := false, false
	exChar(w, id, func(p *entity) { done, now = p.eventDone(136), p.eventNow(136) })
	ring, letter, reward := exCount(w, id, 1677), exCount(w, id, 1679), exCount(w, id, 1680)
	if !done || now || ring != 0 || letter != 0 || reward != 5 {
		t.Fatalf("accepted at night but settlement differs: done=%v now=%v ring=%d letter=%d reward=%d", done, now, ring, letter, reward)
	}
}
