//go:build windows

package platform

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestSingleInstanceActivatesPrimaryAndReleasesMutex(t *testing.T) {
	name := fmt.Sprintf("VlessVPN-Test-%d-%d", os.Getpid(), time.Now().UnixNano())
	primary, secondary, err := AcquireSingleInstance(name)
	if err != nil {
		t.Fatal(err)
	}
	if secondary || primary == nil {
		t.Fatal("first acquisition was not primary")
	}
	activated := make(chan struct{}, 1)
	primary.Watch(func() { activated <- struct{}{} })

	duplicate, secondary, err := AcquireSingleInstance(name)
	if err != nil {
		primary.Close()
		t.Fatal(err)
	}
	if !secondary || duplicate != nil {
		primary.Close()
		t.Fatal("second acquisition did not become secondary")
	}
	select {
	case <-activated:
	case <-time.After(2 * time.Second):
		primary.Close()
		t.Fatal("primary did not receive activation signal")
	}

	primary.Close()
	reopened, secondary, err := AcquireSingleInstance(name)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if secondary || reopened == nil {
		t.Fatal("mutex was not released after primary closed")
	}
}
