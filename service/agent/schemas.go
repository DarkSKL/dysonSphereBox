package agent

// 文件职责：集中声明 MCP 工具输入参数 JSON Schema 的包级变量。
// 使用：由 Handler 的 @mcp:schema 注释引用；边界：只描述参数结构，不做业务校验，不读取业务状态。
// 边界：修改 Schema 需同步检查对应 Handler 的 Decode 校验与参数范围。

import agentToolkit "DysonSphereBox/helper/agent/toolkit"

var (
	// schemaEmpty 职责：无参数工具的空对象 Schema。
	schemaEmpty = agentToolkit.Schema(map[string]any{})
	// schemaQuery 职责：仅含 query 关键词过滤的列表查询 Schema。
	schemaQuery = agentToolkit.Schema(map[string]any{
		"query": map[string]any{"type": "string", "maxLength": 100},
	})
	// schemaPackageKey 职责：仅含 packageKey 的安装包定位 Schema。
	schemaPackageKey = agentToolkit.Schema(map[string]any{
		"packageKey": map[string]any{"type": "string", "minLength": 1, "maxLength": 300},
	}, "packageKey")
	// schemaTaskID 职责：仅含 taskId 的异步任务定位 Schema。
	schemaTaskID = agentToolkit.Schema(map[string]any{
		"taskId": map[string]any{"type": "string", "minLength": 1, "maxLength": 80},
	}, "taskId")
	// schemaItemID 职责：仅含 itemId 的资源库条目定位 Schema。
	schemaItemID = agentToolkit.Schema(map[string]any{
		"itemId": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
	}, "itemId")
	// schemaListBlueprints 职责：蓝图目录列表查询 Schema。
	schemaListBlueprints = agentToolkit.Schema(map[string]any{
		"parentId": map[string]any{"type": "string", "maxLength": 120},
		"query":    map[string]any{"type": "string", "maxLength": 100},
	})
	// schemaDescribeDataset 职责：数据集摘要查询 Schema。
	schemaDescribeDataset = agentToolkit.Schema(map[string]any{
		"key":   map[string]any{"type": "string", "maxLength": 64},
		"query": map[string]any{"type": "string", "maxLength": 100},
		"limit": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 20},
	})
	// schemaReadHeadlessLog 职责：无头服务器日志尾部读取 Schema。
	schemaReadHeadlessLog = agentToolkit.Schema(map[string]any{
		"source": map[string]any{"type": "string", "maxLength": 64},
		"lines":  map[string]any{"type": "integer", "minimum": 1, "maximum": 200, "default": 80},
	})
	// schemaSearchMods 职责：Thunderstore Mod 搜索分页 Schema。
	schemaSearchMods = agentToolkit.Schema(map[string]any{
		"keyword":  map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
		"page":     map[string]any{"type": "integer", "minimum": 1, "default": 1},
		"pageSize": map[string]any{"type": "integer", "minimum": 1, "maximum": 20, "default": 10},
	}, "keyword")
	// schemaInstallMod 职责：Thunderstore Mod 安装目标 Schema。
	schemaInstallMod = agentToolkit.Schema(map[string]any{
		"namespace": map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
		"name":      map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
		"version":   map[string]any{"type": "string", "maxLength": 64},
	}, "namespace", "name")
	// schemaContinueInstall 职责：安装冲突继续处理 Schema。
	schemaContinueInstall = agentToolkit.Schema(map[string]any{
		"packageKey": map[string]any{"type": "string", "minLength": 1, "maxLength": 300},
		"action":     map[string]any{"type": "string", "enum": []string{"overwrite", "skip", "fail"}},
	}, "packageKey", "action")
	// schemaSolveProduction 职责：量化求解目标列表 Schema。
	schemaSolveProduction = agentToolkit.Schema(map[string]any{
		"targets": map[string]any{
			"type": "array", "minItems": 1, "maxItems": 20,
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"item":          map[string]any{"type": "string", "maxLength": 60},
					"itemId":        map[string]any{"type": "integer", "minimum": 0},
					"ratePerMinute": map[string]any{"type": "number", "exclusiveMinimum": 0},
					"rateExact":     map[string]any{"type": "string", "maxLength": 256},
				},
				"additionalProperties": false,
			},
		},
		"dataset": map[string]any{"type": "string", "enum": []string{"Vanilla"}},
	}, "targets")
	// schemaStartBlueprintGeneration 职责：异步蓝图生成任务创建 Schema。
	schemaStartBlueprintGeneration = agentToolkit.Schema(map[string]any{
		"planId":   map[string]any{"type": "string", "minLength": 1, "maxLength": 120},
		"mode":     map[string]any{"type": "integer", "minimum": 1, "maximum": 4, "default": 1},
		"density":  map[string]any{"type": "string", "enum": []string{"standard", "dense"}, "default": "standard"},
		"name":     map[string]any{"type": "string", "maxLength": 60},
		"saveName": map[string]any{"type": "string", "maxLength": 100},
		"parentId": map[string]any{"type": "string", "maxLength": 200},
	}, "planId")
	// schemaSaveGeneratedBlueprint 职责：生成蓝图任务保存 Schema。
	schemaSaveGeneratedBlueprint = agentToolkit.Schema(map[string]any{
		"taskId":   map[string]any{"type": "string", "minLength": 1, "maxLength": 80},
		"name":     map[string]any{"type": "string", "maxLength": 100},
		"parentId": map[string]any{"type": "string", "maxLength": 200},
	}, "taskId")
	// schemaListLobbyRooms 职责：公开大厅房间分页查询 Schema。
	schemaListLobbyRooms = agentToolkit.Schema(map[string]any{
		"page":     map[string]any{"type": "integer", "minimum": 1, "default": 1},
		"pageSize": map[string]any{"type": "integer", "minimum": 1, "maximum": 50, "default": 10},
		"keyword":  map[string]any{"type": "string", "maxLength": 100},
		"sort":     map[string]any{"type": "string", "enum": []string{"createdAt", "memberCount"}, "default": "createdAt"},
		"order":    map[string]any{"type": "string", "enum": []string{"asc", "desc"}, "default": "desc"},
	})
	// schemaResolveRoom 职责：房间预览定位 Schema。
	schemaResolveRoom = agentToolkit.Schema(map[string]any{
		"roomId":     map[string]any{"type": "string", "maxLength": 120},
		"inviteCode": map[string]any{"type": "string", "maxLength": 64},
	})
	// schemaCreateRoom 职责：创建联机房间 Schema。
	schemaCreateRoom = agentToolkit.Schema(map[string]any{
		"name":       map[string]any{"type": "string", "maxLength": 32},
		"visibility": map[string]any{"type": "string", "enum": []string{"public", "private"}, "default": "public"},
		"password":   map[string]any{"type": "string", "maxLength": 32},
		"maxMembers": map[string]any{"type": "integer", "minimum": 2, "maximum": 16, "default": 8},
		"ports": map[string]any{
			"type": "array", "maxItems": 8,
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"proto": map[string]any{"type": "string", "enum": []string{"tcp", "udp", "both"}},
					"port":  map[string]any{"type": "integer", "minimum": 1, "maximum": 65535},
					"count": map[string]any{"type": "integer", "minimum": 1, "maximum": 32, "default": 1},
					"label": map[string]any{"type": "string", "maxLength": 16},
				},
				"required":             []string{"proto", "port"},
				"additionalProperties": false,
			},
		},
	})
	// schemaJoinRoom 职责：加入联机房间 Schema。
	schemaJoinRoom = agentToolkit.Schema(map[string]any{
		"roomId":     map[string]any{"type": "string", "maxLength": 120},
		"inviteCode": map[string]any{"type": "string", "maxLength": 64},
		"password":   map[string]any{"type": "string", "maxLength": 32},
	})
	// schemaKickMember 职责：踢出成员 Schema。
	schemaKickMember = agentToolkit.Schema(map[string]any{
		"userId": map[string]any{"type": "integer", "minimum": 1},
	}, "userId")
	// schemaEnvironmentOperationID 职责：按 ID 查询环境操作记录 Schema。
	schemaEnvironmentOperationID = agentToolkit.Schema(map[string]any{
		"id": map[string]any{"type": "integer", "minimum": 1},
	}, "id")
	// schemaCreateBlueprintFolder 职责：创建蓝图文件夹 Schema。
	schemaCreateBlueprintFolder = agentToolkit.Schema(map[string]any{
		"parentId": map[string]any{"type": "string", "maxLength": 120},
		"name":     map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
	}, "name")
	// schemaRenameBlueprintItem 职责：重命名蓝图项 Schema。
	schemaRenameBlueprintItem = agentToolkit.Schema(map[string]any{
		"itemId": map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
		"name":   map[string]any{"type": "string", "minLength": 1, "maxLength": 100},
	}, "itemId", "name")
	// schemaMoveBlueprintItem 职责：移动蓝图项 Schema。
	schemaMoveBlueprintItem = agentToolkit.Schema(map[string]any{
		"itemId":         map[string]any{"type": "string", "minLength": 1, "maxLength": 200},
		"targetParentId": map[string]any{"type": "string", "maxLength": 120},
	}, "itemId")
)
