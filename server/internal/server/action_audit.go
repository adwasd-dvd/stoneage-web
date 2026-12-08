package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"sa/server/internal/proto"
)

// ActionAuditor writes received client inputs for a small explicit character allowlist.
// Each line describes an input, not proof that the world accepted or completed it.
type ActionAuditor struct {
	mu      sync.Mutex
	file    *os.File
	allowed map[int64]struct{}
}

type actionAuditEvent struct {
	At          time.Time       `json:"at"`
	CharacterID int64           `json:"characterId"`
	Source      string          `json:"source"`
	Type        string          `json:"type"`
	Payload     json.RawMessage `json:"payload"`
}

// NewActionAuditor is disabled when both configuration values are empty. When
// enabled, it requires a local path and a comma-separated allowlist of IDs.
func NewActionAuditor(path, characterIDs string) (*ActionAuditor, error) {
	path, characterIDs = strings.TrimSpace(path), strings.TrimSpace(characterIDs)
	if path == "" && characterIDs == "" {
		return nil, nil
	}
	if path == "" || characterIDs == "" {
		return nil, errors.New("action audit requires both a file path and character IDs")
	}

	allowed := make(map[int64]struct{})
	for _, value := range strings.Split(characterIDs, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid action audit character ID %q", value)
		}
		allowed[id] = struct{}{}
	}
	if len(allowed) == 0 {
		return nil, errors.New("action audit character allowlist is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create action audit directory: %w", err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open action audit file: %w", err)
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return nil, fmt.Errorf("restrict action audit file permissions: %w", err)
	}
	return &ActionAuditor{file: file, allowed: allowed}, nil
}

func (a *ActionAuditor) Record(characterID int64, message proto.Message) error {
	if a == nil || message == nil {
		return nil
	}
	if _, ok := a.allowed[characterID]; !ok {
		return nil
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return fmt.Errorf("marshal action payload: %w", err)
	}
	event := actionAuditEvent{
		At: time.Now().UTC(), CharacterID: characterID,
		Source: "client-input-received", Type: message.MsgType(), Payload: payload,
	}
	line, err := json.Marshal(event)
	if err != nil {
		return fmt.Errorf("marshal action event: %w", err)
	}
	line = append(line, '\n')

	a.mu.Lock()
	defer a.mu.Unlock()
	if _, err := a.file.Write(line); err != nil {
		return fmt.Errorf("write action audit event: %w", err)
	}
	if err := a.file.Sync(); err != nil {
		return fmt.Errorf("sync action audit event: %w", err)
	}
	return nil
}

func (a *ActionAuditor) Close() error {
	if a == nil || a.file == nil {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	err := a.file.Close()
	a.file = nil
	return err
}
