//go:build darwin && !ios

package perm

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
	"golang.org/x/sys/unix"
)

func addLocation(m Items) { m[Location] = &location{} }

const (
	coreLocationPath = "/System/Library/Frameworks/CoreLocation.framework/CoreLocation"
	locationSettings = "x-apple.systempreferences:com.apple.preference.security?Privacy_LocationServices"

	// locationPoll is how often the answer to the prompt is looked for.
	locationPoll = 300 * time.Millisecond
	// locationGiveUp is when no answer means that no prompt came up: macOS
	// does not say so, and those that wait for other prompts wait for this one.
	locationGiveUp = 2 * time.Minute
)

// Values of CLAuthorizationStatus.
const (
	clNotDetermined = 0
	clRestricted    = 1
	clDenied        = 2
	clAlways        = 3 // what macOS calls authorized
	clWhenInUse     = 4
)

// locationState is a CLAuthorizationStatus; on says that Location Services as
// a whole are.
func locationState(status int32, on bool) State {
	switch status {
	case clRestricted:
		return Restricted
	case clDenied:
		return Blocked
	case clAlways, clWhenInUse:
		return Allowed
	case clNotDetermined:
		if !on {
			return Blocked // no prompt of the app's comes up then
		}
		return NotAsked
	}
	return Unknown
}

// location is Core Location's permission. The process that reads the name of
// the network has to ask for it: the service, not the window (spec §5.2).
type location struct {
	mu      sync.Mutex
	manager objc.ID // while it asks: its prompt goes with it
}

var loadCoreLocation = sync.OnceValue(func() error {
	_, err := purego.Dlopen(coreLocationPath, purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	return err
})

func class(name string) objc.ID { return objc.ID(objc.GetClass(name)) }

func sel(name string) objc.SEL { return objc.RegisterName(name) }

// onMain is fn's result on the main thread, whose run loop Core Location
// reports to; ok is false when ctx ends before that, or the app has quit.
func onMain[T any](ctx context.Context, fn func() T) (v T, ok bool) {
	out := make(chan T, 1)
	go func() {
		defer close(out)
		mygo.RunOnMain(func() { out <- fn() })
	}()
	select {
	case v, ok = <-out:
	case <-ctx.Done():
	}
	return v, ok
}

func (l *location) Query(ctx context.Context) State {
	if loadCoreLocation() != nil {
		return Unknown
	}
	// Off the main thread: it may wait for the daemon.
	on := objc.Send[bool](class("CLLocationManager"), sel("locationServicesEnabled"))
	status, ok := onMain(ctx, func() int32 {
		m := class("CLLocationManager").Send(sel("new"))
		defer m.Send(sel("release"))
		return objc.Send[int32](m, sel("authorizationStatus"))
	})
	if !ok {
		return Unknown
	}
	return locationState(status, on)
}

func (l *location) Request(ctx context.Context) (State, error) {
	if err := loadCoreLocation(); err != nil {
		return Unknown, err
	}
	bg := context.Background()
	if _, ok := onMain(ctx, func() bool { l.ask(); return true }); !ok {
		if err := ctx.Err(); err != nil {
			go onMain(bg, func() bool { l.stop(); return true })
			return Unknown, err
		}
		return Unknown, context.Canceled // the app quits
	}
	defer onMain(bg, func() bool { l.stop(); return true })
	tick := time.NewTicker(locationPoll)
	defer tick.Stop()
	// Not until ctx ends: the prompt cannot be taken back.
	for end := time.Now().Add(locationGiveUp); time.Now().Before(end); <-tick.C {
		if st := l.Query(bg); st != NotAsked {
			return st, nil
		}
	}
	return NotAsked, ctx.Err()
}

// ask makes the prompt come up; on the main thread.
func (l *location) ask() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.manager == 0 {
		l.manager = class("CLLocationManager").Send(sel("new"))
		l.manager.Send(sel("setDelegate:"), locationDelegate())
	}
	l.manager.Send(sel("requestWhenInUseAuthorization"))
	if macOSMajor() < 15 {
		// Up to macOS 14 only the use of the location reliably has the system
		// ask. Nothing comes of it: stop follows the answer.
		l.manager.Send(sel("startUpdatingLocation"))
	}
}

func (l *location) stop() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.manager == 0 {
		return
	}
	l.manager.Send(sel("stopUpdatingLocation"))
	l.manager.Send(sel("setDelegate:"), objc.ID(0))
	l.manager.Send(sel("release"))
	l.manager = 0
}

// locationDelegate hears what a manager reports and does nothing with it:
// Core Location wants to have one.
var locationDelegate = sync.OnceValue(func() objc.ID {
	nothing := func(objc.ID, objc.SEL, objc.ID) {}
	nothing2 := func(objc.ID, objc.SEL, objc.ID, objc.ID) {}
	var protocols []*objc.Protocol
	if p := objc.GetProtocol("CLLocationManagerDelegate"); p != nil {
		protocols = append(protocols, p)
	}
	c, err := objc.RegisterClass("LanflowLocationDelegate", objc.GetClass("NSObject"), protocols, nil, []objc.MethodDef{
		{Cmd: sel("locationManagerDidChangeAuthorization:"), Fn: nothing},
		{Cmd: sel("locationManager:didUpdateLocations:"), Fn: nothing2},
		{Cmd: sel("locationManager:didFailWithError:"), Fn: nothing2},
	})
	if err != nil {
		return 0
	}
	return objc.ID(c).Send(sel("new"))
})

func macOSMajor() int {
	v, _ := unix.Sysctl("kern.osproductversion")
	major, _, _ := strings.Cut(v, ".")
	n, _ := strconv.Atoi(major)
	return n
}

func (l *location) OpenSettings(ctx context.Context) error {
	return exec.CommandContext(ctx, "/usr/bin/open", locationSettings).Run()
}
