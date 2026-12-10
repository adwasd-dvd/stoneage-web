package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestSecondServerRejectsLockedSave(t *testing.T) {
	if os.Getenv("STONEAGE_TEST_RUN_SERVER") == "1" {
		main()
		return
	}

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "world.db")
	lock, err := lockSave(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { lock.Close() })

	other, err := lockSave(filepath.Join(dir, "replay.db"))
	if err != nil {
		t.Fatalf("independent replay could not acquire its lock: %v", err)
	}
	other.Close()

	// Leave the game data and database absent. A competing startup must
	// fail on the lock before loading assets or creating a database.
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"),
		[]byte("db: world.db\ndata: missing-data\n"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSecondServerRejectsLockedSave$")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "STONEAGE_TEST_RUN_SERVER=1", "STONEAGE_AI_PLAYERS=0")
	output, err := cmd.CombinedOutput()
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 ||
		!bytes.Contains(output, []byte("无法独占游戏存档")) ||
		!bytes.Contains(output, []byte(errSaveInUse.Error())) {
		t.Fatalf("competing startup did not exit on the lock: %v\n%s", err, output)
	}
	for _, suffix := range []string{"", "-wal", "-shm", "-journal"} {
		if _, err := os.Stat(dbPath + suffix); !os.IsNotExist(err) {
			t.Fatalf("unexpected database file %q: %v", suffix, err)
		}
	}

	if err := lock.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := lockSave(dbPath)
	if err != nil {
		t.Fatalf("restart could not reacquire lock: %v", err)
	}
	restarted.Close()
}
