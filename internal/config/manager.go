package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	pathpkg "path"
	"sort"
	"sync"
	"time"

	"github.com/asimmons91/zilant/internal/diag"
	"github.com/asimmons91/zilant/internal/workspace"
)

// ScopeSnapshot is an immutable effective-config result for one game-root scope.
type ScopeSnapshot struct {
	GameRoot         string
	WorkspaceRoot    string
	Effective        Effective
	Diagnostics      []diag.Diagnostic
	Discovery        ConfigDiscovery
	Status           string // ok | defaults | config-error | discovery-error
	HasValid         bool
	LastKnownGood    bool
	Misplaced        []string
	PackagingWarning bool
	ConfigPath       string
	Revision         string
}

// ScopeManager manages one root scope with one-shot load and last-known-good reload.
type ScopeManager struct {
	fsys          workspace.FileSystem
	gameRoot      string
	workspaceRoot string
	explicitPath  string
	catalog       RuleCatalog
	mu            sync.RWMutex
	fallbacks     ClientFallbacks
	current       ScopeSnapshot
	hasValid      bool
	lastGood      Effective
}

func NewScopeManager(fsys workspace.FileSystem, gameRoot, workspaceRoot, explicitPath string, catalog RuleCatalog) *ScopeManager {
	if catalog == nil {
		catalog = NullCatalog{}
	}
	ep := ""
	if explicitPath != "" {
		ep = workspace.CanonicalAbsolute(explicitPath)
	}
	return &ScopeManager{
		fsys:          fsys,
		gameRoot:      workspace.CanonicalAbsolute(gameRoot),
		workspaceRoot: canonicalOptional(workspaceRoot),
		explicitPath:  ep,
		catalog:       catalog,
	}
}

func canonicalOptional(p string) string {
	if p == "" {
		return ""
	}
	return workspace.CanonicalAbsolute(p)
}

// Current returns the latest immutable snapshot.
func (m *ScopeManager) Current() ScopeSnapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneScopeSnapshot(m.current)
}

func cloneScopeSnapshot(s ScopeSnapshot) ScopeSnapshot {
	out := s
	out.Diagnostics = append([]diag.Diagnostic(nil), s.Diagnostics...)
	out.Misplaced = append([]string(nil), s.Misplaced...)
	out.Effective = s.Effective.Clone()
	return out
}

func fallbackFingerprint(f ClientFallbacks) string {
	h := sha256.New()
	if f.EngineVersion != nil {
		h.Write([]byte("version=" + *f.EngineVersion + "\x00"))
	}
	if f.Tier != nil {
		h.Write([]byte("tier=" + *f.Tier + "\x00"))
	}
	if f.SDKPath != nil {
		h.Write([]byte("sdk=" + *f.SDKPath + "\x00"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Refresh performs one-shot load/reload with atomic snapshot swap. Invalid
// configs retain last-known-good when available, otherwise defaults with
// explicit config-error status. Deletion re-resolves discovery fallback.
func (m *ScopeManager) Refresh() (ScopeSnapshot, []diag.Diagnostic, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fallbacks := m.fallbacks
	discovery, derr := DiscoverConfig(m.fsys, m.gameRoot, m.workspaceRoot)
	if derr != nil {
		discovery = ConfigDiscovery{GameRoot: m.gameRoot, WorkspaceRoot: m.workspaceRoot}
		diagErr := configDiag("config/read-error", "", diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}}, "", "config discovery failed", "")
		return m.storeError(discovery, []diag.Diagnostic{diagErr}, nil, true)
	}
	configPath := discovery.ConfigPath
	explicit := m.explicitPath != ""
	if explicit {
		configPath = m.explicitPath
		discovery.ConfigPath = configPath
		discovery.Found = true
		discovery.ScopeRoot = workspace.ConfigScopeRoot(configPath)
		discovery.PackagingRisk = workspace.ConfigPackagingRisk(configPath, m.gameRoot)
		discovery.InsideGameRoot = discovery.PackagingRisk
	}
	if configPath == "" {
		// No config: defaults + client fallbacks; deletion falls back here.
		eff := Default(discovery.ScopeRoot, "")
		eff.ApplyClientFallbacks(fallbacks)
		eff.InsideGameRoot = discovery.InsideGameRoot
		eff.PackagingWarning = discovery.PackagingRisk
		eff.Misplaced = append([]string(nil), discovery.Misplaced...)
		eff.Status = "defaults"
		eff.Revision = revisionOf(nil, eff.ScopeRoot, "", fallbackFingerprint(fallbacks), "defaults")
		diags := MisplacedDiagnostics(discovery)
		m.hasValid = false
		m.lastGood = Effective{}
		snap := ScopeSnapshot{
			GameRoot: m.gameRoot, WorkspaceRoot: m.workspaceRoot, Effective: eff,
			Diagnostics: diags, Discovery: discovery, Status: "defaults", HasValid: false,
			Misplaced:        append([]string(nil), discovery.Misplaced...),
			PackagingWarning: discovery.PackagingRisk, ConfigPath: "", Revision: eff.Revision,
		}
		m.current = snap
		return cloneScopeSnapshot(snap), append([]diag.Diagnostic(nil), diags...), nil
	}
	data, rerr := m.fsys.ReadFile(configPath)
	if rerr != nil {
		diagErr := configDiag("config/read-error", configPath, diag.Range{Start: diag.Pos{Line: 1, Column: 1}, End: diag.Pos{Line: 1, Column: 1}}, "", "cannot read config file", "")
		snap, diags, _ := m.storeError(discovery, []diag.Diagnostic{diagErr}, nil, false)
		return snap, diags, nil
	}
	eff, parseDiags := Parse(data, configPath, m.catalog)
	eff.InsideGameRoot = discovery.InsideGameRoot
	eff.PackagingWarning = discovery.PackagingRisk
	eff.Misplaced = append([]string(nil), discovery.Misplaced...)
	misplacedDiags := MisplacedDiagnostics(discovery)
	if len(parseDiags) > 0 {
		allDiags := append(append([]diag.Diagnostic(nil), parseDiags...), misplacedDiags...)
		snap, diags, _ := m.storeError(discovery, allDiags, data, false)
		return snap, diags, nil
	}
	eff.ApplyClientFallbacks(fallbacks)
	eff.Revision = revisionOf(data, eff.ScopeRoot, configPath, fallbackFingerprint(fallbacks), "effective")
	eff.Status = "ok"
	eff.ConfigError = ""
	m.hasValid = true
	m.lastGood = eff
	snap := ScopeSnapshot{
		GameRoot: m.gameRoot, WorkspaceRoot: m.workspaceRoot, Effective: eff,
		Diagnostics: misplacedDiags, Discovery: discovery, Status: "ok", HasValid: true,
		Misplaced:        append([]string(nil), discovery.Misplaced...),
		PackagingWarning: discovery.PackagingRisk, ConfigPath: configPath, Revision: eff.Revision,
	}
	m.current = snap
	return cloneScopeSnapshot(snap), append([]diag.Diagnostic(nil), misplacedDiags...), nil
}

func (m *ScopeManager) storeError(discovery ConfigDiscovery, diags []diag.Diagnostic, data []byte, discoveryErr bool) (ScopeSnapshot, []diag.Diagnostic, error) {
	status := "config-error"
	if discoveryErr {
		status = "discovery-error"
	}
	if m.hasValid {
		eff := m.lastGood.Clone()
		eff.InsideGameRoot = discovery.InsideGameRoot
		eff.PackagingWarning = discovery.PackagingRisk
		eff.Misplaced = append([]string(nil), discovery.Misplaced...)
		eff.Status = "config-error"
		if len(diags) > 0 {
			eff.ConfigError = diags[0].Message
			eff.ConfigRange = diags[0].Range
		}
		revData := data
		if revData == nil {
			revData = []byte(eff.ConfigError)
		}
		snap := ScopeSnapshot{
			GameRoot: m.gameRoot, WorkspaceRoot: m.workspaceRoot, Effective: eff,
			Diagnostics: diags, Discovery: discovery, Status: status, HasValid: true,
			LastKnownGood: true, Misplaced: append([]string(nil), discovery.Misplaced...),
			PackagingWarning: discovery.PackagingRisk, ConfigPath: discovery.ConfigPath,
			Revision: revisionOf(revData, eff.ScopeRoot, eff.ConfigPath, "error"),
		}
		m.current = snap
		return cloneScopeSnapshot(snap), append([]diag.Diagnostic(nil), diags...), nil
	}
	scope := discovery.ScopeRoot
	cfgPath := discovery.ConfigPath
	if scope == "" && cfgPath != "" {
		scope = workspace.ConfigScopeRoot(cfgPath)
	}
	eff := Default(scope, cfgPath)
	eff.InsideGameRoot = discovery.InsideGameRoot
	eff.PackagingWarning = discovery.PackagingRisk
	eff.Misplaced = append([]string(nil), discovery.Misplaced...)
	eff.Status = status
	if len(diags) > 0 {
		eff.ConfigError = diags[0].Message
		eff.ConfigRange = diags[0].Range
	}
	eff.Revision = revisionOf(data, eff.ScopeRoot, cfgPath, "error")
	snap := ScopeSnapshot{
		GameRoot: m.gameRoot, WorkspaceRoot: m.workspaceRoot, Effective: eff,
		Diagnostics: diags, Discovery: discovery, Status: status, HasValid: false,
		Misplaced:        append([]string(nil), discovery.Misplaced...),
		PackagingWarning: discovery.PackagingRisk, ConfigPath: cfgPath, Revision: eff.Revision,
	}
	m.current = snap
	return cloneScopeSnapshot(snap), append([]diag.Diagnostic(nil), diags...), nil
}

// SetClientFallbacks re-resolves effective config with client fallback values
// (only where project config is silent), without server restart.
func (m *ScopeManager) SetClientFallbacks(f ClientFallbacks) (ScopeSnapshot, []diag.Diagnostic, error) {
	m.mu.Lock()
	m.fallbacks = f
	m.mu.Unlock()
	return m.Refresh()
}

// ConfigManager coordinates independent scopes for multiple/nested game roots.
type ConfigManager struct {
	fsys          workspace.FileSystem
	workspaceRoot string
	explicitPath  string
	catalog       RuleCatalog
	opMu          sync.Mutex // serializes scope set, refresh, and fallback updates
	mu            sync.Mutex
	scopes        map[string]*ScopeManager
	order         []string
	current       map[string]ScopeSnapshot
	subscribers   map[int]chan ScopeSnapshot
	nextSub       int
	pending       map[string]bool
}

func NewConfigManager(fsys workspace.FileSystem, workspaceRoot, explicitPath string, catalog RuleCatalog) *ConfigManager {
	if catalog == nil {
		catalog = NullCatalog{}
	}
	ep := ""
	if explicitPath != "" {
		ep = workspace.CanonicalAbsolute(explicitPath)
	}
	return &ConfigManager{
		fsys: fsys, workspaceRoot: canonicalOptional(workspaceRoot),
		explicitPath: ep, catalog: catalog,
		scopes: map[string]*ScopeManager{}, current: map[string]ScopeSnapshot{},
		subscribers: map[int]chan ScopeSnapshot{}, pending: map[string]bool{},
	}
}

func (m *ConfigManager) SetGameRoots(roots []string) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	clean := make([]string, 0, len(roots))
	seen := map[string]bool{}
	for _, r := range roots {
		c := workspace.CanonicalAbsolute(r)
		if !seen[c] {
			seen[c] = true
			clean = append(clean, c)
		}
	}
	sort.Strings(clean)
	m.mu.Lock()
	defer m.mu.Unlock()
	next := map[string]*ScopeManager{}
	for _, r := range clean {
		if existing, ok := m.scopes[r]; ok {
			next[r] = existing
		} else {
			next[r] = NewScopeManager(m.fsys, r, m.workspaceRoot, m.explicitPath, m.catalog)
		}
	}
	m.scopes = next
	m.order = clean
	for r := range m.current {
		if _, ok := next[r]; !ok {
			delete(m.current, r)
		}
	}
}

func (m *ConfigManager) ensureScopes() []*ScopeManager {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*ScopeManager, 0, len(m.order))
	for _, r := range m.order {
		if s, ok := m.scopes[r]; ok {
			out = append(out, s)
		}
	}
	return out
}

// RefreshAll reloads all scopes atomically and notifies subscribers on change.
func (m *ConfigManager) RefreshAll() (map[string]ScopeSnapshot, []diag.Diagnostic) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.refreshAllLocked()
}

func (m *ConfigManager) refreshAllLocked() (map[string]ScopeSnapshot, []diag.Diagnostic) {
	scopes := m.ensureScopes()
	next := map[string]ScopeSnapshot{}
	var allDiags []diag.Diagnostic
	for _, s := range scopes {
		snap, diags, _ := s.Refresh()
		next[snap.GameRoot] = snap
		allDiags = append(allDiags, diags...)
	}
	m.mu.Lock()
	changed := false
	for root, snap := range next {
		if prev, ok := m.current[root]; !ok || prev.Revision != snap.Revision || prev.Status != snap.Status {
			changed = true
		}
	}
	m.current = next
	if changed {
		keys := make([]string, 0, len(next))
		for k := range next {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, ch := range m.subscribers {
			for _, k := range keys {
				select {
				case ch <- cloneScopeSnapshot(next[k]):
				default:
					select {
					case <-ch:
					default:
					}
					select {
					case ch <- cloneScopeSnapshot(next[k]):
					default:
					}
				}
			}
		}
	}
	result := cloneSnapshotMap(next)
	m.mu.Unlock()
	return result, allDiags
}

func cloneSnapshotMap(in map[string]ScopeSnapshot) map[string]ScopeSnapshot {
	out := make(map[string]ScopeSnapshot, len(in))
	for k, v := range in {
		out[k] = cloneScopeSnapshot(v)
	}
	return out
}

func (m *ConfigManager) Snapshots() map[string]ScopeSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneSnapshotMap(m.current)
}

func (m *ConfigManager) snapshotsLocked() map[string]ScopeSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneSnapshotMap(m.current)
}

func (m *ConfigManager) Snapshot(gameRoot string) (ScopeSnapshot, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s, ok := m.current[workspace.CanonicalAbsolute(gameRoot)]
	if !ok {
		return ScopeSnapshot{}, false
	}
	return cloneScopeSnapshot(s), true
}

func (m *ConfigManager) SetClientFallbacks(gameRoot string, f ClientFallbacks) (ScopeSnapshot, []diag.Diagnostic) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	root := workspace.CanonicalAbsolute(gameRoot)
	m.mu.Lock()
	scope, ok := m.scopes[root]
	if !ok {
		scope = NewScopeManager(m.fsys, root, m.workspaceRoot, m.explicitPath, m.catalog)
		m.scopes[root] = scope
		m.order = append(m.order, root)
		sort.Strings(m.order)
	}
	m.mu.Unlock()
	snap, diags, _ := scope.SetClientFallbacks(f)
	m.mu.Lock()
	m.current[root] = snap
	for _, ch := range m.subscribers {
		select {
		case ch <- cloneScopeSnapshot(snap):
		default:
		}
	}
	m.mu.Unlock()
	return cloneScopeSnapshot(snap), diags
}

func (m *ConfigManager) Subscribe() (<-chan ScopeSnapshot, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.nextSub
	m.nextSub++
	ch := make(chan ScopeSnapshot, 8)
	m.subscribers[id] = ch
	cancel := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		if c, ok := m.subscribers[id]; ok {
			delete(m.subscribers, id)
			close(c)
		}
	}
	return ch, cancel
}

// NoteChangedPaths records watcher-notified file paths for coalesced reload.
func (m *ConfigManager) NoteChangedPaths(paths []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range paths {
		if p != "" {
			m.pending[workspace.CanonicalAbsolute(p)] = true
		}
	}
}

func (m *ConfigManager) PendingCount() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pending)
}

// FlushPending coalesces pending changes: unrelated non-config paths are ignored;
// relevant config changes trigger one RefreshAll.
func (m *ConfigManager) FlushPending() (map[string]ScopeSnapshot, []diag.Diagnostic) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	m.mu.Lock()
	pending := make([]string, 0, len(m.pending))
	for p := range m.pending {
		pending = append(pending, p)
	}
	m.pending = map[string]bool{}
	relevant := false
	for _, p := range pending {
		if pathpkg.Base(p) == "zilant.toml" || (m.explicitPath != "" && p == m.explicitPath) {
			relevant = true
			break
		}
		if m.workspaceRoot != "" && p == m.workspaceRoot {
			relevant = true
			break
		}
		for _, r := range m.order {
			// Only the root directory itself or an ancestor directory can affect
			// config discovery; unrelated files inside a root are ignored.
			if p == r || workspace.IsWithin(p, r) {
				relevant = true
				break
			}
		}
		if relevant {
			break
		}
	}
	m.mu.Unlock()
	if !relevant {
		return m.snapshotsLocked(), nil
	}
	return m.refreshAllLocked()
}

// ConfigPollingWatcher periodically refreshes config scopes as a fallback.
type ConfigPollingWatcher struct {
	manager  *ConfigManager
	interval time.Duration
	stop     chan struct{}
	once     sync.Once
}

func (m *ConfigManager) StartPolling(ctx context.Context, interval time.Duration) *ConfigPollingWatcher {
	if interval <= 0 {
		interval = time.Second
	}
	w := &ConfigPollingWatcher{manager: m, interval: interval, stop: make(chan struct{})}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.stop:
				return
			case <-ticker.C:
				m.RefreshAll()
			}
		}
	}()
	return w
}

func (w *ConfigPollingWatcher) Close() {
	w.once.Do(func() { close(w.stop) })
}
