package workflows

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type nextStatesConfig struct {
	admin           bool
	modules         []string
	roles           []map[string]any
	userID          int
	issueProgramID  int
	auths           []map[string]any
	programAdmin    bool
	programAssignee int
	issueStateID    int
	workflow        map[string]any
}

func defaultNextStatesConfig() nextStatesConfig {
	return nextStatesConfig{
		modules:      []string{"workflow_auth"},
		roles:        []map[string]any{{"id": 10, "name": "发布角色", "ident": "custom_role"}},
		userID:       3,
		issueStateID: 96,
		auths:        []map[string]any{{"auth_type": "enterprise_role", "auth_id": 10, "desc": "发布角色"}},
		workflow: map[string]any{
			"issue_type": map[string]any{"id": 36, "title": "需求", "category": "feature"},
			"issue_states": []any{
				map[string]any{"id": 95, "title": "意向", "serial": 0, "category": "open", "state_to_any": 0},
				map[string]any{"id": 96, "title": "已确认", "serial": 1, "category": "open", "state_to_any": 0},
				map[string]any{"id": 97, "title": "已上线", "serial": 2, "category": "closed", "state_to_any": 0},
				map[string]any{"id": 98, "title": "已拒绝", "serial": 3, "category": "rejected", "state_to_any": 0},
			},
			"relations": []any{
				map[string]any{"current_state_id": 96, "next_state_id": 95, "has_auth": false, "title": "已确认 -> 意向"},
				map[string]any{"current_state_id": 96, "next_state_id": 97, "has_auth": true, "title": "已确认 -> 已上线"},
			},
			"start_state_ids": []any{},
		},
	}
}

func setupNextStatesServer(t *testing.T, cfg nextStatesConfig) *[]string {
	t.Helper()
	calls := make([]string, 0)
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		calls = append(calls, request.Method+" "+request.URL.Path)
		switch request.URL.Path {
		case "/7/issues/I9":
			if request.URL.Query().Get("qt") != "ident" {
				t.Errorf("issue detail qt = %q", request.URL.Query().Get("qt"))
			}
			writeJSONAny(t, w, map[string]any{
				"id": 35219806, "ident": "I9", "title": "样例工作项",
				"issue_state_id": cfg.issueStateID,
				"program_id":     cfg.issueProgramID,
				"state":          "open",
				"issue_type":     map[string]any{"id": 36, "title": "需求"},
				"issue_state":    map[string]any{"id": cfg.issueStateID, "title": "已确认"},
				"author":         map[string]any{"id": 1, "username": "author"},
				"assignee":       map[string]any{"id": 2, "username": "assignee"},
				"collaborators":  []any{map[string]any{"id": 3, "username": "collab"}},
			})
		case "/7/issue_types/36/workflow":
			writeJSONAny(t, w, cfg.workflow)
		case "/7/issue_types/36/workflow/auths":
			writeJSONAny(t, w, cfg.auths)
		case "/users":
			writeJSONAny(t, w, map[string]any{"id": cfg.userID, "username": "u", "name": "U"})
		case "/7/auths":
			writeJSONAny(t, w, map[string]any{"admin_enterprise": cfg.admin, "setting_issue_type": false})
		case "/7/basic_info":
			writeJSONAny(t, w, map[string]any{
				"modules": cfg.modules,
				"member":  map[string]any{"id": cfg.userID, "enterprise_roles": cfg.roles},
			})
		case "/7/programs/191/operate_auths":
			writeJSONAny(t, w, map[string]any{"admin_program": cfg.programAdmin})
		case "/7/programs/191":
			writeJSONAny(t, w, map[string]any{"id": 191, "assignee": map[string]any{"id": cfg.programAssignee}})
		case "/7/members/" + strings.TrimPrefix(request.URL.Path, "/7/members/"):
			writeJSONAny(t, w, map[string]any{"id": cfg.userID, "enterprise_roles": cfg.roles})
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return &calls
}

func writeJSONAny(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	body, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal test response: %v", err)
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(body)
}

func findStateEntry(entries []any, stateID float64) map[string]any {
	for _, item := range entries {
		entry := item.(map[string]any)
		if entry["state_id"].(float64) == stateID {
			return entry
		}
	}
	return nil
}

func TestListIssueNextStatesAvailableEnforced(t *testing.T) {
	setupNextStatesServer(t, defaultNextStatesConfig())

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["mode"] != "enforced" {
		t.Fatalf("mode = %v", out["mode"])
	}
	issue := out["issue"].(map[string]any)
	if issue["current_state"].(map[string]any)["id"].(float64) != 96 {
		t.Errorf("issue = %#v", issue)
	}
	available := out["available"].([]any)
	blocked := out["blocked"].([]any)
	if len(available) != 2 || len(blocked) != 1 {
		t.Fatalf("available=%#v blocked=%#v", available, blocked)
	}
	entry95 := findStateEntry(available, 95)
	if entry95 == nil || entry95["reason"] != "edge_no_auth" || entry95["requires_auth"] != false {
		t.Errorf("state 95 = %#v", entry95)
	}
	entry97 := findStateEntry(available, 97)
	if entry97 == nil || entry97["reason"] != "auth_matched" || entry97["requires_auth"] != true {
		t.Errorf("state 97 = %#v", entry97)
	}
	entry98 := findStateEntry(blocked, 98)
	if entry98 == nil || entry98["reason"] != "no_transition" || entry98["requires_auth"] != false {
		t.Errorf("state 98 = %#v", entry98)
	}
}

func TestListIssueNextStatesAvailableNoPermission(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.roles = []map[string]any{{"id": 11, "name": "其他角色", "ident": "custom_role"}}
	setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
		"mode":          "available",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	available := out["available"].([]any)
	blocked := out["blocked"].([]any)
	if findStateEntry(available, 97) != nil {
		t.Errorf("state 97 should not be available: %#v", available)
	}
	entry97 := findStateEntry(blocked, 97)
	if entry97 == nil || entry97["reason"] != "no_permission" || entry97["requires_auth"] != true {
		t.Fatalf("state 97 = %#v", entry97)
	}
	required, ok := entry97["required_auths"].([]any)
	if !ok || len(required) != 1 || required[0].(map[string]any)["auth_id"].(float64) != 10 {
		t.Errorf("required_auths = %#v", entry97["required_auths"])
	}
}

func TestListIssueNextStatesAvailableIdentityAuth(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.userID = 1 // author
	cfg.roles = []map[string]any{}
	cfg.auths = []map[string]any{{"auth_type": "issue_creator", "auth_id": 0, "desc": "工作项创建人"}}
	setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	entry97 := findStateEntry(out["available"].([]any), 97)
	if entry97 == nil || entry97["reason"] != "auth_matched" {
		t.Fatalf("state 97 = %#v; blocked=%#v", entry97, out["blocked"])
	}
}

func TestListIssueNextStatesAvailableAdminBypass(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.admin = true
	calls := setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["mode"] != "admin_bypass" {
		t.Fatalf("mode = %v", out["mode"])
	}
	available := out["available"].([]any)
	if len(available) != 3 || len(out["blocked"].([]any)) != 0 {
		t.Fatalf("available=%#v blocked=%#v", available, out["blocked"])
	}
	for _, id := range []float64{95, 97, 98} {
		entry := findStateEntry(available, id)
		if entry == nil || entry["reason"] != "admin_bypass" {
			t.Errorf("state %v = %#v", id, entry)
		}
	}
	for _, call := range *calls {
		if strings.Contains(call, "/workflow/auths") {
			t.Errorf("auths should not be fetched for admin bypass: %v", *calls)
			break
		}
	}
}

func TestListIssueNextStatesAvailableModuleDisabled(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.modules = []string{"workload"}
	setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["mode"] != "module_disabled" {
		t.Fatalf("mode = %v", out["mode"])
	}
	available := out["available"].([]any)
	if len(available) != 3 || len(out["blocked"].([]any)) != 0 {
		t.Fatalf("available=%#v blocked=%#v", available, out["blocked"])
	}
}

func TestListIssueNextStatesAvailableProjectOwnerBypass(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.issueProgramID = 191
	cfg.programAdmin = true
	cfg.programAssignee = cfg.userID
	setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["mode"] != "project_owner_bypass" {
		t.Fatalf("mode = %v", out["mode"])
	}
	if len(out["available"].([]any)) != 3 {
		t.Fatalf("available = %#v", out["available"])
	}
}

func TestListIssueNextStatesRawMode(t *testing.T) {
	calls := make([]string, 0)
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		calls = append(calls, request.Method+" "+request.URL.Path)
		if request.Method != http.MethodGet || request.URL.Path != "/7/issues/I9/issue_states" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if request.URL.Query().Get("qt") != "ident" {
			t.Errorf("qt = %q", request.URL.Query().Get("qt"))
		}
		writeJSON(w, `{"total_count":1,"data":[{"id":96,"title":"已确认","state":"open"}]}`)
	})

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
		"mode":          "raw",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	if len(calls) != 1 {
		t.Fatalf("calls = %#v", calls)
	}
	out := resultJSON(t, result)
	if out["total_count"].(float64) != 1 {
		t.Errorf("result = %#v", out)
	}
	data := out["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["id"].(float64) != 96 {
		t.Errorf("data = %#v", data)
	}
}

func TestListIssueNextStatesStateToAny(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.workflow = map[string]any{
		"issue_type": map[string]any{"id": 36, "title": "需求", "category": "feature"},
		"issue_states": []any{
			map[string]any{"id": 95, "title": "意向", "serial": 0, "category": "open", "state_to_any": 0},
			map[string]any{"id": 96, "title": "已确认", "serial": 1, "category": "open", "state_to_any": 1},
			map[string]any{"id": 97, "title": "已上线", "serial": 2, "category": "closed", "state_to_any": 0},
			map[string]any{"id": 98, "title": "已拒绝", "serial": 3, "category": "rejected", "state_to_any": 0},
		},
		"relations": []any{
			map[string]any{"current_state_id": 96, "next_state_id": 97, "has_auth": false, "title": "96 -> 97"},
		},
		"start_state_ids": []any{},
	}
	setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if len(out["blocked"].([]any)) != 0 {
		t.Fatalf("blocked = %#v", out["blocked"])
	}
	available := out["available"].([]any)
	entry95 := findStateEntry(available, 95)
	if entry95 == nil || entry95["reason"] != "state_to_any" {
		t.Errorf("state 95 = %#v", entry95)
	}
	entry97 := findStateEntry(available, 97)
	if entry97 == nil || entry97["reason"] != "edge_no_auth" {
		t.Errorf("state 97 = %#v", entry97)
	}
	entry98 := findStateEntry(available, 98)
	if entry98 == nil || entry98["reason"] != "state_to_any" {
		t.Errorf("state 98 = %#v", entry98)
	}
}

func TestListIssueNextStatesAvailableFallsBackToRawOnDetailForbidden(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issues/I9":
			w.WriteHeader(http.StatusForbidden)
			writeJSON(w, `{"message":"没有权限阅读任务"}`)
		case "/7/issues/I9/issue_states":
			writeJSON(w, `{"total_count":1,"data":[{"id":96,"title":"已确认","state":"open"}]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["mode"] != "raw_fallback" {
		t.Fatalf("mode = %v, want raw_fallback", out["mode"])
	}
	if out["total_count"].(float64) != 1 {
		t.Errorf("total_count = %v", out["total_count"])
	}
	data := out["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["id"].(float64) != 96 {
		t.Errorf("data = %#v", data)
	}
	warnings := out["warnings"].([]any)
	if len(warnings) != 1 || !strings.Contains(warnings[0].(string), "403") {
		t.Errorf("warnings = %#v", warnings)
	}
}

func TestListIssueNextStatesProjectSettingPermissionIsNotOwnerBypass(t *testing.T) {
	cfg := defaultNextStatesConfig()
	cfg.issueProgramID = 191
	cfg.programAdmin = true
	cfg.programAssignee = 999 // another user is the project assignee
	setupNextStatesServer(t, cfg)

	result := call(t, ListIssueNextStatesHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "I9",
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["mode"] != "enforced" {
		t.Fatalf("mode = %v, want enforced (admin_program without assignee must not bypass)", out["mode"])
	}
	if len(out["blocked"].([]any)) != 1 {
		t.Fatalf("blocked = %#v", out["blocked"])
	}
}
