package scanner

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"tutupic/internal/config"
	"tutupic/internal/db"
)

// underPrefix 判断相对路径 rel 是否位于目录前缀 prefix 之下（含自身）；
// 用 "/" 边界避免 "2025 猫手机" 误匹配 "2025-2026 猫手机" 这类兄弟目录。
func underPrefix(rel, prefix string) bool {
	rel = strings.Trim(rel, "/")
	prefix = strings.Trim(prefix, "/")
	if prefix == "" {
		return true
	}
	return rel == prefix || strings.HasPrefix(rel, prefix+"/")
}

// planReconcile 纯逻辑：根据磁盘真相与 DB 现状，算出要新增与要删除的相对路径。
// diskPaths 是该目录下磁盘存在的媒体文件相对路径；inDB 是 DB 中该前缀下的路径。
// 只处理 prefix 之内的路径，绝不触及兄弟目录。
func planReconcile(prefix string, diskPaths, inDB []string) (toAdd, toRemove []string) {
	diskSet := make(map[string]bool, len(diskPaths))
	for _, p := range diskPaths {
		if underPrefix(p, prefix) {
			diskSet[p] = true
		}
	}
	dbSet := make(map[string]bool, len(inDB))
	for _, p := range inDB {
		dbSet[p] = true
	}
	for p := range diskSet {
		if !dbSet[p] {
			toAdd = append(toAdd, p)
		}
	}
	for p := range dbSet {
		if !diskSet[p] && underPrefix(p, prefix) {
			toRemove = append(toRemove, p)
		}
	}
	sort.Strings(toAdd)
	sort.Strings(toRemove)
	return
}

// ReconcileCategory 按磁盘真相重建某个目录前缀的索引，修复"文件视图有图、
// 照片视图空"的不一致（目录被重命名/外部改动导致 DB 索引过时）。
//   1. 递归扫描 PhotosRoot/rel 下所有媒体文件，收集磁盘路径；
//   2. 读取 DB 中该前缀下的现有路径；
//   3. planReconcile 算差集：新增缺失索引（BuildAsset+Upsert），删除磁盘已不存在的孤儿记录。
// 返回 (新增数, 删除数, error)。目录不存在时视为空目录（清理全部孤儿、不报错）。
func ReconcileCategory(rel string) (added, removed int, err error) {
	rel = strings.Trim(rel, "/")
	root := config.C.PhotosRoot
	absDir := filepath.Join(root, filepath.FromSlash(rel))

	// 1. 扫描磁盘：该目录下所有媒体文件的相对路径
	diskPaths := []string{}
	if info, e := os.Stat(absDir); e == nil && info.IsDir() {
		e = filepath.Walk(absDir, func(path string, info os.FileInfo, e error) error {
			if e != nil || info == nil {
				return nil // 单文件错误不中断
			}
			if info.IsDir() {
				if path != absDir && strings.HasPrefix(info.Name(), ".") {
					return filepath.SkipDir // 隐藏目录（回收站等）不索引
				}
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if !config.IsMedia(ext) {
				return nil
			}
			r, e := filepath.Rel(root, path)
			if e != nil {
				return nil
			}
			rel := filepath.ToSlash(r)
			if db.IsExcludedPath(rel) {
				return nil
			}
			diskPaths = append(diskPaths, rel)
			return nil
		})
		if e != nil {
			return 0, 0, e
		}
	}

	// 2. 读取 DB 中该前缀下的现有路径
	inDB, e := db.PathsUnderPrefix(rel)
	if e != nil {
		return 0, 0, e
	}

	// 3. 差集 → 执行
	toAdd, toRemove := planReconcile(rel, diskPaths, inDB)
	for _, p := range toAdd {
		abs := filepath.Join(root, filepath.FromSlash(p))
		info, e := os.Stat(abs)
		if e != nil {
			continue
		}
		ext := strings.ToLower(filepath.Ext(p))
		a, e := BuildAsset(p, abs, info, ext)
		if e != nil {
			continue
		}
		if e := db.UpsertAsset(a); e != nil {
			continue
		}
		added++
	}
	for _, p := range toRemove {
		if e := db.DeleteByPath(p); e == nil {
			removed++
		}
	}
	return added, removed, nil
}
