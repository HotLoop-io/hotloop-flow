// Package config loads HotLoop Flow's runtime configuration.
//
// Node-RED's settings.js is executable JavaScript: adminAuth can be a function,
// https can be a function returning cert options, storageModule is a require().
// That makes it impossible to validate, diff, template from a ConfigMap, or
// reason about without running it. HotLoop Flow's configuration is declarative
// YAML with environment overrides, which is what a Helm chart can actually
// produce and what an operator can actually review.
package config

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/HotLoop-io/hotloop-flow/internal/assertion"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

// Config is the whole configuration surface.
type Config struct {
	Server    Server    `yaml:"server"`
	Data      Data      `yaml:"data"`
	Auth      Auth      `yaml:"auth"`
	Runtime   Runtime   `yaml:"runtime"`
	Store     Store     `yaml:"store"`
	Discovery Discovery `yaml:"discovery"`
	Exec      Exec      `yaml:"exec"`
	Files     Files     `yaml:"files"`
	Secrets   Secrets   `yaml:"secrets"`
	Logging   Logging   `yaml:"logging"`
	Metrics   Metrics   `yaml:"metrics"`
	History   History   `yaml:"history"`
	Audit     Audit     `yaml:"audit"`
	Tests     Tests     `yaml:"tests"`
	Trace     Trace     `yaml:"trace"`
	Plugins   Plugins   `yaml:"plugins"`
	Stations  Stations  `yaml:"stations"`
	Failover  Failover  `yaml:"failover"`
	Writes    Writes    `yaml:"writes"`
}

// Writes is the write gate every Modbus and S7 write passes through: the master switch, then each target's writable flag and range, with every attempt
// recorded in the write_audit table of the state database.
type Writes struct {
	// Enabled is the master switch. On by default: a flow that wrote before the gate existed writes after it, and now every write is on record.
	// Off, every write is refused and recorded as refused.
	Enabled bool `yaml:"enabled"`
}

// Failover makes this install one of two that share a lease: the one that holds it
// writes to equipment, the other runs the same flows and holds its writes until it
// takes the lease over (docs/failover.md). Off until a URL file is set.
type Failover struct {
	// URLFile holds the PostgreSQL connection URL of the database the lease lives
	// in. It is a file so the password never touches the config.
	URLFile string `yaml:"urlFile"`
	// Name is the lease, the same on both installs. Holder is this install's own
	// name, which has to differ between them; it defaults to the host name.
	Name   string `yaml:"name"`
	Holder string `yaml:"holder"`
	// TTL is how long a grant lasts, RenewEvery how often the holder asks again, and
	// WriteMargin how much lease a write needs left, which is the longest a write
	// may take. Zero RenewEvery is a third of the ttl.
	TTL         time.Duration `yaml:"ttl"`
	RenewEvery  time.Duration `yaml:"renewEvery"`
	WriteMargin time.Duration `yaml:"writeMargin"`
}

// Enabled says a lease database is set.
func (f Failover) Enabled() bool { return f.URLFile != "" }

// Stations is how this instance reaches the other Flow installs of its tenant in
// EmberNet, to push one flow file to all of them. Off unless every part is set.
// The stations themselves are never listed here: the dashboard says which ones
// the tenant runs.
type Stations struct {
	// DashboardURL is the EmberNet dashboard that knows the tenant's installs.
	DashboardURL string `yaml:"dashboardUrl"`
	// Tenant is the one tenant this instance pushes for. A request cannot name
	// another.
	Tenant string `yaml:"tenant"`
	// DashboardTokenFile holds the dashboard token the dashboard list is asked
	// with; DeployTokenFile holds the deploy token the stations accept. Both are
	// read each time they are used and never printed.
	DashboardTokenFile string `yaml:"dashboardTokenFile"`
	DeployTokenFile    string `yaml:"deployTokenFile"`
}

// Enabled says all four parts are set.
func (s Stations) Enabled() bool {
	return s.DashboardURL != "" && s.Tenant != "" && s.DashboardTokenFile != "" && s.DeployTokenFile != ""
}

// Plugins is where WebAssembly plugins are loaded from and what they may do.
//
// Nothing here has a default that lets a plugin run. With no trusted keys every
// plugin is refused as untrusted, and with no grants every plugin that asks for
// host access fails the deploy of any flow that uses it.
type Plugins struct {
	// Dir is where plugin directories live. Empty means a plugins directory
	// inside data.dir.
	Dir string `yaml:"dir"`
	// TrustedKeys are the publisher keys whose signatures are believed. Each
	// entry is a key written out, as ed25519:<base64> or a PEM public key, or
	// the path of a file holding one.
	TrustedKeys []string `yaml:"trustedKeys"`
	// Grants maps a plugin's name to the capabilities the operator gives it:
	// clock, random, context.flow, context.global.
	Grants map[string][]string `yaml:"grants"`
	// MaxMemoryMiB is the most memory any one plugin node can be given.
	MaxMemoryMiB int `yaml:"maxMemoryMiB"`
	// MaxTimeout is the longest any one plugin node can be given for a message.
	MaxTimeout time.Duration `yaml:"maxTimeout"`
}

// Trace is message tracing: where a message went, how long each node had it,
// and what it looked like there. It is bounded in every direction, so there is
// no setting that lets it grow.
type Trace struct {
	// Enabled turns tracing on. It is on by default; the editor's trace view,
	// replay and tests from a trace all read what this keeps.
	Enabled bool `yaml:"enabled"`

	// Traces is how many journeys are kept, newest. Each is one message
	// entering the flow and everything that came of it.
	Traces int `yaml:"traces"`
	// MaxHops is the most hops one trace keeps, which is what stops a loop in
	// a flow from writing itself down forever.
	MaxHops int `yaml:"maxHops"`
	// MaxMessageBytes is the biggest message a hop keeps a copy of. A bigger
	// one is marked as too big and keeps its timing.
	MaxMessageBytes int `yaml:"maxMessageBytes"`
	// MaxBytes is the most all the traces may hold together, roughly counted.
	// The oldest go first.
	MaxBytes int64 `yaml:"maxBytes"`
	// PerSecond is the most new traces started in a second. A busier source
	// has the rest of that second's messages go untraced, which is what keeps
	// tracing from costing a fast line what it can't spare. 0 traces every
	// message.
	PerSecond int `yaml:"perSecond"`

	// OTLP sends the hops to an OpenTelemetry collector as spans.
	OTLP OTLP `yaml:"otlp"`
}

// OTLP is the OpenTelemetry export. No endpoint, no export.
type OTLP struct {
	// Endpoint is the collector's OTLP/HTTP address, like
	// http://collector:4318. /v1/traces is added.
	Endpoint string `yaml:"endpoint"`
	// Headers go on every request, for a hosted collector's API key.
	Headers map[string]string `yaml:"headers"`
	// ServiceName is the service.name the spans carry.
	ServiceName string `yaml:"serviceName"`
	// Interval is the longest a finished hop waits before it is sent.
	Interval time.Duration `yaml:"interval"`
}

// Tests is the flow test suite this instance keeps beside its flow file, and
// whether a deploy has to pass it.
type Tests struct {
	// Gate refuses a deploy whose flows fail the suite, with the failing
	// assertions, before anything is written or stopped. Off by default: a
	// gate an operator didn't ask for is a deploy that fails at 3 AM for a
	// reason nobody on shift has heard of.
	Gate bool `yaml:"gate"`

	// Timeout bounds one run of the suite on the wall clock. The tests keep
	// their own clock, so this only bites a flow that's genuinely stuck.
	Timeout time.Duration `yaml:"timeout"`
}

// Audit bounds the audit trail at data.dir/audit.log.
type Audit struct {
	// MaxBytes is the size at which the file rotates.
	MaxBytes int64 `yaml:"maxBytes"`
	// Keep is how many rotated files are kept beside the live one.
	Keep int `yaml:"keep"`
}

// Server is the HTTP listener.
type Server struct {
	Host string `yaml:"host"`
	Port int    `yaml:"port"`

	// AdminRoot is the path prefix the editor and admin API are served under.
	// The App Store proxies apps by path, so this has to be settable.
	AdminRoot string `yaml:"adminRoot"`

	// HTTPRoot is the prefix a flow's HTTP In nodes are served under, matching
	// Node-RED's httpNodeRoot. It may be the same as AdminRoot — the fixed admin
	// routes are more specific and still win — and a flow that tries to claim a
	// path belonging to the editor or the API is refused at deploy time.
	HTTPRoot string `yaml:"httpRoot"`

	ReadTimeout     time.Duration `yaml:"readTimeout"`
	WriteTimeout    time.Duration `yaml:"writeTimeout"`
	ShutdownTimeout time.Duration `yaml:"shutdownTimeout"`

	// MaxRequestBytes bounds a flow deploy. A flow file is the largest thing
	// the API accepts and an unbounded body is a trivial way to OOM an edge box.
	MaxRequestBytes int64 `yaml:"maxRequestBytes"`
}

// Data is where state lives. All of it under one directory, which is the PVC.
type Data struct {
	Dir             string `yaml:"dir"`
	FlowFile        string `yaml:"flowFile"`
	CredentialsFile string `yaml:"credentialsFile"`

	// CredentialSecret encrypts the credential store. Leaving it empty writes
	// credentials in plaintext, which is refused unless AllowPlaintextCredentials
	// is set — see Validate.
	CredentialSecret          string `yaml:"credentialSecret"`
	AllowPlaintextCredentials bool   `yaml:"allowPlaintextCredentials"`
	BackupGenerations         int    `yaml:"backupGenerations"`
}

// Auth controls access to the editor and admin API.
type Auth struct {
	// Enabled defaults to true. Starting without it requires an explicit
	// opt-out, because Node-RED ships unauthenticated by default and vendors
	// ship that default: CVE-2025-41656 (CERT@VDE VDE-2025-045) is Pilz's
	// IndustrialPI 4 running Node-RED with no authentication, so anyone who
	// could reach it could run commands on the device. That is Pilz's CVE, not
	// Node-RED's. Node-RED's own team proposed refusing to start without auth
	// in designs#81 and has not shipped it.
	Enabled bool `yaml:"enabled"`

	// Insecure is the explicit opt-out: set only by HOTLOOP_FLOW_INSECURE=true,
	// never by the file, so a ConfigMap that says enabled: false still refuses
	// to start until somebody makes that decision on purpose. Until this field
	// existed Validate could not tell a deliberate opt-out from an accident,
	// refused both, and the variable its own refusal told you to set did
	// nothing.
	Insecure bool `yaml:"-"`

	Users []User `yaml:"users"`

	// Tokens are API tokens for machines: a CI pipeline deploying flows from
	// git, a script exporting them. A pipeline that holds an admin password
	// holds the keys to everything that password opens, and it ends up in a CI
	// secret store, a log line and three people's shell history. A token is
	// scoped to what the job needs and can be thrown away on its own.
	Tokens []Token `yaml:"tokens"`

	// SessionTTL bounds how long an issued token is good for.
	SessionTTL time.Duration `yaml:"sessionTTL"`

	// Lockout slows password guessing down to something useless.
	Lockout Lockout `yaml:"lockout"`

	// Assertion signs people in from the EmberCORE dashboard. Off unless a
	// public key file is named.
	Assertion Assertion `yaml:"assertion"`
}

// Assertion is the dashboard sign-in. The dashboard puts a signed token in a
// request header on every request it proxies to Flow, and Flow checks it with
// the dashboard's PUBLIC key. Bearer tokens and the local users keep working
// beside it; they are the break-glass for staff and automation.
type Assertion struct {
	// PublicKeyFile is the dashboard's ES256 public key (PKIX PEM). Empty
	// leaves the whole mode off, and Flow behaves exactly as it did without
	// it. HOTLOOP_FLOW_ASSERTION_PUBLIC_KEY_FILE.
	PublicKeyFile string `yaml:"publicKeyFile"`
	// Issuer is the iss a token must carry. Default "embernet-dashboard".
	Issuer string `yaml:"issuer"`
	// Audience is the aud a token must carry, "<tenant>/<release>". Required
	// with a key: a token made for one app must open no other.
	Audience string `yaml:"audience"`
	// Header is where the token arrives. Default "X-Embernet-Assertion".
	Header string `yaml:"header"`
	// HideLogin makes the editor say it is opened from the dashboard instead
	// of offering its own sign-in form. The API's own sign-in and the bearer
	// tokens are untouched. Default true.
	HideLogin bool `yaml:"hideLogin"`
}

// On reports whether dashboard sign-in is configured.
func (a Assertion) On() bool { return a.PublicKeyFile != "" }

// Lockout bounds failed sign-ins.
type Lockout struct {
	// Attempts is how many failures one account may have from one address
	// within Window before it is locked out from that address for Duration.
	Attempts int `yaml:"attempts"`
	// PerAddress is how many failures one address may have within Window,
	// whatever account it tried, before the address is locked out.
	PerAddress int           `yaml:"perAddress"`
	Window     time.Duration `yaml:"window"`
	Duration   time.Duration `yaml:"duration"`
}

// Token is an API token. Only its hash is configured, like a password, so the
// file that grants it never holds the token itself.
type Token struct {
	// Name is what the deployment log and the audit trail call it, as
	// "token:<name>".
	Name string `yaml:"name"`
	// Hash is "sha256:" and the hex SHA-256 of the token. A token is 32 random
	// bytes, so a fast hash is the right one here: there is no weak secret for
	// a slow hash to protect. Generate both with: hotloop-flow token
	Hash string `yaml:"hash"`
	// Permissions, as for a user. A deploy token is ["flows.read", "flows.write"].
	Permissions []string `yaml:"permissions"`
	// RateLimit bounds how many MCP tool calls this token may make. Zero calls,
	// the default, is no limit at all.
	RateLimit TokenRateLimit `yaml:"rateLimit"`
}

// TokenRateLimit is a number of MCP tool calls a token may make in a window.
// The window starts with the token's first call and a call over the number is
// refused until it has passed, when the count starts again.
type TokenRateLimit struct {
	// Calls is how many calls fit in a window. Zero means no limit.
	Calls int `yaml:"calls"`
	// Per is the window, one minute when Calls is set and this is not.
	Per time.Duration `yaml:"per"`
}

// Window is the length of the window, with the default filled in.
func (r TokenRateLimit) Window() time.Duration {
	if r.Per <= 0 {
		return time.Minute
	}
	return r.Per
}

// DeployTokenName is the token HOTLOOP_FLOW_DEPLOY_TOKEN_HASH configures.
const DeployTokenName = "deploy"

// DeployTokenPermissions are what a deploy token can do: read the flows to
// diff against, and deploy. Not inject, not settings, not the deployment log's
// rollback either (that needs flows.write, which it has, and is exactly the
// thing a pipeline reverting a merge should be able to do).
var DeployTokenPermissions = []string{"flows.read", "flows.write"}

// TokenPrefix marks a Flow API token, so one pasted into the wrong place is
// recognisable for what it is.
const TokenPrefix = "hlf_"

// NewToken makes an API token and the hash to configure for it.
func NewToken() (token, hash string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", fmt.Errorf("generating a token: %w", err)
	}
	token = TokenPrefix + hex.EncodeToString(b[:])
	return token, HashToken(token), nil
}

// HashToken is the configured form of a token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// FindToken returns the configured token a bearer token belongs to. Every
// configured hash is compared, in constant time, whether or not an earlier one
// matched, so the time it takes says nothing about which token came close.
func (c *Config) FindToken(token string) (Token, bool) {
	if !strings.HasPrefix(token, TokenPrefix) {
		return Token{}, false
	}
	want := []byte(HashToken(token))
	var found Token
	ok := false
	for _, t := range c.Auth.Tokens {
		if subtle.ConstantTimeCompare([]byte(t.Hash), want) == 1 {
			found, ok = t, true
		}
	}
	return found, ok
}

// User is a local account.
type User struct {
	Username string `yaml:"username"`
	// PasswordHash is a bcrypt hash. Plaintext passwords are refused, so a
	// ConfigMap can never contain one by accident.
	PasswordHash string `yaml:"passwordHash"`
	// Permissions is "*" for full access, or a list such as ["flows.read"].
	Permissions []string `yaml:"permissions"`
}

// Runtime tunes the scheduler.
type Runtime struct {
	InboxCapacity int           `yaml:"inboxCapacity"`
	Overflow      string        `yaml:"overflow"`
	BlockTimeout  time.Duration `yaml:"blockTimeout"`
	CloseTimeout  time.Duration `yaml:"closeTimeout"`
}

// Store is the one SQLite file behind persistent context and durable wires.
type Store struct {
	// Path is the database file. Empty means state.db in the data directory,
	// which is the PVC; anywhere else has to be a path that survives a restart
	// too, or the point is lost.
	Path string `yaml:"path"`

	// Synchronous is "normal" or "full". Normal does not fsync every commit: a
	// commit survives the process being killed, and only a power cut can lose
	// the last few. Full fsyncs every commit, and wears an SD card for it.
	Synchronous string `yaml:"synchronous"`

	Context StoreContext `yaml:"context"`
	Durable StoreDurable `yaml:"durable"`
}

// StoreContext is persistent flow, global and node context.
type StoreContext struct {
	// Persist keeps context across restarts. Off, context is memory only, as in
	// a fresh Node-RED.
	Persist bool `yaml:"persist"`

	// FlushInterval is how long a changed value waits before it is written. A
	// kill -9 can lose this much. Zero writes every change before the call
	// returns.
	FlushInterval time.Duration `yaml:"flushInterval"`
}

// StoreDurable is the disk behind durable wires.
type StoreDurable struct {
	// MaxBytes is the disk quota for every durable wire together. When it is
	// full the receiving node's overflow policy decides what gives.
	MaxBytes int64 `yaml:"maxBytes"`

	// AckFlush is how long a message a target has taken waits to be marked done
	// on disk. Marks are written together, which saves writes. A kill -9 can send
	// the messages inside the window a second time. Zero marks each message
	// before the next is sent, so a kill can repeat at most the one in flight,
	// at a write per message.
	AckFlush time.Duration `yaml:"ackFlush"`
}

// DefaultDiscoveryCIDRs are the networks the scan nodes may probe when nobody
// has named any: the private ranges a plant floor lives on (RFC 1918, the shared
// 100.64.0.0/10 range overlay networks use, and IPv6 unique local) and this
// machine itself. Nothing public is on it, so a flow cannot aim a scan at the
// internet, and an operator who names their own networks replaces it.
func DefaultDiscoveryCIDRs() []string {
	return []string{
		"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10",
		"fc00::/7", "127.0.0.0/8", "::1/128",
	}
}

// DefaultExecCommands are the field tools an operator usually names when turning the exec node on, which ships off: the field tools a plant flow reaches for, each matched on the
// resolved path of the one on the PATH. There is no shell in the list, so none
// of them can be chained into an arbitrary command, and an operator who names
// their own commands replaces it.
func DefaultExecCommands() []string {
	return []string{
		"ping", "curl", "mbpoll", "snmpget", "snmpset", "snmpwalk", "date", "hostname",
		"uname", "uptime", "df", "free", "ls", "cat", "grep", "jq", "echo", "true",
	}
}

// Discovery gates the network discovery nodes.
type Discovery struct {
	Enabled bool `yaml:"enabled"`
	// AllowedCIDRs bounds what the scan nodes may probe. This is a plant-floor
	// inventory tool, not a scanner somebody can aim anywhere from an edit
	// dialog, so an empty list with discovery enabled is a configuration error
	// rather than "scan everything".
	AllowedCIDRs []string `yaml:"allowedCIDRs"`
}

// Exec gates the exec node.
//
// Off by default, and an operator turns it on by naming the commands a flow may
// run (DefaultExecCommands is the usual starting list). An enabled node with no
// allowed commands is a configuration error rather than "anything goes". In Node-RED nothing sits
// between "can edit a flow" and "can run any command": the exec node runs
// whatever it is given, through a shell. Put that behind a default with no
// authentication and you get CVE-2025-41656, Pilz shipping Node-RED on a
// device where anyone on the network could run commands. This is the thing
// that sits in between.
type Exec struct {
	Enabled bool `yaml:"enabled"`
	// AllowedCommands lists what a flow may run. Entries are matched on the
	// resolved absolute path, so naming "curl" allows the curl on the PATH at
	// the time and not whatever a later mount puts in front of it.
	AllowedCommands []string `yaml:"allowedCommands"`
}

// Files bounds where the file nodes may read and write.
//
// Unlike the exec node this is on by default, scoped to the data directory. A
// flow reading and writing under its own PVC is the ordinary case; reaching
// outside it is not, and Node-RED's file nodes taking any path is what makes
// "can edit a flow" mean "can read any file this process can".
type Files struct {
	// AllowedPaths are extra directory trees on top of the data directory.
	AllowedPaths []string `yaml:"allowedPaths"`
}

// Secrets bounds where a node may read a secret from a file: a TLS
// certificate, key or CA, or a password kept in a file.
//
// Separate from Files because the two are read for different reasons. A file
// node puts what it reads into a message, which a flow can send anywhere. A
// secret goes into a connection and nowhere else. Mount a Kubernetes Secret
// here and the TLS config can use the key without any flow being able to
// read it.
type Secrets struct {
	// AllowedPaths are extra directory trees on top of the data directory.
	AllowedPaths []string `yaml:"allowedPaths"`
}

// History controls the deployment log under data.dir/deployments.
type History struct {
	// Retain is how many deployment records are kept. Zero keeps every one,
	// which is a decision about disk space, not about safety: each record is a
	// copy of the flow file plus the encrypted credentials.
	Retain int `yaml:"retain"`

	// Git mirrors every deployment to a repository. Off unless a URL is set.
	Git GitMirror `yaml:"git"`
}

// GitMirror pushes each deployment to a git repository as a commit authored by
// the deployer.
type GitMirror struct {
	// URL is the repository, http:// or https://. Empty turns the mirror off.
	URL string `yaml:"url"`
	// Branch Flow commits to, and nothing else should. Defaults to main.
	Branch string `yaml:"branch"`
	// Path of the flow file in the repository. Defaults to flows.json.
	Path string `yaml:"path"`
	// EmailDomain makes each deployer's commit email: dana@<domain>.
	// Defaults to flow.invalid, which is reserved and can never reach anybody.
	EmailDomain string `yaml:"emailDomain"`
	// Username for HTTP basic auth. Not a secret, so the file may carry it.
	Username string `yaml:"username"`
	// Password is the access token. Environment only, from a Secret, never
	// the file: HOTLOOP_FLOW_GIT_PASSWORD.
	Password string `yaml:"-"`
}

// Logging controls the runtime log.
type Logging struct {
	Level  string `yaml:"level"`
	Format string `yaml:"format"` // text or json
}

// Metrics controls the Prometheus endpoint.
type Metrics struct {
	Enabled bool   `yaml:"enabled"`
	Path    string `yaml:"path"`
}

// Default returns the configuration used when nothing is specified.
func Default() Config {
	return Config{
		Server: Server{
			Host:      "0.0.0.0",
			Port:      1880,
			AdminRoot: "/",
			HTTPRoot:  "/",
			// Generous read timeout: a deploy of a large flow over a slow edge
			// link is legitimate. Write timeout is zero because the comms
			// websocket is long-lived and a deadline would cut it.
			ReadTimeout:     60 * time.Second,
			WriteTimeout:    0,
			ShutdownTimeout: 20 * time.Second,
			MaxRequestBytes: 32 << 20, // 32 MiB
		},
		Data: Data{
			Dir:               "/data",
			FlowFile:          "flows.json",
			CredentialsFile:   "credentials.json",
			BackupGenerations: 3,
		},
		Auth: Auth{
			Enabled:    true,
			Assertion:  Assertion{Issuer: assertion.DefaultIssuer, Header: assertion.DefaultHeader, HideLogin: true},
			SessionTTL: 7 * 24 * time.Hour,
			Lockout: Lockout{
				Attempts: 5, PerAddress: 20,
				Window: 15 * time.Minute, Duration: 15 * time.Minute,
			},
		},
		Runtime: Runtime{
			InboxCapacity: 1024,
			Overflow:      "block",
			BlockTimeout:  30 * time.Second,
			CloseTimeout:  15 * time.Second,
		},
		Store: Store{
			Synchronous: "normal",
			Context:     StoreContext{Persist: true, FlushInterval: 30 * time.Second},
			Durable:     StoreDurable{MaxBytes: 256 << 20, AckFlush: 100 * time.Millisecond},
		},
		Writes:    Writes{Enabled: true},
		Logging:   Logging{Level: "info", Format: "text"},
		Metrics:   Metrics{Enabled: true, Path: "/metrics"},
		History:   History{Retain: 100},
		Audit:     Audit{MaxBytes: 16 << 20, Keep: 4},
		Tests:     Tests{Gate: true, Timeout: 2 * time.Minute},
		Discovery: Discovery{Enabled: true, AllowedCIDRs: DefaultDiscoveryCIDRs()},
		Exec:      Exec{Enabled: false},
		Plugins:   Plugins{MaxMemoryMiB: 64, MaxTimeout: 5 * time.Second},
		Failover:  Failover{Name: "flow", TTL: 15 * time.Second, WriteMargin: 5 * time.Second},
		Trace: Trace{
			Enabled: true, Traces: 256, MaxHops: 512, MaxMessageBytes: 16 << 10, MaxBytes: 16 << 20, PerSecond: 1000,
			OTLP: OTLP{ServiceName: "hotloop-flow", Interval: 2 * time.Second},
		},
	}
}

// Load reads a configuration file, applies environment overrides and validates
// the result. An empty path uses the defaults plus the environment.
func Load(path string) (Config, error) {
	cfg := Default()

	if path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return cfg, fmt.Errorf("reading %s: %w", path, err)
		}
		// KnownFields makes a typo in a ConfigMap a startup failure instead of
		// a setting that silently does nothing. An operator who misspells
		// "credentialSecret" should find out immediately, not when they
		// discover the credential file is plaintext.
		dec := yaml.NewDecoder(strings.NewReader(string(data)))
		dec.KnownFields(true)
		if err := dec.Decode(&cfg); err != nil {
			return cfg, fmt.Errorf("parsing %s: %w", path, err)
		}
	}

	applyEnv(&cfg)

	if err := cfg.Validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// applyEnv overlays HOTLOOP_FLOW_* environment variables.
//
// Environment beats file so that a Helm chart can put non-secret settings in a
// ConfigMap and inject the secret ones from a Secret, which is the only sane
// split in Kubernetes.
func applyEnv(cfg *Config) {
	envStr("HOTLOOP_FLOW_HOST", &cfg.Server.Host)
	envInt("HOTLOOP_FLOW_PORT", &cfg.Server.Port)
	envStr("HOTLOOP_FLOW_ADMIN_ROOT", &cfg.Server.AdminRoot)
	envStr("HOTLOOP_FLOW_HTTP_ROOT", &cfg.Server.HTTPRoot)

	envStr("HOTLOOP_FLOW_DATA_DIR", &cfg.Data.Dir)
	envStr("HOTLOOP_FLOW_FLOW_FILE", &cfg.Data.FlowFile)
	envStr("HOTLOOP_FLOW_CREDENTIAL_SECRET", &cfg.Data.CredentialSecret)

	envInt("HOTLOOP_FLOW_INBOX_CAPACITY", &cfg.Runtime.InboxCapacity)
	envStr("HOTLOOP_FLOW_OVERFLOW", &cfg.Runtime.Overflow)

	envStr("HOTLOOP_FLOW_TRACE_OTLP_ENDPOINT", &cfg.Trace.OTLP.Endpoint)
	// Headers for a hosted collector are usually an API key, which has no
	// business in a ConfigMap, so they can come from a Secret as
	// Name=value pairs separated by commas. Whatever the file says for the same
	// header, this wins.
	if v := os.Getenv("HOTLOOP_FLOW_TRACE_OTLP_HEADERS"); v != "" {
		if cfg.Trace.OTLP.Headers == nil {
			cfg.Trace.OTLP.Headers = map[string]string{}
		}
		for _, pair := range strings.Split(v, ",") {
			if name, value, ok := strings.Cut(pair, "="); ok && strings.TrimSpace(name) != "" {
				cfg.Trace.OTLP.Headers[strings.TrimSpace(name)] = strings.TrimSpace(value)
			}
		}
	}
	envStr("HOTLOOP_FLOW_STORE_PATH", &cfg.Store.Path)
	envStr("HOTLOOP_FLOW_STORE_SYNCHRONOUS", &cfg.Store.Synchronous)
	if v, ok := os.LookupEnv("HOTLOOP_FLOW_CONTEXT_PERSIST"); ok && v != "" {
		cfg.Store.Context.Persist = envBool("HOTLOOP_FLOW_CONTEXT_PERSIST")
	}
	if v := os.Getenv("HOTLOOP_FLOW_CONTEXT_FLUSH_INTERVAL"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Store.Context.FlushInterval = d
		}
	}
	if v, ok := os.LookupEnv("HOTLOOP_FLOW_DURABLE_ACK_FLUSH"); ok && v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Store.Durable.AckFlush = d
		}
	}
	if v := os.Getenv("HOTLOOP_FLOW_DURABLE_MAX_BYTES"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			cfg.Store.Durable.MaxBytes = n
		}
	}

	envStr("HOTLOOP_FLOW_LOG_LEVEL", &cfg.Logging.Level)
	envStr("HOTLOOP_FLOW_LOG_FORMAT", &cfg.Logging.Format)

	// A single admin account can be supplied entirely from the environment,
	// which is what makes a first-run container usable without mounting a file.
	user := os.Getenv("HOTLOOP_FLOW_ADMIN_USER")
	hash := os.Getenv("HOTLOOP_FLOW_ADMIN_PASSWORD_HASH")
	if user != "" && hash != "" {
		cfg.Auth.Users = append(cfg.Auth.Users, User{
			Username:     user,
			PasswordHash: hash,
			Permissions:  []string{"*"},
		})
	}

	envStr("HOTLOOP_FLOW_ASSERTION_PUBLIC_KEY_FILE", &cfg.Auth.Assertion.PublicKeyFile)
	envStr("HOTLOOP_FLOW_ASSERTION_ISSUER", &cfg.Auth.Assertion.Issuer)
	envStr("HOTLOOP_FLOW_ASSERTION_AUDIENCE", &cfg.Auth.Assertion.Audience)
	envStr("HOTLOOP_FLOW_ASSERTION_HEADER", &cfg.Auth.Assertion.Header)
	if v, ok := os.LookupEnv("HOTLOOP_FLOW_ASSERTION_HIDE_LOGIN"); ok && v != "" {
		cfg.Auth.Assertion.HideLogin = envBool("HOTLOOP_FLOW_ASSERTION_HIDE_LOGIN")
	}

	envStr("HOTLOOP_FLOW_GIT_URL", &cfg.History.Git.URL)
	envStr("HOTLOOP_FLOW_GIT_USERNAME", &cfg.History.Git.Username)
	envStr("HOTLOOP_FLOW_GIT_PASSWORD", &cfg.History.Git.Password)

	// A deploy token for CI, from a Secret, without a config file.
	if h := os.Getenv("HOTLOOP_FLOW_DEPLOY_TOKEN_HASH"); h != "" {
		cfg.Auth.Tokens = append(cfg.Auth.Tokens, Token{
			Name: DeployTokenName, Hash: h, Permissions: append([]string(nil), DeployTokenPermissions...),
		})
	}

	if os.Getenv("HOTLOOP_FLOW_WRITES_ENABLED") != "" {
		cfg.Writes.Enabled = envBool("HOTLOOP_FLOW_WRITES_ENABLED")
	}
	if os.Getenv("HOTLOOP_FLOW_TESTS_GATE") != "" {
		cfg.Tests.Gate = envBool("HOTLOOP_FLOW_TESTS_GATE")
	}
	if envBool("HOTLOOP_FLOW_INSECURE") {
		cfg.Auth.Enabled = false
		cfg.Auth.Insecure = true
	}
	if envBool("HOTLOOP_FLOW_ALLOW_PLAINTEXT_CREDENTIALS") {
		cfg.Data.AllowPlaintextCredentials = true
	}
	if os.Getenv("HOTLOOP_FLOW_DISCOVERY_ENABLED") != "" {
		cfg.Discovery.Enabled = envBool("HOTLOOP_FLOW_DISCOVERY_ENABLED")
	}
	if v := os.Getenv("HOTLOOP_FLOW_DISCOVERY_CIDRS"); v != "" {
		cfg.Discovery.AllowedCIDRs = splitList(v)
	}
	envStr("HOTLOOP_FLOW_FAILOVER_URL_FILE", &cfg.Failover.URLFile)
	envStr("HOTLOOP_FLOW_FAILOVER_NAME", &cfg.Failover.Name)
	envStr("HOTLOOP_FLOW_FAILOVER_HOLDER", &cfg.Failover.Holder)
	envDuration("HOTLOOP_FLOW_FAILOVER_TTL", &cfg.Failover.TTL)
	envDuration("HOTLOOP_FLOW_FAILOVER_RENEW_EVERY", &cfg.Failover.RenewEvery)
	envDuration("HOTLOOP_FLOW_FAILOVER_WRITE_MARGIN", &cfg.Failover.WriteMargin)
	envStr("HOTLOOP_FLOW_STATIONS_DASHBOARD_URL", &cfg.Stations.DashboardURL)
	envStr("HOTLOOP_FLOW_STATIONS_TENANT", &cfg.Stations.Tenant)
	envStr("HOTLOOP_FLOW_STATIONS_DASHBOARD_TOKEN_FILE", &cfg.Stations.DashboardTokenFile)
	envStr("HOTLOOP_FLOW_STATIONS_DEPLOY_TOKEN_FILE", &cfg.Stations.DeployTokenFile)
	envStr("HOTLOOP_FLOW_PLUGINS_DIR", &cfg.Plugins.Dir)
	if v := os.Getenv("HOTLOOP_FLOW_PLUGIN_TRUSTED_KEYS"); v != "" {
		cfg.Plugins.TrustedKeys = splitList(v)
	}
	// name=cap,cap;name=cap
	if v := os.Getenv("HOTLOOP_FLOW_PLUGIN_GRANTS"); v != "" {
		cfg.Plugins.Grants = map[string][]string{}
		for _, entry := range strings.Split(v, ";") {
			if name, caps, ok := strings.Cut(entry, "="); ok && strings.TrimSpace(name) != "" {
				cfg.Plugins.Grants[strings.TrimSpace(name)] = splitList(caps)
			}
		}
	}
	envInt("HOTLOOP_FLOW_PLUGIN_MAX_MEMORY_MIB", &cfg.Plugins.MaxMemoryMiB)
	if v := os.Getenv("HOTLOOP_FLOW_PLUGIN_MAX_TIMEOUT"); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			cfg.Plugins.MaxTimeout = d
		}
	}
	if os.Getenv("HOTLOOP_FLOW_EXEC_ENABLED") != "" {
		cfg.Exec.Enabled = envBool("HOTLOOP_FLOW_EXEC_ENABLED")
	}
	if v := os.Getenv("HOTLOOP_FLOW_EXEC_ALLOWED_COMMANDS"); v != "" {
		cfg.Exec.AllowedCommands = splitList(v)
	}
	if v := os.Getenv("HOTLOOP_FLOW_FILE_ALLOWED_PATHS"); v != "" {
		cfg.Files.AllowedPaths = splitList(v)
	}
	if v := os.Getenv("HOTLOOP_FLOW_SECRET_ALLOWED_PATHS"); v != "" {
		cfg.Secrets.AllowedPaths = splitList(v)
	}
}

func envStr(key string, dst *string) {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		*dst = v
	}
}

func envDuration(key string, dst *time.Duration) {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			*dst = d
		}
	}
}

func envInt(key string, dst *int) {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			*dst = n
		}
	}
}

// envBool treats only the explicit affirmatives as true, so HOTLOOP_FLOW_INSECURE=0
// or =false does not disable authentication by accident.
func envBool(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

func splitList(v string) []string {
	parts := strings.Split(v, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ErrInsecure is returned when authentication is disabled without the explicit
// opt-out. It is a distinct type so main can print the remedy rather than a
// bare error.
type ErrInsecure struct{ Reason string }

func (e *ErrInsecure) Error() string {
	return "refusing to start: " + e.Reason
}

// Validate checks the configuration and refuses the dangerous combinations.
func (c *Config) Validate() error {
	if c.Server.Port < 1 || c.Server.Port > 65535 {
		return fmt.Errorf("server.port %d is not a valid port", c.Server.Port)
	}
	if !strings.HasPrefix(c.Server.AdminRoot, "/") {
		return fmt.Errorf("server.adminRoot %q must start with /", c.Server.AdminRoot)
	}
	if !strings.HasPrefix(c.Server.HTTPRoot, "/") {
		return fmt.Errorf("server.httpRoot %q must start with /", c.Server.HTTPRoot)
	}
	if c.Data.Dir == "" {
		return fmt.Errorf("data.dir is empty")
	}
	if c.Data.BackupGenerations < 0 {
		return fmt.Errorf("data.backupGenerations must not be negative")
	}
	if lo := c.Auth.Lockout; lo.Attempts < 1 || lo.PerAddress < lo.Attempts || lo.Window <= 0 || lo.Duration <= 0 {
		return fmt.Errorf("auth.lockout needs attempts of at least 1, perAddress of at least attempts, " +
			"and a window and duration above zero; there is no setting that turns it off")
	}
	if c.Audit.MaxBytes < 4096 {
		return fmt.Errorf("audit.maxBytes must be at least 4096; a trail that rotates on every line is no trail")
	}
	if c.Audit.Keep < 1 {
		return fmt.Errorf("audit.keep must be at least 1")
	}
	if c.History.Retain < 0 {
		return fmt.Errorf("history.retain must not be negative; 0 keeps every deployment")
	}
	if f := c.Failover; f.Enabled() {
		if f.TTL <= 0 || f.WriteMargin <= 0 || f.WriteMargin >= f.TTL {
			return fmt.Errorf("failover.writeMargin must be above zero and less than failover.ttl, or the holder could never write")
		}
		if f.Name == "" {
			return fmt.Errorf("failover.name must not be empty")
		}
		renew := f.RenewEvery
		if renew <= 0 {
			renew = f.TTL / 3
		}
		if renew+2*time.Second >= f.TTL-f.WriteMargin {
			return fmt.Errorf("failover.ttl %s with a write margin of %s and renewals every %s leaves the holder under its margin between renewals; make the ttl longer, or the renewal faster", f.TTL, f.WriteMargin, renew)
		}
	}
	if st := c.Stations; !st.Enabled() && (st.DashboardURL != "" || st.Tenant != "" || st.DashboardTokenFile != "" || st.DeployTokenFile != "") {
		return fmt.Errorf("stations needs dashboardUrl, tenant, dashboardTokenFile and deployTokenFile together; a push to stations needs all four")
	}
	if c.Plugins.MaxMemoryMiB < 1 || c.Plugins.MaxMemoryMiB > 4095 {
		return fmt.Errorf("plugins.maxMemoryMiB must be between 1 and 4095; a WebAssembly memory can't be larger than 4 GiB")
	}
	if c.Plugins.MaxTimeout <= 0 {
		return fmt.Errorf("plugins.maxTimeout must be above zero")
	}
	if c.Tests.Timeout <= 0 {
		return fmt.Errorf("tests.timeout must be above zero; it's how long a run of the flow tests may take")
	}

	if c.Trace.Traces < 1 || c.Trace.MaxHops < 1 || c.Trace.MaxMessageBytes < 1 || c.Trace.MaxBytes < 1 {
		return fmt.Errorf("trace.traces, trace.maxHops, trace.maxMessageBytes and trace.maxBytes must each be at least 1; " +
			"to turn tracing off, set trace.enabled to false")
	}
	if c.Trace.PerSecond < 0 {
		return fmt.Errorf("trace.perSecond must not be negative; 0 traces every message")
	}
	if ep := c.Trace.OTLP.Endpoint; ep != "" {
		if u, err := url.Parse(ep); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("trace.otlp.endpoint %q is not an http or https address like http://collector:4318", ep)
		}
		if c.Trace.OTLP.Interval <= 0 {
			return fmt.Errorf("trace.otlp.interval must be above zero")
		}
	}

	switch c.Runtime.Overflow {
	case "block", "drop-newest", "drop-oldest", "error":
	default:
		return fmt.Errorf("runtime.overflow %q is not one of block, drop-newest, drop-oldest, error",
			c.Runtime.Overflow)
	}
	if c.Runtime.InboxCapacity < 1 {
		return fmt.Errorf("runtime.inboxCapacity must be at least 1")
	}

	switch c.Store.Synchronous {
	case "normal", "full":
	default:
		return fmt.Errorf("store.synchronous %q is not normal or full", c.Store.Synchronous)
	}
	if c.Store.Context.FlushInterval < 0 {
		return fmt.Errorf("store.context.flushInterval must not be negative; 0 writes every change at once")
	}
	if c.Store.Durable.AckFlush < 0 {
		return fmt.Errorf("store.durable.ackFlush must not be negative; 0 marks each message before the next is sent")
	}
	if c.Store.Durable.MaxBytes < 1<<20 {
		return fmt.Errorf("store.durable.maxBytes must be at least 1 MiB")
	}

	switch c.Logging.Level {
	case "error", "warn", "info", "debug", "trace":
	default:
		return fmt.Errorf("logging.level %q is not one of error, warn, info, debug, trace", c.Logging.Level)
	}
	switch c.Logging.Format {
	case "text", "json":
	default:
		return fmt.Errorf("logging.format %q is not text or json", c.Logging.Format)
	}

	// Authentication. This is the check that exists because Node-RED does not
	// have it: CVE-2025-41656 is a vendor shipping Node-RED at that default,
	// and anyone who could reach the device could run commands on it.
	if !c.Auth.Enabled && !c.Auth.Insecure {
		return &ErrInsecure{Reason: "authentication is disabled. " +
			"Anyone who can reach this port can deploy a flow, and a flow can run commands. " +
			"Set HOTLOOP_FLOW_INSECURE=true to override this on a trusted, isolated network."}
	}
	if c.Auth.Enabled && len(c.Auth.Users) == 0 {
		return &ErrInsecure{Reason: "authentication is enabled but no users are configured. " +
			"Set auth.users in the config file, or HOTLOOP_FLOW_ADMIN_USER and " +
			"HOTLOOP_FLOW_ADMIN_PASSWORD_HASH in the environment. " +
			"Generate a hash with: hotloop-flow hash-password"}
	}
	for i, u := range c.Auth.Users {
		if u.Username == "" {
			return fmt.Errorf("auth.users[%d] has no username", i)
		}
		if u.PasswordHash == "" {
			return fmt.Errorf("auth.users[%d] (%s) has no passwordHash", i, u.Username)
		}
		// Refuse anything that is not a bcrypt hash, so a plaintext password
		// cannot end up in a ConfigMap by accident. bcrypt.Cost parses the
		// prefix and fails on anything else.
		if _, err := bcrypt.Cost([]byte(u.PasswordHash)); err != nil {
			return fmt.Errorf("auth.users[%d] (%s): passwordHash is not a bcrypt hash. "+
				"Generate one with: hotloop-flow hash-password", i, u.Username)
		}
	}

	// Dashboard sign-in. A key that can't be read or isn't the right kind is a
	// refusal to start, not a Flow that quietly signs nobody in, and an
	// audience is required because without one a token made for any other app
	// would open this one.
	if a := c.Auth.Assertion; a.On() {
		if a.Audience == "" {
			return fmt.Errorf("auth.assertion.publicKeyFile is set but auth.assertion.audience is not. " +
				"Set it to <tenant>/<release>, or HOTLOOP_FLOW_ASSERTION_AUDIENCE")
		}
		if a.Header == "" {
			return fmt.Errorf("auth.assertion.header is empty")
		}
		if _, err := assertion.Load(a.PublicKeyFile, a.Issuer, a.Audience); err != nil {
			return fmt.Errorf("auth.assertion: %w", err)
		}
	}

	// API tokens. Hashes only, same reasoning as passwords: the file that
	// grants a token must never be enough to use it.
	seen := map[string]bool{}
	for i, t := range c.Auth.Tokens {
		if !tokenName.MatchString(t.Name) {
			return fmt.Errorf("auth.tokens[%d]: name %q must be letters, digits, dots, dashes or underscores", i, t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("auth.tokens[%d]: there are two tokens called %q, and the deployment log couldn't tell them apart", i, t.Name)
		}
		seen[t.Name] = true
		if !tokenHash.MatchString(t.Hash) {
			return fmt.Errorf("auth.tokens[%d] (%s): hash is not a token hash. "+
				"Generate a token and its hash with: hotloop-flow token", i, t.Name)
		}
		if len(t.Permissions) == 0 {
			return fmt.Errorf("auth.tokens[%d] (%s) has no permissions; a deploy token is [flows.read, flows.write]", i, t.Name)
		}
		if t.RateLimit.Calls < 0 || t.RateLimit.Per < 0 {
			return fmt.Errorf("auth.tokens[%d] (%s): rateLimit can't be negative", i, t.Name)
		}
		if t.RateLimit.Calls == 0 && t.RateLimit.Per != 0 {
			return fmt.Errorf("auth.tokens[%d] (%s): rateLimit has a window and no calls, which limits nothing. Set rateLimit.calls, or take rateLimit out", i, t.Name)
		}
	}

	// Credentials at rest.
	if c.Data.CredentialSecret == "" && !c.Data.AllowPlaintextCredentials {
		return &ErrInsecure{Reason: "no credential secret is set, so node credentials " +
			"would be written to disk in plaintext. " +
			"Set data.credentialSecret or HOTLOOP_FLOW_CREDENTIAL_SECRET, " +
			"or set HOTLOOP_FLOW_ALLOW_PLAINTEXT_CREDENTIALS=true if this instance holds no secrets."}
	}

	// Discovery.
	if c.Discovery.Enabled && len(c.Discovery.AllowedCIDRs) == 0 {
		return fmt.Errorf("discovery.enabled is true but discovery.allowedCIDRs is empty; " +
			"list the networks the scan nodes may probe, or disable discovery")
	}

	// The exec node. Same shape as discovery and for the same reason: an empty
	// allowlist read permissively is how a narrow capability becomes a shell.
	if c.Exec.Enabled && len(c.Exec.AllowedCommands) == 0 {
		return fmt.Errorf("exec.enabled is true but exec.allowedCommands is empty; " +
			"list the commands a flow may run, or disable the exec node")
	}

	return nil
}

var (
	tokenName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	tokenHash = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// PluginsDir is where plugin directories are read from.
func (c *Config) PluginsDir() string {
	if c.Plugins.Dir != "" {
		return c.Plugins.Dir
	}
	return filepath.Join(c.Data.Dir, "plugins")
}

// FlowPath is the absolute path to the flow file.
func (c *Config) FlowPath() string { return filepath.Join(c.Data.Dir, c.Data.FlowFile) }

// CredentialsPath is the absolute path to the credential store.
func (c *Config) CredentialsPath() string {
	return filepath.Join(c.Data.Dir, c.Data.CredentialsFile)
}

// StorePath is the state database: persistent context and durable wires.
func (c *Config) StorePath() string {
	if c.Store.Path != "" {
		return c.Store.Path
	}
	return filepath.Join(c.Data.Dir, "state.db")
}

// AuditPath is where the audit trail lives.
func (c *Config) AuditPath() string { return filepath.Join(c.Data.Dir, "audit.log") }

// InstrumentsPath is where the per-instrument write switches are kept.
func (c *Config) InstrumentsPath() string { return filepath.Join(c.Data.Dir, "instrument-writes.json") }

// SessionsPath is where sign-in sessions are kept across restarts.
func (c *Config) SessionsPath() string { return filepath.Join(c.Data.Dir, "sessions.json") }

// HistoryDir is where the deployment log lives.
func (c *Config) HistoryDir() string { return filepath.Join(c.Data.Dir, "deployments") }

// TestsPath is the flow test suite, next to the flow file it tests and named
// after it: flows.json's is flows.test.yaml.
func (c *Config) TestsPath() string {
	return strings.TrimSuffix(c.FlowPath(), filepath.Ext(c.FlowPath())) + ".test.yaml"
}

// Addr is the listen address.
func (c *Config) Addr() string { return fmt.Sprintf("%s:%d", c.Server.Host, c.Server.Port) }

// FindUser returns a configured user by name.
func (c *Config) FindUser(username string) (User, bool) {
	for _, u := range c.Auth.Users {
		if u.Username == username {
			return u, true
		}
	}
	return User{}, false
}

// Allows reports whether a user holds a permission. "*" grants everything.
func (u User) Allows(perm string) bool {
	for _, p := range u.Permissions {
		if p == "*" || p == perm {
			return true
		}
		// A prefix grant such as "flows.*" covers "flows.write".
		if strings.HasSuffix(p, ".*") && strings.HasPrefix(perm, strings.TrimSuffix(p, "*")) {
			return true
		}
	}
	return false
}

// HashPassword produces a bcrypt hash for the hash-password command.
func HashPassword(plain string) (string, error) {
	if len(plain) < 8 {
		return "", fmt.Errorf("password must be at least 8 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// CheckPassword verifies a plaintext password against a stored hash in constant
// time.
func CheckPassword(hash, plain string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(plain)) == nil
}
