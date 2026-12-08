package server

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/proto"
)

func TestActionAuditorRecordsSelectedInputsAndExcludesOtherCharacters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "private", "sample-actions.jsonl")
	audit, err := NewActionAuditor(path, "101, 202")
	if err != nil {
		t.Fatal(err)
	}
	defer audit.Close()

	if err := audit.Record(101, &proto.Chat{Channel: "world", Text: "先回记录点再补给"}); err != nil {
		t.Fatal(err)
	}
	if err := audit.Record(999, &proto.Move{X: 12, Y: 34, Dir: 2}); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("audit file permissions = %o, want 600", info.Mode().Perm())
	}

	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	var events []actionAuditEvent
	for scanner.Scan() {
		var event actionAuditEvent
		if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
			t.Fatal(err)
		}
		events = append(events, event)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("recorded %d events, want only the selected character's event", len(events))
	}
	event := events[0]
	if event.CharacterID != 101 || event.Source != "client-input-received" || event.Type != "Chat" || event.At.IsZero() {
		t.Fatalf("unexpected event metadata: %+v", event)
	}
	var chat proto.Chat
	if err := json.Unmarshal(event.Payload, &chat); err != nil {
		t.Fatal(err)
	}
	if chat.Text != "先回记录点再补给" || chat.Channel != "world" {
		t.Fatalf("captured chat = %+v", chat)
	}
}

func TestActionAuditorDisabledByDefaultAndRequiresBothSettings(t *testing.T) {
	audit, err := NewActionAuditor("", "")
	if err != nil || audit != nil {
		t.Fatalf("empty configuration should disable auditing: audit=%v err=%v", audit, err)
	}
	if _, err := NewActionAuditor("", "101"); err == nil {
		t.Fatal("character allowlist without a file path should fail closed")
	}
	if _, err := NewActionAuditor(filepath.Join(t.TempDir(), "actions.jsonl"), "0"); err == nil {
		t.Fatal("invalid character IDs should fail closed")
	}
}
