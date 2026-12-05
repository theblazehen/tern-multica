package theme

import (
	"regexp"
	"sort"
	"strings"
	"testing"
)

func TestSheets(t *testing.T) {
	sheets := Sheets()
	names := make([]string, len(sheets))
	total := 0
	valid := regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	for i, s := range sheets {
		names[i] = s[0]
		total += len(s[1])
		if !valid.MatchString(s[0]) {
			t.Errorf("sheet name %q is not a valid RegisterStyle name", s[0])
		}
		css := s[1]
		if strings.TrimSpace(css) == "" {
			t.Errorf("sheet %s is empty", s[0])
		}
		if strings.Count(css, "{") != strings.Count(css, "}") {
			t.Errorf("sheet %s: unbalanced braces", s[0])
		}
		// program sheets drop these (css.md "Scoped sheets"); keep them out so nothing silently vanishes
		for _, bad := range []string{"url(", "position: fixed", "@import", ":has(", "rem;", "@container"} {
			if strings.Contains(css, bad) {
				t.Errorf("sheet %s uses %q, which Tern drops in program sheets", s[0], bad)
			}
		}
	}
	if !sort.StringsAreSorted(names) || names[0] != "00-theme" {
		t.Errorf("sheets must install first and in order: %v", names)
	}
	if total > 128<<10 {
		t.Errorf("theme is %d bytes; keep it well under the 256 KiB surface budget", total)
	}
}

func TestTokensDefineEveryVariableUsed(t *testing.T) {
	var all strings.Builder
	for _, s := range Sheets() {
		all.WriteString(s[1])
	}
	css := all.String()
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`(--mc-[a-z0-9-]+)\s*:`).FindAllStringSubmatch(css, -1) {
		defined[m[1]] = true
	}
	for _, m := range regexp.MustCompile(`var\((--mc-[a-z0-9-]+)`).FindAllStringSubmatch(css, -1) {
		if !defined[m[1]] {
			t.Errorf("%s is used but never defined", m[1])
		}
	}
	// both palettes define the same token set
	web, tern := read("css/tokens-web.css"), read("css/tokens-tern.css")
	re := regexp.MustCompile(`(--mc-[a-z0-9-]+)\s*:`)
	set := func(s string) map[string]bool {
		out := map[string]bool{}
		for _, m := range re.FindAllStringSubmatch(s, -1) {
			out[m[1]] = true
		}
		return out
	}
	w, tt := set(web), set(tern)
	for k := range w {
		if !tt[k] {
			t.Errorf("tokens-tern.css lacks %s", k)
		}
	}
	for k := range tt {
		if !w[k] {
			t.Errorf("tokens-web.css lacks %s", k)
		}
	}
}
