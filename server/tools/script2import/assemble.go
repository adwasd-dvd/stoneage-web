package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"sa/server/internal/activities"
)

type nativeLibrary struct {
	Version  int               `json:"version"`
	Programs []json.RawMessage `json:"programs"`
}

func readNativeLibrary(path string) (nativeLibrary, error) {
	var library nativeLibrary
	raw, err := os.ReadFile(path)
	if err != nil {
		return library, err
	}
	if err := json.Unmarshal(raw, &library); err != nil {
		return library, fmt.Errorf("%s: %w", path, err)
	}
	if library.Version != 2 || len(library.Programs) == 0 {
		return library, fmt.Errorf("%s 不是非空的 v2 原生库", path)
	}
	return library, nil
}

// assembleLibrary leaves the active script selection to the existing
// STONEAGE_AI_NATIVE_RESIDENT_SCRIPTS setting. Only the reviewed ASSA
// routes may replace an existing program. Their original aliases still work.
func assembleLibrary(out, oldPath, pilotPath, batchPath string) error {
	if out == "" {
		return fmt.Errorf("需要 -library")
	}
	old, err := readNativeLibrary(oldPath)
	if err != nil {
		return err
	}
	pilot, err := readNativeLibrary(pilotPath)
	if err != nil {
		return err
	}
	batch, err := readNativeLibrary(batchPath)
	if err != nil {
		return err
	}
	oldIndex := map[string]int{}
	for i, raw := range old.Programs {
		var p activities.Script
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if _, exists := oldIndex[p.ID]; exists || p.ID == "" {
			return fmt.Errorf("旧库程序 ID 重复或为空：%q", p.ID)
		}
		oldIndex[p.ID] = i
	}
	seen := map[string]bool{}
	for _, raw := range batch.Programs {
		var p activities.Script
		if err := json.Unmarshal(raw, &p); err != nil {
			return err
		}
		if seen[p.ID] || p.ID == "" || p.Contract == nil {
			return fmt.Errorf("补充库程序重复或缺少 ID / 契约：%q", p.ID)
		}
		seen[p.ID] = true
		if i, exists := oldIndex[p.ID]; exists {
			var base activities.Script
			if err := json.Unmarshal(old.Programs[i], &base); err != nil {
				return err
			}
			var patched map[string]json.RawMessage
			if err := json.Unmarshal(raw, &patched); err != nil {
				return err
			}
			aliases, err := json.Marshal(base.Aliases)
			if err != nil {
				return err
			}
			patched["aliases"] = aliases
			old.Programs[i], err = json.Marshal(patched)
			if err != nil {
				return err
			}
		} else {
			pilot.Programs = append(pilot.Programs, raw)
		}
	}
	old.Programs = append(old.Programs, pilot.Programs...)

	// Validate the final program references before replacing any prior output.
	tmp, err := os.CreateTemp(filepath.Dir(out), ".script-library-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	writeErr := json.NewEncoder(tmp).Encode(old)
	closeErr := tmp.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	if _, err := activities.LoadScripts(tmp.Name()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), out)
}
