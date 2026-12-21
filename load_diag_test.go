//go:build load

package blazewavepulse

import (
	"fmt"
	"os"
	"os/exec"
	"runtime/pprof"
	"strings"
	"time"
)

func dumpPulseTimeout(env *pulseEnv) {
	if env == nil || env.bwp == nil {
		return
	}
	stats := env.bwp.Stats()
	fmt.Fprintf(os.Stderr, "timeout stats sessions=%d ringFull=%d ringGrow=%d writeErrors=%d writeStalled=%d\n",
		stats.Sessions, stats.RingFull, stats.RingGrow, stats.WriteErrors, stats.WriteStalled)

	busy := 0
	shown := 0
	now := time.Now().UnixNano()
	env.bwp.manager.Range(func(session *Session) bool {
		size := 0
		if session.outbound != nil {
			size = session.outbound.Size()
		}
		started := session.writeStarted.Load()
		if size == 0 && started == 0 {
			return true
		}
		busy++
		if shown < 20 {
			age := time.Duration(0)
			if started > 0 {
				age = time.Duration(now - started)
			}
			fmt.Fprintf(os.Stderr, "timeout session key=%s writeState=%d size=%d slow=%v writeStartedAge=%s\n",
				session.key, session.writeState.Load(), size, session.slow.Load(), age)
			shown++
		}
		return true
	})
	fmt.Fprintf(os.Stderr, "timeout busy_sessions=%d\n", busy)

	if env.bwp.engine != nil {
		mq, mo := env.bwp.engine.main.queued()
		sq, so := env.bwp.engine.slow.queued()
		fmt.Fprintf(os.Stderr, "timeout pool main_queue=%d main_overflow=%d slow_queue=%d slow_overflow=%d\n", mq, mo, sq, so)
	}
	dumpQueuedSockets("timeout")
	if p := pprof.Lookup("goroutine"); p != nil {
		_ = p.WriteTo(os.Stderr, 1)
	}
}

// dumpQueuedSockets prints established TCP sockets with unread or unsent bytes
// (Linux ss), to tell whether stuck data sits with the sender or the reader.
func dumpQueuedSockets(prefix string) {
	out, err := exec.Command("ss", "-tnH", "state", "established").Output()
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s ss: %v\n", prefix, err)
		return
	}
	shown := 0
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) < 4 || (f[0] == "0" && f[1] == "0") {
			continue
		}
		if shown < 40 {
			fmt.Fprintf(os.Stderr, "%s socket recvq=%s sendq=%s local=%s peer=%s\n", prefix, f[0], f[1], f[2], f[3])
		}
		shown++
	}
	fmt.Fprintf(os.Stderr, "%s queued_sockets=%d\n", prefix, shown)
}
