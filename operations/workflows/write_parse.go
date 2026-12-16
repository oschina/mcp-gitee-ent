package workflows

import (
	"fmt"
	"strconv"
	"strings"

	"gitee.com/oschina/mcp-gitee-ent/utils"
)

type authSpec struct {
	AuthType string
	AuthID   int
}

type stateSpec struct {
	ID          int
	HasID       bool
	Title       string
	Create      bool
	Category    string
	HasCategory bool
	Icon        string
	Color       string
	Command     string
}

type stateRefSpec struct {
	IsID  bool
	ID    int
	Title string
}

type transitionSpec struct {
	From     stateRefSpec
	To       stateRefSpec
	Title    string
	HasTitle bool
	Auths    []authSpec
	HasAuths bool
}

type transitionAuthSpec struct {
	CurrentStateID int
	NextStateID    int
	Auths          []authSpec
}

var workflowCategories = map[string]bool{
	"open":        true,
	"progressing": true,
	"closed":      true,
	"rejected":    true,
}

var workflowAuthTypes = map[string]bool{
	"enterprise_role":    true,
	"issue_creator":      true,
	"issue_assignee":     true,
	"issue_collaborator": true,
}

func toObjectList(value any, label string) ([]map[string]any, error) {
	switch typed := value.(type) {
	case []map[string]any:
		return append([]map[string]any(nil), typed...), nil
	case map[string]any:
		return []map[string]any{typed}, nil
	case []any:
		out := make([]map[string]any, 0, len(typed))
		for index, item := range typed {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("%s[%d] must be an object", label, index)
			}
			out = append(out, object)
		}
		return out, nil
	default:
		return nil, fmt.Errorf("%s must be an array of objects", label)
	}
}

func parseAuthSpecs(value any, label string) ([]authSpec, error) {
	objects, err := toObjectList(value, label)
	if err != nil {
		return nil, err
	}
	out := make([]authSpec, 0, len(objects))
	for index, object := range objects {
		itemLabel := fmt.Sprintf("%s[%d]", label, index)
		authType, err := requireStringArg(object, "auth_type")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", itemLabel, err)
		}
		authType = strings.ToLower(authType)
		if !workflowAuthTypes[authType] {
			return nil, fmt.Errorf("%s: unsupported auth_type %q; allowed values: enterprise_role, issue_creator, issue_assignee, issue_collaborator", itemLabel, authType)
		}
		authID, err := requireIntArg(object, "auth_id")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", itemLabel, err)
		}
		if authID < 0 {
			return nil, fmt.Errorf("%s: auth_id must not be negative", itemLabel)
		}
		out = append(out, authSpec{AuthType: authType, AuthID: authID})
	}
	return out, nil
}

func parseStateSpecs(value any) ([]stateSpec, error) {
	objects, err := toObjectList(value, "states")
	if err != nil {
		return nil, err
	}
	out := make([]stateSpec, 0, len(objects))
	for index, object := range objects {
		label := fmt.Sprintf("states[%d]", index)
		spec := stateSpec{}
		if id, present, err := getIntArg(object, "id"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else if present {
			if id <= 0 {
				return nil, fmt.Errorf("%s: id must be a positive integer", label)
			}
			spec.ID = id
			spec.HasID = true
		}
		if title, present, err := getStringArg(object, "title"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else if present {
			spec.Title = strings.TrimSpace(title)
		}
		if create, present, err := getBoolArg(object, "create"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else if present {
			spec.Create = create
		}
		if category, present, err := getStringArg(object, "category"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else if present {
			category = strings.TrimSpace(category)
			if category != "" {
				if !workflowCategories[category] {
					return nil, fmt.Errorf("%s: invalid category %q; allowed values: open, progressing, closed, rejected", label, category)
				}
				spec.Category = category
				spec.HasCategory = true
			}
		}
		if icon, _, err := getStringArg(object, "icon"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else {
			spec.Icon = strings.TrimSpace(icon)
		}
		if color, _, err := getStringArg(object, "color"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else {
			spec.Color = strings.TrimSpace(color)
		}
		if command, _, err := getStringArg(object, "command"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else {
			spec.Command = strings.TrimSpace(command)
		}

		if spec.HasID && spec.Create {
			return nil, fmt.Errorf("%s: set either id (existing state) or create=true (new state), not both", label)
		}
		if !spec.HasID && spec.Title == "" {
			return nil, fmt.Errorf("%s: requires id or title", label)
		}
		if spec.Create && !spec.HasCategory {
			return nil, fmt.Errorf("%s: create=true requires category (open, progressing, closed, or rejected)", label)
		}
		if !spec.Create && (spec.Icon != "" || spec.Color != "" || spec.Command != "") {
			return nil, fmt.Errorf("%s: icon/color/command are only used with create=true; use manage_issue_state to update an existing state's metadata", label)
		}
		out = append(out, spec)
	}
	return out, nil
}

func parseStateRefValue(value any, label string) (stateRefSpec, error) {
	if value == nil {
		return stateRefSpec{}, fmt.Errorf("%s is required", label)
	}
	if text, ok := value.(string); ok {
		text = strings.TrimSpace(text)
		if text == "" {
			return stateRefSpec{}, fmt.Errorf("%s must not be empty", label)
		}
		if number, err := strconv.Atoi(text); err == nil {
			if number <= 0 {
				return stateRefSpec{}, fmt.Errorf("%s must be a positive state ID or a state title", label)
			}
			return stateRefSpec{IsID: true, ID: number}, nil
		}
		return stateRefSpec{Title: text}, nil
	}
	number, err := utils.SafelyConvertToInt(value)
	if err != nil || number <= 0 {
		return stateRefSpec{}, fmt.Errorf("%s must be a positive state ID or a state title", label)
	}
	return stateRefSpec{IsID: true, ID: number}, nil
}

func parseTransitionSpecs(value any) ([]transitionSpec, error) {
	objects, err := toObjectList(value, "transitions")
	if err != nil {
		return nil, err
	}
	out := make([]transitionSpec, 0, len(objects))
	for index, object := range objects {
		label := fmt.Sprintf("transitions[%d]", index)
		spec := transitionSpec{}
		if from, ok := object["from"]; !ok || from == nil {
			return nil, fmt.Errorf("%s: from is required (state ID or title)", label)
		} else if ref, err := parseStateRefValue(from, label+".from"); err != nil {
			return nil, err
		} else {
			spec.From = ref
		}
		if to, ok := object["to"]; !ok || to == nil {
			return nil, fmt.Errorf("%s: to is required (state ID or title)", label)
		} else if ref, err := parseStateRefValue(to, label+".to"); err != nil {
			return nil, err
		} else {
			spec.To = ref
		}
		if title, present, err := getStringArg(object, "title"); err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		} else if present && strings.TrimSpace(title) != "" {
			spec.Title = strings.TrimSpace(title)
			spec.HasTitle = true
		}
		if rawAuths, present := object["auths"]; present && rawAuths != nil {
			auths, err := parseAuthSpecs(rawAuths, label+".auths")
			if err != nil {
				return nil, err
			}
			spec.Auths = auths
			spec.HasAuths = true
		}
		out = append(out, spec)
	}
	return out, nil
}

func parseTransitionAuthSpecs(value any) ([]transitionAuthSpec, error) {
	objects, err := toObjectList(value, "transition_auths")
	if err != nil {
		return nil, err
	}
	out := make([]transitionAuthSpec, 0, len(objects))
	for index, object := range objects {
		label := fmt.Sprintf("transition_auths[%d]", index)
		currentStateID, err := requireIntArg(object, "current_state_id")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		nextStateID, err := requireIntArg(object, "next_state_id")
		if err != nil {
			return nil, fmt.Errorf("%s: %w", label, err)
		}
		if currentStateID <= 0 || nextStateID <= 0 {
			return nil, fmt.Errorf("%s: current_state_id and next_state_id must be positive state IDs", label)
		}
		rawAuths, present := object["auths"]
		if !present {
			return nil, fmt.Errorf("%s: auths is required (use [] to clear transition authorization)", label)
		}
		auths := []authSpec{}
		if rawAuths != nil {
			parsed, err := parseAuthSpecs(rawAuths, label+".auths")
			if err != nil {
				return nil, err
			}
			auths = parsed
		}
		out = append(out, transitionAuthSpec{CurrentStateID: currentStateID, NextStateID: nextStateID, Auths: auths})
	}
	return out, nil
}

// normalizeAuthSpecs validates auth entries and returns the API payload form.
// issue_* authorization entries always use auth_id=0; enterprise_role entries
// must point to an existing enterprise role when the role list was available.
func normalizeAuthSpecs(specs []authSpec, roleSet map[int]bool, rolesKnown bool, warnings *[]string) ([]map[string]any, error) {
	out := make([]map[string]any, 0, len(specs))
	seen := map[string]bool{}
	issueIDNormalized := false
	for _, spec := range specs {
		authType := strings.ToLower(strings.TrimSpace(spec.AuthType))
		if !workflowAuthTypes[authType] {
			return nil, fmt.Errorf("unsupported auth_type %q; allowed values: enterprise_role, issue_creator, issue_assignee, issue_collaborator", spec.AuthType)
		}
		authID := spec.AuthID
		switch authType {
		case "issue_creator", "issue_assignee", "issue_collaborator":
			if authID != 0 {
				if !issueIDNormalized {
					*warnings = append(*warnings, "auth_id for issue_creator/issue_assignee/issue_collaborator is always 0; normalized to 0.")
					issueIDNormalized = true
				}
				authID = 0
			}
		case "enterprise_role":
			if authID <= 0 {
				return nil, fmt.Errorf("enterprise_role auth requires a positive auth_id (enterprise role ID); use the roles from get_workflow_permission_context")
			}
			if rolesKnown && !roleSet[authID] {
				return nil, fmt.Errorf("enterprise_role auth_id %d does not exist in this enterprise; use the roles from get_workflow_permission_context", authID)
			}
		}
		key := fmt.Sprintf("%s:%d", authType, authID)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, map[string]any{"auth_type": authType, "auth_id": authID})
	}
	return out, nil
}

func defaultStateStyle(category string) (icon string, color string) {
	switch category {
	case "open":
		return "icon-task-state-21", "#B6B6B6"
	case "progressing":
		return "icon-task-state-25", "#0086D6"
	case "closed":
		return "icon-task-state-24", "#00BE2D"
	case "rejected":
		return "icon-task-state-7", "#EF0016"
	default:
		return "icon-task-state-21", "#8c92a4"
	}
}
