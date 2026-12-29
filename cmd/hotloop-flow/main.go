// Command hotloop-flow runs the flow engine.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/HotLoop-io/hotloop-flow/internal/api"
	"github.com/HotLoop-io/hotloop-flow/internal/audit"
	"github.com/HotLoop-io/hotloop-flow/internal/config"
	"github.com/HotLoop-io/hotloop-flow/internal/diagram"
	"github.com/HotLoop-io/hotloop-flow/internal/discover"
	"github.com/HotLoop-io/hotloop-flow/internal/engine"
	"github.com/HotLoop-io/hotloop-flow/internal/filescope"
	"github.com/HotLoop-io/hotloop-flow/internal/flowhttp"
	"github.com/HotLoop-io/hotloop-flow/internal/gitmirror"
	"github.com/HotLoop-io/hotloop-flow/internal/history"
	"github.com/HotLoop-io/hotloop-flow/internal/instruments"
	"github.com/HotLoop-io/hotloop-flow/internal/mcphost"
	"github.com/HotLoop-io/hotloop-flow/internal/memlimit"
	"github.com/HotLoop-io/hotloop-flow/internal/metrics"
	"github.com/HotLoop-io/hotloop-flow/internal/mfa"
	"github.com/HotLoop-io/hotloop-flow/internal/node"
	"github.com/HotLoop-io/hotloop-flow/internal/nodes" // registers the built-in palette
	"github.com/HotLoop-io/hotloop-flow/internal/otlp"
	"github.com/HotLoop-io/hotloop-flow/internal/plugin"
	"github.com/HotLoop-io/hotloop-flow/internal/runtime"
	"github.com/HotLoop-io/hotloop-flow/internal/shell"
	"github.com/HotLoop-io/hotloop-flow/internal/store"
	"github.com/HotLoop-io/hotloop-flow/internal/wiretype"
	"github.com/HotLoop-io/hotloop-flow/internal/writegate"
)

// version is stamped at build time with -ldflags "-X main.version=...".
var version = "dev"

// commit is the git commit the image was built from, stamped with
// -ldflags "-X main.commit=...". Empty for a build that was not stamped with
// one, and then `version` says only the version.
var commit = ""

// versionLine is the version, then the commit in parentheses when the build
// knows it. The first word is always the version.
func versionLine() string {
	if commit == "" {
		return version
	}
	return version + " (commit " + commit + ")"
}

func main() {
	if err := run(); err != nil {
		// A command whose exit status is its answer, like diff, has already
		// said everything it has to say.
		var code exitCode
		if errors.As(err, &code) {
			os.Exit(int(code))
		}
		// A configuration refusal gets printed plainly with its remedy rather
		// than as a stack of wrapped errors. The operator reading this is
		// probably looking at a CrashLoopBackOff.
		var insecure *config.ErrInsecure
		if errors.As(err, &insecure) {
			fmt.Fprintf(os.Stderr, "\nhotloop-flow %s\n\n%s\n\n", version, insecure.Error())
			os.Exit(2)
		}
		fmt.Fprintf(os.Stderr, "hotloop-flow: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		switch os.Args[1] {
		case "hash-password":
			return cmdHashPassword(os.Args[2:])
		case "import":
			return cmdImport(os.Args[2:], os.Stdout)
		case "diff":
			return cmdDiff(os.Args[2:], os.Stdout)
		case "test":
			return cmdTest(os.Args[2:], os.Stdout)
		case "deploy":
			return cmdDeploy(os.Args[2:], os.Stdout)
		case "export":
			return cmdExport(os.Args[2:], os.Stdout)
		case "stations":
			return cmdStations(os.Args[2:], os.Stdout)
		case "token":
			return cmdToken(os.Args[2:], os.Stdout)
		case "plugin":
			return cmdPlugin(os.Args[2:], os.Stdout)
		case "bench":
			return cmdBench(os.Args[2:])
		case "version":
			fmt.Println(versionLine())
			return nil
		default:
			return fmt.Errorf("unknown command %q (try: serve, hash-password, token, plugin, import, diff, test, deploy, export, stations, bench, version)", os.Args[1])
		}
	}
	return cmdServe(os.Args[1:])
}

// ---------------------------------------------------------------------------
// serve
// ---------------------------------------------------------------------------

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("hotloop-flow", flag.ContinueOnError)
	configPath := fs.String("config", os.Getenv("HOTLOOP_FLOW_CONFIG"), "path to the YAML configuration file")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	log := newLogger(cfg.Logging)
	log.Info("starting", "version", version, "addr", cfg.Addr(), "dataDir", cfg.Data.Dir)
	if ml := memlimit.Apply(); ml.Source != "" {
		log.Info("memory limit for the collector", "bytes", ml.Limit, "from", ml.Source)
	}
	if !cfg.Auth.Enabled {
		// Config.Validate only lets this through when HOTLOOP_FLOW_INSECURE was
		// set on purpose. It still gets said at boot, every boot, because the
		// next person to read this log may not be the one who set it.
		log.Warn("authentication is disabled by HOTLOOP_FLOW_INSECURE: anyone who can reach "+
			"this port can deploy a flow, and a flow can run commands", "addr", cfg.Addr())
	}

	// Install the discovery scope before any flow starts, so a scan node can
	// never run against an unbounded scope even for one message.
	scope, err := discover.NewScope(cfg.Discovery.Enabled, cfg.Discovery.AllowedCIDRs)
	if err != nil {
		return fmt.Errorf("discovery: %w", err)
	}
	nodes.Scope = scope
	if cfg.Discovery.Enabled {
		log.Warn("network discovery is enabled",
			"allowedCIDRs", strings.Join(cfg.Discovery.AllowedCIDRs, ","))
	}

	// Same treatment for the exec node: the policy is installed before any flow
	// starts, so a node can never run for even one message against an unset one.
	commands, err := shell.NewPolicy(cfg.Exec.Enabled, cfg.Exec.AllowedCommands)
	if err != nil {
		return fmt.Errorf("exec: %w", err)
	}
	nodes.Commands = commands
	if cfg.Exec.Enabled {
		log.Warn("the exec node is enabled",
			"allowedCommands", strings.Join(commands.Allowed(), ","))
		// Said at boot rather than at the first message: an operator who
		// misspelled a command should find out while they are still looking.
		if missing := commands.Unresolved(); len(missing) > 0 {
			log.Warn("some allowed commands were not found on the PATH; they will be "+
				"resolved again if a flow uses one, in case they are mounted later",
				"commands", strings.Join(missing, ","))
		}
	}

	if err := os.MkdirAll(cfg.Data.Dir, 0o700); err != nil {
		return fmt.Errorf("creating data directory %s: %w", cfg.Data.Dir, err)
	}

	// After the data directory exists, so its symlinks resolve — on Kubernetes
	// the mount path is usually a link into the kubelet's tree, and a scope
	// built before the mkdir would compare the wrong string.
	fileScope, err := filescope.NewScope(cfg.Data.Dir, cfg.Files.AllowedPaths)
	if err != nil {
		return fmt.Errorf("files: %w", err)
	}
	nodes.Files = fileScope
	if len(cfg.Files.AllowedPaths) > 0 {
		log.Warn("the file nodes may reach outside the data directory",
			"allowedPaths", strings.Join(fileScope.Roots(), ","))
	}
	secretScope, err := filescope.NewSecretScope(cfg.Data.Dir, cfg.Secrets.AllowedPaths)
	if err != nil {
		return fmt.Errorf("secrets: %w", err)
	}
	nodes.Secrets = secretScope
	if len(cfg.Secrets.AllowedPaths) > 0 {
		log.Info("secrets may be read from files outside the data directory",
			"allowedPaths", strings.Join(secretScope.Roots(), ","))
	}

	// The flow route table, with the editor and the admin API reserved so a flow
	// cannot claim a path that would make them unreachable.
	adminRoot := strings.TrimSuffix(cfg.Server.AdminRoot, "/")
	reserved := []string{
		adminRoot + "/health", adminRoot + "/ready", adminRoot + "/auth",
		adminRoot + "/settings", adminRoot + "/nodes", adminRoot + "/flows",
		adminRoot + "/runtime", adminRoot + "/inject", adminRoot + "/comms",
		adminRoot + "/deployments", adminRoot + "/audit", adminRoot + "/tests",
		adminRoot + "/mcp",
	}
	if cfg.Metrics.Enabled {
		reserved = append(reserved, adminRoot+cfg.Metrics.Path)
	}
	nodes.Routes = flowhttp.NewRouter(cfg.Server.HTTPRoot, reserved)
	// The tools the flows serve over MCP, at <admin root>/mcp.
	nodes.MCPTools = mcphost.New(version)

	flowStore := store.NewFlowStore(cfg.FlowPath())
	flowStore.SetBackupGenerations(cfg.Data.BackupGenerations)

	creds := store.NewCredentialStore(cfg.CredentialsPath(), cfg.Data.CredentialSecret)
	if err := creds.Load(); err != nil {
		return fmt.Errorf("loading credentials: %w", err)
	}
	if creds.MigratedFromLegacy() {
		// Worth saying out loud: the operator should know their credentials
		// arrived in Node-RED's format and are about to be re-encrypted.
		log.Warn("credentials were read in Node-RED's AES-256-CTR format and will be " +
			"re-encrypted with AES-256-GCM on the next deploy")
	}
	if !creds.HasSecret() {
		log.Warn("no credential secret is set; node credentials are stored in plaintext")
	}

	deployments, warnings, err := history.Open(cfg.HistoryDir(), cfg.History.Retain)
	if err != nil {
		return fmt.Errorf("opening the deployment log: %w", err)
	}
	for _, w := range warnings {
		log.Error("deployment log", "detail", w)
	}

	// The state database: persistent context, and the disk durable wires queue
	// on. Opened before anything runs, because a flow that was running when the
	// process died resumes its queues the moment it starts.
	stateDB, err := store.OpenSQLite(cfg.StorePath(), store.SQLiteOptions{Synchronous: cfg.Store.Synchronous})
	if err != nil {
		return fmt.Errorf("opening the state database: %w", err)
	}
	defer stateDB.Close()
	wg, err := writegate.Open(stateDB.DB(), cfg.Writes.Enabled, log)
	if err != nil {
		return err
	}
	nodes.SetWriteGate(wg)
	defer nodes.SetWriteGate(nil)
	spool, err := store.OpenSpool(stateDB, store.SpoolOptions{
		MaxBytes: cfg.Store.Durable.MaxBytes,
		AckFlush: cfg.Store.Durable.AckFlush,
		SyncAcks: cfg.Store.Durable.AckFlush == 0,
	})
	if err != nil {
		return fmt.Errorf("opening the durable wire queues: %w", err)
	}
	defer spool.Close()
	contexts := store.NewScopedContexts()
	var extraMetrics []metrics.Family
	extraMetrics = append(extraMetrics, spool.Families()...)

	// Failover: before any flow starts, so the first write an instance could make
	// is already asked about. It knows whether it is the writer or the standby
	// before it returns.
	failover, err := startFailover(context.Background(), cfg, log)
	if err != nil {
		return err
	}
	if failover != nil {
		defer failover.Close()
		extraMetrics = append(extraMetrics, failover.Families()...)
	}
	if cfg.Store.Context.Persist {
		pc := store.NewPersistentContexts(stateDB, cfg.Store.Context.FlushInterval)
		defer pc.Close()
		contexts = pc.Scoped()
		extraMetrics = append(extraMetrics, pc.Families()...)
	}

	// Plugins are registered before anything starts, because the registry is
	// read-only once a runtime has been built from it.
	plugins, err := loadPlugins(context.Background(), pluginSetup(cfg), node.Default, log)
	if err != nil {
		return err
	}
	defer plugins.Close(context.Background())

	app := &application{
		plugins:   plugins,
		cfg:       cfg,
		log:       log,
		flowStore: flowStore,
		creds:     creds,
		history:   deployments,
		registry:  node.Default,
		contexts:  contexts,
		spool:     spool,
		tests:     newTestSuite(cfg),
		capture:   runtime.NewCapture(runtime.DefaultCaptureSize, runtime.DefaultCaptureMaxBytes),
		diagrams:  diagram.NewManager(nil),
	}

	// The git mirror, if one is configured. Built before the server so a
	// mirror that can't work refuses at startup, not at the first deploy.
	var mirrorStatus func() any
	if g := cfg.History.Git; g.URL != "" {
		m, err := gitmirror.New(gitmirror.Config{
			URL: g.URL, Branch: g.Branch, Path: g.Path, EmailDomain: g.EmailDomain,
			Username: g.Username, Password: g.Password,
		}, filepath.Join(cfg.Data.Dir, "git-mirror"), deployments, log)
		if err != nil {
			return fmt.Errorf("git mirror: %w", err)
		}
		app.mirror = m
		mirrorStatus = func() any { return m.Status() }
		extraMetrics = append(extraMetrics, m.Families()...)
		if strings.HasPrefix(g.URL, "http://") && g.Password != "" {
			log.Warn("the git mirror sends its password over plain http", "url", gitmirror.Redact(g.URL))
		}
	}

	if cfg.Trace.Enabled {
		app.tracer = engine.NewTracer(engine.TraceLimits{
			Traces: cfg.Trace.Traces, MaxHops: cfg.Trace.MaxHops,
			MaxMessageBytes: cfg.Trace.MaxMessageBytes, MaxBytes: cfg.Trace.MaxBytes, PerSecond: cfg.Trace.PerSecond,
		})
		extraMetrics = append(extraMetrics, traceFamilies(app.tracer)...)
	}
	var exporter *otlp.Exporter
	if ep := cfg.Trace.OTLP.Endpoint; ep != "" {
		if app.tracer == nil {
			return fmt.Errorf("trace.otlp.endpoint is set and trace.enabled is false; there's nothing to send")
		}
		exporter, err = otlp.New(otlp.Config{
			Endpoint: ep, Headers: cfg.Trace.OTLP.Headers, ServiceName: cfg.Trace.OTLP.ServiceName,
			ServiceVersion: version, Interval: cfg.Trace.OTLP.Interval,
		}, log)
		if err != nil {
			return err
		}
		app.tracer.OnFinish(exporter.Add)
		extraMetrics = append(extraMetrics, otlpFamilies(exporter)...)
		log.Info("sending traces to an OpenTelemetry collector", "endpoint", ep)
	}

	trail, err := audit.Open(cfg.AuditPath(), cfg.Audit.MaxBytes, cfg.Audit.Keep)
	if err != nil {
		return err
	}
	defer trail.Close()
	// Every instrument starts with its writes off; a diagram that writes to one is
	// refused, and audited, until somebody with instrument.write turns it on.
	instrumentSwitch, err := instruments.Open(cfg.InstrumentsPath())
	if err != nil {
		return err
	}
	extraMetrics = append(extraMetrics, metrics.Family{
		Name: "hotloop_flow_audit_write_failures_total", Type: "counter",
		Help: "Audit entries that could not be written. Anything above zero means the trail has a hole in it.",
		Collect: func() []metrics.Sample {
			return []metrics.Sample{{Value: float64(trail.Failures())}}
		},
	})

	// Two-factor enrollments, encrypted with the credential secret like every
	// other secret on the volume.
	secondFactor, err := mfa.Open(filepath.Join(cfg.Data.Dir, "mfa.json"), cfg.Data.CredentialSecret)
	if err != nil {
		return err
	}

	srv := api.New(api.Deps{
		SessionsPath: cfg.SessionsPath(),
		MFA:          secondFactor,
		Audit:        trail,
		Instruments:  instrumentSwitch,
		Mirror:       mirrorStatus,
		Plugins:      func() any { return plugins.Report() },
		Metrics:      extraMetrics,
		Config:       cfg,
		Registry:     node.Default,
		Flows:        flowStore,
		Credentials:  creds,
		History:      deployments,
		Logger:       log,
		Runtime:      app.currentRuntime,
		Deploy:       app.deploy,
		Rollback:     app.rollback,
		Tests:        app.tests,
		Capture:      app.capture,
		Tracer:       app.tracer,
		Replay:       app.tests.Replay,
		FlowRoutes:   nodes.Routes,
		MCP:          nodes.MCPTools,
		Version:      version,
		Diagrams:     app.diagrams,
		Stations:     app.stationsService(),
		Failover:     failoverStatus(failover),
	})
	app.hub = srv.Hub()
	// A diagram reaches the same brokers the flows do, and the same durable store.
	app.diagrams.SetServices(diagram.Services{
		ConfigNode: func(id string) (node.Node, bool) {
			rt := app.currentRuntime()
			if rt == nil {
				return nil, false
			}
			return rt.ConfigNode(id)
		},
		Spool:       spool,
		Instruments: instrumentSwitch,
		Audit: func(event, who string, detail map[string]any) {
			if err := trail.Record(audit.Entry{Event: event, User: who, Detail: detail}); err != nil {
				log.Error("the audit log could not be written", "event", event, "error", err)
			}
		},
	})
	app.diagrams.SetPublisher(func(topic string, data map[string]any) {
		srv.Hub().Broadcast(runtime.Event{Topic: topic, Data: data, At: time.Now()})
	})

	// Load and start whatever is on disk before opening the port, so the first
	// request never races the runtime coming up.
	flows, err := flowStore.Load()
	if err != nil {
		return fmt.Errorf("loading flows: %w", err)
	}
	if recovered, from := flowStore.Recovered(); recovered {
		log.Error("the flow file was unparseable and was recovered from a backup",
			"backup", from, "corruptFileKept", cfg.FlowPath()+".corrupt")
	}
	for _, w := range flows.Warnings {
		log.Warn("flow warning", "detail", w)
	}
	for _, w := range runtime.ConfigRefWarnings(app.registry, flows) {
		log.Warn("flow warning", "detail", w)
	}
	app.recordBaseline(flows.Rev)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if app.mirror != nil {
		// A minute between retries is often enough to catch up after a
		// network blip and rare enough not to hammer a git server that is
		// down for the evening.
		go app.mirror.Run(ctx, time.Minute)
		log.Info("mirroring deployments to git", "url", gitmirror.Redact(cfg.History.Git.URL),
			"branch", app.mirror.Status().Branch)
	}

	var exporterStop context.CancelFunc = func() {}
	if exporter != nil {
		var exporterCtx context.Context
		exporterCtx, exporterStop = context.WithCancel(context.Background())
		go exporter.Run(exporterCtx)
	}
	defer exporterStop()

	// Per-node failures are logged inside start and are not fatal: a flow with
	// one bad node still runs the other nodes, and refusing to boot over a
	// single typo would take a line down for no reason.
	app.start(ctx, flows)
	// A diagram that says autostart is running before the first request, the way a
	// logger on a box with no screen has to be.
	app.diagrams.Apply(flows)

	httpServer := &http.Server{
		Addr:         cfg.Addr(),
		Handler:      srv.Handler(),
		ReadTimeout:  cfg.Server.ReadTimeout,
		WriteTimeout: cfg.Server.WriteTimeout,
	}

	serveErr := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr(), "adminRoot", cfg.Server.AdminRoot)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
		}
	}()

	select {
	case err := <-serveErr:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		log.Info("shutting down")
	}

	// Stop accepting requests first, then stop the flows. The other order would
	// let a deploy land against a runtime that is halfway through stopping.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.Server.ShutdownTimeout)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Warn("http shutdown did not complete cleanly", "error", err)
	}
	app.diagrams.Close()
	app.stop(shutdownCtx)
	if exporter != nil {
		// After the flows stop, so the last hops they finish are in the batch
		// that goes out on the way down.
		exporterStop()
		exporter.Wait()
	}
	log.Info("stopped")
	return nil
}

// ---------------------------------------------------------------------------
// application
// ---------------------------------------------------------------------------

// application owns the running runtime and the deploy cycle.
type application struct {
	cfg       config.Config
	log       *slog.Logger
	flowStore *store.FlowStore
	creds     *store.CredentialStore
	history   *history.Log
	mirror    *gitmirror.Mirror
	registry  *node.Registry
	// plugins refuses a deploy that uses a plugin that isn't allowed to run.
	plugins  *plugin.Host
	contexts *store.ScopedContexts
	spool    *store.Spool
	hub      interface{ Broadcast(runtime.Event) }
	// tests is the flow test suite kept beside the flow file, and the deploy
	// gate's way of running it.
	tests *testSuite
	// capture keeps the last messages into the flows and out at their Debug
	// nodes, across deploys, for the editor to make tests from.
	capture *runtime.Capture
	// tracer keeps the journeys messages make through the flows, across
	// deploys, so a message from before a deploy can still be looked at
	// after it. Nil when tracing is off.
	tracer *engine.Tracer
	// diagrams runs the flow file's diagrams: the tabs that run when each node's
	// inputs are ready instead of as messages.
	diagrams *diagram.Manager

	mu      sync.Mutex
	rt      *runtime.Runtime
	pumpCtx context.CancelFunc

	// deployMu serialises deploys. Each one reads the revision it replaces,
	// writes two files, appends to the deployment log and swaps the runtime,
	// and two of those interleaved would record a parent that was never live.
	deployMu sync.Mutex
}

// refusePlugins is the deploy's plugin check. It runs before a byte is written.
func (a *application) refusePlugins(flows *engine.Flows) error {
	if a.plugins == nil {
		return nil
	}
	return a.plugins.Preflight(flows)
}

func (a *application) currentRuntime() *runtime.Runtime {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.rt
}

func (a *application) runtimeOptions() runtime.Options {
	return runtime.Options{
		InboxCapacity: a.cfg.Runtime.InboxCapacity,
		Overflow:      runtime.OverflowPolicy(a.cfg.Runtime.Overflow),
		BlockTimeout:  a.cfg.Runtime.BlockTimeout,
		CloseTimeout:  a.cfg.Runtime.CloseTimeout,
	}
}

// start builds a runtime for a flow set and starts it, returning the per-node
// failures it tolerated. A non-empty result does not mean the start failed —
// one node with a bad config or an unknown type must not take the deploy down.
func (a *application) start(ctx context.Context, flows *engine.Flows) []runtime.StartError {
	rt := runtime.New(a.registry, flows, a.runtimeOptions())
	rt.SetContexts(a.contexts)
	rt.SetSpool(a.spool)
	rt.SetCapture(a.capture)
	rt.SetTracer(a.tracer)
	rt.SetCredentials(func(nodeID string) map[string]string {
		return a.creds.Get(nodeID)
	})
	rt.SetSecretFiles(nodes.ReadSecretFile)

	// Pump runtime events into the websocket hub before starting, so nothing
	// emitted during start-up is lost.
	pumpCtx, cancel := context.WithCancel(ctx)
	go a.pump(pumpCtx, rt)

	// Said before starting: an operator whose subflow declares an unreachable
	// input should find out at boot, not from a message that never arrives.
	for _, w := range rt.Warnings() {
		a.log.Warn("subflow warning", "detail", w)
	}

	failures := rt.Start(ctx)
	for _, f := range failures {
		a.log.Error("node failed to start", "node", f.NodeID, "type", f.Type, "error", f.Err)
	}

	a.mu.Lock()
	a.rt = rt
	a.pumpCtx = cancel
	a.mu.Unlock()

	a.log.Info("flows started",
		"nodes", len(flows.Nodes), "tabs", len(flows.Tabs),
		"subflowInstances", len(rt.Instances()), "failures", len(failures))
	return failures
}

// warnings returns the running runtime's subflow warnings, for the deploy
// response. The editor shows them next to the per-node failures.
func (a *application) warnings() []string {
	rt := a.currentRuntime()
	if rt == nil {
		return nil
	}
	return rt.Warnings()
}

// pump forwards runtime events to connected editors.
func (a *application) pump(ctx context.Context, rt *runtime.Runtime) {
	events := rt.Events()
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-events:
			if !ok {
				return
			}
			if a.hub != nil {
				a.hub.Broadcast(e)
			}
		}
	}
}

func (a *application) stop(ctx context.Context) {
	a.mu.Lock()
	rt, cancel := a.rt, a.pumpCtx
	a.rt = nil
	a.mu.Unlock()

	if rt != nil {
		for _, err := range rt.Stop(ctx) {
			a.log.Warn("error stopping a node", "error", err)
		}
	}
	if cancel != nil {
		cancel()
	}

	// Two process-wide registries outlive a runtime, because both resolve
	// across flows and cannot be rebuilt from the graph alone. Clearing them
	// here is what makes a redeploy see only the nodes that still exist.
	//
	// Without it, a deleted Link In stays registered and keeps the emitter of a
	// runtime that has stopped, so a Link Out in the new flow that still names
	// it delivers into a dead runner and the message goes nowhere quietly. The
	// same applies to a route left behind by an HTTP In node whose Close did
	// not run.
	nodes.Links.Reset()
	nodes.Routes.Reset()
	nodes.MCPTools.Reset()
	nodes.TCPReplies.Reset()
}

// recordBaseline writes what is on disk into the deployment log when the log
// doesn't already end with it: the first start with a log, or a flow file that
// was changed by hand while the process was down. Without it the first deploy
// would have nothing to diff against or roll back to, and a hand edit would
// quietly become history nobody recorded.
func (a *application) recordBaseline(rev string) {
	if a.history == nil {
		return
	}
	data := a.flowStore.Bytes()
	latest, ok := a.history.Latest()
	if ok && latest.Rev == rev {
		return
	}
	if !ok && data == nil {
		// A fresh volume. Nothing has ever run, so there is nothing to record.
		return
	}
	creds, err := a.creds.Snapshot()
	if err != nil {
		a.log.Error("could not snapshot credentials for the deployment log", "error", err)
	}
	note := "the flow file on disk at startup"
	if ok {
		note = "the flow file changed outside Flow since deployment " + strconv.FormatInt(latest.Seq, 10)
	}
	rec, err := a.history.Append(history.Record{
		Kind: history.KindBaseline, Rev: rev, ParentRev: latest.Rev,
		Note: note, Flows: data, Credentials: creds,
	})
	if err != nil {
		a.log.Error("could not record the startup flow file in the deployment log", "error", err)
		return
	}
	a.log.Info("recorded the startup flow file in the deployment log", "deployment", rec.Seq, "rev", rev)
}

// deploy replaces the running flows with the ones in a request. Credentials
// posted inline are split out of the flow document before anything is
// written, so a broker password never reaches the flow file.
//
// A full deploy stops everything and starts a fresh runtime. Anything else is a
// partial deploy: the running runtime restarts only the nodes that changed, and
// the MQTT sessions, listeners and queues of everything else carry on.
func (a *application) deploy(ctx context.Context, req api.DeployRequest) (api.DeployResult, error) {
	a.deployMu.Lock()
	defer a.deployMu.Unlock()

	flows := req.Flows
	incoming := flows.StripCredentials()
	// Typed wires first: two ends of a wire that can never agree is known from
	// the document alone, so it is refused before the tests are even started.
	if problems := wiretype.Check(flows); len(problems) > 0 {
		return api.DeployResult{}, &wiretype.RefusedError{Problems: problems}
	}
	// The gate goes first, before a byte is written: a refused deploy must
	// leave everything exactly as it was, and the flows that are running
	// must never notice it was tried. Credentials are already out of the
	// document, so the tests never see them; they run with their own.
	if err := a.refusePlugins(flows); err != nil {
		return api.DeployResult{}, err
	}
	if err := a.gate(ctx, flows); err != nil {
		return api.DeployResult{}, err
	}
	live := liveNodes(flows)
	mergeCredentials := func() map[string]bool {
		changed := map[string]bool{}
		for id, c := range incoming {
			before := a.creds.Get(id)
			a.creds.Merge(id, c)
			if !maps.Equal(before, a.creds.Get(id)) {
				changed[id] = true
			}
		}
		if removed := a.creds.Prune(live); removed > 0 {
			a.log.Info("pruned credentials for deleted nodes", "count", removed)
		}
		return changed
	}
	return a.apply(ctx, flows, req.ExpectedRev, req.Mode, mergeCredentials, history.Record{
		Kind: history.KindDeploy, User: req.User, Remote: req.Remote, Note: req.Note,
	})
}

// rollback deploys an earlier record's flows and credentials as a new
// deployment. History stays append-only: the record rolled back to is not
// touched, and the rollback is a record of its own that says where it came
// from. The credentials come back too, so a node deleted since then returns
// with its broker password instead of returning and failing to log in.
func (a *application) rollback(ctx context.Context, req api.RollbackRequest) (api.DeployResult, error) {
	a.deployMu.Lock()
	defer a.deployMu.Unlock()

	if a.history == nil {
		return api.DeployResult{}, fmt.Errorf("the deployment log is not available")
	}
	target, err := a.history.Get(req.Deployment)
	if err != nil {
		return api.DeployResult{}, err
	}
	doc := target.Flows
	if len(doc) == 0 {
		doc = []byte("[]")
	}
	flows, err := engine.ParseFlows(doc)
	if err != nil {
		return api.DeployResult{}, fmt.Errorf("deployment %d no longer parses: %w", target.Seq, err)
	}
	// Checked before anything is written: credentials this process can't
	// decrypt would put back flows whose every login then fails, which looks
	// like a successful rollback right up until it doesn't.
	if err := a.creds.Check(target.Credentials); err != nil {
		return api.DeployResult{}, fmt.Errorf("%w: deployment %d's credentials can't be read with the current credential secret: %v",
			api.ErrRollbackCredentials, target.Seq, err)
	}

	// Checked before anything is written, like any other deploy: a rollback to
	// flows that use a plugin that has since been refused or revoked is a deploy
	// that would not start, and it says so instead.
	if err := a.refusePlugins(flows); err != nil {
		return api.DeployResult{}, err
	}

	note := fmt.Sprintf("rollback to deployment %d", target.Seq)
	if req.Note != "" {
		note += ": " + req.Note
	}
	restore := func() map[string]bool {
		before := a.credentialSnapshot()
		if err := a.creds.Restore(target.Credentials); err != nil {
			// Check passed on the same bytes a moment ago, under the deploy
			// lock, so this can't happen short of memory corruption. Said
			// out loud anyway rather than swallowed.
			a.log.Error("restoring credentials for a rollback", "deployment", target.Seq, "error", err)
		}
		return changedCredentials(before, a.credentialSnapshot())
	}
	// A rollback is a full deploy unless asked otherwise. Whoever reaches for
	// one is getting out of a bad state, and the way out of a bad state is a
	// known one, not a patch on top of whatever is running.
	mode := req.Mode
	if mode == "" {
		mode = runtime.DeployFull
	}
	return a.apply(ctx, flows, req.ExpectedRev, mode, restore, history.Record{
		Kind: history.KindRollback, RollbackOf: target.Seq,
		User: req.User, Remote: req.Remote, Note: note,
	})
}

func liveNodes(flows *engine.Flows) map[string]bool {
	live := make(map[string]bool, len(flows.Nodes))
	for id := range flows.Nodes {
		live[id] = true
	}
	return live
}

// credentialSnapshot copies every node's credentials, for working out which
// nodes a rollback changed.
func (a *application) credentialSnapshot() map[string]map[string]string {
	out := map[string]map[string]string{}
	for _, id := range a.creds.NodeIDs() {
		out[id] = a.creds.Get(id)
	}
	return out
}

func changedCredentials(before, after map[string]map[string]string) map[string]bool {
	changed := map[string]bool{}
	for id, b := range before {
		if !maps.Equal(b, after[id]) {
			changed[id] = true
		}
	}
	for id, c := range after {
		if !maps.Equal(c, before[id]) {
			changed[id] = true
		}
	}
	return changed
}

// apply is the deploy cycle every way in shares: save the flows, settle the
// credentials, record it, then bring the runtime in line.
//
// The order matters and is not the obvious one. The flow file is written
// *before* anything running is touched, so that a failure to persist leaves the
// previous flows running rather than taking the line down for a bad save. And
// the credentials change only once the flow file is saved, so a save that fails
// leaves those alone too. That second half is a fix: a deploy refused for a
// stale revision used to merge and prune credentials in memory on its way to
// being refused, so a stale editor that had deleted a node took that node's
// password away from the flows still running it.
func (a *application) apply(ctx context.Context, flows *engine.Flows, expectedRev string, mode runtime.DeployMode,
	settleCredentials func() map[string]bool, rec history.Record) (api.DeployResult, error) {
	if mode == "" {
		mode = runtime.DeployFull
	}
	parentRev := a.flowStore.Rev()

	rev, err := a.flowStore.Save(flows, expectedRev)
	if err != nil {
		return api.DeployResult{}, err
	}
	credsChanged := settleCredentials()
	if err := a.creds.Save(); err != nil {
		return api.DeployResult{}, fmt.Errorf("saving credentials: %w", err)
	}

	// Recorded after the save and before the swap. A log that can't be written
	// doesn't stop the deploy: the flow file is already saved, and refusing now
	// would leave the disk and the running flows disagreeing until the next
	// restart, which is worse than a missing record. It fails loudly instead,
	// in the log and in the deploy response.
	var warnings []string
	rec.Rev, rec.ParentRev = rev, parentRev
	seq, err := a.record(rec)
	if err != nil {
		a.log.Error("the deployment log could not be written; this deploy has no record", "rev", rev, "error", err)
		warnings = append(warnings, "the deployment log could not be written, so this deploy has no record: "+err.Error())
	} else if a.mirror != nil {
		// Never waits. The mirror catches up on its own goroutine.
		a.mirror.Notify()
	}

	// Drop context belonging to nodes and flows that no longer exist, so
	// redeploying repeatedly does not accumulate state for things that are gone.
	live := liveNodes(flows)
	liveFlows := make(map[string]bool, len(flows.Tabs)+len(flows.Subflows))
	for id := range flows.Tabs {
		liveFlows[id] = true
	}
	for id := range flows.Subflows {
		liveFlows[id] = true
	}

	if rt := a.currentRuntime(); rt != nil && mode != runtime.DeployFull {
		up, err := rt.Update(ctx, flows, runtime.UpdateOptions{Mode: mode, Credentials: credsChanged})
		if err != nil {
			return api.DeployResult{}, err
		}
		for _, err := range up.CloseErrors {
			a.log.Warn("error stopping a node", "error", err)
		}
		for _, f := range up.Failures {
			a.log.Error("node failed to start", "node", f.NodeID, "type", f.Type, "error", f.Err)
		}
		a.contexts.Clean(live, liveFlows)
		// After the runtime has the new file, so a diagram that publishes
		// through a broker finds the broker it was deployed with.
		a.diagrams.Apply(flows)

		a.log.Info("deployed", "kind", rec.Kind, "rev", rev, "deployment", seq, "user", rec.User, "type", string(mode),
			"started", len(up.Started), "restarted", len(up.Restarted),
			"stopped", len(up.Stopped), "unchanged", up.Unchanged, "failures", len(up.Failures))
		return api.DeployResult{
			Rev:        rev,
			Deployment: seq,
			Warnings:   append(append(append(append([]string(nil), flows.Warnings...), runtime.ConfigRefWarnings(a.registry, flows)...), a.warnings()...), warnings...),
			Failures:   up.Failures,
			Update:     up,
		}, nil
	}

	a.stop(ctx)
	a.contexts.Clean(live, liveFlows)

	// Start against the background context, not the request's: the request is
	// about to complete and its cancellation must not tear down the flows.
	failures := a.start(context.Background(), flows)
	a.diagrams.Apply(flows)

	a.log.Info("deployed", "kind", rec.Kind, "rev", rev, "deployment", seq, "user", rec.User,
		"type", string(runtime.DeployFull), "failures", len(failures))
	return api.DeployResult{
		Rev:        rev,
		Deployment: seq,
		Warnings:   append(append(append(append([]string(nil), flows.Warnings...), runtime.ConfigRefWarnings(a.registry, flows)...), a.warnings()...), warnings...),
		Failures:   failures,
		Update:     a.fullUpdate(),
	}, nil
}

// fullUpdate describes a full deploy in the same terms as a partial one: every
// node running now was started from scratch.
func (a *application) fullUpdate() runtime.UpdateResult {
	up := runtime.UpdateResult{Mode: runtime.DeployFull}
	if rt := a.currentRuntime(); rt != nil {
		up.Restarted = rt.RunningIDs()
	}
	return up
}

// record appends to the deployment log with the flow file and credentials as
// they now stand on disk.
func (a *application) record(r history.Record) (int64, error) {
	if a.history == nil {
		return 0, nil
	}
	creds, err := a.creds.Snapshot()
	if err != nil {
		return 0, fmt.Errorf("snapshotting credentials: %w", err)
	}
	r.Flows = a.flowStore.Bytes()
	r.Credentials = creds
	rec, err := a.history.Append(r)
	if err != nil {
		return 0, err
	}
	return rec.Seq, nil
}

// ---------------------------------------------------------------------------
// hash-password
// ---------------------------------------------------------------------------

func cmdHashPassword(args []string) error {
	fs := flag.NewFlagSet("hash-password", flag.ContinueOnError)
	pass := fs.String("password", "", "password to hash (omit to read from HOTLOOP_FLOW_PASSWORD)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	plain := *pass
	if plain == "" {
		plain = os.Getenv("HOTLOOP_FLOW_PASSWORD")
	}
	if plain == "" {
		return errors.New("no password given: pass -password, or set HOTLOOP_FLOW_PASSWORD")
	}

	hash, err := config.HashPassword(plain)
	if err != nil {
		return err
	}
	fmt.Println(hash)
	return nil
}

// ---------------------------------------------------------------------------
// import
// ---------------------------------------------------------------------------

// cmdImport reports what would happen to a Node-RED flow file before anyone
// deploys it, which is the difference between finding out now and finding out
// when a line stops.
func cmdImport(args []string, stdout io.Writer) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: hotloop-flow import <flows.json>")
	}

	data, err := os.ReadFile(fs.Arg(0))
	if err != nil {
		return err
	}
	flows, err := engine.ParseFlows(data)
	if err != nil {
		return err
	}

	// Counted against the expanded graph rather than the file, so a subflow
	// whose internals need a node this build does not have is reported. Counting
	// the file would call an instance "supported" and say nothing about what is
	// inside it, which is exactly the report an operator would act on and then
	// find out the hard way.
	expansion := engine.ExpandSubflows(flows)
	graph := expansion.Flows

	supported := map[string]int{}
	unsupported := map[string]int{}
	partial := map[string]string{}

	for _, id := range graph.Order {
		n, ok := graph.Nodes[id]
		if !ok {
			continue
		}
		if _, isInstance := n.SubflowTemplateID(); isInstance {
			supported["subflow instance"]++
			continue
		}
		reg, known := node.Default.Lookup(n.Type)
		if !known {
			unsupported[n.Type]++
			continue
		}
		supported[n.Type]++
		if reg.Descriptor.Compatibility.Level != node.CompatFull {
			partial[n.Type] = reg.Descriptor.Compatibility.Notes
		}
	}

	fmt.Fprintf(stdout, "%s\n\n", fs.Arg(0))
	fmt.Fprintf(stdout, "  %d entries: %d nodes, %d tabs, %d subflows, %d groups\n",
		len(flows.Order), len(flows.Nodes), len(flows.Tabs), len(flows.Subflows), len(flows.Groups))
	if n := len(expansion.Instances); n > 0 {
		fmt.Fprintf(stdout, "  %d subflow instance(s), expanding to %d nodes in total\n",
			n, len(graph.Nodes))
	}
	fmt.Fprintln(stdout)

	warnings := append(append([]string(nil), flows.Warnings...), expansion.Warnings...)
	missing := runtime.MissingConfigRefs(node.Default, flows)
	if len(warnings) > 0 {
		fmt.Fprintf(stdout, "Warnings\n")
		for _, w := range warnings {
			fmt.Fprintf(stdout, "  - %s\n", w)
		}
		fmt.Fprintln(stdout)
	}

	fmt.Fprintf(stdout, "Supported node types\n")
	for _, t := range sortedCounts(supported) {
		fmt.Fprintf(stdout, "  %-32s %d\n", t.name, t.count)
	}
	fmt.Fprintln(stdout)

	if len(missing) > 0 {
		fmt.Fprintf(stdout, "Config nodes that are not in the file or are the wrong kind, so these nodes will not start\n")
		for _, c := range missing {
			fmt.Fprintf(stdout, "  %s\n      %s\n", c.Label(), c.Problem())
		}
		fmt.Fprintf(stdout, "\nThe usual cause is a flow deleted along with its own config nodes while a subflow\nor a hand edit still points at them.\n\n")
	}

	if len(partial) > 0 {
		fmt.Fprintf(stdout, "Partially supported — read these before deploying\n")
		for t, notes := range partial {
			fmt.Fprintf(stdout, "  %s\n      %s\n", t, notes)
		}
		fmt.Fprintln(stdout)
	}

	if len(unsupported) > 0 {
		fmt.Fprintf(stdout, "NOT supported — these nodes will not start\n")
		for _, t := range sortedCounts(unsupported) {
			fmt.Fprintf(stdout, "  %-32s %d\n", t.name, t.count)
		}
		fmt.Fprintf(stdout, "\nThe rest of the flow still runs. See docs/compatibility.md.\n")
		return nil
	}

	fmt.Fprintf(stdout, "Every node type in this flow is implemented.\n")
	if len(missing) > 0 {
		fmt.Fprintf(stdout, "%d node(s) point at config nodes that are not in the file or are the wrong kind and will not start.\n", len(missing))
	}
	return nil
}

type nameCount struct {
	name  string
	count int
}

func sortedCounts(m map[string]int) []nameCount {
	out := make([]nameCount, 0, len(m))
	for k, v := range m {
		out = append(out, nameCount{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].count != out[j].count {
			return out[i].count > out[j].count
		}
		return out[i].name < out[j].name
	})
	return out
}

// ---------------------------------------------------------------------------
// logging
// ---------------------------------------------------------------------------

func newLogger(cfg config.Logging) *slog.Logger {
	var level slog.Level
	switch cfg.Level {
	case "error":
		level = slog.LevelError
	case "warn":
		level = slog.LevelWarn
	case "debug", "trace":
		level = slog.LevelDebug
	default:
		level = slog.LevelInfo
	}

	opts := &slog.HandlerOptions{Level: level}
	var h slog.Handler
	if cfg.Format == "json" {
		h = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		h = slog.NewTextHandler(os.Stdout, opts)
	}
	return slog.New(h)
}
