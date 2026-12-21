package router

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"sub2api-panel/internal/platform"
)

type pageWriteActionFixture struct {
	Pages map[string]struct {
		WriteActions map[string]struct {
			Action string   `json:"action"`
			Scope  string   `json:"scope"`
			Routes []string `json:"routes"`
		} `json:"write_actions"`
	} `json:"pages"`
}

type registeredRoute struct {
	pkg     string
	handler string
	actions map[string]bool
}

var platformActionConsts = map[string]string{
	"ActionSiteRead":       platform.ActionSiteRead,
	"ActionSiteWrite":      platform.ActionSiteWrite,
	"ActionSiteCreate":     platform.ActionSiteCreate,
	"ActionSiteDelete":     platform.ActionSiteDelete,
	"ActionGatePair":       platform.ActionGatePair,
	"ActionGateRevoke":     platform.ActionGateRevoke,
	"ActionUserRead":       platform.ActionUserRead,
	"ActionUserWrite":      platform.ActionUserWrite,
	"ActionPoolRead":       platform.ActionPoolRead,
	"ActionPoolWrite":      platform.ActionPoolWrite,
	"ActionBatchExecute":   platform.ActionBatchExecute,
	"ActionUpgradeExecute": platform.ActionUpgradeExecute,
	"ActionGrantManage":    platform.ActionGrantManage,
	"ActionCodeIssue":      platform.ActionCodeIssue,
	"ActionAuditRead":      platform.ActionAuditRead,
	"ActionOperatorManage": platform.ActionOperatorManage,
	"ActionSystemSettings": platform.ActionSystemSettings,
}

func TestPageWriteActionsMatchBackendRoutes(t *testing.T) {
	fixturePath := filepath.Join("..", "..", "platform", "testdata", "page_write_actions.json")
	raw, err := os.ReadFile(fixturePath)
	if err != nil {
		t.Fatalf("read %s: %v", fixturePath, err)
	}
	var fixture pageWriteActionFixture
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatalf("parse %s: %v", fixturePath, err)
	}
	if len(fixture.Pages) == 0 {
		t.Fatal("fixture has no pages")
	}

	routes := collectBackendRoutes(t, filepath.Join(".."))
	if len(routes) == 0 {
		t.Fatal("no backend routes discovered")
	}

	for pageID, page := range fixture.Pages {
		for key, spec := range page.WriteActions {
			if !slices.Contains(platform.AllActions, spec.Action) {
				t.Errorf("page=%s write_action=%s uses unknown action %q", pageID, key, spec.Action)
			}
			if spec.Scope != "site" && spec.Scope != "global" {
				t.Errorf("page=%s write_action=%s uses invalid scope %q", pageID, key, spec.Scope)
			}
			if len(spec.Routes) == 0 {
				t.Errorf("page=%s write_action=%s declares no routes", pageID, key)
			}
			for _, route := range spec.Routes {
				reg, ok := routes[route]
				if !ok {
					t.Errorf("page=%s write_action=%s route %q not found in internal/server route registrations", pageID, key, route)
					continue
				}
				if !reg.actions[spec.Action] {
					t.Errorf("page=%s write_action=%s route %q (handler %s.%s) checks actions %v, want %q",
						pageID, key, route, reg.pkg, reg.handler, sortedKeys(reg.actions), spec.Action)
				}
			}
		}
	}
}

func collectBackendRoutes(t *testing.T, serverRoot string) map[string]registeredRoute {
	t.Helper()
	pkgs := []string{"pool", "users", "billing", "observe", "system"}
	out := make(map[string]registeredRoute)
	fset := token.NewFileSet()

	for _, pkg := range pkgs {
		dir := filepath.Join(serverRoot, pkg)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("read dir %s: %v", dir, err)
		}
		consts := make(map[string]string)
		funcs := make(map[string]*ast.FuncDecl)
		var files []*ast.File

		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") || strings.HasSuffix(entry.Name(), "_test.go") {
				continue
			}
			file, err := parser.ParseFile(fset, filepath.Join(dir, entry.Name()), nil, 0)
			if err != nil {
				t.Fatalf("parse %s/%s: %v", pkg, entry.Name(), err)
			}
			files = append(files, file)
			for _, decl := range file.Decls {
				switch d := decl.(type) {
				case *ast.GenDecl:
					if d.Tok != token.CONST {
						continue
					}
					for _, spec := range d.Specs {
						vs, ok := spec.(*ast.ValueSpec)
						if !ok || len(vs.Names) != len(vs.Values) {
							continue
						}
						for i, name := range vs.Names {
							if val, ok := evalStringExpr(vs.Values[i], consts); ok {
								consts[name.Name] = val
							}
						}
					}
				case *ast.FuncDecl:
					if d.Body != nil {
						funcs[d.Name.Name] = d
					}
				}
			}
		}
		// Second pass resolves constants referencing constants declared later in file order.
		for _, file := range files {
			for _, decl := range file.Decls {
				d, ok := decl.(*ast.GenDecl)
				if !ok || d.Tok != token.CONST {
					continue
				}
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok || len(vs.Names) != len(vs.Values) {
						continue
					}
					for i, name := range vs.Names {
						if val, ok := evalStringExpr(vs.Values[i], consts); ok {
							consts[name.Name] = val
						}
					}
				}
			}
		}

		for _, file := range files {
			for _, decl := range file.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Body == nil {
					continue
				}
				locals := make(map[string]string)
				for k, v := range consts {
					locals[k] = v
				}
				ast.Inspect(fn.Body, func(n ast.Node) bool {
					if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 {
						if id, ok := assign.Lhs[0].(*ast.Ident); ok {
							if val, ok := evalStringExpr(assign.Rhs[0], locals); ok {
								locals[id.Name] = val
							}
						}
					}
					call, ok := n.(*ast.CallExpr)
					if !ok || len(call.Args) < 4 {
						return true
					}
					sel, ok := call.Fun.(*ast.SelectorExpr)
					if !ok || (sel.Sel.Name != "Route" && sel.Sel.Name != "RouteWithLimit" && sel.Sel.Name != "RouteAction") {
						return true
					}
					pattern, ok := evalStringExpr(call.Args[1], locals)
					if !ok {
						return true
					}
					handlerIdx := 3
					if sel.Sel.Name == "RouteWithLimit" {
						if len(call.Args) < 5 {
							return true
						}
						handlerIdx = 4
					}
					handlerName := extractHandlerName(call.Args[handlerIdx])
					actions := make(map[string]bool)
					if sel.Sel.Name == "RouteAction" {
						if act, ok := evalActionExpr(call.Args[2]); ok {
							actions[act] = true
						}
					}
					if handlerFn := funcs[handlerName]; handlerFn != nil {
						collectActionsFromFunc(handlerFn, funcs, actions, make(map[string]bool))
					}
					out[pattern] = registeredRoute{
						pkg:     pkg,
						handler: handlerName,
						actions: actions,
					}
					return true
				})
			}
		}
	}
	return out
}

func evalStringExpr(expr ast.Expr, env map[string]string) (string, bool) {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.STRING {
			return "", false
		}
		v, err := strconv.Unquote(e.Value)
		return v, err == nil
	case *ast.Ident:
		v, ok := env[e.Name]
		return v, ok
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		l, lok := evalStringExpr(e.X, env)
		r, rok := evalStringExpr(e.Y, env)
		if !lok || !rok {
			return "", false
		}
		return l + r, true
	}
	return "", false
}

func evalActionExpr(expr ast.Expr) (string, bool) {
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok && id.Name == "platform" {
			val, ok := platformActionConsts[sel.Sel.Name]
			return val, ok
		}
	}
	return "", false
}

func extractHandlerName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.Ident:
		return e.Name
	case *ast.CallExpr:
		if sel, ok := e.Fun.(*ast.SelectorExpr); ok {
			return sel.Sel.Name
		}
		if id, ok := e.Fun.(*ast.Ident); ok {
			return id.Name
		}
	}
	return ""
}

func collectActionsFromFunc(fn *ast.FuncDecl, funcs map[string]*ast.FuncDecl, out map[string]bool, seen map[string]bool) {
	if fn == nil || fn.Body == nil || seen[fn.Name.Name] {
		return
	}
	seen[fn.Name.Name] = true
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if expr, ok := n.(ast.Expr); ok {
			if act, ok := evalActionExpr(expr); ok {
				out[act] = true
			}
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		var calleeName string
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			calleeName = fun.Sel.Name
		case *ast.Ident:
			calleeName = fun.Name
		}
		if callee := funcs[calleeName]; callee != nil && isAuthHelperName(calleeName) {
			collectActionsFromFunc(callee, funcs, out, seen)
		}
		return true
	})
}

func isAuthHelperName(name string) bool {
	return strings.HasPrefix(name, "authorize") || strings.HasPrefix(name, "resolve")
}

func sortedKeys(m map[string]bool) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
