package workflows

import (
	"context"
	"encoding/json"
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

func resultText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if result == nil || len(result.Content) == 0 {
		t.Fatalf("result has no content")
	}
	text, ok := result.Content[0].(mcp.TextContent)
	if !ok {
		t.Fatalf("content type = %T, want TextContent", result.Content[0])
	}
	return text.Text
}

func resultJSON(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	text := resultText(t, result)
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatalf("result is not JSON: %v; text=%s", err, text)
	}
	return out
}

func writeJSON(w http.ResponseWriter, body string) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, body)
}

func TestGetIssueTypeWorkflowSummaryList(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/7/workflow/list" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if request.URL.Query().Get("page") != "2" || request.URL.Query().Get("per_page") != "5" {
			t.Errorf("query = %v", request.URL.Query())
		}
		writeJSON(w, `{"total_count":2,"data":[
			{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":true},
			 "issue_states":[{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},{"id":96,"title":"已确认","serial":1,"category":"open","state_to_any":0}],
			 "relations":[{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"意向 -> 已确认"}],
			 "start_state_ids":[]},
			{"issue_type":{"id":10,"title":"工作项","category":"task","is_system":false},
			 "issue_states":[{"id":1,"title":"待办","serial":0,"category":"open","state_to_any":1},{"id":2,"title":"完成","serial":1,"category":"closed","state_to_any":1}],
			 "relations":[{"current_state_id":1,"next_state_id":2,"has_auth":false,"title":"待办 -> 完成"},{"current_state_id":2,"next_state_id":1,"has_auth":false,"title":"完成 -> 待办"}],
			 "start_state_ids":[1]}
		]}`)
	})

	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"view":          "summary",
		"page":          2,
		"per_page":      5,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["total_count"].(float64) != 2 {
		t.Fatalf("total_count = %v", out["total_count"])
	}
	items := out["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("items = %d, want 2", len(items))
	}
	first := items[0].(map[string]any)
	if _, ok := first["relations"]; ok {
		t.Errorf("summary view should omit relations")
	}
	if first["state_count"].(float64) != 2 || first["relation_count"].(float64) != 1 || first["state_to_any_count"].(float64) != 0 {
		t.Errorf("first counts = %#v", first)
	}
	states := first["states"].([]any)
	state := states[0].(map[string]any)
	if state["state_to_any"].(bool) || state["is_start"].(bool) || state["category"] != "open" {
		t.Errorf("first state = %#v", state)
	}
	second := items[1].(map[string]any)
	if second["state_to_any_count"].(float64) != 2 {
		t.Errorf("second state_to_any_count = %v", second["state_to_any_count"])
	}
	if first["start_fallback_state_ids"].([]any)[0].(float64) != 95 {
		t.Errorf("fallback = %#v", first["start_fallback_state_ids"])
	}
}

func TestGetIssueTypeWorkflowTopologyDefaultsAndEdgeSource(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/7/issue_types/36/workflow" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":true},
			"issue_states":[
				{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
				{"id":96,"title":"已确认","serial":1,"category":"open","state_to_any":0},
				{"id":97,"title":"任意","serial":2,"category":"progressing","state_to_any":1}
			],
			"relations":[
				{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"意向 -> 已确认"},
				{"current_state_id":97,"next_state_id":96,"has_auth":true,"title":"任意 -> 已确认"},
				{"current_state_id":97,"next_state_id":95,"has_auth":false,"title":"任意 -> 意向"}
			],
			"start_state_ids":[95]}`)
	})

	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	items := out["items"].([]any)
	item := items[0].(map[string]any)
	relations := item["relations"].([]any)
	if len(relations) != 3 {
		t.Fatalf("relations = %d", len(relations))
	}
	if got := relations[0].(map[string]any)["edge_source"]; got != "explicit" {
		t.Errorf("relation[0].edge_source = %v, want explicit", got)
	}
	// state_to_any=true and has_auth=false is uncertain
	if got := relations[2].(map[string]any)["edge_source"]; got != "explicit_or_synthetic" {
		t.Errorf("relation[2].edge_source = %v, want explicit_or_synthetic", got)
	}
	// has_auth=true is always explicit
	if got := relations[1].(map[string]any)["edge_source"]; got != "explicit" {
		t.Errorf("relation[1].edge_source = %v, want explicit", got)
	}
	states := item["states"].([]any)
	startState := states[0].(map[string]any)
	if !startState["is_start"].(bool) {
		t.Errorf("state 95 should be start: %#v", startState)
	}
	anyState := states[2].(map[string]any)
	if !anyState["state_to_any"].(bool) {
		t.Errorf("state 97 state_to_any = %v", anyState["state_to_any"])
	}
}

func TestGetIssueTypeWorkflowFlowFocusUsageAndAuths(t *testing.T) {
	var sawStats, sawAuths bool
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
					{"id":96,"title":"已确认","serial":1,"category":"open","state_to_any":0},
					{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
				],
				"relations":[
					{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"意向 -> 已确认"},
					{"current_state_id":96,"next_state_id":97,"has_auth":true,"title":"确认后上线"},
					{"current_state_id":97,"next_state_id":95,"has_auth":false,"title":"上线 -> 意向"}
				],
				"start_state_ids":[]}`)
		case "/7/issue_types/36/state_used_statistics":
			sawStats = true
			if got := request.URL.Query().Get("issue_state_ids"); got != "95,96,97" {
				t.Errorf("state_used_statistics ids = %q", got)
			}
			writeJSON(w, `{"95":10493,"96":176,"97":5}`)
		case "/7/issue_types/36/workflow/auths":
			sawAuths = true
			if request.URL.Query().Get("current_state_id") != "96" || request.URL.Query().Get("next_state_id") != "97" {
				t.Errorf("auths query = %v", request.URL.Query())
			}
			writeJSON(w, `[{"auth_type":"enterprise_role","auth_id":10,"desc":"发布角色"}]`)
		default:
			t.Errorf("unexpected path %s", request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id":  7,
		"issue_type_ids": []any{36},
		"view":           "flow",
		"state_id":       96,
		"include_usage":  true,
		"include_auths":  true,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	if !sawStats || !sawAuths {
		t.Fatalf("sawStats=%v sawAuths=%v", sawStats, sawAuths)
	}
	out := resultJSON(t, result)
	item := out["items"].([]any)[0].(map[string]any)
	states := item["states"].([]any)
	if len(states) != 1 {
		t.Fatalf("focused states = %d, want 1", len(states))
	}
	focus := states[0].(map[string]any)
	if focus["id"].(float64) != 96 {
		t.Fatalf("focus id = %v", focus["id"])
	}
	if focus["usage_count"].(float64) != 176 {
		t.Errorf("usage_count = %v", focus["usage_count"])
	}
	if focus["in_degree"].(float64) != 1 || focus["out_degree"].(float64) != 1 {
		t.Errorf("degrees in=%v out=%v", focus["in_degree"], focus["out_degree"])
	}
	outflow := focus["outflow"].([]any)
	if len(outflow) != 1 {
		t.Fatalf("outflow = %#v", outflow)
	}
	edge := outflow[0].(map[string]any)
	if edge["state_id"].(float64) != 97 || edge["has_auth"] != true || edge["edge_title"] != "确认后上线" {
		t.Errorf("outflow edge = %#v", edge)
	}
	auths := edge["auths"].([]any)
	if len(auths) != 1 || auths[0].(map[string]any)["desc"] != "发布角色" {
		t.Errorf("edge auths = %#v", auths)
	}
	relations := item["relations"].([]any)
	if len(relations) != 2 {
		t.Errorf("focused relations = %d, want 2", len(relations))
	}
}

func TestGetIssueTypeWorkflowValidationErrors(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		t.Fatal("HTTP request must not be sent for invalid parameters")
	})
	cases := []struct {
		name string
		args map[string]any
	}{
		{"flow without ids", map[string]any{"enterprise_id": 7, "view": "flow"}},
		{"topology without ids", map[string]any{"enterprise_id": 7, "view": "topology"}},
		{"state_id with topology", map[string]any{"enterprise_id": 7, "issue_type_id": 36, "state_id": 95}},
		{"usage without ids", map[string]any{"enterprise_id": 7, "include_usage": true}},
		{"invalid view", map[string]any{"enterprise_id": 7, "issue_type_id": 36, "view": "bogus"}},
		{"missing enterprise", map[string]any{"issue_type_id": 36}},
		{"non-positive state id", map[string]any{"enterprise_id": 7, "issue_type_id": 36, "view": "flow", "state_id": 0}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result := call(t, GetIssueTypeWorkflowHandleFunc, testCase.args)
			if !result.IsError {
				t.Fatalf("expected error, got %s", resultText(t, result))
			}
		})
	}
}

func TestListIssueStatesMapsFilters(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/7/issue_states" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		query := request.URL.Query()
		if query.Get("issue_type_id") != "36,2" || query.Get("search") != "待" || query.Get("issue_type_category") != "task" || query.Get("page") != "2" || query.Get("per_page") != "10" {
			t.Errorf("query = %v", query)
		}
		writeJSON(w, `{"total_count":1,"data":[{"id":95,"title":"待办","color":"#fe7300","icon":"icon-task-state-21","command":"","serial":3,
			"issue_types":[{"id":36,"title":"需求","ident":"requirement","category":"feature","is_system":true}],"created_at":"2017-09-28T12:01:04+08:00","updated_at":"2021-08-10T16:52:06+08:00"}]}`)
	})

	result := call(t, ListIssueStatesHandleFunc, map[string]any{
		"enterprise_id":       7,
		"search":              "待",
		"issue_type_ids":      []any{36, 2},
		"issue_type_category": "task",
		"page":                2,
		"per_page":            10,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["total_count"].(float64) != 1 {
		t.Fatalf("total_count = %v", out["total_count"])
	}
	state := out["data"].([]any)[0].(map[string]any)
	issueTypes := state["issue_types"].([]any)
	if len(issueTypes) != 1 || issueTypes[0].(map[string]any)["title"] != "需求" {
		t.Errorf("issue_types = %#v", issueTypes)
	}
}

func TestGetWorkflowPermissionContext(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/users":
			writeJSON(w, `{"id":7484706,"login":"JJ-H","username":"JJ-H","name":"JJ-H"}`)
		case "/7/auths":
			writeJSON(w, `{"setting_issue_type":true,"read_issue_type":true,"admin_enterprise":true,"setting_role":false,"read_role":true,"change_role":false,"read_issue":true,"create_issue":true}`)
		case "/7/basic_info":
			writeJSON(w, `{"modules":["workload","workflow_auth"],"member":{"id":7484706,"username":"JJ-H","name":"JJ-H","enterprise_roles":[{"id":10,"name":"超级管理员","ident":"super_admin"}]}}`)
		case "/7/enterprise_roles":
			if request.URL.Query().Get("per_page") != "100" {
				t.Errorf("roles query = %v", request.URL.Query())
			}
			writeJSON(w, `{"total_count":2,"data":[{"id":10,"name":"超级管理员","ident":"super_admin","is_system_default":true,"member_count":1},{"id":1002182,"name":"普通成员_","ident":"custom_role","is_system_default":false,"member_count":3}]}`)
		default:
			t.Errorf("unexpected path %s", request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, GetWorkflowPermissionContextHandleFunc, map[string]any{"enterprise_id": 7})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["can_manage_issue_types"] != true || out["is_enterprise_admin"] != true || out["workflow_auth_enabled"] != true {
		t.Errorf("permission result = %#v", out)
	}
	if out["can_read_roles"] != true || out["can_manage_roles"] != false {
		t.Errorf("role permissions = %#v", out)
	}
	roles := out["roles"].([]any)
	if len(roles) != 2 || roles[1].(map[string]any)["name"] != "普通成员_" {
		t.Errorf("roles = %#v", roles)
	}
	myRoles := out["my_roles"].([]any)
	if len(myRoles) != 1 || myRoles[0].(map[string]any)["id"].(float64) != 10 {
		t.Errorf("my_roles = %#v", myRoles)
	}
}

func TestGetWorkflowPermissionContextDegradesWhenBasicInfoFails(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/users":
			writeJSON(w, `{"id":7484706,"login":"JJ-H","username":"JJ-H","name":"JJ-H"}`)
		case "/7/auths":
			writeJSON(w, `{"setting_issue_type":false,"admin_enterprise":false}`)
		case "/7/basic_info":
			w.WriteHeader(http.StatusInternalServerError)
			writeJSON(w, `{"message":"boom"}`)
		case "/7/enterprise_roles":
			writeJSON(w, `{"total_count":1,"data":[{"id":6,"name":"普通成员","ident":"member"}]}`)
		case "/7/members/7484706":
			writeJSON(w, `{"id":7484706,"username":"JJ-H","enterprise_roles":[{"id":6,"name":"普通成员","ident":"member"}]}`)
		case "/7/enterprise_roles/10":
			w.WriteHeader(http.StatusForbidden)
			writeJSON(w, `{"message":"无权限查看企业角色"}`)
		default:
			t.Errorf("unexpected path %s", request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, GetWorkflowPermissionContextHandleFunc, map[string]any{"enterprise_id": 7, "role_id": 10})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["workflow_auth_enabled"] != nil {
		t.Errorf("workflow_auth_enabled = %#v, want null", out["workflow_auth_enabled"])
	}
	if out["modules_known"] != false {
		t.Errorf("modules_known = %v", out["modules_known"])
	}
	if out["role_detail"] != nil {
		t.Errorf("role_detail = %#v, want null", out["role_detail"])
	}
	if out["can_manage_issue_types"] != false {
		t.Errorf("can_manage_issue_types = %v", out["can_manage_issue_types"])
	}
	myRoles := out["my_roles"].([]any)
	if len(myRoles) != 1 || myRoles[0].(map[string]any)["id"].(float64) != 6 {
		t.Errorf("my_roles = %#v", myRoles)
	}
	warnings := out["warnings"].([]any)
	joined := ""
	for _, warning := range warnings {
		joined += warning.(string) + "\n"
	}
	for _, want := range []string{"could not be determined", "read_role", "cannot manage issue types"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %s", want, joined)
		}
	}
}

func TestGetIssueTypeWorkflowCanvas(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/7/issue_types/36/workflow" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
			"issue_states":[{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0}],
			"relations":[],"start_state_ids":[95],
			"canvas":{"nodes":[{"id":"95","position":{"x":1,"y":2}}],"edges":[]}}`)
	})
	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id":  7,
		"issue_type_id":  36,
		"include_canvas": true,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	item := out["items"].([]any)[0].(map[string]any)
	canvas, ok := item["canvas"].(map[string]any)
	if !ok {
		t.Fatalf("canvas missing: %#v", item)
	}
	nodes := canvas["nodes"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["id"] != "95" {
		t.Errorf("canvas nodes = %#v", nodes)
	}
}

func TestGetIssueTypeWorkflowAuthLookupFailureDegrades(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
					{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
					{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
				],
				"relations":[{"current_state_id":95,"next_state_id":96,"has_auth":true,"title":"确认"}],
				"start_state_ids":[]}`)
		case "/7/issue_types/36/workflow/auths":
			w.WriteHeader(http.StatusInternalServerError)
			writeJSON(w, `{"message":"boom"}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"include_auths": true,
	})
	if result.IsError {
		t.Fatalf("result should degrade gracefully: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	item := out["items"].([]any)[0].(map[string]any)
	warnings := item["warnings"].([]any)
	found := false
	for _, warning := range warnings {
		if strings.Contains(warning.(string), "failed to load auths") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %#v", warnings)
	}
}

func TestGetWorkflowPermissionContextRoleDetail(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/users":
			writeJSON(w, `{"id":1,"login":"admin","username":"admin","name":"Admin"}`)
		case "/7/auths":
			writeJSON(w, `{"setting_issue_type":true,"read_role":true,"admin_enterprise":true}`)
		case "/7/basic_info":
			writeJSON(w, `{"modules":["workflow_auth"],"member":{"id":1,"enterprise_roles":[{"id":10,"name":"管理员"}]}}`)
		case "/7/enterprise_roles":
			writeJSON(w, `{"total_count":1,"data":[{"id":10,"name":"管理员","ident":"admin"}]}`)
		case "/7/enterprise_roles/10":
			writeJSON(w, `{"id":10,"name":"管理员","ident":"admin","is_system_default":true,"is_admin":true,"admin_rules":{"issue_type_status":{"read":true,"setting":true}}}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, GetWorkflowPermissionContextHandleFunc, map[string]any{
		"enterprise_id": 7,
		"role_id":       10,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	detail, ok := out["role_detail"].(map[string]any)
	if !ok || detail["is_admin"] != true {
		t.Fatalf("role_detail = %#v", out["role_detail"])
	}
	rules := detail["admin_rules"].(map[string]any)
	issueTypeRules := rules["issue_type_status"].(map[string]any)
	if issueTypeRules["setting"] != true {
		t.Errorf("admin_rules = %#v", rules)
	}
}

func TestGetIssueTypeWorkflowSummaryMultipleIDsFetchesEachType(t *testing.T) {
	calls := make([]string, 0)
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		calls = append(calls, request.Method+" "+request.URL.Path)
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":true},
				"issue_states":[{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0}],
				"relations":[],"start_state_ids":[95]}`)
		case "/7/issue_types/494986/workflow":
			writeJSON(w, `{"issue_type":{"id":494986,"title":"工作项","category":"feature","is_system":false},
				"issue_states":[{"id":119246,"title":"待确认","serial":0,"category":"open","state_to_any":1}],
				"relations":[],"start_state_ids":[]}`)
		default:
			t.Errorf("unexpected request %s %s (must not use /workflow/list filtering)", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id":  7,
		"issue_type_ids": []any{36, 494986},
		"view":           "summary",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	items := out["items"].([]any)
	if len(items) != 2 || out["total_count"].(float64) != 2 {
		t.Fatalf("items = %d, total = %v; calls=%#v", len(items), out["total_count"], calls)
	}
	first := items[0].(map[string]any)
	second := items[1].(map[string]any)
	if first["issue_type"].(map[string]any)["id"].(float64) != 36 || second["issue_type"].(map[string]any)["id"].(float64) != 494986 {
		t.Errorf("items order/ids = %#v / %#v", first["issue_type"], second["issue_type"])
	}
	if len(calls) != 2 {
		t.Errorf("calls = %#v", calls)
	}
}

func TestGetIssueTypeWorkflowSummaryWithAuthsUpgradesToTopology(t *testing.T) {
	var sawAuths bool
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
					{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
					{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
				],
				"relations":[{"current_state_id":96,"next_state_id":97,"has_auth":true,"title":"确认后上线"}],
				"start_state_ids":[]}`)
		case "/7/issue_types/36/workflow/auths":
			sawAuths = true
			writeJSON(w, `[{"auth_type":"enterprise_role","auth_id":10,"desc":"发布角色"}]`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id":  7,
		"issue_type_ids": []any{36},
		"view":           "summary",
		"include_auths":  true,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	if !sawAuths {
		t.Fatal("auths were not fetched for summary+include_auths")
	}
	out := resultJSON(t, result)
	item := out["items"].([]any)[0].(map[string]any)
	relations, ok := item["relations"].([]any)
	if !ok || len(relations) != 1 {
		t.Fatalf("relations = %#v", item["relations"])
	}
	relation := relations[0].(map[string]any)
	auths, ok := relation["auths"].([]any)
	if !ok || len(auths) != 1 || auths[0].(map[string]any)["desc"] != "发布角色" {
		t.Errorf("relation auths = %#v", relation["auths"])
	}
	warnings := out["warnings"].([]any)
	found := false
	for _, warning := range warnings {
		if strings.Contains(warning.(string), "upgraded to topology") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %#v", warnings)
	}
}

func TestGetIssueTypeWorkflowUsageFailureOmitsUsageCount(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
				"issue_states":[{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0}],
				"relations":[],"start_state_ids":[95]}`)
		case "/7/issue_types/36/state_used_statistics":
			w.WriteHeader(http.StatusInternalServerError)
			writeJSON(w, `{"message":"boom"}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, GetIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"include_usage": true,
	})
	if result.IsError {
		t.Fatalf("result should degrade gracefully: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	item := out["items"].([]any)[0].(map[string]any)
	state := item["states"].([]any)[0].(map[string]any)
	if _, ok := state["usage_count"]; ok {
		t.Errorf("usage_count must be omitted when stats lookup fails: %#v", state)
	}
}
