package daemon

import (
	"bytes"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/config"
)

// syncBuffer is a log target that the notification goroutine and the test both use.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// fakeSend replaces sendFn and returns the channel of the notifications it receives.
func fakeSend(t *testing.T, result error) chan string {
	t.Helper()
	got := make(chan string, 10)
	old := sendFn
	sendFn = func(title, body string) error {
		got <- title + "|" + body
		return result
	}
	t.Cleanup(func() { sendFn = old })
	return got
}

func TestNotifyLogsBeforeDeduplication(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "")
	got := fakeSend(t, nil)
	d := testDaemon(t, config.Config{})
	buf := &syncBuffer{}
	d.Log = log.New(buf, "", 0)
	d.notify("cue-test-dedup", "the harness fails")
	d.notify("cue-test-dedup", "the harness fails")
	select {
	case <-got:
	case <-time.After(5 * time.Second):
		t.Fatal("no notification")
	}
	time.Sleep(100 * time.Millisecond)
	if len(got) != 0 {
		t.Fatalf("the second call sent %d more notifications", len(got))
	}
	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("log lines = %q, want 2", lines)
	}
	want := alertPrefix + "cue-test-dedup: the harness fails"
	for _, l := range lines {
		if l != want {
			t.Errorf("log line = %q, want %q", l, want)
		}
	}
}

func TestNotifyLogsWhenNotifyIsOff(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "1")
	got := fakeSend(t, nil)
	d := testDaemon(t, config.Config{})
	buf := &syncBuffer{}
	d.Log = log.New(buf, "", 0)
	d.notify("cue-test-off", "body")
	time.Sleep(100 * time.Millisecond)
	if len(got) != 0 {
		t.Fatal("CUE_NO_NOTIFY did not stop the notification")
	}
	if !strings.Contains(buf.String(), alertPrefix+"cue-test-off: body") {
		t.Fatalf("log = %q", buf.String())
	}
}

func TestNotifyLogsAFailedNotification(t *testing.T) {
	t.Setenv("CUE_NO_NOTIFY", "")
	fakeSend(t, errors.New("no display"))
	d := testDaemon(t, config.Config{})
	buf := &syncBuffer{}
	d.Log = log.New(buf, "", 0)
	d.notify("cue-test-fail", "body")
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(buf.String(), "notification failed: no display") {
		if time.Now().After(deadline) {
			t.Fatalf("log = %q", buf.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if strings.Contains(l, "notification failed") && strings.HasPrefix(l, "<4>") {
			t.Errorf("the failure line has a priority prefix: %q", l)
		}
	}
}
