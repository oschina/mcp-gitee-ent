package enterprises

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"gitee.com/oschina/mcp-gitee-ent/utils"

	"github.com/mark3labs/mcp-go/mcp"
)

func withTestServer(t *testing.T, handler http.HandlerFunc) {
	t.Helper()
	server := httptest.NewServer(handler)
	previousAPIBase := utils.GetApiBase()
	previousToken := utils.GetGiteeAccessToken()
	utils.SetApiBase(server.URL)
	utils.SetGiteeAccessToken("test-token")
	t.Cleanup(func() {
		server.Close()
		utils.SetApiBase(previousAPIBase)
		utils.SetGiteeAccessToken(previousToken)
		utils.ResetEnterprisePathCache()
	})
}

func call(t *testing.T, handler utils.OptionHandlerFunc, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	request := mcp.CallToolRequest{}
	request.Params.Arguments = arguments
	result, err := handler(context.Background(), request)
	if result == nil {
		t.Fatalf("handler error = %v", err)
	}
	return result
}

func TestGetEnterpriseDetailCachesPath(t *testing.T) {
	utils.ResetEnterprisePathCache()

	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/7" {
			t.Errorf("unexpected path %s", request.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id":7,"name":"oschina","path":"oschina","level":2}`)
	})

	result := call(t, GetEnterpriseDetailHandleFunc, map[string]any{"enterprise_id": 7})
	if result.IsError {
		t.Fatalf("get enterprise detail error: %#v", result.Content)
	}
	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, `"path":"oschina"`) {
		t.Fatalf("detail payload = %s", text)
	}
	if got := utils.EnterprisePath(7); got != "oschina" {
		t.Fatalf("cached enterprise path = %q, want oschina", got)
	}
}
