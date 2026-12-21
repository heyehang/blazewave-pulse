//go:build load

package blazewavepulse

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

// Baseline harness. Sizes and durations come from env so the same tests run
// short on a laptop and long on the Linux baseline hosts; see
// docs/reference/load-test-env.md for the variables.

const baselineHeader = "case conns rate payload recv/want p50 p99 p999 max serverP99 drainP50 drainP90 drainMax drains cpuPct cpuUsPerMsg rssMB heapInuseMB goroutines writeErrors ringFull"

func logBaseline(t *testing.T, name string, tc loadCase, r loadResult) {
	t.Helper()
	t.Logf("%s %d %d %d %d/%d %s %s %s %s %s %s %s %s %d %.0f %.2f %.1f %.1f %d %d %d",
		name, tc.conns, tc.rate, tc.payload, r.received, r.want,
		r.p50, r.p99, r.p999, r.max, r.serverP99,
		r.drainP50, r.drainP90, r.drainMax, r.drains,
		cpuPercent(r.cpu, r.wall), cpuPerMsg(r.cpu, r.received),
		float64(r.rssKB)/1024, float64(r.heapInuse)/1e6, r.goroutines, r.writeErrors, r.ringFull)
}

func cpuPercent(cpu, wall time.Duration) float64 {
	if wall <= 0 {
		return 0
	}
	return 100 * float64(cpu) / float64(wall)
}

func cpuPerMsg(cpu time.Duration, msgs uint64) float64 {
	if msgs == 0 {
		return 0
	}
	return float64(cpu.Microseconds()) / float64(msgs)
}

// kneeReason returns why a ramp step is past the knee, or "" if it is not.
func kneeReason(tc loadCase, r loadResult, slo time.Duration) string {
	period := time.Second / time.Duration(tc.rate)
	cpu := cpuPercent(r.cpu, r.wall)
	switch {
	case r.received < r.want:
		return "loss"
	// A slow drain tail alone is jitter at low rates; the backlog must also
	// show in the median or in arrivals.
	case r.drainP90 > period && (r.drainP50 > period/2 || r.p99 > slo):
		if cpu < 50*float64(loadServerProcs) {
			// Behind with CPU to spare: writes are waiting on the kernel or
			// transport, not on server code.
			return "io_bound"
		}
		return "server_behind"
	case cpu > 90*float64(loadServerProcs):
		return "cpu_saturated"
	case r.p99 > slo && r.serverP99 < slo/4 && cpu < 50*float64(loadServerProcs):
		// The server finishes its writes far inside the SLO and has CPU left,
		// so the arrival tail is the clients: a harness limit, not a knee.
		return "client_bound"
	case r.p99 > slo:
		return "slo"
	}
	return ""
}

// Cases are rows from bench/results/2026-12-20-macos-capacity.md and earlier
// runs (server GOMAXPROCS=4).
func TestKneeReasonRules(t *testing.T) {
	ms := func(f float64) time.Duration { return time.Duration(f * float64(time.Millisecond)) }
	slo := 50 * time.Millisecond
	for _, c := range []struct {
		name string
		rate int
		r    loadResult
		want string
	}{
		{"unix c1024 r100 drain jitter", 100, loadResult{received: 1, want: 1, p99: ms(15.4), drainP50: ms(2.5), drainP90: ms(11.9), cpu: 84 * time.Millisecond, wall: 100 * time.Millisecond}, ""},
		{"unix c1024 r600 server knee", 600, loadResult{received: 1, want: 1, p99: ms(3.0), drainP50: ms(1.5), drainP90: ms(3.0), cpu: 293 * time.Millisecond, wall: 100 * time.Millisecond}, "server_behind"},
		{"unix c4096 r200 server knee", 200, loadResult{received: 1, want: 1, p99: ms(16.2), drainP50: ms(8.0), drainP90: ms(18.5), cpu: 298 * time.Millisecond, wall: 100 * time.Millisecond}, "server_behind"},
		{"tcp feth c4096 r100 kernel bound", 100, loadResult{received: 1, want: 1, p99: 7 * time.Second, serverP99: ms(15.6), drainP50: ms(14.5), drainP90: ms(25.6), cpu: 76 * time.Millisecond, wall: 100 * time.Millisecond}, "io_bound"},
		{"unix c1024 r400 pass", 400, loadResult{received: 1, want: 1, p99: ms(4.9), drainP50: ms(1.4), drainP90: ms(1.6), cpu: 206 * time.Millisecond, wall: 100 * time.Millisecond}, ""},
		{"loss", 100, loadResult{received: 0, want: 1}, "loss"},
	} {
		if got := kneeReason(loadCase{rate: c.rate}, c.r, slo); got != c.want {
			t.Errorf("%s: kneeReason = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestBaselineRamp(t *testing.T) {
	prev := runtime.GOMAXPROCS(loadServerProcs)
	defer runtime.GOMAXPROCS(prev)
	conns := envInts("LOAD_RAMP_CONNS", []int{256, 1024, 4096})
	rates := envInts("LOAD_RAMP_RATES", []int{20, 50, 100, 150, 200, 300, 400, 500, 600, 800})
	payload := envInt("LOAD_RAMP_PAYLOAD", 64)
	secs := envInt("LOAD_RAMP_SECONDS", 5)
	slo := envDuration("LOAD_SLO_P99", 50*time.Millisecond)
	k, each := loadClientLayout()
	t.Logf("ramp server_gomaxprocs=%d client_procs=%d client_gomaxprocs=%d heartbeat=%s slo=%s seconds=%d",
		loadServerProcs, k, each, envDuration("LOAD_HEARTBEAT", 0), slo, secs)
	t.Logf("%s", baselineHeader)
	for _, c := range conns {
		for _, rate := range rates {
			if c >= 1024 {
				waitTimeWait(t)
			}
			tc := loadCase{
				name: fmt.Sprintf("ramp_c%d_r%d_p%d", c, rate, payload), conns: c, payload: payload,
				rate: rate, duration: time.Duration(secs) * time.Second, ring: 8, maxRing: 1024,
			}
			r := runPulsePaced(t, tc)
			logBaseline(t, tc.name, tc, r)
			reason := kneeReason(tc, r, slo)
			if reason != "" && reason != "loss" {
				// One stalled broadcast can push a short run past the SLO;
				// a knee has to show up twice.
				t.Logf("knee_candidate rate=%d reason=%s, running again to confirm", rate, reason)
				r = runPulsePaced(t, tc)
				logBaseline(t, tc.name, tc, r)
				reason = kneeReason(tc, r, slo)
			}
			if reason != "" {
				t.Logf("knee conns=%d rate=%d msgs_per_s=%d reason=%s", c, rate, c*rate, reason)
				break
			}
		}
	}
}

type soakWindow struct {
	at         time.Duration
	rssKB      int
	heapInuse  uint64
	goroutines int
	fds        int
	sessions   int
	cpuPct     float64
	writeErrs  uint64
	ringFull   uint64
	serverP99  time.Duration
	drainP90   time.Duration
	drainMax   time.Duration
}

func TestBaselineSoak(t *testing.T) {
	prev := runtime.GOMAXPROCS(loadServerProcs)
	defer runtime.GOMAXPROCS(prev)
	conns := envInt("LOAD_SOAK_CONNS", 1024)
	rate := envInt("LOAD_SOAK_RATE", 20)
	payload := envInt("LOAD_SOAK_PAYLOAD", 64)
	dur := envDuration("LOAD_SOAK", time.Minute)
	window := envDuration("LOAD_SOAK_WINDOW", 10*time.Second)
	every := envInt("LOAD_SOAK_SAMPLE_EVERY", 100)
	t.Setenv("LOAD_SAMPLE_EVERY", strconv.Itoa(every))
	t.Setenv("LOAD_CLIENT_TIMEOUT", (dur + 2*time.Minute).String())
	waitTimeWait(t)

	waitGoroutinesSettle()
	g0, fd0 := runtime.NumGoroutine(), openFDs()
	tc := loadCase{name: "soak", conns: conns, payload: payload, rate: rate, duration: dur, ring: 8, maxRing: 1024}
	messages := rate * int(dur/time.Second)
	env := startPulse(t, tc)
	client := startPulseClients(t, "ws://"+env.ln.Addr().String()+"/", conns, 0, messages)
	waitSessions(t, env.bwp, conns)
	t.Logf("soak conns=%d rate=%d payload=%d duration=%s window=%s sample_every=%d start_goroutines=%d start_fds=%d",
		conns, rate, payload, dur, window, every, g0, fd0)
	t.Logf("soak_window at rssMB heapInuseMB goroutines fds sessions cpuPct writeErrors ringFull serverP99 drainP90 drainMax")

	gap := time.Second / time.Duration(rate) / 2
	var windows []soakWindow
	var allDrains []time.Duration
	stop := make(chan struct{})
	var sampler sync.WaitGroup
	sampler.Add(1)
	go func() {
		defer sampler.Done()
		start, lastCPU, lastAt := time.Now(), processCPU(), time.Now()
		tick := time.NewTicker(window)
		defer tick.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-tick.C:
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				cpu := processCPU()
				stats := env.bwp.Stats()
				drains, timing := takeOutboundWindow(gap)
				allDrains = append(allDrains, drains...)
				_, drainP90, drainMax := drainStats(drains)
				w := soakWindow{
					at: now.Sub(start).Round(time.Second), rssKB: rssKB(), heapInuse: m.HeapInuse,
					goroutines: runtime.NumGoroutine(), fds: openFDs(), sessions: env.bwp.GetSessionCount(),
					cpuPct: cpuPercent(cpu-lastCPU, now.Sub(lastAt)), writeErrs: stats.WriteErrors, ringFull: stats.RingFull,
					serverP99: timing.TotalP99, drainP90: drainP90, drainMax: drainMax,
				}
				lastCPU, lastAt = cpu, now
				windows = append(windows, w)
				t.Logf("soak_window %s %.1f %.1f %d %d %d %.0f %d %d %s %s %s", w.at, float64(w.rssKB)/1024, float64(w.heapInuse)/1e6,
					w.goroutines, w.fds, w.sessions, w.cpuPct, w.writeErrs, w.ringFull, w.serverP99, w.drainP90, w.drainMax)
			}
		}
	}()

	body := make([]byte, payload)
	resetOutboundTiming()
	cpu0, wall0 := processCPU(), time.Now()
	ticker := time.NewTicker(time.Second / time.Duration(rate))
	for seq := 1; seq <= messages; seq++ {
		<-ticker.C
		binary.BigEndian.PutUint64(body, uint64(time.Now().UnixNano()))
		_ = env.bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
	}
	ticker.Stop()
	rep := client.wait(t, env, time.Minute)
	cpu, wall := processCPU()-cpu0, time.Since(wall0)
	close(stop)
	sampler.Wait()
	rest, _ := takeOutboundWindow(gap)
	allDrains = append(allDrains, rest...)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	res := finishPulse(env, rep, uint64(conns*messages), m, m, 0)
	res.cpu, res.wall = cpu, wall
	res.drainP50, res.drainP90, res.drainMax = drainStats(allDrains)
	res.drains = len(allDrains)
	res.serverP99 = 0
	for _, w := range windows {
		if w.serverP99 > res.serverP99 {
			res.serverP99 = w.serverP99
		}
	}
	t.Logf("%s", baselineHeader)
	logBaseline(t, "soak", tc, res)
	t.Logf("soak serverP99 is the worst window; drains cover the whole run")

	client.stop()
	env.close()
	waitGoroutinesSettle()
	g1, fd1 := runtime.NumGoroutine(), openFDs()
	t.Logf("soak after_stop goroutines=%d (start %d) fds=%d (start %d)", g1, g0, fd1, fd0)

	if res.received != res.want {
		t.Errorf("soak delivered %d/%d", res.received, res.want)
	}
	if g1 > g0+4 {
		t.Errorf("goroutines after Stop = %d, start %d", g1, g0)
	}
	if fd1 > fd0+4 {
		t.Errorf("fds after Stop = %d, start %d", fd1, fd0)
	}
	reportSoakDrift(t, windows)
}

// reportSoakDrift compares the median of the first and last third of the
// windows, skipping the first window as warm-up and the last one, which can
// overlap client shutdown.
func reportSoakDrift(t *testing.T, windows []soakWindow) {
	t.Helper()
	if len(windows) < 5 {
		t.Logf("soak drift: %d windows, need at least 5", len(windows))
		return
	}
	ws := windows[1 : len(windows)-1]
	third := len(ws) / 3
	if third < 1 {
		third = 1
	}
	head, tail := ws[:third], ws[len(ws)-third:]
	sorted := func(part []soakWindow, f func(soakWindow) float64) []float64 {
		v := make([]float64, len(part))
		for i, w := range part {
			v[i] = f(w)
		}
		sort.Float64s(v)
		return v
	}
	for _, m := range []struct {
		name string
		f    func(soakWindow) float64
	}{
		{"rssMB", func(w soakWindow) float64 { return float64(w.rssKB) / 1024 }},
		{"heapInuseMB", func(w soakWindow) float64 { return float64(w.heapInuse) / 1e6 }},
		{"goroutines", func(w soakWindow) float64 { return float64(w.goroutines) }},
		{"fds", func(w soakWindow) float64 { return float64(w.fds) }},
	} {
		hv, tv := sorted(head, m.f), sorted(tail, m.f)
		a, b := hv[len(hv)/2], tv[len(tv)/2]
		growth := 0.0
		if a > 0 {
			growth = 100 * (b - a) / a
		}
		// Heap is a GC sawtooth and the sampling phase moves the median; a
		// leak raises the floor (post-GC minimum), so report it as well.
		t.Logf("soak drift %s first_third=%.1f last_third=%.1f growth=%.1f%% min first=%.1f last=%.1f",
			m.name, a, b, growth, hv[0], tv[0])
	}
}

type churnReport struct {
	Dials     uint64 `json:"dials"`
	OK        uint64 `json:"ok"`
	DialErrs  uint64 `json:"dial_errors"`
	Graceful  uint64 `json:"graceful"`
	Abrupt    uint64 `json:"abrupt"`
	DialP50Ns int64  `json:"dial_p50_ns"`
	DialP99Ns int64  `json:"dial_p99_ns"`
	Error     string `json:"error,omitempty"`
}

func TestBaselineChurn(t *testing.T) {
	prev := runtime.GOMAXPROCS(loadServerProcs)
	defer runtime.GOMAXPROCS(prev)
	steady := envInt("LOAD_CHURN_STEADY", 1024)
	rate := envInt("LOAD_CHURN_BROADCAST_RATE", 20)
	secs := envInt("LOAD_CHURN_SECONDS", 20)
	churnRate := envInt("LOAD_CHURN_RATE", 200)
	hold := envDuration("LOAD_CHURN_HOLD", 500*time.Millisecond)
	tail := envInt("LOAD_CHURN_TAIL_SECONDS", 5)
	waitTimeWait(t)

	waitGoroutinesSettle()
	g0, fd0 := runtime.NumGoroutine(), openFDs()
	// Broadcasting runs tail seconds past the churn so steady clients are still
	// connected while the session count settles.
	tc := loadCase{name: "churn", conns: steady, payload: 64, rate: rate, duration: time.Duration(secs+tail) * time.Second, ring: 8, maxRing: 1024}
	messages := rate * (secs + tail)
	env := startPulse(t, tc)
	url := "ws://" + env.ln.Addr().String() + "/"
	client := startPulseClients(t, url, steady, 0, messages)
	waitSessions(t, env.bwp, steady)
	t.Logf("churn steady=%d broadcast_rate=%d seconds=%d tail=%ds churn_rate=%d hold=%s start_goroutines=%d start_fds=%d",
		steady, rate, secs, tail, churnRate, hold, g0, fd0)

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	churnURL := url
	if pulseUnixPath != "" {
		churnURL = "ws://unix/"
	}
	cmd := exec.Command(exe)
	cmd.Env = append(os.Environ(),
		"PULSE_LOAD_CHURN=1",
		"LOAD_URL="+churnURL,
		"LOAD_UNIX_PATH="+pulseUnixPath,
		"LOAD_CHURN_RATE="+strconv.Itoa(churnRate),
		"LOAD_CHURN_SECONDS="+strconv.Itoa(secs),
		"LOAD_CHURN_HOLD="+hold.String(),
		"GOMAXPROCS=2",
	)
	cmd.Stderr = os.Stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	var peak atomic.Int64
	stopPeak := make(chan struct{})
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stopPeak:
				return
			case <-tick.C:
				if n := int64(env.bwp.GetSessionCount()); n > peak.Load() {
					peak.Store(n)
				}
			}
		}
	}()

	resetOutboundTiming()
	cpu0, wall0 := processCPU(), time.Now()
	broadcastDone := make(chan struct{})
	go func() {
		defer close(broadcastDone)
		body := make([]byte, tc.payload)
		ticker := time.NewTicker(time.Second / time.Duration(rate))
		defer ticker.Stop()
		for seq := 1; seq <= messages; seq++ {
			<-ticker.C
			binary.BigEndian.PutUint64(body, uint64(time.Now().UnixNano()))
			_ = env.bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
		}
	}()

	var churn churnReport
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("churn client: %v", err)
	}
	if err := json.Unmarshal([]byte(line), &churn); err != nil {
		t.Fatalf("churn report %q: %v", line, err)
	}
	close(stopPeak)
	churnEnd := time.Now()
	for env.bwp.GetSessionCount() != steady && time.Since(churnEnd) < time.Duration(tail)*time.Second {
		time.Sleep(20 * time.Millisecond)
	}
	settled, settleTime := env.bwp.GetSessionCount(), time.Since(churnEnd)

	<-broadcastDone
	rep := client.wait(t, env, 30*time.Second)
	cpu, wall := processCPU()-cpu0, time.Since(wall0)
	drains := outboundDrains(time.Second / time.Duration(rate) / 2)

	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	res := finishPulse(env, rep, uint64(steady*messages), m, m, 0)
	res.cpu, res.wall = cpu, wall
	res.drainP50, res.drainP90, res.drainMax = drainStats(drains)
	res.drains = len(drains)
	t.Logf("%s", baselineHeader)
	logBaseline(t, "churn", tc, res)
	t.Logf("churn dials=%d ok=%d dial_errors=%d graceful=%d abrupt=%d dial_p50=%s dial_p99=%s peak_sessions=%d settled_sessions=%d settle_time=%s",
		churn.Dials, churn.OK, churn.DialErrs, churn.Graceful, churn.Abrupt,
		time.Duration(churn.DialP50Ns), time.Duration(churn.DialP99Ns), peak.Load(), settled, settleTime.Round(time.Millisecond))

	client.stop()
	env.close()
	waitGoroutinesSettle()
	g1, fd1 := runtime.NumGoroutine(), openFDs()
	t.Logf("churn after_stop goroutines=%d (start %d) fds=%d (start %d)", g1, g0, fd1, fd0)

	if res.received != res.want {
		t.Errorf("steady clients delivered %d/%d during churn", res.received, res.want)
	}
	if churn.Error != "" || churn.DialErrs > 0 {
		t.Errorf("churn errors: dial_errors=%d %s", churn.DialErrs, churn.Error)
	}
	if settled != steady {
		t.Errorf("sessions after churn = %d, want %d", settled, steady)
	}
	if g1 > g0+4 {
		t.Errorf("goroutines after Stop = %d, start %d", g1, g0)
	}
	if fd1 > fd0+4 {
		t.Errorf("fds after Stop = %d, start %d", fd1, fd0)
	}
}

// runPulseChurnClient opens LOAD_CHURN_RATE connections per second for
// LOAD_CHURN_SECONDS. Each one reads for LOAD_CHURN_HOLD, then even ones close
// with a close frame and odd ones drop the TCP connection.
func runPulseChurnClient() int {
	url := os.Getenv("LOAD_URL")
	rate := envInt("LOAD_CHURN_RATE", 200)
	secs := envInt("LOAD_CHURN_SECONDS", 20)
	hold := envDuration("LOAD_CHURN_HOLD", 500*time.Millisecond)
	if url == "" || rate <= 0 {
		fmt.Fprintf(os.Stderr, "missing LOAD_URL or LOAD_CHURN_RATE\n")
		return 2
	}
	var rep churnReport
	var mu sync.Mutex
	var dialNs []int64
	var wg sync.WaitGroup
	ticker := time.NewTicker(time.Second / time.Duration(rate))
	total := rate * secs
	for i := 0; i < total; i++ {
		<-ticker.C
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			atomic.AddUint64(&rep.Dials, 1)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			start := time.Now()
			conn, _, err := blazewave.Dial(ctx, url, loadDialOptions())
			cancel()
			if err != nil {
				atomic.AddUint64(&rep.DialErrs, 1)
				return
			}
			mu.Lock()
			dialNs = append(dialNs, time.Since(start).Nanoseconds())
			mu.Unlock()
			atomic.AddUint64(&rep.OK, 1)
			done := make(chan struct{})
			go func() {
				defer close(done)
				for {
					if _, _, err := conn.Read(context.Background()); err != nil {
						return
					}
				}
			}()
			time.Sleep(hold)
			if i%2 == 0 {
				_ = conn.Close(blazewave.StatusNormalClosure, "")
				atomic.AddUint64(&rep.Graceful, 1)
			} else {
				_ = conn.CloseNow()
				atomic.AddUint64(&rep.Abrupt, 1)
			}
			<-done
		}(i)
	}
	ticker.Stop()
	wg.Wait()
	if len(dialNs) > 0 {
		sort.Slice(dialNs, func(i, j int) bool { return dialNs[i] < dialNs[j] })
		rep.DialP50Ns = dialNs[(len(dialNs)-1)*50/100]
		rep.DialP99Ns = dialNs[(len(dialNs)-1)*99/100]
	}
	_ = json.NewEncoder(os.Stdout).Encode(rep)
	return 0
}

func drainStats(drains []time.Duration) (p50, p90, max time.Duration) {
	if len(drains) == 0 {
		return 0, 0, 0
	}
	sorted := append([]time.Duration(nil), drains...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	n := len(sorted)
	return sorted[(n-1)*50/100], sorted[(n-1)*90/100], sorted[n-1]
}

func envInts(key string, fallback []int) []int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	var out []int
	for _, part := range strings.Split(v, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err == nil && n > 0 {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return fallback
	}
	return out
}
