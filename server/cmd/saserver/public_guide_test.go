package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func TestPublicGuideHTTP(t *testing.T) {
	mux := http.NewServeMux()
	registerPublicGuide(mux, &data.Game{PetTalk: guidePetTalk()})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	var original string
	for _, tc := range []struct {
		method, path string
		status       int
	}{
		{"GET", "/guide/v1/catalog.json", 200}, {"GET", "/guide/v1/catalog.json?user=private", 200}, {"HEAD", "/guide/v1/catalog.json", 200}, {"POST", "/guide/v1/catalog.json", 405}, {"GET", "/guide/v2/catalog.json", 404}, {"GET", "/guide/v1/catalog.json/extra", 404},
	} {
		req, _ := http.NewRequest(tc.method, srv.URL+tc.path, nil)
		req.Header.Set("Cookie", "character=private")
		res, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != tc.status || tc.method == "HEAD" && len(raw) != 0 {
			t.Fatal(tc, res.StatusCode, err)
		}
		if tc.status != 200 || tc.method != "GET" {
			continue
		}
		if res.Header.Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(res.Header.Get("Content-Type"), "application/json") || res.Header.Get("Set-Cookie") != "" {
			t.Fatal(res.Header)
		}
		if original != "" && original != string(raw) {
			t.Fatal("query influenced snapshot")
		}
		original = string(raw)
		for _, term := range []string{"private", "answer", "卡娜", "goldOnHand", "questKnowledge", "accountId", "角色存档"} {
			if strings.Contains(original, term) {
				t.Fatal(term)
			}
		}
		var got struct {
			Schema                                         string
			DarkCave                                       []json.RawMessage
			Travel, Materials, Storage, Brothers, JOT, SOT []json.RawMessage
		}
		if json.Unmarshal(raw, &got) != nil || got.Schema != "stoneage.guide.v1" || len(got.DarkCave) != 2 || len(got.Travel) < 4 || len(got.Materials) < 1 || len(got.Storage) != 4 || !strings.Contains(string(got.Storage[0]), "跟宠") || len(got.Brothers) != 5 || len(got.JOT) != 28 || len(got.SOT) != 28 {
			t.Fatal("missing public records")
		}
	}
}

// Exercise the stamped modules with a real HTTP client in a separate process.
func TestClientPublicGuide(t *testing.T) {
	dir := os.Getenv("STONEAGE_TEST_CLIENT")
	if dir == "" {
		t.Skip("set the shipped client directory")
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js not available")
	}
	files := os.DirFS(dir)
	mux := http.NewServeMux()
	g := &data.Game{}
	if root := os.Getenv("STONEAGE_TEST_DATA"); root != "" {
		g, err = data.Load(root)
		if err != nil {
			t.Fatal(err)
		}
	}
	g.PetTalk = guidePetTalk()
	registerPublicGuide(mux, g)
	mux.Handle("/", clientFieldCompatibility(http.FileServerFS(files), files))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	tmp := t.TempDir()
	for _, name := range []string{"assist", "assist_help", "battle_recovery"} {
		res, err := http.Get(srv.URL + "/dist/" + name + ".js")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != 200 {
			t.Fatal(err, res.StatusCode)
		}
		if err := os.WriteFile(filepath.Join(tmp, name+".js"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(node, "--test", "client_compat/guide.test.mjs")
	cmd.Env = append(os.Environ(), "STONEAGE_GUIDE_URL="+srv.URL, "STONEAGE_ASSIST_MODULES="+tmp)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func guidePetTalk() map[int]string {
	if dir := os.Getenv("STONEAGE_TEST_DATA"); dir != "" {
		return data.LoadPetTalk(filepath.Join(dir, "npc"))
	}
	return map[int]string{
		718: "EVENTRUN27:|FREE:LV>0|PET:LV=15|FLOOR:1400|LimitLevel:20|TalkMsg:privateOVER",
		401: "EVENTRUN23:|FREE:LV>0|PET:LV=25|FLOOR:5578|LimitLevel:30|OVER|EVENTRUN24:|FREE:LV>0|PET:LV=25|FLOOR:5577|LimitLevel:30|OVER",
	}
}
