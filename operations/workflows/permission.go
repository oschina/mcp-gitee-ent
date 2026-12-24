package workflows

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const GetWorkflowPermissionContext = "get_workflow_permission_context"

var GetWorkflowPermissionContextTool = mcp.NewTool(GetWorkflowPermissionContext,
	mcp.WithDescription("Get the current token user's workflow permission context in one call: caller permissions (can_manage_issue_types from auths.setting_issue_type, "+
		"is_enterprise_admin, role permissions), whether the workflow_auth feature module is enabled (transition authorization: who may move an issue between states; separate from workflow approvals, which are not supported), "+
		"the caller's enterprise roles, the enterprise role list (use roles[].id as auth_id when auth_type=enterprise_role), "+
		"and optionally one role's detail. Call this before configuring workflows or transition auths; if can_manage_issue_types is false, "+
		"writing workflows/types/states requires an administrator role. Feature modules and the caller's roles come from an internal basic_info endpoint; "+
		"if it is unavailable the tool returns warnings and derives permissions/roles from auths and the member API. Read-only; members can call it."),
	mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID"), mcp.Required()),
	mcp.WithBoolean("include_roles", mcp.Description("Include enterprise roles list (default true)."), mcp.DefaultBool(true)),
	mcp.WithString("role_search", mcp.Description("Filter enterprise roles by name keyword.")),
	mcp.WithNumber("role_id", mcp.Description("Optional enterprise role ID to load role detail (is_admin / admin_rules). Requires read_role permission; role_detail is null with a warning if it cannot be read."), mcp.Min(1)),
	mcp.WithNumber("role_page", mcp.Description("Enterprise roles page number (default 1)."), mcp.Min(1)),
	mcp.WithNumber("role_per_page", mcp.Description("Enterprise roles page size (default 100, max 100)."), mcp.Min(1), mcp.Max(100)),
	mcp.WithReadOnlyHintAnnotation(true),
)

func GetWorkflowPermissionContextHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(arguments, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	includeRoles, includeRolesPresent, err := getBoolArg(arguments, "include_roles")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !includeRolesPresent {
		includeRoles = true
	}
	roleSearch, _, err := getStringArg(arguments, "role_search")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	roleID, hasRoleID, err := getIntArg(arguments, "role_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if hasRoleID && roleID <= 0 {
		return mcp.NewToolResultError("role_id must be a positive enterprise role ID."), nil
	}
	rolePage, rolePagePresent, err := getIntArg(arguments, "role_page")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !rolePagePresent || rolePage < 1 {
		rolePage = 1
	}
	rolePerPage, rolePerPagePresent, err := getIntArg(arguments, "role_per_page")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !rolePerPagePresent || rolePerPage < 1 {
		rolePerPage = 100
	}
	if rolePerPage > 100 {
		rolePerPage = 100
	}

	warnings := make([]string, 0)

	// Core: caller permissions.
	permissions, err := fetchPermissions(ctx, enterpriseID, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}

	// Caller identity (non-fatal; basic_info can also supply it).
	userID := 0
	userOut := map[string]any{}
	if user, err := fetchCurrentUser(ctx, opts...); err != nil {
		warnings = append(warnings, "current user lookup failed: "+errorDetail(err))
	} else {
		userID = user.ID
		userOut = map[string]any{"id": user.ID, "username": firstNonEmpty(user.Username, user.Login), "name": user.Name}
	}

	// Feature modules + member roles come from the (undocumented) basic_info endpoint.
	var workflowAuthEnabled any = nil
	modulesKnown := false
	modules := []string{}
	myRoles := make([]map[string]any, 0)
	if info, err := fetchBasicInfo(ctx, enterpriseID, opts...); err != nil {
		warnings = append(warnings, "enterprise modules (workflow_auth) could not be determined: "+errorDetail(err))
	} else {
		if info.Modules == nil {
			warnings = append(warnings, "enterprise modules list was missing from basic_info; workflow_auth availability is unknown.")
		} else {
			modulesKnown = true
			modules = info.Modules
			enabled := false
			for _, module := range modules {
				if module == "workflow_auth" {
					enabled = true
					break
				}
			}
			workflowAuthEnabled = enabled
			if !enabled {
				warnings = append(warnings, "workflow_auth module is not enabled: transition authorization configuration will not take effect (PUT workflow silently ignores relations[].auths).")
			}
		}
		if info.Member != nil {
			if userID == 0 {
				userID = info.Member.ID
				userOut = map[string]any{"id": info.Member.ID, "username": firstNonEmpty(info.Member.Username, ""), "name": info.Member.Name}
			} else if len(userOut) > 0 {
				if userOut["username"] == "" {
					userOut["username"] = info.Member.Username
				}
				if userOut["name"] == "" {
					userOut["name"] = info.Member.Name
				}
			}
			myRoles = rolesToMaps(memberRoles(info.Member))
		}
	}

	// Fallback for caller roles when basic_info did not provide them.
	if len(myRoles) == 0 && userID > 0 {
		if member, err := fetchMember(ctx, enterpriseID, userID, opts...); err != nil {
			warnings = append(warnings, "member roles lookup failed: "+errorDetail(err))
		} else {
			myRoles = rolesToMaps(memberRoles(member))
		}
	}
	if userID > 0 && len(userOut) == 0 {
		userOut["id"] = userID
	}

	// Enterprise roles (for enterprise_role auth_id).
	rolesOut := make([]map[string]any, 0)
	rolesTotal := 0
	if includeRoles {
		query := map[string]any{"page": rolePage, "per_page": rolePerPage}
		if strings.TrimSpace(roleSearch) != "" {
			query["search"] = strings.TrimSpace(roleSearch)
		}
		list, err := fetchEnterpriseRoles(ctx, enterpriseID, query, opts...)
		if err != nil {
			warnings = append(warnings, "enterprise roles lookup failed: "+errorDetail(err))
		} else {
			rolesTotal = list.TotalCount
			for _, role := range list.Data {
				rolesOut = append(rolesOut, roleToMap(role))
			}
			if list.TotalCount > len(list.Data) {
				warnings = append(warnings, fmt.Sprintf("enterprise roles are paginated: showing %d of %d; use role_page/role_per_page to load more.", len(list.Data), list.TotalCount))
			}
		}
	}

	// Optional role detail (requires read_role; degrade with a warning on 403).
	var roleDetail any = nil
	if hasRoleID && roleID > 0 {
		body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/enterprise_roles/%d", enterpriseID, roleID), nil, nil, opts...)
		if err != nil {
			if apiErr, ok := err.(*utils.GiteeError); ok && apiErr.Code == http.StatusForbidden {
				warnings = append(warnings, "role detail requires read_role permission (current token lacks it); use the roles list or ask an administrator.")
			} else {
				warnings = append(warnings, "role detail lookup failed: "+errorDetail(err))
			}
		} else {
			var raw map[string]any
			if decodeErr := decodeBody(body, &raw); decodeErr != nil {
				warnings = append(warnings, "role detail response could not be parsed: "+decodeErr.Error())
			} else {
				roleDetail = map[string]any{
					"id":                raw["id"],
					"name":              raw["name"],
					"description":       raw["description"],
					"ident":             raw["ident"],
					"is_system_default": raw["is_system_default"],
					"is_default":        raw["is_default"],
					"is_admin":          raw["is_admin"],
					"admin_rules":       raw["admin_rules"],
				}
			}
		}
	}

	result := map[string]any{
		"enterprise_id":           enterpriseID,
		"user":                    userOut,
		"is_enterprise_admin":     permissions["admin_enterprise"],
		"can_manage_issue_types":  permissions["setting_issue_type"],
		"can_read_issue_types":    permissions["read_issue_type"],
		"can_manage_roles":        permissions["setting_role"],
		"can_read_roles":          permissions["read_role"],
		"can_change_member_roles": permissions["change_role"],
		"can_read_issue":          permissions["read_issue"],
		"can_create_issue":        permissions["create_issue"],
		"my_roles":                myRoles,
		"workflow_auth_enabled":   workflowAuthEnabled,
		"modules":                 modules,
		"roles_total_count":       rolesTotal,
		"role_detail":             roleDetail,
		"warnings":                warnings,
	}
	if includeRoles {
		result["roles"] = rolesOut
	}
	if !modulesKnown {
		result["modules_known"] = false
	} else {
		result["modules_known"] = true
	}
	if !permissions["setting_issue_type"] {
		warnings = append(warnings, "current token cannot manage issue types/workflows (auths.setting_issue_type=false); write tools require an enterprise administrator with the issue_type_status setting permission.")
		result["warnings"] = warnings
	}
	return utils.MCPJSONResult(result)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func memberRoles(member *rawMember) []rawEnterpriseRole {
	if member == nil {
		return nil
	}
	if len(member.EnterpriseRoles) > 0 {
		return member.EnterpriseRoles
	}
	if member.EnterpriseRole != nil {
		return []rawEnterpriseRole{*member.EnterpriseRole}
	}
	return nil
}

func rolesToMaps(roles []rawEnterpriseRole) []map[string]any {
	out := make([]map[string]any, 0, len(roles))
	for _, role := range roles {
		out = append(out, map[string]any{
			"id":                role.ID,
			"name":              role.Name,
			"description":       role.Description,
			"ident":             role.Ident,
			"is_system_default": role.IsSystemDefault,
			"is_default":        role.IsDefault,
		})
	}
	return out
}

func roleToMap(role rawEnterpriseRole) map[string]any {
	return map[string]any{
		"id":                role.ID,
		"name":              role.Name,
		"description":       role.Description,
		"ident":             role.Ident,
		"is_system_default": role.IsSystemDefault,
		"is_default":        role.IsDefault,
		"member_count":      role.MemberCount,
		"can_set_default":   role.CanSetDefault,
	}
}
