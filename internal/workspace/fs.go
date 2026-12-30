// Package workspace implements F06 project/workspace discovery, canonical path
// identity, file classification, ignore/glob matching, and snapshots.
package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

// FileSystem is the read-only filesystem surface used by discovery and SDK
// resolution. It deliberately has no write methods.
type FileSystem interface {
	Lstat(name string) (os.FileInfo, error)
	Stat(name string) (os.FileInfo, error)
	ReadDir(name string) ([]os.DirEntry, error)
	ReadFile(name string) ([]byte, error)
	Readlink(name string) (string, error)
	RealPath(name string) (string, error)
	Getwd() (string, error)
}

// OSFS implements FileSystem against the host filesystem.
type OSFS struct{}

// CaseInsensitive reports whether the host filesystem is normally treated as
// case-insensitive for same-file/scope comparisons.
func (OSFS) CaseInsensitive() bool { return runtime.GOOS == "windows" || runtime.GOOS == "darwin" }

// CaseInsensitive keeps MapFS exact-case and deterministic on every host.
func (*MapFS) CaseInsensitive() bool { return false }

func (OSFS) Lstat(name string) (os.FileInfo, error) { return os.Lstat(name) }
func (OSFS) Stat(name string) (os.FileInfo, error)  { return os.Stat(name) }
func (OSFS) ReadDir(name string) ([]os.DirEntry, error) {
	return os.ReadDir(name)
}
func (OSFS) ReadFile(name string) ([]byte, error) { return os.ReadFile(name) }
func (OSFS) ReadPrefix(name string, maxBytes int) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if maxBytes <= 0 {
		maxBytes = 4096
	}
	buf := make([]byte, maxBytes)
	n, err := f.Read(buf)
	if err != nil && n == 0 {
		return nil, err
	}
	return buf[:n], nil
}
func (OSFS) Readlink(name string) (string, error) { return os.Readlink(name) }
func (OSFS) Getwd() (string, error)               { return os.Getwd() }
func (OSFS) RealPath(name string) (string, error) {
	abs, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return CanonicalAbsolute(abs), nil
	}
	return CanonicalAbsolute(real), nil
}

// MapFS is a deterministic, concurrency-safe in-memory read-only filesystem
// for tests. Keys are normalized slash-separated paths independent of host
// path separators.
type MapFS struct {
	Files      map[string]string
	Dirs       map[string]bool
	Symlinks   map[string]string
	Errors     map[string]error
	ReadErrors map[string]error
	Mtimes     map[string]time.Time
	clock      time.Time
	mu         sync.RWMutex
}

func NewMapFS() *MapFS {
	return &MapFS{
		Files:      map[string]string{},
		Dirs:       map[string]bool{},
		Symlinks:   map[string]string{},
		Errors:     map[string]error{},
		ReadErrors: map[string]error{},
		Mtimes:     map[string]time.Time{},
		clock:      time.Unix(1700000000, 0).UTC(),
	}
}

func normMapPath(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if isSlashAbsolute(p) {
		return CanonicalAbsolute(p)
	}
	if abs, err := filepath.Abs(filepath.FromSlash(p)); err == nil {
		return CanonicalAbsolute(abs)
	}
	return path.Clean(p)
}

func (m *MapFS) ensure() {
	if m.Files == nil {
		m.Files = map[string]string{}
	}
	if m.Dirs == nil {
		m.Dirs = map[string]bool{}
	}
	if m.Symlinks == nil {
		m.Symlinks = map[string]string{}
	}
	if m.Errors == nil {
		m.Errors = map[string]error{}
	}
	if m.ReadErrors == nil {
		m.ReadErrors = map[string]error{}
	}
	if m.Mtimes == nil {
		m.Mtimes = map[string]time.Time{}
	}
}

func (m *MapFS) nextTime() time.Time {
	m.clock = m.clock.Add(time.Second)
	return m.clock
}

func (m *MapFS) AddFile(pathArg, content string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()
	p := normMapPath(pathArg)
	m.Files[p] = content
	m.Mtimes[p] = m.nextTime()
	m.addParents(p)
}

// SetFile updates content and bumps mtime so watchers can observe changes.
func (m *MapFS) SetFile(pathArg, content string) {
	m.AddFile(pathArg, content)
}

func (m *MapFS) AddDir(pathArg string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()
	p := normMapPath(pathArg)
	m.Dirs[p] = true
	m.Mtimes[p] = m.nextTime()
	m.addParents(p)
}

func (m *MapFS) AddSymlink(pathArg, target string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ensure()
	p := normMapPath(pathArg)
	m.Symlinks[p] = strings.ReplaceAll(target, "\\", "/")
	m.Mtimes[p] = m.nextTime()
	m.addParents(p)
}

func (m *MapFS) addParents(p string) {
	dir := parentCanonical(p)
	for {
		m.Dirs[dir] = true
		if _, ok := m.Mtimes[dir]; !ok {
			m.Mtimes[dir] = m.nextTime()
		}
		parent := parentCanonical(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
}

type mapFileInfo struct {
	name string
	size int64
	dir  bool
	link bool
	mod  time.Time
}

func (i mapFileInfo) Name() string { return path.Base(i.name) }
func (i mapFileInfo) Size() int64  { return i.size }
func (i mapFileInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0755
	}
	if i.link {
		return fs.ModeSymlink | 0777
	}
	return 0644
}
func (i mapFileInfo) ModTime() time.Time { return i.mod }
func (i mapFileInfo) IsDir() bool        { return i.dir }
func (i mapFileInfo) Sys() any           { return nil }

type mapDirEntry struct {
	name string
	path string
	dir  bool
	link bool
	info mapFileInfo
}

func (e mapDirEntry) Name() string { return e.name }
func (e mapDirEntry) IsDir() bool  { return e.dir && !e.link }
func (e mapDirEntry) Type() fs.FileMode {
	if e.link {
		return fs.ModeSymlink
	}
	if e.dir {
		return fs.ModeDir
	}
	return 0
}
func (e mapDirEntry) Info() (fs.FileInfo, error) { return e.info, nil }

func (m *MapFS) exists(pathArg string) (kind string, ok bool) {
	p := normMapPath(pathArg)
	if m.Errors != nil {
		if _, bad := m.Errors[p]; bad {
			return "", false
		}
	}
	if _, ok := m.Symlinks[p]; ok {
		return "link", true
	}
	if m.Dirs[p] {
		return "dir", true
	}
	if _, ok := m.Files[p]; ok {
		return "file", true
	}
	return "", false
}

func (m *MapFS) lstatRaw(pathArg string) (os.FileInfo, error) {
	p := normMapPath(pathArg)
	if m.Errors != nil {
		if err, bad := m.Errors[p]; bad {
			return nil, err
		}
	}
	kind, ok := m.exists(p)
	if !ok {
		return nil, &fs.PathError{Op: "lstat", Path: pathArg, Err: fs.ErrNotExist}
	}
	mod := m.Mtimes[p]
	switch kind {
	case "link":
		return mapFileInfo{name: p, link: true, mod: mod}, nil
	case "dir":
		return mapFileInfo{name: p, dir: true, mod: mod}, nil
	default:
		return mapFileInfo{name: p, size: int64(len(m.Files[p])), mod: mod}, nil
	}
}

func (m *MapFS) Lstat(pathArg string) (os.FileInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.lstatRaw(pathArg)
}

func (m *MapFS) statLocked(pathArg string) (os.FileInfo, error) {
	p := normMapPath(pathArg)
	if info, err := m.lstatRaw(p); err == nil && info.Mode()&fs.ModeSymlink == 0 {
		return info, nil
	}
	seen := map[string]bool{}
	cur := p
	for i := 0; i < 40; i++ {
		if seen[cur] {
			return nil, &fs.PathError{Op: "stat", Path: pathArg, Err: errors.New("too many symlink levels")}
		}
		seen[cur] = true
		info, err := m.lstatRaw(cur)
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			return info, nil
		}
		target := m.Symlinks[cur]
		if !isSlashAbsolute(target) {
			target = joinCanonicalPath(parentCanonical(cur), target)
		}
		cur = normMapPath(target)
	}
	return nil, &fs.PathError{Op: "stat", Path: pathArg, Err: errors.New("too many symlink levels")}
}

func (m *MapFS) Stat(pathArg string) (os.FileInfo, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.statLocked(pathArg)
}

func (m *MapFS) ReadDir(pathArg string) ([]os.DirEntry, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p := normMapPath(pathArg)
	if err, bad := m.Errors[p]; bad {
		return nil, err
	}
	if !m.Dirs[p] {
		return nil, &fs.PathError{Op: "readdir", Path: pathArg, Err: fs.ErrNotExist}
	}
	children := map[string]bool{}
	links := map[string]bool{}
	linkDirs := map[string]bool{}
	for f := range m.Files {
		if parentCanonical(f) == p {
			children[path.Base(f)] = false
		}
	}
	for d := range m.Dirs {
		if d != p && parentCanonical(d) == p {
			children[path.Base(d)] = true
		}
	}
	for l := range m.Symlinks {
		if parentCanonical(l) == p {
			children[path.Base(l)] = true
			links[path.Base(l)] = true
			if target := m.Symlinks[l]; target != "" {
				if info, err := m.statLocked(l); err == nil && info.IsDir() {
					linkDirs[path.Base(l)] = true
				}
			}
		}
	}
	names := make([]string, 0, len(children))
	for n := range children {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]os.DirEntry, 0, len(names))
	for _, n := range names {
		full := joinCanonicalPath(p, n)
		if links[n] {
			out = append(out, mapDirEntry{name: n, path: full, dir: linkDirs[n], link: true, info: mapFileInfo{name: full, link: true, mod: m.Mtimes[full]}})
			continue
		}
		isDir := children[n]
		size := int64(0)
		if !isDir {
			size = int64(len(m.Files[full]))
		}
		out = append(out, mapDirEntry{
			name: n, path: full, dir: isDir,
			info: mapFileInfo{name: full, dir: isDir, size: size, mod: m.Mtimes[full]},
		})
	}
	return out, nil
}

func (m *MapFS) ReadFile(pathArg string) ([]byte, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p := normMapPath(pathArg)
	if err, bad := m.ReadErrors[p]; bad {
		return nil, err
	}
	if err, bad := m.Errors[p]; bad {
		return nil, err
	}
	if _, ok := m.Symlinks[p]; ok {
		real, err := m.realPathLocked(p)
		if err != nil {
			return nil, err
		}
		p = real
	}
	if v, ok := m.Files[p]; ok {
		return []byte(v), nil
	}
	return nil, &fs.PathError{Op: "open", Path: pathArg, Err: fs.ErrNotExist}
}

func (m *MapFS) ReadPrefix(pathArg string, maxBytes int) ([]byte, error) {
	b, err := m.ReadFile(pathArg)
	if err != nil {
		return nil, err
	}
	if maxBytes <= 0 {
		maxBytes = 4096
	}
	if len(b) > maxBytes {
		b = b[:maxBytes]
	}
	return b, nil
}

func (m *MapFS) Readlink(pathArg string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	p := normMapPath(pathArg)
	if target, ok := m.Symlinks[p]; ok {
		return target, nil
	}
	return "", &fs.PathError{Op: "readlink", Path: pathArg, Err: fs.ErrInvalid}
}

func (m *MapFS) realPathLocked(pathArg string) (string, error) {
	cur := normMapPath(pathArg)
	seen := map[string]bool{}
	for i := 0; i < 40; i++ {
		if seen[cur] {
			return "", &fs.PathError{Op: "realpath", Path: pathArg, Err: errors.New("symlink loop")}
		}
		seen[cur] = true
		target, ok := m.Symlinks[cur]
		if !ok {
			return cur, nil
		}
		if !isSlashAbsolute(target) {
			target = joinCanonicalPath(parentCanonical(cur), target)
		}
		cur = normMapPath(target)
	}
	return "", &fs.PathError{Op: "realpath", Path: pathArg, Err: errors.New("symlink loop")}
}

func (m *MapFS) RealPath(pathArg string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.realPathLocked(pathArg)
}

func (m *MapFS) Getwd() (string, error) { return "/workspace", nil }

// ReadSniff reads at most maxBytes from a file (bounded content sniff).
func ReadSniff(fsys FileSystem, pathArg string, maxBytes int) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 512
	}
	if pr, ok := fsys.(interface {
		ReadPrefix(name string, maxBytes int) ([]byte, error)
	}); ok {
		return pr.ReadPrefix(pathArg, maxBytes)
	}
	b, err := fsys.ReadFile(pathArg)
	if err != nil {
		return nil, err
	}
	if len(b) > maxBytes {
		return b[:maxBytes], nil
	}
	return b, nil
}
