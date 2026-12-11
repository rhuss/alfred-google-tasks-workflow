package alfred

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rhuss/alfred-google-tasks-workflow/internal/auth"
)

// TestStartLogin_ReplacesPendingFlow verifies that a login retry stops an
// earlier flow that is still waiting for its OAuth callback and starts a new
// detached flow for the same account. Alfred runs Run Script instances one
// at a time, so a blocking flow would hold back the retry until it times out.
func TestStartLogin_ReplacesPendingFlow(t *testing.T) {
	w := newTestWorkflow(t)
	w.AccountConfig = createTestAccountConfig(w.AccountCtx.DataDir)
	w.AccountCtx = &auth.AccountContext{Name: "work", DataDir: filepath.Join(t.TempDir(), "work")}

	// A flow from an earlier attempt that never received its callback.
	stale := exec.Command("sleep", "60")
	if err := w.WF.RunInBackground(loginJobName("work"), stale); err != nil {
		t.Fatalf("starting stale flow: %v", err)
	}
	exited := make(chan struct{})
	go func() { _ = stale.Wait(); close(exited) }()
	t.Cleanup(func() { _ = stale.Process.Kill() })

	// Stand-in for the workflow binary: records its args and account.
	dir := t.TempDir()
	out := filepath.Join(dir, "invoked")
	exe := filepath.Join(dir, "gtasks-bin")
	script := "#!/bin/sh\necho \"$accountName $*\" > '" + out + "'\n"
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := w.startLogin(exe); err != nil {
		t.Fatalf("startLogin: %v", err)
	}

	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("pending login flow was not stopped")
	}

	deadline := time.Now().Add(5 * time.Second)
	var got []byte
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(out); err == nil && len(data) > 0 {
			got = data
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if want := "work action cmd:login-flow"; strings.TrimSpace(string(got)) != want {
		t.Fatalf("new flow invoked as %q, want %q", strings.TrimSpace(string(got)), want)
	}
}
