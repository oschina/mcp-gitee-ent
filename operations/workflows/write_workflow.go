package workflows

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
	"github.com/mark3labs/mcp-go/mcp"
)

const UpdateIssueTypeWorkflow = "update_issue_type_workflow"

var UpdateIssueTypeWorkflowTool = newUpdateIssueTypeWorkflowTool()

func newUpdateIssueTypeWorkflowTool() mcp.Tool {
	tool := mcp.NewTool(UpdateIssueTypeWorkflow,
		mcp.WithDescription("Update a task type workflow: state set (states), transitions, transition authorization, start state, and canvas. "+
			"Every field is optional; omitted fields are left unchanged. dry_run defaults to true and returns a plan + diff without writing; pass dry_run=false to apply, then the tool verifies by reading the workflow back. "+
			"states: when provided it is the complete target state set unless preserve_unlisted_states=true. Entries use id or title to reuse existing states; {title, create:true, category} creates a missing enterprise state first. "+
			"Changing an existing state's category also changes state/state_int for every issue of this type currently in that state (server callback); see diff.state_category_changes and the warning. "+
			"At least one open, progressing and closed state must remain; removing a state used by issues of this type is rejected; issue_state_ids order does not reorder existing states (read-back states are sorted by serial, so a newly added state may appear after older states even if listed first). "+
			"transitions: when provided, replaces ALL explicit transitions (unlisted edges are deleted and their auths removed) and clears state_to_any on every state; omit to keep transitions unchanged; [] clears all transitions. "+
			"Sending states alone does NOT clear state_to_any on retained states whose category is unchanged; only newly added state references and states whose category changes are stored with state_to_any=false. "+
			"Adding a new state reference to a non-system type may auto-create incoming transitions from existing states; pass transitions explicitly to control the graph. "+
			"Each transition is {from, to, title?, auths?}, where from/to are state IDs or titles. Omit title to preserve an existing edge title (or use the server default). "+
			"transitions[].auths: omit to preserve existing auths on an existing edge; [] clears; a non-empty list replaces. "+
			"transition_auths updates auths via workflow/auths without replacing the transition graph; when transitions is omitted, an edge that is not currently present is created implicitly (with a warning); when transitions is provided, each transition_auths edge must already be listed in transitions. "+
			"start_state accepts a state ID or title; 0 or null clears the start state; it must be an open-category state. "+
			"Auth entry: {auth_type: enterprise_role|issue_creator|issue_assignee|issue_collaborator, auth_id}. enterprise_role uses an enterprise role ID from get_workflow_permission_context roles[]; the other three always use auth_id=0. "+
			"Setting auths requires the workflow_auth feature module (check get_workflow_permission_context; otherwise PUT workflow silently ignores them). "+
			"Transition auths, usage statistics, and canvas come from internal enterprise endpoints; if the caller lacks permission the API returns an error or warning. "+
			"Approval settings, resource settings, and project-level (program_id) workflow writes are not supported."),
		mcp.WithNumber("enterprise_id", mcp.Description("Enterprise ID"), mcp.Required()),
		mcp.WithNumber("issue_type_id", mcp.Description("Task type ID. Create a type first with manage_issue_type if needed."), mcp.Required(), mcp.Min(1)),
		mcp.WithArray("states",
			mcp.Description("Optional target state set. Each item: {id} or {title} reuses an existing state. If the state is already in this type, category is optional (omit to keep its current category). If the state is not yet in this type (an existing pool state or a newly created state), category is required and chooses its role in this type. Use {title, create:true, category, icon?, color?, command?} to create a missing state. With preserve_unlisted_states=false (default) this is the complete set; unlisted states are removed."),
			mcp.Items(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"id":       map[string]any{"type": "number"},
					"title":    map[string]any{"type": "string"},
					"create":   map[string]any{"type": "boolean"},
					"category": map[string]any{"type": "string", "enum": []string{"open", "progressing", "closed", "rejected"}, "description": "Required when the state is not yet part of this type (chooses its category in this type); omit to keep the current category of an existing state in this type."},
					"icon":     map[string]any{"type": "string"},
					"color":    map[string]any{"type": "string"},
					"command":  map[string]any{"type": "string"},
				},
			}),
		),
		mcp.WithBoolean("preserve_unlisted_states", mcp.Description("When states is provided: false (default) replaces the state set; true keeps existing unlisted states and adds/updates only the listed ones."), mcp.DefaultBool(false)),
		mcp.WithArray("transitions",
			mcp.Description("Optional full replacement for explicit transitions. Each item: {from, to, title?, auths?}; from/to are state IDs (string or number) or titles. Omit to leave transitions unchanged; [] removes all transitions."),
			mcp.Items(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"from":  map[string]any{"type": []string{"string", "number"}, "description": "Source state ID or title."},
					"to":    map[string]any{"type": []string{"string", "number"}, "description": "Target state ID or title."},
					"title": map[string]any{"type": "string"},
					"auths": map[string]any{
						"type":        "array",
						"description": "Optional transition authorization list. Omit to preserve existing auths on an existing edge; [] clears authorization; a non-empty list replaces auths. Each entry is {auth_type, auth_id}.",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"auth_type": map[string]any{
									"type":        "string",
									"enum":        []string{"enterprise_role", "issue_creator", "issue_assignee", "issue_collaborator"},
									"description": "Authorization subject type: enterprise_role (an enterprise role), issue_creator (issue creator), issue_assignee (issue assignee), or issue_collaborator (issue collaborator).",
								},
								"auth_id": map[string]any{
									"type":        "number",
									"description": "Authorization subject ID: an enterprise role ID (from get_workflow_permission_context roles[].id) for enterprise_role; 0 for issue_creator, issue_assignee, and issue_collaborator.",
								},
							},
							"required": []string{"auth_type", "auth_id"},
						},
					},
				},
				"required": []string{"from", "to"},
			}),
		),
		mcp.WithArray("transition_auths",
			mcp.Description("Optional per-edge authorization updates (calls PUT workflow/auths; does not replace transitions). Each item: {current_state_id, next_state_id, auths}; auths=[] clears authorization. When transitions is omitted, an edge not currently present is created implicitly; when transitions is provided, the edge must be listed in transitions."),
			mcp.Items(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"current_state_id": map[string]any{"type": "number"},
					"next_state_id":    map[string]any{"type": "number"},
					"auths": map[string]any{
						"type":        "array",
						"description": "Required authorization list for this edge. Use [] to clear authorization. Each entry is {auth_type, auth_id}.",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"auth_type": map[string]any{
									"type":        "string",
									"enum":        []string{"enterprise_role", "issue_creator", "issue_assignee", "issue_collaborator"},
									"description": "Authorization subject type: enterprise_role (an enterprise role), issue_creator (issue creator), issue_assignee (issue assignee), or issue_collaborator (issue collaborator).",
								},
								"auth_id": map[string]any{
									"type":        "number",
									"description": "Authorization subject ID: an enterprise role ID (from get_workflow_permission_context roles[].id) for enterprise_role; 0 for issue_creator, issue_assignee, and issue_collaborator.",
								},
							},
							"required": []string{"auth_type", "auth_id"},
						},
					},
				},
				"required": []string{"current_state_id", "next_state_id", "auths"},
			}),
		),
		mcp.WithString("start_state", mcp.Description("Optional start state: state ID (string or number) or title. Pass 0 or null to clear; omit to leave unchanged. Must be an open-category state.")),
		mcp.WithObject("canvas", mcp.Description("Optional canvas layout {nodes: [...], edges: [...]}; nodes is required when canvas is supplied.")),
		mcp.WithBoolean("dry_run", mcp.Description("When true (default), validate and return the plan/diff without writing. Set false to apply."), mcp.DefaultBool(true)),
	)
	// Allow number and null for start_state in addition to the WithString default.
	if property, ok := tool.InputSchema.Properties["start_state"].(map[string]any); ok {
		property["type"] = []string{"string", "number", "null"}
		tool.InputSchema.Properties["start_state"] = property
	}
	// Describe the canvas object shape explicitly so agents know the expected
	// keys instead of relying on the free-form object schema.
	if property, ok := tool.InputSchema.Properties["canvas"].(map[string]any); ok {
		property["properties"] = map[string]any{
			"nodes": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "object"},
				"description": "Canvas nodes, for example [{id: \"95\", position: {x: 10, y: 20}}]. Required when canvas is provided.",
			},
			"edges": map[string]any{
				"type":        "array",
				"items":       map[string]any{"type": "object"},
				"description": "Canvas edges (optional).",
			},
		}
		property["required"] = []string{"nodes"}
		tool.InputSchema.Properties["canvas"] = property
	}
	return tool
}

type resolvedState struct {
	ID          int
	Title       string
	Category    string
	Existing    bool
	IsNewState  bool
	IsNewToType bool
	Icon        string
	Color       string
	Command     string
}

type stateResolution struct {
	States          []resolvedState
	Removed         []rawWorkflowState
	CategoryChanges []categoryChange
	Warnings        []string
}

type categoryChange struct {
	ID          int
	Title       string
	OldCategory string
	NewCategory string
}

type plannedTransition struct {
	FromIndex int
	ToIndex   int
	Title     string
	Auths     []map[string]any
	HasAuths  bool
}

type plannedTransitionAuth struct {
	FromIndex int
	ToIndex   int
	Auths     []map[string]any
	Before    []rawAuthEntry
	HasBefore bool
	Implicit  bool
}

func workflowStepFailure(step string, err error, applied []string) (*mcp.CallToolResult, error) {
	message := fmt.Sprintf("%s failed: %s", step, errorDetail(err))
	if len(applied) > 0 {
		message += ". Already applied: " + strings.Join(applied, ", ")
	}
	message += ". The server may have partially applied the workflow update; re-read the workflow with get_issue_type_workflow before retrying."
	return mcp.NewToolResultError(message), nil
}

func workflowAuthModuleStatus(ctx context.Context, enterpriseID int, opts ...utils.Option) (enabled bool, known bool, warning string) {
	info, err := fetchBasicInfo(ctx, enterpriseID, opts...)
	if err != nil {
		return false, false, "could not determine whether the workflow_auth module is enabled: " + errorDetail(err)
	}
	if info.Modules == nil {
		return false, false, "the enterprise modules list was missing from basic_info; could not determine whether the workflow_auth module is enabled"
	}
	for _, module := range info.Modules {
		if module == "workflow_auth" {
			return true, true, ""
		}
	}
	return false, true, ""
}

func stateLabel(state resolvedState) string {
	if state.ID > 0 {
		return fmt.Sprintf("%d", state.ID)
	}
	return state.Title
}

// resolveWorkflowStates resolves the requested state set against the current
// workflow and the enterprise state pool. It never mutates anything.
func resolveWorkflowStates(ctx context.Context, enterpriseID int, current *rawWorkflow, specs []stateSpec, preserve bool, opts ...utils.Option) (*stateResolution, error) {
	res := &stateResolution{
		States:   make([]resolvedState, 0),
		Removed:  make([]rawWorkflowState, 0),
		Warnings: make([]string, 0),
	}
	currentByID := map[int]rawWorkflowState{}
	currentByTitle := map[string]rawWorkflowState{}
	for _, state := range current.IssueStates {
		currentByID[state.ID] = state
		currentByTitle[state.Title] = state
	}
	final := make([]resolvedState, 0)
	if preserve {
		for _, state := range current.IssueStates {
			final = append(final, resolvedState{ID: state.ID, Title: state.Title, Category: state.Category, Existing: true})
		}
	}
	findFinalByID := func(id int) int {
		for i := range final {
			if final[i].ID == id && id > 0 {
				return i
			}
		}
		return -1
	}
	addedIDs := map[int]bool{}
	addedTitles := map[string]bool{}

	for specIndex, spec := range specs {
		label := fmt.Sprintf("states[%d]", specIndex)
		// Match an existing state of the current type first.
		if spec.HasID {
			if existing, ok := currentByID[spec.ID]; ok {
				if preserve {
					idx := findFinalByID(existing.ID)
					if spec.HasCategory {
						final[idx].Category = spec.Category
					}
					if spec.Title != "" && spec.Title != existing.Title {
						res.Warnings = append(res.Warnings, fmt.Sprintf("%s: existing state id %d keeps its title %q; use manage_issue_state to rename it.", label, existing.ID, existing.Title))
					}
					continue
				}
				if addedIDs[existing.ID] {
					return nil, fmt.Errorf("%s: duplicate state id %d", label, existing.ID)
				}
				category := existing.Category
				if spec.HasCategory {
					category = spec.Category
				}
				final = append(final, resolvedState{ID: existing.ID, Title: existing.Title, Category: category, Existing: true})
				addedIDs[existing.ID] = true
				continue
			}
		}
		if !spec.HasID && spec.Title != "" {
			if existing, ok := currentByTitle[spec.Title]; ok {
				if preserve {
					idx := findFinalByID(existing.ID)
					if spec.HasCategory {
						final[idx].Category = spec.Category
					}
					continue
				}
				if addedIDs[existing.ID] {
					return nil, fmt.Errorf("%s: duplicate state id %d", label, existing.ID)
				}
				category := existing.Category
				if spec.HasCategory {
					category = spec.Category
				}
				final = append(final, resolvedState{ID: existing.ID, Title: existing.Title, Category: category, Existing: true})
				addedIDs[existing.ID] = true
				continue
			}
		}
		if spec.HasID && addedIDs[spec.ID] {
			return nil, fmt.Errorf("%s: duplicate state id %d", label, spec.ID)
		}
		if spec.Title != "" && addedTitles[spec.Title] {
			return nil, fmt.Errorf("%s: duplicate state title %q", label, spec.Title)
		}

		if spec.HasID {
			// Add an existing enterprise state that is not yet part of this type.
			detail, err := fetchStateDetail(ctx, enterpriseID, spec.ID, opts...)
			if err != nil {
				if apiErr, ok := err.(*utils.GiteeError); ok && apiErr.Code == http.StatusForbidden {
					if !spec.HasCategory {
						return nil, fmt.Errorf("%s: adding state id %d to this type requires category (open, progressing, closed, or rejected)", label, spec.ID)
					}
					title := spec.Title
					if title == "" {
						title = fmt.Sprintf("state %d", spec.ID)
					}
					final = append(final, resolvedState{ID: spec.ID, Title: title, Category: spec.Category, IsNewToType: true})
					addedIDs[spec.ID] = true
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: could not load state %d details (permission denied); using id %d as provided.", label, spec.ID, spec.ID))
					continue
				}
				return nil, fmt.Errorf("%s: state id %d could not be loaded: %s", label, spec.ID, errorDetail(err))
			}
			if !spec.HasCategory {
				return nil, fmt.Errorf("%s: adding existing state %q (%d) to this type requires category (open, progressing, closed, or rejected)", label, detail.Title, spec.ID)
			}
			if spec.Title != "" && spec.Title != detail.Title {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: state id %d is titled %q; the provided title %q is ignored.", label, spec.ID, detail.Title, spec.Title))
			}
			final = append(final, resolvedState{ID: spec.ID, Title: detail.Title, Category: spec.Category, IsNewToType: true})
			addedIDs[spec.ID] = true
			continue
		}

		// Title-only reference: look up the enterprise state pool.
		pool, err := fetchIssueStates(ctx, enterpriseID, map[string]any{"search": spec.Title, "per_page": 100}, opts...)
		if err != nil {
			return nil, fmt.Errorf("%s: failed to search the enterprise state pool for %q: %s", label, spec.Title, errorDetail(err))
		}
		var found *rawIssueState
		for i := range pool.Data {
			if strings.TrimSpace(pool.Data[i].Title) == spec.Title {
				found = &pool.Data[i]
				break
			}
		}
		if found != nil {
			if addedIDs[found.ID] || findFinalByID(found.ID) >= 0 {
				return nil, fmt.Errorf("%s: state %q (%d) is already included in the target state set", label, found.Title, found.ID)
			}
			if spec.Create {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: state %q already exists (%d); reusing it instead of creating a duplicate.", label, found.Title, found.ID))
			}
			if !spec.HasCategory {
				return nil, fmt.Errorf("%s: existing state %q (%d) is not part of this type; specify category (open, progressing, closed, or rejected) to add it.", label, found.Title, found.ID)
			}
			final = append(final, resolvedState{ID: found.ID, Title: found.Title, Category: spec.Category, IsNewToType: true})
			addedIDs[found.ID] = true
			continue
		}
		if spec.Create {
			icon, color := defaultStateStyle(spec.Category)
			if spec.Icon != "" {
				icon = spec.Icon
			}
			if spec.Color != "" {
				color = spec.Color
			}
			final = append(final, resolvedState{
				Title:      spec.Title,
				Category:   spec.Category,
				IsNewState: true,
				Icon:       icon,
				Color:      color,
				Command:    spec.Command,
			})
			addedTitles[spec.Title] = true
			continue
		}
		return nil, fmt.Errorf("%s: state %q was not found in this type or the enterprise state pool; add create=true (with category) to create it, or pass its state id.", label, spec.Title)
	}

	for i := range final {
		if final[i].Category == "" || !workflowCategories[final[i].Category] {
			return nil, fmt.Errorf("state %q (%s) has no valid category; provide category (open, progressing, closed, or rejected).", final[i].Title, stateLabel(final[i]))
		}
	}
	if !preserve {
		finalIDs := map[int]bool{}
		for _, state := range final {
			if state.ID > 0 {
				finalIDs[state.ID] = true
			}
		}
		for _, state := range current.IssueStates {
			if !finalIDs[state.ID] {
				res.Removed = append(res.Removed, state)
			}
		}
	}
	for _, state := range final {
		if old, ok := currentByID[state.ID]; ok && state.ID > 0 && old.Category != state.Category {
			res.CategoryChanges = append(res.CategoryChanges, categoryChange{
				ID:          state.ID,
				Title:       state.Title,
				OldCategory: old.Category,
				NewCategory: state.Category,
			})
		}
	}
	res.States = final
	return res, nil
}

// resolveStartSelection returns action "clear" or "set" with a final-state index.
func resolveStartSelection(raw any, stateByID map[int]int, stateByTitle map[string]int, final []resolvedState) (string, int, error) {
	if raw == nil {
		return "clear", -1, nil
	}
	pickByID := func(id int) (string, int, error) {
		idx, ok := stateByID[id]
		if !ok {
			return "", -1, fmt.Errorf("start_state %d is not part of the target state set", id)
		}
		if final[idx].Category != "open" {
			return "", -1, fmt.Errorf("start_state must be an open-category state, but %q (%d) has category %q", final[idx].Title, id, final[idx].Category)
		}
		return "set", idx, nil
	}
	pickByTitle := func(title string) (string, int, error) {
		idx, ok := stateByTitle[title]
		if !ok {
			return "", -1, fmt.Errorf("start_state %q is not part of the target state set", title)
		}
		if final[idx].Category != "open" {
			return "", -1, fmt.Errorf("start_state must be an open-category state, but %q has category %q", title, final[idx].Category)
		}
		return "set", idx, nil
	}
	switch typed := raw.(type) {
	case string:
		trimmed := strings.TrimSpace(typed)
		if trimmed == "" {
			return "", -1, fmt.Errorf("start_state must be a state ID or title; use null or 0 to clear")
		}
		if number, err := strconv.Atoi(trimmed); err == nil {
			if number == 0 {
				return "clear", -1, nil
			}
			return pickByID(number)
		}
		return pickByTitle(trimmed)
	case bool:
		return "", -1, fmt.Errorf("start_state must be a state ID or title; use null or 0 to clear")
	default:
		number, err := utils.SafelyConvertToInt(raw)
		if err != nil {
			return "", -1, fmt.Errorf("start_state must be a state ID or title; use null or 0 to clear")
		}
		if number == 0 {
			return "clear", -1, nil
		}
		return pickByID(number)
	}
}

func UpdateIssueTypeWorkflowHandleFunc(ctx context.Context, request mcp.CallToolRequest, opts ...utils.Option) (*mcp.CallToolResult, error) {
	arguments, err := utils.ConvertArgumentsToMap(request.Params.Arguments)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	enterpriseID, err := requireIntArg(arguments, "enterprise_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	issueTypeID, err := requirePositiveIntArg(arguments, "issue_type_id")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	statesRaw, hasStates := arguments["states"]
	if hasStates && statesRaw == nil {
		hasStates = false
	}
	transitionsRaw, hasTransitions := arguments["transitions"]
	if hasTransitions && transitionsRaw == nil {
		hasTransitions = false
	}
	transitionAuthsRaw, hasTransitionAuths := arguments["transition_auths"]
	if hasTransitionAuths && transitionAuthsRaw == nil {
		hasTransitionAuths = false
	}
	startRaw, hasStart := arguments["start_state"]
	canvasRaw, hasCanvas := arguments["canvas"]
	if hasCanvas && canvasRaw == nil {
		hasCanvas = false
	}
	preserveUnlisted, _, err := getBoolArg(arguments, "preserve_unlisted_states")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	dryRun, dryRunPresent, err := getBoolArg(arguments, "dry_run")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	if !dryRunPresent {
		dryRun = true
	}
	if !hasStates && !hasTransitions && !hasTransitionAuths && !hasStart && !hasCanvas {
		return mcp.NewToolResultError("Nothing to update: provide at least one of states, transitions, transition_auths, start_state, or canvas."), nil
	}

	var stateSpecs []stateSpec
	if hasStates {
		if stateSpecs, err = parseStateSpecs(statesRaw); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if len(stateSpecs) == 0 && !preserveUnlisted {
			return mcp.NewToolResultError("states is empty and preserve_unlisted_states=false; a workflow must keep at least one open, progressing and closed state."), nil
		}
	}
	var transitionSpecs []transitionSpec
	if hasTransitions {
		if transitionSpecs, err = parseTransitionSpecs(transitionsRaw); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}
	var transitionAuthSpecs []transitionAuthSpec
	if hasTransitionAuths {
		if transitionAuthSpecs, err = parseTransitionAuthSpecs(transitionAuthsRaw); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
	}
	var canvasValue any
	if hasCanvas {
		canvasMap, ok := canvasRaw.(map[string]any)
		if !ok {
			return mcp.NewToolResultError("canvas must be an object with a nodes array (and optional edges array)."), nil
		}
		nodes, ok := canvasMap["nodes"]
		if !ok || nodes == nil {
			return mcp.NewToolResultError("canvas.nodes is required when canvas is supplied."), nil
		}
		if _, ok := nodes.([]any); !ok {
			return mcp.NewToolResultError("canvas.nodes must be an array."), nil
		}
		if edges, ok := canvasMap["edges"]; ok && edges != nil {
			if _, ok := edges.([]any); !ok {
				return mcp.NewToolResultError("canvas.edges must be an array."), nil
			}
		}
		canvasValue = canvasMap
	}

	warnings := make([]string, 0)

	hasAnyAuthInputs := false
	hasNonEmptyAuthInputs := false
	hasDirectAuthInputs := len(transitionAuthSpecs) > 0
	for _, spec := range transitionSpecs {
		if spec.HasAuths {
			hasAnyAuthInputs = true
			if len(spec.Auths) > 0 {
				hasNonEmptyAuthInputs = true
			}
		}
	}
	if hasDirectAuthInputs {
		hasAnyAuthInputs = true
		for _, spec := range transitionAuthSpecs {
			if len(spec.Auths) > 0 {
				hasNonEmptyAuthInputs = true
			}
		}
	}
	roleSet := map[int]bool{}
	rolesKnown := true
	// PUT workflow/auths always requires the workflow_auth module, while
	// transitions[].auths is silently ignored by PUT workflow when the module is
	// disabled. Only non-empty auth configuration or direct workflow/auths
	// updates get a hard module check; clearing auths through transitions[] alone
	// is a safe no-op with a warning.
	requiresModuleCheck := hasNonEmptyAuthInputs || hasDirectAuthInputs
	if requiresModuleCheck {
		moduleEnabled, moduleKnown, moduleWarning := workflowAuthModuleStatus(ctx, enterpriseID, opts...)
		if moduleKnown && !moduleEnabled {
			return mcp.NewToolResultError("workflow_auth feature module is not enabled for this enterprise; transition authorization cannot be configured. Check get_workflow_permission_context."), nil
		}
		if !moduleKnown && moduleWarning != "" {
			warnings = append(warnings, moduleWarning)
		}
		roleIDs := map[int]bool{}
		collect := func(auths []authSpec) {
			for _, auth := range auths {
				if strings.EqualFold(auth.AuthType, "enterprise_role") && auth.AuthID > 0 {
					roleIDs[auth.AuthID] = true
				}
			}
		}
		for _, spec := range transitionSpecs {
			if spec.HasAuths {
				collect(spec.Auths)
			}
		}
		for _, spec := range transitionAuthSpecs {
			collect(spec.Auths)
		}
		if len(roleIDs) > 0 {
			roles, roleErr := fetchAllEnterpriseRoles(ctx, enterpriseID, opts...)
			if roleErr != nil {
				rolesKnown = false
				warnings = append(warnings, "could not validate enterprise_role auth_ids because the enterprise roles lookup failed: "+errorDetail(roleErr))
			} else {
				for _, role := range roles {
					roleSet[role.ID] = true
				}
			}
		}
	} else if hasAnyAuthInputs {
		moduleEnabled, moduleKnown, moduleWarning := workflowAuthModuleStatus(ctx, enterpriseID, opts...)
		if moduleKnown && !moduleEnabled {
			warnings = append(warnings, "workflow_auth module is not enabled; clearing transition auths through transitions[].auths=[] is ignored by the server (transition authorization is not enforced anyway).")
		} else if !moduleKnown && moduleWarning != "" {
			warnings = append(warnings, moduleWarning)
		}
	}
	transitionAuthPayloads := make([][]map[string]any, len(transitionSpecs))
	for i := range transitionSpecs {
		if transitionSpecs[i].HasAuths {
			normalized, normErr := normalizeAuthSpecs(transitionSpecs[i].Auths, roleSet, rolesKnown, &warnings)
			if normErr != nil {
				return mcp.NewToolResultError(normErr.Error()), nil
			}
			transitionAuthPayloads[i] = normalized
		}
	}
	directAuthPayloads := make([][]map[string]any, len(transitionAuthSpecs))
	for i := range transitionAuthSpecs {
		normalized, normErr := normalizeAuthSpecs(transitionAuthSpecs[i].Auths, roleSet, rolesKnown, &warnings)
		if normErr != nil {
			return mcp.NewToolResultError(normErr.Error()), nil
		}
		directAuthPayloads[i] = normalized
	}

	current, err := fetchWorkflow(ctx, enterpriseID, issueTypeID, opts...)
	if err != nil {
		return utils.MCPErrorResult(err)
	}

	finalStates := make([]resolvedState, 0)
	removedStates := make([]rawWorkflowState, 0)
	categoryChanges := make([]categoryChange, 0)
	removedUsage := map[int]int{}
	if hasStates {
		resolution, resolveErr := resolveWorkflowStates(ctx, enterpriseID, current, stateSpecs, preserveUnlisted, opts...)
		if resolveErr != nil {
			return mcp.NewToolResultError(resolveErr.Error()), nil
		}
		warnings = append(warnings, resolution.Warnings...)
		finalStates = resolution.States
		removedStates = resolution.Removed
		categoryChanges = resolution.CategoryChanges
		if len(removedStates) > 0 {
			ids := make([]int, 0, len(removedStates))
			for _, state := range removedStates {
				ids = append(ids, state.ID)
			}
			usage, usageErr := fetchStateUsage(ctx, enterpriseID, issueTypeID, ids, opts...)
			if usageErr != nil {
				warnings = append(warnings, "could not check whether removed states are used by issues: "+errorDetail(usageErr))
			} else {
				removedUsage = usage
				used := make([]string, 0)
				for _, state := range removedStates {
					if usage[state.ID] > 0 {
						used = append(used, fmt.Sprintf("%s (%d): %d issues", state.Title, state.ID, usage[state.ID]))
					}
				}
				if len(used) > 0 {
					return mcp.NewToolResultError(fmt.Sprintf("cannot remove states that are used by issues of this type: %s. Migrate or reassign those issues first.", strings.Join(used, "; "))), nil
				}
			}
		}
		if len(finalStates) == 0 {
			return mcp.NewToolResultError("states cannot be empty; a workflow requires at least one open, progressing and closed state."), nil
		}
		categoryCounts := map[string]int{}
		for _, state := range finalStates {
			categoryCounts[state.Category]++
		}
		missing := make([]string, 0)
		for _, category := range []string{"open", "progressing", "closed"} {
			if categoryCounts[category] == 0 {
				missing = append(missing, category)
			}
		}
		if len(missing) > 0 {
			return mcp.NewToolResultError(fmt.Sprintf("the workflow must keep at least one state of each category: open, progressing, closed; missing: %s.", strings.Join(missing, ", "))), nil
		}
	} else {
		for _, state := range current.IssueStates {
			finalStates = append(finalStates, resolvedState{ID: state.ID, Title: state.Title, Category: state.Category, Existing: true})
		}
	}

	stateByID := map[int]int{}
	stateByTitle := map[string]int{}
	for i, state := range finalStates {
		if state.ID > 0 {
			stateByID[state.ID] = i
		}
		if state.Title != "" {
			if _, exists := stateByTitle[state.Title]; !exists {
				stateByTitle[state.Title] = i
			}
		}
	}

	startAction := ""
	startIndex := -1
	if hasStart {
		action, index, startErr := resolveStartSelection(startRaw, stateByID, stateByTitle, finalStates)
		if startErr != nil {
			return mcp.NewToolResultError(startErr.Error()), nil
		}
		startAction = action
		startIndex = index
	}

	// Resolve transitions.
	plannedTransitions := make([]plannedTransition, 0)
	plannedTransitionKeys := map[string]bool{}
	if hasTransitions {
		currentRelationTitle := map[string]string{}
		for _, relation := range current.Relations {
			currentRelationTitle[fmt.Sprintf("%d-%d", relation.CurrentStateID, relation.NextStateID)] = relation.Title
		}
		resolveRef := func(ref stateRefSpec, label string) (int, error) {
			if ref.IsID {
				index, ok := stateByID[ref.ID]
				if !ok {
					return -1, fmt.Errorf("%s: state id %d is not part of the target state set", label, ref.ID)
				}
				return index, nil
			}
			index, ok := stateByTitle[ref.Title]
			if !ok {
				return -1, fmt.Errorf("%s: state title %q is not part of the target state set", label, ref.Title)
			}
			return index, nil
		}
		for i, spec := range transitionSpecs {
			label := fmt.Sprintf("transitions[%d]", i)
			fromIndex, resolveErr := resolveRef(spec.From, label+".from")
			if resolveErr != nil {
				return mcp.NewToolResultError(resolveErr.Error()), nil
			}
			toIndex, resolveErr := resolveRef(spec.To, label+".to")
			if resolveErr != nil {
				return mcp.NewToolResultError(resolveErr.Error()), nil
			}
			if fromIndex == toIndex {
				warnings = append(warnings, fmt.Sprintf("%s: transition from a state to itself (self-loop) is allowed by the server but usually unintended.", label))
			}
			key := fmt.Sprintf("%d-%d", fromIndex, toIndex)
			if plannedTransitionKeys[key] {
				return mcp.NewToolResultError(fmt.Sprintf("%s: duplicate transition between %q and %q.", label, finalStates[fromIndex].Title, finalStates[toIndex].Title)), nil
			}
			plannedTransitionKeys[key] = true
			title := ""
			if spec.HasTitle {
				title = spec.Title
			} else if finalStates[fromIndex].ID > 0 && finalStates[toIndex].ID > 0 {
				if existingTitle, ok := currentRelationTitle[fmt.Sprintf("%d-%d", finalStates[fromIndex].ID, finalStates[toIndex].ID)]; ok {
					title = existingTitle
				}
			}
			planned := plannedTransition{
				FromIndex: fromIndex,
				ToIndex:   toIndex,
				Title:     title,
				Auths:     transitionAuthPayloads[i],
				HasAuths:  spec.HasAuths,
			}
			plannedTransitions = append(plannedTransitions, planned)
		}
	}

	// Resolve direct per-edge authorization updates.
	plannedDirectAuths := make([]plannedTransitionAuth, 0)
	directAuthKeys := map[string]bool{}
	for i, spec := range transitionAuthSpecs {
		label := fmt.Sprintf("transition_auths[%d]", i)
		fromIndex, ok := stateByID[spec.CurrentStateID]
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("%s: current_state_id %d is not part of the target state set.", label, spec.CurrentStateID)), nil
		}
		toIndex, ok := stateByID[spec.NextStateID]
		if !ok {
			return mcp.NewToolResultError(fmt.Sprintf("%s: next_state_id %d is not part of the target state set.", label, spec.NextStateID)), nil
		}
		key := fmt.Sprintf("%d-%d", fromIndex, toIndex)
		if directAuthKeys[key] {
			return mcp.NewToolResultError(fmt.Sprintf("%s: duplicate transition_auths entry for %d -> %d.", label, spec.CurrentStateID, spec.NextStateID)), nil
		}
		directAuthKeys[key] = true
		edgeExists := false
		if hasTransitions {
			edgeExists = plannedTransitionKeys[key]
		} else {
			for _, relation := range current.Relations {
				if relation.CurrentStateID == spec.CurrentStateID && relation.NextStateID == spec.NextStateID {
					edgeExists = true
					break
				}
			}
		}
		implicitEdge := false
		if hasTransitions {
			if !edgeExists {
				return mcp.NewToolResultError(fmt.Sprintf("%s: transition %d -> %d is not listed in transitions[]; transitions replaces all edges, so add the edge to transitions[] (auths can be set there too) or omit transitions.", label, spec.CurrentStateID, spec.NextStateID)), nil
			}
		} else if !edgeExists {
			// PUT workflow/auths creates a real transition row when the edge does
			// not exist yet. Allow it and mark the implicit creation clearly.
			implicitEdge = true
			warnings = append(warnings, fmt.Sprintf("%s: transition %d -> %d is not currently present; PUT workflow/auths will create it as a real transition.", label, spec.CurrentStateID, spec.NextStateID))
		}
		for j := range plannedTransitions {
			if plannedTransitions[j].FromIndex == fromIndex && plannedTransitions[j].ToIndex == toIndex && plannedTransitions[j].HasAuths {
				warnings = append(warnings, fmt.Sprintf("%s: transition %d -> %d also has auths in transitions[]; transition_auths will be applied after and takes precedence.", label, spec.CurrentStateID, spec.NextStateID))
			}
		}
		// Warn when the source state uses state_to_any: the edge may be synthetic and
		// updating auths will create/update a real workflow row.
		if !hasTransitions {
			for _, state := range current.IssueStates {
				if state.ID == spec.CurrentStateID && state.stateToAny() {
					warnings = append(warnings, fmt.Sprintf("%s: source state %q (%d) has state_to_any enabled; setting transition auths will create/use a real workflow row for %d -> %d.", label, state.Title, state.ID, spec.CurrentStateID, spec.NextStateID))
					break
				}
			}
		}
		planned := plannedTransitionAuth{
			FromIndex: fromIndex,
			ToIndex:   toIndex,
			Auths:     directAuthPayloads[i],
			Implicit:  implicitEdge,
		}
		if finalStates[fromIndex].ID > 0 && finalStates[toIndex].ID > 0 {
			if before, beforeErr := fetchAuths(ctx, enterpriseID, issueTypeID, finalStates[fromIndex].ID, finalStates[toIndex].ID, opts...); beforeErr != nil {
				warnings = append(warnings, fmt.Sprintf("%s: could not load current auths for diff: %s", label, errorDetail(beforeErr)))
			} else {
				planned.Before = before
				planned.HasBefore = true
			}
		}
		plannedDirectAuths = append(plannedDirectAuths, planned)
	}

	// State lookup helpers for payload construction.
	newStateIDs := map[int]int{}
	idValue := func(index int) any {
		state := finalStates[index]
		if state.IsNewState {
			if !dryRun {
				return newStateIDs[index]
			}
			return "<new:" + state.Title + ">"
		}
		return state.ID
	}
	idInt := func(index int) int {
		state := finalStates[index]
		if state.IsNewState {
			return newStateIDs[index]
		}
		return state.ID
	}
	workflowChanged := hasStates || hasTransitions || hasStart || hasCanvas
	buildPayload := func() map[string]any {
		payload := map[string]any{}
		if hasStates {
			stateIDs := make([]any, 0, len(finalStates))
			stateSettings := make([]map[string]any, 0, len(finalStates))
			for i, state := range finalStates {
				stateIDs = append(stateIDs, idValue(i))
				stateSettings = append(stateSettings, map[string]any{
					"issue_state_id": idValue(i),
					"category":       state.Category,
				})
			}
			payload["issue_state_ids"] = stateIDs
			payload["issue_state_settings"] = stateSettings
		}
		if hasTransitions {
			relations := make([]map[string]any, 0, len(plannedTransitions))
			for _, planned := range plannedTransitions {
				relation := map[string]any{
					"current_state_id": idValue(planned.FromIndex),
					"next_state_id":    idValue(planned.ToIndex),
				}
				if planned.Title != "" {
					relation["title"] = planned.Title
				}
				if planned.HasAuths {
					relation["auths"] = planned.Auths
				}
				relations = append(relations, relation)
			}
			payload["relations"] = relations
		}
		if hasStart {
			if startAction == "clear" {
				payload["start_issue_state_id"] = 0
			} else {
				payload["start_issue_state_id"] = idValue(startIndex)
			}
		}
		if hasCanvas {
			payload["canvas"] = canvasValue
		}
		return payload
	}

	// Build diff.
	statesAdded := make([]map[string]any, 0)
	if hasStates {
		for _, state := range finalStates {
			switch {
			case state.IsNewState:
				entry := map[string]any{"title": state.Title, "category": state.Category, "action": "create_state", "icon": state.Icon, "color": state.Color}
				statesAdded = append(statesAdded, entry)
			case state.IsNewToType:
				statesAdded = append(statesAdded, map[string]any{"id": state.ID, "title": state.Title, "category": state.Category, "action": "add_existing_state"})
			}
		}
	}
	statesRemoved := make([]map[string]any, 0, len(removedStates))
	for _, state := range removedStates {
		entry := map[string]any{"id": state.ID, "title": state.Title, "category": state.Category}
		if count, ok := removedUsage[state.ID]; ok {
			entry["usage_count"] = count
		}
		statesRemoved = append(statesRemoved, entry)
	}
	relationsAdded := make([]map[string]any, 0)
	relationsRemoved := make([]map[string]any, 0)
	relationsUpdated := make([]map[string]any, 0)
	if hasTransitions {
		currentRelationByPair := map[string]rawWorkflowRelation{}
		for _, relation := range current.Relations {
			currentRelationByPair[fmt.Sprintf("%d-%d", relation.CurrentStateID, relation.NextStateID)] = relation
		}
		for _, planned := range plannedTransitions {
			fromVal, toVal := idValue(planned.FromIndex), idValue(planned.ToIndex)
			exists := false
			if !finalStates[planned.FromIndex].IsNewState && !finalStates[planned.ToIndex].IsNewState {
				for _, relation := range current.Relations {
					if relation.CurrentStateID == finalStates[planned.FromIndex].ID && relation.NextStateID == finalStates[planned.ToIndex].ID {
						exists = true
						break
					}
				}
			}
			if !exists {
				entry := map[string]any{"from": fromVal, "to": toVal}
				if planned.Title != "" {
					entry["title"] = planned.Title
				}
				relationsAdded = append(relationsAdded, entry)
				continue
			}
			if finalStates[planned.FromIndex].IsNewState || finalStates[planned.ToIndex].IsNewState {
				continue
			}
			pair := fmt.Sprintf("%d-%d", finalStates[planned.FromIndex].ID, finalStates[planned.ToIndex].ID)
			currentRelation, ok := currentRelationByPair[pair]
			if !ok {
				continue
			}
			entry := map[string]any{"from": fromVal, "to": toVal}
			changed := false
			if planned.Title != currentRelation.Title {
				entry["old_title"] = currentRelation.Title
				entry["new_title"] = planned.Title
				changed = true
			}
			if planned.HasAuths {
				switch {
				case len(planned.Auths) == 0 && currentRelation.HasAuth:
					entry["auth_change"] = "cleared"
					changed = true
				case len(planned.Auths) > 0 && !currentRelation.HasAuth:
					entry["auth_change"] = "added"
					changed = true
				case len(planned.Auths) > 0 && currentRelation.HasAuth:
					entry["auth_change"] = "set"
					changed = true
				}
			}
			if changed {
				relationsUpdated = append(relationsUpdated, entry)
			}
		}
		for _, relation := range current.Relations {
			removed := true
			for _, planned := range plannedTransitions {
				if !finalStates[planned.FromIndex].IsNewState && !finalStates[planned.ToIndex].IsNewState &&
					finalStates[planned.FromIndex].ID == relation.CurrentStateID && finalStates[planned.ToIndex].ID == relation.NextStateID {
					removed = false
					break
				}
			}
			if removed {
				relationsRemoved = append(relationsRemoved, map[string]any{
					"from":  relation.CurrentStateID,
					"to":    relation.NextStateID,
					"title": relation.Title,
				})
			}
		}
	}
	finalIDSet := map[int]bool{}
	if hasStates {
		for _, state := range finalStates {
			if state.ID > 0 {
				finalIDSet[state.ID] = true
			}
		}
	}
	retainedRelations := len(current.Relations)
	if hasStates && !hasTransitions {
		retainedRelations = 0
		for _, relation := range current.Relations {
			if finalIDSet[relation.CurrentStateID] && finalIDSet[relation.NextStateID] {
				retainedRelations++
				continue
			}
			relationsRemoved = append(relationsRemoved, map[string]any{
				"from":  relation.CurrentStateID,
				"to":    relation.NextStateID,
				"title": relation.Title,
			})
		}
	}
	implicitAuthEdges := make([]map[string]any, 0)
	for _, planned := range plannedDirectAuths {
		if !planned.Implicit {
			continue
		}
		entry := map[string]any{
			"from": idValue(planned.FromIndex),
			"to":   idValue(planned.ToIndex),
			"via":  "transition_auths",
		}
		implicitAuthEdges = append(implicitAuthEdges, entry)
		relationsAdded = append(relationsAdded, entry)
	}
	relationsAfter := len(current.Relations)
	switch {
	case hasTransitions:
		relationsAfter = len(plannedTransitions)
	case hasStates:
		relationsAfter = retainedRelations + len(implicitAuthEdges)
	default:
		relationsAfter = len(current.Relations) + len(implicitAuthEdges)
	}
	newRefStates := 0
	if hasStates {
		for _, state := range finalStates {
			if state.IsNewState || state.IsNewToType {
				newRefStates++
			}
		}
	}
	autoEdgesPossible := hasStates && !hasTransitions && newRefStates > 0 && !current.IssueType.IsSystem

	currentAnyIDs := make([]int, 0)
	for _, state := range current.IssueStates {
		if state.stateToAny() {
			currentAnyIDs = append(currentAnyIDs, state.ID)
		}
	}
	stateToAnyCleared := make([]int, 0)
	if hasTransitions {
		stateToAnyCleared = append(stateToAnyCleared, currentAnyIDs...)
	} else if hasStates {
		changedIDs := map[int]bool{}
		for _, change := range categoryChanges {
			changedIDs[change.ID] = true
		}
		for _, state := range current.IssueStates {
			if state.stateToAny() && changedIDs[state.ID] {
				stateToAnyCleared = append(stateToAnyCleared, state.ID)
			}
		}
	}
	stateCategoryDiff := make([]map[string]any, 0, len(categoryChanges))
	for _, change := range categoryChanges {
		stateCategoryDiff = append(stateCategoryDiff, map[string]any{
			"id":           change.ID,
			"title":        change.Title,
			"old_category": change.OldCategory,
			"new_category": change.NewCategory,
		})
	}
	startDiff := map[string]any{}
	if hasStart {
		fromIDs := append([]int{}, current.StartStateIDs...)
		toIDs := make([]any, 0)
		if startAction == "set" {
			toIDs = append(toIDs, idValue(startIndex))
		}
		startDiff = map[string]any{"from": fromIDs, "to": toIDs}
	}
	directAuthDiff := make([]map[string]any, 0, len(plannedDirectAuths))
	for _, planned := range plannedDirectAuths {
		entry := map[string]any{
			"current_state_id": idValue(planned.FromIndex),
			"next_state_id":    idValue(planned.ToIndex),
			"auths":            planned.Auths,
		}
		if planned.HasBefore {
			entry["before"] = planned.Before
		}
		directAuthDiff = append(directAuthDiff, entry)
	}
	diff := map[string]any{
		"states_added":                  statesAdded,
		"states_removed":                statesRemoved,
		"state_category_changes":        stateCategoryDiff,
		"relations_before":              len(current.Relations),
		"relations_after":               relationsAfter,
		"relations_after_auto_possible": autoEdgesPossible,
		"state_to_any_will_be_cleared":  stateToAnyCleared,
		"relations_added":               relationsAdded,
		"relations_removed":             relationsRemoved,
		"relations_updated":             relationsUpdated,
		"implicit_transitions_created":  implicitAuthEdges,
		"transition_auth_changes":       directAuthDiff,
	}
	if hasStart {
		diff["start_state"] = startDiff
	}
	if len(categoryChanges) > 0 {
		warnings = append(warnings, "changing a state's category also updates state/state_int for all issues of this type currently in that state (server callback); review diff.state_category_changes before applying.")
	}
	if len(removedStates) > 0 && !hasTransitions {
		warnings = append(warnings, "removing states also removes transitions that reference them (relations were not sent explicitly).")
		if len(current.StartStateIDs) > 0 && !hasStart {
			warnings = append(warnings, "a start state is being removed or kept; start_state was not provided, so the server may leave no explicit start state.")
		}
	}
	if hasTransitions && len(currentAnyIDs) > 0 {
		warnings = append(warnings, fmt.Sprintf("transitions replaces all explicit transitions and sets state_to_any=false on every state (%d states had state_to_any enabled); synthetic all-to-all edges will disappear.", len(currentAnyIDs)))
	}
	if hasStates && !hasTransitions && len(currentAnyIDs) > 0 {
		warnings = append(warnings, fmt.Sprintf("sending states alone does not clear state_to_any on retained states whose category is unchanged (%d states currently have state_to_any enabled); only newly added state references and states whose category changes are stored with state_to_any=false. Send transitions explicitly to make the graph explicit.", len(currentAnyIDs)))
	}
	if autoEdgesPossible {
		warnings = append(warnings, fmt.Sprintf("adding %d new state reference(s) to a non-system type may auto-create incoming transitions from existing states (server after_create callback); these edges are not included in relations_after. Pass transitions explicitly to control the graph.", newRefStates))
	}

	if dryRun {
		plan := map[string]any{
			"create_states": make([]map[string]any, 0),
		}
		for _, state := range finalStates {
			if state.IsNewState {
				body := map[string]any{"title": state.Title, "icon": state.Icon, "color": state.Color}
				if state.Command != "" {
					body["command"] = state.Command
				}
				plan["create_states"] = append(plan["create_states"].([]map[string]any), body)
			}
		}
		if workflowChanged {
			plan["workflow_update"] = buildPayload()
		}
		if len(plannedDirectAuths) > 0 {
			authSteps := make([]map[string]any, 0, len(plannedDirectAuths))
			for _, planned := range plannedDirectAuths {
				authSteps = append(authSteps, map[string]any{
					"current_state_id": idValue(planned.FromIndex),
					"next_state_id":    idValue(planned.ToIndex),
					"auths":            planned.Auths,
				})
			}
			plan["transition_auth_updates"] = authSteps
		}
		return utils.MCPJSONResult(map[string]any{
			"ok":            true,
			"dry_run":       true,
			"issue_type_id": issueTypeID,
			"plan":          plan,
			"diff":          diff,
			"warnings":      warnings,
		})
	}

	// Apply.
	applied := make([]string, 0)
	createdStates := make([]map[string]any, 0)
	for index, state := range finalStates {
		if !state.IsNewState {
			continue
		}
		body := map[string]any{"title": state.Title, "icon": state.Icon, "color": state.Color}
		if state.Command != "" {
			body["command"] = state.Command
		}
		responseBody, createErr := callAPI(ctx, "POST", fmt.Sprintf("/%d/issue_states", enterpriseID), nil, body, opts...)
		if createErr != nil {
			return workflowStepFailure(fmt.Sprintf("creating state %q", state.Title), createErr, applied)
		}
		var created struct {
			ID int `json:"id"`
		}
		if decodeErr := decodeBody(responseBody, &created); decodeErr != nil || created.ID <= 0 {
			message := fmt.Sprintf("creating state %q returned an unreadable response", state.Title)
			if decodeErr != nil {
				message += ": " + decodeErr.Error()
			}
			return mcp.NewToolResultError(message), nil
		}
		newStateIDs[index] = created.ID
		applied = append(applied, fmt.Sprintf("create_state:%s#%d", state.Title, created.ID))
		createdStates = append(createdStates, map[string]any{"id": created.ID, "title": state.Title, "category": state.Category})
	}
	if workflowChanged {
		if _, updateErr := callAPI(ctx, "PUT", fmt.Sprintf("/%d/issue_types/%d/workflow", enterpriseID, issueTypeID), nil, buildPayload(), opts...); updateErr != nil {
			return workflowStepFailure("updating workflow", updateErr, applied)
		}
		applied = append(applied, "update_workflow")
	}
	for _, planned := range plannedDirectAuths {
		body := map[string]any{
			"current_state_id": idInt(planned.FromIndex),
			"next_state_id":    idInt(planned.ToIndex),
			"auths":            planned.Auths,
		}
		if _, authErr := callAPI(ctx, "PUT", fmt.Sprintf("/%d/issue_types/%d/workflow/auths", enterpriseID, issueTypeID), nil, body, opts...); authErr != nil {
			return workflowStepFailure(fmt.Sprintf("updating transition auths for %d -> %d", idInt(planned.FromIndex), idInt(planned.ToIndex)), authErr, applied)
		}
		applied = append(applied, fmt.Sprintf("update_transition_auths:%d-%d", idInt(planned.FromIndex), idInt(planned.ToIndex)))
	}

	// Readback verification.
	mismatches := make([]string, 0)
	fetched, fetchErr := fetchWorkflow(ctx, enterpriseID, issueTypeID, opts...)
	if fetchErr != nil {
		mismatches = append(mismatches, "readback failed: "+errorDetail(fetchErr))
	} else {
		actualCategories := map[int]string{}
		actualStateToAny := map[int]bool{}
		actualPairs := map[string]bool{}
		actualRelationTitles := map[string]string{}
		for _, state := range fetched.IssueStates {
			actualCategories[state.ID] = state.Category
			actualStateToAny[state.ID] = state.stateToAny()
		}
		for _, relation := range fetched.Relations {
			pair := fmt.Sprintf("%d-%d", relation.CurrentStateID, relation.NextStateID)
			actualPairs[pair] = true
			actualRelationTitles[pair] = relation.Title
		}
		if hasStates {
			expectedIDs := map[int]bool{}
			for i := range finalStates {
				expectedIDs[idInt(i)] = true
				if actual, ok := actualCategories[idInt(i)]; ok && actual != finalStates[i].Category {
					mismatches = append(mismatches, fmt.Sprintf("state %d category = %q after update, want %q", idInt(i), actual, finalStates[i].Category))
				}
			}
			actualIDs := map[int]bool{}
			for _, state := range fetched.IssueStates {
				actualIDs[state.ID] = true
			}
			for id := range expectedIDs {
				if !actualIDs[id] {
					mismatches = append(mismatches, fmt.Sprintf("state %d is missing after update", id))
				}
			}
			for id := range actualIDs {
				if !expectedIDs[id] {
					mismatches = append(mismatches, fmt.Sprintf("unexpected state %d present after update", id))
				}
			}
		}
		// Verify state_to_any where the update semantics are known:
		// transitions clears every flag; states-only clears newly added refs and
		// refs whose category changed, and preserves unchanged retained flags.
		if hasStates || hasTransitions {
			expectedAny := map[int]bool{}
			if hasTransitions {
				for i := range finalStates {
					expectedAny[idInt(i)] = false
				}
			} else {
				currentByID := map[int]rawWorkflowState{}
				for _, state := range current.IssueStates {
					currentByID[state.ID] = state
				}
				changedIDs := map[int]bool{}
				for _, change := range categoryChanges {
					changedIDs[change.ID] = true
				}
				for i, state := range finalStates {
					id := idInt(i)
					switch {
					case state.IsNewState, state.IsNewToType, changedIDs[id]:
						expectedAny[id] = false
					default:
						if old, ok := currentByID[id]; ok {
							expectedAny[id] = old.stateToAny()
						}
					}
				}
			}
			for id, want := range expectedAny {
				if got, ok := actualStateToAny[id]; ok && got != want {
					mismatches = append(mismatches, fmt.Sprintf("state %d state_to_any = %v after update, want %v", id, got, want))
				}
			}
		}
		if hasTransitions {
			expectedPairs := map[string]bool{}
			for _, planned := range plannedTransitions {
				expectedPairs[fmt.Sprintf("%d-%d", idInt(planned.FromIndex), idInt(planned.ToIndex))] = true
			}
			for pair := range expectedPairs {
				if !actualPairs[pair] {
					mismatches = append(mismatches, fmt.Sprintf("transition %s is missing after update", pair))
				}
			}
			for pair := range actualPairs {
				if !expectedPairs[pair] {
					mismatches = append(mismatches, fmt.Sprintf("unexpected transition %s present after update", pair))
				}
			}
			for _, planned := range plannedTransitions {
				if planned.Title == "" {
					continue
				}
				pair := fmt.Sprintf("%d-%d", idInt(planned.FromIndex), idInt(planned.ToIndex))
				if actualTitle, ok := actualRelationTitles[pair]; ok && actualTitle != planned.Title {
					mismatches = append(mismatches, fmt.Sprintf("transition %s title = %q after update, want %q", pair, actualTitle, planned.Title))
				}
			}
		}
		for _, planned := range plannedDirectAuths {
			if planned.Implicit {
				pair := fmt.Sprintf("%d-%d", idInt(planned.FromIndex), idInt(planned.ToIndex))
				if !actualPairs[pair] {
					mismatches = append(mismatches, fmt.Sprintf("implicit transition %s was not created by transition_auths", pair))
				}
			}
		}
		if hasStart {
			expected := []int{}
			if startAction == "set" {
				expected = append(expected, idInt(startIndex))
			}
			actual := fetched.StartStateIDs
			if !intSetEqual(expected, actual) {
				mismatches = append(mismatches, fmt.Sprintf("start_state_ids after update = %v, want %v", actual, expected))
			}
		}
		if hasCanvas && !canvasMatches(fetched.Canvas, canvasValue) {
			mismatches = append(mismatches, "canvas after update does not match the submitted canvas")
		}
		// Verify auths for transitions that requested auths and direct auth updates.
		verifyAuths := func(fromID, toID int, expected []map[string]any) {
			actualAuths, authErr := fetchAuths(ctx, enterpriseID, issueTypeID, fromID, toID, opts...)
			if authErr != nil {
				warnings = append(warnings, fmt.Sprintf("could not verify auths for transition %d -> %d: %s", fromID, toID, errorDetail(authErr)))
				return
			}
			if !authSetsEqual(actualAuths, expected) {
				mismatches = append(mismatches, fmt.Sprintf("transition %d -> %d auths did not take effect (workflow_auth module may be disabled or auth entries were ignored)", fromID, toID))
			}
		}
		directOverrideKeys := map[string]bool{}
		for _, planned := range plannedDirectAuths {
			directOverrideKeys[fmt.Sprintf("%d-%d", idInt(planned.FromIndex), idInt(planned.ToIndex))] = true
		}
		for i, planned := range plannedTransitions {
			if planned.HasAuths && i < len(transitionAuthPayloads) {
				key := fmt.Sprintf("%d-%d", idInt(planned.FromIndex), idInt(planned.ToIndex))
				if directOverrideKeys[key] {
					continue
				}
				verifyAuths(idInt(planned.FromIndex), idInt(planned.ToIndex), transitionAuthPayloads[i])
			}
		}
		for _, planned := range plannedDirectAuths {
			verifyAuths(idInt(planned.FromIndex), idInt(planned.ToIndex), planned.Auths)
		}
	}
	if len(mismatches) > 0 {
		warnings = append(warnings, "post-update verification found mismatches; inspect the workflow and retry or check workflow_auth module availability.")
	}
	return utils.MCPJSONResult(map[string]any{
		"ok":             true,
		"dry_run":        false,
		"issue_type_id":  issueTypeID,
		"applied":        applied,
		"created_states": createdStates,
		"verification": map[string]any{
			"verified":   len(mismatches) == 0,
			"mismatches": mismatches,
		},
		"warnings": warnings,
	})
}

func canvasMatches(fetched *rawWorkflowCanvas, submitted any) bool {
	if fetched == nil {
		return false
	}
	submittedMap, ok := submitted.(map[string]any)
	if !ok {
		return false
	}
	fetchedMap := map[string]any{}
	data, err := json.Marshal(fetched)
	if err != nil {
		return false
	}
	if err := json.Unmarshal(data, &fetchedMap); err != nil {
		return false
	}
	for key, expected := range submittedMap {
		if key != "nodes" && key != "edges" {
			continue
		}
		if !jsonValuesEqual(fetchedMap[key], expected) {
			return false
		}
	}
	return true
}

func jsonValuesEqual(left, right any) bool {
	leftData, leftErr := json.Marshal(left)
	rightData, rightErr := json.Marshal(right)
	if leftErr != nil || rightErr != nil {
		return false
	}
	var leftValue, rightValue any
	if json.Unmarshal(leftData, &leftValue) != nil || json.Unmarshal(rightData, &rightValue) != nil {
		return false
	}
	return reflect.DeepEqual(leftValue, rightValue)
}

func intSetEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	sort.Ints(a)
	sort.Ints(b)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func authSetsEqual(actual []rawAuthEntry, expected []map[string]any) bool {
	if len(actual) != len(expected) {
		return false
	}
	actualKeys := map[string]bool{}
	for _, entry := range actual {
		actualKeys[fmt.Sprintf("%s:%d", entry.AuthType, entry.AuthID)] = true
	}
	for _, entry := range expected {
		authType, _ := entry["auth_type"].(string)
		authID := 0
		switch value := entry["auth_id"].(type) {
		case int:
			authID = value
		case float64:
			authID = int(value)
		}
		if !actualKeys[fmt.Sprintf("%s:%d", authType, authID)] {
			return false
		}
	}
	return true
}
