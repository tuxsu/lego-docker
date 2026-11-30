package docker

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/moby/moby/client"
	"go.uber.org/zap"
	"lego-manager/internal/logging"
)

const maxLogBytes = 64 << 10

func (c *Client) Exec(ctx context.Context, id, user string, commands [][]string) error {
	for _, command := range commands {
		if len(command) == 0 || command[0] == "" {
			return fmt.Errorf("exec command must contain an executable")
		}
	}
	ctx, cancel := context.WithTimeout(ctx, c.execTimeout)
	defer cancel()
	for index, command := range commands {
		if err := c.execCommand(ctx, id, user, index, command); err != nil {
			return fmt.Errorf("container %s command %d: %w", id, index, err)
		}
	}
	return nil
}

func (c *Client) execCommand(ctx context.Context, id, user string, index int, command []string) error {
	createCtx, cancelCreate := context.WithTimeout(ctx, c.apiTimeout)
	created, err := c.api.ExecCreate(createCtx, id, client.ExecCreateOptions{
		User: user, Cmd: command, AttachStdout: true, AttachStderr: true,
	})
	cancelCreate()
	if err != nil {
		return fmt.Errorf("create exec: %w", err)
	}
	attachCtx, cancelAttach := context.WithCancel(ctx)
	defer cancelAttach()
	handshake := time.AfterFunc(c.apiTimeout, cancelAttach)
	attached, err := c.api.ExecAttach(attachCtx, created.ID, client.ExecAttachOptions{})
	handshake.Stop()
	if err != nil {
		return fmt.Errorf("attach exec: %w", err)
	}
	defer attached.Close()
	stopClose := context.AfterFunc(attachCtx, attached.Close)
	defer stopClose()
	logger := c.logger.With(zap.String("container", id), zap.Int("command", index))
	stdout := logging.NewLineWriter(logger, "stdout")
	stderr := logging.NewLineWriter(logger, "stderr")
	copyErr := copyExecOutput(attached.Reader, &boundedLogWriter{writer: stdout}, &boundedLogWriter{writer: stderr})
	closeErr := errors.Join(stdout.Close(), stderr.Close())
	if attachCtx.Err() != nil {
		return attachCtx.Err()
	}
	if copyErr != nil || closeErr != nil {
		return fmt.Errorf("read exec output: %w", errors.Join(copyErr, closeErr))
	}
	for {
		inspectCtx, cancelInspect := context.WithTimeout(ctx, c.apiTimeout)
		result, err := c.api.ExecInspect(inspectCtx, created.ID, client.ExecInspectOptions{})
		cancelInspect()
		if err != nil {
			return fmt.Errorf("inspect exec: %w", err)
		}
		if !result.Running {
			if result.ExitCode != 0 {
				return fmt.Errorf("exec exited with status %d", result.ExitCode)
			}
			return nil
		}
		timer := time.NewTimer(50 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

type boundedLogWriter struct {
	writer  io.Writer
	written int
}

func (writer *boundedLogWriter) Write(data []byte) (int, error) {
	size := len(data)
	if remaining := maxLogBytes - writer.written; remaining > 0 {
		if len(data) > remaining {
			data = data[:remaining]
		}
		written, err := writer.writer.Write(data)
		writer.written += written
		if err != nil {
			return written, err
		}
		if written != len(data) {
			return written, io.ErrShortWrite
		}
	}
	return size, nil
}

func copyExecOutput(reader io.Reader, stdout, stderr io.Writer) error {
	var header [8]byte
	for {
		if _, err := io.ReadFull(reader, header[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return fmt.Errorf("read exec frame header: %w", err)
		}
		if header[1] != 0 || header[2] != 0 || header[3] != 0 || header[0] < 1 || header[0] > 3 {
			return fmt.Errorf("invalid exec frame header")
		}
		size := int64(binary.BigEndian.Uint32(header[4:]))
		if header[0] == 3 {
			message, err := io.ReadAll(io.LimitReader(reader, min(size, 4096)))
			if err != nil {
				return fmt.Errorf("read daemon exec error: %w", err)
			}
			return fmt.Errorf("daemon exec error: %s", message)
		}
		writer := stdout
		if header[0] == 2 {
			writer = stderr
		}
		if _, err := io.CopyN(writer, reader, size); err != nil {
			return fmt.Errorf("read exec frame body: %w", err)
		}
	}
}
