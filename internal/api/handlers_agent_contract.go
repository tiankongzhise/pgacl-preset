package api

import "net/http"

func (s *Server) agentContract(w http.ResponseWriter, r *http.Request) {
	boolSchema := map[string]any{"type": "boolean"}
	writeJSON(w, http.StatusOK, map[string]any{
		"contract_version": 1,
		"service":          "pgacl-preset",
		"kind":             "postgresql-project-provisioning",
		"endpoints": map[string]any{
			"provision": map[string]any{
				"method": "POST",
				"path":   "/api/agent/provision",
				"auth": map[string]any{
					"type": "bearer", "header": "Authorization", "format": "Bearer <pgacl_at_token>",
				},
				"request_schema": map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"project_name", "access_request"},
					"properties": map[string]any{
						"project_name": map[string]any{
							"type": "string", "pattern": "^[a-z][a-z0-9_]{1,40}$",
							"description": "若 token 固定项目名，可省略或必须一致",
						},
						"requester": map[string]any{"type": "string", "maxLength": 80},
						"reason":    map[string]any{"type": "string", "maxLength": 200},
						"access_request": map[string]any{
							"type": "object", "additionalProperties": false,
							"description": "admin/readonly/custom_accounts 至少申请一种",
							"properties": map[string]any{
								"admin":    boolSchema,
								"readonly": boolSchema,
								"custom_accounts": map[string]any{
									"type": "array", "maxItems": 5,
									"items": map[string]any{
										"type": "object", "additionalProperties": false,
										"required": []string{"label", "default_grants"},
										"properties": map[string]any{
											"label": map[string]any{"type": "string", "pattern": "^[a-z][a-z0-9_]{0,30}$"},
											"default_grants": map[string]any{
												"type": "object", "additionalProperties": false,
												"properties": map[string]any{
													"select": boolSchema, "insert": boolSchema,
													"update": boolSchema, "delete": boolSchema,
												},
												"description": "只作用于之后由项目管理员在 public schema 创建的新表",
											},
										},
									},
								},
							},
						},
					},
				},
				"response_schema": map[string]any{
					"type":     "object",
					"required": []string{"project_id", "project_name", "db_name", "host", "port", "sslmode", "accounts"},
					"properties": map[string]any{
						"project_id": map[string]any{"type": "integer"}, "project_name": map[string]any{"type": "string"},
						"db_name": map[string]any{"type": "string"}, "host": map[string]any{"type": "string"},
						"port": map[string]any{"type": "integer"}, "sslmode": map[string]any{"type": "string"},
						"accounts": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object", "required": []string{"type", "username", "password"},
								"properties": map[string]any{
									"type":  map[string]any{"enum": []string{"admin", "readonly", "custom"}},
									"label": map[string]any{"type": "string"}, "username": map[string]any{"type": "string"},
									"password":       map[string]any{"type": "string", "description": "generated database password; protect it as a secret"},
									"default_grants": map[string]any{"type": "object"},
								},
							},
						},
					},
				},
			},
			"feedback": map[string]any{
				"method": "POST",
				"path":   "/api/agent/feedback",
				"auth": map[string]any{
					"type": "bearer", "header": "Authorization", "format": "Bearer <pgacl_at_token>",
					"note": "active 或已用于 provisioning 但未过期/未吊销的 token 均可；feedback 不消耗 token",
				},
				"request_schema": map[string]any{
					"type": "object", "additionalProperties": false,
					"required": []string{"missing_capability", "need"},
					"properties": map[string]any{
						"requester":          map[string]any{"type": "string", "maxLength": 80},
						"missing_capability": map[string]any{"type": "string", "minLength": 1, "maxLength": 120},
						"need":               map[string]any{"type": "string", "minLength": 1, "maxLength": 1000},
						"context":            map[string]any{"type": "string", "maxLength": 2000},
					},
				},
				"response_schema": map[string]any{
					"type": "object", "required": []string{"id", "status"},
					"properties": map[string]any{
						"id":     map[string]any{"type": "integer"},
						"status": map[string]any{"const": "pending"},
					},
				},
			},
		},
		"capabilities": map[string]any{
			"create_project":   true,
			"builtin_accounts": []string{"admin", "readonly"},
			"custom_accounts": map[string]any{
				"supported": true, "max_count": 5,
				"grant_scope": "future tables created by the project admin in public schema",
				"permissions": []string{"select", "insert", "update", "delete"},
			},
			"existing_table_grants": false,
			"schemas":               []string{"public"},
		},
		"token_policy": map[string]any{
			"min_expires_in_minutes": 10,
			"max_expires_in_minutes": 120,
			"one_time_scope":         "仅 provisioning 一次性；feedback 不消耗 token",
		},
		"errors": map[string]any{
			"400": "请求格式或权限申请非法", "401": "缺少/非法/未知 token", "403": "token 已吊销",
			"409": "项目冲突或 preset 不可用", "410": "token 已过期或已使用", "429": "认证失败限流", "500": "服务端 provisioning 失败",
		},
		"security_notes": []string{
			"生产环境必须经 HTTPS 反向代理暴露；不要在不可信明文网络发送 token 或数据库密码。",
			"不要在 requester/reason/feedback 中提交密码、token、PEM 或其他秘密。",
		},
	})
}
