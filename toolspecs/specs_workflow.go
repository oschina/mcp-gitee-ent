package toolspecs

import (
	"gitee.com/oschina/mcp-gitee-ent/catalog"
	"gitee.com/oschina/mcp-gitee-ent/operations/workflows"
)

func workflowSpecs() []catalog.Spec {
	return []catalog.Spec{
		hiddenSpec(
			workflows.GetIssueTypeWorkflowTool,
			workflows.GetIssueTypeWorkflowHandleFunc,
			"workflows",
			catalog.RiskRead,
			[]string{
				"工作流", "类型工作流", "工作流详情", "工作流列表", "所有工作流", "查看工作流",
				"流入流出", "流转图", "状态关系图", "入边出边", "状态机",
				"workflow", "workflows", "workflow details", "state machine",
			},
			"Read a task type workflow: overview of all types, states/transitions, per-state inflow/outflow, usage counts, transition auths, or canvas.",
			map[string]any{
				"enterprise_id":  1,
				"issue_type_ids": []any{36},
				"view":           "flow",
				"include_usage":  true,
				"include_auths":  true,
				"include_canvas": false,
			},
		),
		hiddenSpec(
			workflows.ListIssueStatesTool,
			workflows.ListIssueStatesHandleFunc,
			"workflows",
			catalog.RiskRead,
			[]string{
				"工作流", "状态池", "企业状态", "工作项状态列表", "任务状态列表", "状态列表",
				"issue states", "state pool", "enterprise states",
			},
			"List the enterprise issue-state pool and the issue types that reference each state.",
			map[string]any{
				"enterprise_id": 1,
				"search":        "待",
				"page":          1,
				"per_page":      20,
			},
		),
		hiddenSpec(
			workflows.GetWorkflowPermissionContextTool,
			workflows.GetWorkflowPermissionContextHandleFunc,
			"workflows",
			catalog.RiskRead,
			[]string{
				"我的权限", "工作流权限", "能否管理工作流", "企业角色", "角色列表", "成员角色",
				"企业权限", "当前用户权限", "permissions", "workflow permissions", "enterprise roles", "roles",
			},
			"Get the caller's workflow permissions, enabled feature modules (workflow_auth), enterprise roles, and optional role detail.",
			map[string]any{
				"enterprise_id": 1,
				"include_roles": true,
			},
		),
		{
			Tool:    workflows.UpdateIssueTypeWorkflowTool,
			Handler: workflows.UpdateIssueTypeWorkflowHandleFunc,
			Domain:  "workflows",
			Tags:    []string{"workflows", "write"},
			Aliases: []string{"配置工作流", "保存工作流", "更新工作流", "构建工作流", "创建工作流", "设置起始状态", "流转授权", "工作流授权", "保存画布", "update workflow", "configure workflow", "build workflow", "set transition auths"},
			Summary: "Create or update a task type workflow: state set, transitions, transition auths, start state, and canvas (dry_run by default).",
			ExampleArguments: map[string]any{
				"enterprise_id":            1,
				"issue_type_id":            36,
				"preserve_unlisted_states": true,
				"states":                   []any{map[string]any{"title": "待验收", "create": true, "category": "progressing"}},
				"dry_run":                  true,
			},
			Risk:       catalog.RiskAdmin,
			ReadOnly:   false,
			Idempotent: true,
			Invokable:  true,
		},
		{
			Tool:             workflows.ManageIssueTypeTool,
			Handler:          workflows.ManageIssueTypeHandleFunc,
			Domain:           "workflows",
			Tags:             []string{"workflows", "issue_types", "write"},
			Aliases:          []string{"工作流", "创建工作项类型", "新建任务类型", "新建工作项类型", "更新工作项类型", "修改任务类型", "复制任务类型", "删除任务类型", "复制工作项类型", "删除工作项类型", "create issue type", "update issue type", "copy issue type", "delete issue type"},
			Summary:          "Create, update, copy, or delete a task type. update only changes basic fields; use update_issue_type_workflow for states/transitions.",
			ExampleArguments: map[string]any{"enterprise_id": 1, "action": "create", "title": "运维工单", "category": "task"},
			Risk:             catalog.RiskDestructive,
			ReadOnly:         false,
			Invokable:        true,
		},
		{
			Tool:             workflows.ManageIssueStateTool,
			Handler:          workflows.ManageIssueStateHandleFunc,
			Domain:           "workflows",
			Tags:             []string{"workflows", "issue_states", "write"},
			Aliases:          []string{"工作流", "创建工作项状态", "新建任务状态", "新建工作项状态", "更新工作项状态", "修改任务状态", "删除任务状态", "删除工作项状态", "create issue state", "update issue state", "delete issue state"},
			Summary:          "Create, update, or delete an enterprise issue state (delete pre-checks type/issue references).",
			ExampleArguments: map[string]any{"enterprise_id": 1, "action": "create", "title": "待验收", "icon": "icon-task-state-21", "color": "#4a90e2"},
			Risk:             catalog.RiskDestructive,
			ReadOnly:         false,
			Invokable:        true,
		},
	}
}
