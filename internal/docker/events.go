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

func (c *Client) Watch(ctx context.Context, onEvent func(), reconnectInterval ...time.Duration) error {
	if onEvent == nil {
		return fmt.Errorf("Docker event callback is required")
	}
	base := 500 * time.Millisecond
	if len(reconnectInterval) > 1 || len(reconnectInterval) == 1 && reconnectInterval[0] <= 0 {
		return fmt.Errorf("one positive Docker reconnect interval is required")
	}
	if len(reconnectInterval) == 1 {
		base = reconnectInterval[0]
	}
	ceiling := max(base, 30*time.Second)
	backoff := base
	type eventKey struct {
		container string
		action    events.Action
		at        int64
	}
	var recent [256]eventKey
	seen := make(map[eventKey]struct{}, len(recent))
	next := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		streamCtx, cancelStream := context.WithCancel(ctx)
		handshake := time.AfterFunc(c.apiTimeout, cancelStream)
		result := c.api.Events(streamCtx, client.EventsListOptions{Filters: client.Filters{}.
			Add("type", "container").Add("event", "start", "restart", "die", "destroy")})
		handshake.Stop()
		if streamCtx.Err() == nil {
			onEvent()
			messages, failures := result.Messages, result.Err
		readLoop:
			for {
				select {
				case <-streamCtx.Done():
					break readLoop
				case message, open := <-messages:
					if !open {
						break readLoop
					}
					if relevantEvent(message) {
						backoff = base
						if message.Actor.ID != "" && message.TimeNano != 0 {
							key := eventKey{message.Actor.ID, message.Action, message.TimeNano}
							if _, duplicate := seen[key]; duplicate {
								continue
							}
							delete(seen, recent[next])
							recent[next] = key
							seen[key] = struct{}{}
							next = (next + 1) % len(recent)
						}
						onEvent()
					}
				case <-failures:
					break readLoop
				}
			}
		}
		cancelStream()
		for range result.Err {
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		delay := jitterBackoff(backoff)
		c.logger.Warn("Docker event stream disconnected", zap.String("operation", "deploy"),
			zap.String("status", "disconnected"), zap.Duration("retry_delay", delay))
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
		backoff += min(backoff, ceiling-backoff)
	}
}
