// Command gmsvref lists where a keyword appears in the GMSV reference C/Lua
// source, the GMSV reference data pack, this repository's Go server and the
// game data this server loads, grouped by source as file:line snippets.
//
// It is the comparison step for server-behaviour work: run it before changing
// a rule and cite the reference lines in the issue or pull request. Keywords
// can be function names, NPC names, item or skill ids, or Chinese strings.
// Reference files encoded as GBK or Big5 are matched and decoded to UTF-8.
//
// The reference trees are not part of the repository. Point the tool at them
// with GMSVREF_CODE and GMSVREF_DATA, or keep them under a docs/gmsv-code and
// docs/ok-gmsv-data directory in a parent of the working directory.
package main

import (
	"bufio"
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// source is one searched tree.
type source struct {
	key   string // short id used by -src
	label string // heading shown in the output
	env   string // environment variable that overrides root
	root  string // resolved directory; empty when not found
	isGo  bool   // apply the _test.go filter
}

// hit is one matching line.
type hit struct {
	file string // slash-separated path relative to the source root
	line int
	text string
}

type options struct {
	word     bool // whole-word matching
	fold     bool // ASCII case-insensitive matching
	maxHits  int  // per source
	goTests  bool // include Go _test.go files
	maxBytes int64
}

// needle is one byte pattern of a keyword in a given encoding.
type needle struct {
	pattern []byte
	enc     encoding.Encoding // nil for UTF-8 and plain ASCII
}

var (
	gbk  = simplifiedchinese.GBK
	big5 = traditionalchinese.Big5
)

func main() {
	var (
		srcList  = flag.String("src", "code,data,go,gamedata", "comma-separated sources: code, data, go, gamedata")
		word     = flag.Bool("w", false, "match whole words only (always on for numeric keywords)")
		fold     = flag.Bool("i", false, "ignore ASCII case")
		maxHits  = flag.Int("max", 30, "maximum lines shown per source and keyword (0 for all)")
		markdown = flag.Bool("md", false, "print a Markdown table for issues and pull requests")
		goTests  = flag.Bool("tests", false, "include Go _test.go files")
		showRoot = flag.Bool("roots", false, "print the resolved source directories and exit")
	)
	flag.Usage = usage
	flag.Parse()

	sources := resolveSources(mustGetwd())
	if *showRoot {
		for _, s := range sources {
			root := s.root
			if root == "" {
				root = "(未找到，设置 " + s.env + ")"
			}
			fmt.Printf("%-8s %-10s %s\n", s.key, s.env, root)
		}
		return
	}
	if flag.NArg() == 0 {
		usage()
		os.Exit(2)
	}
	selected, err := selectSources(sources, *srcList)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	opts := options{word: *word, fold: *fold, maxHits: *maxHits, goTests: *goTests, maxBytes: 16 << 20}
	out := bufio.NewWriter(os.Stdout)
	incomplete := false
	for _, kw := range flag.Args() {
		if strings.TrimSpace(kw) == "" {
			continue
		}
		results := make([][]hit, len(selected))
		errs := make([]error, len(selected))
		for i, s := range selected {
			if s.root == "" {
				errs[i] = fmt.Errorf("未找到目录（设置 %s）", s.env)
			} else {
				results[i], errs[i] = search(s, kw, opts)
			}
			if errs[i] != nil {
				incomplete = true
				fmt.Fprintf(os.Stderr, "%s 未扫描: %v\n", s.label, errs[i])
			}
		}
		if *markdown {
			writeMarkdown(out, kw, selected, results, errs, opts.maxHits)
		} else {
			writeText(out, kw, selected, results, errs, opts.maxHits)
		}
	}
	out.Flush()
	if incomplete {
		// An unscanned source must not read as "GMSV has no counterpart".
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `用法: go run ./tools/gmsvref [选项] 关键字 [关键字...]

在 GMSV 参考 C/Lua、参考数据包、本服 server/ 和本服游戏数据中检索关键字，
按来源列出 文件:行号 片段。参考数据按 GBK/Big5 解码后显示。

目录（环境变量优先，否则从当前目录向上查找）:
  GMSVREF_CODE      GMSV 参考 C/Lua 源码    默认 docs/gmsv-code
  GMSVREF_DATA      GMSV 参考数据包         默认 docs/ok-gmsv-data
  GMSVREF_GO        本服服务端              默认仓库的 server/
  GMSVREF_GAMEDATA  本服游戏数据            默认 $STONEAGE_TEST_DATA，再退到仓库的 gamedata/

选项:
`)
	flag.PrintDefaults()
}

func mustGetwd() string {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	}
	return wd
}

// resolveSources finds the four trees from the environment or by walking up
// from start.
func resolveSources(start string) []source {
	sources := []source{
		{key: "code", label: "GMSV C/Lua", env: "GMSVREF_CODE"},
		{key: "data", label: "GMSV 数据", env: "GMSVREF_DATA"},
		{key: "go", label: "本服 server", env: "GMSVREF_GO", isGo: true},
		{key: "gamedata", label: "本服数据", env: "GMSVREF_GAMEDATA"},
	}
	repo := findUp(start, func(dir string) bool { return isFile(filepath.Join(dir, "server", "go.mod")) })
	if repo == "" {
		// Running from inside server/ itself.
		if dir := findUp(start, func(dir string) bool {
			return isFile(filepath.Join(dir, "go.mod")) && isDir(filepath.Join(dir, "internal", "battle"))
		}); dir != "" {
			repo = filepath.Dir(dir)
		}
	}
	for i := range sources {
		s := &sources[i]
		if v := os.Getenv(s.env); v != "" {
			if isDir(v) {
				s.root = v
			}
			continue
		}
		switch s.key {
		case "code":
			s.root = findUpDir(start, filepath.Join("docs", "gmsv-code"))
		case "data":
			s.root = findUpDir(start, filepath.Join("docs", "ok-gmsv-data"))
		case "go":
			if repo != "" {
				s.root = filepath.Join(repo, "server")
			}
		case "gamedata":
			if v := os.Getenv("STONEAGE_TEST_DATA"); v != "" && isDir(v) {
				s.root = v
			} else if repo != "" && isDir(filepath.Join(repo, "gamedata")) {
				s.root = filepath.Join(repo, "gamedata")
			}
		}
	}
	for i := range sources {
		sources[i].root = realDir(sources[i].root)
	}
	return sources
}

// realDir resolves symlinks so that filepath.WalkDir, which does not follow
// a symlinked root, scans the directory itself. It returns "" when dir is
// empty or cannot be resolved to a directory.
func realDir(dir string) string {
	if dir == "" {
		return ""
	}
	resolved, err := filepath.EvalSymlinks(dir)
	if err != nil || !isDir(resolved) {
		return ""
	}
	return resolved
}

func selectSources(all []source, list string) ([]source, error) {
	var out []source
	for _, key := range strings.Split(list, ",") {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		found := false
		for _, s := range all {
			if s.key == key {
				out = append(out, s)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("未知来源 %q（可用 code、data、go、gamedata）", key)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("没有选择任何来源")
	}
	return out, nil
}

func findUp(start string, ok func(string) bool) string {
	dir := start
	for {
		if ok(dir) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

func findUpDir(start, rel string) string {
	dir := findUp(start, func(dir string) bool { return isDir(filepath.Join(dir, rel)) })
	if dir == "" {
		return ""
	}
	return filepath.Join(dir, rel)
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

// needles returns the byte patterns for kw in UTF-8, GBK and Big5. Patterns
// that cannot be encoded or duplicate an earlier one are dropped.
func needles(kw string, fold bool) []needle {
	if fold {
		kw = asciiLower(kw)
	}
	out := []needle{{pattern: []byte(kw)}}
	for _, enc := range []encoding.Encoding{gbk, big5} {
		b, err := enc.NewEncoder().Bytes([]byte(kw))
		if err != nil {
			continue
		}
		dup := false
		for _, n := range out {
			if bytes.Equal(n.pattern, b) {
				dup = true
			}
		}
		if !dup {
			out = append(out, needle{pattern: b, enc: enc})
		}
	}
	return out
}

func asciiLower(s string) string {
	b := []byte(s)
	asciiLowerBytes(b)
	return string(b)
}

func asciiLowerBytes(b []byte) {
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
}

func isNumeric(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

var skipDirs = map[string]bool{".git": true, "node_modules": true, "dist": true, ".cache": true}

// search walks one source and returns every matching line.
func search(s source, kw string, opts options) ([]hit, error) {
	word := opts.word || isNumeric(kw)
	ns := needles(kw, opts.fold)
	want := kw
	if opts.fold {
		want = asciiLower(kw)
	}
	root, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return nil, err
	}
	if !isDir(root) {
		return nil, fmt.Errorf("%s 不是目录", s.root)
	}
	var hits []hit
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if path == root {
				return err // the source itself could not be read
			}
			return nil // unreadable entries below it are skipped
		}
		if d.IsDir() {
			if path != root && skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if s.isGo && !opts.goTests && strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > opts.maxBytes {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil || isBinary(body) {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		hits = append(hits, matchFile(filepath.ToSlash(rel), body, ns, want, word, opts.fold)...)
		return nil
	})
	return hits, err
}

func isBinary(b []byte) bool {
	if len(b) > 8000 {
		b = b[:8000]
	}
	return bytes.IndexByte(b, 0) >= 0
}

// matchFile returns the matching lines of one file. A byte match only counts
// once the line, decoded with the matching encoding, still contains the
// keyword; this drops matches that straddle double-byte characters.
func matchFile(rel string, body []byte, ns []needle, want string, word, fold bool) []hit {
	hay := body
	if fold {
		hay = append([]byte(nil), body...)
		asciiLowerBytes(hay)
	}
	any := false
	for _, n := range ns {
		if bytes.Contains(hay, n.pattern) {
			any = true
			break
		}
	}
	if !any {
		return nil
	}
	var hits []hit
	lineNo := 0
	for start := 0; start < len(body); {
		end := bytes.IndexByte(body[start:], '\n')
		if end < 0 {
			end = len(body)
		} else {
			end += start
		}
		lineNo++
		raw := bytes.TrimRight(body[start:end], "\r")
		cmp := hay[start : start+len(raw)]
		for _, n := range ns {
			if !bytes.Contains(cmp, n.pattern) {
				continue
			}
			text := decodeLine(raw, n.enc)
			check := text
			if fold {
				check = asciiLower(text)
			}
			if containsKeyword(check, want, word) {
				hits = append(hits, hit{file: rel, line: lineNo, text: text})
				break
			}
		}
		start = end + 1
	}
	return hits
}

// decodeLine converts one line to UTF-8. Valid UTF-8 is kept; otherwise the
// encoding of the matching needle is used, defaulting to GBK.
func decodeLine(raw []byte, enc encoding.Encoding) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	if enc == nil {
		enc = gbk
	}
	out, err := enc.NewDecoder().Bytes(raw)
	if err != nil {
		return strings.ToValidUTF8(string(raw), "?")
	}
	return string(out)
}

func containsKeyword(text, kw string, word bool) bool {
	if !word {
		return strings.Contains(text, kw)
	}
	for off := 0; ; {
		i := strings.Index(text[off:], kw)
		if i < 0 {
			return false
		}
		i += off
		before, _ := utf8.DecodeLastRuneInString(text[:i])
		after, _ := utf8.DecodeRuneInString(text[i+len(kw):])
		if !isWordRune(before) && !isWordRune(after) {
			return true
		}
		off = i + 1
	}
}

func isWordRune(r rune) bool {
	return r == '_' || ('0' <= r && r <= '9') || ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z')
}

// snippet trims whitespace and shortens long lines around the keyword.
func snippet(text, kw string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\t", " "))
	const width = 140
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	find, key := asciiLower(text), asciiLower(kw)
	at := 0
	if i := strings.Index(find, key); i >= 0 {
		at = utf8.RuneCountInString(text[:i])
	}
	from := at - width/3
	if from < 0 {
		from = 0
	}
	to := from + width
	if to > len(runes) {
		to = len(runes)
		from = to - width
	}
	s := string(runes[from:to])
	if from > 0 {
		s = "…" + s
	}
	if to < len(runes) {
		s += "…"
	}
	return s
}

func writeText(w io.Writer, kw string, sources []source, results [][]hit, errs []error, max int) {
	fmt.Fprintf(w, "### %s\n", kw)
	for i, s := range sources {
		if errs[i] != nil {
			fmt.Fprintf(w, "== %s：未扫描，%v\n", s.label, errs[i])
			continue
		}
		hits := results[i]
		fmt.Fprintf(w, "== %s  %s  (%d)\n", s.label, s.root, len(hits))
		for j, h := range hits {
			if max > 0 && j >= max {
				fmt.Fprintf(w, "   … 另有 %d 处未显示（用 -max 调整）\n", len(hits)-max)
				break
			}
			fmt.Fprintf(w, "%s:%d: %s\n", h.file, h.line, snippet(h.text, kw))
		}
	}
	fmt.Fprintln(w)
}

func writeMarkdown(w io.Writer, kw string, sources []source, results [][]hit, errs []error, max int) {
	fmt.Fprintf(w, "**`%s`**\n\n| 来源 | 位置 | 片段 |\n| --- | --- | --- |\n", kw)
	for i, s := range sources {
		if errs[i] != nil {
			fmt.Fprintf(w, "| %s | 未扫描 | %s |\n", s.label, mdCell(errs[i].Error()))
			continue
		}
		hits := results[i]
		if len(hits) == 0 {
			fmt.Fprintf(w, "| %s | 无 | |\n", s.label)
			continue
		}
		for j, h := range hits {
			if max > 0 && j >= max {
				fmt.Fprintf(w, "| %s | 另有 %d 处 | |\n", s.label, len(hits)-max)
				break
			}
			fmt.Fprintf(w, "| %s | `%s:%d` | %s |\n", s.label, h.file, h.line, mdCell(snippet(h.text, kw)))
		}
	}
	fmt.Fprintln(w)
}

func mdCell(s string) string {
	s = strings.ReplaceAll(s, "|", "\\|")
	s = strings.ReplaceAll(s, "`", "'")
	return "`" + s + "`"
}
