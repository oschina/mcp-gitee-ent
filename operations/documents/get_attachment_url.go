package documents

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/operations/types"
	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const GetAttachmentURL = "get_enterprise_attachment_url"

// attachmentURLHint repeats the contract the description establishes, because
// an agent acts on the tool result rather than on the tool description.
const attachmentURLHint = "Short-lived signed URL, no authentication required. Pass it to doc_extract to read PDF, DOCX, or image text, or fetch it directly; the link expires, so use it right away."

var GetAttachmentURLTool = mcp.NewTool(
	GetAttachmentURL,
	mcp.WithDescription("Mint a short-lived signed download URL for an enterprise attachment: a file uploaded into a Gitee enterprise knowledge base or a workshop doc space. attachment_id is the AttachFile id — the target_id of a `file` reference returned by the workspace resource picker, never the doc node id. The returned URL needs no authentication and expires quickly: hand it to doc_extract for PDF, DOCX, or image text, or fetch it directly. `name` carries the file extension. Only the metadata is requested here; the file itself is never downloaded, decoded, or written to disk."),
	mcp.WithReadOnlyHintAnnotation(true),
	mcp.WithDestructiveHintAnnotation(false),
	mcp.WithIdempotentHintAnnotation(true),
	mcp.WithOpenWorldHintAnnotation(false),
	mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID returned by list_enterprises."), mcp.Required(), mcp.Min(1)),
	mcp.WithNumber("attachment_id", mcp.Description("AttachFile ID: the `file` reference target_id, not the doc node id."), mcp.Required(), mcp.Min(1)),
)

func GetAttachmentURLHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, result, err := getArguments(request)
	if err != nil {
		return result, err
	}
	enterpriseID, err := requiredPositiveInt(arguments, "enterprise_id")
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	attachmentID, err := requiredPositiveInt(arguments, "attachment_id")
	if err != nil {
		return utils.MCPErrorResult(err)
	}

	meta := types.AttachmentMeta{}
	path := fmt.Sprintf("/%d/attach_files/%d", enterpriseID, attachmentID)
	headers := map[string]string{"Api-Version": "v2"}
	if err := getJSON(ctx, http.MethodGet, path, &meta, append(opts, utils.WithHeaders(headers))...); err != nil {
		return utils.MCPErrorResult(err)
	}
	downloadURL := strings.TrimSpace(meta.URL)
	if downloadURL == "" {
		return utils.MCPErrorResult(utils.NewInternalError(fmt.Errorf("attachment %d has no download url", attachmentID)))
	}
	name := strings.TrimSpace(meta.Name)
	if name == "" {
		name = fmt.Sprintf("attachment-%d", attachmentID)
	}

	return utils.EnrichJSONResult(path, types.AttachmentURL{
		EnterpriseID: enterpriseID,
		AttachmentID: attachmentID,
		Name:         name,
		URL:          downloadURL,
		Hint:         attachmentURLHint,
	})
}
