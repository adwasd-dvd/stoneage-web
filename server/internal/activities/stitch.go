package activities

import (
	_ "embed"
	"encoding/json"
	"fmt"
)

// StitchedCategory marks a big script stitched from whole programs or
// segments of the library (#530 stage 4, #540). The human assist panel
// offers it as one choice; residents call its parts on their own.
const StitchedCategory = "拼接"

// StitchSpec names a stitched script and its parts in run order.
type StitchSpec struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Purpose string   `json:"purpose"`
	Parts   []string `json:"parts"`
	// Goal makes the end of the last part a goal segment; a goal script
	// may have a single part.
	Goal *GoalCondition `json:"goal,omitempty"`
}

//go:embed stitched.json
var stitchedJSON []byte

// StitchSpecs returns the stitched scripts shipped with the server.
func StitchSpecs() ([]StitchSpec, error) {
	var file struct {
		Version  int          `json:"version"`
		Stitched []StitchSpec `json:"stitched"`
	}
	if err := json.Unmarshal(stitchedJSON, &file); err != nil {
		return nil, err
	}
	if file.Version != 1 {
		return nil, fmt.Errorf("unknown stitched script version %d", file.Version)
	}
	return file.Stitched, nil
}

// Stitch builds a composite program from library programs. Every part needs
// a contract, and each part must start on the map where the one before it
// ends, so what a part produces (its place, items, quest flags) feeds the
// next part's requirements. The composite's contract is combined from the
// parts' contracts and stays pending until it is measured.
func Stitch(spec StitchSpec, byID map[string]*Script) (*Script, error) {
	if spec.ID == "" || spec.Title == "" {
		return nil, fmt.Errorf("stitched script without id or title")
	}
	if byID[spec.ID] != nil {
		return nil, fmt.Errorf("stitched script %q reuses a library id", spec.ID)
	}
	if len(spec.Parts) < 2 && (spec.Goal == nil || len(spec.Parts) == 0) {
		return nil, fmt.Errorf("stitched script %q needs at least two parts, or one part and a goal", spec.ID)
	}
	if spec.Goal != nil {
		if err := spec.Goal.Validate(); err != nil {
			return nil, fmt.Errorf("stitched script %q: %w", spec.ID, err)
		}
		if last := byID[spec.Parts[len(spec.Parts)-1]]; last != nil && last.Goal != nil {
			return nil, fmt.Errorf("stitched script %q: its last part already has a goal", spec.ID)
		}
	}
	contracts := make([]*ScriptContract, 0, len(spec.Parts))
	var previous *Script
	for _, id := range spec.Parts {
		part := byID[id]
		switch {
		case part == nil:
			return nil, fmt.Errorf("stitched script %q: unknown part %q", spec.ID, id)
		case part.Contract == nil:
			return nil, fmt.Errorf("stitched script %q: part %q has no contract", spec.ID, id)
		case part.Unavailable != "":
			return nil, fmt.Errorf("stitched script %q: part %q is unavailable", spec.ID, id)
		}
		start := part.Requirements().At
		if start == nil {
			return nil, fmt.Errorf("stitched script %q: part %q has no start place", spec.ID, id)
		}
		if previous != nil {
			end := previous.Contract.Produces.At
			if end == nil || end.Floor != start.Floor {
				return nil, fmt.Errorf("stitched script %q: part %q does not start where %q ends", spec.ID, id, previous.ID)
			}
		}
		// Combine what the part really needs to start: its contract with the
		// older per-program requirements merged in, as the panel checks it.
		contract := *part.Contract
		contract.Requires = part.Requirements()
		contracts = append(contracts, &contract)
		previous = part
	}
	var goal *GoalCondition
	if spec.Goal != nil {
		g := *spec.Goal
		goal = &g
		// The goal segment runs after the last part, counted with the
		// same ledger as the parts.
		contracts = append(contracts, goal.Contract())
	}
	first := byID[spec.Parts[0]].Requirements().At
	s := &Script{ID: spec.ID, Title: spec.Title, Category: StitchedCategory, Purpose: spec.Purpose,
		Floor: first.Floor, Anchor: first.Anchor, Entries: []ScriptEntry{{Floor: first.Floor, Anchor: first.Anchor}},
		Segments: append([]string(nil), spec.Parts...), Contract: CombineContracts(contracts), Goal: goal,
		labels: map[string]int{}}
	s.Contract.Evidence = "由脚本契约拼接"
	if goal != nil && goal.Return {
		s.Contract.Produces.At = nil
	}
	// Like an imported composite, the stitched script only runs its parts:
	// the last part's own end, or its lack of one, decides how it stops.
	for _, id := range spec.Parts {
		s.Code = append(s.Code, []string{"run", id})
	}
	return s, nil
}

// StitchLibrary stitches every spec whose parts the library holds. A spec
// whose parts are missing is skipped: the library it was written for is not
// loaded. A spec that does not chain is an error.
func StitchLibrary(specs []StitchSpec, programs []*Script) ([]*Script, error) {
	byID := make(map[string]*Script, len(programs))
	for _, p := range programs {
		byID[p.ID] = p
	}
	var out []*Script
	for _, spec := range specs {
		missing := false
		for _, id := range spec.Parts {
			missing = missing || byID[id] == nil
		}
		if missing {
			continue
		}
		s, err := Stitch(spec, byID)
		if err != nil {
			return out, err
		}
		byID[s.ID] = s
		out = append(out, s)
	}
	return out, nil
}
