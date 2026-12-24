package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

type footprintClient struct{ regions []*proto.MapData }

func (c *footprintClient) Kick(string) {}
func (c *footprintClient) Send(m proto.Message) {
	if region, ok := m.(*proto.MapData); ok {
		c.regions = append(c.regions, region)
	}
}

// Feed an actual world reply to both H5 builds, including the shipped overlay.
func TestClientRuriFootprint(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_DATA")
	if dir == "" {
		dir = "../../../gamedata"
	}
	g, err := data.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "map.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	a, err := db.CreateAccount(ctx, "walker", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(ctx, store.Character{AccountID: a.ID, Name: "walker", Sprite: 100000, Level: 1, Floor: 21003, X: 34, Y: 7})
	if err != nil {
		t.Fatal(err)
	}
	w := world.New(g, db, slog.New(slog.NewTextHandler(io.Discard, nil)), 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		w.Run(ctx)
	}()
	// Only the world goroutine appends. Inspect all replies after it exits.
	cl := &footprintClient{}
	w.Enter(c, cl)
	w.MapReq(int(c.ID), c.Floor, 19, 0, 50, 23)
	cancel()
	<-stopped
	if w.Panics() != 0 || len(cl.regions) != 1 {
		t.Fatal("missing map reply")
	}
	reply, err := proto.Encode(cl.regions[0])
	if err != nil {
		t.Fatal(err)
	}
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		served, _ := servedBattleClient(t, dir)
		cmd := exec.Command(node, "client_compat/footprint.mjs", filepath.Join(served, "field.js"))
		cmd.Stdin = bytes.NewReader(reply)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("client footprint: %v\n%s", err, output)
		}
	})
}
