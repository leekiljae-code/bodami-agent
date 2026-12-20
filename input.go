package main

import (
	"encoding/json"
	"log"
	"sync"
	"syscall"
	"unsafe"
)

var (
	user32        = syscall.NewLazyDLL("user32.dll")
	setCursorPos  = user32.NewProc("SetCursorPos")
	mouseEvent    = user32.NewProc("mouse_event")
	keyboardEvent = user32.NewProc("keybd_event")
	vkKeyScan     = user32.NewProc("VkKeyScanW")
	mapVirtualKey = user32.NewProc("MapVirtualKeyW")
)

const (
	MOUSEEVENTF_LEFTDOWN  = 0x0002
	MOUSEEVENTF_LEFTUP    = 0x0004
	MOUSEEVENTF_RIGHTDOWN = 0x0008
	MOUSEEVENTF_RIGHTUP   = 0x0010
	MOUSEEVENTF_WHEEL     = 0x0800
	KEYEVENTF_KEYUP       = 0x0002
	KEYEVENTF_EXTENDEDKEY = 0x0001
	VK_CONTROL            = 0x11
	VK_SHIFT              = 0x10
	VK_MENU               = 0x12
)

type InputCommand struct {
	Action   string `json:"action"`
	X        int    `json:"x,omitempty"`
	Y        int    `json:"y,omitempty"`
	Button   string `json:"button,omitempty"`
	Key      string `json:"key,omitempty"`
	Delta    int    `json:"delta,omitempty"`
	CtrlKey  bool   `json:"ctrlKey,omitempty"`
	ShiftKey bool   `json:"shiftKey,omitempty"`
	AltKey   bool   `json:"altKey,omitempty"`
}

var keyMap = map[string]uint16{
	"Backspace": 0x08, "Tab": 0x09, "Enter": 0x0D, "Shift": 0x10,
	"Control": 0x11, "Alt": 0x12, "Escape": 0x1B, "Space": 0x20,
	"ArrowLeft": 0x25, "ArrowUp": 0x26, "ArrowRight": 0x27, "ArrowDown": 0x28,
	"Delete": 0x2E, "Home": 0x24, "End": 0x23, "PageUp": 0x21, "PageDown": 0x22,
	"F1": 0x70, "F2": 0x71, "F3": 0x72, "F4": 0x73, "F5": 0x74,
	"F6": 0x75, "F7": 0x76, "F8": 0x77, "F9": 0x78, "F10": 0x79,
	"F11": 0x7A, "F12": 0x7B, "Insert": 0x2D, "PrintScreen": 0x2C,
	"a": 0x41, "b": 0x42, "c": 0x43, "d": 0x44, "e": 0x45, "f": 0x46,
	"g": 0x47, "h": 0x48, "i": 0x49, "j": 0x4A, "k": 0x4B, "l": 0x4C,
	"m": 0x4D, "n": 0x4E, "o": 0x4F, "p": 0x50, "q": 0x51, "r": 0x52,
	"s": 0x53, "t": 0x54, "u": 0x55, "v": 0x56, "w": 0x57, "x": 0x58,
	"y": 0x59, "z": 0x5A,
	"0": 0x30, "1": 0x31, "2": 0x32, "3": 0x33, "4": 0x34,
	"5": 0x35, "6": 0x36, "7": 0x37, "8": 0x38, "9": 0x39,
}

var screenScale struct {
	mu                          sync.Mutex
	realWidth, realHeight       int
	captureWidth, captureHeight int
}

func SetScreenScale(realW, realH, capW, capH int) {
	screenScale.mu.Lock()
	screenScale.realWidth = realW
	screenScale.realHeight = realH
	screenScale.captureWidth = capW
	screenScale.captureHeight = capH
	screenScale.mu.Unlock()
	log.Printf("스케일 설정: 실제 %dx%d, 캡처 %dx%d", realW, realH, capW, capH)
}

func scaleCoords(x, y int) (int, int) {
	screenScale.mu.Lock()
	rw := screenScale.realWidth
	rh := screenScale.realHeight
	cw := screenScale.captureWidth
	ch := screenScale.captureHeight
	screenScale.mu.Unlock()

	if cw == 0 || ch == 0 {
		return x, y
	}

	scaledX := x * rw / cw
	scaledY := y * rh / ch
	return scaledX, scaledY
}

func pressModifiers(cmd InputCommand) {
	if cmd.CtrlKey {
		keyboardEvent.Call(VK_CONTROL, 0, 0, 0)
	}
	if cmd.ShiftKey {
		keyboardEvent.Call(VK_SHIFT, 0, 0, 0)
	}
	if cmd.AltKey {
		keyboardEvent.Call(VK_MENU, 0, 0, 0)
	}
}

func releaseModifiers(cmd InputCommand) {
	if cmd.AltKey {
		keyboardEvent.Call(VK_MENU, 0, KEYEVENTF_KEYUP, 0)
	}
	if cmd.ShiftKey {
		keyboardEvent.Call(VK_SHIFT, 0, KEYEVENTF_KEYUP, 0)
	}
	if cmd.CtrlKey {
		keyboardEvent.Call(VK_CONTROL, 0, KEYEVENTF_KEYUP, 0)
	}
}

func HandleInput(data []byte) {
	var cmd InputCommand
	if err := json.Unmarshal(data, &cmd); err != nil {
		return
	}

	switch cmd.Action {
	case "mousemove":
		sx, sy := scaleCoords(cmd.X, cmd.Y)
		setCursorPos.Call(uintptr(sx), uintptr(sy))

	case "mousedown":
		sx, sy := scaleCoords(cmd.X, cmd.Y)
		setCursorPos.Call(uintptr(sx), uintptr(sy))
		mouseEvent.Call(MOUSEEVENTF_LEFTDOWN, 0, 0, 0, 0)

	case "mouseup":
		sx, sy := scaleCoords(cmd.X, cmd.Y)
		setCursorPos.Call(uintptr(sx), uintptr(sy))
		mouseEvent.Call(MOUSEEVENTF_LEFTUP, 0, 0, 0, 0)

	case "click":
		sx, sy := scaleCoords(cmd.X, cmd.Y)
		setCursorPos.Call(uintptr(sx), uintptr(sy))
		mouseEvent.Call(MOUSEEVENTF_LEFTDOWN, 0, 0, 0, 0)
		mouseEvent.Call(MOUSEEVENTF_LEFTUP, 0, 0, 0, 0)

	case "dblclick":
		sx, sy := scaleCoords(cmd.X, cmd.Y)
		setCursorPos.Call(uintptr(sx), uintptr(sy))
		mouseEvent.Call(MOUSEEVENTF_LEFTDOWN, 0, 0, 0, 0)
		mouseEvent.Call(MOUSEEVENTF_LEFTUP, 0, 0, 0, 0)
		mouseEvent.Call(MOUSEEVENTF_LEFTDOWN, 0, 0, 0, 0)
		mouseEvent.Call(MOUSEEVENTF_LEFTUP, 0, 0, 0, 0)

	case "rightclick":
		sx, sy := scaleCoords(cmd.X, cmd.Y)
		setCursorPos.Call(uintptr(sx), uintptr(sy))
		mouseEvent.Call(MOUSEEVENTF_RIGHTDOWN, 0, 0, 0, 0)
		mouseEvent.Call(MOUSEEVENTF_RIGHTUP, 0, 0, 0, 0)

	case "scroll":
		mouseEvent.Call(MOUSEEVENTF_WHEEL, 0, 0, uintptr(unsafe.Pointer(uintptr(cmd.Delta*120))), 0)

	case "keydown":
		vk := getVK(cmd.Key)
		if vk > 0 {
			if cmd.Key == "Control" || cmd.Key == "Shift" || cmd.Key == "Alt" {
				return
			}
			pressModifiers(cmd)
			keyboardEvent.Call(uintptr(vk), 0, 0, 0)
			keyboardEvent.Call(uintptr(vk), 0, KEYEVENTF_KEYUP, 0)
			releaseModifiers(cmd)
		}
	}
}

func getVK(key string) uint16 {
	if vk, ok := keyMap[key]; ok {
		return vk
	}
	if len(key) == 1 {
		r := []rune(key)[0]
		ret, _, _ := vkKeyScan.Call(uintptr(r))
		return uint16(ret & 0xFF)
	}
	return 0
}
