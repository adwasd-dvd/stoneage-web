package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/server"
	"sa/server/internal/world"
)

func publishResidentWorld(ctx context.Context, path string, lines []*server.Line, log *slog.Logger) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		limit, memoryPressure := residentCPUHeadroom()
		report := struct {
			Updated int64                       `json:"updated"`
			Lines   []world.ResidentWorldStatus `json:"lines"`
		}{Updated: time.Now().Unix()}
		for _, line := range lines {
			report.Lines = append(report.Lines, line.World.ResidentStatusUnder(limit, memoryPressure))
		}
		if err := writeResidentWorld(path, report); err != nil {
			log.Warn("写游戏服居民实时状态失败", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// residentCPUHeadroom also reports low memory, which needs a fast shrink.
func residentCPUHeadroom() (int, bool) {
	if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
		for line := range strings.SplitSeq(string(raw), "\n") {
			if rest, ok := strings.CutPrefix(line, "MemAvailable:"); ok {
				fields := strings.Fields(rest)
				if len(fields) != 0 {
					kib, err := strconv.Atoi(fields[0])
					switch {
					case err == nil && kib < 1024*1024:
						return 1, true
					case err == nil && kib < 1536*1024:
						return 4, true
					}
				}
				break
			}
		}
	}
	raw, err := os.ReadFile("/proc/loadavg")
	fields := strings.Fields(string(raw))
	if err != nil || len(fields) == 0 {
		return 1, false
	}
	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 1, false
	}
	switch ratio := load / float64(runtime.NumCPU()); {
	case ratio >= 0.85:
		return 1, false
	case ratio >= 0.75:
		return 4, false
	case ratio >= 0.60:
		return 16, false
	case ratio >= 0.45:
		return 32, false
	case ratio >= 0.30:
		return 64, false
	default:
		return world.ResidentMaxIdleSpeed, false
	}
}

func writeResidentWorld(path string, report any) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".resident-world-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	writeErr := json.NewEncoder(f).Encode(report)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
