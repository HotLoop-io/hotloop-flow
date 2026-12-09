package web

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// The editor never opens the browser's own pop-ups. alert, confirm and prompt freeze the whole page until they are
// answered, cannot be styled, do not follow the theme or the language, and show nothing at all inside some frames,
// which is where the EmberCORE dashboard puts Flow. A message, a question or a name is asked in the editor with a
// dialog of its own (src/lib/dialogs.ts and src/components/dialogs), the way the New subflow dialog is.
//
// The only browser prompt left is the one the browser itself draws when a page with unsaved work is closed, which a
// page cannot replace and which is not a call to any of these.
func TestTheEditorCallsNoNativeBrowserDialogs(t *testing.T) {
	native := regexp.MustCompile(`(^|[^\w.$])(window\.)?(alert|confirm|prompt)\s*\(`)
	var found []string
	err := filepath.WalkDir("src", func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		switch filepath.Ext(path) {
		case ".svelte", ".ts", ".astro", ".js", ".mjs":
		default:
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(b), "\n") {
			code := line
			if c := strings.Index(code, "//"); c >= 0 && !strings.Contains(code[:c], "'") && !strings.Contains(code[:c], "\"") {
				code = code[:c]
			}
			if strings.HasPrefix(strings.TrimSpace(code), "*") || strings.HasPrefix(strings.TrimSpace(code), "/*") {
				continue
			}
			if native.MatchString(code) {
				found = append(found, path+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) > 0 {
		t.Fatalf("native browser dialogs in the editor, use lib/dialogs.ts (tell, or a dialog component) instead:\n  %s", strings.Join(found, "\n  "))
	}
}
