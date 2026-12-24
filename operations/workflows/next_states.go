package workflows

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	NextStatesModeAvailable = "available"
	NextStatesModeRaw       = "raw"
)

// ListIssueNextStatesHandleFunc computes permission-aware available states for
// one issue in mode=available, or returns the raw upstream API result in
// mode=raw (the historical behavior).
func ListIssueNextStatesHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(arguments, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	issueID, err := requireStringArg(arguments, "issue_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	mode, modePresent, err := getStringArg(arguments, "mode")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if !modePresent || mode == "" {
		mode = NextStatesModeAvailable
	}
	if mode != NextStatesModeAvailable && mode != NextStatesModeRaw {
		return mcp.NewToolResultError(fmt.Sprintf("Invalid mode %q. Allowed values: available, raw.", mode)), nil
	}

	if mode == NextStatesModeRaw {
		query := map[string]any{}
		if !isAllDigits(issueID) {
			query["qt"] = "ident"
		}
		body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issues/%s/issue_states", enterpriseID, issueID), query, nil, opts...)
		if err != nil {
			return utils.MCPErrorResult(err)
		}
		var data any
		if err := decodeBody(body, &data); err != nil {
			return utils.MCPErrorResult(err)
		}
		return utils.MCPJSONResult(data)
	}

	issue, err := fetchIssueDetail(ctx, enterpriseID, issueID, opts...)
	if err != nil {
		// The raw /issues/{id}/issue_states endpoint has a looser read check than
		// the issue detail endpoint. Preserve the historical ability to query next
		// states when detail is forbidden, and clearly mark the fallback payload.
		if apiErr, ok := err.(*utils.GiteeError); ok && apiErr.Code == http.StatusForbidden {
			return rawNextStatesFallback(ctx, enterpriseID, issueID, "issue detail is not readable with the current token (403); returned the raw next-states API payload, which does not filter by transition authorization.", opts...)
		}
		return utils.MCPErrorResult(err)
	}
	if issue.IssueType == nil || issue.IssueType.ID <= 0 {
		return mcp.NewToolResultError("Issue type is missing from the issue detail response; cannot compute available states."), nil
	}
	if issue.IssueStateID <= 0 {
		return mcp.NewToolResultError("Current issue_state_id is missing from the issue detail response; cannot compute available states."), nil
	}
	workflow, err := fetchWorkflow(ctx, enterpriseID, issue.IssueType.ID, opts...)
	if err != nil {
		return rawNextStatesFallback(ctx, enterpriseID, issueID, "could not load the issue type workflow ("+errorDetail(err)+"); returned the raw next-states API payload, which does not filter by transition authorization.", opts...)
	}
	currentState, ok := findRawState(workflow, issue.IssueStateID)
	if !ok {
		return mcp.NewToolResultError(fmt.Sprintf("Current state %d is not part of the workflow of issue type %d.", issue.IssueStateID, issue.IssueType.ID)), nil
	}

	warnings := make([]string, 0)

	// Caller identity, roles, admin flag, and workflow_auth module availability.
	userID := 0
	if user, err := fetchCurrentUser(ctx, opts...); err != nil {
		warnings = append(warnings, "current user lookup failed: "+errorDetail(err))
	} else {
		userID = user.ID
	}
	permissions, permErr := fetchPermissions(ctx, enterpriseID, opts...)
	if permErr != nil {
		warnings = append(warnings, "caller permissions lookup failed: "+errorDetail(permErr))
	}
	isAdmin := permissions["admin_enterprise"]

	moduleKnown := false
	moduleEnabled := true
	myRoleIDs := map[int]bool{}
	if info, err := fetchBasicInfo(ctx, enterpriseID, opts...); err != nil {
		warnings = append(warnings, "enterprise modules (workflow_auth) could not be determined; assuming transition enforcement is enabled: "+errorDetail(err))
	} else {
		if info.Modules == nil {
			warnings = append(warnings, "enterprise modules (workflow_auth) were missing from basic_info; assuming transition enforcement is enabled.")
		} else {
			moduleKnown = true
			moduleEnabled = false
			for _, module := range info.Modules {
				if module == "workflow_auth" {
					moduleEnabled = true
					break
				}
			}
		}
		if info.Member != nil {
			if userID == 0 {
				userID = info.Member.ID
			}
			for _, role := range memberRoles(info.Member) {
				myRoleIDs[role.ID] = true
			}
		}
	}
	if len(myRoleIDs) == 0 && userID > 0 {
		if member, err := fetchMember(ctx, enterpriseID, userID, opts...); err != nil {
			warnings = append(warnings, "member roles lookup failed: "+errorDetail(err))
		} else {
			for _, role := range memberRoles(member) {
				myRoleIDs[role.ID] = true
			}
		}
	}

	programOwner := false
	if issue.ProgramID > 0 && !isAdmin {
		// The runtime bypass is program.is_assignee?(updated_by.id). Prefer the
		// project assignee when the program detail is readable; otherwise fall
		// back to admin_program (which also covers global project-setting roles).
		programDetail, programErr := fetchProgramDetail(ctx, enterpriseID, issue.ProgramID, opts...)
		if programErr == nil {
			switch {
			case programDetail.Assignee != nil:
				programOwner = userID > 0 && programDetail.Assignee.ID == userID
			case programDetail.AssigneeID > 0:
				programOwner = userID > 0 && programDetail.AssigneeID == userID
			}
		} else {
			if auths, authsErr := fetchProgramOperateAuths(ctx, enterpriseID, issue.ProgramID, opts...); authsErr != nil {
				warnings = append(warnings, "project operate permissions lookup failed: "+errorDetail(authsErr))
			} else if auths["admin_program"] {
				programOwner = true
				warnings = append(warnings, "project assignee could not be read ("+errorDetail(programErr)+"); project owner bypass is approximated from the admin_program permission.")
			} else {
				warnings = append(warnings, "project assignee could not be read ("+errorDetail(programErr)+"); project owner bypass was not applied.")
			}
		}
	}

	modeName := "enforced"
	switch {
	case moduleKnown && !moduleEnabled:
		modeName = "module_disabled"
	case isAdmin:
		modeName = "admin_bypass"
	case programOwner:
		modeName = "project_owner_bypass"
	}

	authorID := 0
	if issue.Author != nil {
		authorID = issue.Author.ID
	}
	assigneeID := 0
	if issue.Assignee != nil {
		assigneeID = issue.Assignee.ID
	}
	collaboratorIDs := map[int]bool{}
	for _, user := range issue.Collaborators {
		collaboratorIDs[user.ID] = true
	}

	relationsByTarget := map[int]rawWorkflowRelation{}
	for _, relation := range workflow.Relations {
		if relation.CurrentStateID == issue.IssueStateID {
			relationsByTarget[relation.NextStateID] = relation
		}
	}

	available := make([]map[string]any, 0)
	blocked := make([]map[string]any, 0)
	for _, target := range workflow.IssueStates {
		if target.ID == issue.IssueStateID {
			continue
		}
		entry := map[string]any{
			"state_id": target.ID,
			"title":    target.Title,
			"category": target.Category,
		}
		switch modeName {
		case "module_disabled":
			entry["reason"] = "module_disabled"
			entry["requires_auth"] = false
			available = append(available, entry)
			continue
		case "admin_bypass", "project_owner_bypass":
			entry["reason"] = modeName
			entry["requires_auth"] = false
			available = append(available, entry)
			continue
		}

		relation, hasEdge := relationsByTarget[target.ID]
		if !hasEdge {
			if currentState.stateToAny() {
				entry["reason"] = "state_to_any"
				entry["requires_auth"] = false
				available = append(available, entry)
			} else {
				entry["reason"] = "no_transition"
				entry["requires_auth"] = false
				blocked = append(blocked, entry)
			}
			continue
		}
		if !relation.HasAuth {
			entry["reason"] = "edge_no_auth"
			entry["requires_auth"] = false
			available = append(available, entry)
			continue
		}
		auths, authErr := fetchAuths(ctx, enterpriseID, issue.IssueType.ID, issue.IssueStateID, target.ID, opts...)
		if authErr != nil {
			entry["reason"] = "auth_lookup_failed"
			entry["requires_auth"] = true
			blocked = append(blocked, entry)
			warnings = append(warnings, fmt.Sprintf("failed to load auths for transition %d -> %d: %s", issue.IssueStateID, target.ID, errorDetail(authErr)))
			continue
		}
		if authsAllow(auths, userID, authorID, assigneeID, collaboratorIDs, myRoleIDs) {
			entry["reason"] = "auth_matched"
			entry["requires_auth"] = true
			available = append(available, entry)
		} else {
			entry["reason"] = "no_permission"
			entry["requires_auth"] = true
			entry["required_auths"] = auths
			blocked = append(blocked, entry)
		}
	}

	if modeName == "module_disabled" {
		warnings = append(warnings, "workflow_auth module is not enabled; the server does not enforce transition edges or auths, so all other states are listed as available.")
	}
	if modeName == "admin_bypass" {
		warnings = append(warnings, "current user is an enterprise administrator; transition and auth checks are bypassed at runtime.")
	}
	if modeName == "project_owner_bypass" {
		warnings = append(warnings, "current user is the project owner/assignee; transition and auth checks are bypassed at runtime.")
	}
	if modeName == "enforced" && len(myRoleIDs) == 0 && userID > 0 {
		warnings = append(warnings, "no enterprise roles were found for the current user; enterprise_role auth rules cannot match.")
	}
	warnings = append(warnings, "Computed for the current token user from workflow and auth configuration; actual update results remain authoritative.")

	currentTitle := currentState.Title
	if issue.IssueState != nil && issue.IssueState.Title != "" {
		currentTitle = issue.IssueState.Title
	}
	currentCategory := currentState.Category
	if currentCategory == "" {
		currentCategory = issue.State
	}

	return utils.MCPJSONResult(map[string]any{
		"issue": map[string]any{
			"id":            issue.ID,
			"ident":         issue.Ident,
			"title":         issue.Title,
			"issue_type":    map[string]any{"id": issue.IssueType.ID, "title": issue.IssueType.Title},
			"current_state": map[string]any{"id": currentState.ID, "title": currentTitle, "category": currentCategory},
			"program_id":    issue.ProgramID,
		},
		"mode":      modeName,
		"available": available,
		"blocked":   blocked,
		"warnings":  warnings,
	})
}

func authsAllow(auths []rawAuthEntry, userID, authorID, assigneeID int, collaboratorIDs, roleIDs map[int]bool) bool {
	if userID <= 0 {
		return false
	}
	for _, auth := range auths {
		switch auth.AuthType {
		case "issue_creator":
			if auth.AuthID == 0 && userID == authorID {
				return true
			}
		case "issue_assignee":
			if auth.AuthID == 0 && userID == assigneeID {
				return true
			}
		case "issue_collaborator":
			if auth.AuthID == 0 && collaboratorIDs[userID] {
				return true
			}
		case "enterprise_role":
			if auth.AuthID > 0 && roleIDs[auth.AuthID] {
				return true
			}
		}
	}
	return false
}

func rawNextStatesFallback(ctx context.Context, enterpriseID int, issueID, reason string, opts ...utils.Option) (*mcp.CallToolResult, error) {
	query := map[string]any{}
	if !isAllDigits(issueID) {
		query["qt"] = "ident"
	}
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issues/%s/issue_states", enterpriseID, issueID), query, nil, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	var data map[string]any
	if err := decodeBody(body, &data); err != nil {
		return utils.MCPErrorResult(err)
	}
	if data == nil {
		data = map[string]any{}
	}
	data["mode"] = "raw_fallback"
	data["warnings"] = []string{reason}
	return utils.MCPJSONResult(data)
}
