package issues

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
		t.Fatalf("handler returned nil result, err = %v", err)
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

func TestGetIssueDetailReturnsIssueExtra(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/7/issues/I9" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if request.URL.Query().Get("qt") != "ident" {
			t.Errorf("qt = %q", request.URL.Query().Get("qt"))
		}
		writeJSON(w, `{"id":1,"ident":"I9","title":"t","issue_extra":[
			{"issue_field":2388,"value":"12.5","member_info":null},
			{"issue_field":2389,"value":"hello","member_info":null}
		]}`)
	})
	result := call(t, GetIssueDetailHandleFunc, map[string]any{"enterprise_id": 7, "issue_id": "I9"})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	extras, ok := out["issue_extra"].([]any)
	if !ok || len(extras) != 2 {
		t.Fatalf("issue_extra = %#v", out["issue_extra"])
	}
	first := extras[0].(map[string]any)
	if first["issue_field"].(float64) != 2388 || first["value"] != "12.5" {
		t.Errorf("issue_extra[0] = %#v", first)
	}
	second := extras[1].(map[string]any)
	if second["issue_field"].(float64) != 2389 || second["value"] != "hello" {
		t.Errorf("issue_extra[1] = %#v", second)
	}
}

func TestListIssuesReturnsIssueExtra(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodGet || request.URL.Path != "/7/issues" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		writeJSON(w, `{"total_count":1,"data":[{"id":1,"ident":"I1","title":"t","issue_extra":[
			{"issue_field":2388,"value":"12.5","value_text":"12.5","member_info":null}
		]}]}`)
	})
	result := call(t, ListIssuesHandleFunc, map[string]any{"enterprise_id": 7})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	out := resultJSON(t, result)
	data := out["data"].([]any)
	issue := data[0].(map[string]any)
	extras, ok := issue["issue_extra"].([]any)
	if !ok || len(extras) != 1 {
		t.Fatalf("issue_extra = %#v", issue["issue_extra"])
	}
	extra := extras[0].(map[string]any)
	if extra["issue_field"].(float64) != 2388 || extra["value"] != "12.5" || extra["value_text"] != "12.5" {
		t.Errorf("issue_extra[0] = %#v", extra)
	}
}

func TestCreateIssueSendsNormalizedExtraFields(t *testing.T) {
	var captured map[string]any
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost || request.URL.Path != "/7/issues" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if err := json.NewDecoder(request.Body).Decode(&captured); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		writeJSON(w, `{"id":2,"ident":"I2","title":"t","issue_extra":[{"issue_field":2388,"value":"12.5"}]}`)
	})
	result := call(t, CreateIssueHandleFunc, map[string]any{
		"enterprise_id": 7,
		"title":         "t",
		"issue_type_id": 679371,
		"extra_fields": []any{
			map[string]any{"issue_field_id": float64(2388), "value": float64(12.5)},
			map[string]any{"issue_field_id": 2389, "value": "hello"},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	extras, ok := captured["extra_fields"].([]any)
	if !ok || len(extras) != 2 {
		t.Fatalf("captured extra_fields = %#v", captured["extra_fields"])
	}
	first := extras[0].(map[string]any)
	if first["issue_field_id"].(float64) != 2388 || first["value"] != "12.5" {
		t.Errorf("extra_fields[0] = %#v (numeric value should be normalized to string)", first)
	}
	second := extras[1].(map[string]any)
	if second["issue_field_id"].(float64) != 2389 || second["value"] != "hello" {
		t.Errorf("extra_fields[1] = %#v", second)
	}
	out := resultJSON(t, result)
	if data, ok := out["issue_extra"].([]any); !ok || len(data) != 1 {
		t.Errorf("response issue_extra = %#v", out["issue_extra"])
	}
}

func TestUpdateIssueSendsExtraFieldsIncludingClear(t *testing.T) {
	var captured map[string]any
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPut || request.URL.Path != "/7/issues/2" {
			t.Errorf("request = %s %s", request.Method, request.URL.Path)
		}
		if err := json.NewDecoder(request.Body).Decode(&captured); err != nil {
			t.Fatalf("decode body: %v", err)
		}
		writeJSON(w, `{"id":2,"ident":"I2","title":"t","issue_extra":[{"issue_field":2388,"value":"20.5"}]}`)
	})
	result := call(t, UpdateIssueHandleFunc, map[string]any{
		"enterprise_id": 7,
		"issue_id":      "2",
		"extra_fields": []any{
			map[string]any{"issue_field_id": 2388, "value": "20.5"},
			map[string]any{"issue_field_id": 2389, "value": ""},
		},
	})
	if result.IsError {
		t.Fatalf("result is error: %s", resultText(t, result))
	}
	extras, ok := captured["extra_fields"].([]any)
	if !ok || len(extras) != 2 {
		t.Fatalf("captured extra_fields = %#v", captured["extra_fields"])
	}
	second := extras[1].(map[string]any)
	if second["issue_field_id"].(float64) != 2389 || second["value"] != "" {
		t.Errorf("clear entry = %#v", second)
	}
	out := resultJSON(t, result)
	if data, ok := out["issue_extra"].([]any); !ok || len(data) != 1 {
		t.Errorf("response issue_extra = %#v", out["issue_extra"])
	}
}

func TestIssueExtraFieldsValidation(t *testing.T) {
	withTestServer(t, func(w http.ResponseWriter, request *http.Request) {
		t.Errorf("unexpected HTTP request: %s %s", request.Method, request.URL.Path)
		w.WriteHeader(http.StatusInternalServerError)
	})
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{
			name: "not an array",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": "x"},
			want: "must be an array",
		},
		{
			name: "item not object",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": []any{"x"}},
			want: "must be an object",
		},
		{
			name: "missing field id",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": []any{map[string]any{"value": "x"}}},
			want: "issue_field_id is required",
		},
		{
			name: "non-positive field id",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": []any{map[string]any{"issue_field_id": 0, "value": "x"}}},
			want: "positive integer",
		},
		{
			name: "duplicate field id",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": []any{
				map[string]any{"issue_field_id": 2388, "value": "a"},
				map[string]any{"issue_field_id": 2388, "value": "b"},
			}},
			want: "duplicate issue_field_id",
		},
		{
			name: "missing value",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": []any{map[string]any{"issue_field_id": 2388}}},
			want: "value is required",
		},
		{
			name: "unsupported value",
			args: map[string]any{"enterprise_id": 7, "title": "t", "extra_fields": []any{map[string]any{"issue_field_id": 2388, "value": map[string]any{"a": 1}}}},
			want: "must be a string or number",
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			result := call(t, CreateIssueHandleFunc, testCase.args)
			if !result.IsError || !strings.Contains(resultText(t, result), testCase.want) {
				t.Fatalf("got %q, want error containing %q", resultText(t, result), testCase.want)
			}
		})
	}
}

func TestExtraFieldsSchemaAndDocs(t *testing.T) {
	for _, tool := range []mcp.Tool{CreateIssueTool, UpdateIssueTool} {
		property, ok := tool.InputSchema.Properties["extra_fields"].(map[string]any)
		if !ok {
			t.Fatalf("%s: extra_fields property missing", tool.Name)
		}
		description, _ := property["description"].(string)
		for _, want := range []string{"issue_field.id", "data[].id", "empty string removes", "partial update", "issue_field"} {
			if !strings.Contains(description, want) {
				t.Errorf("%s extra_fields description missing %q", tool.Name, want)
			}
		}
		items, ok := property["items"].(map[string]any)
		if !ok {
			t.Fatalf("%s: extra_fields.items missing", tool.Name)
		}
		itemProps, ok := items["properties"].(map[string]any)
		if !ok {
			t.Fatalf("%s: extra_fields.items.properties missing", tool.Name)
		}
		for _, key := range []string{"issue_field_id", "value"} {
			field, ok := itemProps[key].(map[string]any)
			if !ok {
				t.Errorf("%s: extra_fields.items.properties.%s missing", tool.Name, key)
				continue
			}
			if text, _ := field["description"].(string); strings.TrimSpace(text) == "" {
				t.Errorf("%s: extra_fields.items.properties.%s has no description", tool.Name, key)
			}
		}
		required, ok := items["required"].([]string)
		if !ok || len(required) != 2 || required[0] != "issue_field_id" || required[1] != "value" {
			t.Errorf("%s: extra_fields.items.required = %#v", tool.Name, items["required"])
		}
	}
}
