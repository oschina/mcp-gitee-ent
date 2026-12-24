package pulls_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitee.com/oschina/mcp-gitee-ent/operations/pulls"
	"gitee.com/oschina/mcp-gitee-ent/toolspecs"
	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestPullRawDiff(t *testing.T) {
	t.Setenv("GITEE_ENT_MCP_ACCESS_TOKEN", "test")
	t.Setenv("GITEE_ENT_MAX_RESPONSE_BYTES", "512")
	registry, err := toolspecs.Build(nil)
	if err != nil {
		t.Fatal(err)
	}
	spec, ok := registry.Get(pulls.GetEntPullDiff)
	if !ok {
		t.Fatal("missing pull diff tool")
	}
	const patch = "diff --git a/x b/x\n--- a/x\n+++ b/x\n@@ -1 +1 @@\n-old\n+中文\n"
	for _, tc := range []struct{ name, repo, path, qt, body, wantError string }{
		{"numeric", "42", "42", "", patch, ""},
		{"namespace", "team/repo", "team%2Frepo", "path", patch, ""},
		{"empty", "42", "42", "", "", ""},
		{"metadata", "42", "42", "", `{"iid":5,"title":"not a patch"}`, "JSON"},
		{"oversize", "42", "42", "", strings.Repeat("+", 513), "too large"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.EscapedPath() != "/7/projects/"+tc.path+"/pull_requests/5/diff" || r.URL.Query().Get("pr_qt") != "iid" || r.URL.Query().Get("qt") != tc.qt {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "text/plain;charset=utf-8")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			var req mcp.CallToolRequest
			req.Params.Arguments = map[string]any{"enterprise_id": 7, "repository_id": tc.repo, "pull_request_iid": 5}
			res, err := spec.Handler(context.Background(), req, utils.WithApiBase(srv.URL))
			if err != nil {
				t.Fatal(err)
			}
			text := res.Content[0].(mcp.TextContent).Text
			if tc.wantError != "" {
				if !res.IsError || !strings.Contains(text, tc.wantError) {
					t.Fatalf("expected error containing %q, got %q", tc.wantError, text)
				}
			} else if res.IsError || text != tc.body {
				t.Fatalf("unexpected diff: %q", text)
			}
		})
	}
}
