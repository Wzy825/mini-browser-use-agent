package browser

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// FileProfileStore：Profile 元数据存在 JSON 文件，每个 Profile 一个 Chrome user-data-dir。
type FileProfileStore struct {
	mu    sync.Mutex
	file  string
	root  string
	items map[string]*Profile
	inUse func(profileID string) bool
}

func NewFileProfileStore(dataDir string, inUse func(profileID string) bool) (*FileProfileStore, error) {
	abs, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, err
	}
	root := filepath.Join(abs, "profiles")
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	s := &FileProfileStore{
		file:  filepath.Join(abs, "profiles.json"),
		root:  root,
		items: map[string]*Profile{},
		inUse: inUse,
	}
	if b, err := os.ReadFile(s.file); err == nil && len(b) > 0 {
		var list []*Profile
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, err
		}
		for _, p := range list {
			s.items[p.ProfileID] = p
		}
	}
	return s, nil
}

func (s *FileProfileStore) saveLocked() error {
	list := make([]*Profile, 0, len(s.items))
	for _, p := range s.items {
		list = append(list, p)
	}
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.file + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.file)
}

// profileDirHasData 目录里有没有 Chrome 落盘痕迹（Local State 或 Default 目录）。
func profileDirHasData(dir string) bool {
	if dir == "" {
		return false
	}
	if _, err := os.Stat(filepath.Join(dir, "Local State")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "Default")); err == nil {
		return true
	}
	return false
}

// statusOfLocked 粗校验登录态（读时计算）：
//   - 目录不存在/不可读 → expired
//   - 有 Chrome 落盘痕迹 → valid
//   - 从未用过且目录空 → unknown
func (s *FileProfileStore) statusOfLocked(p *Profile) string {
	dir := s.Dir(p.ProfileID)
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return "expired"
	}
	if profileDirHasData(dir) {
		return "valid"
	}
	if p.LastUsedAt != "" {
		return "expired"
	}
	return "unknown"
}

// purgeLocked 清掉超过可恢复期限的软删 Profile 及其目录（调用方持锁）。
func (s *FileProfileStore) purgeLocked(now time.Time) {
	changed := false
	for id, p := range s.items {
		if p.DeletedAt == "" {
			continue
		}
		del, err := time.Parse(time.RFC3339, p.DeletedAt)
		if err != nil {
			continue
		}
		if now.Sub(del) <= ProfileSoftDeleteDays*24*time.Hour {
			continue
		}
		delete(s.items, id)
		_ = os.RemoveAll(s.Dir(id))
		changed = true
	}
	if changed {
		_ = s.saveLocked()
	}
}

// Dir 返回该 Profile 的 user-data-dir（改名不动路径）。
func (s *FileProfileStore) Dir(profileID string) string {
	return filepath.Join(s.root, profileID)
}

func (s *FileProfileStore) Create(projectID, name string) (Profile, error) {
	nm, err := ValidateProfileName(name)
	if err != nil {
		return Profile{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(time.Now())
	for _, p := range s.items {
		if p.DeletedAt == "" && p.ProjectID == projectID && p.Name == nm {
			return Profile{}, NewCodeError(ErrInvalidInput, "同名 Profile 已存在: "+nm)
		}
	}
	id, err := newProfileID()
	if err != nil {
		return Profile{}, err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	p := &Profile{
		ProfileID: id, Name: nm, ProjectID: projectID,
		Status: "unknown", CreatedAt: now, UpdatedAt: now,
	}
	if err := os.MkdirAll(s.Dir(id), 0o755); err != nil {
		return Profile{}, err
	}
	s.items[id] = p
	if err := s.saveLocked(); err != nil {
		delete(s.items, id)
		return Profile{}, err
	}
	q := *p
	q.Status = s.statusOfLocked(p)
	return q, nil
}

func (s *FileProfileStore) List(projectID string) []Profile {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(time.Now())
	out := make([]Profile, 0, len(s.items))
	for _, p := range s.items {
		if p.DeletedAt != "" {
			continue
		}
		if projectID != "" && p.ProjectID != projectID {
			continue
		}
		q := *p
		q.Status = s.statusOfLocked(p)
		out = append(out, q)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (s *FileProfileStore) Get(projectID, profileID string) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(time.Now())
	p, ok := s.items[profileID]
	if !ok || (projectID != "" && p.ProjectID != projectID) {
		return Profile{}, NewCodeError(ErrProfileNotFound, "Profile 不存在: "+profileID)
	}
	q := *p
	q.Status = s.statusOfLocked(p)
	return q, nil
}

func (s *FileProfileStore) Rename(projectID, profileID, name string, now time.Time) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.items[profileID]
	if !ok || (projectID != "" && p.ProjectID != projectID) {
		return Profile{}, NewCodeError(ErrProfileNotFound, "Profile 不存在: "+profileID)
	}
	p.Name = name
	p.UpdatedAt = now.UTC().Format(time.RFC3339)
	if err := s.saveLocked(); err != nil {
		return Profile{}, err
	}
	q := *p
	q.Status = s.statusOfLocked(p)
	return q, nil
}

func (s *FileProfileStore) SoftDelete(projectID, profileID string, now time.Time) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.items[profileID]
	if !ok || (projectID != "" && p.ProjectID != projectID) {
		return Profile{}, NewCodeError(ErrProfileNotFound, "Profile 不存在: "+profileID)
	}
	p.DeletedAt = now.UTC().Format(time.RFC3339)
	p.UpdatedAt = p.DeletedAt
	if err := s.saveLocked(); err != nil {
		return Profile{}, err
	}
	q := *p
	q.Status = s.statusOfLocked(p)
	return q, nil
}

// Restore 在 7 天可恢复窗口内撤销软删；超期或同名冲突返回错误。
func (s *FileProfileStore) Restore(projectID, profileID string, now time.Time) (Profile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.purgeLocked(now)
	p, ok := s.items[profileID]
	if !ok || (projectID != "" && p.ProjectID != projectID) {
		return Profile{}, NewCodeError(ErrProfileNotFound, "Profile 不存在: "+profileID)
	}
	if p.DeletedAt == "" {
		q := *p
		q.Status = s.statusOfLocked(p)
		return q, nil
	}
	del, err := time.Parse(time.RFC3339, p.DeletedAt)
	if err == nil && now.Sub(del) > ProfileSoftDeleteDays*24*time.Hour {
		return Profile{}, NewCodeError(ErrProfileNotFound, "已超过可恢复期限")
	}
	for _, other := range s.items {
		if other.ProfileID != profileID && other.DeletedAt == "" &&
			other.ProjectID == p.ProjectID && other.Name == p.Name {
			return Profile{}, NewCodeError(ErrInvalidInput, "同名 Profile 已存在，无法恢复")
		}
	}
	p.DeletedAt = ""
	p.UpdatedAt = now.UTC().Format(time.RFC3339)
	if err := s.saveLocked(); err != nil {
		return Profile{}, err
	}
	q := *p
	q.Status = s.statusOfLocked(p)
	return q, nil
}

func (s *FileProfileStore) InUse(profileID string) bool {
	if s.inUse == nil {
		return false
	}
	return s.inUse(profileID)
}

// MarkUsed 会话停掉后记一次：最近使用时间 + 合并访问过的主机到 sites。
func (s *FileProfileStore) MarkUsed(profileID string, now time.Time, sites []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.items[profileID]
	if !ok {
		return
	}
	p.LastUsedAt = now.UTC().Format(time.RFC3339)
	seen := map[string]bool{}
	for _, x := range p.Sites {
		seen[x] = true
	}
	for _, x := range sites {
		x = strings.TrimSpace(x)
		if x == "" || seen[x] {
			continue
		}
		p.Sites = append(p.Sites, x)
		seen[x] = true
	}
	if len(p.Sites) > 20 {
		p.Sites = p.Sites[len(p.Sites)-20:]
	}
	sort.Strings(p.Sites)
	_ = s.saveLocked()
}

func newProfileID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "prof_" + hex.EncodeToString(b[:]), nil
}
