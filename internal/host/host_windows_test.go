//go:build windows

package host

import "testing"

func TestRunHelperRequiresParentProcess(t *testing.T) {
	if err := RunHelper(`\\.\pipe\VlessVPN-Test`, 0); err == nil {
		t.Fatal("helper accepted an empty parent process ID")
	}
}
