package workflows

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func currentWorkflowJSON() string {
	return `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":true},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
		],
		"relations":[
			{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"确认"},
			{"current_state_id":96,"next_state_id":97,"has_auth":false,"title":"上线"},
			{"current_state_id":97,"next_state_id":95,"has_auth":false,"title":"重开"}
		],
		"start_state_ids":[95]}`
}

func updatedWorkflowJSON() string {
	return `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":true},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
			{"id":500,"title":"待验收","serial":3,"category":"progressing","state_to_any":0},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
		],
		"relations":[
			{"current_state_id":500,"next_state_id":97,"has_auth":true,"title":"验收通过"}
		],
		"start_state_ids":[95]}`
}

func TestUpdateIssueTypeWorkflowDryRunPlanAndDiff(t *testing.T) {
	writes := 0
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet {
			writes++
			t.Errorf("dry_run must not write: %s %s", request.Method, request.URL.Path)
		}
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, currentWorkflowJSON())
		case "/7/issue_states":
			if request.URL.Query().Get("search") != "待验收" {
				t.Errorf("state pool search = %v", request.URL.Query())
			}
			writeJSON(w, `{"total_count":0,"data":[]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 96},
			map[string]any{"title": "待验收", "create": true, "category": "progressing", "icon": "icon-task-state-23"},
			map[string]any{"id": 97},
		},
		"transitions": []any{
			map[string]any{"from": "待验收", "to": 97, "title": "验收通过"},
			map[string]any{"from": 95, "to": 96},
		},
		"start_state": 95,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	if writes != 0 {
		t.Fatalf("writes = %d, want 0 (dry_run must not write)", writes)
	}
	out := resultJSON(t, result)
	if out["dry_run"] != true {
		t.Fatalf("dry_run = %v", out["dry_run"])
	}
	plan := out["plan"].(map[string]any)
	createStates := plan["create_states"].([]any)
	if len(createStates) != 1 {
		t.Fatalf("create_states = %#v", createStates)
	}
	created := createStates[0].(map[string]any)
	if created["title"] != "待验收" || created["icon"] != "icon-task-state-23" || created["color"] != "#0086D6" {
		t.Errorf("create_states[0] = %#v", created)
	}
	update := plan["workflow_update"].(map[string]any)
	ids := update["issue_state_ids"].([]any)
	if len(ids) != 4 || ids[0].(float64) != 95 || ids[1].(float64) != 96 || ids[2] != "<new:待验收>" || ids[3].(float64) != 97 {
		t.Errorf("issue_state_ids = %#v", ids)
	}
	settings := update["issue_state_settings"].([]any)
	if len(settings) != 4 {
		t.Fatalf("settings = %#v", settings)
	}
	if settings[2].(map[string]any)["issue_state_id"] != "<new:待验收>" || settings[2].(map[string]any)["category"] != "progressing" {
		t.Errorf("settings[2] = %#v", settings[2])
	}
	relations := update["relations"].([]any)
	if len(relations) != 2 {
		t.Fatalf("relations = %#v", relations)
	}
	firstRel := relations[0].(map[string]any)
	if firstRel["current_state_id"] != "<new:待验收>" || firstRel["next_state_id"].(float64) != 97 || firstRel["title"] != "验收通过" {
		t.Errorf("relations[0] = %#v", firstRel)
	}
	secondRel := relations[1].(map[string]any)
	if secondRel["current_state_id"].(float64) != 95 || secondRel["next_state_id"].(float64) != 96 || secondRel["title"] != "确认" {
		t.Errorf("relations[1] = %#v (existing title should be preserved)", secondRel)
	}
	if update["start_issue_state_id"].(float64) != 95 {
		t.Errorf("start_issue_state_id = %v", update["start_issue_state_id"])
	}
	diff := out["diff"].(map[string]any)
	if len(diff["states_added"].([]any)) != 1 {
		t.Errorf("states_added = %#v", diff["states_added"])
	}
	if len(diff["states_removed"].([]any)) != 0 {
		t.Errorf("states_removed = %#v", diff["states_removed"])
	}
	if diff["relations_before"].(float64) != 3 || diff["relations_after"].(float64) != 2 {
		t.Errorf("relations before/after = %v/%v", diff["relations_before"], diff["relations_after"])
	}
	added := diff["relations_added"].([]any)
	if len(added) != 1 || added[0].(map[string]any)["from"] != "<new:待验收>" {
		t.Errorf("relations_added = %#v", added)
	}
	removed := diff["relations_removed"].([]any)
	if len(removed) != 2 {
		t.Errorf("relations_removed = %#v", removed)
	}
	startDiff := diff["start_state"].(map[string]any)
	if startDiff["from"].([]any)[0].(float64) != 95 || startDiff["to"].([]any)[0].(float64) != 95 {
		t.Errorf("start_state diff = %#v", startDiff)
	}
}

func TestUpdateIssueTypeWorkflowApplyCreatesStateAndAuths(t *testing.T) {
	applied := false
	var createdPayloads []map[string]any
	var workflowPut map[string]any
	var requestLog []string
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		requestLog = append(requestLog, request.Method+" "+request.URL.Path)
		switch {
		case request.URL.Path == "/7/basic_info" && request.Method == http.MethodGet:
			writeJSON(w, `{"modules":["workflow_auth"],"member":{"id":1,"enterprise_roles":[{"id":10,"name":"管理员"}]}}`)
		case request.URL.Path == "/7/enterprise_roles" && request.Method == http.MethodGet:
			writeJSON(w, `{"total_count":1,"data":[{"id":10,"name":"管理员","ident":"admin"}]}`)
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			if applied {
				writeJSON(w, updatedWorkflowJSON())
			} else {
				writeJSON(w, currentWorkflowJSON())
			}
		case request.URL.Path == "/7/issue_states" && request.Method == http.MethodGet:
			writeJSON(w, `{"total_count":0,"data":[]}`)
		case request.URL.Path == "/7/issue_states" && request.Method == http.MethodPost:
			body := map[string]any{}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode create state body: %v", err)
			}
			createdPayloads = append(createdPayloads, body)
			writeJSON(w, `{"id":500,"title":"待验收","icon":"icon-task-state-23","color":"#0086D6"}`)
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodPut:
			body := map[string]any{}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode workflow body: %v", err)
			}
			workflowPut = body
			applied = true
			w.WriteHeader(http.StatusNoContent)
		case request.URL.Path == "/7/issue_types/36/workflow/auths" && request.Method == http.MethodGet:
			writeJSON(w, `[{"auth_type":"enterprise_role","auth_id":10,"desc":"管理员"}]`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 96},
			map[string]any{"title": "待验收", "create": true, "category": "progressing"},
			map[string]any{"id": 97},
		},
		"transitions": []any{
			map[string]any{"from": "待验收", "to": 97, "title": "验收通过", "auths": []any{map[string]any{"auth_type": "enterprise_role", "auth_id": 10}}},
		},
		"start_state": 95,
		"dry_run":     false,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["dry_run"] != false || out["ok"] != true {
		t.Fatalf("result = %#v", out)
	}
	verification := out["verification"].(map[string]any)
	if verification["verified"] != true {
		t.Fatalf("verification = %#v; warnings=%#v", verification, out["warnings"])
	}
	created := out["created_states"].([]any)
	if len(created) != 1 || created[0].(map[string]any)["id"].(float64) != 500 {
		t.Errorf("created_states = %#v", created)
	}
	if len(createdPayloads) != 1 {
		t.Fatalf("create state payloads = %#v", createdPayloads)
	}
	if createdPayloads[0]["title"] != "待验收" || createdPayloads[0]["icon"] != "icon-task-state-25" || createdPayloads[0]["color"] != "#0086D6" {
		t.Errorf("create state payload = %#v", createdPayloads[0])
	}

	// PUT workflow body assertions.
	if workflowPut == nil {
		t.Fatal("workflow PUT was not called")
	}
	ids := workflowPut["issue_state_ids"].([]any)
	if len(ids) != 4 || ids[0].(float64) != 95 || ids[1].(float64) != 96 || ids[2].(float64) != 500 || ids[3].(float64) != 97 {
		t.Errorf("issue_state_ids = %#v", ids)
	}
	settings := workflowPut["issue_state_settings"].([]any)
	if len(settings) != 4 {
		t.Fatalf("issue_state_settings = %#v", settings)
	}
	if settings[2].(map[string]any)["issue_state_id"].(float64) != 500 || settings[2].(map[string]any)["category"] != "progressing" {
		t.Errorf("settings[2] = %#v", settings[2])
	}
	relations := workflowPut["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	relation := relations[0].(map[string]any)
	if relation["current_state_id"].(float64) != 500 || relation["next_state_id"].(float64) != 97 || relation["title"] != "验收通过" {
		t.Errorf("relation = %#v", relation)
	}
	auths := relation["auths"].([]any)
	if len(auths) != 1 || auths[0].(map[string]any)["auth_type"] != "enterprise_role" || auths[0].(map[string]any)["auth_id"].(float64) != 10 {
		t.Errorf("relation auths = %#v", auths)
	}
	if workflowPut["start_issue_state_id"].(float64) != 95 {
		t.Errorf("start_issue_state_id = %v", workflowPut["start_issue_state_id"])
	}
	if _, ok := workflowPut["approval_settings"]; ok {
		t.Errorf("approval_settings must not be sent")
	}
	if _, ok := workflowPut["program_id"]; ok {
		t.Errorf("program_id must not be sent")
	}
}

func TestUpdateIssueTypeWorkflowRejectsAuthsWhenModuleDisabled(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/7/basic_info" {
			writeJSON(w, `{"modules":["workload"]}`)
			return
		}
		t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions": []any{
			map[string]any{"from": 95, "to": 96, "auths": []any{map[string]any{"auth_type": "issue_assignee", "auth_id": 0}}},
		},
	})
	if !result.IsError || !strings.Contains(resultText(t, result), "workflow_auth") {
		t.Fatalf("expected workflow_auth error, got %s", resultText(t, result))
	}
}

func TestUpdateIssueTypeWorkflowRejectsRemovingUsedState(t *testing.T) {
	var putCalled bool
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			writeJSON(w, currentWorkflowJSON())
		case request.URL.Path == "/7/issue_types/36/state_used_statistics":
			writeJSON(w, `{"96":5}`)
		case request.Method == http.MethodPut:
			putCalled = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 97},
		},
	})
	if !result.IsError || !strings.Contains(resultText(t, result), "cannot remove states") {
		t.Fatalf("expected used-state error, got %s", resultText(t, result))
	}
	if putCalled {
		t.Fatal("PUT workflow must not be called when removing a used state")
	}
}

func TestUpdateIssueTypeWorkflowRejectsEnterpriseRoleAuthID(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/basic_info":
			writeJSON(w, `{"modules":["workflow_auth"]}`)
		case "/7/enterprise_roles":
			writeJSON(w, `{"total_count":1,"data":[{"id":10,"name":"管理员","ident":"admin"}]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions": []any{
			map[string]any{"from": 95, "to": 96, "auths": []any{map[string]any{"auth_type": "enterprise_role", "auth_id": 999}}},
		},
	})
	if !result.IsError || !strings.Contains(resultText(t, result), "does not exist") {
		t.Fatalf("expected invalid enterprise_role error, got %s", resultText(t, result))
	}
}

func TestUpdateIssueTypeWorkflowValidationTable(t *testing.T) {
	// Cases that need the current workflow GET.
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			writeJSON(w, currentWorkflowJSON())
		case request.URL.Path == "/7/issue_types/36/state_used_statistics" && request.Method == http.MethodGet:
			writeJSON(w, `{}`)
		case request.URL.Path == "/7/basic_info" && request.Method == http.MethodGet:
			writeJSON(w, `{"modules":["workflow_auth"]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			name: "nothing to update",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36},
			want: "Nothing to update",
		},
		{
			name: "new state missing category",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36, "states": []any{map[string]any{"title": "X", "create": true}}},
			want: "requires category",
		},
		{
			name: "unknown transition target",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36, "transitions": []any{map[string]any{"from": 95, "to": "不存在"}}},
			want: "not part of the target state set",
		},
		{
			name: "start state not open",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36, "start_state": 97},
			want: "open-category",
		},
		{
			name: "missing open category after replacement",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36, "states": []any{map[string]any{"id": 96}, map[string]any{"id": 97}}},
			want: "must keep at least one state of each category",
		},
		{
			name: "transition_auths edge not listed in transitions",
			args: map[string]any{
				"enterprise_id": 7,
				"issue_type_id": 36,
				"transitions":   []any{map[string]any{"from": 95, "to": 96}},
				"transition_auths": []any{
					map[string]any{"current_state_id": 95, "next_state_id": 97, "auths": []any{}},
				},
			},
			want: "not listed in transitions[]",
		},
		{
			name: "update existing with icon rejected",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36, "states": []any{map[string]any{"id": 95, "icon": "x"}}},
			want: "only used with create=true",
		},
		{
			name: "duplicate transition",
			args: map[string]any{"enterprise_id": 7, "issue_type_id": 36, "transitions": []any{map[string]any{"from": 95, "to": 96}, map[string]any{"from": 95, "to": 96}}},
			want: "duplicate transition",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result := call(t, UpdateIssueTypeWorkflowHandleFunc, testCase.args)
			if !result.IsError || !strings.Contains(resultText(t, result), testCase.want) {
				t.Fatalf("got %q, want error containing %q", resultText(t, result), testCase.want)
			}
		})
	}
}

func TestUpdateIssueTypeWorkflowTransitionAuthsOnly(t *testing.T) {
	authUpdated := false
	var putPaths []string
	var authBody map[string]any
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/7/basic_info":
			writeJSON(w, `{"modules":["workflow_auth"]}`)
		case request.URL.Path == "/7/enterprise_roles":
			writeJSON(w, `{"total_count":1,"data":[{"id":10,"name":"管理员","ident":"admin"}]}`)
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
					{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
					{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
				],
				"relations":[{"current_state_id":95,"next_state_id":96,"has_auth":true,"title":"确认"}],
				"start_state_ids":[]}`)
		case request.URL.Path == "/7/issue_types/36/workflow/auths" && request.Method == http.MethodGet:
			if authUpdated {
				writeJSON(w, `[{"auth_type":"enterprise_role","auth_id":10,"desc":"管理员"}]`)
			} else {
				writeJSON(w, `[{"auth_type":"enterprise_role","auth_id":11,"desc":"旧角色"}]`)
			}
		case request.URL.Path == "/7/issue_types/36/workflow/auths" && request.Method == http.MethodPut:
			putPaths = append(putPaths, request.URL.Path)
			if err := json.NewDecoder(request.Body).Decode(&authBody); err != nil {
				t.Fatalf("decode auth body: %v", err)
			}
			authUpdated = true
			w.WriteHeader(http.StatusNoContent)
		case request.Method == http.MethodPut:
			putPaths = append(putPaths, request.URL.Path)
			t.Errorf("PUT workflow should not be called for transition_auths-only")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transition_auths": []any{
			map[string]any{"current_state_id": 95, "next_state_id": 96, "auths": []any{map[string]any{"auth_type": "enterprise_role", "auth_id": 10}}},
		},
		"dry_run": false,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	if len(putPaths) != 1 || !strings.HasSuffix(putPaths[0], "/workflow/auths") {
		t.Fatalf("put paths = %#v", putPaths)
	}
	if authBody["current_state_id"].(float64) != 95 || authBody["next_state_id"].(float64) != 96 {
		t.Errorf("auth body = %#v", authBody)
	}
	auths := authBody["auths"].([]any)
	if len(auths) != 1 || auths[0].(map[string]any)["auth_id"].(float64) != 10 {
		t.Errorf("auths = %#v", auths)
	}
	out := resultJSON(t, result)
	verification := out["verification"].(map[string]any)
	if verification["verified"] != true {
		t.Fatalf("verification = %#v; warnings = %#v", verification, out["warnings"])
	}
}

func TestManageIssueTypeActions(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		var body map[string]any
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPost || request.URL.Path != "/7/issue_types" {
				t.Errorf("request = %s %s", request.Method, request.URL.Path)
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			writeJSON(w, `{"id":88,"title":"运维工单","category":"task"}`)
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id":         7,
			"action":                "create",
			"title":                 "运维工单",
			"category":              "task",
			"description":           "desc",
			"issue_state_ids":       []any{1, 2, 3},
			"progressing_state_ids": []any{2},
			"closed_state_ids":      []any{3},
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if body["title"] != "运维工单" || body["category"] != "task" || body["description"] != "desc" {
			t.Errorf("body = %#v", body)
		}
		if body["state_ids"] != "1,2,3" || body["progressing_ids"] != "2" || body["closed_ids"] != "3" {
			t.Errorf("state list mapping = %#v", body)
		}
		if _, ok := body["rejected_ids"]; ok {
			t.Errorf("rejected_ids should be omitted when not provided")
		}
		out := resultJSON(t, result)
		if out["issue_type"].(map[string]any)["id"].(float64) != 88 || !strings.Contains(out["notice"].(string), "state_to_any") {
			t.Errorf("result = %#v", out)
		}
	})

	t.Run("update basic fields only", func(t *testing.T) {
		var body map[string]any
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPut || request.URL.Path != "/7/issue_types/88" {
				t.Errorf("request = %s %s", request.Method, request.URL.Path)
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			writeJSON(w, `{"id":88,"title":"新名称"}`)
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id": 7,
			"action":        "update",
			"issue_type_id": 88,
			"title":         "新名称",
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if body["title"] != "新名称" || len(body) != 1 {
			t.Errorf("body = %#v", body)
		}
	})

	t.Run("update rejects state ids", func(t *testing.T) {
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			t.Fatal("HTTP request must not be sent")
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id":   7,
			"action":          "update",
			"issue_type_id":   88,
			"issue_state_ids": []any{1, 2},
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "update_issue_type_workflow") {
			t.Fatalf("expected error, got %s", resultText(t, result))
		}
	})

	t.Run("copy", func(t *testing.T) {
		var body map[string]any
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPost || request.URL.Path != "/7/issue_types/88/copy" {
				t.Errorf("request = %s %s", request.Method, request.URL.Path)
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			writeJSON(w, `{"id":89,"title":"运维工单副本"}`)
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id": 7,
			"action":        "copy",
			"issue_type_id": 88,
			"title":         "运维工单副本",
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if body["title"] != "运维工单副本" {
			t.Errorf("body = %#v", body)
		}
	})

	t.Run("delete", func(t *testing.T) {
		var deleted bool
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			switch {
			case request.Method == http.MethodGet && request.URL.Path == "/7/issue_types/enterprise_issue_types":
				writeJSON(w, `{"total_count":2,"data":[{"id":88,"title":"运维工单","is_system":false,"is_anyissue_using":false},{"id":89,"title":"缺陷","is_system":false,"is_anyissue_using":false}]}`)
			case request.Method == http.MethodDelete && request.URL.Path == "/7/issue_types/88":
				deleted = true
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			}
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id": 7,
			"action":        "delete",
			"issue_type_id": 88,
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if !deleted {
			t.Fatal("DELETE was not called")
		}
		out := resultJSON(t, result)
		if out["ok"] != true || out["deleted"] != true || out["issue_type_id"].(float64) != 88 {
			t.Errorf("result = %#v", out)
		}
	})

	t.Run("delete precheck blocks used type", func(t *testing.T) {
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method == http.MethodGet && request.URL.Path == "/7/issue_types/enterprise_issue_types" {
				writeJSON(w, `{"total_count":2,"data":[{"id":88,"title":"运维工单","is_system":false,"is_anyissue_using":true},{"id":89,"title":"缺陷"}]}`)
				return
			}
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id": 7,
			"action":        "delete",
			"issue_type_id": 88,
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "used by one or more issues") {
			t.Fatalf("expected used-type error, got %s", resultText(t, result))
		}
	})

	t.Run("delete precheck blocks last type", func(t *testing.T) {
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method == http.MethodGet && request.URL.Path == "/7/issue_types/enterprise_issue_types" {
				writeJSON(w, `{"total_count":1,"data":[{"id":88,"title":"运维工单","is_system":false,"is_anyissue_using":false}]}`)
				return
			}
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id": 7,
			"action":        "delete",
			"issue_type_id": 88,
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "at least one issue type must remain") {
			t.Fatalf("expected last-type error, got %s", resultText(t, result))
		}
	})

	t.Run("create validates category subsets", func(t *testing.T) {
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			t.Errorf("HTTP request must not be sent for invalid state subsets")
			w.WriteHeader(http.StatusInternalServerError)
		})
		result := call(t, ManageIssueTypeHandleFunc, map[string]any{
			"enterprise_id":         7,
			"action":                "create",
			"title":                 "运维工单",
			"issue_state_ids":       []any{1, 2},
			"progressing_state_ids": []any{3},
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "not in issue_state_ids") {
			t.Fatalf("expected subset error, got %s", resultText(t, result))
		}
	})
}

func TestManageIssueStateActions(t *testing.T) {
	t.Run("create", func(t *testing.T) {
		var body map[string]any
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPost || request.URL.Path != "/7/issue_states" {
				t.Errorf("request = %s %s", request.Method, request.URL.Path)
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			writeJSON(w, `{"id":101,"title":"待验收","icon":"icon-task-state-21","color":"#4a90e2"}`)
		})
		result := call(t, ManageIssueStateHandleFunc, map[string]any{
			"enterprise_id": 7,
			"action":        "create",
			"title":         "待验收",
			"icon":          "icon-task-state-21",
			"color":         "#4a90e2",
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if body["title"] != "待验收" || body["icon"] != "icon-task-state-21" || body["color"] != "#4a90e2" {
			t.Errorf("body = %#v", body)
		}
		out := resultJSON(t, result)
		if out["issue_state"].(map[string]any)["id"].(float64) != 101 {
			t.Errorf("result = %#v", out)
		}
	})

	t.Run("update requires title and icon", func(t *testing.T) {
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			t.Fatal("HTTP request must not be sent")
		})
		result := call(t, ManageIssueStateHandleFunc, map[string]any{
			"enterprise_id":  7,
			"action":         "update",
			"issue_state_id": 5,
			"title":          "新名称",
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "icon") {
			t.Fatalf("expected icon error, got %s", resultText(t, result))
		}
	})

	t.Run("update", func(t *testing.T) {
		var body map[string]any
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.Method != http.MethodPut || request.URL.Path != "/7/issue_states/5" {
				t.Errorf("request = %s %s", request.Method, request.URL.Path)
			}
			if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			writeJSON(w, `{"id":5}`)
		})
		result := call(t, ManageIssueStateHandleFunc, map[string]any{
			"enterprise_id":  7,
			"action":         "update",
			"issue_state_id": 5,
			"title":          "新名称",
			"icon":           "icon-task-state-21",
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if body["title"] != "新名称" || body["icon"] != "icon-task-state-21" {
			t.Errorf("body = %#v", body)
		}
	})

	t.Run("delete pre-check blocks referenced state", func(t *testing.T) {
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			if request.URL.Path == "/7/issue_states/5" && request.Method == http.MethodGet {
				writeJSON(w, `{"id":5,"title":"旧状态","types_using":true,"issues_using":false}`)
				return
			}
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		})
		result := call(t, ManageIssueStateHandleFunc, map[string]any{
			"enterprise_id":  7,
			"action":         "delete",
			"issue_state_id": 5,
		})
		if !result.IsError || !strings.Contains(resultText(t, result), "referenced by one or more issue types") {
			t.Fatalf("expected reference error, got %s", resultText(t, result))
		}
	})

	t.Run("delete", func(t *testing.T) {
		var deleted bool
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			switch {
			case request.URL.Path == "/7/issue_states/5" && request.Method == http.MethodGet:
				writeJSON(w, `{"id":5,"title":"旧状态","types_using":false,"issues_using":false}`)
			case request.URL.Path == "/7/issue_states/5" && request.Method == http.MethodDelete:
				deleted = true
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			}
		})
		result := call(t, ManageIssueStateHandleFunc, map[string]any{
			"enterprise_id":  7,
			"action":         "delete",
			"issue_state_id": 5,
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		if !deleted {
			t.Fatal("DELETE was not called")
		}
		out := resultJSON(t, result)
		if out["ok"] != true || out["deleted"] != true {
			t.Errorf("result = %#v", out)
		}
	})
}

func TestUpdateIssueTypeWorkflowAddsExistingStateFromPool(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, currentWorkflowJSON())
		case "/7/issue_states":
			if request.URL.Query().Get("search") != "新状态" {
				t.Errorf("search = %v", request.URL.Query())
			}
			writeJSON(w, `{"total_count":1,"data":[{"id":120,"title":"新状态","color":"#4a90e2","icon":"icon-task-state-23"}]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 96},
			map[string]any{"title": "新状态", "category": "progressing"},
			map[string]any{"id": 97},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["dry_run"] != true {
		t.Fatalf("dry_run = %v", out["dry_run"])
	}
	plan := out["plan"].(map[string]any)
	if len(plan["create_states"].([]any)) != 0 {
		t.Errorf("existing state should not be created: %#v", plan["create_states"])
	}
	update := plan["workflow_update"].(map[string]any)
	ids := update["issue_state_ids"].([]any)
	if len(ids) != 4 || ids[2].(float64) != 120 {
		t.Errorf("issue_state_ids = %#v", ids)
	}
	settings := update["issue_state_settings"].([]any)
	if len(settings) != 4 || settings[2].(map[string]any)["issue_state_id"].(float64) != 120 || settings[2].(map[string]any)["category"] != "progressing" {
		t.Errorf("settings = %#v", settings)
	}
	diff := out["diff"].(map[string]any)
	added := diff["states_added"].([]any)
	if len(added) != 1 || added[0].(map[string]any)["action"] != "add_existing_state" || added[0].(map[string]any)["id"].(float64) != 120 {
		t.Errorf("states_added = %#v", added)
	}
}

func TestUpdateIssueTypeWorkflowPreserveUnlistedStates(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, currentWorkflowJSON())
		case "/7/issue_states":
			writeJSON(w, `{"total_count":0,"data":[]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id":            7,
		"issue_type_id":            36,
		"preserve_unlisted_states": true,
		"states": []any{
			map[string]any{"title": "待验收", "create": true, "category": "progressing"},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	update := out["plan"].(map[string]any)["workflow_update"].(map[string]any)
	ids := update["issue_state_ids"].([]any)
	if len(ids) != 4 || ids[0].(float64) != 95 || ids[1].(float64) != 96 || ids[2].(float64) != 97 || ids[3] != "<new:待验收>" {
		t.Errorf("issue_state_ids = %#v", ids)
	}
	diff := out["diff"].(map[string]any)
	if len(diff["states_removed"].([]any)) != 0 {
		t.Errorf("states_removed = %#v", diff["states_removed"])
	}
}

func TestUpdateIssueTypeWorkflowVerifiesSilentlyIgnoredAuths(t *testing.T) {
	workflowJSON := `{"issue_type":{"id":36,"title":"需求","category":"feature"},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
		],
		"relations":[{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"确认"}],
		"start_state_ids":[]}`
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/7/basic_info":
			writeJSON(w, `{"modules":["workflow_auth"]}`)
		case request.URL.Path == "/7/enterprise_roles":
			writeJSON(w, `{"total_count":1,"data":[{"id":10,"name":"管理员","ident":"admin"}]}`)
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			writeJSON(w, workflowJSON)
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodPut:
			// Simulate the server accepting the request but silently dropping auths.
			w.WriteHeader(http.StatusNoContent)
		case request.URL.Path == "/7/issue_types/36/workflow/auths" && request.Method == http.MethodGet:
			writeJSON(w, `[]`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions": []any{
			map[string]any{"from": 95, "to": 96, "auths": []any{map[string]any{"auth_type": "enterprise_role", "auth_id": 10}}},
		},
		"dry_run": false,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	verification := out["verification"].(map[string]any)
	if verification["verified"] != false {
		t.Fatalf("verification = %#v, want verified=false", verification)
	}
	mismatches := verification["mismatches"].([]any)
	found := false
	for _, mismatch := range mismatches {
		if strings.Contains(mismatch.(string), "auths did not take effect") {
			found = true
		}
	}
	if !found {
		t.Errorf("mismatches = %#v", mismatches)
	}
	warnings := out["warnings"].([]any)
	if len(warnings) == 0 {
		t.Errorf("expected verification warning")
	}
}

func TestUpdateIssueTypeWorkflowClearAllTransitionsAndStart(t *testing.T) {
	current := `{"issue_type":{"id":36,"title":"需求","category":"feature"},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":1},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":1},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":1}
		],
		"relations":[
			{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"95 -> 96"},
			{"current_state_id":96,"next_state_id":95,"has_auth":false,"title":"96 -> 95"}
		],
		"start_state_ids":[95]}`
	cleared := `{"issue_type":{"id":36,"title":"需求","category":"feature"},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
		],
		"relations":[],
		"start_state_ids":[]}`
	clearedFlag := false
	var putBody map[string]any
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			if clearedFlag {
				writeJSON(w, cleared)
			} else {
				writeJSON(w, current)
			}
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodPut:
			if err := json.NewDecoder(request.Body).Decode(&putBody); err != nil {
				t.Fatalf("decode body: %v", err)
			}
			clearedFlag = true
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions":   []any{},
		"start_state":   nil,
		"dry_run":       false,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	if out["dry_run"] != false {
		t.Fatalf("dry_run = %v", out["dry_run"])
	}
	verification := out["verification"].(map[string]any)
	if verification["verified"] != true {
		t.Fatalf("verification = %#v; warnings=%#v", verification, out["warnings"])
	}
	if relations, ok := putBody["relations"].([]any); !ok || len(relations) != 0 {
		t.Errorf("relations body = %#v", putBody["relations"])
	}
	if start, ok := putBody["start_issue_state_id"].(float64); !ok || start != 0 {
		t.Errorf("start_issue_state_id = %#v, want 0", putBody["start_issue_state_id"])
	}
}

func allStateToAnyWorkflow() string {
	return `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":false},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":1},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":1},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":1}
		],
		"relations":[
			{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"95 -> 96"},
			{"current_state_id":96,"next_state_id":95,"has_auth":false,"title":"96 -> 95"},
			{"current_state_id":96,"next_state_id":97,"has_auth":false,"title":"96 -> 97"}
		],
		"start_state_ids":[]}`
}

func TestUpdateIssueTypeWorkflowStatesOnlyPreservesStateToAny(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, allStateToAnyWorkflow())
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 96},
			map[string]any{"id": 97},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	diff := out["diff"].(map[string]any)
	cleared := diff["state_to_any_will_be_cleared"].([]any)
	if len(cleared) != 0 {
		t.Fatalf("state_to_any_will_be_cleared = %#v, want [] (unchanged retained states keep state_to_any)", cleared)
	}
	warnings := out["warnings"].([]any)
	found := false
	for _, warning := range warnings {
		if strings.Contains(warning.(string), "does not clear state_to_any on retained states") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %#v", warnings)
	}
	update := out["plan"].(map[string]any)["workflow_update"].(map[string]any)
	if _, ok := update["relations"]; ok {
		t.Errorf("relations must not be sent when transitions is omitted")
	}
}

func TestUpdateIssueTypeWorkflowCategoryChangeDiffAndWarning(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/7/issue_types/36/workflow" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		writeJSON(w, allStateToAnyWorkflow())
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 96, "category": "closed"},
			map[string]any{"id": 97, "category": "progressing"},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	diff := out["diff"].(map[string]any)
	changes := diff["state_category_changes"].([]any)
	if len(changes) != 2 {
		t.Fatalf("state_category_changes = %#v", changes)
	}
	byID := map[float64]map[string]any{}
	for _, item := range changes {
		entry := item.(map[string]any)
		byID[entry["id"].(float64)] = entry
	}
	if byID[96]["old_category"] != "progressing" || byID[96]["new_category"] != "closed" {
		t.Errorf("change 96 = %#v", byID[96])
	}
	if byID[97]["old_category"] != "closed" || byID[97]["new_category"] != "progressing" {
		t.Errorf("change 97 = %#v", byID[97])
	}
	cleared := diff["state_to_any_will_be_cleared"].([]any)
	if len(cleared) != 2 {
		t.Fatalf("state_to_any_will_be_cleared = %#v, want [96,97]", cleared)
	}
	warnings := out["warnings"].([]any)
	joined := ""
	for _, warning := range warnings {
		joined += warning.(string) + "\n"
	}
	for _, want := range []string{"changing a state's category", "does not clear state_to_any on retained states"} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings missing %q: %s", want, joined)
		}
	}
}

func TestUpdateIssueTypeWorkflowNewStateAutoEdgeWarning(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/issue_types/36/workflow":
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":false},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
					{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
					{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
				],
				"relations":[{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"确认"}],
				"start_state_ids":[95]}`)
		case "/7/issue_states":
			writeJSON(w, `{"total_count":0,"data":[]}`)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id":            7,
		"issue_type_id":            36,
		"preserve_unlisted_states": true,
		"states": []any{
			map[string]any{"title": "待验收", "create": true, "category": "progressing"},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	diff := out["diff"].(map[string]any)
	if diff["relations_after_auto_possible"] != true {
		t.Errorf("relations_after_auto_possible = %v, want true", diff["relations_after_auto_possible"])
	}
	warnings := out["warnings"].([]any)
	found := false
	for _, warning := range warnings {
		if strings.Contains(warning.(string), "auto-create incoming transitions") {
			found = true
		}
	}
	if !found {
		t.Errorf("warnings = %#v", warnings)
	}
}

func TestUpdateIssueTypeWorkflowTransitionAuthsImplicitEdge(t *testing.T) {
	current := `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":false},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
		],
		"relations":[
			{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"95 -> 96"},
			{"current_state_id":96,"next_state_id":97,"has_auth":false,"title":"96 -> 97"}
		],
		"start_state_ids":[]}`
	withEdge := `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":false},
		"issue_states":[
			{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
			{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
			{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
		],
		"relations":[
			{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"95 -> 96"},
			{"current_state_id":96,"next_state_id":97,"has_auth":false,"title":"96 -> 97"},
			{"current_state_id":95,"next_state_id":97,"has_auth":true,"title":"95 -> 97"}
		],
		"start_state_ids":[]}`
	authUpdated := false
	var putPaths []string
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.URL.Path == "/7/basic_info":
			writeJSON(w, `{"modules":["workflow_auth"]}`)
		case request.URL.Path == "/7/enterprise_roles":
			writeJSON(w, `{"total_count":1,"data":[{"id":10,"name":"管理员","ident":"admin"}]}`)
		case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
			if authUpdated {
				writeJSON(w, withEdge)
			} else {
				writeJSON(w, current)
			}
		case request.URL.Path == "/7/issue_types/36/workflow/auths" && request.Method == http.MethodGet:
			if authUpdated {
				writeJSON(w, `[{"auth_type":"enterprise_role","auth_id":10,"desc":"管理员"}]`)
			} else {
				writeJSON(w, `[]`)
			}
		case request.URL.Path == "/7/issue_types/36/workflow/auths" && request.Method == http.MethodPut:
			putPaths = append(putPaths, request.URL.Path)
			authUpdated = true
			w.WriteHeader(http.StatusNoContent)
		case request.Method == http.MethodPut:
			putPaths = append(putPaths, request.URL.Path)
			t.Errorf("PUT workflow should not be called for transition_auths-only")
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	dryRunResult := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transition_auths": []any{
			map[string]any{"current_state_id": 95, "next_state_id": 97, "auths": []any{map[string]any{"auth_type": "enterprise_role", "auth_id": 10}}},
		},
	})
	if dryRunResult.IsError {
		t.Fatalf("dry-run result is error: %s", resultText(t, dryRunResult))
	}
	dryRunOut := resultJSON(t, dryRunResult)
	implicit := dryRunOut["diff"].(map[string]any)["implicit_transitions_created"].([]any)
	if len(implicit) != 1 || implicit[0].(map[string]any)["from"].(float64) != 95 || implicit[0].(map[string]any)["to"].(float64) != 97 {
		t.Errorf("implicit_transitions_created = %#v", implicit)
	}
	joined := ""
	for _, warning := range dryRunOut["warnings"].([]any) {
		joined += warning.(string) + "\n"
	}
	if !strings.Contains(joined, "will create it as a real transition") {
		t.Errorf("dry-run warnings = %s", joined)
	}
	if len(putPaths) != 0 {
		t.Fatalf("dry_run must not write; putPaths = %#v", putPaths)
	}

	applyResult := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transition_auths": []any{
			map[string]any{"current_state_id": 95, "next_state_id": 97, "auths": []any{map[string]any{"auth_type": "enterprise_role", "auth_id": 10}}},
		},
		"dry_run": false,
	})
	if applyResult.IsError {
		t.Fatalf("apply result is error: %s", resultText(t, applyResult))
	}
	applyOut := resultJSON(t, applyResult)
	verification := applyOut["verification"].(map[string]any)
	if verification["verified"] != true {
		t.Fatalf("verification = %#v; warnings=%#v", verification, applyOut["warnings"])
	}
	if len(putPaths) != 1 || !strings.HasSuffix(putPaths[0], "/workflow/auths") {
		t.Fatalf("putPaths = %#v", putPaths)
	}
}

func TestUpdateIssueTypeWorkflowPreservesExistingAuthsWhenOmitted(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/7/issue_types/36/workflow" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
		writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
			"issue_states":[
				{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
				{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
				{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
			],
			"relations":[{"current_state_id":95,"next_state_id":96,"has_auth":true,"title":"需要审批"}],
			"start_state_ids":[]}`)
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions": []any{
			map[string]any{"from": 95, "to": 96},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	update := out["plan"].(map[string]any)["workflow_update"].(map[string]any)
	relations := update["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	relation := relations[0].(map[string]any)
	if _, ok := relation["auths"]; ok {
		t.Errorf("auths must be omitted to preserve existing auths: %#v", relation)
	}
	if relation["title"] != "需要审批" {
		t.Errorf("title should be preserved: %#v", relation)
	}
}

func TestManageIssueStateDeleteBlocksIssueUsage(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/7/issue_states/5" && request.Method == http.MethodGet {
			writeJSON(w, `{"id":5,"title":"旧状态","types_using":false,"issues_using":true}`)
			return
		}
		t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
	})
	result := call(t, ManageIssueStateHandleFunc, map[string]any{
		"enterprise_id":  7,
		"action":         "delete",
		"issue_state_id": 5,
	})
	if !result.IsError || !strings.Contains(resultText(t, result), "used by issues") {
		t.Fatalf("expected issues_using error, got %s", resultText(t, result))
	}
}

func TestUpdateIssueTypeWorkflowClearAuthsModuleDisabledWarns(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/7/basic_info":
			writeJSON(w, `{"modules":["workload"]}`)
		case "/7/issue_types/36/workflow":
			writeJSON(w, currentWorkflowJSON())
		default:
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
		}
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions": []any{
			map[string]any{"from": 95, "to": 96, "auths": []any{}},
		},
	})
	if result.IsError {
		t.Fatalf("clearing auths through transitions[] must not hard-fail when module is disabled: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	joined := ""
	for _, warning := range out["warnings"].([]any) {
		joined += warning.(string) + "\n"
	}
	if !strings.Contains(joined, "ignored by the server") {
		t.Errorf("warnings = %s", joined)
	}
	relations := out["plan"].(map[string]any)["workflow_update"].(map[string]any)["relations"].([]any)
	if len(relations) != 1 {
		t.Fatalf("relations = %#v", relations)
	}
	if auths, ok := relations[0].(map[string]any)["auths"].([]any); !ok || len(auths) != 0 {
		t.Errorf("relation auths = %#v, want []", relations[0].(map[string]any)["auths"])
	}
}

func TestUpdateIssueTypeWorkflowCanvasVerification(t *testing.T) {
	canvas := map[string]any{
		"nodes": []any{map[string]any{"id": "95", "position": map[string]any{"x": 10, "y": 20}}},
		"edges": []any{},
	}
	canvasJSON := `{"nodes":[{"id":"95","position":{"x":10,"y":20}}],"edges":[]}`
	workflowWithCanvas := func(canvasBody string) string {
		return `{"issue_type":{"id":36,"title":"需求","category":"feature"},
			"issue_states":[
				{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
				{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
				{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
			],
			"relations":[],"start_state_ids":[95],"canvas":` + canvasBody + `}`
	}

	t.Run("match", func(t *testing.T) {
		updated := false
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			switch {
			case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
				if updated {
					writeJSON(w, workflowWithCanvas(canvasJSON))
				} else {
					writeJSON(w, workflowWithCanvas(`{"nodes":[],"edges":[]}`))
				}
			case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodPut:
				updated = true
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
			"enterprise_id": 7,
			"issue_type_id": 36,
			"canvas":        canvas,
			"dry_run":       false,
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		out := resultJSON(t, result)
		verification := out["verification"].(map[string]any)
		if verification["verified"] != true {
			t.Fatalf("verification = %#v", verification)
		}
	})

	t.Run("mismatch", func(t *testing.T) {
		updated := false
		withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
			switch {
			case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodGet:
				if updated {
					writeJSON(w, workflowWithCanvas(`{"nodes":[{"id":"other"}],"edges":[]}`))
				} else {
					writeJSON(w, workflowWithCanvas(`{"nodes":[],"edges":[]}`))
				}
			case request.URL.Path == "/7/issue_types/36/workflow" && request.Method == http.MethodPut:
				updated = true
				w.WriteHeader(http.StatusNoContent)
			default:
				t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
				w.WriteHeader(http.StatusNotFound)
			}
		})
		result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
			"enterprise_id": 7,
			"issue_type_id": 36,
			"canvas":        canvas,
			"dry_run":       false,
		})
		if result.IsError {
			t.Fatalf("result is error: %s", resultText(t, result))
		}
		out := resultJSON(t, result)
		verification := out["verification"].(map[string]any)
		if verification["verified"] != false {
			t.Fatalf("verification = %#v, want mismatch", verification)
		}
		found := false
		for _, mismatch := range verification["mismatches"].([]any) {
			if strings.Contains(mismatch.(string), "canvas") {
				found = true
			}
		}
		if !found {
			t.Errorf("mismatches = %#v", verification["mismatches"])
		}
	})
}

func TestUpdateIssueTypeWorkflowVerificationDetectsStateToAnyNotCleared(t *testing.T) {
	updated := false
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/7/issue_types/36/workflow" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			return
		}
		switch request.Method {
		case http.MethodGet:
			if !updated {
				writeJSON(w, allStateToAnyWorkflow())
				return
			}
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature","is_system":false},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":1},
					{"id":96,"title":"已确认","serial":1,"category":"closed","state_to_any":1},
					{"id":97,"title":"已上线","serial":2,"category":"progressing","state_to_any":1}
				],
				"relations":[
					{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"95 -> 96"},
					{"current_state_id":96,"next_state_id":95,"has_auth":false,"title":"96 -> 95"},
					{"current_state_id":96,"next_state_id":97,"has_auth":false,"title":"96 -> 97"}
				],
				"start_state_ids":[]}`)
		case http.MethodPut:
			updated = true
			w.WriteHeader(http.StatusNoContent)
		}
	})
	result := call(t, UpdateIssueTypeWorkflowHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"states": []any{
			map[string]any{"id": 95},
			map[string]any{"id": 96, "category": "closed"},
			map[string]any{"id": 97, "category": "progressing"},
		},
		"dry_run": false,
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	verification := out["verification"].(map[string]any)
	if verification["verified"] != false {
		t.Fatalf("verification = %#v, want verified=false", verification)
	}
	found := false
	for _, mismatch := range verification["mismatches"].([]any) {
		if strings.Contains(mismatch.(string), "state_to_any") {
			found = true
		}
	}
	if !found {
		t.Errorf("mismatches = %#v", verification["mismatches"])
	}
}

func TestUpdateIssueTypeWorkflowSchemaIsAgentFriendly(t *testing.T) {
	properties := UpdateIssueTypeWorkflowTool.InputSchema.Properties
	startState, ok := properties["start_state"].(map[string]any)
	if !ok {
		t.Fatalf("start_state property missing")
	}
	startType, ok := startState["type"].([]string)
	if !ok || len(startType) != 3 || startType[0] != "string" || startType[1] != "number" || startType[2] != "null" {
		t.Errorf("start_state type = %#v, want [string number null]", startState["type"])
	}
	canvas, ok := properties["canvas"].(map[string]any)
	if !ok {
		t.Fatalf("canvas property missing")
	}
	canvasProps, ok := canvas["properties"].(map[string]any)
	if !ok {
		t.Fatalf("canvas properties missing: %#v", canvas)
	}
	for _, key := range []string{"nodes", "edges"} {
		if _, ok := canvasProps[key]; !ok {
			t.Errorf("canvas.properties missing %s", key)
		}
	}
	required, ok := canvas["required"].([]string)
	if !ok || len(required) != 1 || required[0] != "nodes" {
		t.Errorf("canvas required = %#v, want [nodes]", canvas["required"])
	}
	transitions, ok := properties["transitions"].(map[string]any)
	if !ok {
		t.Fatalf("transitions property missing")
	}
	items := transitions["items"].(map[string]any)
	itemProps := items["properties"].(map[string]any)
	for _, key := range []string{"from", "to"} {
		property := itemProps[key].(map[string]any)
		types, ok := property["type"].([]string)
		if !ok || len(types) != 2 || types[0] != "string" || types[1] != "number" {
			t.Errorf("transition %s type = %#v, want [string number]", key, property["type"])
		}
	}
	states, ok := properties["states"].(map[string]any)
	if !ok {
		t.Fatalf("states property missing")
	}
	stateItems := states["items"].(map[string]any)
	stateProps := stateItems["properties"].(map[string]any)
	for _, key := range []string{"id", "title", "create", "category", "icon", "color", "command"} {
		if _, ok := stateProps[key]; !ok {
			t.Errorf("states.items.properties missing %s", key)
		}
	}
	// Nested auths objects must be self-describing for agents.
	checkAuths := func(label string, property map[string]any, wantDescription string) {
		description, _ := property["description"].(string)
		if !strings.Contains(description, wantDescription) {
			t.Errorf("%s description = %q, want it to mention %q", label, description, wantDescription)
		}
		items, ok := property["items"].(map[string]any)
		if !ok {
			t.Fatalf("%s.items missing", label)
		}
		authProps, ok := items["properties"].(map[string]any)
		if !ok {
			t.Fatalf("%s.items.properties missing", label)
		}
		for _, key := range []string{"auth_type", "auth_id"} {
			authProperty, ok := authProps[key].(map[string]any)
			if !ok {
				t.Errorf("%s.items.properties.%s missing", label, key)
				continue
			}
			if text, _ := authProperty["description"].(string); strings.TrimSpace(text) == "" {
				t.Errorf("%s.items.properties.%s has no description", label, key)
			}
		}
	}
	transitionAuths, ok := itemProps["auths"].(map[string]any)
	if !ok {
		t.Fatalf("transitions.items.properties.auths missing")
	}
	checkAuths("transitions[].auths", transitionAuths, "{auth_type, auth_id}")
	directAuths, ok := properties["transition_auths"].(map[string]any)
	if !ok {
		t.Fatalf("transition_auths property missing")
	}
	directItems := directAuths["items"].(map[string]any)
	directProps := directItems["properties"].(map[string]any)
	directAuthsProperty, ok := directProps["auths"].(map[string]any)
	if !ok {
		t.Fatalf("transition_auths.items.properties.auths missing")
	}
	checkAuths("transition_auths[].auths", directAuthsProperty, "{auth_type, auth_id}")
}

func TestUpdateIssueTypeWorkflowDiffReportsRelationUpdatesAndVerifiesTitles(t *testing.T) {
	updated := false
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/7/issue_types/36/workflow" {
			t.Errorf("unexpected request %s %s", request.Method, request.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch request.Method {
		case http.MethodGet:
			// GET always returns the old title for 95 -> 96, even after PUT, to
			// exercise title verification.
			writeJSON(w, `{"issue_type":{"id":36,"title":"需求","category":"feature"},
				"issue_states":[
					{"id":95,"title":"意向","serial":0,"category":"open","state_to_any":0},
					{"id":96,"title":"已确认","serial":1,"category":"progressing","state_to_any":0},
					{"id":97,"title":"已上线","serial":2,"category":"closed","state_to_any":0}
				],
				"relations":[
					{"current_state_id":95,"next_state_id":96,"has_auth":false,"title":"确认"},
					{"current_state_id":96,"next_state_id":97,"has_auth":false,"title":"上线"},
					{"current_state_id":97,"next_state_id":95,"has_auth":false,"title":"重开"}
				],
				"start_state_ids":[95]}`)
		case http.MethodPut:
			updated = true
			w.WriteHeader(http.StatusNoContent)
		}
	})

	args := map[string]any{
		"enterprise_id": 7,
		"issue_type_id": 36,
		"transitions": []any{
			map[string]any{"from": 95, "to": 96, "title": "确认（新）"},
			map[string]any{"from": 96, "to": 97, "title": "上线"},
			map[string]any{"from": 97, "to": 95, "title": "重开"},
		},
	}
	dryResult := call(t, UpdateIssueTypeWorkflowHandleFunc, args)
	if dryResult.IsError {
		t.Fatalf("dry-run error: %s", resultText(t, dryResult))
	}
	dryOut := resultJSON(t, dryResult)
	diff := dryOut["diff"].(map[string]any)
	updatedRelations := diff["relations_updated"].([]any)
	if len(updatedRelations) != 1 {
		t.Fatalf("relations_updated = %#v, want 1 title change", updatedRelations)
	}
	entry := updatedRelations[0].(map[string]any)
	if entry["from"].(float64) != 95 || entry["to"].(float64) != 96 || entry["old_title"] != "确认" || entry["new_title"] != "确认（新）" {
		t.Errorf("relations_updated[0] = %#v", entry)
	}
	if len(diff["relations_added"].([]any)) != 0 || len(diff["relations_removed"].([]any)) != 0 {
		t.Errorf("relations_added/removed = %#v / %#v, want empty", diff["relations_added"], diff["relations_removed"])
	}

	args["dry_run"] = false
	applyResult := call(t, UpdateIssueTypeWorkflowHandleFunc, args)
	if applyResult.IsError {
		t.Fatalf("apply error: %s", resultText(t, applyResult))
	}
	if !updated {
		t.Fatal("PUT workflow was not called")
	}
	applyOut := resultJSON(t, applyResult)
	verification := applyOut["verification"].(map[string]any)
	if verification["verified"] != false {
		t.Fatalf("verification = %#v, want title mismatch", verification)
	}
	found := false
	for _, mismatch := range verification["mismatches"].([]any) {
		if strings.Contains(mismatch.(string), "title") {
			found = true
		}
	}
	if !found {
		t.Errorf("mismatches = %#v, want a title mismatch", verification["mismatches"])
	}
}
