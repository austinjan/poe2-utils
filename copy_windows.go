package main

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

const releaseTimer = 2

var asyncKey = user.NewProc("GetAsyncKeyState")

func keyDown(key uintptr) bool {
	state, _, _ := asyncKey.Call(key)
	return state&0x8000 != 0
}

func windowPID(h uintptr) uint32 {
	var pid uint32
	user.NewProc("GetWindowThreadProcessId").Call(h, uintptr(unsafe.Pointer(&pid)))
	return pid
}

// Check OS window metadata and the process list only. No handle to the game
// process, no game file or screen access, and no keyboard hook.
func poeWindow(h uintptr) bool {
	if h == 0 {
		return false
	}
	var title [96]uint16
	user.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	switch strings.TrimSpace(syscall.UTF16ToString(title[:])) {
	case "Path of Exile 2", "流亡黯道 2", "流亡黯道2":
	default:
		return false
	}
	pid := windowPID(h)
	s, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(s)
	var p syscall.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = syscall.Process32First(s, &p); err == nil; err = syscall.Process32Next(s, &p) {
		if p.ProcessID != pid {
			continue
		}
		switch strings.ToLower(syscall.UTF16ToString(p.ExeFile[:])) {
		case "pathofexile.exe", "pathofexile_x64.exe", "pathofexilesteam.exe", "pathofexile_x64steam.exe", "pathofexile2.exe", "pathofexileegs.exe", "pathofexile_x64egs.exe":
			return true
		default:
			return false
		}
	}
	return false
}

type copyGate struct{ held bool }

// A clipboard notification alone is insufficient. Consume the press before
// reading, including on errors. The release timer can only clear the latch.
func (g *copyGate) accept(ctrl, c, shift, inGame bool) bool {
	if g.held || !ctrl || !c || !inGame {
		return false
	}
	g.held = true
	return true
}

func (d *desktop) listen() error {
	ok, _, _ := user.NewProc("AddClipboardFormatListener").Call(d.window)
	if ok == 0 {
		return errors.New("無法接收 Windows 複製通知")
	}
	return nil
}

func (d *desktop) copied() {
	if d.held {
		return
	}
	ctrl, c, shift := keyDown(0x11), keyDown('C'), keyDown(0x10)
	h, _, _ := user.NewProc("GetForegroundWindow").Call()
	if !d.accept(ctrl, c, shift, ctrl && c && poeWindow(h)) {
		return
	}
	user.NewProc("SetTimer").Call(d.window, releaseTimer, 15, 0)
	if shift || d.nextGear {
		d.nextGear = false
		d.show(d.updateGear(func() (string, error) { return clipboardText(h) }))
		return
	}
	count := len(d.items)
	n := d.capture(func() (string, error) { return clipboardText(h) })
	d.show(n)
	if len(d.items) > count {
		d.startPending()
	}
}
