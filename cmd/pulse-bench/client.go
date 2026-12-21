//go:build load

package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	blazewavepulse "github.com/heyehang/blazewave-pulse/v2"
	"github.com/heyehang/blazewave/v2"
)

type clientReport struct {
	Conns    int     `json:"conns"`
	Received uint64  `json:"received"`
	Samples  []int64 `json:"samples"`
	OffsetNs int64   `json:"offset_ns"`
	RTTNs    int64   `json:"rtt_ns"`
	Error    string  `json:"error,omitempty"`
}

// runClient dials conns connections, prints "READY n", reads expect messages
// on each and prints one JSON clientReport. Latency is receive time minus the
// server's send stamp; with -ctl the local clock is corrected by the offset
// measured against the server.
func runClient(args []string) error {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	url := fs.String("url", "ws://127.0.0.1:8080/", "server WebSocket URL")
	ctl := fs.String("ctl", "", "server control URL for clock offset, empty assumes one clock")
	conns := fs.Int("conns", 100, "connections")
	expect := fs.Int("expect", 0, "messages to read per connection")
	every := fs.Int("sample-every", 1, "keep every n-th latency sample")
	procs := fs.Int("procs", 0, "GOMAXPROCS, 0 keeps the default")
	timeout := fs.Duration("timeout", 5*time.Minute, "overall deadline")
	dialers := fs.Int("dialers", 64, "concurrent dials")
	_ = fs.Parse(args)
	if *procs > 0 {
		runtime.GOMAXPROCS(*procs)
	}
	if *every < 1 {
		*every = 1
	}
	rep := clientReport{Conns: *conns}
	if *ctl != "" {
		offset, rtt, err := clockOffset(*ctl)
		if err != nil {
			return fmt.Errorf("clock offset: %w", err)
		}
		rep.OffsetNs, rep.RTTNs = offset, rtt
	}

	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	// A signal ends reading early; the partial report is still printed.
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	interrupted := make(chan struct{})
	go func() {
		select {
		case <-sigCh:
			close(interrupted)
			cancel()
		case <-ctx.Done():
		}
	}()
	cs := make([]*blazewave.Conn, *conns)
	var firstErr atomic.Value
	var wg sync.WaitGroup
	sem := make(chan struct{}, *dialers)
	for i := range cs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			c, _, err := blazewave.Dial(ctx, *url, nil)
			if err != nil {
				firstErr.CompareAndSwap(nil, err)
				return
			}
			cs[i] = c
		}(i)
	}
	wg.Wait()
	if err, _ := firstErr.Load().(error); err != nil {
		fmt.Printf("ERROR dial: %v\n", err)
		return err
	}
	fmt.Printf("READY %d\n", *conns)

	var received atomic.Uint64
	parts := make([][]int64, *conns)
	for i, c := range cs {
		wg.Add(1)
		go func(i int, c *blazewave.Conn) {
			defer wg.Done()
			parts[i] = readStamps(ctx, c, *expect, *every, rep.OffsetNs, &received)
		}(i, c)
	}
	wg.Wait()
	rep.Received = received.Load()
	for _, p := range parts {
		rep.Samples = append(rep.Samples, p...)
	}
	select {
	case <-interrupted:
		rep.Error = "interrupted before all messages arrived"
	default:
		if ctx.Err() != nil {
			rep.Error = "deadline before all messages arrived"
		}
	}
	err := json.NewEncoder(os.Stdout).Encode(rep)
	for _, c := range cs {
		_ = c.Close(blazewave.StatusNormalClosure, "")
	}
	return err
}

func readStamps(ctx context.Context, c *blazewave.Conn, expect, every int, offset int64, got *atomic.Uint64) []int64 {
	out := make([]int64, 0, expect/every+1)
	for n := 0; n < expect; {
		_, payload, err := c.Read(ctx)
		if err != nil {
			return out
		}
		var msg blazewavepulse.Proto
		if err := msg.ReadBinary(payload); err != nil || len(msg.Body) < 8 {
			continue
		}
		if n%every == 0 {
			sent := int64(binary.BigEndian.Uint64(msg.Body[:8]))
			out = append(out, time.Now().UnixNano()+offset-sent)
		}
		n++
		got.Add(1)
	}
	return out
}

// clockOffset estimates server clock minus local clock from the round trip
// with the smallest RTT; the error is bounded by half that RTT.
func clockOffset(ctl string) (offset, rtt int64, err error) {
	client := &http.Client{Timeout: 5 * time.Second}
	best := int64(-1)
	for i := 0; i < 36; i++ {
		t0 := time.Now().UnixNano()
		resp, err := client.Get(ctl + "/time")
		if err != nil {
			return 0, 0, err
		}
		var body struct {
			NowNs int64 `json:"now_ns"`
		}
		err = json.NewDecoder(resp.Body).Decode(&body)
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		t1 := time.Now().UnixNano()
		if err != nil {
			return 0, 0, err
		}
		if i < 4 {
			continue // warm up the connection
		}
		if d := t1 - t0; best < 0 || d < best {
			best = d
			offset = body.NowNs - (t0+t1)/2
		}
	}
	return offset, best, nil
}

type churnReport struct {
	Dials     uint64 `json:"dials"`
	OK        uint64 `json:"ok"`
	DialErrs  uint64 `json:"dial_errors"`
	Graceful  uint64 `json:"graceful"`
	Abrupt    uint64 `json:"abrupt"`
	DialP50Ns int64  `json:"dial_p50_ns"`
	DialP99Ns int64  `json:"dial_p99_ns"`
}

// runChurn opens rate connections per second for seconds; each reads for
// hold, then even ones send a close frame and odd ones drop TCP.
func runChurn(args []string) error {
	fs := flag.NewFlagSet("churn", flag.ExitOnError)
	url := fs.String("url", "ws://127.0.0.1:8080/", "server WebSocket URL")
	rate := fs.Int("rate", 200, "connections per second")
	seconds := fs.Int("seconds", 20, "duration")
	hold := fs.Duration("hold", 500*time.Millisecond, "connection lifetime")
	procs := fs.Int("procs", 2, "GOMAXPROCS")
	_ = fs.Parse(args)
	runtime.GOMAXPROCS(*procs)
	if *rate <= 0 || *seconds <= 0 {
		return fmt.Errorf("rate and seconds must be positive")
	}
	var rep churnReport
	var mu sync.Mutex
	var dialNs []int64
	var wg sync.WaitGroup
	ticker := time.NewTicker(time.Second / time.Duration(*rate))
	for i := 0; i < *rate**seconds; i++ {
		<-ticker.C
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			atomic.AddUint64(&rep.Dials, 1)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			start := time.Now()
			c, _, err := blazewave.Dial(ctx, *url, nil)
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
					if _, _, err := c.Read(context.Background()); err != nil {
						return
					}
				}
			}()
			time.Sleep(*hold)
			if i%2 == 0 {
				_ = c.Close(blazewave.StatusNormalClosure, "")
				atomic.AddUint64(&rep.Graceful, 1)
			} else {
				_ = c.CloseNow()
				atomic.AddUint64(&rep.Abrupt, 1)
			}
			<-done
		}(i)
	}
	ticker.Stop()
	wg.Wait()
	sortInt64(dialNs)
	rep.DialP50Ns, rep.DialP99Ns = int64(at(dialNs, 50, 100)), int64(at(dialNs, 99, 100))
	return json.NewEncoder(os.Stdout).Encode(rep)
}
