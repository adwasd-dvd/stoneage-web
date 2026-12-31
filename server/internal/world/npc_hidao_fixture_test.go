package world

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"sa/server/internal/data"
)

const (
	hidaoPlacement = "sa60/hidao2/hidao2.creata"
	hidaoArgument  = "sa60/hidao2/hidao21.arg"
	originalNPCEnv = "STONEAGE_FISHING_AREA_TEST_DATA"
)

// The optional manual entry still accepts the original Go-layout pack. The
// named runner entry below uses the raw, read-only reference, never the live
// data, a transplanted directory, or STONEAGE_TEST_ORIGINAL_DATA (another pack).
func TestLegacyHidaoOriginal(t *testing.T) {
	if os.Getenv("STONEAGE_ORIGINAL_NPC_TEST") != "1" {
		t.Skip("requires STONEAGE_ORIGINAL_NPC_TEST=1 and a verified original Go-layout pack")
	}
	runLegacyHidaoOriginal(t, loadHidaoOriginal(t, "STONEAGE_TEST_DATA", true))
}

func TestLegacyHidaoOriginalAcceptance(t *testing.T) {
	// Select by this literal top-level name in a separate process. Broad
	// current-pack runs must not load the reference even when it is mounted.
	// A focused acceptance gate must require six named children and zero skips.
	if !strings.Contains(flag.Lookup("test.run").Value.String(), t.Name()) {
		t.Skip("run the exact named original NPC acceptance in a separate process")
	}
	key := originalNPCEnv
	if os.Getenv(key) == "" && os.Getenv("STONEAGE_MISSION_PACK") != "" {
		key = "STONEAGE_MISSION_PACK"
	}
	runLegacyHidaoOriginal(t, loadHidaoOriginal(t, key, false))
}

// Original input and layout fingerprints: #53 comments 8244701857 / 8244811918.
// Copy, hash and load the same bytes; never write to or load through the mount.
func loadHidaoOriginal(t *testing.T, env string, mapped bool) *data.Game {
	t.Helper()
	root := os.Getenv(env)
	if root == "" {
		t.Fatalf("original NPC acceptance requires %s", env)
	}
	anchors := []struct{ name, digest string }{
		{"npc/" + hidaoPlacement, "227dba026560c2d9cdf23eae49d3567b3d00837a81ea465b1c821eaa5e6e4225"},
		{"npc/" + hidaoArgument, "a7040a3ca9d27c551e7b4d0e642791e15ad98b95e102cc9c7504b75d755b0925"},
		{"npc/jaruga/event/event.template", "59977295ed4637e948a4752426c53c9ff475a44951a2adbc5015799946db7013"},
	}
	layout := t.TempDir()
	files := []string{
		"battle/enemybase1.txt", "battle/enemy1.txt", "battle/group1.txt", "battle/encount.txt", "battle/exp.txt", "battle/petskill2.txt",
		"item/itemset6.txt", "item/itematom.txt", "question.txt", "jobdaily.txt", "mission.txt", "skillcode.txt",
	}
	manifest := make(map[string][sha256.Size]byte)
	copyFile := func(src, dst string) {
		t.Helper()
		digest, err := hidaoCopyFile(filepath.Join(root, filepath.FromSlash(src)), filepath.Join(layout, filepath.FromSlash(dst)))
		if err != nil {
			// Do not put execution host paths in test receipts.
			if pe, ok := err.(*os.PathError); ok {
				err = pe.Err
			}
			t.Fatalf("original %s: %v", src, err)
		}
		manifest[dst] = digest
	}
	for _, a := range anchors {
		copyFile(a.name, a.name)
		if got := fmt.Sprintf("%x", manifest[a.name]); got != a.digest {
			t.Fatalf("original fingerprint mismatch for %s: got %s want %s", a.name, got, a.digest)
		}
	}
	for _, rel := range files {
		src := rel
		if !mapped {
			src = path.Base(rel)
		}
		copyFile(src, rel)
	}
	for _, subtree := range []string{"map", "npc"} {
		start := filepath.Join(root, subtree)
		err := filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			name := filepath.ToSlash(rel)
			if _, copied := manifest[name]; !copied {
				copyFile(name, name)
			}
			return nil
		})
		if err != nil {
			if pe, ok := err.(*os.PathError); ok {
				err = pe.Err
			}
			t.Fatalf("enumerate original %s: %v", subtree, err)
		}
	}
	names := make([]string, 0, len(manifest))
	for name := range manifest {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, check := range []struct {
		group, fingerprint string
		count              int
	}{
		{"npc", "f9d8eda62f138412f16a6d572554300af37714a95c01d721bbacb24f027c364e", 3689},
		{"map", "05bbf8a5d431af24724a1f41b2212c5bdd7e5c145e92cfb1a58c1fb7dabbf384", 1289},
		{"tables", "5b2046f1f5c2eca7632cb28b6e15b8155986b01965d240970b96775cb3d1dd26", 12},
		{"all", "a63cbbac9bef85e231efcd4fbf1dababbefbb5f19137f76e3771351a2e0febbc", 4990},
	} {
		h := sha256.New()
		n := 0
		for _, name := range names {
			group, _, _ := strings.Cut(name, "/")
			if group != "npc" && group != "map" {
				group = "tables"
			}
			if check.group == "all" || check.group == group {
				io.WriteString(h, name+"\x00")
				digest := manifest[name]
				h.Write(digest[:])
				n++
			}
		}
		got := fmt.Sprintf("%x", h.Sum(nil))
		if n != check.count || got != check.fingerprint {
			t.Fatalf("original %s manifest: files=%d SHA256=%s want files=%d SHA256=%s", check.group, n, got, check.count, check.fingerprint)
		}
		t.Logf("original source=%s manifest=%s files=%d SHA256=%s", env, check.group, n, got)
	}
	g, err := data.Load(layout)
	if err != nil {
		t.Fatalf("load verified original NPC pack from test layout: %v", err)
	}
	return g
}

func hidaoCopyFile(src, dst string) ([sha256.Size]byte, error) {
	var zero [sha256.Size]byte
	info, err := os.Lstat(src)
	if err != nil {
		return zero, err
	}
	if !info.Mode().IsRegular() {
		return zero, fmt.Errorf("expected a regular input file")
	}
	in, err := os.Open(src)
	if err != nil {
		return zero, err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return zero, err
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return zero, err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), in)
	closeErr := out.Close()
	if copyErr != nil {
		return zero, copyErr
	}
	if closeErr != nil {
		return zero, closeErr
	}
	return [sha256.Size]byte(h.Sum(nil)), nil
}
