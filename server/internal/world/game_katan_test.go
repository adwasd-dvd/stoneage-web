package world

import (
	"os"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"strings"
	"testing"
)

func TestKatanGuide(t *testing.T) {
	checkNearbyGuide(t, "卡坦捉鱼", "卡坦加克拉在哪抓", "金飞捉鱼")
	for _, q := range []string{"金飞航空", "卡坦", "卡坦克邦凯斯二代在哪", "卡坦我领过了吗"} {
		if _, ok := katanPublicGuide(q); ok {
			t.Error(q)
		}
	}
	for i, f := range KatanFishReferences() {
		if f.Template != [4]int{223, 224, 222, 221}[i] || f.Stage != i/2+1 || f.DeliverLevel != 25 {
			t.Error(f)
		}
		note, ok := katanPublicGuide("卡坦" + f.Pet + "在哪抓")
		if !ok || len([]rune(note.Text)) > MaxChatRunes {
			t.Fatal(f, note)
		}
	}
}
func TestKatanGuidePrivate(t *testing.T) {
	lib := os.Getenv("STONEAGE_SCRIPT_TEST_DATA")
	if lib == "" {
		t.Skip("requires imported scripts")
	}
	w, db, g := setup(t)
	c := newChar(t, db, "fishguide", 1000, 47, 82)
	cl := &fakeClient{}
	id := int(c.ID)
	w.Enter(c, cl)
	w.Do(func() {
		if _, err := w.LoadAIResidentScripts(lib); err != nil {
			t.Error(err)
		}
	})
	check := func(parts ...string) {
		t.Helper()
		cl.take()
		w.AssistCatalog(id)
		catalog, ok := find[*proto.AssistCatalog](cl.take())
		if !ok {
			t.Fatal("catalog")
		}
		for _, h := range catalog.Handoffs {
			if h.Group != "katan-fish" {
				continue
			}
			if h.Script != "" || strings.Contains(h.Hint, "private") {
				t.Fatal(h)
			}
			for _, s := range parts {
				if !strings.Contains(h.Hint, s) {
					t.Fatalf("%q absent in %s", s, h.Hint)
				}
			}
			return
		}
		t.Fatal("no fish hint")
	}
	check("接捉鱼委托")
	w.Do(func() {
		e := w.players[id]
		e.setEventNow(35)
		e.pets = parsePets("")
		e.inv = &inventory{}
		e.pets.Pets[0] = &Pet{TempNo: 223, Level: 25, FreeName: "private"}
		e.pets.Pets[1] = &Pet{TempNo: 223, Level: 25}
		e.pets.Pets[2] = &Pet{TempNo: 224, Level: 24}
		e.pets.Pets[3] = &Pet{TempNo: 224, Level: 26}
		e.pets.Pets[4] = &Pet{TempNo: 224, Level: 25, EventPet: true}
		e.pets.Battle = 0
		e.pets.Ride = 1
	})
	check("第一批", "加格", "邦恩吉", "第1格25级匹配（战骑中）", "第2格25级匹配（战骑中）", "第3格24级待练", "第4格超过25级", "第5格任务宠不符", "改名不保护")
	w.Do(func() { w.players[id].inv[data.SlotDeco1] = w.newItem(g.Items[2607]) })
	check("已装备", "第一批", "第1格25级匹配")
	w.Do(func() { w.players[id].inv[data.EquipSlots] = w.newItem(g.Items[2607]) })
	check("多件", "第二批", "加克拉")
	w.Do(func() { w.players[id].inv[data.SlotDeco1] = nil })
	check("第二批", "加克拉", "克邦凯斯", "未随身携带")
	w.Do(func() { w.players[id].setEventDone(35) })
	check("已完成")
}
