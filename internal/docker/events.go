package docker

import (
	"context"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"
	"go.uber.org/zap"
)

func relevantEvent(message events.Message) bool {
	if message.Type != events.ContainerEventType {
		return false
	}
	switch message.Action {
	case events.ActionStart, events.ActionRestart, events.ActionDie, events.ActionDestroy:
		return true
	default:
		return false
	}
}

func jitterBackoff(backoff time.Duration) time.Duration {
	return backoff/2 + time.Duration(rand.Int64N(int64(backoff/2)+1))
}

func (c *Client) Watch(ctx context.Context, onEvent func()) error {
	if onEvent == nil {
		return fmt.Errorf("Docker event callback is required")
	}
	backoff := 500 * time.Millisecond
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		streamCtx, cancelStream := context.WithCancel(ctx)
		handshake := time.AfterFunc(c.apiTimeout, cancelStream)
		result := c.api.Events(streamCtx, client.EventsListOptions{Filters: client.Filters{}.
			Add("type", "container").Add("event", "start", "restart", "die", "destroy")})
		handshake.Stop()
		var streamErr error
		if streamCtx.Err() == nil {
			onEvent()
			messages, failures := result.Messages, result.Err
		readLoop:
			for {
				select {
				case <-streamCtx.Done():
					streamErr = streamCtx.Err()
					break readLoop
				case message, open := <-messages:
					if !open {
						break readLoop
					}
					if relevantEvent(message) {
						backoff = 500 * time.Millisecond
						onEvent()
					}
				case streamErr = <-failures:
					break readLoop
				}
			}
		} else {
			streamErr = streamCtx.Err()
		}
		cancelStream()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		c.logger.Warn("Docker event stream disconnected", zap.Error(streamErr))
		timer := time.NewTimer(jitterBackoff(backoff))
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff = min(backoff*2, 30*time.Second)
	}
}
