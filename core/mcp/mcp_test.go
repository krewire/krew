package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	kiwconfig "github.com/krewire/krew/core/config"
	"pkg.krewire.com/go/core/model"
)

func setupTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	tmpDir := t.TempDir()

	// Create go.mod and a dummy page (zero-config)
	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module example.com/testapp\ngo 1.27.1\n"), 0o644)
	pagesDir := filepath.Join(tmpDir, "pages")
	_ = os.MkdirAll(pagesDir, 0o755)
	_ = os.WriteFile(filepath.Join(pagesDir, "index.kiw"), []byte("<h1>Home</h1>"), 0o644)

	config, _ := kiwconfig.Load(tmpDir)
	return NewServer(tmpDir, config), tmpDir
}

func TestInitialize(t *testing.T) {
	srv, _ := setupTestServer(t)
	req := Request{
		JSONRPC: "2.0",
		ID:      1,
		Method:  "initialize",
	}

	res := srv.HandleRequest(context.Background(), req)
	if res == nil || res.Error != nil {
		t.Fatalf("initialize failed: %+v", res)
	}

	result, ok := res.Result.(map[string]any)
	if !ok {
		t.Fatalf("result is not map[string]any: %T", res.Result)
	}
	if result["protocolVersion"] != ProtocolVersion {
		t.Errorf("expected protocolVersion %s, got %v", ProtocolVersion, result["protocolVersion"])
	}
}

func TestMCPGuardTools(t *testing.T) {
	srv, _ := setupTestServer(t)
	ctx := context.Background()

	resRules := srv.HandleRequest(ctx, Request{
		JSONRPC: "2.0",
		ID:      90,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"krew_guard_rules","arguments":{}}`),
	})
	if resRules == nil || resRules.Error != nil {
		t.Fatalf("krew_guard_rules failed: %+v", resRules)
	}

	resRun := srv.HandleRequest(ctx, Request{
		JSONRPC: "2.0",
		ID:      91,
		Method:  "tools/call",
		Params:  json.RawMessage(`{"name":"krew_guard","arguments":{"disable":["SLOP-002"]}}`),
	})
	if resRun == nil || resRun.Error != nil {
		t.Fatalf("krew_guard failed: %+v", resRun)
	}
}

func TestPing(t *testing.T) {
	srv, _ := setupTestServer(t)
	req := Request{
		JSONRPC: "2.0",
		ID:      "ping-1",
		Method:  "ping",
	}

	res := srv.HandleRequest(context.Background(), req)
	if res == nil || res.Error != nil {
		t.Fatalf("ping failed: %+v", res)
	}
}

func TestResources(t *testing.T) {
	srv, _ := setupTestServer(t)
	ctx := context.Background()

	// 1. resources/list
	listReq := Request{JSONRPC: "2.0", ID: 1, Method: "resources/list"}
	res := srv.HandleRequest(ctx, listReq)
	if res == nil || res.Error != nil {
		t.Fatalf("resources/list failed: %+v", res)
	}

	// 2. resources/read info
	params, _ := json.Marshal(map[string]string{"uri": "krewire://project/info"})
	readReq := Request{JSONRPC: "2.0", ID: 2, Method: "resources/read", Params: params}
	res = srv.HandleRequest(ctx, readReq)
	if res == nil || res.Error != nil {
		t.Fatalf("resources/read failed: %+v", res)
	}
	m := res.Result.(map[string]any)
	contents := m["contents"].([]map[string]any)
	if len(contents) == 0 || !strings.Contains(contents[0]["text"].(string), "testapp") {
		t.Errorf("resources/read unexpected content: %v", contents)
	}

	// 3. resources/read routes
	params, _ = json.Marshal(map[string]string{"uri": "krewire://project/routes"})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 3, Method: "resources/read", Params: params})
	if res == nil || res.Error != nil {
		t.Fatalf("resources/read routes failed: %+v", res)
	}

	// 4. resources/read metrics & health
	params, _ = json.Marshal(map[string]string{"uri": "krewire://runtime/metrics"})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 4, Method: "resources/read", Params: params})
	if res == nil || res.Error != nil {
		t.Fatalf("resources/read metrics failed: %+v", res)
	}

	params, _ = json.Marshal(map[string]string{"uri": "krewire://runtime/health"})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 5, Method: "resources/read", Params: params})
	if res == nil || res.Error != nil {
		t.Fatalf("resources/read health failed: %+v", res)
	}
}

func TestTools(t *testing.T) {
	srv, root := setupTestServer(t)
	ctx := context.Background()

	// 1. tools/list
	res := srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 1, Method: "tools/list"})
	if res == nil || res.Error != nil {
		t.Fatalf("tools/list failed: %+v", res)
	}

	// 2. krew_inspect_project
	callParams, _ := json.Marshal(map[string]any{
		"name":      "krew_inspect_project",
		"arguments": map[string]any{},
	})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 2, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_inspect_project failed: %+v", res)
	}

	// 3. krew_list_routes
	callParams, _ = json.Marshal(map[string]any{
		"name":      "krew_list_routes",
		"arguments": map[string]any{},
	})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 3, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_list_routes failed: %+v", res)
	}

	// 4. krew_make_scaffold
	callParams, _ = json.Marshal(map[string]any{
		"name": "krew_make_scaffold",
		"arguments": map[string]any{
			"kind": "component",
			"name": "Badge",
		},
	})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 4, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_make_scaffold failed: %+v", res)
	}
	m := res.Result.(map[string]any)
	if m["isError"] == true {
		t.Fatalf("krew_make_scaffold returned error: %v", m["content"])
	}

	// Verify file was created in tmpDir
	badgeFile := filepath.Join(root, "components", "Badge.kiw")
	if _, err := os.Stat(badgeFile); os.IsNotExist(err) {
		t.Fatalf("expected component file %s does not exist", badgeFile)
	}

	// 5. krew_context
	callParams, _ = json.Marshal(map[string]any{
		"name":      "krew_context",
		"arguments": map[string]any{},
	})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 5, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_context failed: %+v", res)
	}
	m = res.Result.(map[string]any)
	if m["isError"] == true {
		t.Fatalf("krew_context returned error: %v", m["content"])
	}

	// 6. krew_verify
	callParams, _ = json.Marshal(map[string]any{
		"name": "krew_verify",
		"arguments": map[string]any{
			"task_id":     "mcp-test-task",
			"save_ledger": true,
		},
	})
	res = srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 6, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_verify failed: %+v", res)
	}
}

func TestStdioTransport(t *testing.T) {
	srv, _ := setupTestServer(t)

	inputJSON := `{"jsonrpc":"2.0","id":1,"method":"initialize"}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"ping"}` + "\n"
	in := bytes.NewBufferString(inputJSON)
	var out bytes.Buffer

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	if err := RunStdio(ctx, srv, in, &out); err != nil {
		t.Fatalf("RunStdio failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 responses, got %d: %s", len(lines), out.String())
	}

	var resp1, resp2 Response
	if err := json.Unmarshal([]byte(lines[0]), &resp1); err != nil {
		t.Fatalf("unmarshal resp1 error: %v", err)
	}
	if resp1.ID != float64(1) {
		t.Errorf("expected id 1, got %v", resp1.ID)
	}

	if err := json.Unmarshal([]byte(lines[1]), &resp2); err != nil {
		t.Fatalf("unmarshal resp2 error: %v", err)
	}
	if resp2.ID != float64(2) {
		t.Errorf("expected id 2, got %v", resp2.ID)
	}
}

func TestHTTPTransport(t *testing.T) {
	srv, _ := setupTestServer(t)
	mux := http.NewServeMux()
	transport := NewHTTPTransport(srv)
	transport.Mount(mux, "/mcp")

	server := httptest.NewServer(mux)
	defer server.Close()

	// 1. Direct POST message
	msgBody := `{"jsonrpc":"2.0","id":"http-1","method":"initialize"}`
	resp, err := http.Post(server.URL+"/mcp/message", "application/json", strings.NewReader(msgBody))
	if err != nil {
		t.Fatalf("POST /mcp/message failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}

	var jsonResp Response
	if err := json.NewDecoder(resp.Body).Decode(&jsonResp); err != nil {
		t.Fatalf("failed to decode response: %v", err)
	}
	if jsonResp.ID != "http-1" {
		t.Errorf("expected id 'http-1', got %v", jsonResp.ID)
	}
}

func TestKiwVerify_WorkspaceScopedGitAndLedger(t *testing.T) {
	srv, rootDir := setupTestServer(t)

	// Initialize git repository in rootDir
	initCmd := exec.Command("git", "init")
	initCmd.Dir = rootDir
	if err := initCmd.Run(); err != nil {
		t.Skipf("git not available or init failed: %v", err)
	}
	exec.Command("git", "-C", rootDir, "config", "user.email", "test@krewire.dev").Run()
	exec.Command("git", "-C", rootDir, "config", "user.name", "Krewire Test").Run()
	exec.Command("git", "-C", rootDir, "add", ".").Run()
	commitCmd := exec.Command("git", "-C", rootDir, "commit", "-m", "initial commit")
	if err := commitCmd.Run(); err != nil {
		t.Skipf("git commit failed: %v", err)
	}

	revCmd := exec.Command("git", "-C", rootDir, "rev-parse", "HEAD")
	expectedCommitBytes, _ := revCmd.Output()
	expectedCommit := strings.TrimSpace(string(expectedCommitBytes))

	ctx := context.Background()
	callParams, _ := json.Marshal(map[string]any{
		"name": "krew_verify",
		"arguments": map[string]any{
			"task_id":     "scoped-task-1",
			"agent_id":    "test-agent",
			"save_ledger": true,
		},
	})
	res := srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 100, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_verify call failed: %+v", res)
	}

	resultMap, ok := res.Result.(map[string]any)
	if !ok {
		t.Fatalf("expected map[string]any result, got %T", res.Result)
	}

	// Verify structuredContent exists
	structured, ok := resultMap["structuredContent"].(model.TaskVerificationRecord)
	if !ok {
		t.Fatalf("expected model.TaskVerificationRecord in structuredContent, got %T", resultMap["structuredContent"])
	}

	if structured.GitCommit != expectedCommit {
		t.Errorf("expected git_commit %q, got %q", expectedCommit, structured.GitCommit)
	}
	if structured.WorkspaceRoot != rootDir {
		t.Errorf("expected workspace_root %q, got %q", rootDir, structured.WorkspaceRoot)
	}

	// Verify ledger.json was saved on disk
	ledgerPath := filepath.Join(rootDir, ".krewire", "ledger.json")
	if _, err := os.Stat(ledgerPath); err != nil {
		t.Fatalf("expected ledger.json to exist at %s: %v", ledgerPath, err)
	}
}

func TestKiwVerify_TwoSeparateGitReposWorkspaceIsolation(t *testing.T) {
	// Repo A: simulated CWD / host repo
	cwdDir := t.TempDir()
	initCmdA := exec.Command("git", "init")
	initCmdA.Dir = cwdDir
	if err := initCmdA.Run(); err != nil {
		t.Skipf("git init failed: %v", err)
	}
	exec.Command("git", "-C", cwdDir, "config", "user.email", "cwd@krewire.dev").Run()
	exec.Command("git", "-C", cwdDir, "config", "user.name", "CWD Agent").Run()
	_ = os.WriteFile(filepath.Join(cwdDir, "fileA.txt"), []byte("repo A"), 0644)
	exec.Command("git", "-C", cwdDir, "add", ".").Run()
	exec.Command("git", "-C", cwdDir, "commit", "-m", "commit A").Run()
	commitABytes, _ := exec.Command("git", "-C", cwdDir, "rev-parse", "HEAD").Output()
	commitA := strings.TrimSpace(string(commitABytes))

	// Repo B: project root target
	srv, rootB := setupTestServer(t)
	initCmdB := exec.Command("git", "init")
	initCmdB.Dir = rootB
	if err := initCmdB.Run(); err != nil {
		t.Skipf("git init failed: %v", err)
	}
	exec.Command("git", "-C", rootB, "config", "user.email", "b@krewire.dev").Run()
	exec.Command("git", "-C", rootB, "config", "user.name", "B Agent").Run()
	_ = os.WriteFile(filepath.Join(rootB, "fileB.txt"), []byte("repo B"), 0644)
	exec.Command("git", "-C", rootB, "add", ".").Run()
	exec.Command("git", "-C", rootB, "commit", "-m", "commit B").Run()
	commitBBytes, _ := exec.Command("git", "-C", rootB, "rev-parse", "HEAD").Output()
	commitB := strings.TrimSpace(string(commitBBytes))

	if commitA == commitB {
		t.Fatal("expected commitA and commitB to be different hashes")
	}

	// Change working directory to cwdDir
	oldWd, _ := os.Getwd()
	_ = os.Chdir(cwdDir)
	defer func() { _ = os.Chdir(oldWd) }()

	ctx := context.Background()
	callParams, _ := json.Marshal(map[string]any{
		"name": "krew_verify",
		"arguments": map[string]any{
			"task_id": "isolation-task",
		},
	})
	res := srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 101, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("krew_verify failed: %+v", res)
	}

	resultMap := res.Result.(map[string]any)
	structured := resultMap["structuredContent"].(model.TaskVerificationRecord)

	// Verify evidence matches repo B (s.root), NEVER cwdDir
	if structured.GitCommit != commitB {
		t.Errorf("expected git_commit to be repo B (%s), but got %s (repo A was %s)", commitB, structured.GitCommit, commitA)
	}
	if structured.WorkspaceRoot != rootB {
		t.Errorf("expected workspace_root %s, got %s", rootB, structured.WorkspaceRoot)
	}
}

func TestKiwVerify_LedgerCorruptErrorVisibility(t *testing.T) {
	srv, rootDir := setupTestServer(t)

	// Create corrupt ledger.json in .krewire
	ledgerDir := filepath.Join(rootDir, ".krewire")
	_ = os.MkdirAll(ledgerDir, 0755)
	corruptPath := filepath.Join(ledgerDir, "ledger.json")
	if err := os.WriteFile(corruptPath, []byte("NOT_A_VALID_LEDGER_JSON"), 0644); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	callParams, _ := json.Marshal(map[string]any{
		"name": "krew_verify",
		"arguments": map[string]any{
			"task_id":     "corrupt-task",
			"save_ledger": true,
		},
	})
	res := srv.HandleRequest(ctx, Request{JSONRPC: "2.0", ID: 102, Method: "tools/call", Params: callParams})
	if res == nil || res.Error != nil {
		t.Fatalf("request failed: %+v", res)
	}

	resultMap := res.Result.(map[string]any)
	if resultMap["isError"] != true {
		t.Fatalf("expected isError=true for corrupt ledger, got %v", resultMap["isError"])
	}
}
