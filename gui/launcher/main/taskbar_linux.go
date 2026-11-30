//go:build linux

package main

import (
	"unsafe"

	"github.com/godbus/dbus/v5"
)

// A Linux desktop has no taskbar button to fill, so the launcher uses the
// integration the docks already implement: the Unity LauncherEntry interface, read
// by the GNOME dash, KDE Plasma and every dock derived from those. It carries both
// a fraction of the work and the emblem the run ends with.
const (
	taskbarHandleOptional = true

	unityLauncherPath  = "/com/canonical/Unity/LauncherEntry"
	unityLauncherIface = "com.canonical.Unity.LauncherEntry"
	// The desktop identifier of the entry the packages install, which is the file
	// name nfpm.yaml copies to /usr/share/applications. A dock matches the progress
	// and the emblem of a window to its launcher entry through it, so a name that
	// no desktop file has would show neither.
	unityLauncherURI = "application://launcher-gui.desktop"
)

func runTaskbarLoop(_ unsafe.Pointer, updates <-chan taskbarUpdate, done <-chan struct{}, stopped chan<- struct{}) {
	defer close(stopped)
	connection, err := dbus.SessionBus()
	if err != nil {
		// Without a session bus there is no dock to tell anything to, and a
		// launcher that cannot draw its progress is still a launcher.
		return
	}
	emit := func(state launcherState) {
		properties := map[string]dbus.Variant{
			"progress":         dbus.MakeVariant(state.progress),
			"progress-visible": dbus.MakeVariant(state.progressVisible),
			"emblem":           dbus.MakeVariant(state.emblem),
			"emblem-visible":   dbus.MakeVariant(state.emblemVisible),
		}
		// The interface is a signal rather than a method call: the docks listen
		// on the session bus instead of exposing an object to call.
		_ = connection.Emit(unityLauncherPath, unityLauncherIface+".Update", unityLauncherURI, properties)
	}
	// The last state is kept so a failure can hold the bar where it stopped:
	// a result alone does not say how far the run got, and that is the position
	// the bar was in when it ended.
	state := launcherState{}
	for {
		select {
		case update := <-updates:
			state = launcherStateFor(update, state)
			emit(state)
		case <-done:
			emit(launcherState{})
			return
		}
	}
}
