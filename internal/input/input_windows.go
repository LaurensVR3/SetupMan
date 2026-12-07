//go:build windows

package input

import (
	"encoding/binary"
	"fmt"
	"log"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                      = windows.NewLazySystemDLL("user32.dll")
	hid                         = windows.NewLazySystemDLL("hid.dll")
	procRegisterClassExW        = user32.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32.NewProc("CreateWindowExW")
	procDestroyWindow           = user32.NewProc("DestroyWindow")
	procDefWindowProcW          = user32.NewProc("DefWindowProcW")
	procGetMessageW             = user32.NewProc("GetMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
	procRegisterHotKey          = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey        = user32.NewProc("UnregisterHotKey")
	procRegisterRawInputDevices = user32.NewProc("RegisterRawInputDevices")
	procGetRawInputData         = user32.NewProc("GetRawInputData")
	procGetRawInputDeviceInfoW  = user32.NewProc("GetRawInputDeviceInfoW")
	procHidPGetButtonCaps       = hid.NewProc("HidP_GetButtonCaps")
	procHidPGetCaps             = hid.NewProc("HidP_GetCaps")
	procHidPGetUsages           = hid.NewProc("HidP_GetUsages")
	procHidDGetProductString    = hid.NewProc("HidD_GetProductString")
)

const (
	wmDestroy     = 0x0002
	wmInput       = 0x00FF
	wmHotkey      = 0x0312
	wmApp         = 0x8000
	hwndMessage   = ^uintptr(2) // (HWND)-3
	ridInput      = 0x10000003
	ridiPreparsed = 0x20000005
	ridiName      = 0x20000007
	rideInputSink = 0x00000100
	rideRemove    = 0x00000001
	modNoRepeat   = 0x4000
	hidpSuccess   = 0x00110000
	hotkeyID      = 1
	rimTypeHID    = 2
)

type wndClassEx struct {
	size       uint32
	style      uint32
	wndProc    uintptr
	clsExtra   int32
	wndExtra   int32
	instance   windows.Handle
	icon       uintptr
	cursor     uintptr
	background uintptr
	menuName   *uint16
	className  *uint16
	iconSm     uintptr
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      [2]int32
	private uint32
}

type rawInputDevice struct {
	usagePage uint16
	usage     uint16
	flags     uint32
	target    uintptr
}

// device is one controller seen through Raw Input.
type device struct {
	name, id  string
	preparsed []byte
	maxUsages uint32
	down      map[int]bool
	// a device first heard while learning: the buttons down in its first report may be the press
	// itself (an idle device sends nothing before); one of them let go soon after counts as pressed
	maybe   map[int]bool
	firstAt time.Time
}

// Watcher delivers hotkey and button presses. Everything Windows needs runs on one locked thread.
type Watcher struct {
	press func(source string)
	hwnd  uintptr

	mu      sync.Mutex
	cmds    []func()
	hotkey  *Hotkey
	button  *Button
	learn   chan Button
	rawOn   bool
	devices map[uintptr]*device
	ready   chan error
	done    chan struct{}
}

var classOnce sync.Once
var classErr error
var className = windows.StringToUTF16Ptr("SetupManInput")
var watchers sync.Map // hwnd -> *Watcher
var wndProcPtr = windows.NewCallback(wndProc)

// Start runs a watcher; press is called (on the watcher's thread: keep it quick) with "hotkey" or "button".
func Start(press func(source string)) (*Watcher, error) {
	w := &Watcher{press: press, devices: map[uintptr]*device{}, ready: make(chan error, 1), done: make(chan struct{})}
	go w.loop()
	if err := <-w.ready; err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Watcher) loop() {
	runtime.LockOSThread()
	defer close(w.done)
	classOnce.Do(func() {
		var inst windows.Handle
		_ = windows.GetModuleHandleEx(0, nil, &inst)
		wc := wndClassEx{wndProc: wndProcPtr, instance: inst, className: className}
		wc.size = uint32(unsafe.Sizeof(wc))
		if r, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); r == 0 {
			classErr = fmt.Errorf("RegisterClassEx: %v", err)
		}
	})
	if classErr != nil {
		w.ready <- classErr
		return
	}
	hwnd, _, err := procCreateWindowExW.Call(0, uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, 0, hwndMessage, 0, 0, 0)
	if hwnd == 0 {
		w.ready <- fmt.Errorf("CreateWindowEx: %v", err)
		return
	}
	w.hwnd = hwnd
	watchers.Store(hwnd, w)
	defer watchers.Delete(hwnd)
	w.ready <- nil
	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func wndProc(hwnd uintptr, m uint32, wp, lp uintptr) uintptr {
	v, ok := watchers.Load(hwnd)
	if !ok {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wp, lp)
		return r
	}
	w := v.(*Watcher)
	switch m {
	case wmApp:
		w.mu.Lock()
		cmds := w.cmds
		w.cmds = nil
		w.mu.Unlock()
		for _, c := range cmds {
			c()
		}
		return 0
	case wmHotkey:
		if wp == hotkeyID {
			w.press("hotkey")
		}
		return 0
	case wmInput:
		w.rawInput(lp)
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wp, lp) // lets Windows free the input
		return r
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(m), wp, lp)
	return r
}

// do runs fn on the watcher's thread and waits for it.
func (w *Watcher) do(fn func()) {
	done := make(chan struct{})
	w.mu.Lock()
	w.cmds = append(w.cmds, func() { fn(); close(done) })
	w.mu.Unlock()
	procPostMessageW.Call(w.hwnd, wmApp, 0, 0)
	select {
	case <-done:
	case <-w.done:
	case <-time.After(5 * time.Second):
	}
}

// SetHotkey makes spec ("" = none) the hotkey. Another program may already use it.
func (w *Watcher) SetHotkey(spec string) error {
	var h *Hotkey
	if spec != "" {
		p, err := ParseHotkey(spec)
		if err != nil {
			return err
		}
		h = &p
	}
	var err error
	w.do(func() {
		if w.hotkey != nil {
			procUnregisterHotKey.Call(w.hwnd, hotkeyID)
			w.hotkey = nil
		}
		if h == nil {
			return
		}
		if r, _, e := procRegisterHotKey.Call(w.hwnd, hotkeyID, uintptr(h.Mods|modNoRepeat), uintptr(h.VK)); r == 0 {
			err = fmt.Errorf("%s is already used by another program (or another SetupMan): choose another shortcut (%v)", h.Text, e)
			return
		}
		w.hotkey = h
	})
	return err
}

// SetButton makes b (nil = none) the controller button.
func (w *Watcher) SetButton(b *Button) {
	w.do(func() {
		w.button = b
		w.updateRaw()
	})
}

// Learn waits up to timeout for the next button pressed on any wheel, button box or gamepad.
func (w *Watcher) Learn(timeout time.Duration) (Button, error) {
	ch := make(chan Button, 1)
	w.do(func() {
		w.learn = ch
		w.updateRaw()
	})
	defer w.do(func() {
		w.learn = nil
		w.updateRaw()
	})
	select {
	case b := <-ch:
		return b, nil
	case <-time.After(timeout):
		return Button{}, ErrNoPress
	}
}

// updateRaw reads controllers only while a button is chosen or being learned.
func (w *Watcher) updateRaw() {
	want := w.button != nil || w.learn != nil
	if want == w.rawOn {
		return
	}
	flags := uint32(rideInputSink)
	target := w.hwnd
	if !want {
		flags, target = rideRemove, 0
	}
	devs := []rawInputDevice{{1, 4, flags, target}, {1, 5, flags, target}, {1, 8, flags, target}} // joystick, gamepad, multi-axis
	r, _, err := procRegisterRawInputDevices.Call(uintptr(unsafe.Pointer(&devs[0])), uintptr(len(devs)), unsafe.Sizeof(devs[0]))
	if r == 0 {
		log.Printf("input: controllers: %v", err)
		return
	}
	w.rawOn = want
	if !want {
		w.devices = map[uintptr]*device{}
	}
}

var vidPid = regexp.MustCompile(`(?i)VID_[0-9A-F]{4}&PID_[0-9A-F]{4}`)

func (w *Watcher) device(h uintptr) *device {
	if d, ok := w.devices[h]; ok {
		return d
	}
	d := &device{}
	w.devices[h] = d // also when it can't be read: not asked again
	var n uint32
	procGetRawInputDeviceInfoW.Call(h, ridiName, 0, uintptr(unsafe.Pointer(&n)))
	if n > 0 && n < 4096 {
		buf := make([]uint16, n)
		if r, _, _ := procGetRawInputDeviceInfoW.Call(h, ridiName, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n))); int32(r) > 0 {
			path := windows.UTF16ToString(buf)
			d.id = strings.ToUpper(vidPid.FindString(path))
			d.name = productName(path)
		}
	}
	if d.name == "" {
		d.name = "Controller " + d.id
	}
	n = 0
	procGetRawInputDeviceInfoW.Call(h, ridiPreparsed, 0, uintptr(unsafe.Pointer(&n)))
	if n == 0 || n > 1<<20 {
		return d
	}
	pp := make([]byte, n)
	if r, _, _ := procGetRawInputDeviceInfoW.Call(h, ridiPreparsed, uintptr(unsafe.Pointer(&pp[0])), uintptr(unsafe.Pointer(&n))); int32(r) <= 0 {
		return d
	}
	var caps [64]byte
	if r, _, _ := procHidPGetCaps.Call(uintptr(unsafe.Pointer(&pp[0])), uintptr(unsafe.Pointer(&caps[0]))); r != hidpSuccess {
		return d
	}
	nb := binary.LittleEndian.Uint16(caps[46:])
	if nb == 0 {
		return d
	}
	bc := make([]byte, 72*int(nb))
	l := nb
	if r, _, _ := procHidPGetButtonCaps.Call(0, uintptr(unsafe.Pointer(&bc[0])), uintptr(unsafe.Pointer(&l)), uintptr(unsafe.Pointer(&pp[0]))); r != hidpSuccess {
		return d
	}
	var max uint32
	for i := 0; i < int(l); i++ {
		c := bc[i*72:]
		if binary.LittleEndian.Uint16(c[0:]) != 9 { // usage page Button
			continue
		}
		if c[12] != 0 {
			max += uint32(binary.LittleEndian.Uint16(c[58:])-binary.LittleEndian.Uint16(c[56:])) + 1
		} else {
			max++
		}
	}
	if max > 0 {
		d.preparsed, d.maxUsages = pp, max
	}
	return d
}

// productName asks the device for its product name.
func productName(path string) string {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return ""
	}
	h, err := windows.CreateFile(p, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 128)
	if r, _, _ := procHidDGetProductString.Call(uintptr(h), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2)); r == 0 {
		return ""
	}
	return strings.TrimSpace(windows.UTF16ToString(buf))
}

// rawInput reads one report and looks for buttons that went down.
func (w *Watcher) rawInput(lp uintptr) {
	var size uint32
	procGetRawInputData.Call(lp, ridInput, 0, uintptr(unsafe.Pointer(&size)), 24)
	if size < 32 || size > 1<<16 {
		return
	}
	buf := make([]byte, size)
	if r, _, _ := procGetRawInputData.Call(lp, ridInput, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 24); int32(r) <= 0 {
		return
	}
	if binary.LittleEndian.Uint32(buf[0:]) != rimTypeHID {
		return
	}
	h := uintptr(binary.LittleEndian.Uint64(buf[8:]))
	d := w.device(h)
	if d.preparsed == nil {
		return
	}
	// only the chosen device matters, unless learning
	if w.learn == nil && (w.button == nil || !strings.EqualFold(w.button.ID, d.id)) {
		return
	}
	each, count := binary.LittleEndian.Uint32(buf[24:]), binary.LittleEndian.Uint32(buf[28:])
	data := buf[32:]
	if each == 0 || uint64(each)*uint64(count) > uint64(len(data)) {
		return
	}
	usages := make([]uint16, d.maxUsages)
	for i := uint32(0); i < count; i++ {
		rep := data[i*each : (i+1)*each]
		n := d.maxUsages
		r, _, _ := procHidPGetUsages.Call(0, 9, 0, uintptr(unsafe.Pointer(&usages[0])), uintptr(unsafe.Pointer(&n)),
			uintptr(unsafe.Pointer(&d.preparsed[0])), uintptr(unsafe.Pointer(&rep[0])), uintptr(len(rep)))
		if r != hidpSuccess {
			continue
		}
		now := make(map[int]bool, n)
		for _, u := range usages[:n] {
			now[int(u)] = true
		}
		if d.down == nil { // first report: what is down is where the device stands
			d.down, d.firstAt = now, time.Now()
			if w.learn != nil {
				d.maybe = now
			}
			continue
		}
		for b := range now {
			if !d.down[b] {
				w.pressed(Button{Device: d.name, ID: d.id, Button: b})
			}
		}
		for b := range d.maybe {
			if !now[b] && time.Since(d.firstAt) < 3*time.Second && w.learn != nil {
				w.pressed(Button{Device: d.name, ID: d.id, Button: b})
			}
		}
		if len(d.maybe) > 0 && time.Since(d.firstAt) >= 3*time.Second || len(now) == 0 {
			d.maybe = nil
		}
		d.down = now
	}
}

func (w *Watcher) pressed(b Button) {
	if w.learn != nil {
		select {
		case w.learn <- b:
		default:
		}
		return
	}
	if w.button != nil && strings.EqualFold(w.button.ID, b.ID) && w.button.Button == b.Button {
		w.press("button")
	}
}

// Close ends the watcher.
func (w *Watcher) Close() {
	w.do(func() {
		if w.hotkey != nil {
			procUnregisterHotKey.Call(w.hwnd, hotkeyID)
		}
		w.button, w.learn = nil, nil
		w.updateRaw()
		procDestroyWindow.Call(w.hwnd)
	})
	<-w.done
}
