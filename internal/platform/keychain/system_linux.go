//go:build linux && !android && (amd64 || arm64)

package keychain

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

// Prompts reports whether this system asks the user about the store.
const Prompts = true

// system is the Secret Service, which MyGo uses through libsecret. libsecret
// unlocks what is locked by itself, which prompts, so Quiet looks before
// (hidden), over D-Bus: libsecret's own objects may be out of date. Nothing
// keeps a keyring from being locked between the look and the access.
type system struct{}

func (system) Quiet(key string, write bool) (func(), error) {
	b, err := sessionBus()
	if err != nil {
		return func() {}, nil // MyGo cannot use it either, and says so
	}
	defer b.close()
	locked, _, err := hidden(b, key, write)
	switch {
	case errors.Is(err, errNoService):
	case err != nil:
		return nil, err
	case locked:
		return nil, ErrLocked
	}
	return func() {}, nil
}

func (system) Loud(key string) error {
	b, err := sessionBus()
	if err != nil {
		return nil // as in Quiet
	}
	defer b.close()
	return unhide(b, key, unlock)
}

// gio are the functions of GIO and GLib, by their C names.
type gio struct {
	busGet, call, quarkName, objectUnref, errorFree                uintptr
	newString, newTuple, newEntry, newArray                        uintptr
	child, children, inner, getString, getBoolean, getUint32, free uintptr
}

func symbols(lib string, syms map[string]*uintptr) error {
	h, err := purego.Dlopen(lib, purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	for name, p := range syms {
		if *p, err = purego.Dlsym(h, name); err != nil {
			return err
		}
	}
	return nil
}

var loadGIO = sync.OnceValues(func() (*gio, error) {
	g := &gio{}
	return g, errors.Join(
		symbols("libglib-2.0.so.0", map[string]*uintptr{
			"g_error_free": &g.errorFree, "g_quark_to_string": &g.quarkName, "g_variant_unref": &g.free,
			"g_variant_new_string": &g.newString, "g_variant_new_tuple": &g.newTuple,
			"g_variant_new_dict_entry": &g.newEntry, "g_variant_new_array": &g.newArray,
			"g_variant_get_child_value": &g.child, "g_variant_n_children": &g.children,
			"g_variant_get_variant": &g.inner, "g_variant_get_string": &g.getString,
			"g_variant_get_boolean": &g.getBoolean, "g_variant_get_uint32": &g.getUint32,
		}),
		symbols("libgobject-2.0.so.0", map[string]*uintptr{"g_object_unref": &g.objectUnref}),
		symbols("libgio-2.0.so.0", map[string]*uintptr{
			"g_bus_get_sync": &g.busGet, "g_dbus_connection_call_sync": &g.call,
		}))
})

// dbus is the session bus; it implements secretService.
type dbus struct {
	*gio
	conn uintptr
}

func sessionBus() (*dbus, error) {
	g, err := loadGIO()
	if err != nil {
		return nil, err
	}
	var gerr uintptr
	conn, _, _ := purego.SyscallN(g.busGet, 2, 0, uintptr(unsafe.Pointer(&gerr))) // G_BUS_TYPE_SESSION
	if conn == 0 {
		return nil, fmt.Errorf("no session bus: %w", g.takeError(gerr))
	}
	return &dbus{g, conn}, nil
}

func (b *dbus) close() { purego.SyscallN(b.objectUnref, b.conn) }

const (
	secretsName  = "org.freedesktop.secrets"
	secretsPath  = "/org/freedesktop/secrets"
	secretsIface = "org.freedesktop.Secret."
	// callLimit is within quietLimit, which is for all calls together.
	callLimit = 2000 // ms
)

// request calls method and passes the reply, a tuple, to read.
func (b *dbus) request(name, path, iface, method string, args uintptr, read func(reply uintptr)) error {
	var gerr uintptr
	cs := [][]byte{cString(name), cString(path), cString(iface), cString(method)}
	reply, _, _ := purego.SyscallN(b.call, b.conn, addr(cs[0]), addr(cs[1]), addr(cs[2]), addr(cs[3]),
		args, 0, 0, callLimit, 0, uintptr(unsafe.Pointer(&gerr)))
	runtime.KeepAlive(cs)
	if reply == 0 {
		return b.takeError(gerr)
	}
	defer purego.SyscallN(b.free, reply)
	read(reply)
	return nil
}

func (b *dbus) str(s string) uintptr {
	c := cString(s)
	v, _, _ := purego.SyscallN(b.newString, addr(c)) // copies it
	runtime.KeepAlive(c)
	return v
}

// tuple takes the floating references of vs, as the call does the tuple's.
func (b *dbus) tuple(vs ...uintptr) uintptr {
	v, _, _ := purego.SyscallN(b.newTuple, uintptr(unsafe.Pointer(&vs[0])), uintptr(len(vs)))
	runtime.KeepAlive(vs)
	return v
}

// at passes child i of v to read.
func (b *dbus) at(v uintptr, i int, read func(uintptr)) {
	c, _, _ := purego.SyscallN(b.child, v, uintptr(i))
	defer purego.SyscallN(b.free, c)
	read(c)
}

func (b *dbus) count(v uintptr) int { n, _, _ := purego.SyscallN(b.children, v); return int(n) }

func (b *dbus) text(v uintptr) string {
	p, _, _ := purego.SyscallN(b.getString, v, 0)
	return goString(p)
}

// property reads a property, which no implementation prompts for.
func (b *dbus) property(path, iface, name string, read func(uintptr)) error {
	return b.request(secretsName, path, "org.freedesktop.DBus.Properties", "Get",
		b.tuple(b.str(secretsIface+iface), b.str(name)), func(reply uintptr) {
			b.at(reply, 0, func(v uintptr) {
				in, _, _ := purego.SyscallN(b.inner, v)
				defer purego.SyscallN(b.free, in)
				read(in)
			})
		})
}

func (b *dbus) Collections() (paths []string, err error) {
	err = b.property(secretsPath, "Service", "Collections", func(v uintptr) {
		for i := range b.count(v) {
			b.at(v, i, func(p uintptr) { paths = append(paths, b.text(p)) })
		}
	})
	return paths, err
}

func (b *dbus) Default() (path string, err error) {
	err = b.request(secretsName, secretsPath, secretsIface+"Service", "ReadAlias", b.tuple(b.str("default")),
		func(reply uintptr) { b.at(reply, 0, func(p uintptr) { path = b.text(p) }) })
	if path == "/" {
		path = ""
	}
	return path, err
}

func (b *dbus) Locked(collection string) (locked bool, err error) {
	err = b.property(collection, "Collection", "Locked", func(v uintptr) {
		r, _, _ := purego.SyscallN(b.getBoolean, v)
		locked = int32(r) != 0
	})
	return locked, err
}

func (b *dbus) Search(key string) (open, locked bool, err error) {
	// By the account alone: MyGo does not tell the service it uses.
	entry, _, _ := purego.SyscallN(b.newEntry, b.str("account"), b.str(key))
	entries := []uintptr{entry}
	attrs, _, _ := purego.SyscallN(b.newArray, 0, uintptr(unsafe.Pointer(&entries[0])), 1)
	runtime.KeepAlive(entries)
	err = b.request(secretsName, secretsPath, secretsIface+"Service", "SearchItems", b.tuple(attrs), func(reply uintptr) {
		b.at(reply, 0, func(v uintptr) { open = b.count(v) > 0 })
		b.at(reply, 1, func(v uintptr) { locked = b.count(v) > 0 })
	})
	return open, locked, err
}

func (b *dbus) OnlyOpen() bool {
	var pid uint32
	if err := b.request("org.freedesktop.DBus", "/org/freedesktop/DBus", "org.freedesktop.DBus", "GetConnectionUnixProcessID",
		b.tuple(b.str(secretsName)), func(reply uintptr) {
			b.at(reply, 0, func(v uintptr) {
				r, _, _ := purego.SyscallN(b.getUint32, v)
				pid = uint32(r)
			})
		}); err != nil {
		return false
	}
	comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", pid))
	return strings.Contains(string(comm), "keepassxc")
}

// takeError converts and frees a GError.
func (g *gio) takeError(e uintptr) error {
	if e == 0 {
		return errors.New("secret service: unknown error")
	}
	defer purego.SyscallN(g.errorFree, e)
	ge := (*struct {
		domain  uint32
		code    int32
		message uintptr
	})(pointer(e))
	domain, _, _ := purego.SyscallN(g.quarkName, uintptr(ge.domain))
	return busError(goString(domain), ge.code, goString(ge.message))
}

// unlock has the user unlock collections, with libsecret, which shows the
// prompt of the Secret Service and waits for it. Whether they did is for the
// next look to say.
func unlock(collections []string) error {
	var getService, unlockPaths, strvFree, objectUnref uintptr
	if err := errors.Join(
		symbols("libglib-2.0.so.0", map[string]*uintptr{"g_strfreev": &strvFree}),
		symbols("libgobject-2.0.so.0", map[string]*uintptr{"g_object_unref": &objectUnref}),
		symbols("libsecret-1.so.0", map[string]*uintptr{
			"secret_service_get_sync": &getService, "secret_service_unlock_dbus_paths_sync": &unlockPaths,
		})); err != nil {
		return fmt.Errorf("secret service: %w", err)
	}
	g, err := loadGIO()
	if err != nil {
		return err
	}
	var gerr, unlocked uintptr
	service, _, _ := purego.SyscallN(getService, 0, 0, uintptr(unsafe.Pointer(&gerr))) // SECRET_SERVICE_NONE
	if service == 0 {
		return g.takeError(gerr)
	}
	defer purego.SyscallN(objectUnref, service)
	var strs [][]byte
	var paths []uintptr
	var pins runtime.Pinner
	defer pins.Unpin()
	for _, c := range collections {
		s := cString(c)
		pins.Pin(&s[0])
		strs = append(strs, s)
		paths = append(paths, addr(s))
	}
	paths = append(paths, 0)
	purego.SyscallN(unlockPaths, service, uintptr(unsafe.Pointer(&paths[0])), 0,
		uintptr(unsafe.Pointer(&unlocked)), uintptr(unsafe.Pointer(&gerr)))
	runtime.KeepAlive(strs)
	runtime.KeepAlive(paths)
	if unlocked != 0 {
		purego.SyscallN(strvFree, unlocked)
	}
	if gerr != 0 {
		return g.takeError(gerr)
	}
	return nil
}

// cString is s for C. It is not inlined so that it is on the heap: a stack can
// move while C has the address.
//
//go:noinline
func cString(s string) []byte { return append([]byte(s), 0) }

// addr is where b is; the caller keeps it alive.
func addr(b []byte) uintptr { return uintptr(unsafe.Pointer(&b[0])) }

// pointer is the memory of C at p.
func pointer(p uintptr) unsafe.Pointer { return *(*unsafe.Pointer)(unsafe.Pointer(&p)) }

func goString(p uintptr) string {
	if p == 0 {
		return ""
	}
	var b []byte
	for c := pointer(p); *(*byte)(c) != 0; c = unsafe.Add(c, 1) {
		b = append(b, *(*byte)(c))
	}
	return string(b)
}
