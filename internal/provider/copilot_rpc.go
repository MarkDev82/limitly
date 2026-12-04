package provider

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/MarkDev82/limitly/internal/proc"
)

const maxCopilotFrame = 8 << 20

type copilotRPCError struct {
	Code    int
	Message string
}

func (e *copilotRPCError) Error() string {
	return fmt.Sprintf("copilot rpc (%d): %s", e.Code, e.Message)
}

func readCopilotFrame(br *bufio.Reader) ([]byte, error) {
	contentLen := -1
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if contentLen >= 0 {
				break
			}
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), "content-length") {
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err != nil || n < 0 || n > maxCopilotFrame {
				return nil, fmt.Errorf("invalid Content-Length %q", v)
			}
			contentLen = n
		}
	}
	if contentLen < 0 {
		return nil, errors.New("missing Content-Length header")
	}
	body := make([]byte, contentLen)
	if _, err := io.ReadFull(br, body); err != nil {
		return nil, err
	}
	return body, nil
}

func writeCopilotFrame(w io.Writer, body []byte) error {
	hdr := fmt.Sprintf("Content-Length: %d\r\n\r\n", len(body))
	msg := make([]byte, len(hdr)+len(body))
	copy(msg, hdr)
	copy(msg[len(hdr):], body)
	_, err := w.Write(msg)
	return err
}

type copilotClient struct {
	p      *proc.Proc
	frames chan []byte
	nextID int64
}

func newCopilotClient(p *proc.Proc) *copilotClient {
	c := &copilotClient{p: p, frames: make(chan []byte, 16)}
	go func() {
		defer close(c.frames)
		br := bufio.NewReaderSize(p.Stdout, 1<<20)
		for {
			body, err := readCopilotFrame(br)
			if err != nil {
				return
			}
			c.frames <- body
		}
	}()
	return c
}

func (c *copilotClient) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	c.nextID++
	id := c.nextID
	req := struct {
		JSONRPC string `json:"jsonrpc"`
		ID      int64  `json:"id"`
		Method  string `json:"method"`
		Params  any    `json:"params"`
	}{JSONRPC: "2.0", ID: id, Method: method, Params: params}
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	if err := writeCopilotFrame(c.p.Stdin, body); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, proc.ErrTimeout
			}
			return nil, ctx.Err()
		case frame, ok := <-c.frames:
			if !ok {
				return nil, fmt.Errorf("copilot closed early: %s", shorten(c.p.Stderr(), 120))
			}
			var env rpcEnvelope
			if json.Unmarshal(frame, &env) != nil || env.Method != "" || env.ID == nil || *env.ID != id {
				continue
			}
			if env.Error != nil {
				return nil, &copilotRPCError{Code: env.Error.Code, Message: env.Error.Message}
			}
			return env.Result, nil
		}
	}
}

func copilotQuota(ctx context.Context, bin, home string) (copilotQuotaProjection, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()

	p, err := proc.Start(proc.Cmd{
		Name: bin,
		Args: []string{"--headless", "--stdio", "--no-auto-update", "--log-level", "none"},
		Dir:  workDir(),
		Env:  []string{"COPILOT_HOME=" + home, "COPILOT_RUN_APP=1", "NO_COLOR=1"},
	})
	if err != nil {
		return copilotQuotaProjection{}, err
	}
	defer p.Close()

	c := newCopilotClient(p)

	if raw, err := c.call(ctx, "account.getCurrentAuth", nil); err == nil {
		var auth struct {
			AuthInfo *struct {
				Type string `json:"type"`
			} `json:"authInfo"`
		}
		if err := json.Unmarshal(raw, &auth); err != nil {
			return copilotQuotaProjection{}, err
		}
		if auth.AuthInfo == nil || auth.AuthInfo.Type == "" {
			return copilotQuotaProjection{}, errCopilotLoggedOut
		}
	} else if !isCopilotRPCError(err) {
		return copilotQuotaProjection{}, err
	}

	raw, err := c.call(ctx, "session.create", map[string]any{
		"configDir":             home,
		"enableConfigDiscovery": false,
		"availableTools":        []string{},
	})
	if err == nil {
		var created struct {
			SessionID string `json:"sessionId"`
		}
		if err := json.Unmarshal(raw, &created); err != nil {
			return copilotQuotaProjection{}, err
		}
		if created.SessionID == "" {
			return copilotQuotaProjection{}, errors.New("session.create returned no sessionId")
		}
		raw, err = c.call(ctx, "session.quota.refresh", map[string]any{"sessionId": created.SessionID})
		if err == nil {
			var proj copilotQuotaProjection
			if err := json.Unmarshal(raw, &proj); err != nil {
				return copilotQuotaProjection{}, err
			}
			return proj, nil
		}
	}
	if !isCopilotRPCError(err) {
		return copilotQuotaProjection{}, err
	}

	raw, err = c.call(ctx, "account.getQuota", map[string]any{})
	if err != nil {
		var rpcErr *copilotRPCError
		if errors.As(err, &rpcErr) && strings.Contains(strings.ToLower(rpcErr.Message), "not authenticated") {
			return copilotQuotaProjection{}, errCopilotLoggedOut
		}
		return copilotQuotaProjection{}, err
	}
	var proj copilotQuotaProjection
	if err := json.Unmarshal(raw, &proj); err != nil {
		return copilotQuotaProjection{}, err
	}
	return proj, nil
}

func isCopilotRPCError(err error) bool {
	var rpcErr *copilotRPCError
	return errors.As(err, &rpcErr)
}
