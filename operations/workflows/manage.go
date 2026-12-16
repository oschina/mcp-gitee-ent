package workflows

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	ManageIssueType  = "manage_issue_type"
	ManageIssueState = "manage_issue_state"
)

var ManageIssueTypeTool = mcp.NewTool(ManageIssueType,
	mcp.WithDescription("Manage task types. action=create creates a type (optionally with an initial state set; the server fills missing open/progressing/closed categories and newly created types may start with all state_to_any enabled, so configure explicit transitions with update_issue_type_workflow); "+
		"action=update changes only basic fields (title, category, description, template) and never changes the state set; "+
		"action=copy copies a type with its states, transitions, transition auths and fields (not the canvas); "+
		"action=delete deletes a type (destructive: the last type cannot be deleted and a type used by any issue is rejected by the server). "+
		"Type titles are validated by the server: at most 8 Chinese characters or 16 ASCII characters/symbols (mixed titles follow the server's counting; keep them short). "+
		"Use update_issue_type_workflow to change states/transitions/start state."),
	mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID"), mcp.Required()),
	mcp.WithString("action", mcp.Description("Operation: create, update, copy, or delete."), mcp.Required(), mcp.Enum("create", "update", "copy", "delete")),
	mcp.WithNumber("issue_type_id", mcp.Description("Task type ID. Required for update, copy, delete."), mcp.Min(1)),
	mcp.WithString("title", mcp.Description("Type title. Required for create and copy; optional for update.")),
	mcp.WithString("category", mcp.Description("Issue type category: task, bug, requirement (feature is accepted as an alias of requirement). Defaults to task for create."), mcp.Enum("task", "bug", "requirement", "feature")),
	mcp.WithString("description", mcp.Description("Type description. Optional for create/update/copy.")),
	mcp.WithString("template", mcp.Description("Issue content template. Optional for create/update.")),
	mcp.WithArray("issue_state_ids", mcp.Description("For create: ordered state IDs for the new type (array of positive IDs). All states in the set; category subsets below mark progressing/closed/rejected."), mcp.Items(map[string]any{"type": "number"})),
	mcp.WithArray("progressing_state_ids", mcp.Description("For create: state IDs whose category is progressing; must be a subset of issue_state_ids."), mcp.Items(map[string]any{"type": "number"})),
	mcp.WithArray("closed_state_ids", mcp.Description("For create: state IDs whose category is closed; must be a subset of issue_state_ids."), mcp.Items(map[string]any{"type": "number"})),
	mcp.WithArray("rejected_state_ids", mcp.Description("For create: state IDs whose category is rejected; must be a subset of issue_state_ids."), mcp.Items(map[string]any{"type": "number"})),
	mcp.WithDestructiveHintAnnotation(true),
)

var ManageIssueStateTool = mcp.NewTool(ManageIssueState,
	mcp.WithDescription("Manage enterprise issue states (the state pool). action=create creates a state (title and icon required); "+
		"action=update updates a state (title and icon are both required by the API; color/command optional); "+
		"action=delete deletes a state (destructive: a state referenced by an issue type or used by any issue is rejected by the server; the tool pre-checks state detail for types_using/issues_using and returns a readable error). "+
		"State titles must be unique, and command (when provided) must be unique in the enterprise. "+
		"Use list_issue_states to find existing state IDs and get_issue_type_workflow to inspect a type's workflow."),
	mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID"), mcp.Required()),
	mcp.WithString("action", mcp.Description("Operation: create, update, or delete."), mcp.Required(), mcp.Enum("create", "update", "delete")),
	mcp.WithNumber("issue_state_id", mcp.Description("Issue state ID. Required for update and delete."), mcp.Min(1)),
	mcp.WithString("title", mcp.Description("State title. Required for create and update.")),
	mcp.WithString("icon", mcp.Description("State icon identifier, for example icon-task-state-21. Required for create and update.")),
	mcp.WithString("color", mcp.Description("State color, for example #4a90e2. Optional.")),
	mcp.WithString("command", mcp.Description("State command. Optional.")),
	mcp.WithDestructiveHintAnnotation(true),
)

func commaListArg(args map[string]any, keys ...string) (string, bool, error) {
	for _, key := range keys {
		list, present, err := getStringListArg(args, key)
		if err != nil {
			return "", true, err
		}
		if !present {
			continue
		}
		parts := make([]string, 0, len(list))
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item != "" {
				parts = append(parts, item)
			}
		}
		return strings.Join(parts, ","), true, nil
	}
	return "", false, nil
}

func parsePositiveIDList(text, label string) (string, error) {
	if strings.TrimSpace(text) == "" {
		return "", nil
	}
	parts := strings.Split(text, ",")
	ids := make([]string, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		number, err := strconv.Atoi(part)
		if err != nil || number <= 0 {
			return "", fmt.Errorf("%s contains invalid state id %q; expected positive integers", label, part)
		}
		ids = append(ids, strconv.Itoa(number))
	}
	return strings.Join(ids, ","), nil
}

func decodeAnyBody(body []byte) (any, error) {
	var data any
	if err := decodeBody(body, &data); err != nil {
		return nil, err
	}
	return data, nil
}

func manageIssueTypeHandleCreate(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	title, err := requireStringArg(args, "title")
	if err != nil {
		return mcp.NewToolResultError("action=create: " + err.Error()), nil
	}
	category := "task"
	if value, present, err := getStringArg(args, "category"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		value = strings.ToLower(strings.TrimSpace(value))
		switch value {
		case "task", "bug", "requirement", "feature":
			category = value
		default:
			return mcp.NewToolResultError(fmt.Sprintf("Invalid category %q. Allowed values: task, bug, requirement, feature.", value)), nil
		}
	}
	payload := map[string]any{"title": title, "category": category}
	if value, present, err := getStringArg(args, "description"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["description"] = value
	}
	if value, present, err := getStringArg(args, "template"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["template"] = value
	}
	stateIDsText, _, err := commaListArg(args, "issue_state_ids", "state_ids")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	stateIDsText, err = parsePositiveIDList(stateIDsText, "issue_state_ids")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	categoryLists := []struct {
		toolKeys []string
		apiKey   string
		label    string
	}{
		{[]string{"progressing_state_ids", "progressing_ids"}, "progressing_ids", "progressing_state_ids"},
		{[]string{"closed_state_ids", "closed_ids"}, "closed_ids", "closed_state_ids"},
		{[]string{"rejected_state_ids", "rejected_ids"}, "rejected_ids", "rejected_state_ids"},
	}
	stateIDSet := map[string]bool{}
	for _, id := range strings.Split(stateIDsText, ",") {
		if id != "" {
			stateIDSet[id] = true
		}
	}
	for _, mapping := range categoryLists {
		value, present, err := commaListArg(args, mapping.toolKeys...)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		value, err = parsePositiveIDList(value, mapping.label)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if !present || value == "" {
			continue
		}
		if stateIDsText == "" {
			return mcp.NewToolResultError(fmt.Sprintf("%s was provided without issue_state_ids; pass the full state set in issue_state_ids so category subsets can be validated.", mapping.label)), nil
		}
		for _, id := range strings.Split(value, ",") {
			if !stateIDSet[id] {
				return mcp.NewToolResultError(fmt.Sprintf("%s contains state id %s which is not in issue_state_ids; every category state must be part of the full state set.", mapping.label, id)), nil
			}
		}
		payload[mapping.apiKey] = value
	}
	if stateIDsText != "" {
		payload["state_ids"] = stateIDsText
	}
	body, err := callAPI(ctx, "POST", fmt.Sprintf("/%d/issue_types", enterpriseID), nil, payload, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	created, err := decodeAnyBody(body)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	return utils.MCPJSONResult(map[string]any{
		"issue_type": created,
		"notice":     "New types may have state_to_any=true on all states, so GET workflow can show a fully connected graph; use update_issue_type_workflow to set explicit transitions and a start state. The server auto-fills missing open/progressing/closed categories (from the enterprise state pool or default states), so verify the resulting state set with get_issue_type_workflow.",
	})
}

func manageIssueTypeHandleUpdate(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	issueTypeID, err := requirePositiveIntArg(args, "issue_type_id")
	if err != nil {
		return mcp.NewToolResultError("action=update: " + err.Error()), nil
	}
	for _, key := range []string{"issue_state_ids", "state_ids", "progressing_state_ids", "progressing_ids", "closed_state_ids", "closed_ids", "rejected_state_ids", "rejected_ids"} {
		if value, ok := args[key]; ok && value != nil {
			return mcp.NewToolResultError("action=update only updates basic type fields (title, category, description, template); use update_issue_type_workflow to change the state set instead."), nil
		}
	}
	payload := map[string]any{}
	if value, present, err := getStringArg(args, "title"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["title"] = strings.TrimSpace(value)
	}
	if value, present, err := getStringArg(args, "category"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		value = strings.ToLower(strings.TrimSpace(value))
		switch value {
		case "task", "bug", "requirement", "feature":
			payload["category"] = value
		default:
			return mcp.NewToolResultError(fmt.Sprintf("Invalid category %q. Allowed values: task, bug, requirement, feature.", value)), nil
		}
	}
	if value, present, err := getStringArg(args, "description"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["description"] = value
	}
	if value, present, err := getStringArg(args, "template"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["template"] = value
	}
	if len(payload) == 0 {
		return mcp.NewToolResultError("action=update requires at least one of title, category, description, template."), nil
	}
	body, err := callAPI(ctx, "PUT", fmt.Sprintf("/%d/issue_types/%d", enterpriseID, issueTypeID), nil, payload, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	updated, err := decodeAnyBody(body)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	return utils.MCPJSONResult(map[string]any{"issue_type": updated})
}

func manageIssueTypeHandleCopy(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	issueTypeID, err := requirePositiveIntArg(args, "issue_type_id")
	if err != nil {
		return mcp.NewToolResultError("action=copy: " + err.Error()), nil
	}
	title, err := requireStringArg(args, "title")
	if err != nil {
		return mcp.NewToolResultError("action=copy: " + err.Error()), nil
	}
	payload := map[string]any{"title": title}
	if value, present, err := getStringArg(args, "description"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["description"] = value
	}
	body, err := callAPI(ctx, "POST", fmt.Sprintf("/%d/issue_types/%d/copy", enterpriseID, issueTypeID), nil, payload, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	copied, err := decodeAnyBody(body)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	return utils.MCPJSONResult(map[string]any{
		"issue_type": copied,
		"notice":     "The copied type includes states, transitions, transition auths, approvals and fields, but not the canvas layout.",
	})
}

func manageIssueTypeHandleDelete(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	issueTypeID, err := requirePositiveIntArg(args, "issue_type_id")
	if err != nil {
		return mcp.NewToolResultError("action=delete: " + err.Error()), nil
	}
	if message, blocked := precheckIssueTypeDelete(ctx, enterpriseID, issueTypeID, opts...); blocked {
		return mcp.NewToolResultError(message), nil
	}
	body, err := callAPI(ctx, "DELETE", fmt.Sprintf("/%d/issue_types/%d", enterpriseID, issueTypeID), nil, nil, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	if len(strings.TrimSpace(string(body))) > 0 {
		return utils.MCPJSONResult(map[string]any{"ok": true, "issue_type_id": issueTypeID, "deleted": true, "response": string(body)})
	}
	return utils.MCPActionResult(map[string]any{"issue_type_id": issueTypeID, "deleted": true})
}

// precheckIssueTypeDelete mirrors the server's protection checks when the type
// list is readable. Any lookup failure is non-fatal and falls back to the DELETE
// call, whose server-side errors are passed through unchanged.
func precheckIssueTypeDelete(ctx context.Context, enterpriseID, issueTypeID int, opts ...utils.Option) (string, bool) {
	const perPage = 100
	const maxPages = 10
	for page := 1; page <= maxPages; page++ {
		list, err := fetchEnterpriseIssueTypes(ctx, enterpriseID, page, perPage, opts...)
		if err != nil {
			return "", false
		}
		for _, issueType := range list.Data {
			if issueType.ID != issueTypeID {
				continue
			}
			if issueType.IsAnyIssueUsing {
				return fmt.Sprintf("issue type %q (%d) is used by one or more issues; delete or move those issues first.", issueType.Title, issueType.ID), true
			}
			if list.TotalCount > 0 && list.TotalCount <= 1 {
				return "at least one issue type must remain; the server rejects deleting the last task type.", true
			}
		}
		if len(list.Data) == 0 || page*perPage >= list.TotalCount {
			break
		}
	}
	return "", false
}

func ManageIssueTypeHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	args, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(args, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	action, err := requireStringArg(args, "action")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "create":
		return manageIssueTypeHandleCreate(ctx, enterpriseID, args, opts...)
	case "update":
		return manageIssueTypeHandleUpdate(ctx, enterpriseID, args, opts...)
	case "copy":
		return manageIssueTypeHandleCopy(ctx, enterpriseID, args, opts...)
	case "delete":
		return manageIssueTypeHandleDelete(ctx, enterpriseID, args, opts...)
	default:
		return mcp.NewToolResultError(fmt.Sprintf("Invalid action %q. Allowed values: create, update, copy, delete.", action)), nil
	}
}

func ManageIssueStateHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	args, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(args, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	action, err := requireStringArg(args, "action")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	action = strings.ToLower(strings.TrimSpace(action))
	switch action {
	case "create":
		return manageIssueStateCreate(ctx, enterpriseID, args, opts...)
	case "update":
		return manageIssueStateUpdate(ctx, enterpriseID, args, opts...)
	case "delete":
		return manageIssueStateDelete(ctx, enterpriseID, args, opts...)
	default:
		return mcp.NewToolResultError(fmt.Sprintf("Invalid action %q. Allowed values: create, update, delete.", action)), nil
	}
}

func manageIssueStateCreate(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	title, err := requireStringArg(args, "title")
	if err != nil {
		return mcp.NewToolResultError("action=create: " + err.Error()), nil
	}
	icon, err := requireStringArg(args, "icon")
	if err != nil {
		return mcp.NewToolResultError("action=create: " + err.Error()), nil
	}
	payload := map[string]any{"title": title, "icon": icon}
	if value, present, err := getStringArg(args, "color"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["color"] = value
	}
	if value, present, err := getStringArg(args, "command"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["command"] = value
	}
	body, err := callAPI(ctx, "POST", fmt.Sprintf("/%d/issue_states", enterpriseID), nil, payload, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	created, err := decodeAnyBody(body)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	return utils.MCPJSONResult(map[string]any{"issue_state": created})
}

func manageIssueStateUpdate(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	issueStateID, err := requirePositiveIntArg(args, "issue_state_id")
	if err != nil {
		return mcp.NewToolResultError("action=update: " + err.Error()), nil
	}
	title, err := requireStringArg(args, "title")
	if err != nil {
		return mcp.NewToolResultError("action=update: " + err.Error()), nil
	}
	icon, err := requireStringArg(args, "icon")
	if err != nil {
		return mcp.NewToolResultError("action=update: " + err.Error() + " (the API requires title and icon together)"), nil
	}
	payload := map[string]any{"title": title, "icon": icon}
	if value, present, err := getStringArg(args, "color"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["color"] = value
	}
	if value, present, err := getStringArg(args, "command"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		payload["command"] = value
	}
	body, err := callAPI(ctx, "PUT", fmt.Sprintf("/%d/issue_states/%d", enterpriseID, issueStateID), nil, payload, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	updated, err := decodeAnyBody(body)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	return utils.MCPJSONResult(map[string]any{"issue_state": updated})
}

func manageIssueStateDelete(ctx context.Context, enterpriseID int, args map[string]any, opts ...utils.Option) (*mcp.CallToolResult, error) {
	issueStateID, err := requirePositiveIntArg(args, "issue_state_id")
	if err != nil {
		return mcp.NewToolResultError("action=delete: " + err.Error()), nil
	}
	// Pre-check references when the state detail is readable (same admin permission
	// as delete). A 403/404 is passed through by the delete call itself.
	if detail, detailErr := fetchStateDetail(ctx, enterpriseID, issueStateID, opts...); detailErr == nil {
		if detail.TypesUsing {
			return mcp.NewToolResultError(fmt.Sprintf("state %q (%d) is still referenced by one or more issue types; remove it from those workflows first (for example with update_issue_type_workflow states).", detail.Title, detail.ID)), nil
		}
		if detail.IssuesUsing {
			return mcp.NewToolResultError(fmt.Sprintf("state %q (%d) is used by issues; migrate or reassign those issues first.", detail.Title, detail.ID)), nil
		}
	} else if apiErr, ok := detailErr.(*utils.GiteeError); ok && apiErr.Code == http.StatusNotFound {
		return mcp.NewToolResultError(fmt.Sprintf("Issue state %d was not found.", issueStateID)), nil
	}
	body, err := callAPI(ctx, "DELETE", fmt.Sprintf("/%d/issue_states/%d", enterpriseID, issueStateID), nil, nil, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}
	if len(strings.TrimSpace(string(body))) > 0 {
		return utils.MCPJSONResult(map[string]any{"ok": true, "issue_state_id": issueStateID, "deleted": true, "response": string(body)})
	}
	return utils.MCPActionResult(map[string]any{"issue_state_id": issueStateID, "deleted": true})
}
