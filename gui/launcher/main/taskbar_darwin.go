//go:build darwin

package main

import (
	"runtime"
	"strconv"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// A dock has no progress entry to fill, so the dock tile carries the state as a
// badge: the percentage while the run works, a check when it works out and a
// cross when it does not.
const taskbarHandleOptional = true

// The badge glyphs are the two symbols the rest of the window uses, so a user
// reads the same check in the dock and in the result.
const (
	dockSuccess = "✓"
	dockFailure = "✕"
	dockWorking = "…"
)

var (
	objcMsgSend      func(receiver, selector, argument uintptr) uintptr
	objcGetClass     func(name uintptr) uintptr
	objcRegisterName func(name uintptr) uintptr
	objcOnce         sync.Once
	objcReady        bool
)

// loadObjectiveC binds the three runtime functions the dock needs. It is called
// once: a system without them (or without AppKit answering) simply keeps its
// default dock icon instead of failing the window.
func loadObjectiveC() bool {
	objcOnce.Do(func() {
		lib, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_LAZY)
		if err != nil {
			return
		}
		purego.RegisterLibFunc(&objcMsgSend, lib, "objc_msgSend")
		purego.RegisterLibFunc(&objcGetClass, lib, "objc_getClass")
		purego.RegisterLibFunc(&objcRegisterName, lib, "sel_registerName")
		objcReady = true
	})
	return objcReady
}

// runTaskbarLoop mirrors the Windows one on top of the dock tile. AppKit is only
// ever called on the main thread, so every dock call is handed to it through the
// application's main-thread queue.
func runTaskbarLoop(_ unsafe.Pointer, updates <-chan taskbarUpdate, done <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)
	if !loadObjectiveC() {
		return
	}
	for {
		select {
		case update := <-updates:
			if label, ok := dockLabel(update); ok {
				setDockBadge(label)
			}
		case <-done:
			setDockBadge("")
			return
		}
	}
}

// dockLabel is the badge one taskbar update asks for, and whether the dock has
// anything to repaint.
func dockLabel(update taskbarUpdate) (string, bool) {
	switch update.kind {
	case taskbarIndeterminate:
		return dockWorking, true
	case taskbarValue:
		return strconv.Itoa(update.percent) + "%", true
	case taskbarClear:
		return "", true
	case taskbarResult:
		switch update.overlay {
		case overlaySuccess:
			return dockSuccess, true
		case overlayFailure:
			return dockFailure, true
		default:
			return "", true
		}
	}
	return "", false
}

func setDockBadge(label string) {
	application.InvokeAsync(func() { applyDockBadge(label) })
}

// applyDockBadge writes the label on the dock tile and asks it to repaint. Both
// are AppKit work and run on the main thread.
func applyDockBadge(label string) {
	shared := send(classNamed("NSApplication"), selector("sharedApplication"))
	if shared == 0 {
		return
	}
	tile := send(shared, selector("dockTile"))
	if tile == 0 {
		return
	}
	send(tile, selector("setBadgeLabel:"), nsString(label))
	send(tile, selector("display"))
}

// selector registers an Objective-C selector by name. Registering is idempotent,
// so the cache is a convenience and not a correctness requirement.
var selectorCache sync.Map // string -> uintptr

func selector(name string) uintptr {
	if cached, ok := selectorCache.Load(name); ok {
		return cached.(uintptr)
	}
	var registered uintptr
	withCString(name, func(pointer uintptr) {
		registered = objcRegisterName(pointer)
	})
	selectorCache.Store(name, registered)
	return registered
}

func classNamed(name string) uintptr {
	var class uintptr
	withCString(name, func(pointer uintptr) {
		class = objcGetClass(pointer)
	})
	return class
}

// nsString copies text into an NSString, which is what every AppKit setter here
// expects. An empty badge is an empty string, and that is what clears it.
func nsString(text string) uintptr {
	class := classNamed("NSString")
	if class == 0 {
		return 0
	}
	name := selector("stringWithUTF8String:")
	var instance uintptr
	withCString(text, func(pointer uintptr) {
		instance = send(class, name, pointer)
	})
	return instance
}

func send(receiver uintptr, selector uintptr, arguments ...uintptr) uintptr {
	if objcMsgSend == nil || receiver == 0 || selector == 0 {
		return 0
	}
	argument := uintptr(0)
	if len(arguments) > 0 {
		argument = arguments[0]
	}
	return objcMsgSend(receiver, selector, argument)
}

// withCString hands fn the pointer of a NUL-terminated copy of value that stays
// alive for the duration of the call.
func withCString(value string, fn func(pointer uintptr)) {
	buffer := make([]byte, len(value)+1)
	copy(buffer, value)
	fn(uintptr(unsafe.Pointer(&buffer[0])))
	runtime.KeepAlive(buffer)
}
