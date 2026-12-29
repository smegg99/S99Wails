// s99app/nsis_test.go

package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func between(t *testing.T, text, start, end string) string {
	t.Helper()
	from := strings.Index(text, "\n"+start)
	if from < 0 {
		t.Fatalf("no %q", start)
	}
	rest := text[from+1:]
	to := strings.Index(rest, "\n"+end)
	if to < 0 {
		t.Fatalf("no %q after %q", end, start)
	}
	return rest[:to+1]
}

var recursive = regexp.MustCompile(`(?i)\bRMDir\s+/r\b`)

func TestUninstallRemovesOnlyOwnedFiles(t *testing.T) {
	project := read(t, "files/nsis/project.nsi")
	install := between(t, project, "Section\n", "SectionEnd")
	uninstall := between(t, project, `Section "uninstall"`, "SectionEnd")
	if recursive.MatchString(uninstall) {
		t.Errorf("the uninstall section deletes a folder recursively:\n%s", uninstall)
	}
	for _, line := range []string{
		`Delete "$INSTDIR\${PRODUCT_EXECUTABLE}"`,
		`Delete "$SMPROGRAMS\${INFO_PRODUCTNAME}.lnk"`,
		`Delete "$DESKTOP\${INFO_PRODUCTNAME}.lnk"`,
		`!insertmacro wails.deleteUninstaller`,
		`RMDir "$INSTDIR"`,
	} {
		if !strings.Contains(uninstall, line+"\n") {
			t.Errorf("the uninstall section lacks %q", line)
		}
	}
	for _, shortcut := range regexp.MustCompile(`(?i)CreateShortcut "([^"]+)"`).FindAllStringSubmatch(install, -1) {
		if !strings.Contains(uninstall, `Delete "`+shortcut[1]+`"`) {
			t.Errorf("the uninstaller keeps the shortcut %s", shortcut[1])
		}
	}
	for _, file := range regexp.MustCompile(`(?im)^\s*File "(?:/oname=)?([^"]+)"`).FindAllStringSubmatch(install, -1) {
		name := file[1][strings.LastIndexAny(file[1], `/\`)+1:]
		if !strings.Contains(uninstall, `Delete "$INSTDIR\`+name+`"`) {
			t.Errorf("the uninstaller keeps the installed file %s", name)
		}
	}
	if !strings.Contains(install, "!insertmacro wails.files") || !strings.Contains(install, "!insertmacro wails.writeUninstaller") {
		t.Errorf("the install section no longer writes through the Wails macros:\n%s", install)
	}

	macros := read(t, "files/nsis/wails_tools.nsh")
	files := between(t, macros, "!macro wails.files", "!macroend")
	if got := strings.Count(files, `File "/oname=${PRODUCT_EXECUTABLE}"`); got != 2 {
		t.Errorf("wails.files installs %d programs, want the one per architecture:\n%s", got, files)
	}
	remove := between(t, macros, "!macro wails.deleteUninstaller", "!macroend")
	if strings.Contains(strings.ToLower(remove), "rmdir") {
		t.Errorf("wails.deleteUninstaller removes a folder:\n%s", remove)
	}
	if !strings.Contains(remove, `Delete "$INSTDIR\uninstall.exe"`) {
		t.Errorf("wails.deleteUninstaller keeps uninstall.exe:\n%s", remove)
	}
}

// runtimeStoreSuffix is what runtimestore appends to the app's name in the key it keeps under HKCU\Software.
func runtimeStoreSuffix(t *testing.T) string {
	t.Helper()
	source := read(t, filepath.Join("..", "platform", "runtimestore", "runtimestore_windows.go"))
	match := regexp.MustCompile("path := `Software\\\\` \\+ app \\+ `([^`]+)`").FindStringSubmatch(source)
	if match == nil {
		t.Fatal("runtimestore names its key in another way")
	}
	return match[1]
}

// go-toast writes the program path under its own default class, whatever class the app registers.
func toastDefaultClass(t *testing.T) string {
	t.Helper()
	command := exec.Command("go", "mod", "download", "-json", "git.sr.ht/~jackmordaunt/go-toast/v2")
	out, err := command.Output()
	if err != nil {
		t.Fatalf("go mod download go-toast: %v", err)
	}
	var module struct{ Dir string }
	if err := json.Unmarshal(out, &module); err != nil || module.Dir == "" {
		t.Fatalf("go mod download go-toast printed no source folder: %v\n%s", err, out)
	}
	read := func(file string) []byte {
		raw, err := os.ReadFile(filepath.Join(module.Dir, "wintoast", file))
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	// The key is fixed when the package loads, before an app's own class can replace the default.
	if !regexp.MustCompile(`(?m)^\s+activationKey = filepath\.Join\("SOFTWARE", "Classes", "CLSID", ` +
		`GUID_ImplNotificationActivationCallback\.String\(\), "LocalServer32"\)$`).Match(read("registry.go")) {
		t.Fatal("go-toast no longer writes LocalServer32 under its default class; the uninstaller's cleanup of it may go")
	}
	match := regexp.MustCompile(`var GUID_ImplNotificationActivationCallback = ole\.NewGUID\("(\{[0-9A-F-]{36}\})"\)`).
		FindSubmatch(read("impl.go"))
	if match == nil {
		t.Fatal("go-toast's impl.go has no default activation class")
	}
	return string(match[1])
}

func TestUninstallRemovesTheAppRegistryKeys(t *testing.T) {
	name, prefix := "${INFO_PRODUCTNAME}", "${INFO_PROJECTNAME}-"
	shared := `Software\Classes\CLSID\` + toastDefaultClass(t)
	program := `StrCmp $1 "$INSTDIR\${PRODUCT_EXECUTABLE}" 0 +2`
	suffix := runtimeStoreSuffix(t)
	match := `StrCmp "$3|$4" "` + prefix + `|` + suffix + `" 0 +3`
	uninstall := between(t, read(t, "files/nsis/project.nsi"), `Section "uninstall"`, "SectionEnd")
	aumid := `Software\Classes\AppUserModelId\` + name
	lines := []string{
		`SetRegView 64`,
		`ReadRegStr $0 HKCU "` + aumid + `" "CustomActivator"`,
		`StrCmp $0 "" +2`,
		`DeleteRegKey HKCU "Software\Classes\CLSID\$0"`,
		`ReadRegStr $1 HKCU "` + shared + `\LocalServer32" ""`,
		program,
		`DeleteRegKey HKCU "` + shared + `"`,
		`DeleteRegKey HKCU "` + aumid + `"`,
		`DeleteRegKey HKCU "Software\` + name + `\NotificationCategories"`,
		`DeleteRegKey /ifempty HKCU "Software\` + name + `"`,
		`StrLen $5 "` + prefix + `"`,
		`StrCpy $2 0`,
		`sessions:`,
		`EnumRegKey $1 HKCU "Software" $2`,
		`StrCmp $1 "" sessions_done`,
		`StrCpy $3 $1 $5`,
		`StrCpy $4 $1 "" -` + strconv.Itoa(len(suffix)),
		match,
		`sessions_done:`,
	}
	at := 0
	for _, line := range lines {
		found := strings.Index(uninstall[at:], "    "+line+"\n")
		if found < 0 {
			t.Fatalf("the uninstall section lacks %q in this order:\n%s", line, uninstall)
		}
		at += found + len(line)
	}
	// The guard must stand right above the CLSID line: with an empty $0 that line would delete every class of the user.
	if !strings.Contains(uninstall, "StrCmp $0 \"\" +2\n    DeleteRegKey HKCU \"Software\\Classes\\CLSID\\$0\"\n") {
		t.Errorf("the CLSID delete does not follow its guard directly:\n%s", uninstall)
	}
	// The jump over the delete counts these lines. After a delete the index must stay, because the next key takes its
	// place.
	if !strings.Contains(uninstall, match+"\n        DeleteRegKey HKCU \"Software\\$1\"\n        Goto sessions\n"+
		"        IntOp $2 $2 + 1\n        Goto sessions\n    sessions_done:\n") {
		t.Errorf("the session key loop does not delete only the matching keys:\n%s", uninstall)
	}
	// Another go-toast app may own the shared class, so it is deleted only when it starts this program.
	if !strings.Contains(uninstall, "    "+program+"\n    DeleteRegKey HKCU \""+shared+"\"\n") {
		t.Errorf("the shared class delete does not follow its guard directly:\n%s", uninstall)
	}
	for _, key := range regexp.MustCompile(`DeleteRegKey (?:/ifempty )?HKCU "([^"]+)"`).FindAllStringSubmatch(uninstall, -1) {
		switch key[1] {
		case `Software\Classes\CLSID\$0`, shared, aumid, `Software\` + name + `\NotificationCategories`, `Software\` + name,
			`Software\$1`:
		default:
			t.Errorf("the uninstaller deletes a key the app does not write: %s", key[1])
		}
	}
}
