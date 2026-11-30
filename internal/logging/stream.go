package logging

import (
	"io"
	"strings"
	"sync"

	"go.uber.org/zap"
)

const maxStreamBytes = 64 << 10

func NewLineWriter(logger *zap.Logger, stream string) io.WriteCloser {
	if logger == nil {
		logger = zap.NewNop()
	}
	enabled, limit := true, 4096
	if configured, ok := logger.Core().(interface{ lineOptions() (bool, int) }); ok {
		enabled, limit = configured.lineOptions()
	}
	patterns := streamPatterns(nil)
	if configured, ok := logger.Core().(interface{ streamPatterns() *prefixNode }); ok {
		patterns = configured.streamPatterns()
	}
	return &lineWriter{logger: logger.With(zap.String("stream", stream)), enabled: enabled, limit: limit,
		filter: streamRedactor{root: patterns}}
}

type lineWriter struct {
	mutex     sync.Mutex
	logger    *zap.Logger
	enabled   bool
	limit     int
	buffer    []byte
	truncated bool
	logged    int
	closed    bool
	filter    streamRedactor
}

func (writer *lineWriter) Write(data []byte) (int, error) {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if writer.closed {
		return 0, io.ErrClosedPipe
	}
	size := len(data)
	if !writer.enabled || writer.logged >= maxStreamBytes {
		return size, nil
	}
	for _, character := range data {
		writer.filter.write(character, writer.emit)
	}
	return size, nil
}

func (writer *lineWriter) Close() error {
	writer.mutex.Lock()
	defer writer.mutex.Unlock()
	if !writer.closed {
		writer.filter.close(writer.emit)
		writer.flush()
		writer.closed = true
	}
	return nil
}

func (writer *lineWriter) emit(character byte) {
	if character == '\n' {
		writer.flush()
	} else if len(writer.buffer) < writer.limit && len(writer.buffer)+writer.logged < maxStreamBytes {
		writer.buffer = append(writer.buffer, character)
	} else {
		writer.truncated = true
	}
}

func (writer *lineWriter) flush() {
	if writer.enabled && writer.logged < maxStreamBytes && (len(writer.buffer) != 0 || writer.truncated) {
		writer.logger.Info(strings.TrimSuffix(string(writer.buffer), "\r"), zap.Bool("truncated", writer.truncated))
		writer.logged += max(256, len(writer.buffer))
	}
	writer.buffer = writer.buffer[:0]
	writer.truncated = false
}
