//go:build windows

package main

import (
	"fmt"
	"syscall"
	"unsafe"
)

var createMutex = kernel32.NewProc("CreateMutexW")

// Local namespace: one pet per interactive Windows session. Neither the path
// nor the processor architecture is part of the name, so duplicate copies
// of any mutex-aware release still share the same guard.
const instanceMutex = `Local\2BDesktopPet-05f285da-a705-4473-8b12-d35a179e35cc`

func acquireSingleInstance(name string) (handle uintptr, alreadyOpen bool, err error) {
	// No thread is made the mutex's owner. Keeping this object open is
	// sufficient; the kernel drops the reference even after a crash.
	h, _, callErr := createMutex.Call(0, 0, uintptr(unsafe.Pointer(wide(name))))
	if h == 0 {
		return 0, false, fmt.Errorf("open desktop pet instance guard: %w", callErr)
	}
	if callErr == syscall.ERROR_ALREADY_EXISTS {
		closeHandle.Call(h)
		return 0, true, nil
	}
	return h, false, nil
}
