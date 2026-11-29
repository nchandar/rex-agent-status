package obs

import (
	"fmt"
	"runtime/debug"
	"sync/atomic"
)

// PanicCh carries the origin of a recovered panic to the UI banner. It is
// buffered and written without blocking, so a panic path never stalls.
var PanicCh = make(chan string, 8)

// Recover is deferred by every goroutine the app starts. It logs the panic
// with its stack, counts it, tells the UI and lets the process keep running.
func Recover(where string) {
	if r := recover(); r != nil {
		Recovered(where, r)
	}
}

// Recovered is Recover for a panic value already caught by a wrapper.
func Recovered(where string, r any) {
	Counters.Panics.Add(1)
	Error("panic recovered",
		Str("where", where),
		Str("panic", fmt.Sprint(r)),
		Str("stack", string(debug.Stack())))
	seq := panicSeq.Add(1)
	lastPanic.Store(&panicInfo{where: where, seq: seq})
	select {
	case PanicCh <- where:
	default:
	}
}

// panicInfo is the newest recovered panic, polled by the UI at message time so
// a panic never needs a dedicated blocking goroutine.
type panicInfo struct {
	where string
	seq   int64
}

var (
	lastPanic atomic.Pointer[panicInfo]
	panicSeq  atomic.Int64
)

// PanicMark reports the newest recovered panic and a sequence number. Callers
// show the banner once when the sequence changes.
func PanicMark() (where string, seq int64) {
	if p := lastPanic.Load(); p != nil {
		return p.where, p.seq
	}
	return "", 0
}
