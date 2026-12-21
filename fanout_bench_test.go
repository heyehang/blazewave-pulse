package blazewavepulse

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"testing"
)

type benchMockConn struct{}

func (m *benchMockConn) WriteMessage(ctx context.Context, messageType int, header []byte, body []byte) error {
	return nil
}

func (m *benchMockConn) WriteFrame(ctx context.Context, frame []byte) error {
	return nil
}

func (m *benchMockConn) WriteFrames(ctx context.Context, frames [][]byte) error {
	return nil
}

func (m *benchMockConn) Close() error { return nil }

func (m *benchMockConn) RemoteAddr() string { return "127.0.0.1:8080" }

func (m *benchMockConn) LocalAddr() string { return "127.0.0.1:9090" }

func BenchmarkBroadcastFanout(b *testing.B) {
	sessionCounts := []int{32, 256}
	payloadSizes := []int{64, 4096}
	for _, sessions := range sessionCounts {
		for _, size := range payloadSizes {
			b.Run(fmt.Sprintf("sessions_%d/payload_%d", sessions, size), func(b *testing.B) {
				config := DefaultConfig()
				config.SessionConfig.RingConfig.RingSize = 1024
				config.SessionConfig.WriteLoopSleepDuration = 0
				bwp := NewBlazeWavePulse(config)
				req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
				payload := bytes.Repeat([]byte("a"), size)
				for i := 0; i < sessions; i++ {
					session := newSessionWithConfig(&benchMockConn{}, req, nil, nil, config.SessionConfig, bwp.stats, bwp.engine)
					bwp.manager.Put(session.key, session)
				}
				proto := &Proto{Version: 1, Operation: 1, Sequence: 1, Body: payload}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					for {
						err := bwp.Broadcast(context.Background(), proto)
						if err == nil {
							break
						}
						if !errors.Is(err, ErrRingFull) {
							b.Fatal(err)
						}
						runtime.Gosched()
					}
				}
				b.StopTimer()
				bwp.Stop()
			})
		}
	}
}

func BenchmarkBroadcastEnqueue(b *testing.B) {
	for _, sessions := range []int{1000, 10000} {
		b.Run(fmt.Sprintf("sessions_%d", sessions), func(b *testing.B) {
			config := DefaultConfig()
			config.SessionConfig.RingConfig.RingSize = 1024
			bwp := NewBlazeWavePulse(config)
			req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
			payload := bytes.Repeat([]byte("a"), 64)
			for i := 0; i < sessions; i++ {
				session := newSessionWithConfig(&benchMockConn{}, req, nil, nil, config.SessionConfig, bwp.stats, bwp.engine)
				bwp.manager.Put(session.key, session)
			}
			proto := &Proto{Version: 1, Operation: 1, Sequence: 1, Body: payload}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for {
					err := bwp.Broadcast(context.Background(), proto)
					if err == nil {
						break
					}
					if !errors.Is(err, ErrRingFull) {
						b.Fatal(err)
					}
					runtime.Gosched()
				}
			}
			b.StopTimer()
			bwp.Stop()
		})
	}
}

func BenchmarkBroadcastTag(b *testing.B) {
	cases := []struct {
		name     string
		sessions int
		hits     int
	}{
		{name: "sessions_10000_hits_100", sessions: 10000, hits: 100},
		{name: "sessions_100_hits_100", sessions: 100, hits: 100},
		{name: "sessions_10000_hits_10000", sessions: 10000, hits: 10000},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			config := DefaultConfig()
			config.SessionConfig.RingConfig.RingSize = 1024
			bwp := NewBlazeWavePulse(config)
			req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
			payload := bytes.Repeat([]byte("a"), 64)
			for i := 0; i < tc.sessions; i++ {
				var tags map[string]struct{}
				if i < tc.hits {
					tags = map[string]struct{}{"hit": {}}
				}
				session := newSessionWithConfig(&benchMockConn{}, req, tags, nil, config.SessionConfig, bwp.stats, bwp.engine)
				bwp.manager.Put(session.key, session)
			}
			proto := &Proto{Version: 1, Operation: 1, Sequence: 1, Body: payload}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for {
					err := bwp.BroadcastToSessionTags(context.Background(), proto, "hit")
					if err == nil {
						break
					}
					if !errors.Is(err, ErrRingFull) {
						b.Fatal(err)
					}
					runtime.Gosched()
				}
			}
			b.StopTimer()
			bwp.Stop()
		})
	}
}

func BenchmarkSendBinary(b *testing.B) {
	config := DefaultConfig()
	config.SessionConfig.RingConfig.RingSize = 1024
	bwp := NewBlazeWavePulse(config)
	req, _ := http.NewRequest(http.MethodGet, "/ws", nil)
	session := newSessionWithConfig(&benchMockConn{}, req, nil, nil, config.SessionConfig, bwp.stats, bwp.engine)
	payload := bytes.Repeat([]byte("a"), 64)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for {
			err := session.SendBinary(context.Background(), 1, 1, int32(i), payload)
			if err == nil {
				break
			}
			if !errors.Is(err, ErrRingFull) {
				b.Fatal(err)
			}
			runtime.Gosched()
		}
	}
	b.StopTimer()
	session.Close()
	bwp.Stop()
}
