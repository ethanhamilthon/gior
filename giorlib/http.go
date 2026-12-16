package giorlib

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

func request(ctx context.Context, p provider, path string, payload any) (io.ReadCloser, error) {
	var data []byte
	var err error
	method := "GET"
	if payload != nil {
		method = "POST"
		data, err = json.Marshal(payload)
		if err != nil {
			return nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, p.URL+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.Protocol == "messages" {
		req.Header.Set("anthropic-version", "2023-06-01")
	}
	if key := p.Key; key != "" {
		if p.Protocol == "messages" {
			req.Header.Set("x-api-key", key)
		} else {
			req.Header.Set("Authorization", "Bearer "+key)
		}
	}
	for k, v := range p.Headers {
		req.Header.Set(k, v)
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 {
		defer resp.Body.Close()
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		err := fmt.Errorf("%s: %s", resp.Status, msg)
		switch resp.StatusCode {
		case 408, 429, 500, 502, 503, 504:
			return nil, transient{err, retryAfter(resp.Header.Get("Retry-After"), time.Now())}
		}
		return nil, err
	}
	return resp.Body, nil
}
func models(ctx context.Context, p provider) ([]string, error) {
	var ids []string
	for id := range p.Models {
		ids = append(ids, id)
	}
	var err error
	if p.Discover == nil || *p.Discover {
		var remote []string
		remote, err = discover(ctx, p)
		ids = append(ids, remote...)
	}
	slices.Sort(ids)
	return slices.Compact(ids), err
}
func discover(ctx context.Context, p provider) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	b, err := request(ctx, p, "/models", nil)
	if err != nil {
		return nil, err
	}
	defer b.Close()
	var page struct{ Data []struct{ ID string } }
	if err = json.NewDecoder(b).Decode(&page); err != nil {
		return nil, err
	}
	var ids []string
	for _, m := range page.Data {
		ids = append(ids, m.ID)
	}

	return ids, nil
}
func generate(ctx context.Context, p provider, i Info, system, tool string, h []Record, emit func(string, string)) (Record, Usage, error) {
	return sendStream(ctx, p, payload(p.Protocol, i, system, h, tool), emit)
}
func streamAttempt(ctx context.Context, p provider, body object, emit func(string, string)) (Record, Usage, error) {
	path := map[string]string{"chat": "/chat/completions", "messages": "/messages", "responses": "/responses"}[p.Protocol]
	if path == "" {
		return Record{}, Usage{}, errors.New("unsupported provider protocol")
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	const idle = 3 * time.Minute
	timeout := time.AfterFunc(idle, func() { cancel(transient{error: errors.New("provider stream idle for 3m")}) })
	defer timeout.Stop()
	b, err := request(ctx, p, path, body)
	if err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return Record{}, Usage{}, cause
		}
		return Record{}, Usage{}, err
	}
	defer b.Close()
	s := stream{calls: map[int]*Call{}, emit: emit, record: Record{Role: "assistant", Source: p.Protocol}}
	scan := bufio.NewScanner(b)
	scan.Buffer(nil, 32<<20)
	var pending strings.Builder
	consume := func(data string) error {
		var v object
		if err := json.Unmarshal([]byte(data), &v); err != nil {
			return fmt.Errorf("invalid stream data: %w", err)
		}
		if body["tools"] == nil && unexpectedCall(v) {
			return errUnexpectedCall
		}
		return s.consume(v)
	}
	for scan.Scan() {
		timeout.Reset(idle)
		line := strings.TrimSpace(scan.Text())
		if line == "" {
			if pending.Len() > 0 {
				if err = consume(pending.String()); err != nil {
					return Record{}, Usage{}, err
				}
				pending.Reset()
			}
			continue
		}
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			if !strings.HasPrefix(line, "{") {
				continue
			}
			data = line
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			s.done = true
			break
		}
		if data == "" {
			continue
		}
		if pending.Len() > 0 {
			pending.WriteByte('\n')
		}
		pending.WriteString(data)
		if pending.Len() > 32<<20 {
			return Record{}, Usage{}, errors.New("oversized stream event")
		}
		if json.Valid([]byte(pending.String())) {
			if err = consume(pending.String()); err != nil {
				return Record{}, Usage{}, err
			}
			pending.Reset()
			if s.done && p.Protocol != "chat" {
				break
			}
		}
	}
	if cause := context.Cause(ctx); cause != nil {
		return Record{}, Usage{}, cause
	}
	if pending.Len() > 0 {
		return Record{}, Usage{}, transient{error: errors.New("truncated stream event")}
	}
	if err = scan.Err(); err != nil {
		return Record{}, Usage{}, err
	}
	if !s.done {
		return Record{}, Usage{}, transient{error: errors.New("stream ended before completion")}
	}
	var indexes []int
	for k := range s.calls {
		indexes = append(indexes, k)
	}
	sort.Ints(indexes)
	for _, k := range indexes {
		c := s.calls[k]
		var args struct{ Code *string }
		if c.ID == "" || json.Unmarshal([]byte(c.Arguments), &args) != nil || args.Code == nil {
			return Record{}, Usage{}, errors.New("incomplete tool call")
		}
		s.record.Calls = append(s.record.Calls, *c)
	}
	s.record.Text = s.text.String()
	return s.record, s.usage, nil
}
func retryAfter(value string, now time.Time) time.Duration {
	if seconds, err := strconv.ParseUint(value, 10, 32); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, date.Sub(now))
	}
	return 0
}
