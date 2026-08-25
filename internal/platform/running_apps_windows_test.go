//go:build windows

package platform

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExecutableIconDataURL(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if icon := executableIconDataURL(executable); !strings.HasPrefix(icon, "data:image/png;base64,") {
		t.Fatalf("executable icon was not encoded: %q", icon)
	}
}

func TestAddRunningApplicationGroupsProcessesAndKeepsWindow(t *testing.T) {
	applications := make(map[string]RunningApplication)
	addRunningApplication(applications, "", `C:\Program Files\Browser\browser.exe`, 20)
	addRunningApplication(applications, "Browser", `c:\program files\browser\BROWSER.EXE`, 10)
	addRunningApplication(applications, "Document", `C:\Temp\notes.txt`, 30)
	if len(applications) != 1 {
		t.Fatalf("expected one executable, got %#v", applications)
	}
	application := applications[`c:\program files\browser\browser.exe`]
	if application.Name != "browser.exe" || application.Title != "Browser" || !application.HasWindow || len(application.PIDs) != 2 {
		t.Fatalf("unexpected application: %#v", application)
	}
}

func TestListRunningApplicationsReturnsGroupedExecutables(t *testing.T) {
	applications, err := ListRunningApplications()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("found %d grouped applications", len(applications))
	for _, application := range applications {
		if application.Name == "" || application.Path == "" || application.ProcessCount < 1 || len(application.PIDs) != application.ProcessCount {
			t.Fatalf("application contains invalid process metadata: %#v", application)
		}
		if !strings.EqualFold(filepath.Ext(application.Path), ".exe") {
			t.Fatalf("application path is not executable: %#v", application)
		}
	}
}
