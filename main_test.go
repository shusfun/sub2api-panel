package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/standalone/userproxy"
	"sub2api-panel/internal/testkit"
)

func TestBrowserFixture(t *testing.T) {
	testkit.RunBrowserFixture(t)
}

func TestOfficialCompatibility(t *testing.T) {
	testkit.RunOfficialCompatibility(t)
}

func TestArchGuard(t *testing.T) {
	// 1. 根目录只允许保留 4 个 Go 入口文件，禁止根部出现临时 -*.md 杂物文件
	allowedRootGo := map[string]bool{
		"main.go":          true,
		"embed_dev.go":     true,
		"embed_release.go": true,
		"main_test.go":     true,
	}
	rootEntries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range rootEntries {
		name := entry.Name()
		if entry.IsDir() {
			continue
		}
		if strings.HasSuffix(name, ".go") && !allowedRootGo[name] {
			t.Errorf("unexpected root Go file %q; root may only keep main.go, embed_dev.go, embed_release.go, main_test.go", name)
		}
		if strings.HasPrefix(name, "-") && strings.HasSuffix(name, ".md") {
			t.Errorf("unexpected root clutter file %q", name)
		}
	}

	// 2. 递归扫描 internal/**/*.go（跳过 *_test.go）校验分层、安全边界与单文件行数
	fset := token.NewFileSet()
	allowedSQLFiles := map[string]bool{
		"internal/platform/database.go":      true,
		"internal/platform/pgtest/pgtest.go": true, // test-only helper creating/dropping isolated temporary PostgreSQL schemas
	}
	// 敏感写二次验证统一入口守卫白名单（逐条注明原因）：
	allowedStepUpCalls := map[string]string{
		"internal/server/core/server.go":          "unified step-up entry point (RequireOptionalStepUp / VerifyOptionalOperatorStepUp)",
		"internal/server/system/settings_totp.go": "totpDisable strictly verifies TOTP after confirming op.TotpEnabled == true from DB",
	}
	allowedVerifyTOTPCalls := map[string]string{
		"internal/server/core/server.go":   "unified step-up entry point (RequireOptionalStepUp / VerifyOptionalOperatorStepUp)",
		"internal/server/auth/session.go":  "login and 2FA challenge verification flow before an operator session is issued",
	}
	viewTypeSuffix := regexp.MustCompile(`(View|Row|Summary|Response)$`)
	moneyFloatTags := map[string]bool{
		"balance":           true,
		"frozen_balance":    true,
		"total_recharged":   true,
		"amount":            true,
		"order_amount":      true,
		"pay_amount":        true,
		"rebate_amount":     true,
		"cost":              true,
		"total_cost":        true,
		"actual_cost":       true,
		"account_cost":      true,
		"today_actual_cost": true,
		"total_actual_cost": true,
		"today_cost":        true,
		"user_cost":         true,
		"quota":             true,
		"quota_used":        true,
	}
	// Explicit exemptions for out-of-scope non-user response structs still pending
	// micro-unit migration. User structs (AdminUserView, adminUserDetailView,
	// BalanceHistoryItemView, MaskedUserKeyView, KeyView, fleetapi.UserView) have ZERO exemptions.
	allowedFloatMoneyFields := map[string]string{
		"internal/center/sitecall/map_billing.go:AffiliateRebateView.order_amount":           "pending affiliate/billing micro-unit migration",
		"internal/center/sitecall/map_billing.go:AffiliateRebateView.pay_amount":             "pending affiliate/billing micro-unit migration",
		"internal/center/sitecall/map_billing.go:AffiliateRebateView.rebate_amount":          "pending affiliate/billing micro-unit migration",
		"internal/center/sitecall/map_billing.go:AffiliateTransferView.amount":               "pending affiliate/billing micro-unit migration",
		"internal/center/sitecall/map_billing.go:AffiliateWithdrawResultView.amount":         "pending affiliate/billing micro-unit migration",
		"internal/center/sitecall/map_billing.go:PaymentOrderView.amount":                    "pending payment micro-unit migration",
		"internal/center/sitecall/map_billing.go:PaymentOrderView.pay_amount":                "pending payment micro-unit migration",
		"internal/center/sitecall/map_observe.go:DashboardUserBreakdownItemView.cost":        "pending observe micro-unit migration",
		"internal/center/sitecall/map_observe.go:DashboardUserBreakdownItemView.actual_cost": "pending observe micro-unit migration",
		"internal/center/sitecall/map_observe.go:DashboardUserBreakdownItemView.account_cost": "pending observe micro-unit migration",
		"internal/center/sitecall/map_payment_admin.go:PaymentDailyStatView.amount":          "pending payment micro-unit migration",
		"internal/center/sitecall/map_payment_admin.go:PaymentMethodStatView.amount":         "pending payment micro-unit migration",
		"internal/center/sitecall/map_payment_admin.go:PaymentTopUserStatView.amount":        "pending payment micro-unit migration",
		"internal/center/sitecall/map_pool_accounts.go:PoolAccountBalanceView.balance":       "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_accounts.go:PoolAccountSummaryView.balance":       "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_accounts.go:PoolAccountStatsView.cost":            "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_accounts.go:PoolAccountStatsView.user_cost":       "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_accounts.go:PoolAccountStatsView.total_cost":      "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_accounts.go:PoolAccountView.balance":              "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_groups.go:PoolGroupKeyView.quota":                 "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_groups.go:PoolGroupKeyView.quota_used":            "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_groups.go:PoolGroupUsageView.today_cost":          "pending pool micro-unit migration",
		"internal/center/sitecall/map_pool_groups.go:PoolGroupUsageView.total_cost":          "pending pool micro-unit migration",
		"internal/server/core/balance_monitor.go:AccountBalanceView.balance":                 "pending core balance monitor micro-unit migration",
		"internal/server/observe/usage_filter.go:UsageView.actual_cost":                      "pending observe micro-unit migration",
		"internal/server/pool/account_types.go:AccountAdminView.today_cost":                  "pending pool micro-unit migration",
		"internal/server/pool/groups_crud.go:adminGroupKeyView.quota":                        "pending pool micro-unit migration",
		"internal/server/pool/groups_crud.go:adminGroupKeyView.quota_used":                   "pending pool micro-unit migration",
		"internal/server/pool/groups_crud.go:adminGroupKeyView.today_actual_cost":            "pending pool micro-unit migration",
		"internal/server/pool/groups_crud.go:adminGroupKeyView.total_actual_cost":            "pending pool micro-unit migration",
		"internal/server/pool/groups_stats.go:adminGroupStatsView.total_cost":                "pending pool micro-unit migration",
		"internal/server/pool/groups_types.go:adminGroupView.today_cost":                     "pending pool micro-unit migration",
		"internal/server/pool/groups_types.go:adminGroupView.total_cost":                     "pending pool micro-unit migration",
	}
	const maxLines = 600

	err = filepath.WalkDir("internal", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		lines := bytes.Count(raw, []byte{'\n'})
		if len(raw) > 0 && raw[len(raw)-1] != '\n' {
			lines++
		}
		if lines > maxLines {
			t.Errorf("%s has %d lines; non-test Go files must be <= %d lines", rel, lines, maxLines)
		}

		fileAST, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		inServer := strings.HasPrefix(rel, "internal/server/")
		inCenter := strings.HasPrefix(rel, "internal/center/")
		inPGTestPkg := strings.HasPrefix(rel, "internal/platform/pgtest/")
		inTestkitPkg := strings.HasPrefix(rel, "internal/testkit/")
		isProdCode := !inPGTestPkg && !inTestkitPkg
		for _, imp := range fileAST.Imports {
			pkg := strings.Trim(imp.Path.Value, `"`)
			if inServer && pkg == "sub2api-panel/internal/issuer" {
				t.Errorf("%s imports removed package internal/issuer", rel)
			}
			if isProdCode && (pkg == "sub2api-panel/internal/platform/pgtest" || pkg == "sub2api-panel/internal/testkit") {
				t.Errorf("%s imports test-only package %s", rel, pkg)
			}
			if pkg == "database/sql" && !allowedSQLFiles[rel] {
				t.Errorf("%s imports database/sql directly; all queries must go through Ent", rel)
			}
			if strings.Contains(strings.ToLower(pkg), "sqlite") {
				t.Errorf("%s imports forbidden sqlite package %s", rel, pkg)
			}
		}

		inStandalonePkg := strings.HasPrefix(rel, "internal/standalone/")
		inUserProxyPkg := strings.HasPrefix(rel, "internal/standalone/userproxy/")
		officialUserPrefixes := []string{
			"/api/v1/user/profile",
			"/api/v1/user/password",
			"/api/v1/keys",
			"/api/v1/usage",
			"/api/v1/redeem",
			"/api/v1/subscriptions",
			"/api/v1/groups/available",
			"/api/v1/announcements",
			"/api/v1/user/totp/setup",
			"/api/v1/user/totp/enable",
			"/api/v1/user/totp/disable",
			"/api/v1/channels/available",
			"/api/v1/model-plaza",
		}
		namedStructs := map[*ast.StructType]string{}
		ast.Inspect(fileAST, func(n ast.Node) bool {
			if ts, ok := n.(*ast.TypeSpec); ok {
				if st, ok := ts.Type.(*ast.StructType); ok {
					namedStructs[st] = ts.Name.Name
				}
			}
			return true
		})

		inCorePkg := strings.HasPrefix(rel, "internal/server/core/")
		inPlatformPkg := strings.HasPrefix(rel, "internal/platform/")
		ast.Inspect(fileAST, func(n ast.Node) bool {
			// 守卫生产代码不得读取或引用 PANEL_TEST_DATABASE_URL / PANEL_REQUIRE_DB_TESTS，且不得复活已移除的 PANEL_ISSUER_SECRET / PANEL_ISSUER_ADDR
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if val, uErr := strconv.Unquote(lit.Value); uErr == nil {
					if strings.Contains(val, "PANEL_ISSUER_SECRET") || strings.Contains(val, "PANEL_ISSUER_ADDR") {
						pos := fset.Position(lit.Pos())
						t.Errorf("%s:%d forbidden legacy env var %q; use PANEL_SECRET_KEY", rel, pos.Line, val)
					}
					if isProdCode && (strings.Contains(val, "PANEL_TEST_DATABASE_URL") || strings.Contains(val, "PANEL_REQUIRE_DB_TESTS")) {
						pos := fset.Position(lit.Pos())
						t.Errorf("%s:%d production code must not reference test database env var %q", rel, pos.Line, val)
					}
				}
			}
			if call, ok := n.(*ast.CallExpr); ok && !inPGTestPkg {
				if isTestDBEnvAccess(call) {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d must use pgtest.RequireURL instead of accessing PANEL_TEST_DATABASE_URL/PANEL_REQUIRE_DB_TESTS directly", rel, pos.Line)
				}
			}

			// 守卫 userproxy 路由表不含 /admin/；守卫 userproxy/official 包外不得拼接官方用户接口路径
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if val, uErr := strconv.Unquote(lit.Value); uErr == nil {
					if rel == "internal/standalone/userproxy/routes.go" && strings.Contains(strings.ToLower(val), "/admin/") && val != "/admin/" {
						pos := fset.Position(lit.Pos())
						t.Errorf("%s:%d userproxy route table must not reference /admin/ path %q", rel, pos.Line, val)
					}
					if !inUserProxyPkg && rel != "internal/standalone/official/client.go" && rel != "internal/standalone/session.go" && rel != "internal/server/core/server.go" {
						for _, p := range officialUserPrefixes {
							if strings.HasPrefix(val, p) {
								pos := fset.Position(lit.Pos())
								t.Errorf("%s:%d official user API path %q must live only in internal/standalone/userproxy", rel, pos.Line, val)
							}
						}
					}
				}
			}

			// 禁止已删除的旧主体作用域入口 UsageScope / DashboardScope 复活
			if fnDecl, ok := n.(*ast.FuncDecl); ok {
				switch fnDecl.Name.Name {
				case "UsageScope", "DashboardScope":
					pos := fset.Position(fnDecl.Pos())
					t.Errorf("%s:%d forbidden legacy function %s declared; use core.PrincipalRef / core.PrincipalScope", rel, pos.Line, fnDecl.Name.Name)
				case "NewUsageStreamHub", "NewOpsStreamHub":
					if fnDecl.Type.Params != nil && len(fnDecl.Type.Params.List) == 1 {
						if ft, ok := fnDecl.Type.Params.List[0].Type.(*ast.FuncType); ok && countFuncParams(ft) != 2 {
							pos := fset.Position(ft.Pos())
							t.Errorf("%s:%d %s builder must take (context.Context, string), not legacy 3-arg signature", rel, pos.Line, fnDecl.Name.Name)
						}
					}
				case "BuildUsageStreamSnapshot", "BuildOpsStreamSnapshot", "BuildAccountActivitySnapshot":
					if fnDecl.Type.Results != nil && len(fnDecl.Type.Results.List) == 1 {
						if ft, ok := fnDecl.Type.Results.List[0].Type.(*ast.FuncType); ok && countFuncParams(ft) != 2 {
							pos := fset.Position(ft.Pos())
							t.Errorf("%s:%d %s must return func(context.Context, string) ([]byte, error), not legacy 3-arg signature", rel, pos.Line, fnDecl.Name.Name)
						}
					}
				}
			}
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if sel.Sel.Name == "UsageScope" || sel.Sel.Name == "DashboardScope" {
					pos := fset.Position(sel.Sel.Pos())
					t.Errorf("%s:%d forbidden legacy symbol %s referenced; use core.PrincipalRef / core.PrincipalScope", rel, pos.Line, sel.Sel.Name)
				}
			}
			if id, ok := n.(*ast.Ident); ok {
				if id.Name == "UsageScope" || id.Name == "DashboardScope" {
					pos := fset.Position(id.Pos())
					t.Errorf("%s:%d forbidden legacy symbol %s referenced; use core.PrincipalRef / core.PrincipalScope", rel, pos.Line, id.Name)
				}
			}

			// 禁止业务代码绕过统一入口直接调用 .StepUp(...)、VerifyOperatorTOTP(...) 或 LoadOperatorPrincipal(...)
			if call, ok := n.(*ast.CallExpr); ok {
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					if fn.Sel.Name == "StepUp" {
						if _, allowed := allowedStepUpCalls[rel]; !allowed {
							pos := fset.Position(fn.Pos())
							t.Errorf("%s:%d direct .StepUp( call bypasses unified RequireOptionalStepUp entry", rel, pos.Line)
						}
					}
					if fn.Sel.Name == "VerifyOperatorTOTP" {
						if _, allowed := allowedVerifyTOTPCalls[rel]; !allowed {
							pos := fset.Position(fn.Pos())
							t.Errorf("%s:%d direct VerifyOperatorTOTP( call bypasses unified VerifyOptionalOperatorStepUp entry", rel, pos.Line)
						}
					}
					if fn.Sel.Name == "LoadOperatorPrincipal" && !inCorePkg && !inPlatformPkg {
						pos := fset.Position(fn.Pos())
						t.Errorf("%s:%d direct LoadOperatorPrincipal( call bypasses unified core.Server.ResolvePrincipal entry", rel, pos.Line)
					}
				case *ast.Ident:
					if fn.Name == "VerifyOperatorTOTP" {
						if _, allowed := allowedVerifyTOTPCalls[rel]; !allowed {
							pos := fset.Position(fn.Pos())
							t.Errorf("%s:%d direct VerifyOperatorTOTP( call bypasses unified VerifyOptionalOperatorStepUp entry", rel, pos.Line)
						}
					}
					if fn.Name == "LoadOperatorPrincipal" && !inCorePkg && !inPlatformPkg {
						pos := fset.Position(fn.Pos())
						t.Errorf("%s:%d direct LoadOperatorPrincipal( call bypasses unified core.Server.ResolvePrincipal entry", rel, pos.Line)
					}
				}
			}

			// 禁止 decodeBody[...] / DecodeBody[...] 面板输入结构体使用 totp_code 异名字段；
			// 禁止用户管理请求体使用 float64 金额字段。
			if call, ok := n.(*ast.CallExpr); ok {
				if idx, ok := call.Fun.(*ast.IndexExpr); ok && isDecodeBodyFunc(idx.X) {
					if st, ok := idx.Index.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							if field.Tag != nil && strings.Contains(field.Tag.Value, `"totp_code`) {
								pos := fset.Position(field.Pos())
								t.Errorf("%s:%d DecodeBody uses legacy totp_code tag; panel endpoints must use totp", rel, pos.Line)
							}
							if rel == "internal/server/users/users_crud.go" && field.Tag != nil {
								key := jsonTagKey(field.Tag.Value)
								if (moneyFloatTags[key] || strings.HasSuffix(key, "_micros")) && containsFloat64Type(field.Type) {
									pos := fset.Position(field.Pos())
									t.Errorf("%s:%d user request field %q must use int64 micros, not float64", rel, pos.Line, key)
								}
							}
						}
					}
				}
			}

			// 禁止官方用户令牌字段 (access_token / refresh_token) 或令牌类型进入响应结构体或会话/官方客户端包外
			if st, ok := n.(*ast.StructType); ok {
				typeName := namedStructs[st]
				isView := typeName != "" && viewTypeSuffix.MatchString(typeName)
				isBalanceCfg := rel == "internal/server/core/balance_monitor.go" && typeName == "BalanceConfig"
				// official_compat.go is a test-only harness decoding mock official login responses.
				isTestHarness := rel == "internal/testkit/official_compat.go"
				for _, field := range st.Fields.List {
					if field.Tag != nil {
						if key := jsonTagKey(field.Tag.Value); key == "access_token" || key == "refresh_token" {
							if isView {
								pos := fset.Position(field.Pos())
								t.Errorf("%s:%d response struct %s must not expose official token field %q", rel, pos.Line, typeName, key)
							} else if !inStandalonePkg && !isBalanceCfg && !isTestHarness {
								pos := fset.Position(field.Pos())
								t.Errorf("%s:%d struct %q exposes %q tag outside internal/standalone/", rel, pos.Line, typeName, key)
							}
						}
					}
					if isView && containsOfficialTokenType(field.Type) {
						pos := fset.Position(field.Pos())
						t.Errorf("%s:%d response struct %s must not embed official token type", rel, pos.Line, typeName)
					}
					if isView && (inServer || inCenter) && field.Tag != nil {
						key := jsonTagKey(field.Tag.Value)
						if (moneyFloatTags[key] || strings.HasSuffix(key, "_micros")) && containsFloat64Type(field.Type) {
							exemptKey := rel + ":" + typeName + "." + key
							if _, exempted := allowedFloatMoneyFields[exemptKey]; !exempted {
								pos := fset.Position(field.Pos())
								t.Errorf("%s:%d response struct %s field %q must not be float64; use int64 *_micros", rel, pos.Line, typeName, key)
							}
						}
					}
				}
			}

			// 禁止对外投影 View/Row/Summary/Response 结构体暴露裸 map[...]any
			if ts, ok := n.(*ast.TypeSpec); ok {
				if ts.Name.Name == "UsageStreamHub" || ts.Name.Name == "OpsStreamHub" {
					if st, ok := ts.Type.(*ast.StructType); ok {
						for _, field := range st.Fields.List {
							if len(field.Names) == 1 && field.Names[0].Name == "Build" {
								if ft, ok := field.Type.(*ast.FuncType); ok && countFuncParams(ft) != 2 {
									pos := fset.Position(field.Pos())
									t.Errorf("%s:%d %s.Build must take (context.Context, string), not legacy 3-arg signature", rel, pos.Line, ts.Name.Name)
								}
							}
						}
					}
				}
			}
			if ts, ok := n.(*ast.TypeSpec); ok && viewTypeSuffix.MatchString(ts.Name.Name) {
				if st, ok := ts.Type.(*ast.StructType); ok {
					for _, field := range st.Fields.List {
						if mt, ok := field.Type.(*ast.MapType); ok {
							if valIdent, ok := mt.Value.(*ast.Ident); ok && valIdent.Name == "any" {
								if rel == "internal/server/pool/account_data.go" && ts.Name.Name == "accountBundleRow" {
									// accountBundleRow 导出时已置空 map，保留官方导入包结构
									continue
								}
								pos := fset.Position(field.Pos())
								t.Errorf("%s:%d projection struct %s exposes untyped map[...]any", rel, pos.Line, ts.Name.Name)
							}
						}
					}
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// 2b. 扫描 internal/**/*_test.go：禁止绕过 pgtest.RequireURL 直接读取/写入测试数据库环境变量
	err = filepath.WalkDir("internal", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() || !strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		if strings.HasPrefix(rel, "internal/platform/pgtest/") {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		fileAST, err := parser.ParseFile(fset, path, raw, parser.ParseComments)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		inCorePkg := strings.HasPrefix(rel, "internal/server/core/")
		inPlatformPkg := strings.HasPrefix(rel, "internal/platform/")
		ast.Inspect(fileAST, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if val, uErr := strconv.Unquote(lit.Value); uErr == nil {
					if strings.Contains(val, "PANEL_ISSUER_SECRET") || strings.Contains(val, "PANEL_ISSUER_ADDR") {
						pos := fset.Position(lit.Pos())
						t.Errorf("%s:%d forbidden legacy env var %q in test; use PANEL_SECRET_KEY", rel, pos.Line, val)
					}
				}
			}
			if call, ok := n.(*ast.CallExpr); ok && isTestDBEnvAccess(call) {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d test must use pgtest.RequireURL / pgtest.IsolatedURL instead of accessing PANEL_TEST_DATABASE_URL/PANEL_REQUIRE_DB_TESTS directly", rel, pos.Line)
			}
			if call, ok := n.(*ast.CallExpr); ok && !inCorePkg && !inPlatformPkg {
				switch fn := call.Fun.(type) {
				case *ast.SelectorExpr:
					if fn.Sel.Name == "LoadOperatorPrincipal" {
						pos := fset.Position(fn.Pos())
						t.Errorf("%s:%d direct LoadOperatorPrincipal( call bypasses unified core.Server.ResolvePrincipal entry", rel, pos.Line)
					}
				case *ast.Ident:
					if fn.Name == "LoadOperatorPrincipal" {
						pos := fset.Position(fn.Pos())
						t.Errorf("%s:%d direct LoadOperatorPrincipal( call bypasses unified core.Server.ResolvePrincipal entry", rel, pos.Line)
					}
				}
			}
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if sel.Sel.Name == "UsageScope" || sel.Sel.Name == "DashboardScope" {
					pos := fset.Position(sel.Sel.Pos())
					t.Errorf("%s:%d forbidden legacy symbol %s referenced in test; use core.PrincipalRef / core.PrincipalScope", rel, pos.Line, sel.Sel.Name)
				}
			}
			if id, ok := n.(*ast.Ident); ok {
				if id.Name == "UsageScope" || id.Name == "DashboardScope" {
					pos := fset.Position(id.Pos())
					t.Errorf("%s:%d forbidden legacy symbol %s referenced in test; use core.PrincipalRef / core.PrincipalScope", rel, pos.Line, id.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// 3. 校验 ent/schema/*.go 均具备完整的 6 行数据模型说明头及有效 ADR 路径
	requiredHeaders := []string{
		"// 变更类型:",
		"// 权威来源:",
		"// 查询方式:",
		"// 保留期限:",
		"// 旧数据:",
		"// 关联决策:",
	}
	schemaEntries, err := os.ReadDir(filepath.Join("ent", "schema"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range schemaEntries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		full := filepath.Join("ent", "schema", entry.Name())
		raw, err := os.ReadFile(full)
		if err != nil {
			t.Fatal(err)
		}
		head := string(raw)
		if idx := strings.Index(head, "\npackage "); idx >= 0 {
			head = head[:idx]
		}
		for _, prefix := range requiredHeaders {
			if !strings.Contains(head, prefix) {
				t.Errorf("%s missing required schema header %q", full, prefix)
			}
		}
		for _, line := range strings.Split(head, "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "// 关联决策:"); ok {
				adr := strings.TrimSpace(rest)
				if _, statErr := os.Stat(filepath.FromSlash(adr)); statErr != nil {
					t.Errorf("%s references missing decision record %q", full, adr)
				}
			}
		}
	}

	// 4. 校验前端 web/src/app/route-tables.ts 声明的两套文档路由表均与 Go router 严格同步
	routeFile := filepath.Join("web", "src", "app", "route-tables.ts")
	routeBytes, err := os.ReadFile(routeFile)
	if err != nil {
		t.Fatal(err)
	}
	routeSrc := string(routeBytes)
	extractPaths := func(constName string) []string {
		re := regexp.MustCompile(`(?s)export const ` + regexp.QuoteMeta(constName) + `[^=]*=\s*\{(.*?)\};`)
		block := re.FindStringSubmatch(routeSrc)
		if len(block) < 2 {
			t.Fatalf("route table %q not found in %s", constName, routeFile)
		}
		pathLiteral := regexp.MustCompile(`:\s*"(/[^"]*)"`)
		matches := pathLiteral.FindAllStringSubmatch(block[1], -1)
		if len(matches) == 0 {
			t.Fatalf("no route literals found in %s (%s)", routeFile, constName)
		}
		out := make([]string, 0, len(matches))
		for _, m := range matches {
			out = append(out, m[1])
		}
		return out
	}

	centerPaths := append(extractPaths("CENTER_PUBLIC_PATHS"), extractPaths("CENTER_WORKSPACE_PATHS")...)
	for _, routePath := range centerPaths {
		if !router.IsCenterDocumentRoute(routePath) {
			t.Errorf("center frontend route %q in %s is not registered in router.IsCenterDocumentRoute", routePath, routeFile)
		}
		if !router.IsPanelDocumentRoute(routePath) {
			t.Errorf("center frontend route %q in %s is not registered in router.IsPanelDocumentRoute", routePath, routeFile)
		}
	}

	standalonePaths := append(extractPaths("STANDALONE_PUBLIC_PATHS"), extractPaths("STANDALONE_USER_PATHS")...)
	standalonePaths = append(standalonePaths, extractPaths("STANDALONE_ADMIN_PATHS")...)
	for _, routePath := range standalonePaths {
		if !router.IsStandaloneDocumentRoute(routePath) {
			t.Errorf("standalone frontend route %q in %s is not registered in router.IsStandaloneDocumentRoute", routePath, routeFile)
		}
	}

	for _, extra := range []string{
		"/_ui",
		"/admin/accounts/12",
		"/admin/groups/5",
		"/admin/proxies/3",
		"/admin/users/7",
		"/custom/status-board",
	} {
		if !router.IsCenterDocumentRoute(extra) {
			t.Errorf("expected center document route %q to be served by SPA fallback", extra)
		}
		if !router.IsStandaloneDocumentRoute(extra) {
			t.Errorf("expected standalone document route %q to be served by SPA fallback", extra)
		}
	}
	if !router.IsCenterDocumentRoute("/users/site-alpha/7") {
		t.Errorf("expected center document route /users/site-alpha/7 to be served by SPA fallback")
	}
	for _, invalidCenterUser := range []string{
		"/users/site-alpha/0",
		"/users/site-alpha/abc",
		"/users/site-alpha/7/extra",
		"/users/bad!key/7",
	} {
		if router.IsCenterDocumentRoute(invalidCenterUser) {
			t.Errorf("invalid center user route %q must not be served by router.IsCenterDocumentRoute", invalidCenterUser)
		}
	}
	if !router.IsStandaloneDocumentRoute("/legal/terms-of-service") {
		t.Errorf("expected standalone dynamic route /legal/terms-of-service to be served by SPA fallback")
	}
	for _, centerRemoved := range []string{
		"/channels/available",
		"/channels/monitor",
		"/admin/promo-codes",
		"/patrol",
		"/key-usage",
		"/model-plaza",
		"/oauth/mcp/authorize",
		"/mcp",
		"/purchase",
		"/payment/result",
		"/batch-image",
		"/keys",
		"/keys/9",
		"/announcements",
		"/affiliate",
	} {
		if router.IsCenterDocumentRoute(centerRemoved) {
			t.Errorf("removed legacy route %q must not be served by router.IsCenterDocumentRoute", centerRemoved)
		}
	}
	for _, standaloneRemoved := range []string{
		"/sites",
		"/sites/site-alpha",
		"/users",
		"/users/site-alpha/7",
		"/supply",
		"/supply/accounts",
		"/jobs",
		"/upgrade",
		"/system",
		"/admin/backups",
		"/admin/upstream-rules",
	} {
		if router.IsStandaloneDocumentRoute(standaloneRemoved) {
			t.Errorf("multi-site route %q must not be served by router.IsStandaloneDocumentRoute", standaloneRemoved)
		}
	}

	// 5. 校验 userproxy 显式路由表绝不包含 /admin/ 或 /api/v1/admin 路径
	for _, spec := range userproxy.BuildRouteTable() {
		lower := strings.ToLower(spec.OfficialPath)
		if strings.Contains(lower, "/admin/") || strings.HasPrefix(lower, "/api/v1/admin") || strings.HasSuffix(lower, "/admin") {
			t.Errorf("userproxy route %s %s targets forbidden admin path %q", spec.Method, spec.PanelPath, spec.OfficialPath)
		}
	}

	// 6. 禁止已移除的旧 issuer 进程配置与环境变量复活
	removedIssuerUnit := filepath.Join("deploy", "systemd", "sub2api-panel-issuer.service")
	if _, statErr := os.Stat(removedIssuerUnit); statErr == nil {
		t.Errorf("removed legacy systemd unit %s must not exist", removedIssuerUnit)
	}
	legacyTokens := []string{"PANEL_ISSUER_SECRET", "PANEL_ISSUER_ADDR", "panel_issuer", "sub2api-panel-issuer.service"}
	for _, docPath := range []string{
		"README.md",
		filepath.Join("deploy", "postgres-grants.sql"),
		filepath.Join("docs", "panel-release.md"),
		filepath.Join("docs", "postgres-roles.md"),
	} {
		raw, err := os.ReadFile(docPath)
		if err != nil {
			t.Errorf("read %s: %v", docPath, err)
			continue
		}
		text := string(raw)
		for _, tok := range legacyTokens {
			if strings.Contains(text, tok) {
				t.Errorf("%s must not reference removed legacy token %q", filepath.ToSlash(docPath), tok)
			}
		}
	}
}

func countFuncParams(ft *ast.FuncType) int {
	if ft == nil || ft.Params == nil {
		return 0
	}
	total := 0
	for _, field := range ft.Params.List {
		if len(field.Names) == 0 {
			total++
		} else {
			total += len(field.Names)
		}
	}
	return total
}

func isDecodeBodyFunc(expr ast.Expr) bool {
	switch fn := expr.(type) {
	case *ast.Ident:
		return fn.Name == "decodeBody" || fn.Name == "DecodeBody"
	case *ast.SelectorExpr:
		return fn.Sel.Name == "decodeBody" || fn.Sel.Name == "DecodeBody"
	default:
		return false
	}
}

func isTestDBEnvAccess(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return false
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	isEnvCall := (ident.Name == "os" && (sel.Sel.Name == "Getenv" || sel.Sel.Name == "LookupEnv" || sel.Sel.Name == "Setenv" || sel.Sel.Name == "Unsetenv")) ||
		(sel.Sel.Name == "Setenv")
	if !isEnvCall {
		return false
	}
	lit, ok := call.Args[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return false
	}
	val, err := strconv.Unquote(lit.Value)
	if err != nil {
		return false
	}
	return val == "PANEL_TEST_DATABASE_URL" || val == "PANEL_REQUIRE_DB_TESTS"
}

func jsonTagKey(rawTag string) string {
	unquoted, err := strconv.Unquote(rawTag)
	if err != nil {
		return ""
	}
	val := reflect.StructTag(unquoted).Get("json")
	if val == "" || val == "-" {
		return ""
	}
	key, _, _ := strings.Cut(val, ",")
	return key
}

func containsOfficialTokenType(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name == "TokenPair" || t.Name == "sealedOfficialTokens"
	case *ast.SelectorExpr:
		if pkg, ok := t.X.(*ast.Ident); ok {
			if pkg.Name == "official" && t.Sel.Name == "TokenPair" {
				return true
			}
			if pkg.Name == "standalone" && t.Sel.Name == "Tokens" {
				return true
			}
		}
	case *ast.StarExpr:
		return containsOfficialTokenType(t.X)
	case *ast.ArrayType:
		return containsOfficialTokenType(t.Elt)
	case *ast.MapType:
		return containsOfficialTokenType(t.Value)
	}
	return false
}

func containsFloat64Type(expr ast.Expr) bool {
	switch t := expr.(type) {
	case *ast.Ident:
		return t.Name == "float64"
	case *ast.StarExpr:
		return containsFloat64Type(t.X)
	case *ast.ArrayType:
		return containsFloat64Type(t.Elt)
	case *ast.MapType:
		return containsFloat64Type(t.Value)
	}
	return false
}
