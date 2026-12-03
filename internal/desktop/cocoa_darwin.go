//go:build darwin

package desktop

import (
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

// object is an Objective-C object reached through the runtime, so the app builds without cgo.
type object objc.ID

type point struct{ X, Y float64 }

type size struct{ Width, Height float64 }

type rect struct {
	Origin point
	Size   size
}

const associationRetain = 0o1401 // OBJC_ASSOCIATION_RETAIN

var (
	getAssociatedObject func(object objc.ID, key unsafe.Pointer) objc.ID
	setAssociatedObject func(object objc.ID, key unsafe.Pointer, value objc.ID, policy uintptr)
)

// Wails maps AppKit before it opens a window; the native test has no Wails app, so map it here too.
var loadCocoa = sync.OnceFunc(func() {
	if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit",
		purego.RTLD_NOW|purego.RTLD_GLOBAL); err != nil {
		panic("loading AppKit: " + err.Error())
	}
	runtime, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		panic("loading the Objective-C runtime: " + err.Error())
	}
	purego.RegisterLibFunc(&getAssociatedObject, runtime, "objc_getAssociatedObject")
	purego.RegisterLibFunc(&setAssociatedObject, runtime, "objc_setAssociatedObject")
})

var (
	selectorsMu sync.Mutex
	selectors   = map[string]objc.SEL{}
)

// selector caches the lookup: registering a name takes the runtime's global lock, and the controls
// send messages on every window update.
func selector(name string) objc.SEL {
	selectorsMu.Lock()
	defer selectorsMu.Unlock()
	sel, ok := selectors[name]
	if !ok {
		sel = objc.RegisterName(name)
		selectors[name] = sel
	}
	return sel
}

func class(name string) object {
	loadCocoa()
	return object(objc.GetClass(name))
}

// nativeObject takes a handle Wails gives out, such as WebviewWindow.NativeWindow.
func nativeObject(handle unsafe.Pointer) object {
	return object(uintptr(handle))
}

func (o object) send(sel string, args ...any) object {
	return object(objc.ID(o).Send(selector(sel), args...))
}

// sendFor returns what a method answers when that is not an object: a BOOL, a number or a struct.
func sendFor[T any](o object, sel string, args ...any) T {
	return objc.Send[T](objc.ID(o), selector(sel), args...)
}

func nsString(s string) object {
	return class("NSString").send("stringWithUTF8String:", s)
}

// The keys only need a unique, fixed address.
var toolbarKey, controlsKey byte

func (o object) associated(key *byte) object {
	loadCocoa()
	return object(getAssociatedObject(objc.ID(o), unsafe.Pointer(key)))
}

// associate makes o own value, so value lives exactly as long as o does.
func (o object) associate(key *byte, value object) {
	loadCocoa()
	setAssociatedObject(objc.ID(o), unsafe.Pointer(key), objc.ID(value), associationRetain)
}
