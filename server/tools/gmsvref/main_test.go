package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path string, body []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
}

func encode(t *testing.T, s string, gbkOrBig5 bool) []byte {
	t.Helper()
	enc := big5
	if gbkOrBig5 {
		enc = gbk
	}
	b, err := enc.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSearchDecodesGBKAndBig5(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "npc", "a.arg"), encode(t, "name:舍已为友\r\nskill:34\r\n", true))
	writeFile(t, filepath.Join(root, "npc", "b.arg"), encode(t, "name:舍已為友\nother:1\n", false))
	writeFile(t, filepath.Join(root, "blob.bin"), []byte("舍已为友\x00"))
	s := source{key: "data", root: root}

	hits, err := search(s, "舍已为友", options{maxBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].file != "npc/a.arg" || hits[0].line != 1 || hits[0].text != "name:舍已为友" {
		t.Fatalf("simplified hits = %+v", hits)
	}
	hits, _ = search(s, "舍已為友", options{maxBytes: 1 << 20})
	if len(hits) != 1 || hits[0].file != "npc/b.arg" || hits[0].text != "name:舍已為友" {
		t.Fatalf("traditional hits = %+v", hits)
	}
}

func TestSearchNumericKeywordsMatchWholeWords(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "item.txt"), []byte("a,20613,b\nc,120613,d\ne,20613x\nf=20613;\n"))
	hits, _ := search(source{root: root}, "20613", options{maxBytes: 1 << 20})
	var lines []int
	for _, h := range hits {
		lines = append(lines, h.line)
	}
	if len(lines) != 2 || lines[0] != 1 || lines[1] != 4 {
		t.Fatalf("lines = %v", lines)
	}
}

func TestSearchCaseFoldAndGoTestFilter(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "battle", "skill.go"), []byte("func toxinWeapon() {} // PROFESSION_TOXIN_WEAPON\n"))
	writeFile(t, filepath.Join(root, "battle", "skill_test.go"), []byte("// PROFESSION_toxin_weapon\n"))
	s := source{root: root, isGo: true}

	if hits, _ := search(s, "PROFESSION_toxin_weapon", options{maxBytes: 1 << 20}); len(hits) != 0 {
		t.Fatalf("case-sensitive hits = %+v", hits)
	}
	hits, _ := search(s, "PROFESSION_toxin_weapon", options{fold: true, maxBytes: 1 << 20})
	if len(hits) != 1 || hits[0].file != "battle/skill.go" {
		t.Fatalf("folded hits = %+v", hits)
	}
	hits, _ = search(s, "PROFESSION_toxin_weapon", options{fold: true, goTests: true, maxBytes: 1 << 20})
	if len(hits) != 2 {
		t.Fatalf("with tests = %+v", hits)
	}
}

func TestGBKMatchMustSurviveDecoding(t *testing.T) {
	// "@A" appears as raw bytes inside a GBK double-byte character but is
	// not part of the decoded text.
	line := encode(t, "丂", true) // 0x81 0x40
	if !bytes.Contains(line, []byte("@")) {
		t.Skip("fixture no longer contains the trail byte")
	}
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "x.txt"), line)
	if hits, _ := search(source{root: root}, "@", options{maxBytes: 1 << 20}); len(hits) != 0 {
		t.Fatalf("false GBK hit: %+v", hits)
	}
}

func TestResolveSourcesFromEnvAndParents(t *testing.T) {
	base := t.TempDir()
	repo := filepath.Join(base, "worktrees", "topic")
	for _, dir := range []string{
		filepath.Join(base, "docs", "gmsv-code"),
		filepath.Join(base, "docs", "ok-gmsv-data"),
		filepath.Join(repo, "server", "internal", "battle"),
		filepath.Join(repo, "gamedata"),
	} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(repo, "server", "go.mod"), []byte("module sa/server\n"))
	t.Setenv("STONEAGE_TEST_DATA", "")
	t.Setenv("GMSVREF_CODE", "")
	t.Setenv("GMSVREF_DATA", "")
	t.Setenv("GMSVREF_GO", "")
	t.Setenv("GMSVREF_GAMEDATA", "")

	got := map[string]string{}
	for _, s := range resolveSources(filepath.Join(repo, "server", "internal", "battle")) {
		got[s.key] = s.root
	}
	want := map[string]string{
		"code":     filepath.Join(base, "docs", "gmsv-code"),
		"data":     filepath.Join(base, "docs", "ok-gmsv-data"),
		"go":       filepath.Join(repo, "server"),
		"gamedata": filepath.Join(repo, "gamedata"),
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}

	other := t.TempDir()
	t.Setenv("GMSVREF_CODE", other)
	t.Setenv("STONEAGE_TEST_DATA", other)
	for _, s := range resolveSources(repo) {
		if (s.key == "code" || s.key == "gamedata") && s.root != other {
			t.Errorf("%s = %q, want env %q", s.key, s.root, other)
		}
	}
}

func TestMarkdownEscapesCells(t *testing.T) {
	var buf bytes.Buffer
	writeMarkdown(&buf, "x", []source{{label: "A", root: "/r"}, {label: "B", env: "GMSVREF_DATA"}},
		[][]hit{{{file: "f.c", line: 3, text: "a | `b` x"}}, nil},
		[]error{nil, errors.New("未找到目录（设置 GMSVREF_DATA）")}, 10)
	out := buf.String()
	if !strings.Contains(out, "| A | `f.c:3` | `a \\| 'b' x` |") || !strings.Contains(out, "| B | 未扫描 | `未找到目录（设置 GMSVREF_DATA）` |") {
		t.Fatalf("markdown:\n%s", out)
	}
}

// filepath.WalkDir does not follow a symlinked root. A symlinked reference
// tree must still be scanned, and a missing one must fail instead of
// reporting "no hits".
func TestSymlinkedRootIsScanned(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "real")
	writeFile(t, filepath.Join(target, "battle", "x.c"), []byte("int PROFESSION_scapegoat(void);\n"))
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	hits, err := search(source{root: link}, "PROFESSION_scapegoat", options{maxBytes: 1 << 20})
	if err != nil || len(hits) != 1 || hits[0].file != "battle/x.c" {
		t.Fatalf("symlinked root: hits %+v, err %v", hits, err)
	}

	t.Setenv("GMSVREF_CODE", link)
	for _, s := range resolveSources(base) {
		if s.key == "code" && s.root != target {
			t.Fatalf("resolved code root %q, want %q", s.root, target)
		}
	}

	if _, err := search(source{root: filepath.Join(base, "missing")}, "x", options{maxBytes: 1 << 20}); err == nil {
		t.Fatal("a missing root must be reported as unscanned")
	}
	broken := filepath.Join(base, "broken")
	if err := os.Symlink(filepath.Join(base, "gone"), broken); err != nil {
		t.Fatal(err)
	}
	if _, err := search(source{root: broken}, "x", options{maxBytes: 1 << 20}); err == nil {
		t.Fatal("a dangling symlink root must be reported as unscanned")
	}
}
