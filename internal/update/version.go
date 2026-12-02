// Package update finds new limitly releases on GitHub and installs them.
//
// It never uses the GitHub API (anonymous 304 answers still cost rate limit): the newest
// tag is read from the redirect of github.com/<repo>/releases/latest.
package update

import (
	"regexp"
	"strconv"
)

var tagRe = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)$`)

// ValidTag reports whether tag looks like a published release (v1.2.3).
func ValidTag(tag string) bool { return tagRe.MatchString(tag) }

// IsRelease reports whether the RUNNING version is a published release. It leaves
// out "dev", "(devel)", "" and the pseudo-versions (v0.4.1-0.2026...-abc) Go stamps on
// local builds made inside a git checkout: those must never be replaced.
func IsRelease(v string) bool { return ValidTag(v) }

func parts(v string) (n [3]int) {
	m := tagRe.FindStringSubmatch(v)
	for i := 0; i < 3 && m != nil; i++ {
		n[i], _ = strconv.Atoi(m[i+1])
	}
	return
}

// Newer reports whether candidate is a newer release than current.
func Newer(current, candidate string) bool {
	if !IsRelease(current) || !ValidTag(candidate) {
		return false
	}
	a, b := parts(current), parts(candidate)
	for i := range a {
		if a[i] != b[i] {
			return b[i] > a[i]
		}
	}
	return false
}
