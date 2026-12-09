package world

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"sa/server/internal/activities"
	"sa/server/internal/data"
)

// scriptContractConfirmRuns is how many measured runs in a row must match a
// pending contract before it is confirmed (待确认 → 已确认).
const scriptContractConfirmRuns = 3

// scriptContractTally is the measured record of one program's contract. A
// changed contract (another hash) starts a new tally.
type scriptContractTally struct {
	Hash       string   `json:"hash"`
	Runs       int      `json:"runs"`
	Matches    int      `json:"matches"` // matching runs since the last mismatch
	Confirmed  bool     `json:"confirmed,omitempty"`
	Mismatches []string `json:"mismatches,omitempty"` // newest first, at most 5
}

// scriptRunMeasure is what one completed run actually used and where it ended.
type scriptRunMeasure struct {
	Minutes   float64
	GoldSpent int
	ItemsUsed map[int]int
	Floor     int
}

func scriptContractHash(c *activities.ScriptContract) string {
	raw, _ := json.Marshal(struct {
		R activities.ContractRequires
		C activities.ContractConsumes
		P activities.ContractProduces
	}{c.Requires, c.Consumes, c.Produces})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

func (w *World) scriptContractStoreKey() string {
	key := "script-contract-runs:v1"
	if w.aiActors != nil {
		key += fmt.Sprintf(":%d", w.aiActors.line)
	}
	return key
}

// loadScriptContractTallies reads the measured tallies and marks the
// contracts that measured runs have already confirmed.
func (w *World) loadScriptContractTallies(programs []*activities.Script) {
	w.scriptContracts = make(map[string]*scriptContractTally)
	if w.db == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, err := w.db.GetKV(ctx, w.scriptContractStoreKey())
	if err == nil && raw != "" {
		err = json.Unmarshal([]byte(raw), &w.scriptContracts)
	}
	if err != nil {
		w.log.Warn("读取脚本契约核对记录失败", "error", err)
		w.scriptContracts = make(map[string]*scriptContractTally)
	}
	for _, p := range programs {
		if t := w.scriptContracts[p.ID]; t != nil && p.Contract != nil && t.Confirmed && t.Hash == scriptContractHash(p.Contract) {
			p.Contract.Status = activities.ContractConfirmed
		}
	}
}

// scriptContractMismatch compares one completed run with the contract and
// returns what did not match. Field recovery (medicine, food, spirits) is
// the helper's own policy, not the program's consumption, and the declared
// minutes come from a replay without wild battles, so time only fails when it
// is far off.
func (w *World) scriptContractMismatch(c *activities.ScriptContract, m scriptRunMeasure) []string {
	var out []string
	if limit := c.Consumes.Gold + max(50, c.Consumes.Gold/5); m.GoldSpent > limit {
		out = append(out, fmt.Sprintf("花费 %d 石币，契约 %d", m.GoldSpent, c.Consumes.Gold))
	}
	for id, used := range m.ItemsUsed {
		def := w.game.Items[id]
		if used <= 0 || def == nil || fieldRecoveryItem(def) {
			continue
		}
		i := slices.IndexFunc(c.Consumes.Items, func(item activities.ContractItem) bool { return contractItemMatches(def, item) })
		switch {
		case i < 0:
			out = append(out, fmt.Sprintf("用掉契约外的「%s」×%d", def.Name, used))
		case used > c.Consumes.Items[i].Need():
			out = append(out, fmt.Sprintf("用掉「%s」×%d，契约 ×%d", def.Name, used, c.Consumes.Items[i].Need()))
		}
	}
	if c.Consumes.Minutes > 0 && m.Minutes > float64(3*c.Consumes.Minutes+5) {
		out = append(out, fmt.Sprintf("用时 %.0f 分钟，契约 %d 分钟", math.Ceil(m.Minutes), c.Consumes.Minutes))
	}
	if c.Produces.At != nil && m.Floor != c.Produces.At.Floor {
		out = append(out, fmt.Sprintf("结束在地图 %d，契约 %d", m.Floor, c.Produces.At.Floor))
	}
	slices.Sort(out)
	return out
}

func fieldRecoveryItem(def *data.ItemDef) bool {
	switch def.UseFunc {
	case "ITEM_useRecovery", "ITEM_useStatusRecovery", "ITEM_useMagic":
		return true
	}
	return residentMeat(def)
}

// noteScriptContractRun tallies a completed run of p. After
// scriptContractConfirmRuns matching runs in a row the contract becomes
// 已确认; a mismatch is recorded, resets the count and returns a confirmed
// contract to 待确认. It returns a short note for the runner's history.
func (w *World) noteScriptContractRun(p *activities.Script, m scriptRunMeasure) string {
	c := p.Contract
	if c == nil {
		return ""
	}
	if w.scriptContracts == nil {
		w.scriptContracts = make(map[string]*scriptContractTally)
	}
	hash := scriptContractHash(c)
	t := w.scriptContracts[p.ID]
	if t == nil || t.Hash != hash {
		t = &scriptContractTally{Hash: hash}
		w.scriptContracts[p.ID] = t
	}
	t.Runs++
	note := ""
	if mismatch := w.scriptContractMismatch(c, m); len(mismatch) > 0 {
		detail := strings.Join(mismatch, "；")
		t.Mismatches = append([]string{detail}, t.Mismatches...)[:min(5, len(t.Mismatches)+1)]
		t.Matches = 0
		if t.Confirmed {
			t.Confirmed = false
			c.Status = activities.ContractPending
		}
		note = "契约不符：" + detail
		w.log.Info("脚本契约实测不符", "script", p.ID, "detail", detail)
	} else {
		t.Matches++
		note = fmt.Sprintf("契约相符 %d/%d", min(t.Matches, scriptContractConfirmRuns), scriptContractConfirmRuns)
		if !t.Confirmed && t.Matches >= scriptContractConfirmRuns {
			t.Confirmed = true
			c.Status = activities.ContractConfirmed
			note = fmt.Sprintf("契约已确认（连续 %d 次实测相符）", t.Matches)
			w.log.Info("脚本契约已确认", "script", p.ID, "runs", t.Runs)
		}
	}
	if w.db != nil {
		snapshot := make(map[string]scriptContractTally, len(w.scriptContracts))
		for id, tally := range w.scriptContracts {
			copied := *tally
			copied.Mismatches = slices.Clone(tally.Mismatches)
			snapshot[id] = copied
		}
		key := w.scriptContractStoreKey()
		w.enqueue(key, func() {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			raw, err := json.Marshal(snapshot)
			if err == nil {
				err = w.db.PutKV(ctx, key, string(raw))
			}
			if err != nil {
				w.log.Warn("保存脚本契约核对记录失败", "error", err)
			}
		})
	}
	return note
}

// measureScriptRun compares item counts and gold before and after a run.
func measureScriptRun(e *entity, entryGold int, entryItems map[int]int, minutes float64) scriptRunMeasure {
	m := scriptRunMeasure{Minutes: minutes, GoldSpent: max(0, entryGold-e.char.Gold), Floor: e.floor, ItemsUsed: map[int]int{}}
	now := residentScriptItemCounts(e)
	for _, id := range slices.Sorted(maps.Keys(entryItems)) {
		if used := entryItems[id] - now[id]; used > 0 {
			m.ItemsUsed[id] = used
		}
	}
	return m
}
