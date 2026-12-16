package customize

import (
	"context"
	"fmt"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	GetIssueTypeCustomFields = "get_issue_type_custom_fields"
)

var GetIssueTypeCustomFieldsTool = mcp.NewTool(
	GetIssueTypeCustomFields,
	mcp.WithDescription("List the custom fields configured for one issue type. "+
		"Response: data[] items each have a type-binding reference id (item.id; do NOT use it as extra_fields.issue_field_id) and a nested issue_field object. "+
		"Use the nested issue_field.id as extra_fields[].issue_field_id when creating or updating issues. "+
		"issue_field includes name, field_type, options (option id/value pairs), is_system, system_name and description; the item also includes is_required, default_value, is_hidden and placeholder. "+
		"field_type codes: 1 single-line text, 2 multi-line text, 3 integer, 4 date, 5 single select, 6 multi-select, 7 radio, 8 checkbox, 9 float, 10 single member, 11 multi member. "+
		"builtin_fields lists the configured built-in field settings (ident/name/is_required/support_hidden/support_required). "+
		"Use this before create_enterprise_issue/update_enterprise_issue extra_fields or when mapping issue_extra values."),
	mcp.WithNumber(
		"enterprise_id",
		mcp.Description("Enterprise ID"),
		mcp.Required(),
	),
	mcp.WithNumber(
		"issue_type_id",
		mcp.Description("Issue type ID"),
		mcp.Required(),
	),
)

func GetIssueTypeCustomFieldsHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), err
	}

	if checkResult, err := utils.CheckRequired(arguments, "issue_type_id"); err != nil {
		return checkResult, err
	}
	enterpriseID, err := utils.SafelyConvertToInt(arguments["enterprise_id"])
	if err != nil {
		return mcp.NewToolResultError(err.Error()), err
	}
	issueTypeID, err := utils.SafelyConvertToInt(arguments["issue_type_id"])
	if err != nil {
		return mcp.NewToolResultError(err.Error()), err
	}

	apiUrl := fmt.Sprintf("/%d/customize/%d/fields", enterpriseID, issueTypeID)
	giteeClient := utils.NewGiteeClient("GET", apiUrl, opts...)

	var data any
	return giteeClient.HandleMCPResultContext(ctx, &data)
}
