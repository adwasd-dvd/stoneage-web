package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestClientManorPoints(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set shipped client directory")
	}
	files := os.DirFS(dir)
	h := clientFieldCompatibility(http.FileServerFS(files), files)
	for path, needle := range map[string]string{"family": "this.lines.slice(0, 10).forEach", "menus": "family.js?v="} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequest(http.MethodGet, "/dist/"+path+".js", nil))
		body := r.Body.String()
		if r.Code != 200 || !strings.Contains(body, needle) || path == "family" && (!strings.Contains(body, "瑞尔亚斯") || !strings.Contains(body, "W = 6, H = 8")) {
			t.Errorf("%s points view not active", path)
		}
	}
}
