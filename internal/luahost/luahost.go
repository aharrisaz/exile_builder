// Package luahost runs a Lua script inside Path of Building's own lua51.dll.
// It is meant for a short-lived child process: a crash there can't hurt the app.
package luahost

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	loadWithAlteredSearchPath = 0x8
	globalsIndex              = ^uintptr(10001) // LUA_GLOBALSINDEX (-10002)
)

// Run changes to engineDir, sets the string globals and runs script (relative to engineDir).
func Run(engineDir, script string, globals map[string]string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	engineDir, err := filepath.Abs(engineDir)
	if err != nil {
		return err
	}
	if err := os.Chdir(engineDir); err != nil {
		return err
	}
	name, err := syscall.UTF16PtrFromString(filepath.Join(engineDir, "lua51.dll"))
	if err != nil {
		return err
	}
	h, _, callErr := syscall.NewLazyDLL("kernel32.dll").NewProc("LoadLibraryExW").Call(
		uintptr(unsafe.Pointer(name)), 0, loadWithAlteredSearchPath)
	if h == 0 {
		return fmt.Errorf("load lua51.dll: %w", callErr)
	}
	dll := &syscall.DLL{Name: "lua51.dll", Handle: syscall.Handle(h)}
	procs := map[string]*syscall.Proc{}
	for _, n := range []string{"luaL_newstate", "luaL_openlibs", "luaL_loadfile", "lua_pushlstring", "lua_setfield", "lua_pcall", "lua_tolstring"} {
		if procs[n], err = dll.FindProc(n); err != nil {
			return err
		}
	}
	call := func(n string, args ...uintptr) uintptr {
		r, _, _ := procs[n].Call(args...)
		return r
	}
	cstr := func(s string) uintptr {
		b := append([]byte(s), 0)
		p := &b[0]
		pinned = append(pinned, p)
		return uintptr(unsafe.Pointer(p))
	}
	L := call("luaL_newstate")
	if L == 0 {
		return errors.New("could not start Lua")
	}
	call("luaL_openlibs", L)
	for k, v := range globals {
		call("lua_pushlstring", L, cstr(v), uintptr(len(v)))
		call("lua_setfield", L, globalsIndex, cstr(k))
	}
	status := int32(call("luaL_loadfile", L, cstr(script)))
	if status == 0 {
		status = int32(call("lua_pcall", L, 0, 0, 0))
	}
	runtime.KeepAlive(pinned)
	if status != 0 {
		var n uintptr
		p := call("lua_tolstring", L, ^uintptr(0), uintptr(unsafe.Pointer(&n)))
		if p == 0 {
			return fmt.Errorf("Lua error %d", status)
		}
		return errors.New(string(unsafe.Slice(*(**byte)(unsafe.Pointer(&p)), n)))
	}
	return nil
}

// pinned keeps C strings reachable for the life of the process.
var pinned []*byte
