package z

import (
	"regexp"
	"testing"
)

var zodEmail = regexp.MustCompile(`^(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}$`)

func FuzzEmail(f *testing.F) {
	for _, s := range []string{"a@b.co", "a.b'c@x-.y-z.com", "a'@b.co", ".a@b.co", "a..b@c.de", "a@b.c", "a@-b.co", "a@b..co", "a@b.c0m", "@b.co", "a@", "a@b@c.de", "a@1.co", "a.@b.co"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if got, want := isEmail(s), zodEmail.MatchString(s); got != want {
			t.Errorf("isEmail(%q) = %v, the pattern says %v", s, got, want)
		}
	})
}
