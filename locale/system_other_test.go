//go:build !windows

// locale/system_other_test.go

package locale

import "testing"

func TestTheSystemLanguageFollowsTheEnvironment(t *testing.T) {
	for _, c := range []struct {
		name                          string
		program, all, messages, posix string
		want                          string
	}{
		{"an English system", "", "", "", "en_US.UTF-8", "en"},
		{"a Polish system", "", "", "", "pl_PL.UTF-8", "pl"},
		{"C over an English LANG", "", "C", "", "en_US.UTF-8", "pl"},
		{"LC_MESSAGES over LANG", "", "", "en_GB.UTF-8", "pl_PL.UTF-8", "en"},
		{"the program's variable first", "en", "pl_PL.UTF-8", "", "", "en"},
		{"an unsupported system", "", "", "", "de_DE.UTF-8", "pl"},
		{"nothing set", "", "", "", "", "pl"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("PROGRAM_LANG", c.program)
			t.Setenv("LC_ALL", c.all)
			t.Setenv("LC_MESSAGES", c.messages)
			t.Setenv("LANG", c.posix)
			if got := System("PROGRAM_LANG", []string{"en", "pl"}, "pl"); got != c.want {
				t.Errorf("System = %q, want %q", got, c.want)
			}
		})
	}
}
