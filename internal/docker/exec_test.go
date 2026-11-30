package docker

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zaptest/observer"
)

func streamFrame(stream byte, data []byte) []byte {
	header := make([]byte, 8, len(data)+8)
	header[0] = stream
	binary.BigEndian.PutUint32(header[4:], uint32(len(data)))
	return append(header, data...)
}

func hijackExec(t *testing.T, writer http.ResponseWriter, request *http.Request, output []byte) {
	t.Helper()
	_, _ = io.Copy(io.Discard, request.Body)
	connection, buffer, err := writer.(http.Hijacker).Hijack()
	if err != nil {
		t.Error(err)
		return
	}
	defer connection.Close()
	_, _ = buffer.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\nContent-Type: application/vnd.docker.raw-stream\r\n\r\n")
	_, _ = buffer.Write(output)
	_ = buffer.Flush()
}

func TestExecArgvAndStopAfterNonzero(t *testing.T) {
	var created atomic.Int32
	var inspected atomic.Int32
	commands := make(chan []string, 2)
	expected := []string{"nginx", "-t", "literal ; $HOME"}
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/v1.52/containers/target/exec":
			created.Add(1)
			var options struct {
				User         string
				Cmd          []string
				Tty          bool
				AttachStdout bool
				AttachStderr bool
			}
			if err := json.NewDecoder(request.Body).Decode(&options); err != nil {
				t.Error(err)
			}
			if options.User != "33:44" || options.Tty || !options.AttachStdout || !options.AttachStderr {
				t.Errorf("exec options %+v", options)
			}
			commands <- options.Cmd
			_, _ = writer.Write([]byte(`{"Id":"exec-1"}`))
		case "/v1.52/exec/exec-1/start":
			hijackExec(t, writer, request, append(streamFrame(1, []byte("stdout\nlast")), streamFrame(2, []byte("stderr tail"))...))
		case "/v1.52/exec/exec-1/json":
			if inspected.Add(1) == 1 {
				_, _ = writer.Write([]byte(`{"Running":true}`))
			} else {
				_, _ = writer.Write([]byte(`{"Running":false,"ExitCode":7}`))
			}
		default:
			t.Errorf("unexpected route %s", request.URL.Path)
			writer.WriteHeader(http.StatusBadRequest)
		}
	})
	core, logs := observer.New(zap.DebugLevel)
	adapter.logger = zap.New(core)
	err := adapter.Exec(context.Background(), "target", "33:44", [][]string{expected, {"must-not-run"}})
	if err == nil || !strings.Contains(err.Error(), "status 7") || created.Load() != 1 || inspected.Load() != 2 {
		t.Fatalf("exec error %v, creates %d, inspects %d", err, created.Load(), inspected.Load())
	}
	if actual := <-commands; !reflect.DeepEqual(actual, expected) {
		t.Fatalf("argv changed: %q", actual)
	}
	var output strings.Builder
	for _, entry := range logs.All() {
		output.WriteString(entry.Message)
		output.WriteString(fmt.Sprint(entry.ContextMap()))
	}
	for _, expected := range []string{"stdout", "last", "stderr tail"} {
		if !strings.Contains(output.String(), expected) {
			t.Errorf("missing flushed output %q in %q", expected, output.String())
		}
	}
}

func TestExecSuccessfulSequence(t *testing.T) {
	var creates atomic.Int32
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		switch {
		case strings.HasSuffix(request.URL.Path, "/exec"):
			creates.Add(1)
			_, _ = writer.Write([]byte(`{"Id":"exec"}`))
		case strings.HasSuffix(request.URL.Path, "/start"):
			hijackExec(t, writer, request, nil)
		case strings.HasSuffix(request.URL.Path, "/json"):
			_, _ = writer.Write([]byte(`{"Running":false,"ExitCode":0}`))
		default:
			t.Errorf("unexpected route %s", request.URL.Path)
		}
	})
	if err := adapter.Exec(context.Background(), "target", "", [][]string{{"one"}, {"two"}}); err != nil || creates.Load() != 2 {
		t.Fatalf("sequence creates %d: %v", creates.Load(), err)
	}
}

func TestExecValidatesAllCommandsBeforeStarting(t *testing.T) {
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		t.Error("invalid command list made remote request")
	})
	for _, commands := range [][][]string{{{"valid"}, {}}, {{""}}} {
		if err := adapter.Exec(context.Background(), "target", "", commands); err == nil {
			t.Fatal("accepted empty command")
		}
	}
}

func TestExecDeadlineClosesHijackedConnection(t *testing.T) {
	closed := make(chan struct{})
	adapter := mockClient(t, func(writer http.ResponseWriter, request *http.Request) {
		if strings.HasSuffix(request.URL.Path, "/exec") {
			_, _ = writer.Write([]byte(`{"Id":"exec"}`))
			return
		}
		_, _ = io.Copy(io.Discard, request.Body)
		connection, buffer, err := writer.(http.Hijacker).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer connection.Close()
		_, _ = buffer.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		_ = buffer.Flush()
		_, _ = io.Copy(io.Discard, connection)
		close(closed)
	})
	adapter.execTimeout = 100 * time.Millisecond
	if err := adapter.Exec(context.Background(), "target", "", [][]string{{"long-running"}}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline: %v", err)
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("hijacked socket remained open")
	}
}

func TestExecOutputCapsAndDrainsBothStreams(t *testing.T) {
	data := bytes.Repeat([]byte("x"), maxLogBytes*5)
	reader := bytes.NewReader(append(streamFrame(1, data), streamFrame(2, data)...))
	var stdout, stderr bytes.Buffer
	err := copyExecOutput(reader, &boundedLogWriter{writer: &stdout}, &boundedLogWriter{writer: &stderr})
	if err != nil || reader.Len() != 0 || stdout.Len() != maxLogBytes || stderr.Len() != maxLogBytes {
		t.Fatalf("draining error %v, remaining %d, output %d/%d", err, reader.Len(), stdout.Len(), stderr.Len())
	}
}

func TestExecRejectsMalformedFrames(t *testing.T) {
	padding := streamFrame(1, nil)
	padding[2] = 1
	for _, data := range [][]byte{
		{1, 0},
		streamFrame(1, []byte("long"))[:10],
		streamFrame(0, nil),
		streamFrame(4, nil),
		streamFrame(3, []byte("daemon failure")),
		padding,
	} {
		if err := copyExecOutput(bytes.NewReader(data), io.Discard, io.Discard); err == nil {
			t.Fatalf("accepted frame %v", data)
		}
	}
}
