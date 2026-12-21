// The admin API client.
//
// Deliberately dependency-free. The dashboard's proxy enforces a CSP that blocks
// every external host, and an edge box has no internet, so anything not bundled
// simply would not load.

import type { WireProblem } from './wiretypes';
import type { FlowEntry } from './graph';
import { tr, serverText } from './i18n.svelte';

/**
 * A node type, as served by GET /nodes.
 *
 * This mirrors node.Descriptor in Go exactly. It is the entire contract between
 * the runtime and the editor: there is no per-node HTML anywhere, so a node type
 * that declares itself correctly here gets a working edit dialog with no
 * front-end change at all.
 */
export interface Descriptor {
  type: string;
  category: string;
  color: string;
  icon: string;
  inputs: number;
  outputs: number;
  /** Names a property that determines the output count, e.g. a Switch node's rules. */
  outputsProp?: string;
  /** Names the property used as the node's canvas label. */
  labelProp?: string;
  paletteLabel?: string;
  align?: string;
  isConfig?: boolean;
  hasButton?: boolean;
  /** Named ports of a node that runs in a diagram. "@prop" lists more from a property; a trailing "?" is optional. */
  inputPorts?: string[];
  outputPorts?: string[];
  inputLabels?: string[];
  outputLabels?: string[];
  props?: PropDef[];
  help?: string;
  compatibility: { level: string; notes?: string; unsupportedProps?: string[] };
}

export interface PropDef {
  name: string;
  label?: string;
  kind: string;
  default?: unknown;
  required?: boolean;
  placeholder?: string;
  help?: string;
  options?: { value: unknown; label: string }[];
  /** Narrows the type selector for a typedInput. */
  typedInputTypes?: string[];
  /**
   * Names the companion property holding the selected type for a typedInput.
   * Node-RED spells these inconsistently — pt, tot, vt — so it is explicit.
   */
  typeProp?: string;
  fields?: PropDef[];
  configType?: string;
  language?: string;
}

export interface NodeStat {
  nodeId: string;
  type: string;
  received: number;
  sent: number;
  errors: number;
  dropped: number;
  blocked: number;
  queueLen: number;
  queueCap: number;
  queueHigh: number;
}

export interface Settings {
  version: string;
  adminRoot: string;
  runtime: { inboxCapacity: number; overflow: string };
  /** sso: the EmberCORE dashboard signed this request in, so there is nothing to sign out of. */
  /** user: who is signed in (the dashboard person's address, or a local account), empty when there is no login. */
  auth: { enabled: boolean; sso?: boolean; user?: string };
  discovery: { enabled: boolean };
  metrics: { enabled: boolean; path: string };
}

export interface RuntimeEvent {
  topic: string;
  data: Record<string, unknown>;
  at: string;
}

/** One entry in the deployment log, as GET /deployments lists it. */
export interface Deployment {
  seq: number;
  kind: 'deploy' | 'rollback' | 'baseline';
  rev: string;
  parentRev?: string;
  user?: string;
  remote?: string;
  note?: string;
  time: string;
  rollbackOf?: number;
}

/** A property that differs, from the engine's semantic diff. */
export interface DiffProp {
  path: string;
  old?: unknown;
  new?: unknown;
  hasOld: boolean;
  hasNew: boolean;
  secret?: boolean;
}

/** One node, tab, subflow or group that differs. */
export interface DiffEntry {
  id: string;
  type: string;
  name?: string;
  z?: string;
  kind: 'added' | 'removed' | 'changed' | 'moved';
  props?: DiffProp[];
  wires?: { port: number; to: string; added: boolean }[];
  layout?: DiffProp[];
}

/** A semantic diff, structured and as the text a person reads. */
export interface DiffResult {
  from: string;
  to: string;
  entries: DiffEntry[];
  summary: { added: number; removed: number; changed: number; moved: number };
  text: string;
}

/** One reason a flow test didn't pass. */
export interface TestProblem {
  expect?: number;
  /** The node it's about, for the canvas to mark. */
  node?: string;
  message: string;
}

/** One flow test's outcome. */
export interface TestResult {
  name: string;
  status: 'pass' | 'fail' | 'error';
  seconds: number;
  problems?: TestProblem[];
  log?: string[];
  /** The nodes the test put messages into and watched. */
  nodes?: string[];
}

/** A run of the suite, as the engine reports it. */
export interface TestReport {
  file?: string;
  tests: TestResult[] | null;
  passed: number;
  failed: number;
  errored: number;
  seconds: number;
}

export interface DeployResult {
  rev: string;
  deployment?: number;
  warnings?: string[];
  failures?: { id: string; type: string; error: string }[];
}

const TOKEN_KEY = 'hotloop-flow.token';

export class ApiError extends Error {
  /** The whole error body, for the answers that carry more than a message. */
  body: Record<string, unknown> = {};

  constructor(readonly status: number, message: string, readonly mfaRequired = false) {
    // The runtime answers in English. What is shown is what the person reads.
    super(serverText(message));
  }
}

/** What the phone needs to set up two-factor sign-in. */
export interface MFASetup {
  secret: string;
  uri: string;
  /** The QR code, one string per row, '1' for a dark module. */
  qr: string[];
}

export class Api {
  private token: string | null = null;

  constructor(private readonly base: string = '') {
    try {
      this.token = sessionStorage.getItem(TOKEN_KEY);
    } catch {
      // Private mode. The session simply will not survive a reload.
      this.token = null;
    }
  }

  /**
   * Whether this runtime is opened from the EmberCORE dashboard, and whether it
   * therefore leaves out its own sign-in form. Asked before anybody has signed
   * in. A runtime that does not have the answer, or cannot be reached, is
   * treated as one that has its own login, which is what every runtime was.
   */
  async authMode(): Promise<{ dashboard: boolean; hideLogin: boolean }> {
    try {
      const res = await fetch(`${this.base}/auth/mode`);
      if (!res.ok) return { dashboard: false, hideLogin: false };
      const body = (await res.json()) as { dashboard?: boolean; hideLogin?: boolean };
      return { dashboard: body.dashboard === true, hideLogin: body.hideLogin === true };
    } catch {
      return { dashboard: false, hideLogin: false };
    }
  }

  get authenticated(): boolean {
    return this.token !== null;
  }

  /**
   * Session storage rather than local storage: a token is a bearer credential
   * for something that can run commands on a plant floor, and it should not
   * outlive the tab it was issued to.
   */
  private setToken(token: string | null): void {
    this.token = token;
    try {
      if (token) sessionStorage.setItem(TOKEN_KEY, token);
      else sessionStorage.removeItem(TOKEN_KEY);
    } catch {
      /* ignore */
    }
  }

  /**
   * Signs in. A user with two-factor sign-in on gets an ApiError with
   * mfaRequired set when the code is missing or wrong, and the login screen
   * asks for it.
   */
  async login(username: string, password: string, code = ''): Promise<void> {
    const res = await fetch(`${this.base}/auth/token`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(code ? { username, password, code } : { username, password }),
    });
    if (!res.ok) {
      const body = await res.json().catch(() => ({ error: res.statusText }));
      throw new ApiError(res.status, body.error ?? tr('api.login_failed'), body.mfa === 'required');
    }
    const body = await res.json();
    this.setToken(body.access_token);
  }

  logout(): void {
    // Best effort: the token is dropped locally regardless of whether the
    // server round-trip succeeds.
    if (this.token) {
      void fetch(`${this.base}/auth/revoke`, {
        method: 'POST',
        headers: { Authorization: `Bearer ${this.token}` },
      }).catch(() => undefined);
    }
    this.setToken(null);
  }

  private async get<T>(path: string): Promise<T> {
    const res = await fetch(this.base + path, {
      headers: this.token ? { Authorization: `Bearer ${this.token}` } : {},
    });
    if (res.status === 401) {
      // Expired or revoked. Drop it so the UI falls back to the login screen
      // rather than looping on failed requests.
      this.setToken(null);
      throw new ApiError(401, tr('api.session_expired'));
    }
    if (!res.ok) {
      const body = await res.json().catch(() => ({ error: res.statusText }));
      throw new ApiError(res.status, body.error ?? res.statusText);
    }
    return res.json() as Promise<T>;
  }

  settings(): Promise<Settings> {
    return this.get<Settings>('/settings');
  }

  /** Every node type, with its help and its labels in the language asked for. English is the default. */
  nodes(lang = 'en'): Promise<Descriptor[]> {
    return this.get<Descriptor[]>(lang === 'en' ? '/nodes' : `/nodes?lang=${encodeURIComponent(lang)}`);
  }

  stats(): Promise<{ nodes: NodeStat[] }> {
    return this.get<{ nodes: NodeStat[] }>('/runtime/stats');
  }

  flows(): Promise<{ rev: string; flows: unknown[]; warnings?: string[] }> {
    return this.get('/flows');
  }

  /**
   * Deploys a flow set.
   *
   * The revision travels in a header, and the payload stays a plain v1 array
   * when there is no note, which is exactly what the runtime persists and what
   * an operator can paste into a file. A note rides in the wrapped form instead
   * of a header, because a browser refuses to put anything outside Latin-1 in a
   * header and people write notes in their own language. Passing an empty rev
   * forces the write, which is the "overwrite theirs" branch of a conflict.
   */
  deploy(flows: unknown[], rev: string, note = ''): Promise<DeployResult> {
    const body = note.trim() ? { flows, note: note.trim() } : flows;
    return this.send<DeployResult>('POST', '/flows', body, { 'HotLoop-Flow-Deployment-Rev': rev });
  }

  /** Whether the signed-in user has two-factor sign-in on. */
  mfaStatus(): Promise<{ enabled: boolean }> {
    return this.get('/auth/mfa');
  }

  /** Starts setting up two-factor sign-in. Nothing changes at sign-in until it's confirmed. */
  mfaSetup(): Promise<MFASetup> {
    return this.send<MFASetup>('POST', '/auth/mfa/setup', {});
  }

  mfaConfirm(code: string): Promise<{ enabled: boolean }> {
    return this.send('POST', '/auth/mfa/confirm', { code: code.trim() });
  }

  mfaDisable(code: string): Promise<{ enabled: boolean }> {
    return this.send('POST', '/auth/mfa/disable', { code: code.trim() });
  }

  /** The deployment log, newest first. */
  deployments(limit = 50): Promise<{ deployments: Deployment[]; retain: number; current: string }> {
    return this.get(`/deployments?limit=${limit}`);
  }

  /** One deployment, with its flows. */
  deployment(seq: number): Promise<Deployment & { flows: unknown[] }> {
    return this.get(`/deployments/${seq}`);
  }

  /** What changed between two deployments, node by node. */
  deploymentDiff(from: number, to: number): Promise<DiffResult> {
    return this.get(`/deployments/${from}/diff/${to}`);
  }

  /** What deploying this document would change, against what is live. */
  pendingDiff(flows: unknown[]): Promise<DiffResult> {
    return this.send<DiffResult>('POST', '/flows/diff', flows);
  }

  /**
   * Deploys an earlier record again, as a new record, credentials included.
   * The rev is the one this editor last loaded, so a rollback racing
   * somebody's deploy gets the same 409 a deploy would.
   */
  rollback(seq: number, rev: string, note: string): Promise<DeployResult> {
    return this.send<DeployResult>('POST', `/deployments/${seq}/rollback`, { note: note.trim() },
      { 'HotLoop-Flow-Deployment-Rev': rev });
  }

  private async send<T>(method: string, path: string, body: unknown, headers: Record<string, string> = {}): Promise<T> {
    const res = await fetch(this.base + path, {
      method,
      headers: {
        'Content-Type': 'application/json',
        ...headers,
        ...(this.token ? { Authorization: `Bearer ${this.token}` } : {}),
      },
      body: JSON.stringify(body),
    });
    if (res.status === 401) {
      this.setToken(null);
      throw new ApiError(401, tr('api.session_expired'));
    }
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      const e = new ApiError(res.status, err.error ?? res.statusText);
      e.body = err;
      throw e;
    }
    return res.json() as Promise<T>;
  }

  /** Sends text as it is: a test file goes up as the YAML a person wrote. */
  private async sendText<T>(method: string, path: string, text: string): Promise<T> {
    const res = await fetch(this.base + path, {
      method,
      headers: {
        'Content-Type': 'application/yaml',
        ...(this.token ? { Authorization: `Bearer ${this.token}` } : {}),
      },
      body: text,
    });
    if (res.status === 401) {
      this.setToken(null);
      throw new ApiError(401, tr('api.session_expired'));
    }
    if (!res.ok) {
      const err = await res.json().catch(() => ({ error: res.statusText }));
      throw new ApiError(res.status, err.error ?? res.statusText);
    }
    return res.json() as Promise<T>;
  }

  /** The flow test suite this instance keeps, and whether deploys are gated on it. */
  tests(): Promise<{ tests: string; count: number; names?: string[]; file: string; gate: boolean }> {
    return this.get('/tests');
  }

  /** Replaces the suite. One that doesn't parse comes back as an error with the reason. */
  saveTests(yaml: string): Promise<{ tests: number }> {
    return this.sendText('PUT', '/tests', yaml);
  }

  /** What is wrong with the typed wires in a working copy. Deploys nothing. */
  flowTypes(flows: unknown[]): Promise<{ wires: WireProblem[] }> {
    return this.send('POST', '/flows/types', flows);
  }

  /** Reads a LabVIEW VI. Saves nothing: the answer is the flow that carries it and what did not come across. */
  importVIs(files: { name: string; data: string }[]): Promise<{ flows: unknown[]; unmapped: string[]; info: { name: string; description?: string } }> {
    return this.send('POST', '/flows/import-vi', { files });
  }
  importVI(name: string, data: string): Promise<{ flows: unknown[]; unmapped: string[]; info: { name: string; description?: string } }> {
    return this.send('POST', '/flows/import-vi', { name, data });
  }

  /** Adds the tests in a test file of their own to the suite. */
  addTests(yaml: string): Promise<{ added: string[] }> {
    return this.sendText('POST', '/tests/cases', yaml);
  }

  /** Runs the suite against a working copy. Deploys nothing. */
  runTests(flows: unknown[]): Promise<TestReport> {
    return this.send<TestReport>('POST', '/tests/run', { flows });
  }

  /** Drafts a test from a message a Debug node showed. Saves nothing. */
  draftTest(node: string, msgId: string): Promise<{ name: string; yaml: string }> {
    return this.send('POST', '/tests/from-debug', { node, msgId });
  }

  /** The trace of the message a Debug node showed, from the id the debug sidebar has. */
  findTrace(msgId: string, node: string): Promise<{ trace: TraceView; focus: number; path: number[] }> {
    return this.get(`/traces/find?msgId=${encodeURIComponent(msgId)}&node=${encodeURIComponent(node)}`);
  }

  /** Drafts a flow test from a whole trace. Saves nothing. */
  draftTestFromTrace(traceId: string): Promise<{ name: string; yaml: string }> {
    return this.send('POST', `/traces/${traceId}/test`, {});
  }

  /**
   * Puts the message that started a trace into a flow and compares where it
   * ends up with where it ended up the first time. Flows is the working copy;
   * leave it out to replay into what's running.
   */
  replay(traceId: string, flows?: unknown[]): Promise<ReplayResult> {
    return this.send('POST', `/traces/${traceId}/replay`, flows ? { flows } : {});
  }

  // ── Diagrams ───────────────────────────────────────────────────────────────
  diagrams(): Promise<{ diagrams: DiagramSummary[] }> {
    return this.get('/diagrams');
  }

  diagram(id: string): Promise<DiagramDescription> {
    return this.get(`/diagrams/${encodeURIComponent(id)}`);
  }

  /** Whether this install is the writer or the standby of a failover pair. A 404 means failover is not set up. */
  failover(): Promise<FailoverStatus> {
    return this.get('/failover');
  }

  /** What the last run of a diagram did, event by event, to replay it. A 404 means it has not run. */
  diagramTrace(id: string): Promise<DiagramTrace> {
    return this.get(`/diagrams/${encodeURIComponent(id)}/trace`);
  }

  /** Presses an Inject node's button: the node sends its message now. It has to be deployed. */
  inject(nodeId: string): Promise<{ injected: string; msgId: string }> {
    return this.send('POST', `/inject/${encodeURIComponent(nodeId)}`, {});
  }

  /** The flow file with the nodes cut out of a diagram into a sub-diagram. Nothing is saved. */
  diagramSub(id: string, flows: FlowEntry[], nodes: string[], name: string): Promise<{ flows: FlowEntry[] }> {
    return this.send('POST', `/diagrams/${encodeURIComponent(id)}/sub`, { flows, nodes, name });
  }

  runDiagram(id: string, opts: { highlightMs?: number; pause?: boolean } = {}): Promise<{ run: string }> {
    return this.send('POST', `/diagrams/${encodeURIComponent(id)}/run`, opts);
  }

  stopDiagram(id: string): Promise<unknown> {
    return this.send('POST', `/diagrams/${encodeURIComponent(id)}/stop`, {});
  }

  debugDiagram(id: string, action: string, highlightMs = 0): Promise<unknown> {
    return this.send('POST', `/diagrams/${encodeURIComponent(id)}/debug`, { action, highlightMs });
  }

  setControl(id: string, node: string, value: unknown): Promise<{ value: unknown }> {
    return this.send('PUT', `/diagrams/${encodeURIComponent(id)}/controls/${encodeURIComponent(node)}`, { value });
  }

  setBreakpoints(id: string, keys: string[]): Promise<unknown> {
    return this.send('PUT', `/diagrams/${encodeURIComponent(id)}/breakpoints`, { keys });
  }

  setProbes(id: string, wires: string[], depth = 100): Promise<unknown> {
    return this.send('PUT', `/diagrams/${encodeURIComponent(id)}/probes`, { wires, depth });
  }

  /**
   * Opens the event stream.
   *
   * A browser can't set an Authorization header on a WebSocket handshake. The
   * token used to go in the query string, which is exactly where access logs,
   * proxies and browser history keep things, so it now rides as a second
   * subprotocol beside hotloop-flow, a header nothing logs by habit. The server
   * picks hotloop-flow, so the token doesn't come back in the answer either.
   */
  connectEvents(onEvent: (e: RuntimeEvent) => void, onState: (up: boolean) => void): () => void {
    let socket: WebSocket | null = null;
    let closed = false;
    let retry = 1000;
    let timer: number | undefined;

    const open = () => {
      if (closed) return;
      const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
      // No token means the runtime was started with authentication off (the
      // editor only gets this far without one when /settings answered), and
      // the socket needs none.
      const protocols = this.token ? ['hotloop-flow', `hotloop-flow.bearer.${this.token}`] : ['hotloop-flow'];
      const url = `${proto}//${location.host}${this.base}/comms`;

      socket = new WebSocket(url, protocols);

      socket.onopen = () => {
        retry = 1000;
        onState(true);
      };

      socket.onmessage = (ev) => {
        try {
          // The server batches up to 64 events per frame, so this is always an
          // array — one frame per event would lock the browser under load.
          const batch = JSON.parse(ev.data as string) as RuntimeEvent[];
          for (const e of batch) onEvent(e);
        } catch {
          /* a malformed frame must not kill the stream */
        }
      };

      socket.onclose = () => {
        onState(false);
        if (closed) return;
        // Capped exponential backoff. An edge link drops constantly and a tight
        // reconnect loop would hammer the runtime it is trying to observe.
        timer = window.setTimeout(open, retry);
        retry = Math.min(retry * 2, 30000);
      };

      socket.onerror = () => socket?.close();
    };

    open();

    return () => {
      closed = true;
      if (timer) window.clearTimeout(timer);
      socket?.close();
    };
  }
}

export interface DiagramProblem { node?: string; port?: string; text: string }

export interface DiagramSummary {
  id: string;
  label: string;
  role: string;
  owner: string;
  autostart: boolean;
  state: string;
  problems: DiagramProblem[];
  /** What is worth knowing and does not stop a run, such as the instruments a diagram would write to. */
  warnings?: DiagramProblem[];
}

export interface PanelTerminal {
  id: string;
  type: string;
  diagram: string;
  label: string;
  kind?: string;
  style?: string;
  unit?: string;
  digits?: number;
  min?: number;
  max?: number;
  step?: number;
  options?: string[];
  /** The kind of an array control's items, the fields of a record control, and the most items an array holds. */
  elem?: string;
  fields?: { name: string; kind: string }[];
  maxlen?: number;
  default?: unknown;
  mode?: string;
  history?: number;
}

export interface PanelChart { mode: string; history: number; t?: number[]; x?: number[]; y: number[]; z?: number[][]; dropped: number }

export interface WireSnapshot { last: unknown; at: string; count: number; history?: { value: unknown; at: string }[] }

export interface DiagramDescription extends DiagramSummary {
  terminals: PanelTerminal[];
  panel: { controls: Record<string, unknown>; indicators: Record<string, unknown>; charts: Record<string, PanelChart>; attributes?: Record<string, Record<string, unknown>> };
  run?: { id: string; state: string; error?: string; waiting?: string[]; nodeRuns: number; errors: number };
  breakpoints: string[];
  probes: string[];
  wires: Record<string, WireSnapshot>;
  ports: Record<string, { in: string[]; out: string[] }>;
}

/** One node handling one message, as GET /traces serves it. */
export interface HopView {
  id: number;
  parents?: number[];
  /** The output port of the parent the message left by. */
  port: number;
  via?: string;
  node: string;
  type: string;
  entry?: string;
  at: string;
  nanos: number;
  done: boolean;
  msgId: string;
  /** The message as the node was handed it. Absent when it was too big to keep. */
  msg?: Record<string, unknown>;
  cut?: boolean;
  error?: string;
  sent: number;
  /** The node on the canvas to light, for a hop inside a subflow. */
  canvas?: string;
}

/** Everything that came of one message entering the flow. */
export interface TraceView {
  id: string;
  started: string;
  truncated?: boolean;
  hops: HopView[];
}

/** What a failover pair's install says about the lease it shares. */
export interface FailoverStatus {
  role: 'active' | 'standby' | 'lost';
  holder: string;
  name: string;
  owner?: string;
  epoch: number;
  current: number;
}

/** One thing a run did: a node starting or finishing, or a value on a wire. T is milliseconds into the run. */
export interface DiagramTraceEvent {
  t: number;
  kind: 'node' | 'token';
  data: Record<string, unknown>;
}

/** The recording of a diagram's last run. Truncated means the run was longer than what was kept. */
export interface DiagramTrace {
  run: string;
  diagram: string;
  state: string;
  started: string;
  events: DiagramTraceEvent[];
  truncated: boolean;
  dropped: number;
}

/** How a replay into a draft came out against the original. */
export interface ReplayResult {
  same: boolean;
  differences?: {
    node: string;
    label: string;
    kind: 'changed' | 'missing' | 'extra';
    before?: Record<string, unknown>;
    after?: Record<string, unknown>;
    changes?: string[];
  }[];
  trace?: TraceView;
  problems?: { message: string; node?: string }[];
  log?: string[];
}
