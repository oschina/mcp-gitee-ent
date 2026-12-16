package workflows

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const (
	GetIssueTypeWorkflow = "get_issue_type_workflow"
	ListIssueStates      = "list_issue_states"
)

var GetIssueTypeWorkflowTool = mcp.NewTool(GetIssueTypeWorkflow,
	mcp.WithDescription("Read task-type workflow information. Use view=summary without issue_type_ids for an overview of all types; "+
		"pass issue_type_ids (or issue_type_id) for specific types. view=topology returns states and transitions; "+
		"view=flow returns per-state inflow/outflow and degrees (use state_id to focus on one state). "+
		"include_usage adds current-issue counts per state; include_auths expands authorization rules for transitions with has_auth=true; "+
		"include_canvas returns the canvas layout. With issue_type_ids (or issue_type_id), every type is fetched individually (at most 20 per call). "+
		"include_usage, include_auths and include_canvas require issue_type_ids (or issue_type_id); include_auths automatically uses view=topology when view=summary was requested. "+
		"This is the single entry point for workflow lookups: do not call separate APIs for state attributes "+
		"(states already include category and is_start; start_state_ids is at the top level). "+
		"relations is the effective transition graph: state_to_any synthetic edges are merged and cannot be distinguished from explicit edges "+
		"(edge_source=explicit when source state_to_any=false or has_auth=true; otherwise explicit_or_synthetic means the edge may be synthetic). "+
		"Each item includes issue_type, state_count, relation_count, state_to_any_count, start_state_ids, start_fallback_state_ids, states, optional relations/canvas, and warnings. "+
		"Some detail fields (transition auths, usage statistics, canvas) come from internal enterprise endpoints; when they cannot be read the tool returns warnings and the other fields. "+
		"Read-only; members can call it."),
	mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID"), mcp.Required()),
	mcp.WithNumber("issue_type_id", mcp.Description("Task type ID. Shorthand for issue_type_ids=[this id]."), mcp.Min(1)),
	mcp.WithArray("issue_type_ids", mcp.Description("Task type IDs (max 20). Omit to list all types with view=summary."), mcp.Items(map[string]any{"type": "number"})),
	mcp.WithString("view", mcp.Description("View mode: summary (overview), topology (states + transitions), flow (per-state inflow/outflow). Defaults to summary when no type IDs are given, otherwise topology."), mcp.Enum("summary", "topology", "flow")),
	mcp.WithNumber("state_id", mcp.Description("Focus state ID for view=flow: only this state (and its incident transitions) is returned."), mcp.Min(1)),
	mcp.WithBoolean("include_usage", mcp.Description("Include usage_count per state from state usage statistics. Requires issue_type_ids (or issue_type_id)."), mcp.DefaultBool(false)),
	mcp.WithBoolean("include_auths", mcp.Description("Expand auths for transitions that have authorization configured (has_auth=true). Requires issue_type_ids (or issue_type_id); upgrades view=summary to topology."), mcp.DefaultBool(false)),
	mcp.WithBoolean("include_canvas", mcp.Description("Include workflow canvas layout. Requires issue_type_ids (or issue_type_id)."), mcp.DefaultBool(false)),
	mcp.WithNumber("page", mcp.Description("Page number for view=summary without issue_type_ids (default 1)."), mcp.Min(1)),
	mcp.WithNumber("per_page", mcp.Description("Page size for view=summary without issue_type_ids (default 20, max 100)."), mcp.Min(1), mcp.Max(100)),
	mcp.WithReadOnlyHintAnnotation(true),
)

var ListIssueStatesTool = mcp.NewTool(ListIssueStates,
	mcp.WithDescription("List the enterprise issue-state pool. Use this to find existing state IDs or titles to reuse when building a workflow, "+
		"or to see which issue types reference a state. Each item includes issue_types. State categories are per type: the pool has no global category; "+
		"when adding a pool state to another type, choose its category there (open/progressing/closed/rejected), and to inspect a state's category inside an existing type use get_issue_type_workflow. "+
		"For a type's workflow (category, state_to_any, transitions) use get_issue_type_workflow. Read-only; members can call it."),
	mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID"), mcp.Required()),
	mcp.WithString("search", mcp.Description("Search state title keyword.")),
	mcp.WithArray("issue_type_ids", mcp.Description("Only states used by these task type IDs (preferred form; array of positive IDs)."), mcp.Items(map[string]any{"type": "number"})),
	mcp.WithString("issue_type_id", mcp.Description("Legacy comma-separated task type IDs; prefer issue_type_ids.")),
	mcp.WithString("issue_type_category", mcp.Description("Filter by issue type category. requirement is accepted as an alias of feature; stored issue types report category=feature."), mcp.Enum("task", "bug", "requirement", "feature")),
	mcp.WithNumber("program_id", mcp.Description("Project ID filter.")),
	mcp.WithString("sort", mcp.Description("Sort field (created_at, updated_at)."), mcp.Enum("created_at", "updated_at")),
	mcp.WithString("direction", mcp.Description("Sort direction (asc, desc)."), mcp.Enum("asc", "desc")),
	mcp.WithNumber("page", mcp.Description("Page number, starting at 1."), mcp.Min(1)),
	mcp.WithNumber("per_page", mcp.Description("Page size, max 100."), mcp.Min(1), mcp.Max(100)),
	mcp.WithReadOnlyHintAnnotation(true),
)

type flowEntryOutput struct {
	StateID    int            `json:"state_id"`
	Title      string         `json:"title"`
	EdgeTitle  string         `json:"edge_title"`
	HasAuth    bool           `json:"has_auth"`
	EdgeSource string         `json:"edge_source"`
	Auths      []rawAuthEntry `json:"auths,omitempty"`
}

type stateOutput struct {
	ID         int                `json:"id"`
	Title      string             `json:"title"`
	Category   string             `json:"category,omitempty"`
	Serial     int                `json:"serial"`
	Icon       string             `json:"icon,omitempty"`
	Color      string             `json:"color,omitempty"`
	Command    string             `json:"command,omitempty"`
	StateToAny bool               `json:"state_to_any"`
	IsStart    bool               `json:"is_start"`
	UsageCount *int               `json:"usage_count,omitempty"`
	Inflow     *[]flowEntryOutput `json:"inflow,omitempty"`
	Outflow    *[]flowEntryOutput `json:"outflow,omitempty"`
	InDegree   *int               `json:"in_degree,omitempty"`
	OutDegree  *int               `json:"out_degree,omitempty"`
}

type relationOutput struct {
	CurrentStateID int            `json:"current_state_id"`
	NextStateID    int            `json:"next_state_id"`
	Title          string         `json:"title"`
	HasAuth        bool           `json:"has_auth"`
	EdgeSource     string         `json:"edge_source"`
	Auths          []rawAuthEntry `json:"auths,omitempty"`
}

type workflowItemOutput struct {
	IssueType             map[string]any     `json:"issue_type"`
	StateCount            int                `json:"state_count"`
	RelationCount         int                `json:"relation_count"`
	StateToAnyCount       int                `json:"state_to_any_count"`
	StartStateIDs         []int              `json:"start_state_ids"`
	StartFallbackStateIDs []int              `json:"start_fallback_state_ids"`
	States                []stateOutput      `json:"states"`
	Relations             []relationOutput   `json:"relations,omitempty"`
	Canvas                *rawWorkflowCanvas `json:"canvas,omitempty"`
	Warnings              []string           `json:"warnings,omitempty"`
}

type edgeInfo struct {
	from       int
	to         int
	title      string
	hasAuth    bool
	edgeSource string
	auths      []rawAuthEntry
	hasAuths   bool
}

func GetIssueTypeWorkflowHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(arguments, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	ids := make([]int, 0)
	seen := map[int]bool{}
	addIDs := func(list []int) error {
		for _, id := range list {
			if id <= 0 {
				return fmt.Errorf("issue_type_ids must contain positive integers")
			}
			if !seen[id] {
				seen[id] = true
				ids = append(ids, id)
			}
		}
		return nil
	}
	if list, present, err := getIntListArg(arguments, "issue_type_ids"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		if err := addIDs(list); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}
	if single, present, err := getIntArg(arguments, "issue_type_id"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		if err := addIDs([]int{single}); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}

	view, viewPresent, err := getStringArg(arguments, "view")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	view = strings.ToLower(strings.TrimSpace(view))
	if viewPresent && view != "" && view != "summary" && view != "topology" && view != "flow" {
		return mcp.NewToolResultError(fmt.Sprintf("Invalid view %q. Allowed values: summary, topology, flow.", view)), nil
	}
	if view == "" {
		if len(ids) == 0 {
			view = "summary"
		} else {
			view = "topology"
		}
	}
	if len(ids) == 0 && view != "summary" {
		return mcp.NewToolResultError(fmt.Sprintf("view=%s requires issue_type_ids (or issue_type_id).", view)), nil
	}

	stateID, hasStateID, err := getIntArg(arguments, "state_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if hasStateID && view != "flow" {
		return mcp.NewToolResultError("state_id is only supported with view=flow."), nil
	}
	if hasStateID && stateID <= 0 {
		return mcp.NewToolResultError("state_id must be a positive state ID."), nil
	}

	includeUsage, _, err := getBoolArg(arguments, "include_usage")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	includeAuths, _, err := getBoolArg(arguments, "include_auths")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	includeCanvas, _, err := getBoolArg(arguments, "include_canvas")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if len(ids) == 0 && (includeUsage || includeAuths || includeCanvas) {
		return mcp.NewToolResultError("include_usage, include_auths and include_canvas require issue_type_ids (or issue_type_id)."), nil
	}
	viewUpgradedForAuths := false
	if includeAuths && view == "summary" {
		view = "topology"
		viewUpgradedForAuths = true
	}

	page, pagePresent, err := getIntArg(arguments, "page")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !pagePresent || page < 1 {
		page = 1
	}
	perPage, perPagePresent, err := getIntArg(arguments, "per_page")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !perPagePresent || perPage < 1 {
		perPage = 20
	}
	if perPage > 100 {
		perPage = 100
	}

	if len(ids) > 20 {
		return mcp.NewToolResultError("At most 20 issue_type_ids can be requested at once; narrow the request or use view=summary without issue_type_ids."), nil
	}

	items := make([]workflowItemOutput, 0)
	totalCount := 0
	authBudget := 100
	switch {
	case len(ids) == 0:
		list, err := fetchWorkflowList(ctx, enterpriseID, map[string]any{"page": page, "per_page": perPage}, opts...)
		if err != nil {
			return utils.MCPErrorResult(err)
		}
		totalCount = list.TotalCount
		for i := range list.Data {
			item, buildErr := buildWorkflowItem(ctx, enterpriseID, &list.Data[i], "summary", 0, false, false, false, &authBudget, opts...)
			if buildErr != nil {
				return mcp.NewToolResultError(buildErr.Error()), nil
			}
			items = append(items, item)
		}
	default:
		// Always fetch requested types individually: the list endpoint's
		// issue_type_ids filter treats a comma-separated string as a single
		// integer, so passing multiple IDs there silently drops types.
		for _, issueTypeID := range ids {
			workflow, fetchErr := fetchWorkflow(ctx, enterpriseID, issueTypeID, opts...)
			if fetchErr != nil {
				return utils.MCPErrorResult(fetchErr)
			}
			item, buildErr := buildWorkflowItem(ctx, enterpriseID, workflow, view, stateID, includeUsage, includeAuths, includeCanvas, &authBudget, opts...)
			if buildErr != nil {
				return mcp.NewToolResultError(buildErr.Error()), nil
			}
			items = append(items, item)
		}
		totalCount = len(items)
	}

	warnings := make([]string, 0)
	warnings = append(warnings, "relations is the effective transition graph; for entries with edge_source=explicit_or_synthetic the edge may be synthetic and cannot be distinguished from an explicit row (edge_source=explicit is reliable).")
	if viewUpgradedForAuths {
		warnings = append(warnings, "view=summary was upgraded to topology because include_auths=true; relations and auths are included.")
	}
	if includeUsage {
		warnings = append(warnings, "usage_count counts current issues of the given type only; recycle-bin issues are not included.")
	}
	if includeAuths {
		warnings = append(warnings, "auths are fetched only for transitions whose has_auth is true.")
	}

	return utils.MCPJSONResult(map[string]any{
		"enterprise_id": enterpriseID,
		"total_count":   totalCount,
		"items":         items,
		"warnings":      warnings,
	})
}

func buildWorkflowItem(ctx context.Context, enterpriseID int, workflow *rawWorkflow, view string, focusStateID int, includeUsage, includeAuths, includeCanvas bool, authBudget *int, opts ...utils.Option) (workflowItemOutput, error) {
	item := workflowItemOutput{
		IssueType: map[string]any{
			"id":        workflow.IssueType.ID,
			"title":     workflow.IssueType.Title,
			"category":  workflow.IssueType.Category,
			"is_system": workflow.IssueType.IsSystem,
		},
		StateCount:            len(workflow.IssueStates),
		RelationCount:         len(workflow.Relations),
		StartStateIDs:         append([]int{}, workflow.StartStateIDs...),
		StartFallbackStateIDs: []int{},
	}
	if workflow.IssueType.Ident != "" {
		item.IssueType["ident"] = workflow.IssueType.Ident
	}
	if includeCanvas && workflow.Canvas != nil {
		item.Canvas = workflow.Canvas
	}

	stateTitles := make(map[int]string, len(workflow.IssueStates))
	stateToAny := make(map[int]bool, len(workflow.IssueStates))
	stateSerial := make(map[int]int, len(workflow.IssueStates))
	stateAnyCount := 0
	for _, state := range workflow.IssueStates {
		stateTitles[state.ID] = state.Title
		stateToAny[state.ID] = state.stateToAny()
		stateSerial[state.ID] = state.Serial
		if state.stateToAny() {
			stateAnyCount++
		}
	}
	item.StateToAnyCount = stateAnyCount

	warnings := make([]string, 0)
	if stateAnyCount > 0 {
		warnings = append(warnings, fmt.Sprintf("%d of %d states have state_to_any enabled; synthetic edges from those states are merged into relations and cannot be distinguished from explicit edges.", stateAnyCount, len(workflow.IssueStates)))
	}

	startSet := map[int]bool{}
	for _, id := range workflow.StartStateIDs {
		startSet[id] = true
		state, ok := findRawState(workflow, id)
		if !ok {
			warnings = append(warnings, fmt.Sprintf("start_state_ids references state %d which is not in issue_states.", id))
			continue
		}
		if state.Category != "" && state.Category != "open" {
			warnings = append(warnings, fmt.Sprintf("start state %q (%d) has category %q instead of open; historical data may be inconsistent.", state.Title, state.ID, state.Category))
		}
	}
	if len(workflow.StartStateIDs) == 0 {
		openStates := make([]rawWorkflowState, 0)
		for _, state := range workflow.IssueStates {
			if state.Category == "open" {
				openStates = append(openStates, state)
			}
		}
		sort.SliceStable(openStates, func(i, j int) bool { return openStates[i].Serial < openStates[j].Serial })
		if len(openStates) > 0 {
			item.StartFallbackStateIDs = []int{openStates[0].ID}
			warnings = append(warnings, fmt.Sprintf("start_state_ids is empty; start_fallback_state_ids lists the first open state by serial (%q).", openStates[0].Title))
		}
	}

	if focusStateID > 0 {
		if _, ok := stateTitles[focusStateID]; !ok {
			return workflowItemOutput{}, fmt.Errorf("state_id %d is not part of issue type %d", focusStateID, workflow.IssueType.ID)
		}
	}

	usage := map[int]int{}
	usageKnown := includeUsage
	if includeUsage {
		stats, err := fetchStateUsage(ctx, enterpriseID, workflow.IssueType.ID, workflow.stateIDs(), opts...)
		if err != nil {
			usageKnown = false
			warnings = append(warnings, "state usage statistics lookup failed: "+errorDetail(err))
		} else {
			usage = stats
		}
	}

	// Build effective edges (relations already contain synthesized state_to_any edges).
	edges := make([]edgeInfo, 0)
	authLookups := 0
	const maxAuthLookupsPerType = 100
	authLookupsCapped := false
	if view != "summary" {
		for _, rel := range workflow.Relations {
			edgeSource := "explicit"
			if stateToAny[rel.CurrentStateID] && !rel.HasAuth {
				edgeSource = "explicit_or_synthetic"
			}
			edge := edgeInfo{
				from:       rel.CurrentStateID,
				to:         rel.NextStateID,
				title:      rel.Title,
				hasAuth:    rel.HasAuth,
				edgeSource: edgeSource,
			}
			if includeAuths && rel.HasAuth {
				incidentToFocus := focusStateID == 0 || rel.CurrentStateID == focusStateID || rel.NextStateID == focusStateID
				if incidentToFocus {
					budgetExhausted := authBudget != nil && *authBudget <= 0
					if authLookups >= maxAuthLookupsPerType || budgetExhausted {
						if !authLookupsCapped {
							authLookupsCapped = true
							warnings = append(warnings, "auth lookup limit reached for this request; some transition auths are omitted. Narrow issue_type_ids or focus on one state_id to see all auths.")
						}
					} else {
						authLookups++
						if authBudget != nil {
							*authBudget--
						}
						auths, err := fetchAuths(ctx, enterpriseID, workflow.IssueType.ID, rel.CurrentStateID, rel.NextStateID, opts...)
						if err != nil {
							warnings = append(warnings, fmt.Sprintf("failed to load auths for transition %d -> %d: %s", rel.CurrentStateID, rel.NextStateID, errorDetail(err)))
						} else {
							edge.auths = auths
							edge.hasAuths = true
						}
					}
				}
			}
			edges = append(edges, edge)
		}
	}

	outflow := map[int][]flowEntryOutput{}
	inflow := map[int][]flowEntryOutput{}
	if view == "flow" {
		for _, edge := range edges {
			fromTitle := stateTitles[edge.from]
			toTitle := stateTitles[edge.to]
			outEntry := flowEntryOutput{
				StateID:    edge.to,
				Title:      toTitle,
				EdgeTitle:  edge.title,
				HasAuth:    edge.hasAuth,
				EdgeSource: edge.edgeSource,
			}
			inEntry := flowEntryOutput{
				StateID:    edge.from,
				Title:      fromTitle,
				EdgeTitle:  edge.title,
				HasAuth:    edge.hasAuth,
				EdgeSource: edge.edgeSource,
			}
			if edge.hasAuths {
				outEntry.Auths = edge.auths
				inEntry.Auths = edge.auths
			}
			outflow[edge.from] = append(outflow[edge.from], outEntry)
			inflow[edge.to] = append(inflow[edge.to], inEntry)
		}
		sortFlowEntries := func(entries []flowEntryOutput) {
			sort.SliceStable(entries, func(i, j int) bool {
				left, right := stateSerial[entries[i].StateID], stateSerial[entries[j].StateID]
				if left != right {
					return left < right
				}
				return entries[i].StateID < entries[j].StateID
			})
		}
		for id := range outflow {
			sortFlowEntries(outflow[id])
		}
		for id := range inflow {
			sortFlowEntries(inflow[id])
		}
	}

	for _, state := range workflow.IssueStates {
		if view == "flow" && focusStateID > 0 && state.ID != focusStateID {
			continue
		}
		output := stateOutput{
			ID:         state.ID,
			Title:      state.Title,
			Category:   state.Category,
			Serial:     state.Serial,
			Icon:       state.Icon,
			Color:      state.Color,
			Command:    state.Command,
			StateToAny: state.stateToAny(),
			IsStart:    startSet[state.ID],
		}
		if includeUsage && usageKnown {
			count := usage[state.ID]
			output.UsageCount = &count
		}
		if view == "flow" {
			inEntries := inflow[state.ID]
			outEntries := outflow[state.ID]
			if inEntries == nil {
				inEntries = []flowEntryOutput{}
			}
			if outEntries == nil {
				outEntries = []flowEntryOutput{}
			}
			output.Inflow = &inEntries
			output.Outflow = &outEntries
			inDegree := len(inEntries)
			outDegree := len(outEntries)
			output.InDegree = &inDegree
			output.OutDegree = &outDegree
		}
		item.States = append(item.States, output)
	}

	if view != "summary" {
		for _, edge := range edges {
			if view == "flow" && focusStateID > 0 && edge.from != focusStateID && edge.to != focusStateID {
				continue
			}
			relation := relationOutput{
				CurrentStateID: edge.from,
				NextStateID:    edge.to,
				Title:          edge.title,
				HasAuth:        edge.hasAuth,
				EdgeSource:     edge.edgeSource,
			}
			if edge.hasAuths {
				relation.Auths = edge.auths
			}
			item.Relations = append(item.Relations, relation)
		}
	}

	item.Warnings = warnings
	return item, nil
}

func findRawState(workflow *rawWorkflow, id int) (*rawWorkflowState, bool) {
	for i := range workflow.IssueStates {
		if workflow.IssueStates[i].ID == id {
			return &workflow.IssueStates[i], true
		}
	}
	return nil, false
}

func ListIssueStatesHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(arguments, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	query := map[string]any{}
	if value, present, err := getStringArg(arguments, "search"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present && strings.TrimSpace(value) != "" {
		query["search"] = strings.TrimSpace(value)
	}
	issueTypeIDs := make([]string, 0)
	if list, present, err := getIntListArg(arguments, "issue_type_ids"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		for _, id := range list {
			if id <= 0 {
				return mcp.NewToolResultError("issue_type_ids must contain positive integers."), nil
			}
			issueTypeIDs = append(issueTypeIDs, fmt.Sprintf("%d", id))
		}
	}
	if rawIDs, present, err := getStringListArg(arguments, "issue_type_id"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		for _, rawID := range rawIDs {
			parsed, convErr := strconv.Atoi(strings.TrimSpace(rawID))
			if convErr != nil || parsed <= 0 {
				return mcp.NewToolResultError(fmt.Sprintf("Parameter issue_type_id must be a comma-separated list of positive integers, got %q.", rawID)), nil
			}
			issueTypeIDs = append(issueTypeIDs, fmt.Sprintf("%d", parsed))
		}
	}
	if len(issueTypeIDs) > 0 {
		query["issue_type_id"] = strings.Join(issueTypeIDs, ",")
	}
	if value, present, err := getStringArg(arguments, "issue_type_category"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present && value != "" {
		query["issue_type_category"] = value
	}
	if value, present, err := getIntArg(arguments, "program_id"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		query["program_id"] = value
	}
	if value, present, err := getStringArg(arguments, "sort"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present && value != "" {
		query["sort"] = value
	}
	if value, present, err := getStringArg(arguments, "direction"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present && value != "" {
		query["direction"] = value
	}
	if value, present, err := getIntArg(arguments, "page"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		query["page"] = value
	}
	if value, present, err := getIntArg(arguments, "per_page"); err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	} else if present {
		query["per_page"] = value
	}

	list, err := fetchIssueStates(ctx, enterpriseID, query, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}

	data := make([]map[string]any, 0, len(list.Data))
	for _, state := range list.Data {
		issueTypes := make([]map[string]any, 0, len(state.IssueTypes))
		for _, issueType := range state.IssueTypes {
			issueTypes = append(issueTypes, map[string]any{
				"id":        issueType.ID,
				"title":     issueType.Title,
				"category":  issueType.Category,
				"ident":     issueType.Ident,
				"is_system": issueType.IsSystem,
			})
		}
		data = append(data, map[string]any{
			"id":          state.ID,
			"title":       state.Title,
			"color":       state.Color,
			"icon":        state.Icon,
			"command":     state.Command,
			"serial":      state.Serial,
			"issue_types": issueTypes,
			"created_at":  state.CreatedAt,
			"updated_at":  state.UpdatedAt,
		})
	}
	return utils.MCPJSONResult(map[string]any{
		"total_count": list.TotalCount,
		"data":        data,
		"notes":       []string{"serial is the global state ordering; for per-type ordering and category use get_issue_type_workflow."},
	})
}
