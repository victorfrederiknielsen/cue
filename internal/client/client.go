// Package client talks to the daemon over the control socket.
package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/paths"
)

// Client is a control API client.
type Client struct {
	http  *http.Client
	token string
}

// ErrNoDaemon means the control socket does not answer.
var ErrNoDaemon = errors.New("the cue daemon is not running; start it with: cue daemon install (or run: cue daemon)")

// New returns a client for the control socket.
func New() (*Client, error) {
	b, err := os.ReadFile(paths.ClientToken())
	if err != nil {
		return nil, ErrNoDaemon
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, "unix", paths.ControlSocket())
	}}
	return &Client{http: &http.Client{Transport: tr}, token: strings.TrimSpace(string(b))}, nil
}

func (c *Client) do(method, path string, in, out any, timeout time.Duration) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, method, "http://cue"+path, body)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		var ne *net.OpError
		if errors.As(err, &ne) {
			return ErrNoDaemon
		}
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error != "" {
			return errors.New(e.Error)
		}
		return fmt.Errorf("%s: %s", resp.Status, strings.TrimSpace(string(raw)))
	}
	if out != nil {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (c *Client) Get(path string, out any) error { return c.do("GET", path, nil, out, 30*time.Second) }

func (c *Client) Post(path string, in, out any) error {
	return c.do("POST", path, in, out, 10*time.Minute)
}

// Events calls fn for every change event until fn returns false or the stream ends.
func (c *Client) Events(ctx context.Context, fn func(string) bool) error {
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://cue/events", nil)
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrNoDaemon
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		line := sc.Text()
		if strings.HasPrefix(line, "data: ") {
			if !fn(strings.TrimPrefix(line, "data: ")) {
				return nil
			}
		}
	}
	return sc.Err()
}
