package main

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/milux-ltd/research-participants/internal/core"
	"golang.org/x/sys/windows"
)

// window is set to "yes" in the program people double-click. It shows a small
// window while the kit runs, and the kit itself opens in their browser. The same
// program built without it, participants.exe, is for commands.
var window string

const title = "Research Participants"

// settingsDir is the part of someone's profile that stays on this computer. The
// usual place for settings can be copied to a server when they sign out.
func settingsDir() (string, error) { return os.UserCacheDir() }

// inWindow runs the kit behind a window, and returns once it has closed. It
// returns false at once if this is not the program that has one.
func inWindow() bool {
	if window != "yes" {
		return false
	}
	runtime.LockOSThread() // a window belongs to one thread
	addr := env("PARTICIPANTS_ADDR", "127.0.0.1:8321")
	// The first copy to start holds this name until it ends. Each person signed in
	// to Windows has their own set of names.
	name, _ := windows.UTF16PtrFromString(`Local\Research Participants ` + strings.ReplaceAll(addr, `\`, ""))
	held, err := windows.CreateMutex(nil, false, name)
	if held != 0 {
		defer windows.CloseHandle(held)
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		for range 20 { // it may still be starting
			if health() == nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		show(address(addr))
		return true
	}

	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	type running struct{ url, dir, code string }
	started, ended := make(chan running, 1), make(chan error, 1)
	go func() {
		ended <- serve(ctx, func(app *core.App, code string) { started <- running{app.URL, app.Dir, code} })
	}()
	var kit running
	select {
	case kit = <-started:
	case err := <-ended:
		complain("Research Participants could not start", err)
		return true
	}
	show(kit.url)

	text := "It is open in your web browser, at " + kit.url + "\n\nKeep this window open while you work. You can minimise it. Closing it stops the kit, and your work is already saved."
	if kit.code != "" {
		text += "\n\nSetup code: " + kit.code
	}
	d := &dialog{heading: "Research Participants is running", text: text, buttons: []button{
		{"Open in your browser", func() bool { show(kit.url); return true }},
		{"Show the data folder", func() bool { show(kit.dir); return true }},
		{"Stop and close", func() bool { return false }},
	}}
	stopped := make(chan error, 1)
	go func() {
		err := <-ended
		d.close() // the kit stopped by itself, so the window must not say it is running
		stopped <- err
	}()
	if err := d.run(); err != nil {
		complain("Research Participants could not show its window", err)
	}
	stop()
	if err := <-stopped; err != nil {
		complain("Research Participants stopped", err)
	}
	return true
}

// show opens a web address or a folder in whatever the person uses for it.
func show(what string) {
	verb, _ := windows.UTF16PtrFromString("open")
	target, err := windows.UTF16PtrFromString(what)
	if err == nil {
		err = windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
	}
	if err != nil {
		complain("Windows could not open "+what, err)
	}
}

func complain(what string, err error) {
	why := err.Error()
	if errors.Is(err, windows.WSAEADDRINUSE) || errors.Is(err, windows.WSAEACCES) {
		why = "Something else on this computer is using the address the kit needs, " + env("PARTICIPANTS_ADDR", "127.0.0.1:8321") + ". It may be this kit, opened by someone else who is signed in to this computer. Ask them to close it, then try again."
	}
	text, _ := windows.UTF16PtrFromString(what + ".\n\n" + strings.ReplaceAll(why, "\x00", ""))
	caption, _ := windows.UTF16PtrFromString(title)
	windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONERROR|windows.MB_SETFOREGROUND)
}

// A button does something and says whether the window stays open.
type button struct {
	label string
	press func() bool
}

// dialog is a Windows task dialog. Windows draws it, so it follows the person's
// text size, contrast and screen reader without any work here.
type dialog struct {
	heading, text string
	buttons       []button

	mu     sync.Mutex
	hwnd   uintptr
	closed bool
}

var (
	comctl32 = windows.NewLazySystemDLL("comctl32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")

	taskDialogIndirect = comctl32.NewProc("TaskDialogIndirect")
	postMessage        = user32.NewProc("PostMessageW")
	sendMessage        = user32.NewProc("SendMessageW")
	loadImage          = user32.NewProc("LoadImageW")
)

const (
	firstButton = 100
	idCancel    = 2
	iconID      = 1 // in windows/winres.json

	flagIcon      = 0x0002
	flagClosable  = 0x0008
	flagLinks     = 0x0010
	flagMinimise  = 0x8000
	msgCreated    = 0
	msgPressed    = 2
	wmClickButton = 0x0400 + 102
	wmSetIcon     = 0x0080
)

func (d *dialog) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.closed = true
	if d.hwnd != 0 {
		postMessage.Call(d.hwnd, wmClickButton, idCancel, 0)
	}
}

// run shows the dialog and returns when it closes.
func (d *dialog) run() error {
	if err := taskDialogIndirect.Find(); err != nil {
		return err
	}
	var module windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &module); err != nil {
		return err
	}
	icon := func(size uintptr) uintptr {
		h, _, _ := loadImage.Call(uintptr(module), iconID, 1, size, size, 0)
		return h
	}
	big, small := icon(32), icon(16)

	// Windows wants these packed with no gaps, which a Go struct cannot promise.
	// Pinning keeps the text where the addresses say it is.
	var pins runtime.Pinner
	defer pins.Unpin()
	text := func(s string) uintptr {
		p, err := windows.UTF16PtrFromString(strings.ReplaceAll(s, "\x00", ""))
		if err != nil {
			return 0
		}
		pins.Pin(p)
		return uintptr(unsafe.Pointer(p))
	}
	le := binary.LittleEndian
	var list []byte
	for i, b := range d.buttons {
		list = le.AppendUint32(list, uint32(firstButton+i))
		list = le.AppendUint64(list, uint64(text(b.label)))
	}
	pins.Pin(&list[0])

	callback := syscall.NewCallback(func(hwnd, msg, w, _, _ uintptr) uintptr {
		switch uint32(msg) {
		case msgCreated:
			sendMessage.Call(hwnd, wmSetIcon, 1, big)
			sendMessage.Call(hwnd, wmSetIcon, 0, small)
			d.mu.Lock()
			d.hwnd = hwnd
			late := d.closed
			d.mu.Unlock()
			if late {
				d.close()
			}
		case msgPressed:
			if i := int(w) - firstButton; i >= 0 && i < len(d.buttons) && d.buttons[i].press() {
				return 1 // stay open
			}
		}
		return 0
	})

	flags := uint32(flagClosable | flagLinks | flagMinimise)
	if big != 0 {
		flags |= flagIcon
	}
	const size = 160
	c := make([]byte, 0, size)
	number := func(n uint32) { c = le.AppendUint32(c, n) }
	pointer := func(p uintptr) { c = le.AppendUint64(c, uint64(p)) }
	number(size)
	pointer(0) // no parent window
	pointer(uintptr(module))
	number(flags)
	number(0) // no ready-made buttons
	pointer(text(title))
	pointer(big)
	pointer(text(d.heading))
	pointer(text(d.text))
	number(uint32(len(d.buttons)))
	pointer(uintptr(unsafe.Pointer(&list[0])))
	number(firstButton) // what Enter presses
	number(0)           // no radio buttons
	pointer(0)
	number(0)
	for range 4 { // no tick box or "more" section
		pointer(0)
	}
	pointer(0) // no footer
	pointer(0)
	pointer(callback)
	pointer(0)
	number(0) // Windows chooses the width
	if len(c) != size {
		return fmt.Errorf("the window's description is %d bytes, not %d", len(c), size)
	}
	pins.Pin(&c[0])
	result, _, _ := taskDialogIndirect.Call(uintptr(unsafe.Pointer(&c[0])), 0, 0, 0)
	d.mu.Lock()
	d.hwnd = 0
	d.mu.Unlock()
	if result != 0 {
		return syscall.Errno(result)
	}
	return nil
}
