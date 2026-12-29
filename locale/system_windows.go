// locale/system_windows.go

package locale

import (
	"os"
	"strings"

	"github.com/smegg99/s99locale/lang"
	"golang.org/x/sys/windows"
)

// System returns the supported language that the user asks for: the program's own variable, else the system's
// language, else fallback. Windows lists the user's display languages, and the first supported one decides.
func System(variable string, supported []string, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(variable)); value != "" {
		if match, ok := lang.Match(supported, value); ok {
			return match
		}
		return fallback
	}
	if languages, err := windows.GetUserPreferredUILanguages(windows.MUI_LANGUAGE_NAME); err == nil {
		for _, language := range languages {
			if match, ok := lang.Match(supported, language); ok {
				return match
			}
		}
	}
	return fallback
}
