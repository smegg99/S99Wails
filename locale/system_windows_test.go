// locale/system_windows_test.go

package locale

import "testing"

func TestTheProgramsVariableDecidesOnWindows(t *testing.T) {
	supported := []string{"en", "pl"}
	t.Setenv("PROGRAM_LANG", "pl_PL.UTF-8")
	if got := System("PROGRAM_LANG", supported, "en"); got != "pl" {
		t.Errorf("System = %q, want pl", got)
	}
	t.Setenv("PROGRAM_LANG", "de")
	if got := System("PROGRAM_LANG", supported, "en"); got != "en" {
		t.Errorf("an unsupported variable gives %q, want the fallback", got)
	}
}
