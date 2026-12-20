package platform

import (
	"bufio"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func parsePanelACLAllowlist(t *testing.T, aclPath string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(aclPath)
	if err != nil {
		t.Fatalf("read %s: %v", aclPath, err)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "user panel ") {
			continue
		}
		fields := strings.Fields(line)
		sawReset := false
		allowed := make(map[string]bool)
		for _, tok := range fields {
			switch {
			case tok == "-@all":
				sawReset = true
				clear(allowed)
			case strings.HasPrefix(tok, "+@"):
				t.Fatalf("panel ACL must not use broad category grant %q in %s", tok, aclPath)
			case strings.HasPrefix(tok, "+"):
				cmd := strings.ToLower(strings.TrimPrefix(tok, "+"))
				if cmd == "" {
					t.Fatalf("empty command grant in %s", aclPath)
				}
				allowed[cmd] = true
			}
		}
		if !sawReset {
			t.Fatalf("panel ACL line in %s must include -@all before explicit grants", aclPath)
		}
		return allowed
	}
	t.Fatalf("panel user line not found in %s", aclPath)
	return nil
}

// goRedisMethodCommands maps every *redis.Client method invoked by
// internal/platform/redis.go to the Redis ACL command(s) it requires.
// Any newly added client method missing from this map fails the test loudly.
var goRedisMethodCommands = map[string][]string{
	"Get":    {"get"},
	"Set":    {"set"},
	"SetNX":  {"set"},
	"SetXX":  {"set"},
	"GetDel": {"getdel"},
	"Del":    {"del"},
	"Ping":   {"ping"},
	"Close":  nil,
}

var luaRedisCallRE = regexp.MustCompile(`redis\.p?call\(\s*["']([^"']+)["']`)

func TestRedisACLAllowsAllCommands(t *testing.T) {
	aclPath := filepath.Join("..", "..", "deploy", "test-redis.acl")
	allowed := parsePanelACLAllowlist(t, aclPath)

	srcPath := "redis.go"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, srcPath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", srcPath, err)
	}

	required := make(map[string]string) // cmd -> origin description
	addReq := func(cmd, origin string) {
		cmd = strings.ToLower(strings.TrimSpace(cmd))
		if cmd == "" {
			return
		}
		if _, exists := required[cmd]; !exists {
			required[cmd] = origin
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok {
			return true
		}

		// Check r.client.<Method>(...) calls.
		if innerSel, ok := sel.X.(*ast.SelectorExpr); ok && innerSel.Sel.Name == "client" {
			method := sel.Sel.Name
			cmds, mapped := goRedisMethodCommands[method]
			if !mapped {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d: unmapped go-redis client method %q; add it to goRedisMethodCommands and verify deploy/test-redis.acl", pos.Filename, pos.Line, method)
				return true
			}
			for _, cmd := range cmds {
				addReq(cmd, fmt.Sprintf("r.client.%s", method))
			}
		}

		// Check redis.NewScript(...) string literals and script.Run(...).
		if pkgIdent, ok := sel.X.(*ast.Ident); ok && pkgIdent.Name == "redis" && sel.Sel.Name == "NewScript" {
			for _, arg := range call.Args {
				lit, ok := arg.(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					pos := fset.Position(arg.Pos())
					t.Errorf("%s:%d: redis.NewScript argument must be a string literal so ACL scan cannot be bypassed", pos.Filename, pos.Line)
					continue
				}
				script, uErr := strconv.Unquote(lit.Value)
				if uErr != nil {
					t.Fatalf("unquote script literal: %v", uErr)
				}
				matches := luaRedisCallRE.FindAllStringSubmatch(script, -1)
				if len(matches) == 0 {
					t.Errorf("%s: redis.NewScript contains no recognized redis.call commands", srcPath)
				}
				for _, m := range matches {
					addReq(m[1], "Lua script")
				}
			}
		}
		if sel.Sel.Name == "Run" {
			if ident, ok := sel.X.(*ast.Ident); ok && strings.HasSuffix(ident.Name, "Script") {
				addReq("eval", ident.Name+".Run")
				addReq("evalsha", ident.Name+".Run")
				addReq("script|load", ident.Name+".Run")
			}
		}
		return true
	})

	// Handshake commands used by go-redis client setup.
	addReq("hello", "go-redis handshake")
	addReq("client|setinfo", "go-redis handshake")

	if len(required) == 0 {
		t.Fatal("ACL scan extracted zero Redis commands from internal/platform/redis.go")
	}

	var missing []string
	for cmd, origin := range required {
		if !allowed[cmd] {
			missing = append(missing, fmt.Sprintf("%s (used by %s)", cmd, origin))
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Fatalf("deploy/test-redis.acl is missing commands required by internal/platform/redis.go:\n  - %s", strings.Join(missing, "\n  - "))
	}
}

func TestIncrWindowScriptInitializesTTLBeforeIncr(t *testing.T) {
	// Verify script initializes key with PX TTL atomically via SET ... NX before any INCR,
	// and self-heals keys with PTTL == -1 via PEXPIRE before incrementing.
	srcPath := "redis.go"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, srcPath, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", srcPath, err)
	}
	var script string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		for i, name := range spec.Names {
			if name.Name != "incrWindowScript" || i >= len(spec.Values) {
				continue
			}
			call, ok := spec.Values[i].(*ast.CallExpr)
			if !ok || len(call.Args) != 1 {
				continue
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if ok && lit.Kind == token.STRING {
				script, _ = strconv.Unquote(lit.Value)
			}
		}
		return true
	})
	if script == "" {
		t.Fatal("could not locate incrWindowScript literal in redis.go")
	}

	setIdx := strings.Index(script, `redis.call("SET", KEYS[1], 0, "PX", ARGV[1], "NX")`)
	firstIncrIdx := strings.Index(script, `redis.call("INCR", KEYS[1])`)
	pttlIdx := strings.Index(script, `redis.call("PTTL", KEYS[1]) == -1`)
	pexpireIdx := strings.Index(script, `redis.call("PEXPIRE", KEYS[1], ARGV[1])`)

	if setIdx < 0 {
		t.Fatalf("incrWindowScript must atomically initialize expiry with SET ... PX ... NX:\n%s", script)
	}
	if firstIncrIdx < 0 || firstIncrIdx < setIdx {
		t.Fatalf("incrWindowScript must not INCR before SET ... PX ... NX:\n%s", script)
	}
	if pttlIdx < 0 || pexpireIdx < 0 || pexpireIdx < pttlIdx {
		t.Fatalf("incrWindowScript must self-heal PTTL == -1 keys with PEXPIRE:\n%s", script)
	}
}

func TestRedisIncrWindowWireBehavior(t *testing.T) {
	// Minimal local RESP2 stub to verify IncrWindow prefixing, TTL clamping, and error propagation.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()

	type capturedCmd struct {
		args []string
	}
	var (
		mu       sync.Mutex
		captured []capturedCmd
		failEval bool
		wg       sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, aErr := ln.Accept()
			if aErr != nil {
				return
			}
			go func(c net.Conn) {
				defer func() { _ = c.Close() }()
				r := bufio.NewReader(c)
				for {
					header, rErr := r.ReadString('\n')
					if rErr != nil {
						return
					}
					header = strings.TrimSpace(header)
					if !strings.HasPrefix(header, "*") {
						return
					}
					nArgs, _ := strconv.Atoi(header[1:])
					args := make([]string, 0, nArgs)
					for i := 0; i < nArgs; i++ {
						lenLine, lErr := r.ReadString('\n')
						if lErr != nil {
							return
						}
						nBytes, _ := strconv.Atoi(strings.TrimSpace(lenLine)[1:])
						buf := make([]byte, nBytes+2)
						if _, bErr := io.ReadFull(r, buf); bErr != nil {
							return
						}
						args = append(args, string(buf[:nBytes]))
					}
					if len(args) == 0 {
						return
					}
					cmd := strings.ToUpper(args[0])
					mu.Lock()
					shouldFail := failEval
					if cmd == "EVALSHA" || cmd == "EVAL" {
						captured = append(captured, capturedCmd{args: args})
					}
					mu.Unlock()
					switch cmd {
					case "HELLO":
						_, _ = c.Write([]byte("-ERR unknown command 'HELLO'\r\n"))
					case "CLIENT", "PING":
						_, _ = c.Write([]byte("+PONG\r\n"))
					case "EVALSHA":
						if shouldFail {
							_, _ = c.Write([]byte("-NOPERM User panel has no permissions to run the 'pexpire' command\r\n"))
						} else {
							_, _ = c.Write([]byte(":1\r\n"))
						}
					default:
						_, _ = c.Write([]byte("+OK\r\n"))
					}
				}
			}(conn)
		}
	}()

	kv, err := OpenRedis(context.Background(), "redis://"+ln.Addr().String()+"/0")
	if err != nil {
		t.Fatalf("OpenRedis: %v", err)
	}
	defer func() { _ = kv.Close() }()
	rkv := kv.(*redisKV)

	// Window <= 0 defaults to 60000 ms; key gets RedisPrefix.
	got, err := rkv.IncrWindow(context.Background(), "rl:login:ip:abc", 0)
	if err != nil || got != 1 {
		t.Fatalf("IncrWindow(0): got=%d err=%v", got, err)
	}
	// Sub-millisecond positive window clamps to 1 ms.
	got, err = rkv.IncrWindow(context.Background(), "rl:login:ip:sub", 500*time.Microsecond)
	if err != nil || got != 1 {
		t.Fatalf("IncrWindow(500us): got=%d err=%v", got, err)
	}
	// Error from Redis (e.g. NOPERM) propagates loudly instead of failing open.
	mu.Lock()
	failEval = true
	mu.Unlock()
	if _, err := rkv.IncrWindow(context.Background(), "rl:login:ip:err", time.Minute); err == nil {
		t.Fatal("expected IncrWindow to propagate NOPERM error")
	}

	mu.Lock()
	defer mu.Unlock()
	if len(captured) != 3 {
		t.Fatalf("expected 3 EVALSHA calls, got %d", len(captured))
	}
	if len(captured[0].args) < 5 || captured[0].args[3] != RedisPrefix+"rl:login:ip:abc" || captured[0].args[4] != "60000" {
		t.Fatalf("unexpected first call args: %#v", captured[0].args)
	}
	if len(captured[1].args) < 5 || captured[1].args[3] != RedisPrefix+"rl:login:ip:sub" || captured[1].args[4] != "1" {
		t.Fatalf("unexpected second call args: %#v", captured[1].args)
	}
	_ = ln.Close()
	wg.Wait()
}
