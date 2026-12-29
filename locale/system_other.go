//go:build !windows

// locale/system_other.go

package locale

import "github.com/smegg99/s99locale/lang"

// System returns the supported language that the user asks for: the program's own variable, else the system's
// language, else fallback. Unix names it in LC_ALL, LC_MESSAGES or LANG, where C and POSIX mean the fallback.
func System(variable string, supported []string, fallback string) string {
	return lang.Detect(lang.Options{Var: variable, Supported: supported, Default: fallback})
}
