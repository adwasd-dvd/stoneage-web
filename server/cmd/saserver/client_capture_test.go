package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A capture (BT) plays like the original client's capture states on a real
// BattleScreen, in both the H5 build and the patched v0.2.3 client.
func TestClientPlaysCaptureLikeOriginal(t *testing.T) {
	runServedBattleScript(t, "client_compat/battle_capture.mjs")
}

func TestCapturePatchLeavesUnknownClientsAlone(t *testing.T) {
	if patchCaptureShow([]byte("export class BattleScreen {}")) != nil {
		t.Fatal("a client without the shipped capture playback must keep its own")
	}
}

// The v0.2.3 compatibility patch must schedule a capture exactly like the H5
// build: client_compat/capture.js is client/src/capture.ts without types, and
// the patched captureSteps is the type-stripped method from client/src/battle.ts.
func TestClientCaptureScriptMatchesSource(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node is needed for the client check")
	}
	source := filepath.Join("..", "..", "..", "client", "src")
	if _, err := os.Stat(filepath.Join(source, "capture.ts")); os.IsNotExist(err) {
		t.Skip("client source is not in this checkout")
	}
	strip := func(name string) string {
		out, err := exec.Command(node, "--no-warnings", "-e",
			`process.stdout.write(require("node:module").stripTypeScriptTypes(require("fs").readFileSync(process.argv[1], "utf8")))`,
			filepath.Join(source, name)).Output()
		if err != nil {
			t.Skipf("Node cannot strip TypeScript: %v", err)
		}
		return string(out)
	}
	if got := strip("capture.ts"); got != string(clientCaptureJS) {
		t.Fatal("client_compat/capture.js is out of date: regenerate it from client/src/capture.ts")
	}
	section := func(src string) string {
		start := strings.Index(src, "捕捉（原版 oft.cpp 35..46")
		end := strings.Index(src[max(start, 0):], "\n  }\n")
		if start < 0 || end < 0 {
			t.Fatal("captureSteps not found")
		}
		body := strings.Replace(src[start:start+end], "private captureSteps", "captureSteps", 1)
		return regexp.MustCompile(`\s+`).ReplaceAllString(body, "")
	}
	patched := patchCaptureShow([]byte(shippedCaptureSteps))
	if patched == nil {
		t.Fatal("the patch no longer applies to its own anchor")
	}
	if a, b := section(strip("battle.ts")), section(string(patched)); a != b {
		t.Fatalf("patched captureSteps differs from client/src/battle.ts:\nsource:  %s\npatched: %s", a, b)
	}
}
