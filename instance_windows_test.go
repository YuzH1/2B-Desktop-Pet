//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestMutexExcludesSecondProcessAndAllowsRestart(t *testing.T) {
	const childFlag = "TWO_B_TEST_MUTEX_NAME="
	if name := os.Getenv("TWO_B_TEST_MUTEX_NAME"); name != "" {
		h, duplicate, err := acquireSingleInstance(name)
		if h != 0 {
			closeHandle.Call(h)
		}
		if err != nil || !duplicate || h != 0 {
			t.Fatalf("second process got handle %x; duplicate %t; error %v", h, duplicate, err)
		}
		return
	}
	name := fmt.Sprintf(`Local\2BDesktopPetTest-%d-%d`, os.Getpid(), time.Now().UnixNano())
	first, duplicate, err := acquireSingleInstance(name)
	if err != nil || duplicate || first == 0 {
		t.Fatalf("first process got handle %x; duplicate %t; error %v", first, duplicate, err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMutexExcludesSecondProcessAndAllowsRestart$", "-test.v")
	child.Env = append(os.Environ(), childFlag+name)
	out, err := child.CombinedOutput()
	closeHandle.Call(first)
	if err != nil || !strings.Contains(string(out), "--- PASS: TestMutexExcludesSecondProcessAndAllowsRestart") {
		t.Fatalf("second process failed (%v): %s", err, out)
	}

	reopened, duplicate, err := acquireSingleInstance(name)
	if reopened != 0 {
		defer closeHandle.Call(reopened)
	}
	if err != nil || duplicate || reopened == 0 {
		t.Fatalf("restart got handle %x; duplicate %t; error %v", reopened, duplicate, err)
	}
}
