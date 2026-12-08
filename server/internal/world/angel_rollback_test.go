package world

import (
	"encoding/json"
	"testing"
	"time"

	"sa/server/internal/data"
)

func TestRollbackPreservesAngelTokenBinding(t *testing.T) {
	w, db, _ := setup(t)
	home := data.Hometowns[0]
	c := newChar(t, db, "rollback-hero", home.Floor, home.X, home.Y)
	bag := make([]map[string]int64, data.ItemSlots)
	bag[data.EquipSlots] = map[string]int64{"id": 2885, "angelMissionId": 99}
	items, err := json.Marshal(bag)
	if err != nil {
		t.Fatal(err)
	}
	c.Items = string(items)
	client := &fakeClient{}
	w.Enter(c, client)
	w.Leave(int(c.ID), client)
	if !w.Flush(10 * time.Second) {
		t.Fatal("logout save did not finish")
	}
	saved, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var persisted []json.RawMessage
	if err := json.Unmarshal([]byte(saved.Items), &persisted); err != nil {
		t.Fatal(err)
	}
	var token struct {
		ID      int64 `json:"id"`
		Mission int64 `json:"angelMissionId"`
	}
	if err := json.Unmarshal(persisted[data.EquipSlots], &token); err != nil {
		t.Fatal(err)
	}
	if token.ID != 2885 || token.Mission != 99 {
		t.Fatalf("logout did not preserve the bound token: %+v", token)
	}
	w.Enter(saved, &fakeClient{})
	w.Do(func() {
		got := w.players[int(c.ID)].inv[data.EquipSlots]
		if got == nil || got.ID != 2885 || got.AngelMissionID != 99 {
			t.Errorf("the rollback build lost the binding when loading the saved token: %+v", got)
		}
	})
}
