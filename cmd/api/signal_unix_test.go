//go:build unix

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// 只向当前测试刚刚启动的子进程发送信号，绝不使用按名称匹配的进程终止命令。
func TestServerSignalShutdown(t *testing.T) {
	if os.Getenv("KNOWFLOW_TEST_SIGNAL_CHILD") == "1" {
		cfg := testConfig(t)
		logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
		if err := run(cfg, "alice", logger); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, sig := range []os.Signal{os.Interrupt, syscall.SIGTERM} {
		t.Run(sig.String(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestServerSignalShutdown$")
			cmd.Env = append(os.Environ(), "KNOWFLOW_TEST_SIGNAL_CHILD=1", "GIN_MODE=release")
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			stdout, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if cmd.ProcessState == nil {
					cancel()
					_ = cmd.Wait()
				}
			}()

			lines := bufio.NewScanner(stdout)
			var states []string
			for lines.Scan() {
				var entry struct {
					Msg  string `json:"msg"`
					Addr string `json:"addr"`
				}
				if err := json.Unmarshal(lines.Bytes(), &entry); err != nil {
					continue // 跳过 Go 测试程序自己的 PASS 文本。
				}
				if entry.Msg == "http.access" {
					continue
				}
				states = append(states, entry.Msg)
				if entry.Msg == "http.listening" {
					if err := checkDemoUser(ctx, entry.Addr); err != nil {
						t.Fatal(err)
					}
					if err := cmd.Process.Signal(sig); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := lines.Err(); err != nil {
				t.Fatal(err)
			}
			if err := cmd.Wait(); err != nil {
				t.Fatalf("child failed: %v, stderr=%s", err, stderr.String())
			}
			want := "http.listening http.draining http.shutting_down http.stopped"
			if got := strings.Join(states, " "); got != want {
				t.Fatalf("signal %s: states=%q, want %q", sig, got, want)
			}
			t.Logf("%s: %s", sig, want)
		})
	}
}

func checkDemoUser(ctx context.Context, addr string) error {
	url := "http://" + addr + "/api/v1/usernames/availability?username=alice"
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	client := &http.Client{Transport: &http.Transport{DisableKeepAlives: true}, Timeout: 4 * time.Second}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	if err != nil {
		return err
	}
	if res.StatusCode != 200 || !bytes.Contains(body, []byte(`"available":false`)) || res.Header.Get("X-Request-ID") == "" {
		return fmt.Errorf("demo user probe: %d %s", res.StatusCode, body)
	}
	return nil
}
