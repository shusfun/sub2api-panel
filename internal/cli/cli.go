package cli

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"sub2api-panel/internal/center/fleetstore"
	"sub2api-panel/internal/center/gatehub"
	"sub2api-panel/internal/center/ingest"
	"sub2api-panel/internal/fleetproto"
	"sub2api-panel/internal/gate"
	"sub2api-panel/internal/panelupdate"
	"sub2api-panel/internal/platform"
	"sub2api-panel/internal/server/billing"
	"sub2api-panel/internal/server/core"
	"sub2api-panel/internal/server/router"
	"sub2api-panel/internal/server/system"
	"sub2api-panel/internal/standalone"
	"sub2api-panel/internal/standalone/official"
)

const cliHelp = `Sub2API 管理面板

用法：sub2api-panel <命令>

  center            启动中控台
  gate              启动站点 Gate 代理
  standalone        同机启动中控台与本机 Gate（自动配对）
  migrate           执行 PostgreSQL 迁移
  --version         显示版本和构建信息
  update check      核对下载后的候选二进制
  update install    安装已经校验的候选二进制
  update rollback   恢复上次安装前的二进制
  update executor   运行 systemd 更新执行器

使用 update <命令> --help 查看参数。
`

func required(name string) string {
	value := os.Getenv(name)
	if value == "" {
		slog.Error("missing configuration", "name", name)
		os.Exit(2)
	}
	return value
}

func databaseURL() string {
	return strings.TrimSpace(required("PANEL_DATABASE_URL"))
}

func isAllowedStandaloneOrigin(origin string) bool {
	if platform.CheckOrigin(origin, true) {
		return true
	}
	if !platform.CheckOrigin(origin, false) {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost"
}

func validateRoleOrigins(cmd, origin, officialRaw string) (core.DeployRole, string, error) {
	if cmd == "standalone" {
		if !isAllowedStandaloneOrigin(origin) {
			return "", "", fmt.Errorf("HTTPS PANEL_ORIGIN (or loopback HTTP for local preview) is required")
		}
		cleanOfficial, err := gate.ValidateLocalOfficialURL(officialRaw)
		if err != nil {
			return "", "", fmt.Errorf("loopback PANEL_OFFICIAL_ORIGIN is required")
		}
		return core.DeployRoleStandalone, cleanOfficial, nil
	}
	if !platform.CheckOrigin(origin, true) || !platform.CheckOrigin(officialRaw, true) || origin == officialRaw {
		return "", "", fmt.Errorf("distinct HTTPS origins are required")
	}
	return core.DeployRoleCenter, officialRaw, nil
}

func loopback(name string) string {
	addr := required(name)
	host, _, err := net.SplitHostPort(addr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		slog.Error("loopback address required", "name", name)
		os.Exit(2)
	}
	return addr
}

func handleSubcommand(args []string, version, commit string) (handled bool, code int) {
	if len(args) == 1 {
		switch args[0] {
		case "center", "gate", "standalone", "migrate":
			return false, 0
		case "--version", "version":
			fmt.Printf("sub2api-panel %s (%s, %s/%s)\n", version, commit, runtime.GOOS, runtime.GOARCH)
			return true, 0
		case "--help", "-h", "help":
			fmt.Print(cliHelp)
			return true, 0
		}
	}
	if len(args) > 0 && args[0] == "update" {
		if err := UpdateCLI(args[1:], version); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return true, 1
		}
		return true, 0
	}
	fmt.Fprint(os.Stderr, cliHelp)
	return true, 2
}

func Run(args []string, version, commit string, frontendDist func(string) (fs.FS, error)) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
	platform.SetBuildCommit(commit)
	system.SetBuildVersion(version)

	if handled, code := handleSubcommand(args, version, commit); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}
	cmd := args[0]
	if cmd == "migrate" {
		if err := platform.MigrateDatabase(context.Background(), databaseURL()); err != nil {
			slog.Error("database migration failed", "error", err)
			os.Exit(2)
		}
		return
	}
	ctx, stopSignal := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stopSignal()
	if cmd == "gate" {
		runGateRole(ctx, version)
		return
	}
	secret := required("PANEL_SECRET_KEY")
	if len(secret) < 32 {
		slog.Error("invalid PANEL_SECRET_KEY")
		os.Exit(2)
	}
	db, err := platform.OpenDatabase(context.Background(), databaseURL())
	if err != nil {
		slog.Error("cannot open PostgreSQL database", "error", err)
		os.Exit(2)
	}
	defer db.Close()
	upstreamURL, configured, err := platform.RuntimeUpstream(context.Background(), db, os.Getenv("PANEL_UPSTREAM"))
	if err != nil {
		slog.Error("invalid runtime upstream", "error", err)
		os.Exit(2)
	}
	up := platform.NewClient(upstreamURL)
	var address string
	var handler http.Handler
	var onReady func(string)
	location, err := core.LoadUsageLocation(os.Getenv("PANEL_USAGE_TIMEZONE"))
	if err != nil {
		slog.Error("invalid PANEL_USAGE_TIMEZONE")
		os.Exit(2)
	}
	address = loopback("PANEL_ADDR")
	origin, officialRaw := required("PANEL_ORIGIN"), required("PANEL_OFFICIAL_ORIGIN")
	role, officialURL, err := validateRoleOrigins(cmd, origin, officialRaw)
	if err != nil {
		slog.Error(err.Error())
		os.Exit(2)
	}
	dist, err := frontendDist(os.Getenv("PANEL_WEB_DIST"))
	if err != nil {
		slog.Error("frontend assets unavailable", "error", err)
		os.Exit(2)
	}
	var kv platform.KV
	if rawRedis := strings.TrimSpace(os.Getenv("PANEL_REDIS_URL")); rawRedis != "" {
		kv, err = platform.OpenRedis(context.Background(), rawRedis)
		if err != nil {
			slog.Error("cannot connect to Redis", "error", err)
			os.Exit(2)
		}
		defer kv.Close()
	}
	sessionSecret := strings.TrimSpace(os.Getenv("PANEL_SESSION_SECRET"))
	if sessionSecret != "" && len(sessionSecret) < 32 {
		slog.Error("invalid session secret")
		os.Exit(2)
	}
	if sessionSecret == "" {
		sessionSecret = secret
	}
	dataDir := os.Getenv("PANEL_DATA_DIR")
	app := &core.Server{
		Role:          role,
		Origin:        origin,
		Official:      officialURL,
		Upstream:      up,
		PanelUpdater:  panelupdate.NewClient(os.Getenv("PANEL_UPDATE_SOCKET")),
		Secret:        secret,
		Sessions:      platform.NewSessionsWithStores(db, kv, sessionSecret),
		KV:            kv,
		UsageLocation: location,
		Database:      db,
		DataDir:       dataDir,
		Setup:         !configured && role != core.DeployRoleStandalone,
	}
	if role == core.DeployRoleStandalone {
		officialClient, clientErr := official.NewClient(officialURL)
		if clientErr != nil {
			slog.Error("invalid local official client configuration", "error", clientErr)
			os.Exit(2)
		}
		app.OfficialClient = officialClient
		app.StandaloneSessions = standalone.NewSessionManager(db, platform.NewSecretBox(sessionSecret), officialClient)
	}
	var gateDataDir string
	var localPairFile string
	if cmd == "standalone" {
		gateDataDir = strings.TrimSpace(os.Getenv("GATE_DATA_DIR"))
		if gateDataDir == "" {
			if strings.TrimSpace(dataDir) == "" {
				slog.Error("standalone requires GATE_DATA_DIR or PANEL_DATA_DIR")
				os.Exit(2)
			}
			gateDataDir = filepath.Join(dataDir, "gate")
		}
		localPairFile = filepath.Join(gateDataDir, "local-pair.sha256")
	}
	gateStore := gatehub.NewEntStore(db)
	var creditor *billing.InviteBonusCreditor
	ingestor := ingest.New(
		fleetstore.NewEntStore(db),
		ingest.NewEntSiteStore(db),
		ingest.WithLocation(location),
		ingest.WithBalanceSources(ingest.NewEntBalanceSourceStore(db)),
		ingest.WithPaymentDays(ingest.NewEntPaymentDayStore(db)),
		ingest.WithInviteBonusHandler(func(bgCtx context.Context, siteID int64, issueOp string) {
			if creditor == nil {
				return
			}
			go func() {
				cCtx, cancel := context.WithTimeout(context.WithoutCancel(bgCtx), 30*time.Second)
				defer cancel()
				if err := creditor.Credit(cCtx, siteID, issueOp); err != nil {
					slog.Warn("invite bonus credit failed", "site_id", siteID, "issue_op", issueOp, "error", err)
				}
			}()
		}),
	)
	hub, err := gatehub.NewHub(gatehub.Options{
		Store:         gateStore,
		KV:            kv,
		ReportSink:    ingestReportSink{store: gateStore, ingestor: ingestor},
		SecretBox:     app.EnsureSecretBox(),
		DataDir:       dataDir,
		Version:       version,
		LocalPairFile: localPairFile,
		PublicOrigin:  func() string { return origin },
	})
	if err != nil {
		slog.Error("cannot initialize gatehub", "error", err)
		os.Exit(2)
	}
	creditor = billing.NewInviteBonusCreditor(db, hub)
	app.GateHub = hub
	hub.StartCheckpoint(ctx)
	router.StartRuntime(ctx, app)
	staticHandler := router.SPAFileServer(dist)
	if role == core.DeployRoleStandalone {
		staticHandler = router.SPAFileServerForStandalone(dist)
	}
	handler = router.NewHandlerWithGateHub(app, staticHandler, hub)
	if cmd == "standalone" {
		onReady = func(boundAddr string) {
			go func() {
				if err := StartStandaloneLocalGate(ctx, hub, boundAddr, gateDataDir, version, app.SetStandaloneSiteKey); err != nil && ctx.Err() == nil {
					slog.Error("standalone local gate stopped", "error", err)
				}
			}()
		}
	}
	if os.Getenv("PANEL_LOCAL_READINESS") == "1" {
		handler = withReadiness(handler, db, cmd, version)
	}
	listenAndServeRole(ctx, address, cmd, handler, onReady)
}

type ingestReportSink struct {
	store    gatehub.Store
	ingestor *ingest.Ingestor
}

func (s ingestReportSink) HandleReport(ctx context.Context, siteKey, _ string, report fleetproto.Report) error {
	if !report.HasChanges() {
		return nil
	}
	if s.store == nil || s.ingestor == nil {
		return fmt.Errorf("report sink is not configured")
	}
	siteRec, err := s.store.GetSite(ctx, siteKey)
	if err != nil {
		return err
	}
	if siteRec == nil || siteRec.ID <= 0 {
		return gatehub.ErrSiteNotFound
	}
	return s.ingestor.HandleReport(ctx, siteRec.ID, report)
}
