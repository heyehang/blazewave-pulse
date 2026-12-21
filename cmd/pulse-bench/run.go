//go:build load

package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const rowHeader = "case conns rate payload recv/want p50 p99 p999 max serverP99 drainP50 drainP90 drainMax drains cpuPct cpuUsPerMsg rssMB heapInuseMB goroutines writeErrors ringFull offsetMaxUs rttMaxUs"

type runConfig struct {
	ctl, url    string
	conns       int
	clients     int
	clientProcs int
	seconds     int
	payload     int
	every       int
	remotes     []string
	churnRate   int
	churnHold   time.Duration
	slo         time.Duration
	cooldown    time.Duration
	label       string
	out         string
	serverProcs int
	clockSync   bool
}

type benchRow struct {
	Label       string       `json:"label"`
	Time        string       `json:"time"`
	Conns       int          `json:"conns"`
	Clients     int          `json:"clients"`
	Rate        int          `json:"rate"`
	Payload     int          `json:"payload"`
	Received    uint64       `json:"received"`
	Want        uint64       `json:"want"`
	P50Ns       int64        `json:"p50_ns"`
	P99Ns       int64        `json:"p99_ns"`
	P999Ns      int64        `json:"p999_ns"`
	MaxNs       int64        `json:"max_ns"`
	CPUPct      float64      `json:"cpu_pct"`
	CPUUsPerMsg float64      `json:"cpu_us_per_msg"`
	OffsetMaxUs float64      `json:"offset_max_us"`
	RTTMaxUs    float64      `json:"rtt_max_us"`
	Server      runResult    `json:"server"`
	Churn       *churnReport `json:"churn,omitempty"`
	Knee        string       `json:"knee,omitempty"`
	ClientError string       `json:"client_error,omitempty"`
}

type remoteList []string

func (r *remoteList) String() string     { return strings.Join(*r, ";") }
func (r *remoteList) Set(v string) error { *r = append(*r, v); return nil }

// runCoordinator runs one fixed-rate broadcast per rate in -rates, stopping
// at the first knee, and prints a baseline row for each.
func runCoordinator(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	var cfg runConfig
	var remotes remoteList
	fs.StringVar(&cfg.ctl, "ctl", "http://127.0.0.1:8081", "server control URL")
	fs.StringVar(&cfg.url, "url", "ws://127.0.0.1:8080/", "server WebSocket URL; a comma-separated list spreads client processes round-robin, e.g. across 127.0.0.1-8 to get past the per-destination port limit")
	fs.IntVar(&cfg.conns, "conns", 1024, "total connections")
	fs.IntVar(&cfg.clients, "clients", 2, "client processes")
	fs.IntVar(&cfg.clientProcs, "client-procs", 2, "GOMAXPROCS per client process")
	rates := fs.String("rates", "20", "comma-separated broadcast rates per second, ramped in order")
	fs.IntVar(&cfg.seconds, "seconds", 5, "seconds per rate")
	fs.IntVar(&cfg.payload, "payload", 64, "payload bytes, at least 8")
	fs.IntVar(&cfg.every, "sample-every", 1, "keep every n-th latency sample")
	fs.Var(&remotes, "remote", "command prefix that runs pulse-bench on a client host, e.g. \"ssh -T host2 /usr/local/bin/pulse-bench\"; repeat for more hosts, clients are spread round-robin")
	fs.IntVar(&cfg.churnRate, "churn-rate", 0, "connections per second opened and closed during each run, 0 disables")
	fs.DurationVar(&cfg.churnHold, "churn-hold", 500*time.Millisecond, "lifetime of each churn connection")
	fs.DurationVar(&cfg.slo, "slo", 50*time.Millisecond, "arrival p99 target used by the knee rule")
	fs.DurationVar(&cfg.cooldown, "cooldown", 5*time.Second, "pause between rates")
	fs.StringVar(&cfg.label, "label", "", "label stored with each row")
	fs.StringVar(&cfg.out, "out", "", "append rows as JSON lines to this file")
	confirm := fs.Int("confirm", 1, "extra runs at a rate that hit the knee; the ramp stops only if every run hits it (loss stops at once)")
	clockSync := fs.String("clock-sync", "auto", "correct client clocks against the server: auto (only with -remote), on, off")
	_ = fs.Parse(args)
	cfg.remotes = remotes
	switch *clockSync {
	case "on":
		cfg.clockSync = true
	case "off":
	default:
		cfg.clockSync = len(remotes) > 0
	}

	var st serverStats
	if err := getJSON(cfg.ctl+"/stats", &st); err != nil {
		return fmt.Errorf("server stats: %w", err)
	}
	cfg.serverProcs = st.GOMAXPROCS
	fmt.Printf("run server_gomaxprocs=%d conns=%d clients=%d client_procs=%d remotes=%d clock_sync=%v seconds=%d payload=%d churn_rate=%d slo=%s\n",
		cfg.serverProcs, cfg.conns, cfg.clients, cfg.clientProcs, len(cfg.remotes), cfg.clockSync, cfg.seconds, cfg.payload, cfg.churnRate, cfg.slo)
	fmt.Println(rowHeader)
	first := true
	for _, rate := range parseInts(*rates) {
		knee := ""
		for attempt := 0; attempt <= *confirm; attempt++ {
			if !first {
				time.Sleep(cfg.cooldown)
			}
			first = false
			row, err := runOnce(cfg, rate)
			if err != nil {
				return fmt.Errorf("rate %d: %w", rate, err)
			}
			printRow(row)
			if cfg.out != "" {
				if err := appendJSONL(cfg.out, row); err != nil {
					return err
				}
			}
			knee = row.Knee
			if knee == "" || knee == "loss" {
				break
			}
			if attempt < *confirm {
				fmt.Printf("knee_candidate rate=%d reason=%s, running again to confirm\n", rate, knee)
			}
		}
		if knee != "" {
			fmt.Printf("knee conns=%d rate=%d msgs_per_s=%d reason=%s\n", cfg.conns, rate, cfg.conns*rate, knee)
			break
		}
	}
	return nil
}

type worker struct {
	cmd   *exec.Cmd
	lines chan lineResult
}

func startWorker(prefix string, args []string) (*worker, error) {
	var cmd *exec.Cmd
	if prefix == "" {
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		cmd = exec.Command(exe, args...)
	} else {
		quoted := make([]string, len(args))
		for i, a := range args {
			quoted[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
		cmd = exec.Command("sh", "-c", prefix+" "+strings.Join(quoted, " "))
	}
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	w := &worker{cmd: cmd, lines: make(chan lineResult, 4)}
	go func() {
		r := bufio.NewReaderSize(stdout, 1<<20)
		for {
			line, err := r.ReadString('\n')
			w.lines <- lineResult{line, err}
			if err != nil {
				return
			}
		}
	}()
	return w, nil
}

type lineResult struct {
	line string
	err  error
}

func (w *worker) kill() {
	if w.cmd.Process != nil {
		_ = w.cmd.Process.Kill()
		_ = w.cmd.Wait()
	}
}

func readLine(w *worker, d time.Duration) (string, error) {
	select {
	case got := <-w.lines:
		if got.err != nil {
			// Keep the error for later reads; the reader goroutine has exited.
			w.lines <- got
		}
		return got.line, got.err
	case <-time.After(d):
		return "", fmt.Errorf("no output within %s", d)
	}
}

func runOnce(cfg runConfig, rate int) (benchRow, error) {
	row := benchRow{Label: cfg.label, Time: time.Now().Format(time.RFC3339), Conns: cfg.conns, Rate: rate, Payload: cfg.payload}
	expect := rate * cfg.seconds
	counts := splitCounts(cfg.conns, cfg.clients)
	row.Clients = len(counts)
	var workers []*worker
	defer func() {
		for _, w := range workers {
			w.kill()
		}
	}()
	timeout := time.Duration(cfg.seconds)*time.Second + 5*time.Minute
	urls := strings.Split(cfg.url, ",")
	for i, n := range counts {
		prefix := ""
		if len(cfg.remotes) > 0 {
			prefix = cfg.remotes[i%len(cfg.remotes)]
		}
		args := []string{"client", "-url", urls[i%len(urls)],
			"-conns", strconv.Itoa(n), "-expect", strconv.Itoa(expect), "-sample-every", strconv.Itoa(cfg.every),
			"-procs", strconv.Itoa(cfg.clientProcs), "-timeout", timeout.String()}
		if cfg.clockSync {
			args = append(args, "-ctl", cfg.ctl)
		}
		w, err := startWorker(prefix, args)
		if err != nil {
			return row, err
		}
		workers = append(workers, w)
	}
	for i, w := range workers {
		line, err := readLine(w, 3*time.Minute)
		if err != nil || !strings.HasPrefix(line, "READY ") {
			return row, fmt.Errorf("client %d not ready: %q %v", i, strings.TrimSpace(line), err)
		}
	}
	if err := waitSessions(cfg.ctl, cfg.conns, time.Minute); err != nil {
		return row, err
	}

	var churn *worker
	if cfg.churnRate > 0 {
		prefix := ""
		if len(cfg.remotes) > 0 {
			prefix = cfg.remotes[0]
		}
		w, err := startWorker(prefix, []string{"churn", "-url", strings.Split(cfg.url, ",")[0], "-rate", strconv.Itoa(cfg.churnRate),
			"-seconds", strconv.Itoa(cfg.seconds), "-hold", cfg.churnHold.String()})
		if err != nil {
			return row, err
		}
		churn = w
		workers = append(workers, w)
	}

	client := &http.Client{Timeout: time.Duration(cfg.seconds)*time.Second + time.Minute}
	resp, err := client.Post(fmt.Sprintf("%s/run?rate=%d&seconds=%d&payload=%d", cfg.ctl, rate, cfg.seconds, cfg.payload), "text/plain", nil)
	if err != nil {
		return row, err
	}
	err = decodeResponse(resp, &row.Server)
	if err != nil {
		return row, fmt.Errorf("server run: %w", err)
	}

	var samples []int64
	wait := max(30*time.Second, 2*time.Duration(cfg.seconds)*time.Second)
	for i, w := range workers[:len(counts)] {
		line, err := readLine(w, wait)
		if err != nil {
			// Clients that fall behind are asked for what they have; the
			// run then counts as loss instead of aborting the ramp.
			_ = w.cmd.Process.Signal(syscall.SIGTERM)
			line, err = readLine(w, 15*time.Second)
			if err != nil {
				return row, fmt.Errorf("client %d report: %w", i, err)
			}
		}
		var rep clientReport
		if err := json.Unmarshal([]byte(line), &rep); err != nil {
			return row, fmt.Errorf("client %d report: %w", i, err)
		}
		row.Received += rep.Received
		samples = append(samples, rep.Samples...)
		if rep.Error != "" {
			row.ClientError = rep.Error
		}
		row.OffsetMaxUs = max(row.OffsetMaxUs, absUs(rep.OffsetNs))
		row.RTTMaxUs = max(row.RTTMaxUs, absUs(rep.RTTNs))
	}
	if churn != nil {
		line, err := readLine(churn, time.Minute)
		if err != nil {
			return row, fmt.Errorf("churn report: %w", err)
		}
		row.Churn = &churnReport{}
		if err := json.Unmarshal([]byte(line), row.Churn); err != nil {
			return row, fmt.Errorf("churn report: %w", err)
		}
	}

	row.Want = uint64(cfg.conns * expect)
	sortInt64(samples)
	row.P50Ns, row.P99Ns, row.P999Ns, row.MaxNs = int64(at(samples, 50, 100)), int64(at(samples, 99, 100)), int64(at(samples, 999, 1000)), int64(at(samples, 100, 100))
	if row.Server.WallNs > 0 {
		row.CPUPct = 100 * float64(row.Server.CPUNs) / float64(row.Server.WallNs)
	}
	if row.Received > 0 {
		row.CPUUsPerMsg = float64(row.Server.CPUNs) / 1e3 / float64(row.Received)
	}
	row.Knee = kneeReason(row, cfg.slo, cfg.serverProcs)
	return row, nil
}

// kneeReason mirrors TestBaselineRamp; client_bound marks a harness limit.
func kneeReason(r benchRow, slo time.Duration, procs int) string {
	period := time.Second / time.Duration(r.Rate)
	p99, serverP99 := time.Duration(r.P99Ns), time.Duration(r.Server.ServerP99Ns)
	switch {
	case r.Received < r.Want:
		return "loss"
	case time.Duration(r.Server.DrainP90Ns) > period:
		return "server_behind"
	case r.CPUPct > 90*float64(procs):
		return "cpu_saturated"
	case p99 > slo && serverP99 < slo/4 && r.CPUPct < 50*float64(procs):
		return "client_bound"
	case p99 > slo:
		return "slo"
	}
	return ""
}

func printRow(r benchRow) {
	d := func(ns int64) time.Duration { return time.Duration(ns) }
	fmt.Printf("%s %d %d %d %d/%d %s %s %s %s %s %s %s %s %d %.0f %.2f %.1f %.1f %d %d %d %.0f %.0f\n",
		fmt.Sprintf("bench_c%d_r%d_p%d", r.Conns, r.Rate, r.Payload), r.Conns, r.Rate, r.Payload, r.Received, r.Want,
		d(r.P50Ns), d(r.P99Ns), d(r.P999Ns), d(r.MaxNs), d(r.Server.ServerP99Ns),
		d(r.Server.DrainP50Ns), d(r.Server.DrainP90Ns), d(r.Server.DrainMaxNs), r.Server.Drains,
		r.CPUPct, r.CPUUsPerMsg, float64(r.Server.After.RSSKB)/1024, float64(r.Server.After.HeapInuse)/1e6,
		r.Server.After.Goroutines, r.Server.After.WriteErrors, r.Server.After.RingFull, r.OffsetMaxUs, r.RTTMaxUs)
	if r.Churn != nil {
		c := r.Churn
		fmt.Printf("churn dials=%d ok=%d dial_errors=%d graceful=%d abrupt=%d dial_p50=%s dial_p99=%s\n",
			c.Dials, c.OK, c.DialErrs, c.Graceful, c.Abrupt, d(c.DialP50Ns), d(c.DialP99Ns))
	}
	if r.ClientError != "" {
		fmt.Printf("client_error %s\n", r.ClientError)
	}
}

func waitSessions(ctl string, n int, d time.Duration) error {
	deadline := time.Now().Add(d)
	var st serverStats
	for time.Now().Before(deadline) {
		if err := getJSON(ctl+"/stats", &st); err == nil && st.Sessions >= n {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("server has %d sessions, want %d", st.Sessions, n)
}

func getJSON(url string, v any) error {
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Get(url)
	if err != nil {
		return err
	}
	return decodeResponse(resp, v)
}

func decodeResponse(resp *http.Response, v any) error {
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(v)
}

func appendJSONL(path string, v any) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewEncoder(f).Encode(v)
}

func absUs(ns int64) float64 {
	if ns < 0 {
		ns = -ns
	}
	return float64(ns) / 1e3
}
