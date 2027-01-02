package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var DB *sql.DB

// Asset 是媒体库的一条记录。
type Asset struct {
	ID          int64
	Path        string // 相对 PhotosRoot 的路径，FS 真相的锚点
	SHA256      string
	TakenAt     int64  // EXIF 拍摄时间（unix秒），缺失时为 mtime
	Mtime       int64
	MtimeNS     int64 // 纳秒级修改时间：落库用于 sha256 缓存失效判定，同时用于缩略图缓存指纹；不进 API
	Width       int
	Height      int
	MediaType   string // image / video / cr2
	SizeBytes   int64
	ExifJSON    string
	ThumbStatus int    // 0 待生成 1 已生成 2 失败
	IndexedAt   int64
}

func Open(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	var err error
	DB, err = sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=5000")
	if err != nil {
		return err
	}
	if err := DB.Ping(); err != nil {
		return err
	}
	return migrate()
}

func migrate() error {
	stmts := []string{
		`CREATE TABLE IF NOT EXISTS assets (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			path TEXT NOT NULL UNIQUE,
			sha256 TEXT NOT NULL DEFAULT '',
			taken_at INTEGER NOT NULL DEFAULT 0,
			mtime INTEGER NOT NULL DEFAULT 0,
			mtime_ns INTEGER NOT NULL DEFAULT 0,
			width INTEGER NOT NULL DEFAULT 0,
			height INTEGER NOT NULL DEFAULT 0,
			media_type TEXT NOT NULL DEFAULT '',
			size_bytes INTEGER NOT NULL DEFAULT 0,
			exif_json TEXT NOT NULL DEFAULT '{}',
			thumb_status INTEGER NOT NULL DEFAULT 0,
			indexed_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_assets_taken ON assets(taken_at)`,
		`CREATE INDEX IF NOT EXISTS idx_assets_sha ON assets(sha256)`,
		`CREATE INDEX IF NOT EXISTS idx_assets_size ON assets(size_bytes)`,
		`CREATE TABLE IF NOT EXISTS tasks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			type TEXT NOT NULL,
			target TEXT NOT NULL,
			status TEXT NOT NULL DEFAULT 'pending',
			priority INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_tasks_status ON tasks(status, priority)`,
		`CREATE TABLE IF NOT EXISTS dup_tasks (
			id TEXT PRIMARY KEY,
			sources_json TEXT NOT NULL DEFAULT '[]',
			source_files_json TEXT NOT NULL DEFAULT '[]',
			ordered_json TEXT NOT NULL DEFAULT '[]',
			cursor INTEGER NOT NULL DEFAULT 0,
			total INTEGER NOT NULL DEFAULT 0,
			processed INTEGER NOT NULL DEFAULT 0,
			skipped INTEGER NOT NULL DEFAULT 0,
			groups_json TEXT NOT NULL DEFAULT '[]',
			status TEXT NOT NULL DEFAULT 'queued',
			elapsed_ms INTEGER NOT NULL DEFAULT 0,
			error TEXT NOT NULL DEFAULT '',
			created_at INTEGER NOT NULL DEFAULT 0,
			finished_at INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE INDEX IF NOT EXISTS idx_dup_tasks_status ON dup_tasks(status, created_at)`,
		`CREATE TABLE IF NOT EXISTS settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		)`,
	}
	for _, s := range stmts {
		if _, err := DB.Exec(s); err != nil {
			return fmt.Errorf("migrate: %w", err)
		}
	}
	// 旧库补列：CREATE TABLE IF NOT EXISTS 不会给已存在的表加字段。
	rows, err := DB.Query(`PRAGMA table_info(assets)`)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	hasMtimeNS := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return fmt.Errorf("migrate: %w", err)
		}
		if name == "mtime_ns" {
			hasMtimeNS = true
		}
	}
	rows.Close()
	if !hasMtimeNS {
		if _, err := DB.Exec(`ALTER TABLE assets ADD COLUMN mtime_ns INTEGER NOT NULL DEFAULT 0`); err != nil {
			return fmt.Errorf("migrate add mtime_ns: %w", err)
		}
	}
	return nil
}

// UpsertAsset 插入或更新一条资产（扫描时用）。
func UpsertAsset(a *Asset) error {
	_, err := DB.Exec(`INSERT INTO assets
		(path, sha256, taken_at, mtime, mtime_ns, width, height, media_type, size_bytes, exif_json, thumb_status, indexed_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(path) DO UPDATE SET
			sha256=excluded.sha256, taken_at=excluded.taken_at, mtime=excluded.mtime,
			mtime_ns=excluded.mtime_ns,
			width=excluded.width, height=excluded.height, media_type=excluded.media_type,
			size_bytes=excluded.size_bytes, exif_json=excluded.exif_json,
			indexed_at=excluded.indexed_at`,
		a.Path, a.SHA256, a.TakenAt, a.Mtime, a.MtimeNS, a.Width, a.Height,
		a.MediaType, a.SizeBytes, a.ExifJSON, a.ThumbStatus, a.IndexedAt)
	return err
}

// SetAssetHash 回填按需计算出的 sha256 与对应指纹，供后续扫描复用。
func SetAssetHash(rel, hash string, mtimeNS int64) error {
	_, err := DB.Exec(`UPDATE assets SET sha256=?, mtime_ns=? WHERE path=?`, hash, mtimeNS, rel)
	return err
}

// DeleteByPath 删除一条索引（文件被外部删除时）。
func DeleteByPath(rel string) error {
	_, err := DB.Exec(`DELETE FROM assets WHERE path=?`, rel)
	return err
}

// PathsUnderPrefix 返回位于目录前缀 prefix 之下的所有索引路径。
// 用 Go 层做 "/" 边界前缀判断，而不是 SQL LIKE —— 避免目录名里的 _ % 被
// 当成 LIKE 通配符（如 "2025 猫手机" 不能误匹配 "2025-2026 猫手机"）。
func PathsUnderPrefix(prefix string) ([]string, error) {
	prefix = strings.Trim(prefix, "/")
	rows, err := DB.Query(`SELECT path FROM assets`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		p = strings.Trim(p, "/")
		if prefix == "" || p == prefix || strings.HasPrefix(p, prefix+"/") {
			out = append(out, p)
		}
	}
	return out, rows.Err()
}

// GetByPath 按相对路径取资产。
func GetByPath(rel string) (*Asset, error) {
	a := &Asset{}
	err := DB.QueryRow(`SELECT id,path,sha256,taken_at,mtime,mtime_ns,width,height,media_type,size_bytes,exif_json,thumb_status,indexed_at
		FROM assets WHERE path=?`, rel).Scan(
		&a.ID, &a.Path, &a.SHA256, &a.TakenAt, &a.Mtime, &a.MtimeNS, &a.Width, &a.Height,
		&a.MediaType, &a.SizeBytes, &a.ExifJSON, &a.ThumbStatus, &a.IndexedAt)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// TopCategories 列出全部顶层目录（大类），用于「全部 ▼」下拉。
func TopCategories() ([]string, error) {
	rows, err := DB.Query(`SELECT DISTINCT substr(path, 1, instr(path||'/', '/')-1) AS cat
		FROM assets WHERE instr(path,'/')>0 ORDER BY cat`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var c string
		if err := rows.Scan(&c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// Timeline 按日期分组返回某大类下的资产（时间线视图）。
func Timeline(category string, limit, offset int) ([]Asset, error) {
	q := `SELECT id,path,sha256,taken_at,mtime,mtime_ns,width,height,media_type,size_bytes,exif_json,thumb_status,indexed_at
		FROM assets`
	args := []interface{}{}
	if category != "" && category != "全部" {
		q += ` WHERE path LIKE ?`
		args = append(args, category+"/%")
	}
	q += ` ORDER BY taken_at DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

func scanAssets(rows *sql.Rows) ([]Asset, error) {
	var out []Asset
	for rows.Next() {
		var a Asset
		if err := rows.Scan(&a.ID, &a.Path, &a.SHA256, &a.TakenAt, &a.Mtime, &a.MtimeNS, &a.Width, &a.Height,
			&a.MediaType, &a.SizeBytes, &a.ExifJSON, &a.ThumbStatus, &a.IndexedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CountAssets 资产总数（可按大类过滤）。
func CountAssets(category string) (int, error) {
	var n int
	q := `SELECT COUNT(*) FROM assets`
	args := []interface{}{}
	if category != "" && category != "全部" {
		q += ` WHERE path LIKE ?`
		args = append(args, category+"/%")
	}
	err := DB.QueryRow(q, args...).Scan(&n)
	return n, err
}

// Enqueue 入队一个后台任务。
func Enqueue(typ, target string, priority int) error {
	// 同一 target 的 pending 任务不重复入队
	var n int
	DB.QueryRow(`SELECT COUNT(*) FROM tasks WHERE type=? AND target=? AND status='pending'`, typ, target).Scan(&n)
	if n > 0 {
		return nil
	}
	_, err := DB.Exec(`INSERT INTO tasks(type,target,status,priority,created_at) VALUES(?,?,'pending',?,?)`,
		typ, target, priority, time.Now().Unix())
	return err
}

// PromoteTasks 把指定路径的 pending 任务优先级顶到 priority（幂等）。
// 已在生成中（status='running'）或已完成的任务不动。返回本次实际提升的数量。
// 用于切换相册/目录时让当前可见的缩略图插队优先执行。
func PromoteTasks(paths []string, priority int) (int, error) {
	if len(paths) == 0 {
		return 0, nil
	}
	total := 0
	// 分批，避免单条 SQL 参数过多（SQLite 默认上限 999）
	const batch = 400
	for start := 0; start < len(paths); start += batch {
		end := start + batch
		if end > len(paths) {
			end = len(paths)
		}
		chunk := paths[start:end]
		placeholders := make([]string, len(chunk))
		// 参数顺序须与 SQL 占位符一致：SET priority=? → IN(target...) → priority < ?
		args := make([]interface{}, 0, len(chunk)+2)
		args = append(args, priority)
		for i, p := range chunk {
			placeholders[i] = "?"
			args = append(args, p)
		}
		args = append(args, priority)
		q := `UPDATE tasks SET priority=? WHERE status='pending' AND type='thumb' AND target IN (` +
			strings.Join(placeholders, ",") + `) AND priority < ?`
		res, err := DB.Exec(q, args...)
		if err != nil {
			return total, err
		}
		n, _ := res.RowsAffected()
		total += int(n)
	}
	return total, nil
}

// RequeueTask 把任务退回 pending（worker 被打断时用），保持其优先级。
func RequeueTask(id int64) error {
	_, err := DB.Exec(`UPDATE tasks SET status='pending' WHERE id=?`, id)
	return err
}

// ClaimTask 取任务并原子标记为 running，避免多个 worker 取到同一个（当前单并发，但为打断机制预留）。
func ClaimTask() (*struct {
	ID     int64
	Type   string
	Target string
}, error) {
	tx, err := DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t := &struct {
		ID     int64
		Type   string
		Target string
	}{}
	err = tx.QueryRow(`SELECT id,type,target FROM tasks WHERE status='pending'
		ORDER BY priority DESC, id ASC LIMIT 1`).Scan(&t.ID, &t.Type, &t.Target)
	if err != nil {
		return nil, err
	}
	if _, err := tx.Exec(`UPDATE tasks SET status='running' WHERE id=?`, t.ID); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return t, nil
}

// FinishRunningTask 结束 running 任务。
func FinishRunningTask(id int64, failed bool, errMsg string) error {
	status := "done"
	if failed {
		status = "failed"
	}
	_, err := DB.Exec(`UPDATE tasks SET status=?, error=? WHERE id=?`, status, errMsg, id)
	return err
}

// CleanDoneTasks 清理已完成/失败的任务记录，防止队列表无限膨胀。
func CleanDoneTasks() error {
	_, err := DB.Exec(`DELETE FROM tasks WHERE status IN ('done','failed')`)
	return err
}

// NextTask 取一个待处理任务。
func NextTask() (*struct {
	ID      int64
	Type    string
	Target  string
	Error   string
}, error) {
	t := &struct {
		ID     int64
		Type   string
		Target string
		Error  string
	}{}
	err := DB.QueryRow(`SELECT id,type,target,error FROM tasks WHERE status='pending'
		ORDER BY priority DESC, id ASC LIMIT 1`).Scan(&t.ID, &t.Type, &t.Target, &t.Error)
	if err != nil {
		return nil, err
	}
	return t, nil
}

// FinishTask 标记任务完成或失败。
func FinishTask(id int64, failed bool, errMsg string) error {
	status := "done"
	if failed {
		status = "failed"
	}
	_, err := DB.Exec(`UPDATE tasks SET status=?, error=? WHERE id=?`, status, errMsg, id)
	return err
}

// Stats 返回索引/缩略图进度。
func Stats() (map[string]int, error) {
	m := map[string]int{}
	queries := map[string]string{
		"total_assets": `SELECT COUNT(*) FROM assets`,
		"thumb_done":   `SELECT COUNT(*) FROM assets WHERE thumb_status=1`,
		"thumb_fail":   `SELECT COUNT(*) FROM assets WHERE thumb_status=2`,
		"task_pending": `SELECT COUNT(*) FROM tasks WHERE status='pending'`,
		"task_done":    `SELECT COUNT(*) FROM tasks WHERE status='done'`,
	}
	for k, q := range queries {
		var n int
		if err := DB.QueryRow(q).Scan(&n); err != nil {
			return nil, err
		}
		m[k] = n
	}
	return m, nil
}

// GetSetting 读取一个设置项；不存在时返回默认值 def。
func GetSetting(key, def string) string {
	var v string
	err := DB.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&v)
	if err != nil {
		return def
	}
	return v
}

// SetSetting 写入一个设置项（upsert）。
func SetSetting(key, value string) error {
	_, err := DB.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

// SetThumbStatus 更新缩略图状态。
func SetThumbStatus(id int64, status int) error {
	_, err := DB.Exec(`UPDATE assets SET thumb_status=? WHERE id=?`, status, id)
	return err
}

// SetThumbStatusByPath 按路径更新缩略图状态（扫描回调里 ID 可能未回填）。
func SetThumbStatusByPath(path string, status int) error {
	_, err := DB.Exec(`UPDATE assets SET thumb_status=? WHERE path=?`, status, path)
	return err
}

// AssetsBySize 按大小取候选资产（查重剪枝用），顺序按 id 稳定。
func AssetsBySize(size int64) ([]Asset, error) {
	q := `SELECT id,path,sha256,taken_at,mtime,mtime_ns,width,height,media_type,size_bytes,exif_json,thumb_status,indexed_at
		FROM assets WHERE size_bytes=? ORDER BY id ASC`
	rows, err := DB.Query(q, size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// AssetsByHash 按内容 hash 取同组资产，供清理时反查同内容副本。
func AssetsByHash(hash string) ([]Asset, error) {
	if hash == "" {
		return nil, nil
	}
	q := `SELECT id,path,sha256,taken_at,mtime,mtime_ns,width,height,media_type,size_bytes,exif_json,thumb_status,indexed_at
		FROM assets WHERE sha256=? ORDER BY id ASC`
	rows, err := DB.Query(q, hash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAssets(rows)
}

// IsExcludedPath 隐藏目录（派生目录/回收站）应从索引中排除。
// 回收站现位于照片根下的 .tutupic_trash，与照片同挂载以支持瞬时 rename。
func IsExcludedPath(rel string) bool {
	for _, p := range strings.Split(rel, "/") {
		if strings.HasPrefix(p, ".") {
			return true
		}
	}
	return false
}
