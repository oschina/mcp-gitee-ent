package workflows

import (
	"fmt"
	"strings"
)

// flexBool accepts either a JSON boolean or the 0/1 integer form returned by
// some workflow endpoints (state_to_any is returned as 0/1).
type flexBool int

func (b *flexBool) UnmarshalJSON(data []byte) error {
	text := strings.TrimSpace(string(data))
	switch text {
	case "true", "1", "\"1\"", "\"true\"":
		*b = 1
		return nil
	case "false", "0", "null", "\"0\"", "\"false\"", "":
		*b = 0
		return nil
	}
	var number int
	if _, err := fmt.Sscanf(text, "%d", &number); err == nil {
		if number != 0 {
			*b = 1
		} else {
			*b = 0
		}
		return nil
	}
	return fmt.Errorf("invalid boolean value %q", text)
}

func (b flexBool) bool() bool { return b != 0 }

// rawWorkflowState mirrors GET /{eid}/issue_types/{tid}/workflow issue_states[].
// state_to_any is returned by the API as 0/1, not as a JSON boolean.
type rawWorkflowState struct {
	ID         int      `json:"id"`
	Title      string   `json:"title"`
	Serial     int      `json:"serial"`
	Icon       string   `json:"icon"`
	Color      string   `json:"color"`
	Command    string   `json:"command"`
	Category   string   `json:"category"`
	StateToAny flexBool `json:"state_to_any"`
}

func (s rawWorkflowState) stateToAny() bool { return s.StateToAny.bool() }

type rawWorkflowRelation struct {
	CurrentStateID int    `json:"current_state_id"`
	NextStateID    int    `json:"next_state_id"`
	HasAuth        bool   `json:"has_auth"`
	Title          string `json:"title"`
}

type rawWorkflowCanvas struct {
	Nodes []any `json:"nodes"`
	Edges []any `json:"edges"`
}

type rawIssueType struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"`
	IsSystem bool   `json:"is_system"`
	Ident    string `json:"ident"`
}

type rawWorkflow struct {
	IssueType          rawIssueType          `json:"issue_type"`
	IssueStates        []rawWorkflowState    `json:"issue_states"`
	Relations          []rawWorkflowRelation `json:"relations"`
	Canvas             *rawWorkflowCanvas    `json:"canvas"`
	StartStateIDs      []int                 `json:"start_state_ids"`
	AuthProgramEditIDs []int                 `json:"auth_program_edit_ids"`
}

type rawWorkflowList struct {
	TotalCount int           `json:"total_count"`
	Data       []rawWorkflow `json:"data"`
}

type rawAuthEntry struct {
	AuthType string `json:"auth_type"`
	AuthID   int    `json:"auth_id"`
	Desc     string `json:"desc"`
}

type rawIssueTypeBasic struct {
	ID       int    `json:"id"`
	Title    string `json:"title"`
	Ident    string `json:"ident"`
	Category string `json:"category"`
	IsSystem bool   `json:"is_system"`
}

type rawIssueState struct {
	ID         int                 `json:"id"`
	Title      string              `json:"title"`
	Color      string              `json:"color"`
	Icon       string              `json:"icon"`
	Command    string              `json:"command"`
	Serial     int                 `json:"serial"`
	IssueTypes []rawIssueTypeBasic `json:"issue_types"`
	CreatedAt  string              `json:"created_at"`
	UpdatedAt  string              `json:"updated_at"`
}

type rawIssueStateList struct {
	TotalCount int             `json:"total_count"`
	Data       []rawIssueState `json:"data"`
}

type rawStateDetail struct {
	ID          int    `json:"id"`
	Title       string `json:"title"`
	Color       string `json:"color"`
	Icon        string `json:"icon"`
	Command     string `json:"command"`
	Serial      int    `json:"serial"`
	TypesUsing  bool   `json:"types_using"`
	IssuesUsing bool   `json:"issues_using"`
}

type rawBasicUser struct {
	ID       int    `json:"id"`
	Login    string `json:"login"`
	Username string `json:"username"`
	Name     string `json:"name"`
}

type rawEnterpriseRole struct {
	ID              int    `json:"id"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	Ident           string `json:"ident"`
	IsSystemDefault bool   `json:"is_system_default"`
	IsDefault       bool   `json:"is_default"`
	MemberCount     int    `json:"member_count"`
	CanSetDefault   bool   `json:"can_set_default"`
}

type rawRoleList struct {
	TotalCount int                 `json:"total_count"`
	Data       []rawEnterpriseRole `json:"data"`
}

type rawMember struct {
	ID              int                 `json:"id"`
	Username        string              `json:"username"`
	Name            string              `json:"name"`
	EnterpriseRole  *rawEnterpriseRole  `json:"enterprise_role"`
	EnterpriseRoles []rawEnterpriseRole `json:"enterprise_roles"`
	IsPlatformAdmin bool                `json:"is_platform_admin"`
}

type rawBasicInfo struct {
	Member  *rawMember      `json:"member"`
	Modules []string        `json:"modules"`
	Auths   map[string]bool `json:"auths"`
}

type rawIssueTypeRef struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type rawIssueStateRef struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type rawIssueDetail struct {
	ID            int               `json:"id"`
	Ident         string            `json:"ident"`
	Title         string            `json:"title"`
	IssueStateID  int               `json:"issue_state_id"`
	ProgramID     int               `json:"program_id"`
	State         string            `json:"state"`
	IssueType     *rawIssueTypeRef  `json:"issue_type"`
	IssueState    *rawIssueStateRef `json:"issue_state"`
	Author        *rawBasicUser     `json:"author"`
	Assignee      *rawBasicUser     `json:"assignee"`
	Collaborators []rawBasicUser    `json:"collaborators"`
}

func (w *rawWorkflow) stateIDs() []int {
	ids := make([]int, 0, len(w.IssueStates))
	for _, state := range w.IssueStates {
		ids = append(ids, state.ID)
	}
	return ids
}
