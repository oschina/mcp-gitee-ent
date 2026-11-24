package documents

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gitee.com/oschina/mcp-gitee-ent/operations/types"
	"gitee.com/oschina/mcp-gitee-ent/utils"
)

// attachmentURLServer serves the v2 metadata endpoint only: the tool must stop
// at the signed URL and never fetch the file itself.
func attachmentURLServer(t *testing.T, name, downloadURL, wantApiVersion string, requests *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		atomic.AddInt32(requests, 1)
		if req.Method != http.MethodGet || req.URL.Path != "/7/attach_files/42" {
			t.Errorf("request = %s %s, want GET /7/attach_files/42", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got := req.Header.Get("Api-Version"); wantApiVersion != "" && got != wantApiVersion {
			t.Errorf("Api-Version = %q, want %q", got, wantApiVersion)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"url": %q, "name": %q}`, downloadURL, name)
	}))
}

func TestGetAttachmentURLReturnsSignedURL(t *testing.T) {
	var requests int32
	server := attachmentURLServer(t, "plan.md", "https://files.example.com/signed?token=t&ts=1", "v2", &requests)
	defer server.Close()

	result, err := GetAttachmentURLHandleFunc(context.Background(), toolRequest(map[string]interface{}{
		"enterprise_id": 7,
		"attachment_id": 42,
	}), documentTestOptions(server)...)
	if err != nil {
		t.Fatalf("GetAttachmentURLHandleFunc() error = %v", err)
	}

	var response types.AttachmentURL
	toolResultJSON(t, result, &response)
	if want := "https://files.example.com/signed?token=t&ts=1"; response.URL != want {
		t.Errorf("url = %q, want %q", response.URL, want)
	}
	if response.Name != "plan.md" {
		t.Errorf("name = %q, want %q", response.Name, "plan.md")
	}
	if response.AttachmentID != 42 || response.EnterpriseID != 7 {
		t.Errorf("ids = %d/%d, want 42/7", response.AttachmentID, response.EnterpriseID)
	}
	if response.Hint == "" {
		t.Error("hint is empty, want a doc_extract pointer")
	}
	if got := atomic.LoadInt32(&requests); got != 1 {
		t.Errorf("upstream requests = %d, want 1 (the file must not be fetched)", got)
	}
}

func TestGetAttachmentURLFallsBackToGeneratedName(t *testing.T) {
	var requests int32
	server := attachmentURLServer(t, "", "https://files.example.com/signed?token=t&ts=1", "v2", &requests)
	defer server.Close()

	result, err := GetAttachmentURLHandleFunc(context.Background(), toolRequest(map[string]interface{}{
		"enterprise_id": 7,
		"attachment_id": 42,
	}), documentTestOptions(server)...)
	if err != nil {
		t.Fatalf("GetAttachmentURLHandleFunc() error = %v", err)
	}

	var response types.AttachmentURL
	toolResultJSON(t, result, &response)
	if response.Name != "attachment-42" {
		t.Errorf("name = %q, want %q", response.Name, "attachment-42")
	}
}

func TestGetAttachmentURLRejectsPayloadWithoutURL(t *testing.T) {
	var requests int32
	server := attachmentURLServer(t, "plan.md", "", "v2", &requests)
	defer server.Close()

	result, err := GetAttachmentURLHandleFunc(context.Background(), toolRequest(map[string]interface{}{
		"enterprise_id": 7,
		"attachment_id": 42,
	}), documentTestOptions(server)...)
	if err == nil || result == nil || !result.IsError {
		t.Fatalf("result = (%#v, %v), want an error result for a metadata payload without url", result, err)
	}
}

func TestGetAttachmentURLRequiresPositiveAttachmentID(t *testing.T) {
	result, err := GetAttachmentURLHandleFunc(context.Background(), toolRequest(map[string]interface{}{
		"enterprise_id": 7,
	}))
	if !utils.IsParamError(err) || result == nil || !result.IsError {
		t.Fatalf("result = (%#v, %v), want an attachment_id parameter error", result, err)
	}
}
