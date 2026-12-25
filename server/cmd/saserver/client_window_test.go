package main

import (
	"bytes"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestClientClosesAnsweredWindow plays the NpcWindow kind "close" (#660) on
// both client entries with the served window code, shops and UI (#2725).
func TestClientClosesAnsweredWindow(t *testing.T) {
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		files := os.DirFS(dir)
		handler := clientFieldCompatibility(http.FileServerFS(files), files)
		served := t.TempDir()
		scripts, err := fs.Glob(files, "dist/*.js")
		if err != nil || len(scripts) == 0 {
			t.Fatalf("client scripts: %v %v", scripts, err)
		}
		for _, name := range scripts {
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/"+name, nil))
			if res.Code != http.StatusOK {
				t.Fatalf("GET %s: status %d", name, res.Code)
			}
			if err := os.WriteFile(filepath.Join(served, filepath.Base(name)), res.Body.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
		}
		if output, err := exec.Command(node, "client_compat/window_close.mjs", served).CombinedOutput(); err != nil {
			t.Fatalf("window_close.mjs: %v\n%s", err, output)
		}
	})
}

func TestWindowClosePatchNeedsTheWholeListener(t *testing.T) {
	const marker = `m.kind === "close"`
	main := []byte("before\n" + npcWindowListener + "after\n")
	patched := patchWindowClose(main)
	if bytes.Count(patched, []byte(marker)) != 1 {
		t.Fatalf("the v0.2.3 listener must handle close once:\n%s", patched)
	}
	if again := patchWindowClose(patched); !bytes.Equal(again, patched) {
		t.Fatal("patching twice must change nothing")
	}
	if patchWindowClose(nil) != nil {
		t.Fatal("a client without main.js must stay without it")
	}
	for name, other := range map[string]string{
		"two listeners":  string(main) + npcWindowListener,
		"changed line":   strings.Replace(string(main), "petSkillShop.close();", "petSkillShop.hide();", 1),
		"no input box":   strings.Replace(string(main), "npcInput?.remove(); ", "", 1),
		"only the start": `    c.on("NpcWindow", (m) => {` + "\n      shop.close();\n    });\n",
		"already closes": strings.Replace(string(main), "      shop.close();\n", "      if ("+marker+") return;\n      shop.close();\n", 1),
	} {
		if got := patchWindowClose([]byte(other)); string(got) != other {
			t.Errorf("%s: the client must keep its own listener", name)
		}
	}
}
