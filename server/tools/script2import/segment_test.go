package main

import (
	"reflect"
	"testing"
)

func testProgram(steps ...[]string) *program {
	p := &program{steps: steps}
	for i := range steps {
		p.lines = append(p.lines, i+1)
	}
	return p
}

func TestSplitSegmentsKeepsRetryLabelWithTheTalk(t *testing.T) {
	p := testProgram(
		[]string{"waitmap", "100", "3"}, []string{"walkpos", "1", "1"}, []string{"set", "自动逃跑", "1"},
		[]string{"walkpos", "2", "1"}, []string{"label", "retry"}, []string{"walkpos", "3", "1"},
		[]string{"w", "0", "0", "北"}, []string{"button", "左键"}, []string{"waitmap", "200", "3", "retry"},
		[]string{"walkpos", "5", "5"}, []string{"walkpos", "6", "5"}, []string{"end"})
	segs := splitSegments(p)
	if len(segs) != 3 {
		t.Fatalf("segments = %+v", segs)
	}
	if segs[0].phase != phaseTravel || segs[1].phase != phaseQuest || segs[2].phase != phaseTravel {
		t.Errorf("phases = %s %s %s", segs[0].phase, segs[1].phase, segs[2].phase)
	}
	// The wait that jumps back to "retry" pulls the cut back to the label.
	if segs[1].start != 4 || segs[1].end != 9 {
		t.Errorf("talk segment = [%d,%d)", segs[1].start, segs[1].end)
	}
	wantTalk := [][]string{{"set", "自动逃跑", "1"}, {"waitmap", "100", "3"}, {"walkpos", "2", "1"}, {"label", "retry"},
		{"walkpos", "3", "1"}, {"w", "0", "0", "北"}, {"button", "左键"}, {"waitmap", "200", "3", "retry"}, {"end"}}
	if !reflect.DeepEqual(segs[1].steps, wantTalk) {
		t.Errorf("talk steps = %q", segs[1].steps)
	}
	// After the NPC moves the character, the next segment starts at its own
	// first walk and the talk segment ends there.
	if segs[2].floor != 200 || segs[2].at != [2]int{5, 5} || segs[1].endFloor != 200 || segs[1].endAt != [2]int{5, 5} {
		t.Errorf("walk after talk = %+v / %+v", segs[2], segs[1])
	}
	if last := segs[2].steps[len(segs[2].steps)-1]; last[0] != "end" || len(segs[2].steps) != 5 {
		t.Errorf("last segment = %q", segs[2].steps)
	}
}

func TestSplitSegmentsLeavesSinglePhaseAndCrossingJumps(t *testing.T) {
	walkOnly := testProgram([]string{"waitmap", "100"}, []string{"walkpos", "1", "1"}, []string{"walkpos", "2", "2"}, []string{"end"})
	if segs := splitSegments(walkOnly); segs != nil {
		t.Errorf("a single-phase program is not split: %+v", segs)
	}
	crossing := testProgram([]string{"waitmap", "100"}, []string{"label", "top"}, []string{"walkpos", "1", "1"},
		[]string{"walkpos", "2", "2"}, []string{"talk", "3", "3"}, []string{"goto", "top"})
	if segs := splitSegments(crossing); segs != nil {
		t.Errorf("a program that jumps across phases is not split: %+v", segs)
	}
}

func TestPhasePatternAndMultiPhase(t *testing.T) {
	steps := [][]string{{"waitmap", "1"}, {"walkpos", "1", "1"}, {"buy", "药", "3"}, {"walkpos", "2", "2"},
		{"talk", "3", "3"}, {"set", "原地遇敌", "1"}, {"delay", "100"}}
	got := phasePattern(steps)
	want := []string{phaseTravel, phaseBuy, phaseTravel, phaseQuest, phaseTrain}
	if !reflect.DeepEqual(got, want) || !multiPhase(got) || multiPhase([]string{phaseTravel}) {
		t.Errorf("pattern = %v", got)
	}
}
