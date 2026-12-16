//go:build darwin

package macos

import (
	"fmt"
	"sync"

	"github.com/ebitengine/purego"
)

const (
	loginFrameworkPath = "/System/Library/PrivateFrameworks/login.framework/Versions/Current/login"
	cgFrameworkPath    = "/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics"
	cfFrameworkPath    = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"

	kCFStringEncodingUTF8 uint32 = 0x08000100
)

var (
	lockOnce sync.Once
	lockErr  error
	sacLock  func()

	sessionOnce           sync.Once
	sessionOK             bool
	cgSessionCopyDict     func() uintptr
	cfStringCreateWithCS  func(alloc uintptr, cStr string, encoding uint32) uintptr
	cfDictionaryGetValue  func(dict uintptr, key uintptr) uintptr
	cfGetTypeID           func(cf uintptr) uintptr
	cfBooleanGetTypeID    func() uintptr
	cfBooleanGetValue     func(boolean uintptr) bool
	cfRelease             func(cf uintptr)
)

func initLock() {
	lib, err := purego.Dlopen(loginFrameworkPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		lockErr = fmt.Errorf("load login.framework: %w", err)
		return
	}
	purego.RegisterLibFunc(&sacLock, lib, "SACLockScreenImmediate")
}

func initSession() {
	cg, err := purego.Dlopen(cgFrameworkPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	cf, err := purego.Dlopen(cfFrameworkPath, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return
	}
	purego.RegisterLibFunc(&cgSessionCopyDict, cg, "CGSessionCopyCurrentDictionary")
	purego.RegisterLibFunc(&cfStringCreateWithCS, cf, "CFStringCreateWithCString")
	purego.RegisterLibFunc(&cfDictionaryGetValue, cf, "CFDictionaryGetValue")
	purego.RegisterLibFunc(&cfGetTypeID, cf, "CFGetTypeID")
	purego.RegisterLibFunc(&cfBooleanGetTypeID, cf, "CFBooleanGetTypeID")
	purego.RegisterLibFunc(&cfBooleanGetValue, cf, "CFBooleanGetValue")
	purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")
	sessionOK = true
}

// LockScreen immediately locks the current macOS session (equivalent to Ctrl+Cmd+Q).
func LockScreen() error {
	lockOnce.Do(initLock)
	if lockErr != nil {
		return lockErr
	}
	sacLock()
	return nil
}

// IsScreenLocked reports whether the current macOS GUI session is locked.
func IsScreenLocked() bool {
	sessionOnce.Do(initSession)
	if !sessionOK {
		return false
	}
	dict := cgSessionCopyDict()
	if dict == 0 {
		return false
	}
	defer cfRelease(dict)

	key := cfStringCreateWithCS(0, "CGSSessionScreenIsLocked", kCFStringEncodingUTF8)
	if key == 0 {
		return false
	}
	defer cfRelease(key)

	val := cfDictionaryGetValue(dict, key)
	if val == 0 {
		return false
	}
	if cfGetTypeID(val) != cfBooleanGetTypeID() {
		return false
	}
	return cfBooleanGetValue(val)
}
