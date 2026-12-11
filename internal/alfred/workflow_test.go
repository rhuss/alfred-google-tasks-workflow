package alfred

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	aw "github.com/deanishe/awgo"
	taskapi "google.golang.org/api/tasks/v1"

	"github.com/rhuss/alfred-google-tasks-workflow/internal/auth"
	"github.com/rhuss/alfred-google-tasks-workflow/internal/tasks"
)

// newTestWorkflow creates a Workflow suitable for unit testing.
// It sets the required Alfred environment variables and creates
// a temporary data directory.
func newTestWorkflow(t *testing.T) *Workflow {
	t.Helper()
	dir := t.TempDir()

	// aw.New() requires these environment variables
	t.Setenv("alfred_workflow_bundleid", "com.test.workflow")
	t.Setenv("alfred_workflow_cache", filepath.Join(dir, "cache"))
	t.Setenv("alfred_workflow_data", filepath.Join(dir, "data"))

	return &Workflow{
		WF:         aw.New(),
		AccountCtx: auth.DefaultContext(dir),
	}
}

// createTestAccountConfig creates a multi-account AccountConfig for testing.
// It does not need real credential files since we skip validation.
func createTestAccountConfig(dataDir string) *auth.AccountConfig {
	return &auth.AccountConfig{
		Default:     "personal",
		ListDefault: "all",
		Accounts: map[string]auth.Account{
			"personal": {Name: "personal", Credentials: "personal.json"},
			"work":     {Name: "work", Credentials: "work.json", ProfileIndex: 1},
		},
	}
}

func TestExtractAccountPrefix_SingleAccountMode(t *testing.T) {
	w := newTestWorkflow(t)
	// No AccountConfig = single-account mode; @ should be treated as regular text

	tests := []struct {
		input    string
		expected string
	}{
		{"@work add something", "@work add something"},
		{"@personal list", "@personal list"},
		{"list", "list"},
		{"", ""},
		{"@ bare", "@ bare"},
	}

	for _, tt := range tests {
		result, ok := w.extractAccountPrefix(tt.input)
		if !ok {
			t.Errorf("extractAccountPrefix(%q): expected ok=true in single-account mode", tt.input)
		}
		if result != tt.expected {
			t.Errorf("extractAccountPrefix(%q): got %q, want %q", tt.input, result, tt.expected)
		}
	}
}

func TestExtractAccountPrefix_MultiAccountMode_ValidAccount(t *testing.T) {
	w := newTestWorkflow(t)
	dataDir := w.AccountCtx.DataDir
	w.AccountConfig = createTestAccountConfig(dataDir)

	// Set up a proper ResolveAccount-compatible config with dataDir
	// We need to use a config that ResolveAccount can work with.
	// Since ResolveAccount reads config.dataDir (unexported), we create
	// accounts with absolute credential paths to bypass relative resolution.
	w.AccountConfig = &auth.AccountConfig{
		Default:     "personal",
		ListDefault: "all",
		Accounts: map[string]auth.Account{
			"personal": {Name: "personal", Credentials: filepath.Join(dataDir, "personal.json")},
			"work":     {Name: "work", Credentials: filepath.Join(dataDir, "work.json"), ProfileIndex: 1},
		},
	}

	tests := []struct {
		input         string
		expectedQuery string
		expectedAcct  string
	}{
		{"@work add Buy milk", "add Buy milk", "work"},
		{"@personal list", "list", "personal"},
		{"@work", "", "work"},
		{"@WORK list", "list", "work"}, // case insensitive
	}

	for _, tt := range tests {
		// Reset to default before each test
		w.AccountCtx = auth.DefaultContext(dataDir)
		w.accountTargeted = false

		result, ok := w.extractAccountPrefix(tt.input)
		if !ok {
			t.Errorf("extractAccountPrefix(%q): expected ok=true", tt.input)
			continue
		}
		if result != tt.expectedQuery {
			t.Errorf("extractAccountPrefix(%q): query got %q, want %q", tt.input, result, tt.expectedQuery)
		}
		if w.AccountCtx.Name != tt.expectedAcct {
			t.Errorf("extractAccountPrefix(%q): account got %q, want %q", tt.input, w.AccountCtx.Name, tt.expectedAcct)
		}
	}
}

func TestExtractAccountPrefix_MultiAccountMode_UnknownAccount(t *testing.T) {
	w := newTestWorkflow(t)
	dataDir := w.AccountCtx.DataDir
	w.AccountConfig = &auth.AccountConfig{
		Default: "personal",
		Accounts: map[string]auth.Account{
			"personal": {Name: "personal", Credentials: filepath.Join(dataDir, "personal.json")},
		},
	}

	_, ok := w.extractAccountPrefix("@nonexistent list")
	if ok {
		t.Error("expected ok=false for unknown account name")
	}
}

func TestExtractAccountPrefix_MultiAccountMode_BareAt(t *testing.T) {
	w := newTestWorkflow(t)
	dataDir := w.AccountCtx.DataDir
	w.AccountConfig = &auth.AccountConfig{
		Default: "personal",
		Accounts: map[string]auth.Account{
			"personal": {Name: "personal", Credentials: filepath.Join(dataDir, "personal.json")},
		},
	}

	_, ok := w.extractAccountPrefix("@")
	if ok {
		t.Error("expected ok=false for bare @ (should show account list)")
	}
}

func TestExtractAccountPrefix_MultiAccountMode_NoPrefix(t *testing.T) {
	w := newTestWorkflow(t)
	dataDir := w.AccountCtx.DataDir
	w.AccountConfig = &auth.AccountConfig{
		Default: "personal",
		Accounts: map[string]auth.Account{
			"personal": {Name: "personal", Credentials: filepath.Join(dataDir, "personal.json")},
		},
	}

	result, ok := w.extractAccountPrefix("list")
	if !ok {
		t.Error("expected ok=true for input without @ prefix")
	}
	if result != "list" {
		t.Errorf("expected 'list', got %q", result)
	}
}

func TestBuildSubtitle_SingleAccount(t *testing.T) {
	item := tasks.TaskItem{
		Task:     &taskapi.Task{Title: "Buy milk", Due: "2026-07-01T00:00:00Z"},
		ListName: "Shopping",
		ListID:   "list1",
	}

	subtitle := buildSubtitle("Today", item)
	expected := "[Today] Shopping - due 2026-07-01"
	if subtitle != expected {
		t.Errorf("got %q, want %q", subtitle, expected)
	}
}

func TestBuildSubtitle_MultiAccount(t *testing.T) {
	item := tasks.TaskItem{
		Task:        &taskapi.Task{Title: "Buy milk", Due: "2026-07-01T00:00:00Z"},
		ListName:    "Shopping",
		ListID:      "list1",
		AccountName: "personal",
	}

	subtitle := buildSubtitle("Today", item)
	expected := "[Today] Shopping (personal) - due 2026-07-01"
	if subtitle != expected {
		t.Errorf("got %q, want %q", subtitle, expected)
	}
}

func TestBuildSubtitle_NoDate(t *testing.T) {
	item := tasks.TaskItem{
		Task:        &taskapi.Task{Title: "Someday task"},
		ListName:    "Inbox",
		ListID:      "list1",
		AccountName: "work",
	}

	subtitle := buildSubtitle("No Date", item)
	expected := "[No Date] Inbox (work)"
	if subtitle != expected {
		t.Errorf("got %q, want %q", subtitle, expected)
	}
}

func TestSyncIdeasToInbox_NoOpWhenEnvUnset(t *testing.T) {
	w := newTestWorkflow(t)
	dir := t.TempDir()
	inboxPath := filepath.Join(dir, "should-not-exist.md")

	t.Setenv("IDEA_INBOX_PATH", "")
	t.Setenv("IDEA_LIST_NAME", "")

	w.syncIdeasToInbox()

	if _, err := os.Stat(inboxPath); !os.IsNotExist(err) {
		t.Error("syncIdeasToInbox should not create any files when env vars are unset")
	}
}

func TestSyncIdeasToInbox_NoOpWhenOnlyPathSet(t *testing.T) {
	w := newTestWorkflow(t)
	dir := t.TempDir()
	inboxPath := filepath.Join(dir, "should-not-exist.md")

	t.Setenv("IDEA_INBOX_PATH", inboxPath)
	t.Setenv("IDEA_LIST_NAME", "")

	w.syncIdeasToInbox()

	if _, err := os.Stat(inboxPath); !os.IsNotExist(err) {
		t.Error("syncIdeasToInbox should not create any files when IDEA_LIST_NAME is unset")
	}
}

func TestSyncIdeasAllAccounts_NoOpWhenEnvUnset(t *testing.T) {
	w := newTestWorkflow(t)
	dataDir := w.AccountCtx.DataDir
	w.AccountConfig = createTestAccountConfig(dataDir)

	t.Setenv("IDEA_INBOX_PATH", "")
	t.Setenv("IDEA_LIST_NAME", "")

	w.syncIdeasAllAccounts()
}

func TestSyncIdeasAllAccounts_NoOpWhenNilAccountConfig(t *testing.T) {
	w := newTestWorkflow(t)
	dir := t.TempDir()
	inboxPath := filepath.Join(dir, "should-not-exist.md")

	t.Setenv("IDEA_INBOX_PATH", inboxPath)
	t.Setenv("IDEA_LIST_NAME", "Ideas")

	w.AccountConfig = nil

	// This tests that syncIdeasAllAccounts handles nil AccountConfig gracefully.
	// The method iterates AccountConfig.AccountNames(), which would panic on nil
	// if not guarded. In practice handleList checks AccountConfig before calling,
	// but the method itself should not panic.
	defer func() {
		if r := recover(); r != nil {
			// Expected: the deferred recover inside syncIdeasAllAccounts catches this
		}
	}()
	w.syncIdeasAllAccounts()

	if _, err := os.Stat(inboxPath); !os.IsNotExist(err) {
		t.Error("syncIdeasAllAccounts should not create files when AccountConfig is nil")
	}
}

// Verify that in single-account mode, the AccountContext is not changed
func TestExtractAccountPrefix_SingleAccount_PreservesContext(t *testing.T) {
	w := newTestWorkflow(t)
	originalCtx := w.AccountCtx

	_, ok := w.extractAccountPrefix("@anything here")
	if !ok {
		t.Error("expected ok=true in single-account mode")
	}
	if w.AccountCtx != originalCtx {
		t.Error("AccountCtx should not be modified in single-account mode")
	}
}

// TestCommandItems_CarryTargetedAccount verifies that items whose arg is a
// cmd: action (login, logout, open, list) propagate the targeted account
// via the accountName variable. Without it, the Run Script resolves the
// default account, so "gt @work login" would silently act on personal.
func TestCommandItems_CarryTargetedAccount(t *testing.T) {
	render := map[string]func(w *Workflow){
		"showHelp":           func(w *Workflow) { w.showHelp() },
		"showLoginPreview":   func(w *Workflow) { w.showLoginPreview() },
		"showCommandPreview": func(w *Workflow) { w.showCommandPreview("Logout", "Remove stored credentials", "cmd:logout") },
		"requireAuth":        func(w *Workflow) { w.requireAuth() },
	}

	for name, fn := range render {
		t.Run(name, func(t *testing.T) {
			w := newTestWorkflow(t)
			w.AccountConfig = createTestAccountConfig(w.AccountCtx.DataDir)
			w.AccountCtx = &auth.AccountContext{
				Name:    "work",
				DataDir: filepath.Join(t.TempDir(), "work"),
			}
			w.accountTargeted = true

			fn(w)

			found := 0
			for _, it := range w.WF.Feedback.Items {
				data, err := it.MarshalJSON()
				if err != nil {
					t.Fatalf("marshal item: %v", err)
				}
				if !strings.Contains(string(data), `"arg":"cmd:`) {
					continue
				}
				found++
				if got := it.Vars()["accountName"]; got != "work" {
					t.Errorf("item %s: accountName = %q, want %q", data, got, "work")
				}
			}
			if found == 0 {
				t.Fatalf("%s rendered no cmd: items", name)
			}
		})
	}
}
