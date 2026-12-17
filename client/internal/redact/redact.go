package redact

import (
	"bytes"
	"regexp"
)

// pattern pairs a secret's regexp with literals one of which every match contains, so the regexp only runs
// on text that could hold a match. Most trace lines hold none, and the literal scan is far cheaper.
type pattern struct {
	re          *regexp.Regexp
	literals    [][]byte
	fold        bool // match literals case-insensitively
	replacement []byte
}

func lits(s ...string) [][]byte {
	out := make([][]byte, len(s))
	for i, v := range s {
		out[i] = []byte(v)
	}
	return out
}

var patterns = []pattern{
	{re: regexp.MustCompile(`(?i)([a-z][a-z0-9+.-]*://)[^/\s@"<>]+@`), literals: lits("://"), replacement: []byte("$1")},
	{re: regexp.MustCompile(`sk-ant-[a-zA-Z0-9\-_]{16,}`), literals: lits("sk-ant-")},
	{re: regexp.MustCompile(`sk-(proj-)?[a-zA-Z0-9\-_]{20,}`), literals: lits("sk-")},
	{re: regexp.MustCompile(`gh[pousr]_[A-Za-z0-9_]{24,}`), literals: lits("ghp_", "gho_", "ghu_", "ghs_", "ghr_")},
	{re: regexp.MustCompile(`AKIA[0-9A-Z]{16}`), literals: lits("AKIA")},
	{re: regexp.MustCompile(`xox[baprs]-[A-Za-z0-9\-]{10,}`), literals: lits("xoxb-", "xoxa-", "xoxp-", "xoxr-", "xoxs-")},
	{re: regexp.MustCompile(`spanley_(dev|enr)_[a-f0-9]{16,}`), literals: lits("spanley_dev_", "spanley_enr_")},
	{re: regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9\-\._~\+/]+=*`), literals: lits("bearer"), fold: true},
	{re: regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----[\s\S]*?-----END [A-Z ]*PRIVATE KEY-----`), literals: lits("-----BEGIN ")},
}

var mask = []byte("[REDACTED]")

func (p pattern) mayMatch(b []byte) bool {
	for _, l := range p.literals {
		if p.fold {
			if containsFold(b, l) {
				return true
			}
		} else if bytes.Contains(b, l) {
			return true
		}
	}
	return false
}

// containsFold reports whether b contains the lower-case ASCII literal l in any letter case.
func containsFold(b, l []byte) bool {
	for i := 0; i+len(l) <= len(b); i++ {
		if b[i]|0x20 == l[0] && bytes.EqualFold(b[i:i+len(l)], l) {
			return true
		}
	}
	return false
}

// BytesChanged masks high-confidence API keys, bearer tokens, and private keys. It returns the input itself,
// uncopied, when nothing matched.
func BytesChanged(input []byte) ([]byte, bool) {
	out, changed := input, false
	for _, p := range patterns {
		if !p.mayMatch(out) || !p.re.Match(out) {
			continue
		}
		replacement := p.replacement
		if replacement == nil {
			replacement = mask
		}
		out = p.re.ReplaceAll(out, replacement)
		changed = true
	}
	return out, changed
}

// Bytes masks secrets in input (see BytesChanged).
func Bytes(input []byte) []byte {
	out, _ := BytesChanged(input)
	return out
}

// String masks high-confidence API keys, bearer tokens, and private keys before trace upload.
func String(input string) string {
	out, changed := BytesChanged([]byte(input))
	if !changed {
		return input
	}
	return string(out)
}
