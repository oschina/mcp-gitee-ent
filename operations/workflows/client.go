package workflows

import (
	"context"
	"encoding/json"
	"fmt"

	"gitee.com/oschina/mcp-gitee-ent/utils"
)

// callAPI performs one Gitee Enterprise API request and returns the raw
// response body. Callers convert errors with utils.MCPErrorResult when the
// failure should abort the tool call.
func callAPI(ctx context.Context, method, path string, query map[string]any, payload any, opts ...utils.Option) ([]byte, error) {
	clientOpts := make([]utils.Option, 0, len(opts)+2)
	clientOpts = append(clientOpts, opts...)
	if query != nil {
		clientOpts = append(clientOpts, utils.WithQuery(query))
	}
	if payload != nil {
		clientOpts = append(clientOpts, utils.WithPayload(payload))
	}
	client := utils.NewGiteeClient(method, path, clientOpts...)
	if _, err := client.DoContext(ctx); err != nil {
		return nil, err
	}
	defer client.Response.Body.Close()
	body, err := client.GetRespBody()
	if err != nil {
		return nil, utils.NewInternalError(err)
	}
	return body, nil
}

func decodeBody(body []byte, out any) error {
	if len(body) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, out); err != nil {
		return utils.NewInternalError(fmt.Errorf("failed to parse response: %w", err))
	}
	return nil
}

// errorDetail extracts the upstream message from a GiteeError for readable
// warnings and multi-step failures.
func errorDetail(err error) string {
	if giteeErr, ok := err.(*utils.GiteeError); ok {
		if giteeErr.Details != "" {
			return giteeErr.Details
		}
		return giteeErr.Message
	}
	return err.Error()
}

func fetchWorkflow(ctx context.Context, enterpriseID, issueTypeID int, opts ...utils.Option) (*rawWorkflow, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issue_types/%d/workflow", enterpriseID, issueTypeID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	var workflow rawWorkflow
	if err := decodeBody(body, &workflow); err != nil {
		return nil, err
	}
	return &workflow, nil
}

func fetchWorkflowList(ctx context.Context, enterpriseID int, query map[string]any, opts ...utils.Option) (*rawWorkflowList, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/workflow/list", enterpriseID), query, nil, opts...)
	if err != nil {
		return nil, err
	}
	var list rawWorkflowList
	if err := decodeBody(body, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

type rawEnterpriseIssueType struct {
	ID              int    `json:"id"`
	Title           string `json:"title"`
	IsSystem        bool   `json:"is_system"`
	IsAnyIssueUsing bool   `json:"is_anyissue_using"`
}

type rawEnterpriseIssueTypeList struct {
	TotalCount int                      `json:"total_count"`
	Data       []rawEnterpriseIssueType `json:"data"`
}

func fetchEnterpriseIssueTypes(ctx context.Context, enterpriseID, page, perPage int, opts ...utils.Option) (*rawEnterpriseIssueTypeList, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issue_types/enterprise_issue_types", enterpriseID), map[string]any{
		"page":     page,
		"per_page": perPage,
	}, nil, opts...)
	if err != nil {
		return nil, err
	}
	var list rawEnterpriseIssueTypeList
	if err := decodeBody(body, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

func fetchIssueStates(ctx context.Context, enterpriseID int, query map[string]any, opts ...utils.Option) (*rawIssueStateList, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issue_states", enterpriseID), query, nil, opts...)
	if err != nil {
		return nil, err
	}
	var list rawIssueStateList
	if err := decodeBody(body, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

func fetchStateDetail(ctx context.Context, enterpriseID, issueStateID int, opts ...utils.Option) (*rawStateDetail, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issue_states/%d", enterpriseID, issueStateID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	var state rawStateDetail
	if err := decodeBody(body, &state); err != nil {
		return nil, err
	}
	return &state, nil
}

func fetchStateUsage(ctx context.Context, enterpriseID, issueTypeID int, stateIDs []int, opts ...utils.Option) (map[int]int, error) {
	if len(stateIDs) == 0 {
		return map[int]int{}, nil
	}
	ids := make([]string, 0, len(stateIDs))
	for _, id := range stateIDs {
		ids = append(ids, fmt.Sprintf("%d", id))
	}
	query := map[string]any{"issue_state_ids": joinInts(ids, ",")}
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issue_types/%d/state_used_statistics", enterpriseID, issueTypeID), query, nil, opts...)
	if err != nil {
		return nil, err
	}
	raw := map[string]int{}
	if err := decodeBody(body, &raw); err != nil {
		return nil, err
	}
	out := make(map[int]int, len(raw))
	for key, count := range raw {
		var stateID int
		if _, err := fmt.Sscanf(key, "%d", &stateID); err == nil {
			out[stateID] = count
		}
	}
	return out, nil
}

func fetchAuths(ctx context.Context, enterpriseID, issueTypeID, currentStateID, nextStateID int, opts ...utils.Option) ([]rawAuthEntry, error) {
	query := map[string]any{
		"current_state_id": currentStateID,
		"next_state_id":    nextStateID,
	}
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issue_types/%d/workflow/auths", enterpriseID, issueTypeID), query, nil, opts...)
	if err != nil {
		return nil, err
	}
	var auths []rawAuthEntry
	if err := decodeBody(body, &auths); err != nil {
		return nil, err
	}
	return auths, nil
}

func fetchEnterpriseRoles(ctx context.Context, enterpriseID int, query map[string]any, opts ...utils.Option) (*rawRoleList, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/enterprise_roles", enterpriseID), query, nil, opts...)
	if err != nil {
		return nil, err
	}
	var roles rawRoleList
	if err := decodeBody(body, &roles); err != nil {
		return nil, err
	}
	return &roles, nil
}

// fetchAllEnterpriseRoles paginates enterprise roles so auth_id validation can
// reject invalid role IDs without false negatives.
func fetchAllEnterpriseRoles(ctx context.Context, enterpriseID int, opts ...utils.Option) ([]rawEnterpriseRole, error) {
	const perPage = 100
	const maxPages = 20
	all := make([]rawEnterpriseRole, 0)
	for page := 1; page <= maxPages; page++ {
		query := map[string]any{"page": page, "per_page": perPage}
		list, err := fetchEnterpriseRoles(ctx, enterpriseID, query, opts...)
		if err != nil {
			return nil, err
		}
		all = append(all, list.Data...)
		if len(list.Data) == 0 || len(all) >= list.TotalCount {
			break
		}
	}
	return all, nil
}

func fetchPermissions(ctx context.Context, enterpriseID int, opts ...utils.Option) (map[string]bool, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/auths", enterpriseID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	auths := map[string]bool{}
	if err := decodeBody(body, &auths); err != nil {
		return nil, err
	}
	return auths, nil
}

func fetchBasicInfo(ctx context.Context, enterpriseID int, opts ...utils.Option) (*rawBasicInfo, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/basic_info", enterpriseID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	var info rawBasicInfo
	if err := decodeBody(body, &info); err != nil {
		return nil, err
	}
	return &info, nil
}

func fetchCurrentUser(ctx context.Context, opts ...utils.Option) (*rawBasicUser, error) {
	body, err := callAPI(ctx, "GET", "/users", nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	var user rawBasicUser
	if err := decodeBody(body, &user); err != nil {
		return nil, err
	}
	return &user, nil
}

func fetchMember(ctx context.Context, enterpriseID int, userID int, opts ...utils.Option) (*rawMember, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/members/%d", enterpriseID, userID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	var member rawMember
	if err := decodeBody(body, &member); err != nil {
		return nil, err
	}
	return &member, nil
}

func fetchIssueDetail(ctx context.Context, enterpriseID int, issueID string, opts ...utils.Option) (*rawIssueDetail, error) {
	query := map[string]any{}
	if !isAllDigits(issueID) {
		query["qt"] = "ident"
	}
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/issues/%s", enterpriseID, issueID), query, nil, opts...)
	if err != nil {
		return nil, err
	}
	var issue rawIssueDetail
	if err := decodeBody(body, &issue); err != nil {
		return nil, err
	}
	return &issue, nil
}

func fetchProgramOperateAuths(ctx context.Context, enterpriseID, programID int, opts ...utils.Option) (map[string]bool, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/programs/%d/operate_auths", enterpriseID, programID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	auths := map[string]bool{}
	if err := decodeBody(body, &auths); err != nil {
		return nil, err
	}
	return auths, nil
}

type rawProgramDetail struct {
	ID         int           `json:"id"`
	Assignee   *rawBasicUser `json:"assignee"`
	AssigneeID int           `json:"assignee_id"`
}

func fetchProgramDetail(ctx context.Context, enterpriseID, programID int, opts ...utils.Option) (*rawProgramDetail, error) {
	body, err := callAPI(ctx, "GET", fmt.Sprintf("/%d/programs/%d", enterpriseID, programID), nil, nil, opts...)
	if err != nil {
		return nil, err
	}
	var program rawProgramDetail
	if err := decodeBody(body, &program); err != nil {
		return nil, err
	}
	return &program, nil
}

func joinInts(values []string, sep string) string {
	out := ""
	for i, value := range values {
		if i > 0 {
			out += sep
		}
		out += value
	}
	return out
}

func isAllDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
