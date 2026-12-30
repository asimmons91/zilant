package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Snapshot struct {
	WorkspaceRoot  string
	WorkspaceRoots []string
	GameRoots      []GameRoot
	Files          []FileRecord
	Skipped        []Skipped
	Revision       string
	Index          map[string]FileRecord
}

type EventKind string

const (
	EventFileCreated      EventKind = "file-created"
	EventFileModified     EventKind = "file-modified"
	EventFileDeleted      EventKind = "file-deleted"
	EventFileRenamed      EventKind = "file-renamed"
	EventRootChanged      EventKind = "root-changed"
	EventConfigChanged    EventKind = "config-changed"
	EventWorkspaceChanged EventKind = "workspace-changed"
)

type Event struct {
	Kind    EventKind
	Path    string
	OldPath string
	Scope   string
}

type SnapshotEvent struct {
	Snapshot Snapshot
	Events   []Event
}

// BuildSnapshot discovers game roots and files under workspaceRoot.
func BuildSnapshot(fsys FileSystem, workspaceRoot string, opts DiscoveryOptions) (Snapshot, error) {
	return buildSnapshotForRoots(fsys, []string{CanonicalAbsolute(workspaceRoot)}, opts)
}

func buildSnapshotForRoots(fsys FileSystem, workspaceRoots []string, opts DiscoveryOptions) (Snapshot, error) {
	if len(workspaceRoots) == 0 {
		return Snapshot{}, fmt.Errorf("no workspace roots")
	}
	roots := make([]string, 0, len(workspaceRoots))
	for _, r := range workspaceRoots {
		roots = append(roots, CanonicalAbsolute(r))
	}
	sort.Strings(roots)
	var gameRoots []GameRoot
	seenGR := map[string]bool{}
	gameRootWorkspace := map[string]string{}
	for _, root := range roots {
		grs, err := ResolveGameRoots(fsys, root, nil)
		if err != nil {
			return Snapshot{}, err
		}
		for _, gr := range grs {
			if !seenGR[gr.Root] {
				seenGR[gr.Root] = true
				gameRoots = append(gameRoots, gr)
				gameRootWorkspace[gr.Root] = root
			}
		}
	}
	sort.Slice(gameRoots, func(i, j int) bool { return gameRoots[i].Root < gameRoots[j].Root })
	var allFiles []FileRecord
	var allSkipped []Skipped
	if len(gameRoots) == 0 {
		for _, root := range roots {
			fallback := opts
			fallback.ScopeKind = ScopeWorkspaceFallback
			r, s, err := Discover(fsys, root, fallback)
			if err != nil {
				return Snapshot{}, err
			}
			allFiles = append(allFiles, r...)
			allSkipped = append(allSkipped, s...)
		}
	} else {
		for _, gr := range gameRoots {
			rootOpts := opts
			rootOpts.ScopeKind = ScopeGameRoot
			if rootOpts.IgnoreRoot == "" || !IsWithin(rootOpts.IgnoreRoot, gr.Root) {
				if wroot := gameRootWorkspace[gr.Root]; wroot != "" && IsWithin(wroot, gr.Root) {
					rootOpts.IgnoreRoot = wroot
				}
			}
			r, s, err := Discover(fsys, gr.Root, rootOpts)
			if err != nil {
				return Snapshot{}, err
			}
			allFiles = append(allFiles, r...)
			allSkipped = append(allSkipped, s...)
		}
	}
	// Deduplicate files by canonical ID (multi-root/overlap safe).
	byID := map[string]FileRecord{}
	for _, f := range allFiles {
		if _, exists := byID[f.ID.String()]; !exists {
			byID[f.ID.String()] = f
		}
	}
	// Track workspace-root config files (e.g. repo-root zilant.toml beside
	// mygame/) so config change notifications and snapshots include them.
	for _, root := range roots {
		cfg := CanonicalAbsolute(filepath.Join(fromSlash(root), "zilant.toml"))
		if li, lerr := fsys.Lstat(cfg); lerr == nil && li.Mode()&os.ModeSymlink != 0 {
			real, rerr := fsys.RealPath(cfg)
			if rerr != nil || !IsWithinResolved(fsys, root, real) {
				continue
			}
		}
		if info, err := fsys.Stat(cfg); err == nil && !info.IsDir() {
			role, lang, category, assetKind := ClassifyWithLayout("zilant.toml", DefaultLayout())
			rec := FileRecord{
				ID:           FileID{Scope: ScopeID{Kind: ScopeWorkspace, Root: root}, Path: "zilant.toml"},
				AbsPath:      cfg,
				RawPath:      "zilant.toml",
				Role:         role,
				Language:     lang,
				Category:     category,
				AssetKind:    assetKind,
				Mode:         ModeWorkspaceSnapshot,
				Size:         info.Size(),
				ModTimeNanos: info.ModTime().UTC().UnixNano(),
			}
			if _, exists := byID[rec.ID.String()]; !exists {
				byID[rec.ID.String()] = rec
			}
		}
	}
	allFiles = allFiles[:0]
	for _, f := range byID {
		allFiles = append(allFiles, f)
	}
	sort.Slice(allFiles, func(i, j int) bool { return allFiles[i].ID.String() < allFiles[j].ID.String() })
	sort.Slice(allSkipped, func(i, j int) bool {
		if allSkipped[i].Path != allSkipped[j].Path {
			return allSkipped[i].Path < allSkipped[j].Path
		}
		return allSkipped[i].Reason < allSkipped[j].Reason
	})
	h := sha256.New()
	for _, r := range roots {
		h.Write([]byte("root:" + r + "\n"))
	}
	for _, gr := range gameRoots {
		h.Write([]byte("game:" + gr.Root + ":" + string(gr.Status) + ":" + gr.Marker + "\n"))
	}
	for _, f := range allFiles {
		fmt.Fprintf(h, "file:%s|%s|%s|%d|%d|%s\n", f.ID.String(), f.Role, f.Language, f.Size, f.ModTimeNanos, f.Symlink)
	}
	rev := hex.EncodeToString(h.Sum(nil))
	index := make(map[string]FileRecord, len(allFiles))
	for _, f := range allFiles {
		index[f.ID.String()] = f
	}
	rootSingle := roots[0]
	return Snapshot{
		WorkspaceRoot:  rootSingle,
		WorkspaceRoots: roots,
		GameRoots:      gameRoots,
		Files:          allFiles,
		Skipped:        allSkipped,
		Revision:       rev,
		Index:          index,
	}, nil
}

// Manager holds an immutable current snapshot and supports atomic updates.
type Manager struct {
	fsys        FileSystem
	roots       []string
	opts        DiscoveryOptions
	opMu        sync.Mutex // serializes refreshes and root-set updates
	mu          sync.RWMutex
	snap        Snapshot
	subscribers map[int]chan SnapshotEvent
	nextSub     int
	pending     map[string]bool
	debounce    time.Duration
	lastRefresh time.Time
}

func NewManager(fsys FileSystem, workspaceRoot string, opts DiscoveryOptions) *Manager {
	return NewWorkspaceManager(fsys, []string{workspaceRoot}, opts)
}

func NewWorkspaceManager(fsys FileSystem, workspaceRoots []string, opts DiscoveryOptions) *Manager {
	roots := make([]string, 0, len(workspaceRoots))
	for _, r := range workspaceRoots {
		roots = append(roots, CanonicalAbsolute(r))
	}
	sort.Strings(roots)
	m := &Manager{
		fsys: fsys, roots: roots, opts: opts,
		subscribers: map[int]chan SnapshotEvent{},
		pending:     map[string]bool{},
	}
	// Initial snapshot is computed lazily by Refresh; Snapshot returns zero until then.
	return m
}

func (m *Manager) Snapshot() Snapshot {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.snap
}

// Subscribe returns a buffered snapshot/event channel and unsubscribe func.
func (m *Manager) Subscribe() (<-chan SnapshotEvent, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	id := m.nextSub
	m.nextSub++
	ch := make(chan SnapshotEvent, 1)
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

func (m *Manager) emit(ev SnapshotEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, ch := range m.subscribers {
		select {
		case ch <- ev:
		default:
			// Replace stale buffered event with the newest snapshot.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- ev:
			default:
			}
		}
	}
}

// Refresh recomputes snapshots atomically and emits deterministic change events.
func (m *Manager) Refresh() (Snapshot, []Event, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	return m.refreshLocked()
}

func (m *Manager) refreshLocked() (Snapshot, []Event, error) {
	if m.opts.Context != nil {
		if err := m.opts.Context.Err(); err != nil {
			return Snapshot{}, nil, err
		}
	}
	m.mu.Lock()
	roots := append([]string(nil), m.roots...)
	// Consume pending markers present before the scan starts; watch events that
	// arrive while the scan is in progress remain pending for the next refresh.
	m.pending = map[string]bool{}
	m.mu.Unlock()
	next, err := buildSnapshotForRoots(m.fsys, roots, m.opts)
	if err != nil {
		return Snapshot{}, nil, err
	}
	m.mu.Lock()
	prev := m.snap
	m.snap = next
	m.lastRefresh = time.Now()
	m.mu.Unlock()
	if prev.Revision == "" {
		return next, nil, nil
	}
	if prev.Revision == next.Revision {
		return next, nil, nil
	}
	events := diffSnapshots(prev, next)
	if len(events) > 0 {
		m.emit(SnapshotEvent{Snapshot: next, Events: events})
	}
	return next, events, nil
}

func diffSnapshots(prev, next Snapshot) []Event {
	var events []Event
	prevIndex := prev.Index
	if prevIndex == nil {
		prevIndex = map[string]FileRecord{}
		for _, f := range prev.Files {
			prevIndex[f.ID.String()] = f
		}
	}
	nextIndex := next.Index
	if nextIndex == nil {
		nextIndex = map[string]FileRecord{}
		for _, f := range next.Files {
			nextIndex[f.ID.String()] = f
		}
	}
	// Detect renames by identical size + mtime when one delete pairs one create.
	type deletedInfo struct {
		key string
		rec FileRecord
	}
	var deleted []deletedInfo
	for key, f := range prevIndex {
		if _, ok := nextIndex[key]; !ok {
			deleted = append(deleted, deletedInfo{key: key, rec: f})
		}
	}
	sort.Slice(deleted, func(i, j int) bool { return deleted[i].key < deleted[j].key })
	var created []FileRecord
	for key, f := range nextIndex {
		if _, ok := prevIndex[key]; !ok {
			created = append(created, f)
		}
	}
	sort.Slice(created, func(i, j int) bool { return created[i].ID.String() < created[j].ID.String() })
	pairedDelete := map[string]bool{}
	pairedCreate := map[string]bool{}
	for _, d := range deleted {
		if d.rec.ModTimeNanos == 0 {
			continue
		}
		for _, c := range created {
			if pairedCreate[c.ID.String()] {
				continue
			}
			if d.rec.Size == c.Size && d.rec.ModTimeNanos == c.ModTimeNanos && d.rec.Role == c.Role {
				pairedDelete[d.key] = true
				pairedCreate[c.ID.String()] = true
				events = append(events, Event{Kind: EventFileRenamed, Path: c.AbsPath, OldPath: d.rec.AbsPath, Scope: string(c.ID.Scope.Kind)})
				break
			}
		}
	}
	for _, d := range deleted {
		if pairedDelete[d.key] {
			continue
		}
		events = append(events, Event{Kind: EventFileDeleted, Path: d.rec.AbsPath, Scope: string(d.rec.ID.Scope.Kind)})
		if path.Base(d.rec.RawPath) == "zilant.toml" {
			events = append(events, Event{Kind: EventConfigChanged, Path: d.rec.AbsPath, Scope: string(d.rec.ID.Scope.Kind)})
		}
	}
	for _, c := range created {
		if pairedCreate[c.ID.String()] {
			continue
		}
		events = append(events, Event{Kind: EventFileCreated, Path: c.AbsPath, Scope: string(c.ID.Scope.Kind)})
		if path.Base(c.RawPath) == "zilant.toml" {
			events = append(events, Event{Kind: EventConfigChanged, Path: c.AbsPath, Scope: string(c.ID.Scope.Kind)})
		}
	}
	for key, nf := range nextIndex {
		if pf, ok := prevIndex[key]; ok {
			if pf.Size != nf.Size || pf.ModTimeNanos != nf.ModTimeNanos || pf.Role != nf.Role || pf.Symlink != nf.Symlink {
				events = append(events, Event{Kind: EventFileModified, Path: nf.AbsPath, Scope: string(nf.ID.Scope.Kind)})
				if path.Base(nf.RawPath) == "zilant.toml" {
					events = append(events, Event{Kind: EventConfigChanged, Path: nf.AbsPath, Scope: string(nf.ID.Scope.Kind)})
				}
			}
		}
	}
	if !sameRoots(prev.GameRoots, next.GameRoots) {
		events = append(events, Event{Kind: EventRootChanged, Path: next.WorkspaceRoot})
	}
	if strings.Join(prev.WorkspaceRoots, "\x00") != strings.Join(next.WorkspaceRoots, "\x00") {
		events = append(events, Event{Kind: EventWorkspaceChanged, Path: next.WorkspaceRoot})
	}
	sort.SliceStable(events, func(i, j int) bool {
		if events[i].Kind != events[j].Kind {
			return events[i].Kind < events[j].Kind
		}
		if events[i].Path != events[j].Path {
			return events[i].Path < events[j].Path
		}
		return events[i].OldPath < events[j].OldPath
	})
	return events
}

func sameRoots(a, b []GameRoot) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Root != b[i].Root || a[i].Status != b[i].Status || a[i].Marker != b[i].Marker || a[i].SDKRoot != b[i].SDKRoot {
			return false
		}
	}
	return true
}

// NoteWatchPaths records watcher-notified paths; FlushPending coalesces bursts
// into a single Refresh (debounce/coalescing primitive for client watchers).
func (m *Manager) NoteWatchPaths(paths []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, p := range paths {
		if p != "" {
			m.pending[CanonicalAbsolute(p)] = true
		}
	}
}

func (m *Manager) PendingCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.pending)
}

func (m *Manager) FlushPending() (Snapshot, []Event, error) {
	m.mu.RLock()
	n := len(m.pending)
	m.mu.RUnlock()
	if n == 0 {
		return m.Snapshot(), nil, nil
	}
	return m.Refresh()
}

// SetWorkspaceRoots atomically updates the LSP/CLI workspace folder set.
func (m *Manager) SetWorkspaceRoots(roots []string) (Snapshot, []Event, error) {
	m.opMu.Lock()
	defer m.opMu.Unlock()
	next := make([]string, 0, len(roots))
	for _, r := range roots {
		next = append(next, CanonicalAbsolute(r))
	}
	sort.Strings(next)
	m.mu.Lock()
	changed := strings.Join(m.roots, "\x00") != strings.Join(next, "\x00")
	m.roots = next
	m.mu.Unlock()
	if !changed {
		return m.Snapshot(), nil, nil
	}
	snap, ev, err := m.refreshLocked()
	if err != nil {
		return snap, ev, err
	}
	hasWS := false
	for _, e := range ev {
		if e.Kind == EventWorkspaceChanged {
			hasWS = true
		}
	}
	if !hasWS {
		ev = append(ev, Event{Kind: EventWorkspaceChanged, Path: snap.WorkspaceRoot})
		m.emit(SnapshotEvent{Snapshot: snap, Events: []Event{{Kind: EventWorkspaceChanged, Path: snap.WorkspaceRoot}}})
	}
	return snap, ev, nil
}

// PollingWatcher periodically refreshes snapshots; tests use a short interval.
type PollingWatcher struct {
	manager  *Manager
	interval time.Duration
	events   chan []Event
	stop     chan struct{}
	once     sync.Once
}

func StartPolling(manager *Manager, interval time.Duration) *PollingWatcher {
	return StartPollingContext(context.Background(), manager, interval)
}

func StartPollingContext(ctx context.Context, manager *Manager, interval time.Duration) *PollingWatcher {
	if interval <= 0 {
		interval = time.Second
	}
	w := &PollingWatcher{manager: manager, interval: interval, events: make(chan []Event, 4), stop: make(chan struct{})}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		defer close(w.events)
		for {
			select {
			case <-ctx.Done():
				return
			case <-w.stop:
				return
			case <-ticker.C:
				_, ev, err := manager.Refresh()
				if err == nil && len(ev) > 0 {
					select {
					case w.events <- ev:
					default:
					}
				}
			}
		}
	}()
	return w
}

func (w *PollingWatcher) Events() <-chan []Event { return w.events }
func (w *PollingWatcher) Close() {
	w.once.Do(func() { close(w.stop) })
}
