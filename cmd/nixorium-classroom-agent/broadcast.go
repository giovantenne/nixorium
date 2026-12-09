package main

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// The teacher's screen is shown by the classroom extension from a picture
// in the user's private runtime folder. Without pictures for a while the
// agent ends the showing itself, so a vanished controller never leaves a
// student's screen covered.
const broadcastSilence = 15 * time.Second

type screenShower interface {
	Show(image []byte) error
	Stop()
}

type extensionShower struct {
	mutex   sync.Mutex
	locker  *extensionLocker
	runtime string
	timer   *time.Timer
	frame   int
	// inhibit is GNOME's cookie that keeps the screen from going blank
	// while the teacher's screen is shown; 0 when none is held.
	inhibit uint32
	// wokeAt is when the showing woke a blank screen (blank.go).
	wokeAt time.Time
}

// While the teacher's screen is shown the students watch without touching
// anything: like a video player, the agent asks GNOME not to blank the
// screen. GNOME drops the request by itself if the agent's bus connection
// ends.
const (
	sessionManagerName = "org.gnome.SessionManager"
	inhibitIdle        = uint32(8)
)

func (shower *extensionShower) holdAwakeLocked() {
	if shower.inhibit != 0 {
		return
	}
	connection, err := shower.locker.bus()
	if err != nil {
		return
	}
	var cookie uint32
	if callBus(connection.Object(sessionManagerName, "/org/gnome/SessionManager"), sessionManagerName+".Inhibit", "nixorium-classroom", uint32(0), "The teacher's screen is shown", inhibitIdle).Store(&cookie) == nil {
		shower.inhibit = cookie
	}
}

func (shower *extensionShower) releaseAwakeLocked() {
	if shower.inhibit == 0 {
		return
	}
	if connection, err := shower.locker.bus(); err == nil {
		_ = callBus(connection.Object(sessionManagerName, "/org/gnome/SessionManager"), sessionManagerName+".Uninhibit", shower.inhibit).Err
	}
	shower.inhibit = 0
}

var errBroadcast = errors.New("the classroom extension could not show the picture")

func (shower *extensionShower) call(method string, arguments ...any) error {
	return shower.locker.call(method, arguments...)
}

func (shower *extensionShower) Show(image []byte) error {
	shower.mutex.Lock()
	defer shower.mutex.Unlock()
	if !filepath.IsAbs(shower.runtime) {
		return errBroadcast
	}
	// Two names in turn: the extension reads one while the next is written.
	shower.frame = 1 - shower.frame
	name := filepath.Join(shower.runtime, "nixorium-classroom-frame"+string(rune('a'+shower.frame))+".jpg")
	temporary, err := os.CreateTemp(shower.runtime, ".nixorium-classroom-frame-*")
	if err != nil {
		return err
	}
	if _, err := temporary.Write(image); err != nil {
		_ = temporary.Close()
		_ = os.Remove(temporary.Name())
		return err
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporary.Name())
		return err
	}
	if err := os.Rename(temporary.Name(), name); err != nil {
		_ = os.Remove(temporary.Name())
		return err
	}
	wokeAt, err := shower.locker.callAwake("ShowFrame", name)
	if !wokeAt.IsZero() && shower.wokeAt.IsZero() {
		shower.wokeAt = wokeAt
	}
	if err != nil {
		return errBroadcast
	}
	shower.holdAwakeLocked()
	if shower.timer == nil {
		shower.timer = time.AfterFunc(broadcastSilence, shower.Stop)
	} else {
		shower.timer.Reset(broadcastSilence)
	}
	return nil
}

func (shower *extensionShower) Stop() {
	shower.mutex.Lock()
	defer shower.mutex.Unlock()
	if shower.timer != nil {
		shower.timer.Stop()
		shower.timer = nil
	}
	// Ending the showing resets GNOME's idle time, so whether somebody used
	// the computer is read first.
	blank := !shower.wokeAt.IsZero() && untouched(shower.wokeAt)
	shower.wokeAt = time.Time{}
	_ = shower.call("StopBroadcast")
	for _, letter := range []string{"a", "b"} {
		_ = os.Remove(filepath.Join(shower.runtime, "nixorium-classroom-frame"+letter+".jpg"))
	}
	shower.releaseAwakeLocked()
	// A screen woken for the showing goes blank again if nobody touched it.
	if blank {
		go blankScreen()
	}
}
