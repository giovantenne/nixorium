package main

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
)

// The classroom extension in the same session covers the screen while the
// computer is locked; the agent only asks for it and reads its state.
const (
	lockBusName = "org.nixorium.Classroom"
	lockPath    = dbus.ObjectPath("/org/nixorium/Classroom")
	lockTimeout = 3 * time.Second
)

var errLockUnavailable = errors.New("the classroom extension is not running in this session")

// locker locks the session and reports whether it is locked.
type locker interface {
	SetLocked(locked bool) error
	Locked() bool
}

type extensionLocker struct {
	mutex      sync.Mutex
	connection *dbus.Conn
}

// bus is the agent's session bus connection, opened again if it closed.
func (locker *extensionLocker) bus() (*dbus.Conn, error) {
	locker.mutex.Lock()
	defer locker.mutex.Unlock()
	if locker.connection == nil || !locker.connection.Connected() {
		connection, err := dbus.ConnectSessionBus()
		if err != nil {
			return nil, err
		}
		locker.connection = connection
	}
	return locker.connection, nil
}

func (locker *extensionLocker) object() (dbus.BusObject, error) {
	connection, err := locker.bus()
	if err != nil {
		return nil, err
	}
	return connection.Object(lockBusName, lockPath), nil
}

// call calls a method of the classroom extension within lockTimeout.
func (locker *extensionLocker) call(method string, arguments ...any) error {
	object, err := locker.object()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), lockTimeout)
	defer cancel()
	return object.CallWithContext(ctx, lockBusName+"."+method, 0, arguments...).Err
}

// extensionWait is how long a woken screen may take to give the extension
// back: GNOME enables it again as the blank screen goes away.
const extensionWait = 3 * time.Second

// callAwake calls the classroom extension like call. GNOME turns extensions
// off while the screen is blank (blank.go), so when the extension does not
// answer and the screen is only blank, it wakes the screen, waits for the
// extension and calls again. It returns when it woke the screen, or the zero
// time; the caller decides when the screen goes blank again.
func (locker *extensionLocker) callAwake(method string, arguments ...any) (time.Time, error) {
	return callAwakeWith(func() error { return locker.call(method, arguments...) }, func() bool {
		connection, err := locker.bus()
		return err == nil && wakeScreen(connection)
	}, extensionWait)
}

func callAwakeWith(call func() error, wake func() bool, wait time.Duration) (time.Time, error) {
	err := call()
	if err == nil || !wake() {
		return time.Time{}, err
	}
	wokeAt := time.Now()
	for deadline := wokeAt.Add(wait); ; time.Sleep(100 * time.Millisecond) {
		if err = call(); err == nil || !time.Now().Before(deadline) {
			return wokeAt, err
		}
	}
}

// lockAwake is how long a screen woken only to lock or unlock stays on: the
// reply reads the extension's state first, which a blank screen hides.
const lockAwake = 2 * time.Second

// SetLocked delivers the lock or the unlock even to a blank screen. The
// extension keeps the lock while the screen is blank, so a screen woken
// only for this goes blank again right after if nobody touched the computer.
func (locker *extensionLocker) SetLocked(locked bool) error {
	wokeAt, err := locker.callAwake("SetLocked", locked)
	if !wokeAt.IsZero() {
		time.AfterFunc(lockAwake, func() { blankIfUntouched(wokeAt) })
	}
	if err != nil {
		return errLockUnavailable
	}
	return nil
}

// Locked is false when the extension does not answer: nothing covers the
// screen then.
func (locker *extensionLocker) Locked() bool {
	object, err := locker.object()
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), lockTimeout)
	defer cancel()
	var value dbus.Variant
	if err := object.CallWithContext(ctx, "org.freedesktop.DBus.Properties.Get", 0, lockBusName, "Locked").Store(&value); err != nil {
		return false
	}
	locked, _ := value.Value().(bool)
	return locked
}
