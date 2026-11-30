package docker

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestWatchEventsAndReconnect(t *testing.T) {
	var connections atomic.Int32
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1.52/events" {
			t.Errorf("unexpected event route %s", request.URL.Path)
		}
		var filters map[string]map[string]bool
		if err := json.Unmarshal([]byte(request.URL.Query().Get("filters")), &filters); err != nil {
			t.Error(err)
		}
		if !filters["type"]["container"] || len(filters["event"]) != 4 {
			t.Errorf("event filters %v", filters)
		}
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		if connections.Add(1) == 1 {
			for _, message := range []string{
				`{"Type":"network","Action":"destroy"}`,
				`{"Type":"container","Action":"create"}`,
				`{"Type":"container","Action":"start"}`,
				`{"Type":"container","Action":"restart"}`,
				`{"Type":"container","Action":"die"}`,
				`{"Type":"container","Action":"destroy"}`,
			} {
				_, _ = writer.Write([]byte(message + "\n"))
				writer.(http.Flusher).Flush()
			}
			return
		}
		<-request.Context().Done()
	})
	hints := 0
	err := adapter.Watch(ctx, func() {
		hints++
		if hints == 6 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || hints != 6 || connections.Load() != 2 {
		t.Fatalf("watch %v, hints %d, connections %d", err, hints, connections.Load())
	}
}

func TestWatchCancellationInterruptsBackoff(t *testing.T) {
	var attempts atomic.Int32
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		attempts.Add(1)
		writer.WriteHeader(http.StatusServiceUnavailable)
	})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	hints := 0
	err := adapter.Watch(ctx, func() { hints++ })
	if !errors.Is(err, context.DeadlineExceeded) || attempts.Load() != 1 || time.Since(started) > time.Second {
		t.Fatalf("backoff cancellation: %v, attempts %d", err, attempts.Load())
	}
	if hints > 1 {
		t.Fatalf("HTTP failure produced %d rescan hints", hints)
	}
}

func TestWatchHandshakeTimeout(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		<-request.Context().Done()
	})
	adapter.apiTimeout = 30 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Millisecond)
	defer cancel()
	if err := adapter.Watch(ctx, func() { t.Error("timed out handshake produced hint") }); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("watch handshake: %v", err)
	}
}

func TestWatchRequiresCallback(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		t.Error("nil callback made remote request")
	})
	if err := adapter.Watch(context.Background(), nil); err == nil {
		t.Fatal("accepted nil callback")
	}
}

func TestBackoffJitterIsBounded(t *testing.T) {
	for _, backoff := range []time.Duration{500 * time.Millisecond, time.Second, 30 * time.Second} {
		for range 100 {
			if delay := jitterBackoff(backoff); delay < backoff/2 || delay > backoff {
				t.Fatalf("delay %v outside [%v, %v]", delay, backoff/2, backoff)
			}
		}
	}
}

func TestWatchDeduplicatesRepeatedEvents(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		writer.WriteHeader(http.StatusOK)
		writer.(http.Flusher).Flush()
		for range 200 {
			_, _ = writer.Write([]byte("{\"Type\":\"container\",\"Action\":\"restart\",\"Actor\":{\"ID\":\"web\"},\"timeNano\":123}\n"))
		}
		_, _ = writer.Write([]byte("{\"Type\":\"container\",\"Action\":\"restart\",\"Actor\":{\"ID\":\"web\"},\"timeNano\":124}\n"))
		writer.(http.Flusher).Flush()
		<-request.Context().Done()
	})
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	hints := 0
	if err := adapter.Watch(ctx, func() { hints++ }); !errors.Is(err, context.DeadlineExceeded) || hints != 3 {
		t.Fatalf("duplicate events produced %d hints: %v", hints, err)
	}
}

func TestWatchUsesConfiguredExponentialReconnectInterval(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	attempts := make(chan time.Time, 3)
	var connections atomic.Int32
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		attempts <- time.Now()
		writer.WriteHeader(http.StatusServiceUnavailable)
		if connections.Add(1) == 3 {
			cancel()
		}
	})
	err := adapter.Watch(ctx, func() {}, 200*time.Millisecond)
	if !errors.Is(err, context.Canceled) || connections.Load() != 3 {
		t.Fatalf("configured reconnect: %v, attempts=%d", err, connections.Load())
	}
	first, second, third := <-attempts, <-attempts, <-attempts
	if second.Sub(first) < 100*time.Millisecond || third.Sub(second) < 200*time.Millisecond {
		t.Fatalf("reconnect interval did not back off: %v then %v", second.Sub(first), third.Sub(second))
	}
}
