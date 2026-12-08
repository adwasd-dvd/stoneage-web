package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBattleMusicReadsOpeningMode(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	files := os.DirFS(dir)
	handler := clientFieldCompatibility(http.FileServerFS(files), files)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/main.js", nil))
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(),
		"battleBgm(m.battleMode === 1 ? false : m.battleMode === 2 || m.battleMode === 6 || m.pvp || m.event, field.floor, fieldBgm)") {
		t.Fatal("正在提供的客户端应使用原版开场类型取战斗曲")
	}
}
