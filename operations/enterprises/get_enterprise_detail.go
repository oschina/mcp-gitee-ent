package enterprises

import (
	"context"
	"fmt"

	"gitee.com/oschina/mcp-gitee-ent/utils"

	"github.com/mark3labs/mcp-go/mcp"
)

const (
	GetEnterpriseDetail = "get_enterprise_detail"
)

var GetEnterpriseDetailTool = mcp.NewTool(GetEnterpriseDetail,
	mcp.WithDescription("Get enterprise detail, including the web path used to build html_url"),
	mcp.WithNumber(
		"enterprise_id",
		mcp.Description("Enterprise ID"),
		mcp.Required(),
	),
)

func GetEnterpriseDetailHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), err
	}
	if checkResult, err := utils.CheckRequired(arguments); err != nil {
		return checkResult, err
	}
	enterpriseID, err := utils.SafelyConvertToInt(arguments["enterprise_id"])
	if err != nil {
		return mcp.NewToolResultError(err.Error()), err
	}

	giteeClient := utils.NewGiteeClient("GET", fmt.Sprintf("/%d", enterpriseID), opts...)

	var detail map[string]any
	result, err := giteeClient.HandleMCPResult(&detail)
	cacheEnterprisePath(enterpriseID, detail)
	return result, err
}

func cacheEnterprisePath(enterpriseID int, detail map[string]any) {
	path, _ := detail["path"].(string)
	utils.SetEnterprisePath(enterpriseID, path)
}
