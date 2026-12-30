// Package window shows the app in its own window. Windows' WebView2 component
// draws the page; every request it makes is answered here, by an http.Handler in
// this process. Nothing listens on the network.
package window

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/edge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// The page's made-up address. Names under .localhost never leave this PC.
const origin = "http://exile-builder.localhost"

// ErrNoWebView means the Windows component that draws the window is missing.
var ErrNoWebView = errors.New("WebView2 isn't installed")

type Options struct {
	Title      string
	Handler    http.Handler
	DataPath   string                    // where WebView2 keeps its files
	Background [3]uint8                  // shown before the page is, and used for the title bar
	Text       [3]uint8                  // title bar text
	Border     [3]uint8                  // window border
	CanClose   func(window uintptr) bool // asked when the user closes the window
	Fatal      func(message string)      // shows a message; the app stops after it
}

const (
	wmDestroy       = 0x0002
	wmMove          = 0x0003
	wmSize          = 0x0005
	wmSetFocus      = 0x0007
	wmClose         = 0x0010
	wmGetMinMaxInfo = 0x0024
	wmDPIChanged    = 0x02E0
	wmApp           = 0x8000 // run the queued functions
)

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	registerClass    = user32.NewProc("RegisterClassExW")
	createWindow     = user32.NewProc("CreateWindowExW")
	defWindowProc    = user32.NewProc("DefWindowProcW")
	destroyWindow    = user32.NewProc("DestroyWindow")
	showWindow       = user32.NewProc("ShowWindow")
	setWindowPos     = user32.NewProc("SetWindowPos")
	getMessage       = user32.NewProc("GetMessageW")
	translateMessage = user32.NewProc("TranslateMessage")
	dispatchMessage  = user32.NewProc("DispatchMessageW")
	postMessage      = user32.NewProc("PostMessageW")
	postQuitMessage  = user32.NewProc("PostQuitMessage")
	loadCursor       = user32.NewProc("LoadCursorW")
	loadImage        = user32.NewProc("LoadImageW")
	dpiForWindow     = user32.NewProc("GetDpiForWindow")
	dpiForSystem     = user32.NewProc("GetDpiForSystem")
	workArea         = user32.NewProc("SystemParametersInfoW")
	createBrush      = windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush")
	setWindowAttr    = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
)

type rect struct{ Left, Top, Right, Bottom int32 }

type point struct{ X, Y int32 }

type message struct {
	Window  uintptr
	Message uint32
	W, L    uintptr
	Time    uint32
	Point   point
	Private uint32
}

type class struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Name                         *uint16
	SmallIcon                          uintptr
}

type minMaxInfo struct{ Reserved, MaxSize, MaxPosition, MinTrack, MaxTrack point }

type window struct {
	Options
	handle uintptr
	view   *edge.Chromium
	ctx    context.Context

	mu    sync.Mutex
	queue []func()
}

func colorRef(c [3]uint8) uint32 { return uint32(c[0]) | uint32(c[1])<<8 | uint32(c[2])<<16 }

// Run shows the window and returns once it is closed. Requests still being
// answered then have their context canceled.
func Run(o Options) error {
	runtime.LockOSThread() // a window belongs to the thread that made it
	if v, err := webviewloader.GetAvailableCoreWebView2BrowserVersionString(""); err != nil || v == "" {
		return ErrNoWebView
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(windows.S_FALSE) {
		return fmt.Errorf("couldn't start COM: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &window{Options: o, ctx: ctx}
	if err := w.create(); err != nil {
		return err
	}
	if err := w.browse(); err != nil {
		return err
	}
	var m message
	for {
		r, _, err := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		switch int32(r) {
		case 0:
			return nil
		case -1:
			return err
		}
		translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func (w *window) create() error {
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &instance); err != nil {
		return err
	}
	name, _ := windows.UTF16PtrFromString("ExileBuilder")
	title, err := windows.UTF16PtrFromString(w.Title)
	if err != nil {
		return err
	}
	const arrow, icon, iconImage = 32512, 1, 1
	cursor, _, _ := loadCursor.Call(0, arrow)
	brush, _, _ := createBrush.Call(uintptr(colorRef(w.Background)))
	big, _, _ := loadImage.Call(uintptr(instance), icon, iconImage, 48, 48, 0)
	small, _, _ := loadImage.Call(uintptr(instance), icon, iconImage, 24, 24, 0)
	c := class{Proc: windows.NewCallback(w.proc), Instance: uintptr(instance), Icon: big, SmallIcon: small, Cursor: cursor, Background: brush, Name: name}
	c.Size = uint32(unsafe.Sizeof(c))
	if r, _, err := registerClass.Call(uintptr(unsafe.Pointer(&c))); r == 0 {
		return fmt.Errorf("couldn't make the window: %w", err)
	}

	// Centered, and never bigger than the space beside the taskbar.
	dpi, _, _ := dpiForSystem.Call()
	var area rect
	const getWorkArea = 0x0030
	workArea.Call(getWorkArea, 0, uintptr(unsafe.Pointer(&area)), 0)
	width := min(int32(1180*dpi/96), area.Right-area.Left)
	height := min(int32(800*dpi/96), area.Bottom-area.Top)
	x, y := area.Left+(area.Right-area.Left-width)/2, area.Top+(area.Bottom-area.Top-height)/2
	const overlapped = 0x00CF0000
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), overlapped,
		uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, uintptr(instance), 0)
	if h == 0 {
		return fmt.Errorf("couldn't make the window: %w", err)
	}
	w.handle = h
	// Windows 10 ignores the colors and only does the dark title bar.
	const darkMode, borderColor, captionColor, textColor = 20, 34, 35, 36
	for attr, v := range map[uintptr]uint32{darkMode: 1, captionColor: colorRef(w.Background), textColor: colorRef(w.Text), borderColor: colorRef(w.Border)} {
		setWindowAttr.Call(h, attr, uintptr(unsafe.Pointer(&v)), 4)
	}
	const show = 5
	showWindow.Call(h, show)
	return nil
}

func (w *window) browse() error {
	v := edge.NewChromium()
	v.DataPath = w.DataPath
	v.SetErrorCallback(func(err error) {
		log.Print("window: ", err)
		w.Fatal("The window stopped working.\n\n" + err.Error())
		os.Exit(1)
	})
	v.SetGlobalPermission(edge.CoreWebView2PermissionStateDeny)
	v.WebResourceRequestedCallback = w.request
	v.ProcessFailedCallback = func(_ *edge.ICoreWebView2, args *edge.ICoreWebView2ProcessFailedEventArgs) {
		kind, err := args.GetProcessFailedKind()
		log.Print("window: process failed: ", kind, " ", err)
		if kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_BROWSER_PROCESS_EXITED || kind == edge.COREWEBVIEW2_PROCESS_FAILED_KIND_RENDER_PROCESS_EXITED {
			w.Fatal("The window stopped working. Open Exile Builder again.")
			os.Exit(1)
		}
	}
	v.Embed(w.handle)
	w.view = v
	if c := v.GetController().GetICoreWebView2Controller3(); c != nil {
		c.PutShouldDetectMonitorScaleChanges(true)
	}
	v.SetBackgroundColour(w.Background[0], w.Background[1], w.Background[2], 255)
	s, err := v.GetSettings()
	if err != nil {
		return err
	}
	// It is an app window, so leave out what makes it a browser.
	for _, set := range []func(bool) error{
		s.PutAreDevToolsEnabled, s.PutIsStatusBarEnabled, s.PutAreBrowserAcceleratorKeysEnabled, s.PutIsSwipeNavigationEnabled,
		s.PutAreHostObjectsAllowed, s.PutIsWebMessageEnabled, s.PutIsBuiltInErrorPageEnabled,
		v.PutIsGeneralAutofillEnabled, v.PutIsPasswordAutosaveEnabled, v.AllowExternalDrag,
	} {
		if err := set(false); err != nil {
			log.Print("window setting: ", err)
		}
	}
	v.AddWebResourceRequestedFilter("*", edge.COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL)
	v.Resize()
	v.Navigate(origin + "/")
	v.Focus()
	return nil
}

// later runs f on the window's thread, the only one that may touch WebView2.
func (w *window) later(f func()) {
	w.mu.Lock()
	w.queue = append(w.queue, f)
	w.mu.Unlock()
	postMessage.Call(w.handle, wmApp, 0, 0)
}

func (w *window) proc(h, msg, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmApp:
		w.mu.Lock()
		queue := w.queue
		w.queue = nil
		w.mu.Unlock()
		for _, f := range queue {
			f()
		}
		return 0
	case wmSize:
		const minimized = 1
		if w.view != nil && wParam != minimized {
			w.view.Resize()
		}
		return 0
	case wmMove:
		if w.view != nil {
			w.view.NotifyParentWindowPositionChanged()
		}
	case wmSetFocus:
		if w.view != nil {
			w.view.Focus()
		}
		return 0
	case wmGetMinMaxInfo:
		dpi, _, _ := dpiForWindow.Call(h)
		(*minMaxInfo)(at(lParam)).MinTrack = point{int32(760 * dpi / 96), int32(520 * dpi / 96)}
		return 0
	case wmDPIChanged:
		r := (*rect)(at(lParam))
		const noZOrder, noActivate = 0x0004, 0x0010
		setWindowPos.Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), noZOrder|noActivate)
		return 0
	case wmClose:
		if w.view == nil || w.CanClose(h) {
			destroyWindow.Call(h)
		}
		return 0
	case wmDestroy:
		if w.view != nil {
			w.view.ShuttingDown()
		}
		postQuitMessage.Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(h, msg, wParam, lParam)
	return r
}

// at turns an address that Windows passed in a message into a pointer.
func at(l uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&l)) }

// response collects what the handler writes.
type response struct {
	code   int
	header http.Header
	body   bytes.Buffer
}

func (r *response) Header() http.Header {
	if r.header == nil {
		r.header = http.Header{}
	}
	return r.header
}
func (r *response) WriteHeader(code int)        { r.code = code }
func (r *response) Write(b []byte) (int, error) { return r.body.Write(b) }

// request answers one request from the page. The handler runs on its own
// goroutine, so a slow answer doesn't freeze the window.
func (w *window) request(req *edge.ICoreWebView2WebResourceRequest, args *edge.ICoreWebView2WebResourceRequestedEventArgs) {
	r, err := read(req)
	if err != nil {
		log.Print("window request: ", err)
		w.respond(args, &response{code: http.StatusForbidden})
		return
	}
	wait, err := args.GetDeferral()
	if err != nil {
		log.Print("window request: ", err)
		return
	}
	args.AddRef()
	go func() {
		rec := &response{code: http.StatusOK}
		w.Handler.ServeHTTP(rec, r.WithContext(w.ctx))
		w.later(func() {
			w.respond(args, rec)
			wait.Complete()
			wait.Vtbl.Release.Call(uintptr(unsafe.Pointer(wait)))
			args.Release()
		})
	}()
}

// read refuses every address but the app's own, so nothing else can ever load
// in the window.
func read(req *edge.ICoreWebView2WebResourceRequest) (*http.Request, error) {
	uri, err := req.GetUri()
	if err != nil {
		return nil, err
	}
	if !ours(uri) {
		return nil, errors.New("not one of the app's own pages")
	}
	method, err := req.GetMethod()
	if err != nil {
		return nil, err
	}
	var body []byte
	content, err := req.GetContent()
	if err != nil {
		return nil, err
	}
	if content != nil {
		defer content.Release()
		if body, err = io.ReadAll(content); err != nil {
			return nil, err
		}
	}
	return http.NewRequest(method, uri, bytes.NewReader(body))
}

func ours(uri string) bool { return strings.HasPrefix(uri, origin+"/") }

func (w *window) respond(args *edge.ICoreWebView2WebResourceRequestedEventArgs, rec *response) {
	var headers strings.Builder
	rec.header.Write(&headers)
	res, err := w.view.Environment().CreateWebResourceResponse(nil, rec.code, http.StatusText(rec.code), strings.TrimSpace(headers.String()))
	if err != nil {
		log.Print("window response: ", err)
		return
	}
	defer res.Release()
	if err := res.PutByteContent(rec.body.Bytes()); err != nil {
		log.Print("window response: ", err)
	}
	if err := args.PutResponse(res); err != nil {
		log.Print("window response: ", err)
	}
}
