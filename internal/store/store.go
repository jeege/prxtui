// Package store 负责 prxtui 配置目录下各类 JSON 数据的持久化。
package store

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"prxtui/internal/model"
)

const (
	configFile    = "config.json"
	profilesFile  = "profiles.json"
	subsFile      = "subscriptions.json"
	routingsFile  = "routings.json"
	backupDirName = "backups"
	coreDirName   = "core"
	backupPrefix  = "prxtui-backup-"
)

// Store 保存全部持久化数据。
type Store struct {
	Home     string
	Config   *model.Config
	Profiles []model.Profile
	Subs     []model.Subscription
	Routings []model.RoutingItem
}

// ResolveHome 解析配置目录。优先级：显式路径 > PRXTUI_HOME > 用户配置目录/prxtui。
func ResolveHome(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return filepath.Abs(explicit)
	}
	if env := strings.TrimSpace(os.Getenv("PRXTUI_HOME")); env != "" {
		return filepath.Abs(env)
	}
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		home, err2 := os.UserHomeDir()
		if err2 != nil {
			return "", errors.New("无法确定用户配置目录，请设置 PRXTUI_HOME")
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "prxtui"), nil
}

// Open 打开（必要时初始化）配置目录。
func Open(home string) (*Store, error) {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return nil, err
	}
	for _, d := range []string{backupDirName, coreDirName, filepath.Join(coreDirName, "assets")} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			return nil, err
		}
	}
	s := &Store{Home: home, Config: model.DefaultConfig()}
	if err := s.Load(); err != nil {
		return nil, err
	}
	return s, nil
}

// ConfigPath 返回配置文件路径。
func (s *Store) ConfigPath(name string) string { return filepath.Join(s.Home, name) }

// CoreDir 返回核心运行文件目录。
func (s *Store) CoreDir() string { return filepath.Join(s.Home, coreDirName) }

// AssetsDir 返回 geo 资源目录。
func (s *Store) AssetsDir() string { return filepath.Join(s.CoreDir(), "assets") }

// BackupDir 返回备份目录。
func (s *Store) BackupDir() string { return filepath.Join(s.Home, backupDirName) }

// BinDir 返回下载核心的存放目录。
func (s *Store) BinDir() string { return filepath.Join(s.CoreDir(), "bin") }

// Load 从磁盘加载全部数据，缺失的文件使用默认值。
func (s *Store) Load() error {
	cfg := model.DefaultConfig()
	if ok, err := readJSON(filepath.Join(s.Home, configFile), cfg); err != nil {
		return fmt.Errorf("读取 config.json 失败: %w", err)
	} else if !ok {
		cfg = model.DefaultConfig()
	}
	cfg.Normalize()
	s.Config = cfg

	s.Profiles = []model.Profile{}
	if _, err := readJSON(filepath.Join(s.Home, profilesFile), &s.Profiles); err != nil {
		return fmt.Errorf("读取 profiles.json 失败: %w", err)
	}
	if s.Profiles == nil {
		s.Profiles = []model.Profile{}
	}

	s.Subs = []model.Subscription{}
	if _, err := readJSON(filepath.Join(s.Home, subsFile), &s.Subs); err != nil {
		return fmt.Errorf("读取 subscriptions.json 失败: %w", err)
	}
	if s.Subs == nil {
		s.Subs = []model.Subscription{}
	}

	s.Routings = nil
	ok, err := readJSON(filepath.Join(s.Home, routingsFile), &s.Routings)
	if err != nil {
		return fmt.Errorf("读取 routings.json 失败: %w", err)
	}
	if !ok || len(s.Routings) == 0 {
		s.Routings = model.DefaultRoutings()
		if err := s.SaveRoutings(); err != nil {
			return err
		}
	}

	// 清理指向不存在节点的活动节点。
	s.fixActiveProfile()
	if model.ActiveRouting(s.Routings) == nil && len(s.Routings) > 0 {
		s.Routings[0].IsActive = true
	}
	// 确保存在启用中的路由。
	hasActive := false
	for _, r := range s.Routings {
		if r.IsActive {
			hasActive = true
			break
		}
	}
	if !hasActive && len(s.Routings) > 0 {
		s.Routings[0].IsActive = true
	}
	return nil
}

// readJSON 读取 JSON 文件；文件不存在返回 (false, nil)。
func readJSON(path string, v any) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, err
	}
	return true, nil
}

// writeJSON 原子写入 JSON 文件。
func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// SaveConfig 保存全局配置。
func (s *Store) SaveConfig() error { return writeJSON(filepath.Join(s.Home, configFile), s.Config) }

// SaveProfiles 保存节点列表。
func (s *Store) SaveProfiles() error {
	return writeJSON(filepath.Join(s.Home, profilesFile), s.Profiles)
}

// SaveSubs 保存订阅列表。
func (s *Store) SaveSubs() error { return writeJSON(filepath.Join(s.Home, subsFile), s.Subs) }

// SaveRoutings 保存路由规则集。
func (s *Store) SaveRoutings() error {
	return writeJSON(filepath.Join(s.Home, routingsFile), s.Routings)
}

// SaveAll 保存全部数据。
func (s *Store) SaveAll() error {
	if err := s.SaveConfig(); err != nil {
		return err
	}
	if err := s.SaveProfiles(); err != nil {
		return err
	}
	if err := s.SaveSubs(); err != nil {
		return err
	}
	return s.SaveRoutings()
}

// ProfileByID 按 ID 查找节点。
func (s *Store) ProfileByID(id string) *model.Profile {
	for i := range s.Profiles {
		if s.Profiles[i].ID == id {
			return &s.Profiles[i]
		}
	}
	return nil
}

// ProfileIndex 返回节点在切片中的位置，找不到返回 -1。
func (s *Store) ProfileIndex(id string) int {
	for i := range s.Profiles {
		if s.Profiles[i].ID == id {
			return i
		}
	}
	return -1
}

// ActiveProfile 返回当前活动节点。
func (s *Store) ActiveProfile() *model.Profile {
	if s.Config.IndexID == "" {
		return nil
	}
	return s.ProfileByID(s.Config.IndexID)
}

// FindProfileByRemarkOrID 按 ID 或备注查找节点。
func (s *Store) FindProfileByRemarkOrID(key string) *model.Profile {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	if p := s.ProfileByID(key); p != nil {
		return p
	}
	for i := range s.Profiles {
		if s.Profiles[i].Remarks == key {
			return &s.Profiles[i]
		}
	}
	return nil
}

// SubByID 按 ID 查找订阅。
func (s *Store) SubByID(id string) *model.Subscription {
	for i := range s.Subs {
		if s.Subs[i].ID == id {
			return &s.Subs[i]
		}
	}
	return nil
}

// AddProfile 添加节点；若备注为空则自动生成，同时更新活动节点。
func (s *Store) AddProfile(p model.Profile) model.Profile {
	if p.ID == "" {
		p.ID = model.NewID()
	}
	if strings.TrimSpace(p.Remarks) == "" {
		p.Remarks = p.Addr()
	}
	now := model.Now()
	if p.CreatedAt == 0 {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	s.Profiles = append(s.Profiles, p)
	if s.Config.IndexID == "" {
		s.Config.IndexID = p.ID
	}
	return p
}

// RemoveProfile 删除节点并修正活动节点。
func (s *Store) RemoveProfile(id string) bool {
	idx := s.ProfileIndex(id)
	if idx < 0 {
		return false
	}
	s.Profiles = append(s.Profiles[:idx], s.Profiles[idx+1:]...)
	if s.Config.IndexID == id {
		s.fixActiveProfile()
	}
	return true
}

// RemoveProfilesBySub 删除某订阅下的全部节点。
func (s *Store) RemoveProfilesBySub(subID string) int {
	kept := s.Profiles[:0]
	removed := 0
	for _, p := range s.Profiles {
		if p.SubID == subID && p.IsSub {
			removed++
			continue
		}
		kept = append(kept, p)
	}
	s.Profiles = kept
	if s.Config.IndexID != "" && s.ProfileByID(s.Config.IndexID) == nil {
		s.fixActiveProfile()
	}
	return removed
}

// fixActiveProfile 在节点列表变化后修正活动节点：优先保留仍存在的活动节点，否则回退到首个节点。
func (s *Store) fixActiveProfile() {
	if s.Config.IndexID != "" && s.ProfileByID(s.Config.IndexID) != nil {
		return
	}
	s.Config.IndexID = ""
	for i := range s.Profiles {
		if s.Profiles[i].Port > 0 {
			s.Config.IndexID = s.Profiles[i].ID
			break
		}
	}
}

// dedupeProfiles 返回去重后的节点列表与删除数量。
// 相同配置只保留首个节点；若重复组中包含活动节点则保留活动节点，并尽量保留已有延迟/测速结果。
func dedupeProfiles(profiles []model.Profile, activeID string) ([]model.Profile, int) {
	kept := make([]model.Profile, 0, len(profiles))
	indexByKey := make(map[string]int, len(profiles))
	removed := 0
	for _, p := range profiles {
		key := p.ConfigKey()
		idx, exists := indexByKey[key]
		if !exists {
			indexByKey[key] = len(kept)
			kept = append(kept, p)
			continue
		}
		removed++
		if p.ID == activeID {
			if p.Delay == 0 && kept[idx].Delay != 0 {
				p.Delay = kept[idx].Delay
				p.Speed = kept[idx].Speed
			}
			kept[idx] = p
			continue
		}
		if kept[idx].Delay == 0 && p.Delay != 0 {
			kept[idx].Delay = p.Delay
			kept[idx].Speed = p.Speed
		}
	}
	return kept, removed
}

// DuplicateProfileCount 返回重复配置节点的数量。
func (s *Store) DuplicateProfileCount() int {
	_, removed := dedupeProfiles(s.Profiles, s.Config.IndexID)
	return removed
}

// RemoveDuplicateProfiles 删除重复配置节点，返回删除数量。
func (s *Store) RemoveDuplicateProfiles() int {
	kept, removed := dedupeProfiles(s.Profiles, s.Config.IndexID)
	if removed > 0 {
		s.Profiles = kept
		s.fixActiveProfile()
	}
	return removed
}

// isInvalidProfile 判断节点是否无效：字段校验失败、协议不受支持或延迟测试失败。
func isInvalidProfile(p *model.Profile) bool {
	return p.Delay == model.DelayFailed || p.Validate() != nil
}

// InvalidProfileCount 返回无效节点的数量（含测速失败节点）。
func (s *Store) InvalidProfileCount() int {
	n := 0
	for i := range s.Profiles {
		if isInvalidProfile(&s.Profiles[i]) {
			n++
		}
	}
	return n
}

// RemoveInvalidProfiles 删除无效节点（含测速失败节点），返回删除数量。
func (s *Store) RemoveInvalidProfiles() int {
	kept := make([]model.Profile, 0, len(s.Profiles))
	removed := 0
	for i := range s.Profiles {
		if isInvalidProfile(&s.Profiles[i]) {
			removed++
			continue
		}
		kept = append(kept, s.Profiles[i])
	}
	if removed > 0 {
		s.Profiles = kept
		s.fixActiveProfile()
	}
	return removed
}

// SubProfileCount 统计订阅下的节点数。
func (s *Store) SubProfileCount(subID string) int {
	n := 0
	for _, p := range s.Profiles {
		if p.SubID == subID {
			n++
		}
	}
	return n
}

// SortSubs 按 Sort 字段排序订阅。
func (s *Store) SortSubs() {
	sort.SliceStable(s.Subs, func(i, j int) bool { return s.Subs[i].Sort < s.Subs[j].Sort })
}

// SortRoutings 按 Sort 字段排序路由。
func (s *Store) SortRoutings() {
	sort.SliceStable(s.Routings, func(i, j int) bool { return s.Routings[i].Sort < s.Routings[j].Sort })
}

// Result 为备份/恢复结果。
type Result struct {
	Path    string
	Message string
}

// Backup 将配置文件打包为 zip 返回路径。
func (s *Store) Backup() (Result, error) {
	if err := s.SaveAll(); err != nil {
		return Result{}, err
	}
	name := fmt.Sprintf("%s%s.zip", backupPrefix, nowStamp())
	path := filepath.Join(s.BackupDir(), name)
	if err := s.backupTo(path); err != nil {
		return Result{}, err
	}
	return Result{Path: path, Message: "备份成功: " + path}, nil
}

func nowStamp() string {
	t := timeNow()
	return t.Format("20060102150405")
}

// timeNow 单独封装便于测试替换。
var timeNow = defaultTimeNow

// backupTo 将数据文件写入 zip。
func (s *Store) backupTo(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zw := zip.NewWriter(f)
	defer zw.Close()
	for _, name := range []string{configFile, profilesFile, subsFile, routingsFile} {
		full := filepath.Join(s.Home, name)
		data, err := os.ReadFile(full)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}
	return zw.Close()
}

// Restore 从 zip 备份恢复配置，恢复前会自动再备份当前配置。
func (s *Store) Restore(zipPath string) (Result, error) {
	abs := zipPath
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(s.Home, zipPath)
	}
	zr, err := zip.OpenReader(abs)
	if err != nil {
		return Result{}, fmt.Errorf("打开备份失败: %w", err)
	}
	defer zr.Close()

	allowed := map[string]bool{configFile: true, profilesFile: true, subsFile: true, routingsFile: true}
	staged := map[string][]byte{}
	for _, f := range zr.File {
		base := filepath.Base(f.Name)
		if !allowed[base] {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return Result{}, err
		}
		data, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			return Result{}, err
		}
		staged[base] = data
	}
	if len(staged) == 0 {
		return Result{}, errors.New("备份文件中没有可恢复的配置文件")
	}
	// 先验证 JSON 合法性。
	var tmpCfg model.Config
	if data, ok := staged[configFile]; ok {
		if err := json.Unmarshal(data, &tmpCfg); err != nil {
			return Result{}, fmt.Errorf("备份中的 config.json 无效: %w", err)
		}
	}
	for _, name := range []string{profilesFile, subsFile, routingsFile} {
		if data, ok := staged[name]; ok && len(strings.TrimSpace(string(data))) > 0 {
			var raw json.RawMessage
			if err := json.Unmarshal(data, &raw); err != nil {
				return Result{}, fmt.Errorf("备份中的 %s 无效: %w", name, err)
			}
		}
	}
	prev, _ := s.Backup()
	for name, data := range staged {
		tmp := filepath.Join(s.Home, name+".restore")
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return Result{}, err
		}
		if err := os.Rename(tmp, filepath.Join(s.Home, name)); err != nil {
			return Result{}, err
		}
	}
	if err := s.Load(); err != nil {
		return Result{}, err
	}
	msg := "恢复成功"
	if prev.Path != "" {
		msg += "（原配置已备份至 " + prev.Path + "）"
	}
	return Result{Path: abs, Message: msg}, nil
}

// ListBackups 列出备份文件（新到旧）。
func (s *Store) ListBackups() []string {
	entries, err := os.ReadDir(s.BackupDir())
	if err != nil {
		return nil
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), backupPrefix) && strings.HasSuffix(e.Name(), ".zip") {
			files = append(files, filepath.Join(s.BackupDir(), e.Name()))
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(files)))
	return files
}
