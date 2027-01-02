package db

import (
	"encoding/json"
	"fmt"
)

// DupTaskItem / DupTaskGroup 是重复扫描检查点里积累的原始分组（含尚未成组的单项）。
type DupTaskItem struct {
	Path     string `json:"path"`
	Size     int64  `json:"size"`
	ThumbURL string `json:"thumb_url"`
	Selected bool   `json:"selected"`
	Mtime    int64  `json:"mtime"`
}

type DupTaskGroup struct {
	Hash  string        `json:"hash"`
	Items []DupTaskItem `json:"items"`
}

// DupTask 是一条重复文件扫描任务，持久化到 dup_tasks，支持服务重启后续跑。
type DupTask struct {
	ID          string         `json:"scan_id"`
	Sources     []string       `json:"sources"`      // 用户原始选中的路径（用于 UI 摘要）
	SourceFiles []string       `json:"source_files"` // 展开后的原选中文件集合（决定 selected 标记与进度分母）
	Ordered     []string       `json:"ordered"`      // 扫描计划，自然碰到顺序
	Cursor      int            `json:"cursor"`       // Ordered 已处理到的位置（检查点）
	Total       int            `json:"total"`        // 进度分母 = len(SourceFiles)
	Processed   int            `json:"processed"`
	Skipped     int            `json:"skipped"`
	Groups      []DupTaskGroup `json:"groups"`
	Status      string         `json:"status"` // queued / running / done / cancelled
	ElapsedMS   int64          `json:"elapsed_ms"`
	Error       string         `json:"error"`
	CreatedAt   int64          `json:"created_at"`  // unix ns，兼作 FIFO 排序键
	FinishedAt  int64          `json:"finished_at"` // unix ns，0 表示未结束
}

func marshalDupJSON(v interface{}) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "[]"
	}
	return string(b)
}

func scanDupTask(scan func(dest ...interface{}) error) (*DupTask, error) {
	var t DupTask
	var sources, sourceFiles, ordered, groups string
	if err := scan(&t.ID, &sources, &sourceFiles, &ordered, &t.Cursor, &t.Total,
		&t.Processed, &t.Skipped, &groups, &t.Status, &t.ElapsedMS, &t.Error,
		&t.CreatedAt, &t.FinishedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(sources), &t.Sources); err != nil {
		t.Sources = []string{}
	}
	if err := json.Unmarshal([]byte(sourceFiles), &t.SourceFiles); err != nil {
		t.SourceFiles = []string{}
	}
	if err := json.Unmarshal([]byte(ordered), &t.Ordered); err != nil {
		t.Ordered = []string{}
	}
	if err := json.Unmarshal([]byte(groups), &t.Groups); err != nil {
		t.Groups = []DupTaskGroup{}
	}
	if t.Sources == nil {
		t.Sources = []string{}
	}
	if t.SourceFiles == nil {
		t.SourceFiles = []string{}
	}
	if t.Ordered == nil {
		t.Ordered = []string{}
	}
	if t.Groups == nil {
		t.Groups = []DupTaskGroup{}
	}
	return &t, nil
}

const dupTaskCols = `id, sources_json, source_files_json, ordered_json, cursor, total,
	processed, skipped, groups_json, status, elapsed_ms, error, created_at, finished_at`

// InsertDupTask 新建一条 queued 任务。
func InsertDupTask(t *DupTask) error {
	if t.Sources == nil {
		t.Sources = []string{}
	}
	if t.SourceFiles == nil {
		t.SourceFiles = []string{}
	}
	if t.Ordered == nil {
		t.Ordered = []string{}
	}
	if t.Groups == nil {
		t.Groups = []DupTaskGroup{}
	}
	if t.Status == "" {
		t.Status = "queued"
	}
	_, err := DB.Exec(`INSERT INTO dup_tasks (`+dupTaskCols+`)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		t.ID, marshalDupJSON(t.Sources), marshalDupJSON(t.SourceFiles), marshalDupJSON(t.Ordered),
		t.Cursor, t.Total, t.Processed, t.Skipped, marshalDupJSON(t.Groups),
		t.Status, t.ElapsedMS, t.Error, t.CreatedAt, t.FinishedAt)
	return err
}

func GetDupTask(id string) (*DupTask, error) {
	return scanDupTask(DB.QueryRow(`SELECT `+dupTaskCols+` FROM dup_tasks WHERE id=?`, id).Scan)
}

// ListDupTasks 按创建时间倒序返回全部任务（UI 列表：最新在前）。
func ListDupTasks() ([]DupTask, error) {
	rows, err := DB.Query(`SELECT ` + dupTaskCols + ` FROM dup_tasks ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DupTask{}
	for rows.Next() {
		t, err := scanDupTask(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// PendingDupTasks 按创建时间正序返回尚未结束的任务（worker FIFO 串行执行 / 重启续跑）。
func PendingDupTasks() ([]DupTask, error) {
	rows, err := DB.Query(`SELECT ` + dupTaskCols + ` FROM dup_tasks
		WHERE status IN ('queued','running') ORDER BY created_at ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DupTask{}
	for rows.Next() {
		t, err := scanDupTask(rows.Scan)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// SaveDupTaskCheckpoint 原子保存游标、已积累分组与统计。
// ordered_json / source_files_json / total 在 InsertDupTask 时一次性写入，不再每批重写，
// 避免大目录下每 10 个文件重复序列化整个扫描计划造成写放大。
func SaveDupTaskCheckpoint(t *DupTask) error {
	res, err := DB.Exec(`UPDATE dup_tasks SET
		cursor=?, processed=?, skipped=?, groups_json=?,
		status=?, elapsed_ms=?, error=? WHERE id=?`,
		t.Cursor, t.Processed, t.Skipped, marshalDupJSON(t.Groups),
		t.Status, t.ElapsedMS, t.Error, t.ID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("dup task %s not found", t.ID)
	}
	return nil
}

func SetDupTaskStatus(id, status string, finishedAt int64, errMsg string) error {
	_, err := DB.Exec(`UPDATE dup_tasks SET status=?, finished_at=?, error=? WHERE id=?`,
		status, finishedAt, errMsg, id)
	return err
}

func DeleteDupTask(id string) error {
	_, err := DB.Exec(`DELETE FROM dup_tasks WHERE id=?`, id)
	return err
}
