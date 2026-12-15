package giorlib

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"syscall"
	"time"
)

type transient struct {
	error
	delay time.Duration
}

func retryable(err error, temporary *transient) bool {
	var n net.Error
	return errors.As(err, temporary) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) || errors.Is(err, syscall.ECONNRESET) || (errors.As(err, &n) && n.Timeout())
}
func providerFailure(v object) error {
	detail := v["error"]
	if detail == nil {
		detail = v
	}
	err := fmt.Errorf("provider: %s", encoded(detail))
	for _, item := range []object{v, obj(v["error"]), obj(obj(v["response"])["error"])} {
		for _, field := range []string{"code", "type"} {
			switch item[field] {
			case "request_timeout", "server_error":
				return transient{error: err}
			}
		}
	}
	return err
}
func sendStream(ctx context.Context, p provider, body object, emit func(string, string)) (Record, Usage, error) {
	return retryStream(ctx, p, body, emit, time.After)
}
func retryStream(ctx context.Context, p provider, body object, emit func(string, string), after func(time.Duration) <-chan time.Time) (Record, Usage, error) {
	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return Record{}, Usage{}, ctx.Err()
		}
		r, u, err := streamAttempt(ctx, p, body, emit)
		if ctx.Err() != nil {
			emit("stream.reset", "")
			return Record{}, Usage{}, ctx.Err()
		}
		if err == nil {
			return r, u, nil
		}
		emit("stream.reset", "")
		var temporary transient
		if attempt == 3 || !retryable(err, &temporary) {
			return Record{}, Usage{}, err
		}
		emit("stream.retry", fmt.Sprintf("%d/3", attempt+1))
		base := time.Second << attempt
		select {
		case <-ctx.Done():
			return Record{}, Usage{}, ctx.Err()
		case <-after(max(temporary.delay, base) + rand.N(base/4)):
		}
	}
}
