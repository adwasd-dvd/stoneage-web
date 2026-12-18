package world

import (
	"sa/server/internal/activities"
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
	if offer == nil || offer.Seq == seqExAccMain || !strings.Contains(offer.Text, "快把") {
		t.Fatalf("expected named pet offer: %+v", offer)
	}
	if !strings.Contains(offer.Text, "交出以下 1 只") || !strings.Contains(offer.Text, "第1栏  加特力奴  Lv15") || strings.Contains(offer.Text, "第2栏") {
		t.Fatalf("wrong offer %q", offer.Text)
	}
	thanks, _ := exReply(w, cl, id, n, offer, BtnYes)
	if thanks == nil || thanks.Seq == seqExAccThankNew || thanks.Seq == offer.Seq {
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
	if !strings.Contains(offer.Text, "交出以下 2 只") || !strings.Contains(offer.Text, "第1栏  甲  Lv15") || !strings.Contains(offer.Text, "第2栏  乙  Lv16") {
		t.Fatalf("wrong group %q", offer.Text)
	}
	exReply(w, cl, id, n, offer, BtnNo)
	exChar(w, id, unchanged)
	// A whitespace-only change is invisible in the single-line preview.
	w.PetRename(id, 0, "甲  乙")
	cl.take()
	offer, _ = exTalk(w, cl, id, n)
	thanks, _ = exReply(w, cl, id, n, offer, BtnYes)
	w.PetRename(id, 0, "甲 乙")
	cl.take()
	_, msgs = exReply(w, cl, id, n, thanks, BtnOK)
	if !strings.Contains(fmtMsgs(msgs), "重新交谈") {
		t.Fatal("rename with identical rendered text accepted")
	}
	exChar(w, id, func(p *entity) {
		if p.pets.Pets[0] == nil || p.pets.Pets[1] == nil || w.countItem(p, 2455) != 0 {
			t.Error("stale confirmation settled")
		}
	})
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
	a.FreeName = "另一个名字"
	if initial == currentExchangeOffer(p, n, 0, block, 1) {
		t.Fatal("rename within same group was ignored")
	}
	a.FreeName = ""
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

func TestExchangeResidentHandIn(t *testing.T) {
	p := &entity{aiActor: &aiActorProfile{resident: &aiResident{}}, pets: &petBag{Ride: -1, Battle: -1}}
	p.char.ID = 51
	p.setEventNow(64)
	p.setEventNow(56)
	pet := &Pet{HeroRecruit: 56, Owner: p.char.ID, TempNo: 719, EnemyID: heroDioEnemy, Level: 30}
	p.pets.Pets[1] = pet
	plan, _ := playerAssistPlan("quest:hero-water-stone")
	step := activities.Step{Phase: "submit", Target: activities.Route{Action: "exchange", NPC: "poru/team02"}}
	const block = "EVENT:PET=30-719|DelPet:PET=30-719*1"
	offer := currentExchangeOffer(p, &entity{}, 0, block, 1)
	if offer.safeResidentHandIn(p) {
		t.Fatal("unplanned hand-in")
	}
	result := p.captureResidentNPC()
	result.handIn = residentActivityHandIn(p, plan, step)
	if !offer.safeResidentHandIn(p) {
		t.Fatal("unique recruited Dio refused")
	}
	pet.FreeName = "留着"
	if offer.safeResidentHandIn(p) {
		t.Fatal("protected pet accepted")
	}
	pet.FreeName = ""
	pet.CommissionID = 1
	if offer.safeResidentHandIn(p) {
		t.Fatal("commission pet accepted")
	}
	pet.CommissionID = 0
	other := *pet
	p.pets.Pets[2] = &other
	if offer.safeResidentHandIn(p) {
		t.Fatal("second matching recruit after preview")
	}
	if residentActivityHandIn(p, plan, step) != nil {
		t.Fatal("ambiguous recruit")
	}
	multiple := currentExchangeOffer(p, &entity{}, 0, "EVENT:PET=30-719|DelPet:EVDEL", 1)
	if multiple.safeResidentHandIn(p) {
		t.Fatal("additional matching pet accepted")
	}
	p.pets.Pets[1], p.pets.Pets[2] = &other, pet
	moved := currentExchangeOffer(p, &entity{}, 0, block, 1)
	if moved.safeResidentHandIn(p) {
		t.Fatal("slot replacement accepted")
	}
}

func TestExchangeMixedPetPreview(t *testing.T) {
	p := &entity{pets: &petBag{}, client: &fakeClient{}}
	for i, temp := range []int{242, 242, 221, 322, 322} {
		p.pets.Pets[i] = &Pet{TempNo: temp, Level: 15, Name: "宠物"}
	}
	offer := currentExchangeOffer(p, &entity{}, 0, "DelPet:PET>0-242*1,PET>0-221*1,PET>0-322", 1)
	w := &World{}
	w.exWindow(p, &entity{}, BtnYesNo, seqExReqMain, "第一行\\n第二行\\n第三行", exState{offer: &offer})
	if p.window.kind != "widemessage" || !strings.Contains(p.window.text, "交出以下 4 只") || strings.Contains(p.window.text, "第2栏") || !strings.Contains(p.window.text, "第三行") {
		t.Fatalf("mixed offer: %+v", p.window)
	}
	for _, want := range []string{"第1栏", "第3栏", "第4栏", "第5栏"} {
		if !strings.Contains(p.window.text, want) {
			t.Errorf("missing %s", want)
		}
	}
}

func TestExchangeReopenedPetOffer(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	c, cl := besideNPC(t, w, db, "reopenoffer", n)
	id := int(c.ID)
	for _, lv := range []int{15, 16} {
		givePet(t, w, id, enemyOfTemp(t, g, 524), lv)
	}
	w.PetRename(id, 0, "加特力奴")
	cl.take()
	first, _ := exTalk(w, cl, id, n)
	exReply(w, cl, id, n, first, BtnNo)
	w.PetRename(id, 0, "甲")
	cl.take()
	second, _ := exTalk(w, cl, id, n)
	if first.Seq == second.Seq || !strings.Contains(second.Text, "交出以下 2 只") {
		t.Fatal("missing fresh offer")
	}
	for _, seq := range []int{first.Seq, seqExAccMain} {
		w.NpcWindowReply(id, n.id, seq, BtnYes, "")
		if msgs := cl.take(); len(msgs) != 0 {
			t.Fatalf("stale confirmation advanced dialogue: %v", msgs)
		}
	}
	oldOK, _ := exReply(w, cl, id, n, second, BtnYes)
	third, _ := exTalk(w, cl, id, n)
	freshOK, _ := exReply(w, cl, id, n, third, BtnYes)
	exReply(w, cl, id, n, oldOK, BtnOK)
	exChar(w, id, func(e *entity) {
		if e.pets.Pets[0] == nil || e.pets.Pets[1] == nil || w.countItem(e, 2455) != 0 {
			t.Error("old OK settled new offer")
		}
	})
	exReply(w, cl, id, n, freshOK, BtnOK)
	<-w.Leave(id, cl)
	w.Flush(5 * time.Second)
	row, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(row, cl)
	exChar(w, id, func(e *entity) {
		if e.pets.Pets[0] != nil || e.pets.Pets[1] != nil || w.countItem(e, 2455) != 1 {
			t.Error("fresh offer did not persist exactly once")
		}
	})
}

func TestExchangePetGearPreview(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ExChangeMan", "jaruga/event/kikukuev")
	c, cl := besideNPC(t, w, db, "gearoffer", n)
	id := int(c.ID)
	givePet(t, w, id, enemyOfTemp(t, g, 524), 15)
	w.PetRename(id, 0, "加特力奴")
	exChar(w, id, func(e *entity) {
		e.pets.Battle = 0
		pet := e.pets.Pets[0]
		pet.setItem(0, &Item{ID: 1959})
		pet.MailItem = &Item{ID: 1507}
	})
	cl.take()
	for _, change := range []string{"cancel", "gear", "mail", "role"} {
		offer, _ := exTalk(w, cl, id, n)
		if offer == nil || !strings.Contains(offer.Text, "战斗 装备1件 有邮件") || !strings.Contains(offer.Text, "一起交出") {
			t.Fatalf("%s: %+v", change, offer)
		}
		if change == "cancel" {
			exReply(w, cl, id, n, offer, BtnNo)
			continue
		}
		thanks, _ := exReply(w, cl, id, n, offer, BtnYes)
		if thanks == nil {
			t.Fatal("missing final confirmation")
		}
		exChar(w, id, func(e *entity) {
			pet := e.pets.Pets[0]
			switch change {
			case "gear":
				pet.setItem(0, &Item{ID: 1959})
			case "mail":
				pet.MailItem = &Item{ID: 1507}
			case "role":
				e.pets.Battle = -1
				e.pets.Standby = 1
			}
		})
		_, msgs := exReply(w, cl, id, n, thanks, BtnOK)
		if !strings.Contains(fmtMsgs(msgs), "重新交谈") {
			t.Fatalf("stale %s: %v", change, msgs)
		}
		exChar(w, id, func(e *entity) {
			if pet := e.pets.Pets[0]; pet == nil || pet.item(0) == nil || pet.MailItem == nil || w.countItem(e, 2455) != 0 {
				t.Error("stale hand-in", change)
			}
		})
	}
	offer, _ := exTalk(w, cl, id, n)
	if offer == nil || !strings.Contains(offer.Text, "待机") || strings.Contains(offer.Text, "战斗 装备") {
		t.Fatalf("fresh role: %+v", offer)
	}
}
