//go:build load

package blazewavepulse

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/heyehang/blazewave/v2"
)

const (
	loadServerProcs  = 4
	loadClientBudget = 4
)

func TestMain(m *testing.M) {
	if os.Getenv("PULSE_LOAD_CLIENT") != "" {
		os.Exit(runPulseLoadClient())
	}
	if os.Getenv("PULSE_LOAD_CHURN") != "" {
		os.Exit(runPulseChurnClient())
	}
	os.Exit(m.Run())
}

func TestLoadClientProcs(t *testing.T) {
	prev := runtime.GOMAXPROCS(loadServerProcs)
	defer runtime.GOMAXPROCS(prev)
	t.Logf("pid=%d go=%s server_gomaxprocs=%d client_budget=%d", os.Getpid(), runtime.Version(), runtime.GOMAXPROCS(0), loadClientBudget)
	for _, k := range []int{1, 2, 4} {
		t.Setenv("LOAD_CLIENTS", strconv.Itoa(k))
		for i := 1; i <= 3; i++ {
			for _, tc := range []loadCase{
				{name: "paced_c256_p64", conns: 256, payload: 64, rate: 50, duration: 2 * time.Second, ring: 8, maxRing: 1024},
				{name: "paced_c1024_p64", conns: 1024, payload: 64, rate: 20, duration: 2 * time.Second, ring: 8, maxRing: 1024},
			} {
				r := runPulsePaced(t, tc)
				t.Logf("k=%d run=%d %s %d/%d arrival_p99=%s client_procs=%d client_gomaxprocs=%d",
					k, i, tc.name, r.received, r.want, r.p99, r.clientProcs, r.clientProcsEach)
			}
		}
	}
}

// Fanout matrix after the measurement fixes. Sweep is one broadcast,
// paced is a fixed rate, slow leaves one unread client.
func TestLoadFanout(t *testing.T) {
	prev := runtime.GOMAXPROCS(loadServerProcs)
	defer runtime.GOMAXPROCS(prev)
	k, each := loadClientLayout()
	t.Logf("pid=%d go=%s server_gomaxprocs=%d client_procs=%d client_gomaxprocs=%d cores=%d pool_news=%d",
		os.Getpid(), runtime.Version(), runtime.GOMAXPROCS(0), k, each, loadServerProcs+k*each, bufPoolNews())

	t.Logf("sweep arrival p50 p99 max alloc/msg heapMB heapInuseMB goroutines rssMB ringFull ringGrow writeErrors writeStalled sessions queueP99 writeP99 serverP99 roundP50 roundP99 roundMax poolNews drainP50 drainP90 drainMax drains")
	for _, tc := range []loadCase{
		{name: "sweep_c64_p64", conns: 64, payload: 64, rounds: 20, ring: 8, maxRing: 1024},
		{name: "sweep_c256_p64", conns: 256, payload: 64, rounds: 20, ring: 8, maxRing: 1024},
		{name: "sweep_c1024_p64", conns: 1024, payload: 64, rounds: 10, ring: 8, maxRing: 1024},
		{name: "sweep_c256_p4096", conns: 256, payload: 4096, rounds: 10, ring: 8, maxRing: 1024},
		{name: "sweep_c1024_p4096", conns: 1024, payload: 4096, rounds: 5, ring: 8, maxRing: 1024},
	} {
		r := runPulseSweep(t, tc)
		logPulse(t, tc.name, r)
	}

	t.Logf("paced recv p50 p99 max alloc/msg heapMB heapInuseMB goroutines rssMB ringFull ringGrow writeErrors writeStalled sessions queueP99 writeP99 serverP99 roundP50 roundP99 roundMax poolNews drainP50 drainP90 drainMax drains")
	for _, tc := range []loadCase{
		{name: "paced_c64_p64", conns: 64, payload: 64, rate: 200, duration: 2 * time.Second, ring: 8, maxRing: 1024},
		{name: "paced_c256_p64", conns: 256, payload: 64, rate: 50, duration: 10 * time.Second, ring: 8, maxRing: 1024},
		{name: "paced_c1024_p64", conns: 1024, payload: 64, rate: 20, duration: 10 * time.Second, ring: 8, maxRing: 1024},
		{name: "paced_c256_p4096", conns: 256, payload: 4096, rate: 20, duration: 2 * time.Second, ring: 8, maxRing: 1024},
		{name: "paced_c1024_p4096", conns: 1024, payload: 4096, rate: 10, duration: 2 * time.Second, ring: 8, maxRing: 1024},
	} {
		r := runPulsePaced(t, tc)
		logPulse(t, tc.name, r)
	}

	t.Logf("burst recv p50 p99 max alloc/msg heapMB heapInuseMB goroutines rssMB ringFull ringGrow writeErrors writeStalled sessions queueP99 writeP99 serverP99 roundP50 roundP99 roundMax poolNews drainP50 drainP90 drainMax drains")
	burst := runPulseBurst(t, loadCase{name: "burst_c256_p64", conns: 256, payload: 64, rounds: 40, ring: 8, maxRing: 1024})
	logPulse(t, "burst_c256_p64", burst)

	t.Logf("slow recv p50 p99 max alloc/msg heapMB heapInuseMB goroutines rssMB ringFull ringGrow writeErrors writeStalled sessions queueP99 writeP99 serverP99 roundP50 roundP99 roundMax poolNews drainP50 drainP90 drainMax drains")
	slow := runPulseSlow(t, loadCase{name: "slow256_p4096", conns: 256, payload: 4096, rounds: 1200, ring: 64, maxRing: 1024, slow: 1, rate: 40})
	logPulse(t, "slow256_p4096", slow)
	t.Logf("pool_news_end=%d", bufPoolNews())
}

func TestLoadScale(t *testing.T) {
	waitTimeWait(t)
	prev := runtime.GOMAXPROCS(loadServerProcs)
	defer runtime.GOMAXPROCS(prev)
	k, each := loadClientLayout()
	t.Logf("scale server_gomaxprocs=%d client_procs=%d client_gomaxprocs=%d cores=%d pool_news=%d",
		runtime.GOMAXPROCS(0), k, each, loadServerProcs+k*each, bufPoolNews())
	t.Logf("scale arrival p50 p99 max alloc/msg heapMB heapInuseMB goroutines rssMB ringFull ringGrow writeErrors writeStalled sessions queueP99 writeP99 serverP99 roundP50 roundP99 roundMax poolNews drainP50 drainP90 drainMax drains")
	rounds := envInt("LOAD_SCALE_ROUNDS", 3)
	for i, conns := range envInts("LOAD_SCALE_CONNS", []int{10000}) {
		if i > 0 {
			waitTimeWait(t)
		}
		name := fmt.Sprintf("sweep_c%d_p64", conns)
		scale := runPulseSweep(t, loadCase{name: name, conns: conns, payload: 64, rounds: rounds, ring: 8, maxRing: 1024})
		logPulse(t, name, scale)
		t.Logf("scale_summary conns=%d setup=%s heapInuse_per_conn_KB=%.1f stack_per_conn_KB=%.1f rss_per_conn_KB=%.1f",
			conns, scale.setup, float64(scale.heapInuse)/float64(conns)/1024, float64(scale.stackInuse)/float64(conns)/1024, float64(scale.rssKB)/float64(conns))
	}
}

type loadCase struct {
	name     string
	conns    int
	payload  int
	rounds   int
	ring     int
	maxRing  int
	slow     int
	rate     int
	duration time.Duration
}

type loadResult struct {
	received        uint64
	want            uint64
	p50             time.Duration
	p99             time.Duration
	max             time.Duration
	allocPerMsg     uint64
	heapAlloc       uint64
	heapInuse       uint64
	stackInuse      uint64
	goroutines      int
	rssKB           int
	ringFull        uint64
	ringGrow        uint64
	writeErrors     uint64
	writeStalled    uint64
	sessions        int
	queueP99        time.Duration
	writeP99        time.Duration
	serverP99       time.Duration
	roundP50        time.Duration
	roundP99        time.Duration
	roundMax        time.Duration
	drainP50        time.Duration
	drainP90        time.Duration
	drainMax        time.Duration
	drains          int
	p999            time.Duration
	cpu             time.Duration
	wall            time.Duration
	poolNews        uint64
	clientProcs     int
	clientProcsEach int
	setup           time.Duration
}

type pulseReport struct {
	Received uint64  `json:"received"`
	P50Ns    int64   `json:"p50_ns"`
	P99Ns    int64   `json:"p99_ns"`
	MaxNs    int64   `json:"max_ns"`
	Samples  []int64 `json:"samples,omitempty"`
	Error    string  `json:"error,omitempty"`

	sessions int
}

func logPulse(t *testing.T, name string, r loadResult) {
	t.Helper()
	t.Logf("%s %d/%d %s %s %s %d %.1f %.1f %d %.1f %d %d %d %d %d %s %s %s %s %s %s %d %s %s %s %d",
		name, r.received, r.want, r.p50, r.p99, r.max,
		r.allocPerMsg, float64(r.heapAlloc)/1e6, float64(r.heapInuse)/1e6, r.goroutines, float64(r.rssKB)/1024,
		r.ringFull, r.ringGrow, r.writeErrors, r.writeStalled, r.sessions,
		r.queueP99, r.writeP99, r.serverP99, r.roundP50, r.roundP99, r.roundMax, r.poolNews,
		r.drainP50, r.drainP90, r.drainMax, r.drains)
}

type pulseEnv struct {
	bwp    *BlazeWavePulse
	server *http.Server
	ln     net.Listener
}

func startPulse(t *testing.T, tc loadCase) *pulseEnv {
	t.Helper()
	config := DefaultConfig()
	config.HeartbeatInterval = envDuration("LOAD_HEARTBEAT", 0)
	config.HeartbeatTimeout = 2 * config.HeartbeatInterval
	config.SessionConfig.RingConfig.RingSize = tc.ring
	config.SessionConfig.RingConfig.MaxRingSize = tc.maxRing
	config.ReadBufferSize = envInt("LOAD_READ_BUFFER", 0)
	config.DiscardRequest = os.Getenv("LOAD_DISCARD_REQUEST") == "1"
	bwp := NewBlazeWavePulse(config)
	var ln net.Listener
	var err error
	if os.Getenv("LOAD_NET") == "unix" {
		// macOS lo0 input runs on one kernel thread and tops out near 85k pps;
		// a unix socket takes the loopback TCP stack out of the measurement.
		path := fmt.Sprintf("/tmp/pulse-load-%d.sock", os.Getpid())
		_ = os.Remove(path)
		ln, err = net.Listen("unix", path)
		pulseUnixPath = path
	} else {
		host := os.Getenv("LOAD_LISTEN_HOST")
		if len(loadTargetHosts()) > 0 {
			host = "0.0.0.0"
		} else if host == "" {
			host = "127.0.0.1"
		}
		ln, err = net.Listen("tcp", net.JoinHostPort(host, "0"))
		pulseUnixPath = ""
	}
	if err != nil {
		t.Fatal(err)
	}
	httpServer := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := bwp.HandleRequest(w, r); err != nil {
			t.Logf("accept: %v", err)
		}
	})}
	go func() { _ = httpServer.Serve(ln) }()
	return &pulseEnv{bwp: bwp, server: httpServer, ln: ln}
}

func (e *pulseEnv) close() {
	e.bwp.Stop()
	_ = e.server.Close()
}

func runPulseSweep(t *testing.T, tc loadCase) loadResult {
	t.Helper()
	env := startPulse(t, tc)
	defer env.close()
	setupStart := time.Now()
	client := startPulseClients(t, "ws://"+env.ln.Addr().String()+"/", tc.conns, 0, tc.rounds)
	defer client.stop()
	waitSessions(t, env.bwp, tc.conns)
	setup := time.Since(setupStart)

	body := make([]byte, tc.payload)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	resetOutboundTiming()
	rounds := make([]time.Duration, 0, tc.rounds)
	for seq := 1; seq <= tc.rounds; seq++ {
		start := time.Now()
		binary.BigEndian.PutUint64(body, uint64(start.UnixNano()))
		_ = env.bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
		waitOutboundIdle(t, env.bwp)
		rounds = append(rounds, time.Since(start))
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	liveG, liveHeap, liveStack, liveRSS := liveSnapshot()
	rep := client.wait(t, env, 30*time.Second)
	res := finishPulse(env, rep, uint64((tc.conns-tc.slow)*tc.rounds), before, after, tc.rounds*tc.conns)
	res.roundP50, res.roundP99, res.roundMax = durationPercentiles(rounds)
	res.setup = setup
	res.goroutines, res.heapInuse, res.stackInuse, res.rssKB = liveG, liveHeap, liveStack, liveRSS
	return res
}

func waitOutboundIdle(t *testing.T, bwp *BlazeWavePulse) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		idle := true
		bwp.manager.Range(func(session *Session) bool {
			if session.outbound != nil && session.outbound.Size() > 0 {
				idle = false
				return false
			}
			if session.writeStarted.Load() != 0 {
				idle = false
				return false
			}
			return true
		})
		if idle {
			return
		}
		time.Sleep(50 * time.Microsecond)
	}
	t.Fatal("outbound did not drain")
}

func runPulsePaced(t *testing.T, tc loadCase) loadResult {
	t.Helper()
	messages := tc.rate * int(tc.duration/time.Second)
	if messages < 1 {
		messages = 1
	}
	env := startPulse(t, tc)
	defer env.close()
	client := startPulseClients(t, "ws://"+env.ln.Addr().String()+"/", tc.conns, 0, messages)
	defer client.stop()
	waitSessions(t, env.bwp, tc.conns)

	body := make([]byte, tc.payload)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	resetOutboundTiming()
	cpu0, wall0 := processCPU(), time.Now()
	ticker := time.NewTicker(time.Second / time.Duration(tc.rate))
	defer ticker.Stop()
	for seq := 1; seq <= messages; seq++ {
		<-ticker.C
		binary.BigEndian.PutUint64(body, uint64(time.Now().UnixNano()))
		_ = env.bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
	}
	liveG := runtime.NumGoroutine()
	rep := client.wait(t, env, 30*time.Second)
	cpu, wall := processCPU()-cpu0, time.Since(wall0)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	res := finishPulse(env, rep, uint64(tc.conns*messages), before, after, messages*tc.conns)
	res.cpu, res.wall = cpu, wall
	res.goroutines = liveG
	drains := outboundDrains(time.Second / time.Duration(tc.rate) / 2)
	res.drainP50, _, res.drainMax = durationPercentiles(drains)
	if len(drains) > 0 {
		sorted := append([]time.Duration(nil), drains...)
		sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
		res.drainP90 = sorted[(len(sorted)-1)*90/100]
	}
	res.drains = len(drains)
	return res
}

func runPulseBurst(t *testing.T, tc loadCase) loadResult {
	t.Helper()
	env := startPulse(t, tc)
	defer env.close()
	client := startPulseClients(t, "ws://"+env.ln.Addr().String()+"/", tc.conns, 0, tc.rounds)
	defer client.stop()
	waitSessions(t, env.bwp, tc.conns)

	body := make([]byte, tc.payload)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	resetOutboundTiming()
	for seq := 1; seq <= tc.rounds; seq++ {
		binary.BigEndian.PutUint64(body, uint64(time.Now().UnixNano()))
		_ = env.bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
	}
	rep := client.wait(t, env, 30*time.Second)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	return finishPulse(env, rep, uint64(tc.conns*tc.rounds), before, after, tc.rounds*tc.conns)
}

func runPulseSlow(t *testing.T, tc loadCase) loadResult {
	t.Helper()
	env := startPulse(t, tc)
	defer env.close()
	fast := tc.conns - tc.slow
	client := startPulseClients(t, "ws://"+env.ln.Addr().String()+"/", tc.conns, tc.slow, tc.rounds)
	defer client.stop()
	waitSessions(t, env.bwp, tc.conns)

	body := make([]byte, tc.payload)
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	resetOutboundTiming()
	interval := time.Second / time.Duration(tc.rate)
	for seq := 1; seq <= tc.rounds; seq++ {
		binary.BigEndian.PutUint64(body, uint64(time.Now().UnixNano()))
		_ = env.bwp.Broadcast(context.Background(), &Proto{Version: 1, Operation: 1, Sequence: int32(seq), Body: body})
		time.Sleep(interval)
	}
	liveSessions := env.bwp.GetSessionCount()
	rep := client.wait(t, env, 30*time.Second)
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	res := finishPulse(env, rep, uint64(fast*tc.rounds), before, after, tc.rounds*fast)
	res.sessions = liveSessions
	if liveSessions != tc.conns {
		t.Logf("slow case sessions = %d, want %d", liveSessions, tc.conns)
	}
	return res
}

func waitSessions(t *testing.T, bwp *BlazeWavePulse, n int) {
	t.Helper()
	deadline := time.Now().Add(30*time.Second + time.Duration(n/1000)*time.Second)
	for bwp.GetSessionCount() < n && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if got := bwp.GetSessionCount(); got != n {
		t.Fatalf("sessions=%d want %d", got, n)
	}
}

// liveSnapshot samples the server while every client is still connected;
// finishPulse runs after clients report and start closing. LOAD_HEAPPROFILE
// names a file for the live heap profile.
func liveSnapshot() (goroutines int, heapInuse, stackInuse uint64, rss int) {
	goroutines = runtime.NumGoroutine()
	runtime.GC()
	debug.FreeOSMemory()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if path := os.Getenv("LOAD_HEAPPROFILE"); path != "" {
		if f, err := os.Create(path); err == nil {
			_ = pprof.Lookup("heap").WriteTo(f, 0)
			_ = f.Close()
		}
	}
	return goroutines, m.HeapInuse, m.StackInuse, rssKB()
}

func finishPulse(env *pulseEnv, rep pulseReport, want uint64, before, after runtime.MemStats, messages int) loadResult {
	stats := env.bwp.Stats()
	liveG := runtime.NumGoroutine()
	runtime.GC()
	debug.FreeOSMemory()
	liveRSS := rssKB()
	var heap runtime.MemStats
	runtime.ReadMemStats(&heap)
	alloc := uint64(0)
	if messages > 0 {
		alloc = (after.TotalAlloc - before.TotalAlloc) / uint64(messages)
	}
	p50, p99, max := time.Duration(rep.P50Ns), time.Duration(rep.P99Ns), time.Duration(rep.MaxNs)
	var p999 time.Duration
	if len(rep.Samples) > 0 {
		p50, p99, max = percentileDurations(rep.Samples)
		p999 = percentileAt(rep.Samples, 999, 1000)
	}
	k, each := loadClientLayout()
	res := loadResult{
		received:        rep.Received,
		want:            want,
		p50:             p50,
		p99:             p99,
		max:             max,
		p999:            p999,
		allocPerMsg:     alloc,
		heapAlloc:       heap.HeapAlloc,
		heapInuse:       heap.HeapInuse,
		goroutines:      liveG,
		rssKB:           liveRSS,
		ringFull:        stats.RingFull,
		ringGrow:        stats.RingGrow,
		writeErrors:     stats.WriteErrors,
		writeStalled:    stats.WriteStalled,
		sessions:        rep.sessions,
		poolNews:        bufPoolNews(),
		clientProcs:     k,
		clientProcsEach: each,
	}
	timing := snapshotOutboundTiming()
	res.queueP99 = timing.QueueP99
	res.writeP99 = timing.WriteP99
	res.serverP99 = timing.TotalP99
	return res
}

type pulseProc struct {
	cmd    *exec.Cmd
	stdout *bufio.Reader
}

type pulseClients struct {
	procs []*pulseProc
}

func loadClientLayout() (k, each int) {
	k = envInt("LOAD_CLIENTS", 1)
	if k < 1 {
		k = 1
	}
	each = loadClientBudget / k
	if each < 1 {
		each = 1
	}
	return k, each
}

func splitCounts(n, k int) []int {
	if k > n {
		k = n
	}
	if k < 1 {
		k = 1
	}
	out := make([]int, k)
	base := n / k
	rem := n % k
	for i := 0; i < k; i++ {
		out[i] = base
		if i < rem {
			out[i]++
		}
	}
	return out
}

var pulseUnixPath string

// loadTargetHosts lists local addresses on separate interfaces. Client
// process i dials and binds hosts[i%n], spreading kernel receive work across
// interfaces instead of the single lo0 path.
func loadTargetHosts() []string {
	var hosts []string
	for _, h := range strings.Split(os.Getenv("LOAD_TARGET_HOSTS"), ",") {
		if h = strings.TrimSpace(h); h != "" {
			hosts = append(hosts, h)
		}
	}
	return hosts
}

func loadDialOptions() *blazewave.DialOptions {
	if path := os.Getenv("LOAD_UNIX_PATH"); path != "" {
		var d net.Dialer
		return &blazewave.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return d.DialContext(ctx, "unix", path)
			},
		}}}
	}
	if host := os.Getenv("LOAD_BIND_HOST"); host != "" {
		d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(host)}}
		return &blazewave.DialOptions{HTTPClient: &http.Client{Transport: &http.Transport{
			DialContext: d.DialContext,
		}}}
	}
	return nil
}

func startPulseClients(t *testing.T, url string, n, slow, expect int) *pulseClients {
	t.Helper()
	k, each := loadClientLayout()
	if pulseUnixPath != "" {
		url = "ws://unix/"
	}
	hosts := loadTargetHosts()
	var port string
	if len(hosts) > 0 {
		_, port, _ = net.SplitHostPort(strings.TrimSuffix(strings.TrimPrefix(url, "ws://"), "/"))
		if k < len(hosts) {
			t.Logf("LOAD_CLIENTS=%d < %d target hosts; only the first %d are used", k, len(hosts), k)
		}
	}
	counts := splitCounts(n, k)
	if slow > 0 && counts[len(counts)-1] < slow {
		t.Fatalf("last client process has %d conns, slow=%d", counts[len(counts)-1], slow)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	clients := &pulseClients{procs: make([]*pulseProc, 0, len(counts))}
	for i, count := range counts {
		procSlow := 0
		if i == len(counts)-1 {
			procSlow = slow
		}
		procURL, bindHost := url, ""
		if len(hosts) > 0 {
			bindHost = hosts[i%len(hosts)]
			procURL = "ws://" + net.JoinHostPort(bindHost, port) + "/"
		}
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(),
			"PULSE_LOAD_CLIENT=1",
			"LOAD_URL="+procURL,
			"LOAD_BIND_HOST="+bindHost,
			"LOAD_N="+strconv.Itoa(count),
			"LOAD_SLOW="+strconv.Itoa(procSlow),
			"LOAD_EXPECT="+strconv.Itoa(expect),
			"GOMAXPROCS="+strconv.Itoa(each),
			"LOAD_UNIX_PATH="+pulseUnixPath,
		)
		cmd.Stderr = os.Stderr
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		reader := bufio.NewReader(stdout)
		line, err := reader.ReadString('\n')
		if err != nil {
			t.Fatalf("client ready: %v", err)
		}
		if !strings.HasPrefix(line, "READY ") {
			t.Fatalf("client ready line = %q", line)
		}
		clients.procs = append(clients.procs, &pulseProc{cmd: cmd, stdout: reader})
	}
	return clients
}

func (c *pulseClients) wait(t *testing.T, env *pulseEnv, d time.Duration) pulseReport {
	t.Helper()
	sessions := env.bwp.GetSessionCount()
	type one struct {
		rep pulseReport
		err error
	}
	done := make(chan one, len(c.procs))
	for _, proc := range c.procs {
		go func(proc *pulseProc) {
			line, err := proc.stdout.ReadString('\n')
			var rep pulseReport
			if err != nil {
				done <- one{err: err}
				return
			}
			if err := json.Unmarshal([]byte(line), &rep); err != nil {
				rep.Error = fmt.Sprintf("%v: %s", err, line)
			}
			done <- one{rep: rep}
		}(proc)
	}
	deadline := time.After(d)
	var merged pulseReport
	got := 0
	for got < len(c.procs) {
		select {
		case item := <-done:
			if item.err != nil {
				merged.Error = item.err.Error()
			}
			if item.rep.Error != "" {
				merged.Error = item.rep.Error
				t.Logf("client: %s", item.rep.Error)
			}
			merged.Received += item.rep.Received
			merged.Samples = append(merged.Samples, item.rep.Samples...)
			got++
		case <-deadline:
			dumpPulseTimeout(env)
			for _, proc := range c.procs {
				if proc.cmd.Process != nil {
					_ = proc.cmd.Process.Signal(syscall.SIGTERM)
				}
			}
			time.Sleep(500 * time.Millisecond)
			for _, proc := range c.procs {
				if proc.cmd.Process != nil {
					_ = proc.cmd.Process.Kill()
				}
			}
			t.Fatalf("client timed out")
			return pulseReport{}
		}
	}
	if len(merged.Samples) > 0 {
		p50, p99, max := percentileDurations(merged.Samples)
		merged.P50Ns, merged.P99Ns, merged.MaxNs = int64(p50), int64(p99), int64(max)
	}
	merged.sessions = sessions
	return merged
}

func (c *pulseClients) stop() {
	for _, proc := range c.procs {
		if proc.cmd.Process != nil {
			_ = proc.cmd.Process.Kill()
			_ = proc.cmd.Wait()
		}
	}
}

func runPulseLoadClient() int {
	url := os.Getenv("LOAD_URL")
	n := envInt("LOAD_N", 0)
	slow := envInt("LOAD_SLOW", 0)
	expect := envInt("LOAD_EXPECT", 0)
	if url == "" || n <= 0 {
		fmt.Fprintf(os.Stderr, "missing LOAD_URL or LOAD_N\n")
		return 2
	}
	every := envInt("LOAD_SAMPLE_EVERY", 1)
	ctx, cancel := context.WithTimeout(context.Background(), envDuration("LOAD_CLIENT_TIMEOUT", 90*time.Second))
	defer cancel()

	var received atomic.Uint64
	perConn := make([]atomic.Uint64, n)
	dump := func(reason string) {
		min, max, full := uint64(^uint64(0)), uint64(0), 0
		fast := n - slow
		for i := 0; i < fast; i++ {
			got := perConn[i].Load()
			if got < min {
				min = got
			}
			if got > max {
				max = got
			}
			if expect > 0 && int(got) >= expect {
				full++
			}
		}
		if fast == 0 {
			min = 0
		}
		fmt.Fprintf(os.Stderr, "client dump reason=%s received=%d min=%d max=%d full=%d/%d expect=%d\n",
			reason, received.Load(), min, max, full, fast, expect)
		if expect > 0 && full < fast {
			shown := 0
			for i := 0; i < fast && shown < 10; i++ {
				if got := perConn[i].Load(); int(got) < expect {
					fmt.Fprintf(os.Stderr, "client short conn=%d got=%d\n", i, got)
					shown++
				}
			}
			if p := pprof.Lookup("goroutine"); p != nil {
				_ = p.WriteTo(os.Stderr, 1)
			}
		}
	}
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	go func() {
		select {
		case <-sigCh:
			dump("signal")
			os.Exit(1)
		case <-ctx.Done():
			dump("deadline")
		}
	}()

	clients := make([]*blazewave.Conn, n)
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	// Keep LOAD_CLIENTS x this under the listen backlog (somaxconn, 128 on macOS).
	sem := make(chan struct{}, envInt("LOAD_DIAL_CONCURRENCY", 64))
	dialOpts := loadDialOptions()
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			dialURL := url
			if i >= n-slow {
				dialURL += "?slow=1"
			}
			conn, _, err := blazewave.Dial(ctx, dialURL, dialOpts)
			if err != nil {
				errCh <- err
				return
			}
			clients[i] = conn
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		fmt.Fprintf(os.Stderr, "dial: %v\n", err)
		return 1
	}
	fmt.Printf("READY %d\n", n)
	stopProfile := func() {}
	if path := os.Getenv("LOAD_CLIENT_CPUPROFILE"); path != "" {
		if f, err := os.Create(fmt.Sprintf("%s.%d", path, os.Getpid())); err == nil {
			if pprof.StartCPUProfile(f) == nil {
				stopProfile = func() { pprof.StopCPUProfile(); _ = f.Close() }
			}
		}
	}

	fast := n - slow
	parts := make([][]int64, fast)
	var readWg sync.WaitGroup
	for i := 0; i < fast; i++ {
		readWg.Add(1)
		go func(i int) {
			defer readWg.Done()
			// blazewave arms context.AfterFunc on every frame read; sharing one
			// cancellable parent across all readers serializes them on its mutex.
			connCtx, connCancel := context.WithCancel(ctx)
			defer connCancel()
			parts[i] = readPulseStamps(connCtx, clients[i], expect, every, &received, &perConn[i])
		}(i)
	}
	readWg.Wait()
	stopProfile()
	samples := flattenSamples(parts)
	p50, p99, max := percentileNs(parts)
	_ = json.NewEncoder(os.Stdout).Encode(pulseReport{
		Received: received.Load(), P50Ns: p50, P99Ns: p99, MaxNs: max, Samples: samples,
	})
	for _, c := range clients {
		if c != nil {
			_ = c.Close(blazewave.StatusNormalClosure, "")
		}
	}
	return 0
}

// readPulseStamps reads expect messages and keeps every every-th latency sample.
func readPulseStamps(ctx context.Context, conn *blazewave.Conn, expect, every int, got *atomic.Uint64, per *atomic.Uint64) []int64 {
	if every < 1 {
		every = 1
	}
	out := make([]int64, 0, expect/every+1)
	for n := 0; n < expect; {
		_, payload, err := conn.Read(ctx)
		if err != nil {
			return out
		}
		var msg Proto
		if err := msg.ReadBinary(payload); err != nil || len(msg.Body) < 8 {
			continue
		}
		if n%every == 0 {
			sent := int64(binary.BigEndian.Uint64(msg.Body[:8]))
			out = append(out, time.Now().UnixNano()-sent)
		}
		n++
		got.Add(1)
		per.Add(1)
	}
	return out
}

func flattenSamples(parts [][]int64) []int64 {
	n := 0
	for _, p := range parts {
		n += len(p)
	}
	all := make([]int64, 0, n)
	for _, p := range parts {
		all = append(all, p...)
	}
	return all
}

func percentileNs(parts [][]int64) (p50, p99, max int64) {
	all := flattenSamples(parts)
	if len(all) == 0 {
		return 0, 0, 0
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	n := len(all)
	return all[(n-1)*50/100], all[(n-1)*99/100], all[n-1]
}

func percentileDurations(samples []int64) (p50, p99, max time.Duration) {
	if len(samples) == 0 {
		return 0, 0, 0
	}
	all := append([]int64(nil), samples...)
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	n := len(all)
	return time.Duration(all[(n-1)*50/100]), time.Duration(all[(n-1)*99/100]), time.Duration(all[n-1])
}

func durationPercentiles(samples []time.Duration) (p50, p99, max time.Duration) {
	if len(samples) == 0 {
		return 0, 0, 0
	}
	all := append([]time.Duration(nil), samples...)
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	n := len(all)
	return all[(n-1)*50/100], all[(n-1)*99/100], all[n-1]
}

func percentileAt(samples []int64, num, den int) time.Duration {
	if len(samples) == 0 {
		return 0
	}
	all := append([]int64(nil), samples...)
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	return time.Duration(all[(len(all)-1)*num/den])
}

func envDuration(key string, fallback time.Duration) time.Duration {
	d, err := time.ParseDuration(os.Getenv(key))
	if err != nil {
		return fallback
	}
	return d
}

// processCPU is user plus system time of this process only; client
// processes are children and are not counted.
func processCPU() time.Duration {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

func openFDs() int {
	for _, dir := range []string{"/proc/self/fd", "/dev/fd"} {
		if ents, err := os.ReadDir(dir); err == nil {
			return len(ents)
		}
	}
	return -1
}

func envInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

func rssKB() int {
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

func waitTimeWait(t *testing.T) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		n := timeWaitCount()
		t.Logf("time_wait=%d", n)
		if n < 3000 {
			return
		}
		time.Sleep(2 * time.Second)
	}
	t.Logf("time_wait still high after cooldown")
}

func timeWaitCount() int {
	if runtime.GOOS == "linux" {
		out, err := exec.Command("ss", "-Htan", "state", "time-wait").Output()
		if err != nil {
			return 0
		}
		return strings.Count(string(out), "\n")
	}
	out, err := exec.Command("netstat", "-an", "-p", "tcp").Output()
	if err != nil {
		return 0
	}
	n := 0
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "TIME_WAIT") {
			n++
		}
	}
	return n
}
