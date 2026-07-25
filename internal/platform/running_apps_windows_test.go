//go:build windows

package platform

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAddRunningApplicationNormalisesAndDeduplicatesPaths(t *testing.T) {
	applications := make(map[string]RunningApplication)
	addRunningApplication(applications, "Browser", `C:\Program Files\Browser\browser.exe`)
	addRunningApplication(applications, "Browser duplicate", `c:\program files\browser\BROWSER.EXE`)
	addRunningApplication(applications, "Document", `C:\Temp\notes.txt`)

	if len(applications) != 1 {
		t.Fatalf("expected one executable, got %#v", applications)
	}
	application := applications[`c:\program files\browser\browser.exe`]
	if application.Name != "browser.exe" || application.Title != "Browser" {
		t.Fatalf("unexpected application: %#v", application)
	}
}

func TestListRunningApplicationsReturnsExecutables(t *testing.T) {
	applications, err := ListRunningApplications()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("found %d visible applications", len(applications))
	for _, application := range applications {
		if application.Name == "" || application.Title == "" || application.Path == "" {
			t.Fatalf("application contains an empty field: %#v", application)
		}
		if !strings.EqualFold(filepath.Ext(application.Path), ".exe") {
			t.Fatalf("application path is not executable: %#v", application)
		}
	}
}
