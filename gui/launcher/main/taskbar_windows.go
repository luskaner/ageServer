//go:build windows

package main

import (
	"runtime"
	"syscall"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/w32"
)

const (
	tbpfNoProgress    = 0x00000000
	tbpfIndeterminate = 0x00000001
	tbpfNormal        = 0x00000002
)

// The progress entries of the taskbar need the window handle; the overlays do
// not. The window starts the loop once the handle exists, so a missing one means
// "wait for the next show".
const taskbarHandleOptional = false

// taskbarList3Vtbl mirrors the start of ITaskbarList3's vtable. The Wails w32
// wrapper only exposes SetOverlayIcon, so the two progress entries are reached
// through this local view of the same interface. The order is fixed by the
// Windows SDK; the offsets before SetProgressValue must not change.
type taskbarList3Vtbl struct {
	queryInterface       uintptr
	addRef               uintptr
	release              uintptr
	hrInit               uintptr
	addTab               uintptr
	deleteTab            uintptr
	activateTab          uintptr
	setActiveAlt         uintptr
	markFullscreenWindow uintptr
	setProgressValue     uintptr
	setProgressState     uintptr
}

type taskbarList3 struct {
	vtbl *taskbarList3Vtbl
}

// runTaskbarLoop creates and uses ITaskbarList3 on one locked OS thread. The
// object is apartment-threaded, so it must never be called from the goroutines
// that report progress; they only fill the coalescing channel.
func runTaskbarLoop(hwnd unsafe.Pointer, updates <-chan taskbarUpdate, done <-chan struct{}, stopped chan<- struct{}) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(stopped)

	list, err := w32.NewTaskbarList3()
	if err != nil {
		return
	}
	defer list.Release()

	taskbar := (*taskbarList3)(unsafe.Pointer(list))
	window := uintptr(hwnd)
	setState := func(state uintptr) {
		syscall.SyscallN(
			taskbar.vtbl.setProgressState,
			uintptr(unsafe.Pointer(taskbar)),
			window,
			state,
		)
	}
	setValue := func(percent int) {
		syscall.SyscallN(
			taskbar.vtbl.setProgressValue,
			uintptr(unsafe.Pointer(taskbar)),
			window,
			uintptr(percent),
			100,
		)
	}
	// The overlays are created once and kept: the taskbar holds the handle until
	// it is replaced, and a destroyed icon would leave an empty badge behind.
	overlays := map[taskbarOutcome]w32.HICON{}
	overlay := func(kind taskbarOutcome) {
		icon, known := overlays[kind]
		if !known {
			if kind == overlayNone {
				overlays[kind] = 0
				return
			}
			bits := resultOverlayBits(kind)
			handle, err := w32.CreateIconFromResourceEx(
				uintptr(unsafe.Pointer(&bits[0])),
				uint32(len(bits)),
				true,
				0x00030000,
				overlaySize,
				overlaySize,
				0,
			)
			if err != nil {
				return
			}
			icon = w32.HICON(handle)
			overlays[kind] = icon
		}
		_ = list.SetOverlayIcon(w32.HWND(window), icon, overlayDescription(kind))
	}

	for {
		select {
		case update := <-updates:
			switch update.kind {
			case taskbarClear:
				setState(tbpfNoProgress)
			case taskbarIndeterminate:
				setState(tbpfIndeterminate)
			case taskbarValue:
				setState(tbpfNormal)
				setValue(update.percent)
			case taskbarResult:
				// A success takes the bar away: the work is over and the badge is
				// the whole answer. A failure leaves the bar where the run
				// stopped, because that position is what says how far it got.
				if update.overlay != overlayFailure {
					setState(tbpfNoProgress)
				}
				overlay(update.overlay)
			}
		case <-done:
			setState(tbpfNoProgress)
			for kind, icon := range overlays {
				if kind != overlayNone && icon != 0 {
					w32.DestroyIcon(icon)
				}
			}
			return
		}
	}
}

// overlayDescription is the text a screen reader announces for the badge.
func overlayDescription(overlay taskbarOutcome) *uint16 {
	text := ""
	switch overlay {
	case overlaySuccess:
		text = "Launch finished"
	case overlayFailure:
		text = "Launch failed"
	}
	pointer, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return nil
	}
	return pointer
}
