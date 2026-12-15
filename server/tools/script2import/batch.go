package main

import (
	"encoding/csv"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// exportCandidates keeps one row per eligible source ID, never per generated
// segment. Each accepted program must compile both alone and in the batch.
func exportCandidates(entries []*entry, commands, out, dir string, g *data.Game) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(out), ".candidates-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Close(); err != nil {
		return err
	}
	compile := func(list []*entry) error {
		if err := writeLibrary(tmp.Name(), commands, list, g, nil); err != nil {
			return err
		}
		_, err := activities.LoadScripts(tmp.Name())
		return err
	}
	rows := [][]string{{"id", "category", "status", "result", "reason", "repairs"}}
	seen := map[string]bool{}
	var accepted []*entry
	for _, e := range entries {
		status := e.status()
		if status != "ok" && status != "fixable" {
			continue
		}
		if e.ID == "" || seen[e.ID] {
			return fmt.Errorf("批量候选 ID 缺失或重复 %q", e.ID)
		}
		seen[e.ID] = true
		result, reason := "blocked", pilotBlock(e)
		if reason == "" {
			if err := compile([]*entry{e}); err != nil {
				var pathErr *os.PathError
				if errors.As(err, &pathErr) {
					return err
				}
				result, reason = "compile_error", err.Error()
			} else {
				accepted = append(accepted, e)
				result = "native"
			}
		}
		rows = append(rows, []string{e.ID, e.Category, status, result, reason, strconv.Itoa(len(e.Report.Repairs))})
	}
	if err := writeReport(dir, entries, accepted); err != nil {
		return err
	}
	f, err := os.Create(filepath.Join(dir, "batch.csv"))
	if err != nil {
		return err
	}
	err = csv.NewWriter(f).WriteAll(rows)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if len(accepted) == 0 {
		return fmt.Errorf("无可导出的原生程序")
	}
	if err := compile(accepted); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), out); err != nil {
		return err
	}
	fmt.Printf("候选 %d，原生主程序 %d，其余 %d（未执行游戏任务）\n", len(seen), len(accepted), len(seen)-len(accepted))
	return nil
}
