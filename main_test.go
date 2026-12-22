package main

import (
	"bytes"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"sub2api-panel/ent/migrate"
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
		"internal/server/core/server.go":  "unified step-up entry point (RequireOptionalStepUp / VerifyOptionalOperatorStepUp)",
		"internal/server/auth/session.go": "login and 2FA challenge verification flow before an operator session is issued",
	}
	viewTypeSuffix := regexp.MustCompile(`(View|Row|Summary|Response)$`)
	moneyFloatTags := map[string]bool{
		"balance":                    true,
		"frozen_balance":             true,
		"total_recharged":            true,
		"balance_notify_threshold":   true,
		"amount":                     true,
		"order_amount":               true,
		"pay_amount":                 true,
		"refund_amount":              true,
		"rebate_amount":              true,
		"total_rebate":               true,
		"today_amount":               true,
		"total_amount":               true,
		"avg_amount":                 true,
		"min_amount":                 true,
		"max_amount":                 true,
		"daily_limit":                true,
		"bonus_amount":               true,
		"balance_deducted":           true,
		"price":                      true,
		"original_price":             true,
		"cost":                       true,
		"total_cost":                 true,
		"actual_cost":                true,
		"account_cost":               true,
		"input_cost":                 true,
		"output_cost":                true,
		"cache_creation_cost":        true,
		"cache_read_cost":            true,
		"today_actual_cost":          true,
		"total_actual_cost":          true,
		"today_cost":                 true,
		"user_cost":                  true,
		"quota":                      true,
		"quota_used":                 true,
		"daily_quota":                true,
		"total_quota":                true,
		"available_quota":            true,
		"history_quota":              true,
		"available_quota_after":      true,
		"window_cost_limit":          true,
		"window_cost_sticky_reserve": true,
		"deepseek_balance":           true,
		"kimi_balance":               true,
		"rate_limit_5h":              true,
		"rate_limit_1d":              true,
		"rate_limit_7d":              true,
		"usage_5h":                   true,
		"usage_1d":                   true,
		"usage_7d":                   true,
		"daily_usage_usd":            true,
		"weekly_usage_usd":           true,
		"monthly_usage_usd":          true,
		"daily_limit_usd":            true,
		"weekly_limit_usd":           true,
		"monthly_limit_usd":          true,
		"limit_usd":                  true,
		"used_usd":                   true,
		"remaining_usd":              true,
	}
	// All response money structs across server, center, and standalone now use
	// int64 *_micros fields. Per-token pricing rates (*_price) and multipliers/percentages
	// remain float64 and are intentionally outside moneyFloatTags.
	allowedFloatMoneyFields := map[string]string{}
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
		if !isCatalogFilterExemptPath(rel) {
			checkCatalogDeletedFilters(t, fset, rel, fileAST)
		}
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
					if isView && (inServer || inCenter || inStandalonePkg) && field.Tag != nil {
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
	// 7. 校验官方只读库授权脚本覆盖 official/schema 全部表且无任何写权限
	checkOfficialReadOnlyGrants(t, []string{
		filepath.Join("deploy", "official-grants-ro.sql"),
		filepath.Join("deploy", "dev-snapshot", "grants-ro.sql"),
	})
	// 8. 校验中心库授权脚本完整覆盖 ent/migrate.Tables（含表权限与序列清单）
	checkPanelGrants(t, filepath.Join("deploy", "postgres-grants.sql"))
	// 9. 校验仓库内全部 .go 文件（含 ent/、official/）已通过 go/format.Source 格式化（不依赖外部 gofmt）
	checkGoFormat(t)
}

func checkGoFormat(t *testing.T) {
	t.Helper()
	var unformatted []string
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			name := d.Name()
			if name != "." && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor" || name == "dist" || name == "web") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		formatted, err := format.Source(raw)
		if err != nil {
			t.Errorf("go/format.Source failed for %s: %v", rel, err)
			return nil
		}
		if !bytes.Equal(raw, formatted) {
			unformatted = append(unformatted, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk Go files for format check: %v", err)
	}
	if len(unformatted) > 0 {
		t.Errorf("%d Go file(s) not gofmt-formatted (run gofmt -w):\n%s", len(unformatted), strings.Join(unformatted, "\n"))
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

func officialSchemaTables(t *testing.T) []string {
	t.Helper()
	schemaDir := filepath.Join("official", "schema")
	entries, err := os.ReadDir(schemaDir)
	if err != nil {
		t.Fatalf("read %s dir: %v", schemaDir, err)
	}
	fset := token.NewFileSet()
	seen := make(map[string]struct{})
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
			continue
		}
		path := filepath.Join(schemaDir, entry.Name())
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			cl, ok := n.(*ast.CompositeLit)
			if !ok {
				return true
			}
			sel, ok := cl.Type.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Annotation" {
				return true
			}
			pkgIdent, ok := sel.X.(*ast.Ident)
			if !ok || pkgIdent.Name != "entsql" {
				return true
			}
			for _, elt := range cl.Elts {
				kv, ok := elt.(*ast.KeyValueExpr)
				if !ok {
					continue
				}
				key, ok := kv.Key.(*ast.Ident)
				if !ok || key.Name != "Table" {
					continue
				}
				lit, ok := kv.Value.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				table, err := strconv.Unquote(lit.Value)
				if err != nil || table == "" {
					t.Fatalf("invalid Table annotation in %s: %s", path, lit.Value)
				}
				seen[table] = struct{}{}
			}
			return true
		})
	}
	if len(seen) == 0 {
		t.Fatal("discovered zero tables in official/schema")
	}
	tables := make([]string, 0, len(seen))
	for table := range seen {
		tables = append(tables, table)
	}
	sort.Strings(tables)
	return tables
}

var (
	roGrantStmtRe   = regexp.MustCompile(`(?is)\bGRANT\s+([^;]+?)\s+ON\s+(?:TABLE\s+)?([^;]+?)\s+TO\b`)
	roLineCommentRe = regexp.MustCompile(`(?m)--[^\n]*`)
	roBlockCommRe   = regexp.MustCompile(`(?s)/\*.*?\*/`)
	roWritePrivRe   = regexp.MustCompile(`(?i)\b(INSERT|UPDATE|DELETE|TRUNCATE|REFERENCES|TRIGGER|ALL|CREATE|TEMP|TEMPORARY|MAINTAIN)\b`)
	roTableNameRe   = regexp.MustCompile(`(?i)(?:public\.)?([a-z_][a-z0-9_]*)`)
)

func checkOfficialReadOnlyGrants(t *testing.T, grantFiles []string) {
	t.Helper()
	want := officialSchemaTables(t)
	wantSet := make(map[string]bool, len(want))
	for _, tbl := range want {
		wantSet[tbl] = true
	}

	for _, relPath := range grantFiles {
		t.Run(filepath.ToSlash(relPath), func(t *testing.T) {
			raw, err := os.ReadFile(relPath)
			if err != nil {
				t.Fatalf("read %s: %v", relPath, err)
			}
			stripped := roBlockCommRe.ReplaceAllString(roLineCommentRe.ReplaceAllString(string(raw), ""), "")
			matches := roGrantStmtRe.FindAllStringSubmatch(stripped, -1)
			if len(matches) == 0 {
				t.Fatalf("%s contains no GRANT statements", relPath)
			}

			grantedSelect := make(map[string]bool)
			for _, m := range matches {
				privs := strings.TrimSpace(m[1])
				target := strings.TrimSpace(m[2])
				if roWritePrivRe.MatchString(privs) {
					t.Fatalf("%s grants forbidden non-read-only privilege(s) %q on %q", relPath, privs, target)
				}
				upperTarget := strings.ToUpper(target)
				if strings.HasPrefix(upperTarget, "SCHEMA ") {
					if !strings.EqualFold(privs, "USAGE") {
						t.Fatalf("%s grants unexpected schema privilege %q on %q (only USAGE allowed)", relPath, privs, target)
					}
					continue
				}
				if !strings.EqualFold(privs, "SELECT") {
					t.Fatalf("%s grants unexpected table privilege %q on %q (only SELECT allowed)", relPath, privs, target)
				}
				for _, tm := range roTableNameRe.FindAllStringSubmatch(target, -1) {
					tbl := strings.ToLower(tm[1])
					if tbl == "" {
						continue
					}
					if !wantSet[tbl] {
						t.Fatalf("%s grants SELECT on table %q which is not mapped in official/schema", relPath, tbl)
					}
					grantedSelect[tbl] = true
				}
			}

			for _, tbl := range want {
				if !grantedSelect[tbl] {
					t.Errorf("%s is missing GRANT SELECT on official/schema table %q", relPath, tbl)
				}
			}
		})
	}
}

func TestOfficialReadOnlyGrantsCoverAllSchemaTables(t *testing.T) {
	checkOfficialReadOnlyGrants(t, []string{
		filepath.Join("deploy", "official-grants-ro.sql"),
		filepath.Join("deploy", "dev-snapshot", "grants-ro.sql"),
	})
}

var (
	panelTableGrantStmtRe = regexp.MustCompile(`(?is)\bGRANT\s+SELECT,\s*INSERT,\s*UPDATE,\s*DELETE\s+ON\s+TABLE\s+([^;]+?)\s+TO\s+panel_serve\b`)
	panelOwnedArrayRe     = regexp.MustCompile(`(?is)\bWITH\s+owned\s*\(\s*table_name\s*,\s*runtime_role\s*\)\s+AS\s*\(\s*SELECT\s+unnest\s*\(\s*ARRAY\s*\[(.*?)\]\s*\)\s*,\s*'panel_serve'\s*\)`)
	panelQuotedNameRe     = regexp.MustCompile(`'([a-z_][a-z0-9_]*)'`)
	panelUsageSchemaRe    = regexp.MustCompile(`(?is)\bGRANT\s+USAGE\s+ON\s+SCHEMA\s+public\s+TO\s+panel_serve\s*;`)
	panelSequenceGrantRe  = regexp.MustCompile(`(?is)GRANT\s+USAGE,\s*SELECT\s+ON\s+SEQUENCE\s+%s\s+TO\s+%I;`)
)

func checkPanelTableSet(t *testing.T, label, file string, got []string, wantSet map[string]bool, wantSorted []string) {
	t.Helper()
	seen := make(map[string]bool, len(got))
	for _, tbl := range got {
		if seen[tbl] {
			t.Errorf("%s %s lists duplicate table %q", file, label, tbl)
		}
		seen[tbl] = true
		if !wantSet[tbl] {
			t.Errorf("%s %s references unknown table %q not in ent/migrate.Tables", file, label, tbl)
		}
	}
	for _, tbl := range wantSorted {
		if !seen[tbl] {
			t.Errorf("%s %s is missing ent/migrate.Tables table %q", file, label, tbl)
		}
	}
}

func checkPanelGrants(t *testing.T, relPath string) {
	t.Helper()
	raw, err := os.ReadFile(relPath)
	if err != nil {
		t.Fatalf("read %s: %v", relPath, err)
	}
	stripped := roBlockCommRe.ReplaceAllString(roLineCommentRe.ReplaceAllString(string(raw), ""), "")
	if !panelUsageSchemaRe.MatchString(stripped) {
		t.Errorf("%s is missing GRANT USAGE ON SCHEMA public TO panel_serve;", filepath.ToSlash(relPath))
	}
	if !panelSequenceGrantRe.MatchString(stripped) {
		t.Errorf("%s is missing sequence GRANT format statement for panel_serve", filepath.ToSlash(relPath))
	}

	wantSet := make(map[string]bool, len(migrate.Tables))
	wantSorted := make([]string, 0, len(migrate.Tables))
	for _, tbl := range migrate.Tables {
		name := strings.ToLower(tbl.Name)
		if name == "" {
			continue
		}
		if !wantSet[name] {
			wantSet[name] = true
			wantSorted = append(wantSorted, name)
		}
	}
	sort.Strings(wantSorted)
	if len(wantSorted) == 0 {
		t.Fatal("ent/migrate.Tables is empty")
	}

	tableMatches := panelTableGrantStmtRe.FindAllStringSubmatch(stripped, -1)
	if len(tableMatches) == 0 {
		t.Fatalf("%s contains no GRANT SELECT, INSERT, UPDATE, DELETE ON TABLE ... TO panel_serve statement", relPath)
	}
	var grantedTables []string
	for _, m := range tableMatches {
		for _, tm := range roTableNameRe.FindAllStringSubmatch(m[1], -1) {
			grantedTables = append(grantedTables, strings.ToLower(tm[1]))
		}
	}
	checkPanelTableSet(t, "table GRANT list", filepath.ToSlash(relPath), grantedTables, wantSet, wantSorted)

	ownedMatches := panelOwnedArrayRe.FindAllStringSubmatch(stripped, -1)
	if len(ownedMatches) == 0 {
		t.Fatalf("%s contains no WITH owned(table_name, runtime_role) AS (SELECT unnest(ARRAY[...]), 'panel_serve') block", relPath)
	}
	var ownedTables []string
	for _, m := range ownedMatches {
		for _, qm := range panelQuotedNameRe.FindAllStringSubmatch(m[1], -1) {
			ownedTables = append(ownedTables, strings.ToLower(qm[1]))
		}
	}
	checkPanelTableSet(t, "owned sequence list", filepath.ToSlash(relPath), ownedTables, wantSet, wantSorted)
}

func cliAcceptedSubcommands(t *testing.T) (topLevel map[string]bool, updateCmds map[string]bool) {
	t.Helper()
	topLevel = make(map[string]bool)
	updateCmds = make(map[string]bool)
	fset := token.NewFileSet()

	cliFile, err := parser.ParseFile(fset, filepath.Join("internal", "cli", "cli.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse internal/cli/cli.go: %v", err)
	}
	ast.Inspect(cliFile, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "handleSubcommand" || fn.Body == nil {
			return true
		}
		ast.Inspect(fn.Body, func(sn ast.Node) bool {
			sw, ok := sn.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			for _, stmt := range sw.Body.List {
				cc, ok := stmt.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, expr := range cc.List {
					if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						val, err := strconv.Unquote(lit.Value)
						if err == nil && val != "" {
							topLevel[val] = true
						}
					}
				}
			}
			return true
		})
		return false
	})
	if len(topLevel) == 0 {
		t.Fatal("failed to extract accepted subcommands from internal/cli/cli.go")
	}

	updFile, err := parser.ParseFile(fset, filepath.Join("internal", "cli", "update.go"), nil, 0)
	if err != nil {
		t.Fatalf("parse internal/cli/update.go: %v", err)
	}
	ast.Inspect(updFile, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Name.Name != "UpdateCLI" || fn.Body == nil {
			return true
		}
		ast.Inspect(fn.Body, func(sn ast.Node) bool {
			sw, ok := sn.(*ast.SwitchStmt)
			if !ok {
				return true
			}
			for _, stmt := range sw.Body.List {
				cc, ok := stmt.(*ast.CaseClause)
				if !ok {
					continue
				}
				for _, expr := range cc.List {
					if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
						val, err := strconv.Unquote(lit.Value)
						if err == nil && val != "" {
							updateCmds[val] = true
						}
					}
				}
			}
			return true
		})
		return false
	})
	if len(updateCmds) == 0 {
		t.Fatal("failed to extract accepted update subcommands from internal/cli/update.go")
	}
	return topLevel, updateCmds
}

func TestSystemdUnitsMatchCLIAndDocs(t *testing.T) {
	topLevel, updateCmds := cliAcceptedSubcommands(t)
	units, err := filepath.Glob(filepath.Join("deploy", "systemd", "*.service"))
	if err != nil {
		t.Fatalf("glob systemd units: %v", err)
	}
	if len(units) == 0 {
		t.Fatal("no systemd unit files found in deploy/systemd/*.service")
	}
	sort.Strings(units)

	matched := 0
	usesPanelRole := false
	for _, unitPath := range units {
		raw, err := os.ReadFile(unitPath)
		if err != nil {
			t.Fatalf("read %s: %v", unitPath, err)
		}
		for i, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "ExecStart=") {
				continue
			}
			cmdLine := strings.TrimSpace(strings.TrimPrefix(trimmed, "ExecStart="))
			cmdLine = strings.TrimLeft(cmdLine, "-@!+:")
			fields := strings.Fields(cmdLine)
			if len(fields) == 0 {
				continue
			}
			bin := strings.Trim(fields[0], `"`)
			if filepath.Base(bin) != "sub2api-panel" {
				continue
			}
			matched++
			rel := filepath.ToSlash(unitPath)
			if len(fields) < 2 {
				t.Errorf("%s:%d ExecStart invokes sub2api-panel without a subcommand", rel, i+1)
				continue
			}
			sub := fields[1]
			if sub == "${PANEL_ROLE}" {
				usesPanelRole = true
				continue
			}
			if sub == "update" {
				if len(fields) < 3 || !updateCmds[fields[2]] {
					t.Errorf("%s:%d ExecStart invokes unsupported update subcommand %q", rel, i+1, strings.Join(fields[1:], " "))
				}
				continue
			}
			if !topLevel[sub] {
				t.Errorf("%s:%d ExecStart invokes unsupported subcommand %q (accepted by CLI: %v)", rel, i+1, sub, sortedKeys(topLevel))
			}
		}
	}
	if matched == 0 {
		t.Fatal("no systemd ExecStart entries invoke sub2api-panel")
	}
	if usesPanelRole {
		for _, docPath := range []string{"README.md", filepath.Join("docs", "panel-release.md")} {
			raw, err := os.ReadFile(docPath)
			if err != nil {
				t.Fatalf("read %s: %v", docPath, err)
			}
			documented := false
			for _, line := range strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n") {
				if strings.Contains(line, "PANEL_ROLE") &&
					strings.Contains(line, "standalone") &&
					strings.Contains(line, "center") {
					documented = true
					break
				}
			}
			if !documented {
				t.Errorf("%s must document PANEL_ROLE with allowed values (standalone / center) on the same line", filepath.ToSlash(docPath))
			}
		}
	}
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var catalogEntityFilters = map[string]struct {
	pkg  string
	pred string
	arg  string
}{
	"SiteAPIKey":  {pkg: "siteapikey", pred: "StatusNEQ", arg: `"deleted"`},
	"SiteGroup":   {pkg: "sitegroup", pred: "StatusNEQ", arg: `"deleted"`},
	"SiteAccount": {pkg: "siteaccount", pred: "StatusNEQ", arg: `"deleted"`},
	"SiteUser":    {pkg: "siteuser", pred: "DeletedEQ", arg: "false"},
}

func isCatalogFilterExemptPath(rel string) bool {
	if strings.HasSuffix(rel, "_test.go") {
		return true
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "fleetstore" || p == "ingest" || p == "testkit" {
			return true
		}
	}
	return false
}

func hasCatalogHistoryMarker(fset *token.FileSet, fileAST *ast.File, fn *ast.FuncDecl, callLine int) bool {
	if fn != nil && fn.Doc != nil && strings.Contains(fn.Doc.Text(), "catalog:history") {
		return true
	}
	for _, cg := range fileAST.Comments {
		for _, c := range cg.List {
			if !strings.Contains(c.Text, "catalog:history") {
				continue
			}
			line := fset.Position(c.Pos()).Line
			if line <= callLine && callLine-line <= 4 {
				return true
			}
		}
	}
	return false
}

func nodeHasCatalogFilter(n ast.Node, pkg, pred, arg string) bool {
	found := false
	ast.Inspect(n, func(cur ast.Node) bool {
		if found {
			return false
		}
		call, ok := cur.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || sel.Sel.Name != pred {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok || id.Name != pkg {
			return true
		}
		switch a := call.Args[0].(type) {
		case *ast.BasicLit:
			if a.Value == arg {
				found = true
			}
		case *ast.Ident:
			if a.Name == arg {
				found = true
			}
		}
		return !found
	})
	return found
}

func exprReferencesIdent(expr ast.Expr, name string) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == name {
			found = true
			return false
		}
		return true
	})
	return found
}

func checkCatalogDeletedFilters(t *testing.T, fset *token.FileSet, rel string, fileAST *ast.File) {
	t.Helper()
	ast.Inspect(fileAST, func(n ast.Node) bool {
		fn, ok := n.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			return true
		}
		// Inspect every statement in the function, tracking its immediate enclosing AssignStmt/ExprStmt.
		ast.Inspect(fn.Body, func(sn ast.Node) bool {
			var stmtNode ast.Node
			var assignedVar string
			switch s := sn.(type) {
			case *ast.AssignStmt:
				stmtNode = s
				if len(s.Lhs) >= 1 && len(s.Rhs) == 1 {
					if id, ok := s.Lhs[0].(*ast.Ident); ok && id.Name != "_" {
						assignedVar = id.Name
					}
				}
			case *ast.ExprStmt:
				stmtNode = s
			case *ast.ReturnStmt:
				stmtNode = s
			default:
				return true
			}
			// Only inspect direct catalog .Query() calls belonging to this statement (not nested closures' statements).
			ast.Inspect(stmtNode, func(cn ast.Node) bool {
				if cn != stmtNode {
					if _, isStmt := cn.(ast.Stmt); isStmt {
						return false
					}
				}
				call, ok := cn.(*ast.CallExpr)
				if !ok || len(call.Args) != 0 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Query" {
					return true
				}
				entitySel, ok := sel.X.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				rule, isCatalog := catalogEntityFilters[entitySel.Sel.Name]
				if !isCatalog {
					return true
				}
				callLine := fset.Position(call.Pos()).Line
				if hasCatalogHistoryMarker(fset, fileAST, fn, callLine) {
					return true
				}
				if nodeHasCatalogFilter(stmtNode, rule.pkg, rule.pred, rule.arg) {
					return true
				}
				if assignedVar != "" {
					matched := false
					ast.Inspect(fn.Body, func(bn ast.Node) bool {
						if matched {
							return false
						}
						as, ok := bn.(*ast.AssignStmt)
						if !ok || as == stmtNode || len(as.Rhs) != 1 {
							return true
						}
						if exprReferencesIdent(as.Rhs[0], assignedVar) && nodeHasCatalogFilter(as.Rhs[0], rule.pkg, rule.pred, rule.arg) {
							matched = true
							return false
						}
						return true
					})
					if matched {
						return true
					}
				}
				t.Errorf("%s:%d %s.Query() must explicitly filter %s.%s(%s) or carry // catalog:history", rel, callLine, entitySel.Sel.Name, rule.pkg, rule.pred, rule.arg)
				return true
			})
			return true
		})
		return true
	})
}
