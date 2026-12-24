package utils

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"gitee.com/oschina/mcp-gitee-ent/operations/types"
	"gitee.com/oschina/mcp-gitee-ent/utils/urlbuilder"
	"github.com/mark3labs/mcp-go/mcp"
)

func withEnterpriseResolver(t *testing.T, entPath string) {
	t.Helper()

	urlbuilder.SetWebBase("https://ent.example.test")
	ResetEnterprisePathCache()
	SetEnterprisePath(1, entPath)

	t.Cleanup(func() {
		urlbuilder.SetWebBase("")
		ResetEnterprisePathCache()
	})
}

func TestEnrichResultAddsIssueURL(t *testing.T) {
	withEnterpriseResolver(t, "example")

	result := EnrichResult("/1/issues/I1", map[string]any{"ident": "I1"})
	item, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result type = %T", result)
	}
	want := "https://ent.example.test/example/issues/list?issue=I1"
	if item["html_url"] != want {
		t.Fatalf("html_url = %v, want %q", item["html_url"], want)
	}
}

func TestEnrichResultAddsURLsToListItems(t *testing.T) {
	withEnterpriseResolver(t, "example")

	result := EnrichResult("/1/pull_requests", map[string]any{
		"total_count": 2,
		"data": []any{
			map[string]any{"iid": float64(24300), "project": map[string]any{"path_with_namespace": "example/widgets"}},
			map[string]any{"iid": float64(7), "project": map[string]any{"path_with_namespace": "example/team/widgets"}},
		},
	})
	root, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result type = %T", result)
	}
	items, _ := root["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	first := items[0].(map[string]any)
	if first["html_url"] != "https://ent.example.test/example/repos/example/widgets/pulls/24300" {
		t.Fatalf("first html_url = %v", first["html_url"])
	}
	second := items[1].(map[string]any)
	if second["html_url"] != "https://ent.example.test/example/repos/example/team/widgets/-/pulls/7" {
		t.Fatalf("second html_url = %v", second["html_url"])
	}
}

func TestEnrichResultConvertsRepoTreePaths(t *testing.T) {
	withEnterpriseResolver(t, "beta")

	result := EnrichResult("/1/projects/st-diff/tree/master", map[string]any{
		"tree": map[string]any{
			"folders": []any{map[string]any{"path": "/beta/app/tree/master/docs"}},
			"files":   []any{map[string]any{"path": "/beta/app/blob/master/README.md", "raw_path": "README.md"}},
		},
	})
	root := result.(map[string]any)
	tree := root["tree"].(map[string]any)

	folder := tree["folders"].([]any)[0].(map[string]any)
	if folder["html_url"] != "https://ent.example.test/beta/repos/beta/app/tree/master/docs" {
		t.Fatalf("folder html_url = %v", folder["html_url"])
	}
	if folder["path"] != "/beta/app/tree/master/docs" {
		t.Fatalf("path must stay untouched, got %v", folder["path"])
	}

	file := tree["files"].([]any)[0].(map[string]any)
	if file["html_url"] != "https://ent.example.test/beta/repos/beta/app/blob/master/README.md" {
		t.Fatalf("file html_url = %v", file["html_url"])
	}
	if file["raw_path"] != "README.md" {
		t.Fatalf("raw_path must stay untouched, got %v", file["raw_path"])
	}
}

func TestEnrichResultLeavesUnmatchedPathsUntouched(t *testing.T) {
	withEnterpriseResolver(t, "example")

	input := map[string]any{"id": float64(1), "name": "bug"}
	result := EnrichResult("/1/labels", input)
	item, ok := result.(map[string]any)
	if !ok {
		t.Fatalf("result type = %T", result)
	}
	if _, exists := item["html_url"]; exists {
		t.Fatalf("html_url must not be added for unmatched paths: %#v", item)
	}
	if item["name"] != "bug" {
		t.Fatalf("payload changed: %#v", item)
	}
}

func TestEnrichResultSkipsWhenEnterprisePathUnknown(t *testing.T) {
	withEnterpriseResolver(t, "")

	result := EnrichResult("/1/issues", map[string]any{"data": []any{map[string]any{"ident": "I1"}}})
	root := result.(map[string]any)
	item := root["data"].([]any)[0].(map[string]any)
	if _, exists := item["html_url"]; exists {
		t.Fatalf("html_url must not be added without enterprise path: %#v", item)
	}
}

func TestWarmEnterprisePathsLoadsCache(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_count":1,"data":[{"id":1,"name":"example","path":"example"}]}`))
	}))
	defer server.Close()

	previousBase := GetApiBase()
	previousToken := GetGiteeAccessToken()
	SetApiBase(server.URL)
	SetGiteeAccessToken("test-token")
	ResetEnterprisePathCache()
	t.Cleanup(func() {
		SetApiBase(previousBase)
		SetGiteeAccessToken(previousToken)
		ResetEnterprisePathCache()
	})

	WarmEnterprisePaths()
	if got := EnterprisePath(1); got != "example" {
		t.Fatalf("EnterprisePath() = %q, want example", got)
	}
	if got := EnterprisePath(2); got != "" {
		t.Fatalf("EnterprisePath(2) = %q, want empty", got)
	}
}

func TestHandleMCPResultEnrichesIssueList(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"total_count":1,"data":[{"id":1,"ident":"I1","title":"demo"}]}`))
	}))
	defer server.Close()

	previousBase := GetApiBase()
	previousToken := GetGiteeAccessToken()
	SetApiBase(server.URL)
	SetGiteeAccessToken("test-token")
	urlbuilder.SetWebBase("https://ent.example.test")
	ResetEnterprisePathCache()
	SetEnterprisePath(7, "example")
	t.Cleanup(func() {
		SetApiBase(previousBase)
		SetGiteeAccessToken(previousToken)
		urlbuilder.SetWebBase("")
		ResetEnterprisePathCache()
	})

	client := NewGiteeClient("GET", "/7/issues", WithQuery(map[string]interface{}{}))
	var payload map[string]any
	result, err := client.HandleMCPResult(&payload)
	if err != nil {
		t.Fatalf("HandleMCPResult() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("result = %#v", result)
	}

	text := result.Content[0].(mcp.TextContent).Text
	if !strings.Contains(text, `"html_url":"https://ent.example.test/example/issues/list?issue=I1"`) {
		t.Fatalf("unexpected payload: %s", text)
	}
}

func TestEnrichResultAddsDocumentURLs(t *testing.T) {
	withEnterpriseResolver(t, "beta")

	result := EnrichResult("/1/doc_nodes/tile", map[string]any{
		"total_count": 2,
		"documents": []any{
			map[string]any{"document_id": float64(8512977), "document_node_id": float64(4168359)},
			map[string]any{"document_id": float64(20), "document_node_id": float64(10), "program": map[string]any{"id": float64(776601)}},
		},
	})
	root := result.(map[string]any)
	items := root["documents"].([]any)

	if got := items[0].(map[string]any)["html_url"]; got != "https://ent.example.test/beta/docs/4168359/file/8512977" {
		t.Fatalf("enterprise doc url = %v", got)
	}
	if got := items[1].(map[string]any)["html_url"]; got != "https://ent.example.test/beta/projects/776601/docs/10/file/20" {
		t.Fatalf("program doc url = %v", got)
	}
}

func TestEnterprisePathResolvesOnDemand(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":1,"path":"example"}`))
	}))
	defer server.Close()

	previousBase := GetApiBase()
	previousToken := GetGiteeAccessToken()
	SetApiBase(server.URL)
	SetGiteeAccessToken("test-token")
	ResetEnterprisePathCache()
	EnableEnterprisePathAutoResolve(true)
	t.Cleanup(func() {
		EnableEnterprisePathAutoResolve(false)
		SetApiBase(previousBase)
		SetGiteeAccessToken(previousToken)
		ResetEnterprisePathCache()
	})

	for i := 0; i < 3; i++ {
		if got := EnterprisePath(1); got != "example" {
			t.Fatalf("EnterprisePath() = %q, want example", got)
		}
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("resolver calls = %d, want 1", got)
	}
}

func TestEnrichResultCoversGroupAndProgramSubPages(t *testing.T) {
	withEnterpriseResolver(t, "beta")

	group := EnrichResult("/1/groups/team-a", map[string]any{"id": float64(1), "path": "team-a"})
	if got := group.(map[string]any)["html_url"]; got != "https://ent.example.test/beta/members/team/team-a" {
		t.Fatalf("group url = %v", got)
	}

	overview := EnrichResult("/1/programs/776601/overview", map[string]any{"bugs_count": float64(0)})
	if got := overview.(map[string]any)["html_url"]; got != "https://ent.example.test/beta/projects/776601/overview" {
		t.Fatalf("program overview url = %v", got)
	}

	projects := EnrichResult("/1/groups/team-a/projects", map[string]any{
		"data": []any{map[string]any{"path_with_namespace": "beta/service"}},
	})
	item := projects.(map[string]any)["data"].([]any)[0].(map[string]any)
	if got := item["html_url"]; got != "https://ent.example.test/beta/repos/beta/service" {
		t.Fatalf("group project url = %v", got)
	}

	planCases := EnrichResult("/1/test_plans/21354/test_cases", map[string]any{
		"data": []any{map[string]any{"id": float64(9), "ident": "TC1", "program_id": float64(776601)}},
	})
	planCase := planCases.(map[string]any)["data"].([]any)[0].(map[string]any)
	if got := planCase["html_url"]; got != "https://ent.example.test/beta/projects/776601/tests/test_plans/21354?test_case=TC1" {
		t.Fatalf("test plan case url = %v", got)
	}
}

func TestEnrichResultAddsIssueOverviewURLFromPath(t *testing.T) {
	withEnterpriseResolver(t, "beta")

	result := EnrichResult("/1/issues/I3/overview", map[string]any{"children_count": float64(1)})
	if got := result.(map[string]any)["html_url"]; got != "https://ent.example.test/beta/issues/list?issue=I3" {
		t.Fatalf("issue overview url = %v", got)
	}

	numeric := EnrichResult("/1/issues/12345/overview", map[string]any{"children_count": float64(1)})
	if _, exists := numeric.(map[string]any)["html_url"]; exists {
		t.Fatalf("numeric issue id must not produce a url: %#v", numeric)
	}
}

type cookieTestAuthorizer struct {
	cookie string
}

func (a cookieTestAuthorizer) Authorize(request *http.Request) error {
	if a.cookie != "" {
		request.Header.Set("Cookie", a.cookie)
	}
	return nil
}

// isolation: embedded hosts never run main(), so the request authorizer alone
// must be enough to resolve an enterprise path.
func embeddedEnrichServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()

	server := httptest.NewServer(handler)
	previousBase, previousToken := GetApiBase(), GetGiteeAccessToken()
	SetApiBase(server.URL)
	SetGiteeAccessToken("")
	t.Setenv(urlbuilder.EnvWebBase, "")
	t.Setenv("GITEE_ENT_MCP_ACCESS_TOKEN", "")
	urlbuilder.SetWebBase("https://ent.example.test")
	ResetEnterprisePathCache()
	EnableEnterprisePathAutoResolve(true)

	t.Cleanup(func() {
		server.Close()
		EnableEnterprisePathAutoResolve(false)
		SetApiBase(previousBase)
		SetGiteeAccessToken(previousToken)
		urlbuilder.SetWebBase("")
		ResetEnterprisePathCache()
	})
	return server
}

func TestEnterprisePathResolvesWithRequestAuthorizer(t *testing.T) {
	var detailCalls, authorized int32
	embeddedEnrichServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/1" {
			t.Errorf("unexpected path %q", request.URL.Path)
		}
		atomic.AddInt32(&detailCalls, 1)
		if request.Header.Get("Cookie") == "sid=1" {
			atomic.AddInt32(&authorized, 1)
		}
		_, _ = w.Write([]byte(`{"id":1,"path":"example"}`))
	})

	for i := 0; i < 3; i++ {
		if got := EnterprisePathWithAuthorizer(1, cookieTestAuthorizer{"sid=1"}); got != "example" {
			t.Fatalf("EnterprisePathWithAuthorizer() = %q, want example", got)
		}
	}
	if got := atomic.LoadInt32(&detailCalls); got != 1 {
		t.Fatalf("resolver calls = %d, want 1", got)
	}
	if got := atomic.LoadInt32(&authorized); got != 1 {
		t.Fatalf("authorized calls = %d, want 1", got)
	}
}

func TestEnterprisePathFallsBackToEnterpriseList(t *testing.T) {
	var paths []string
	embeddedEnrichServer(t, func(w http.ResponseWriter, request *http.Request) {
		paths = append(paths, request.URL.Path)
		if request.URL.Path == "/1" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":2,"path":"other"},{"id":1,"path":"example"}]}`))
	})

	if got := EnterprisePathWithAuthorizer(1, cookieTestAuthorizer{"sid=1"}); got != "example" {
		t.Fatalf("EnterprisePathWithAuthorizer() = %q, want example", got)
	}
	if len(paths) != 2 || paths[0] != "/1" || paths[1] != "/list" {
		t.Fatalf("request paths = %v, want [/1 /list]", paths)
	}
}

func TestEnterprisePathDoesNotCacheFailures(t *testing.T) {
	var failing atomic.Bool
	failing.Store(true)
	embeddedEnrichServer(t, func(w http.ResponseWriter, request *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"id":1,"path":"example"}`))
	})

	if got := EnterprisePathWithAuthorizer(1, cookieTestAuthorizer{"sid=1"}); got != "" {
		t.Fatalf("failed resolution = %q, want empty", got)
	}
	failing.Store(false)
	if got := EnterprisePathWithAuthorizer(1, cookieTestAuthorizer{"sid=1"}); got != "example" {
		t.Fatalf("retried resolution = %q, want example", got)
	}
}

func TestHandleMCPResultEnrichesWithRequestWebBase(t *testing.T) {
	embeddedEnrichServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/1":
			_, _ = w.Write([]byte(`{"id":1,"path":"example"}`))
		case "/1/issues":
			_, _ = w.Write([]byte(`{"total_count":1,"data":[{"ident":"I1"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	client := NewGiteeClient("GET", "/1/issues",
		WithAuthorizer(cookieTestAuthorizer{"sid=1"}),
		WithWebBase("https://tenant.example.test"),
	)
	var payload map[string]any
	result, err := client.HandleMCPResult(&payload)
	if err != nil {
		t.Fatalf("HandleMCPResult() error = %v", err)
	}
	if result.IsError {
		t.Fatalf("result = %#v", result)
	}

	text := result.Content[0].(mcp.TextContent).Text
	want := `"html_url":"https://tenant.example.test/example/issues/list?issue=I1"`
	if !strings.Contains(text, want) {
		t.Fatalf("payload %s does not contain %s", text, want)
	}
}

// release code never enables auto resolve, so an embedded call must not invent
// html_url when the enterprise path was never resolved.
func TestEmbeddedWithoutInitializationSkipsHTMLURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/1/issues" {
			t.Errorf("unexpected request %s", request.URL.Path)
			return
		}
		_, _ = w.Write([]byte(`{"total_count":1,"data":[{"ident":"I2"}]}`))
	}))
	t.Cleanup(server.Close)

	previousBase, previousToken := GetApiBase(), GetGiteeAccessToken()
	SetApiBase(server.URL)
	SetGiteeAccessToken("")
	t.Setenv("GITEE_ENT_MCP_ACCESS_TOKEN", "")
	ResetEnterprisePathCache()
	EnableEnterprisePathAutoResolve(false)
	t.Cleanup(func() {
		SetApiBase(previousBase)
		SetGiteeAccessToken(previousToken)
		ResetEnterprisePathCache()
	})

	client := NewGiteeClient("GET", "/1/issues", WithAuthorizer(cookieTestAuthorizer{"sid=1"}))
	var payload map[string]any
	result, err := client.HandleMCPResult(&payload)
	if err != nil {
		t.Fatalf("HandleMCPResult() error = %v", err)
	}

	text := result.Content[0].(mcp.TextContent).Text
	if strings.Contains(text, "html_url") {
		t.Fatalf("unexpected html_url without initialization: %s", text)
	}
}

// release never enables auto resolve, so html_url flickers with call order:
// it only appears after some request populated the cache via list_enterprises.
func TestHTMLURLDependsOnEnterpriseCacheWhenAutoResolveIsOff(t *testing.T) {
	embeddedEnrichServer(t, func(w http.ResponseWriter, request *http.Request) {
		_, _ = w.Write([]byte(`{"total_count":1,"data":[{"ident":"I2"}]}`))
	})
	EnableEnterprisePathAutoResolve(false)

	fetch := func() string {
		client := NewGiteeClient("GET", "/1/issues", WithAuthorizer(cookieTestAuthorizer{"sid=1"}))
		var payload map[string]any
		result, err := client.HandleMCPResult(&payload)
		if err != nil || result == nil || result.IsError {
			t.Fatalf("HandleMCPResult() error = %v, result = %#v", err, result)
		}
		return result.Content[0].(mcp.TextContent).Text
	}

	if text := fetch(); strings.Contains(text, "html_url") {
		t.Fatalf("html_url must be absent until the cache is primed: %s", text)
	}

	CacheEnterprises([]types.BasicEnterprise{{Id: 1, Path: "example"}})

	text := fetch()
	want := `"html_url":"https://ent.example.test/example/issues/list?issue=I2"`
	if !strings.Contains(text, want) {
		t.Fatalf("payload %s does not contain %s", text, want)
	}
}

func TestEnterprisePathSkipsListFallbackOnServerError(t *testing.T) {
	var mu sync.Mutex
	var paths []string
	embeddedEnrichServer(t, func(w http.ResponseWriter, request *http.Request) {
		mu.Lock()
		paths = append(paths, request.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	})

	if got := EnterprisePathWithAuthorizer(1, cookieTestAuthorizer{"sid=1"}); got != "" {
		t.Fatalf("EnterprisePathWithAuthorizer() = %q, want empty", got)
	}

	mu.Lock()
	defer mu.Unlock()
	for _, path := range paths {
		if path == "/list" {
			t.Fatalf("detail 5xx must not fall back to /list, requests = %v", paths)
		}
	}
}

func TestEnterprisePathUsesRequestApiBase(t *testing.T) {
	var mu sync.Mutex
	var primaryHits, tenantHits int

	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		mu.Lock()
		primaryHits++
		mu.Unlock()
		_, _ = w.Write([]byte(`{"id":7,"path":"wrong"}`))
	}))
	defer primary.Close()

	tenant := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		mu.Lock()
		tenantHits++
		mu.Unlock()
		switch request.URL.Path {
		case "/7/issues":
			_, _ = w.Write([]byte(`{"total_count":1,"data":[{"ident":"I2"}]}`))
		case "/7":
			_, _ = w.Write([]byte(`{"id":7,"path":"example"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tenant.Close()

	previousBase, previousToken := GetApiBase(), GetGiteeAccessToken()
	SetApiBase(primary.URL)
	SetGiteeAccessToken("")
	t.Setenv("GITEE_ENT_MCP_ACCESS_TOKEN", "")
	t.Setenv(urlbuilder.EnvWebBase, "")
	urlbuilder.SetWebBase("https://ent.example.test")
	ResetEnterprisePathCache()
	EnableEnterprisePathAutoResolve(true)
	t.Cleanup(func() {
		SetApiBase(previousBase)
		SetGiteeAccessToken(previousToken)
		ResetEnterprisePathCache()
		urlbuilder.SetWebBase("")
	})

	client := NewGiteeClient("GET", "/7/issues",
		WithApiBase(tenant.URL),
		WithAuthorizer(cookieTestAuthorizer{"sid=1"}),
	)
	var payload map[string]any
	result, err := client.HandleMCPResult(&payload)
	if err != nil || result == nil || result.IsError {
		t.Fatalf("HandleMCPResult() error = %v, result = %#v", err, result)
	}

	text := result.Content[0].(mcp.TextContent).Text
	want := `"html_url":"https://ent.example.test/example/issues/list?issue=I2"`
	if !strings.Contains(text, want) {
		t.Fatalf("payload %s does not contain %s", text, want)
	}

	mu.Lock()
	defer mu.Unlock()
	if primaryHits != 0 {
		t.Fatalf("enterprise path lookup must use the request API base, primary hits = %d", primaryHits)
	}
	if tenantHits == 0 {
		t.Fatal("request API base was never called")
	}
}
