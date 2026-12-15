package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// spec describes one service process.
type spec struct {
	name     string
	dir      string
	cmd      string
	args     []string
	env      []string
	critical bool          // the stack stops when it exits
	waitAPI  bool          // start only after the API answers /readyz
	note     string        // printed before starting
	ready    func() string // URL printed once running (optional)
}

// proc is a running service.
type proc struct {
	spec
	cmd  *exec.Cmd
	done chan struct{}
	err  error
}

var palette = []string{"36", "35", "33", "32", "34", "96", "95"}

var (
	colorOn bool
	outMu   sync.Mutex
)

func paint(code, s string) string {
	if !colorOn {
		return s
	}
	return "\x1b[" + code + "m" + s + "\x1b[0m"
}

func say(format string, a ...any) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Println(paint("1;36", "▶ ") + fmt.Sprintf(format, a...))
}

func warn(format string, a ...any) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Println(paint("1;33", "! ") + fmt.Sprintf(format, a...))
}

func fail(format string, a ...any) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Fprintln(os.Stderr, paint("1;31", "✗ ")+fmt.Sprintf(format, a...))
}

// pipe copies a stream line by line with a coloured service prefix.
func pipe(prefix string, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		outMu.Lock()
		fmt.Println(prefix + sc.Text())
		outMu.Unlock()
	}
}

func start(s spec, color string) (*proc, error) {
	c := exec.CommandContext(context.Background(), s.cmd, s.args...) //nolint:gosec // developer tool: fixed commands; stopped by stopAll
	c.Dir = s.dir
	c.Env = append(os.Environ(), s.env...)
	c.Stdin = nil
	setProcAttrs(c)
	stdout, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := c.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("%s: %w", s.name, err)
	}
	prefix := paint(color, fmt.Sprintf("%-8s│ ", s.name))
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); pipe(prefix, stdout) }()
	go func() { defer wg.Done(); pipe(prefix, stderr) }()
	p := &proc{spec: s, cmd: c, done: make(chan struct{})}
	go func() {
		wg.Wait() // drain output before reporting the exit
		p.err = c.Wait()
		close(p.done)
	}()
	return p, nil
}

// waitReady polls url until it answers 200 or ctx/timeout ends.
func waitReady(ctx context.Context, url string, timeout time.Duration, api *proc) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	for time.Now().Before(deadline) {
		if api != nil {
			select {
			case <-api.done:
				return errors.New("the API stopped while starting (see its log above)")
			default:
			}
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if res, err := client.Do(req); err == nil {
			_ = res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("%s did not answer within %s", url, timeout)
}

// supervise starts the services, waits for Ctrl+C or a critical exit, then
// stops every process tree.
func supervise(ctx context.Context, specs []spec) error {
	var running []*proc
	defer func() { stopAll(running) }()

	var api *proc
	for i, s := range specs {
		if s.waitAPI && api != nil {
			if err := waitReady(ctx, apiURL+"/readyz", 90*time.Second, api); err != nil {
				return err
			}
		}
		if s.note != "" {
			say("%s", s.note)
		}
		pr, err := start(s, palette[i%len(palette)])
		if err != nil {
			return err
		}
		running = append(running, pr)
		if s.name == "api" {
			api = pr
		}
	}
	if api != nil {
		if err := waitReady(ctx, apiURL+"/readyz", 90*time.Second, api); err != nil {
			return err
		}
	}
	printReady(specs)

	exited := make(chan *proc, len(running))
	for _, pr := range running {
		go func(pr *proc) { <-pr.done; exited <- pr }(pr)
	}
	for {
		select {
		case <-ctx.Done():
			say("stopping…")
			return nil
		case pr := <-exited:
			msg := "exited"
			if pr.err != nil {
				msg = pr.err.Error()
			}
			if pr.critical {
				return fmt.Errorf("%s stopped (%s) — stopping everything", pr.name, msg)
			}
			warn("%s stopped (%s); the rest keeps running", pr.name, msg)
		}
	}
}

func printReady(specs []spec) {
	var lines []string
	for _, s := range specs {
		if s.ready != nil {
			if u := s.ready(); u != "" {
				lines = append(lines, fmt.Sprintf("  %-9s %s", s.name, u))
			}
		}
	}
	if len(lines) == 0 {
		return
	}
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Println(paint("1;32", "\n✓ Mauzo POS is running") + " — Ctrl+C stops everything")
	fmt.Println(strings.Join(lines, "\n"))
	fmt.Println(paint("2", "  Demo login: company demo · owner@demo.local · ChangeMe123!") + "\n")
}

// stopAll stops every process tree: first an interrupt (Ctrl+C already
// reached console children on Windows), a short grace period for a clean
// shutdown, then a forced kill of whatever is left.
func stopAll(running []*proc) {
	for _, pr := range running {
		interrupt(pr.cmd)
	}
	grace := time.After(5 * time.Second)
	for _, pr := range running {
		select {
		case <-pr.done:
		case <-grace:
		}
	}
	for _, pr := range running {
		select {
		case <-pr.done:
			continue
		default:
		}
		killTree(pr.cmd)
		select {
		case <-pr.done:
		case <-time.After(5 * time.Second):
			warn("%s did not stop in time", pr.name)
		}
	}
}
