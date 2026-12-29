package main

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

// battleRead is what one read of dist/battle.js finds: the text, then err. With
// no text the file does not even open.
type battleRead struct {
	text string
	err  error
}

// battleReads is a client whose battle.js changes between reads, as when a
// build writes dist while the server starts. The last read repeats.
type battleReads struct {
	fs.FS
	reads []battleRead
	opens int
}

func (c *battleReads) Open(name string) (fs.File, error) {
	if name != "dist/battle.js" {
		return c.FS.Open(name)
	}
	read := c.reads[min(c.opens, len(c.reads)-1)]
	c.opens++
	if read.text == "" && read.err != nil {
		return nil, &fs.PathError{Op: "open", Path: name, Err: read.err}
	}
	file, err := fstest.MapFS{name: {Data: []byte(read.text)}}.Open(name)
	if err != nil || read.err == nil {
		return file, err
	}
	return brokenFile{file, read.err}, nil
}

type brokenFile struct {
	fs.File
	err error
}

func (f brokenFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	if err == io.EOF {
		err = f.err
	}
	return n, err
}

// What the battle screen is patched from and what the lists of known clients
// judge must be one and the same read of battle.js (review of 2206a46a, #2774).
// Two reads can see two files: a listed one then vouches for one nobody read,
// or an unlisted one takes the professions from one that is fine.
func TestClientBattleIsReadOnce(t *testing.T) {
	// serve builds the layer over the reads and gives every script of dist, or
	// "" for one that is not served.
	serve := func(t *testing.T, dir string, reads ...battleRead) (http.Handler, map[string]string) {
		t.Helper()
		files := &battleReads{FS: os.DirFS(dir), reads: reads}
		handler := clientFieldCompatibility(http.FileServerFS(files), files)
		if files.opens != 1 {
			t.Errorf("the layer read battle.js %d times, want once", files.opens)
		}
		scripts, err := filepath.Glob(filepath.Join(dir, "dist", "*.js"))
		if err != nil || len(scripts) == 0 {
			t.Fatalf("no scripts in dist: %v", err)
		}
		served := map[string]string{}
		for _, script := range append(scripts, "assist.js", "battle_recovery.js", "profession_battle.js") {
			name := filepath.Base(script)
			res := httptest.NewRecorder()
			handler.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/dist/"+name, nil))
			if res.Code == http.StatusOK {
				served[name] = res.Body.String()
			} else {
				served[name] = ""
			}
		}
		return handler, served
	}
	// Any change to battle.js changes the stamp on every import.
	stamp := regexp.MustCompile(`\?v=[0-9A-Za-z]+`)
	plain := func(text string) string { return stamp.ReplaceAllString(text, "") }
	check := func(t *testing.T, node, dir, client, lookup string) {
		noTarget, noWalk := strikeOutOfReach(t, client, lookup)
		good := battleRead{text: client}
		late := errors.New("the file went away")
		_, known := serve(t, dir, good)
		for name, v := range map[string]struct {
			reads []battleRead
			as    battleRead // the client that must be served, as if it never changed
			mark  bool       // with the professions
			raw   bool       // battle.js straight from the files
		}{
			"no change":                               {[]battleRead{good}, good, true, false},
			"unreachable target, then the known one":  {[]battleRead{{text: noTarget}, good}, battleRead{text: noTarget}, false, false},
			"unreachable walk, then the known one":    {[]battleRead{{text: noWalk}, good}, battleRead{text: noWalk}, false, false},
			"one more line, then the known one":       {[]battleRead{{text: client + "\n"}, good}, battleRead{text: client + "\n"}, false, false},
			"the known one, then unreachable target":  {[]battleRead{good, {text: noTarget}}, good, true, false},
			"the known one, then unreachable walk":    {[]battleRead{good, {text: noWalk}}, good, true, false},
			"the known one, then one more line":       {[]battleRead{good, {text: client + "\n"}}, good, true, false},
			"the known one, then none":                {[]battleRead{good, {err: fs.ErrNotExist}}, good, true, false},
			"the known one, then half of it":          {[]battleRead{good, {text: client[:len(client)/2]}}, good, true, false},
			"none, then the known one":                {[]battleRead{{err: fs.ErrNotExist}, good}, battleRead{err: fs.ErrNotExist}, false, true},
			"cut off by an error, then the known one": {[]battleRead{{client[:len(client)/2], late}, good}, battleRead{err: fs.ErrNotExist}, false, true},
			"whole but for an error, then the known":  {[]battleRead{{client, late}, good}, battleRead{err: fs.ErrNotExist}, false, true},
		} {
			t.Run(name, func(t *testing.T) {
				_, want := serve(t, dir, v.as)
				handler, got := serve(t, dir, v.reads...)
				if v.raw {
					// Nothing to patch: the files give what they have by now.
					want["battle.js"] = client
				}
				if got["battle.js"] != want["battle.js"] {
					t.Error("battle.js is not the one of the first read")
				}
				for name := range want {
					if plain(got[name]) != plain(want[name]) {
						t.Errorf("%s is not as it is for the client of the first read", name)
					}
					// The assist goes into main, battle and aismart together, so
					// only a battle.js that was read leaves the others as they are.
					if !v.raw && name != "battle.js" && plain(got[name]) != plain(known[name]) {
						t.Errorf("%s lost its own changes over battle.js", name)
					}
				}
				for _, mark := range []string{"let previousTarget = t0;", "previousTarget = t;", "syncProfessionBattleMP(this, m);", "this.professionCharging = false;", `case "profession_boundary":`, `"结界"`} {
					if strings.Contains(got["battle.js"], mark) != v.mark {
						t.Errorf("%q served: %t, want %t", mark, !v.mark, v.mark)
					}
				}
				if strings.Contains(got["battle.js"], "this.menuAt = 0; this.petMenuAt = 0; this.selecting = false;") == v.raw {
					t.Errorf("the changes to any client served: %t, want %t", v.raw, !v.raw)
				}
				if v.raw && !strings.Contains(client, "jointSteps(") {
					return // the harness plays a client that knows joint combos
				}
				runServedHarness(t, node, dir, handler, "client_compat/battle_profession_strike.mjs")
			})
		}
		t.Run("none at all", func(t *testing.T) {
			_, got := serve(t, dir, battleRead{err: fs.ErrNotExist})
			for name := range known {
				if (got[name] == "") != (name == "battle.js") {
					t.Errorf("%s served: %t, with battle.js missing", name, got[name] != "")
				}
			}
		})
	}
	forEachClientEntry(t, func(t *testing.T, node, dir string) {
		client, err := os.ReadFile(filepath.Join(dir, "dist", "battle.js"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(t.Name(), "/shipped") {
			check(t, node, dir, string(client), "this.fighters.get")
			return
		}
		check(t, node, dir, string(client), "this.who")
		t.Run("last build", func(t *testing.T) { check(t, node, dir, lastSummonBuild(t, node, dir), "this.fighters.get") })
	})
}
