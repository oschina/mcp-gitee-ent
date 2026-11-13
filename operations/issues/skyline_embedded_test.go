package issues

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"gitee.com/oschina/mcp-gitee-ent/utils/urlbuilder"

	"github.com/mark3labs/mcp-go/mcp"
)

func TestListIssuesProducesHTMLURLForEmbeddedHost(t *testing.T) {
	var tenantHits, globalHits int32

	tenant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&tenantHits, 1)
		switch request.URL.Path {
		case "/1/issues":
			_, _ = w.Write([]byte(`{"total_count":1,"data":[{"ident":"I1"}]}`))
		case "/1":
			_, _ = w.Write([]byte(`{"id":1,"path":"example"}`))
		default:
			t.Errorf("unexpected tenant path %s", request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tenant.Close()

	global := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&globalHits, 1)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer global.Close()

	previousBase, previousToken := utils.GetApiBase(), utils.GetGiteeAccessToken()
	utils.SetApiBase(global.URL)
	utils.SetGiteeAccessToken("")
	t.Setenv("GITEE_ENT_MCP_ACCESS_TOKEN", "")
	t.Setenv(urlbuilder.EnvWebBase, "")
	urlbuilder.SetWebBase("")
	utils.ResetEnterprisePathCache()
	utils.EnableEnterprisePathAutoResolve(true)
	t.Cleanup(func() {
		utils.EnableEnterprisePathAutoResolve(false)
		utils.SetApiBase(previousBase)
		utils.SetGiteeAccessToken(previousToken)
		utils.ResetEnterprisePathCache()
		urlbuilder.SetWebBase("")
	})

	request := mcp.CallToolRequest{}
	request.Params.Arguments = map[string]any{"enterprise_id": 1}

	result, err := ListIssuesHandleFunc(context.Background(), request,
		utils.WithApiBase(tenant.URL),
		utils.WithAuthorizer(&utils.CookieAuthorizer{Cookie: "sid=1"}),
		utils.WithWebBase("https://ent.example.test"),
	)
	if err != nil || result == nil || result.IsError {
		t.Fatalf("handler error = %v, result = %#v", err, result)
	}

	text := result.Content[0].(mcp.TextContent).Text
	want := `"html_url":"https://ent.example.test/example/issues/list?issue=I1"`
	if !strings.Contains(text, want) {
		t.Fatalf("payload %s does not contain %s", text, want)
	}
	if got := atomic.LoadInt32(&globalHits); got != 0 {
		t.Fatalf("global API base must not be used, hits = %d", got)
	}
	if got := atomic.LoadInt32(&tenantHits); got < 2 {
		t.Fatalf("tenant base hits = %d, want issues + enterprise lookup", got)
	}
}
