// Package database stores query history and batch-task history in SQLite.
//
// Rust source: src/rust/src/database.rs.
// The file name stays icp_history.db. Tables stay search_history and
// batch_task_history so existing files still open.
package database

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

// DB is the SQLite store.
type DB struct {
	sqlDB *sql.DB
	mu    sync.Mutex
}

// Open opens the SQLite database at path, configures a 30 second busy
// timeout, and creates the history tables and indexes.
func Open(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	sqlDB.SetMaxIdleConns(1)
	if _, err := sqlDB.Exec("PRAGMA busy_timeout = 30000"); err != nil {
		sqlDB.Close()
		return nil, err
	}
	db := &DB{sqlDB: sqlDB}
	if err := db.init(); err != nil {
		sqlDB.Close()
		return nil, err
	}
	return db, nil
}

func (db *DB) init() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	_, err := db.sqlDB.Exec(`
            CREATE TABLE IF NOT EXISTS search_history (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                search_type TEXT NOT NULL,
                search_keyword TEXT NOT NULL,
                result_count INTEGER DEFAULT 0,
                search_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                result_data TEXT
            );
            CREATE TABLE IF NOT EXISTS batch_task_history (
                id INTEGER PRIMARY KEY AUTOINCREMENT,
                task_name TEXT NOT NULL UNIQUE,
                task_type TEXT NOT NULL,
                total_count INTEGER DEFAULT 0,
                completed_count INTEGER DEFAULT 0,
                success_count INTEGER DEFAULT 0,
                status TEXT DEFAULT 'running',
                result_file TEXT,
                create_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                update_time TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
                finish_time TIMESTAMP
            );
            CREATE INDEX IF NOT EXISTS idx_search_time ON search_history(search_time DESC);
            CREATE INDEX IF NOT EXISTS idx_search_type ON search_history(search_type);
            CREATE INDEX IF NOT EXISTS idx_batch_create_time ON batch_task_history(create_time DESC);
            CREATE INDEX IF NOT EXISTS idx_batch_status ON batch_task_history(status);
            `)
	return err
}

func valueString(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	case time.Time:
		return t.Format("2006-01-02 15:04:05")
	default:
		return fmt.Sprint(t)
	}
}

// nowLocal formats the current local time like SQLite's CURRENT_TIMESTAMP but
// in the process timezone. The table defaults stay as they are so old
// databases open unchanged; every Go write sets the time columns explicitly,
// which keeps search_time, create_time, update_time and finish_time on one
// clock instead of mixing UTC defaults with local finish_time values.
func nowLocal() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func nullableString(v any) (string, bool) {
	if v == nil {
		return "", false
	}
	return valueString(v), true
}

type historyRow struct {
	ID            int64  `json:"id"`
	SearchType    string `json:"search_type"`
	SearchKeyword string `json:"search_keyword"`
	ResultCount   int64  `json:"result_count"`
	SearchTime    string `json:"search_time"`
}

type historyDetailRow struct {
	ID            int64           `json:"id"`
	SearchType    string          `json:"search_type"`
	SearchKeyword string          `json:"search_keyword"`
	ResultCount   int64           `json:"result_count"`
	SearchTime    string          `json:"search_time"`
	ResultData    json.RawMessage `json:"result_data"`
}

type batchTaskRow struct {
	ID             int64   `json:"id"`
	TaskName       string  `json:"task_name"`
	TaskType       string  `json:"task_type"`
	TotalCount     int64   `json:"total_count"`
	CompletedCount int64   `json:"completed_count"`
	SuccessCount   int64   `json:"success_count"`
	Status         string  `json:"status"`
	ResultFile     *string `json:"result_file"`
	CreateTime     string  `json:"create_time"`
	UpdateTime     string  `json:"update_time"`
	FinishTime     *string `json:"finish_time"`
}

// AddHistory inserts a search history record and returns its ID.
func (db *DB) AddHistory(searchType, keyword string, resultCount int64, resultData json.RawMessage) (int64, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	var data any
	if len(resultData) > 0 {
		data = string(resultData)
	}
	res, err := db.sqlDB.Exec(
		"INSERT INTO search_history (search_type, search_keyword, result_count, result_data, search_time) VALUES (?1, ?2, ?3, ?4, ?5)",
		searchType, keyword, resultCount, data, nowLocal(),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// GetHistory returns search history rows as JSON objects.
func (db *DB) GetHistory(limit, offset int64, searchType string) ([]json.RawMessage, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if searchType != "" {
		rows, err = db.sqlDB.Query(
			"SELECT id, search_type, search_keyword, result_count, search_time FROM search_history WHERE search_type = ?1 ORDER BY search_time DESC LIMIT ?2 OFFSET ?3",
			searchType, limit, offset,
		)
	} else {
		rows, err = db.sqlDB.Query(
			"SELECT id, search_type, search_keyword, result_count, search_time FROM search_history ORDER BY search_time DESC LIMIT ?1 OFFSET ?2",
			limit, offset,
		)
	}
	if err != nil {
		return []json.RawMessage{}, err
	}
	defer rows.Close()

	out := make([]json.RawMessage, 0)
	for rows.Next() {
		var (
			id            int64
			st, kw        string
			resultCount   int64
			searchTimeRaw any
		)
		if err := rows.Scan(&id, &st, &kw, &resultCount, &searchTimeRaw); err != nil {
			return []json.RawMessage{}, err
		}
		raw, err := json.Marshal(historyRow{
			ID:            id,
			SearchType:    st,
			SearchKeyword: kw,
			ResultCount:   resultCount,
			SearchTime:    valueString(searchTimeRaw),
		})
		if err != nil {
			return []json.RawMessage{}, err
		}
		out = append(out, raw)
	}
	if err := rows.Err(); err != nil {
		return []json.RawMessage{}, err
	}
	return out, nil
}

// GetHistoryDetail returns one search history record including result_data.
func (db *DB) GetHistoryDetail(id int64) (json.RawMessage, bool, error) {
	var (
		rowID         int64
		st, kw        string
		resultCount   int64
		searchTimeRaw any
		resultDataRaw any
	)
	err := db.sqlDB.QueryRow(
		"SELECT id, search_type, search_keyword, result_count, search_time, result_data FROM search_history WHERE id = ?1",
		id,
	).Scan(&rowID, &st, &kw, &resultCount, &searchTimeRaw, &resultDataRaw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}

	resultData := json.RawMessage("null")
	if s, ok := nullableString(resultDataRaw); ok && json.Valid([]byte(s)) {
		resultData = json.RawMessage(s)
	}
	raw, err := json.Marshal(historyDetailRow{
		ID:            rowID,
		SearchType:    st,
		SearchKeyword: kw,
		ResultCount:   resultCount,
		SearchTime:    valueString(searchTimeRaw),
		ResultData:    resultData,
	})
	if err != nil {
		return nil, false, err
	}
	return raw, true, nil
}

// DeleteHistory deletes a search history record by ID.
func (db *DB) DeleteHistory(id int64) (bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	res, err := db.sqlDB.Exec("DELETE FROM search_history WHERE id = ?1", id)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

// ClearHistory deletes search history records, optionally filtered by type.
func (db *DB) ClearHistory(searchType string) error {
	db.mu.Lock()
	defer db.mu.Unlock()

	if searchType != "" {
		_, err := db.sqlDB.Exec("DELETE FROM search_history WHERE search_type = ?1", searchType)
		return err
	}
	_, err := db.sqlDB.Exec("DELETE FROM search_history")
	return err
}

// HistoryCount returns the number of search history records.
func (db *DB) HistoryCount(searchType string) (int64, error) {
	var (
		count int64
		err   error
	)
	if searchType != "" {
		err = db.sqlDB.QueryRow("SELECT COUNT(*) FROM search_history WHERE search_type = ?1", searchType).Scan(&count)
	} else {
		err = db.sqlDB.QueryRow("SELECT COUNT(*) FROM search_history").Scan(&count)
	}
	if err != nil {
		return 0, err
	}
	return count, nil
}

// AddBatchTask inserts a batch task history record with status running.
func (db *DB) AddBatchTask(name, taskType string, total int64) (int64, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	now := nowLocal()
	res, err := db.sqlDB.Exec(
		"INSERT INTO batch_task_history (task_name, task_type, total_count, status, create_time, update_time) VALUES (?1, ?2, ?3, 'running', ?4, ?5)",
		name, taskType, total, now, now,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateBatchTask updates a batch task; empty strings leave fields unchanged.
func (db *DB) UpdateBatchTask(name string, completed, success *int64, status, resultFile, finishTime string) bool {
	db.mu.Lock()
	defer db.mu.Unlock()

	sets := []string{"update_time = ?1"}
	args := make([]any, 0, 6)
	args = append(args, nowLocal())

	if completed != nil {
		sets = append(sets, fmt.Sprintf("completed_count = ?%d", len(args)+1))
		args = append(args, *completed)
	}
	if success != nil {
		sets = append(sets, fmt.Sprintf("success_count = ?%d", len(args)+1))
		args = append(args, *success)
	}
	if status != "" {
		sets = append(sets, fmt.Sprintf("status = ?%d", len(args)+1))
		args = append(args, status)
	}
	if resultFile != "" {
		sets = append(sets, fmt.Sprintf("result_file = ?%d", len(args)+1))
		args = append(args, resultFile)
	}
	if finishTime != "" {
		sets = append(sets, fmt.Sprintf("finish_time = ?%d", len(args)+1))
		args = append(args, finishTime)
	}
	nameIdx := len(args) + 1
	args = append(args, name)
	sqlText := fmt.Sprintf(
		"UPDATE batch_task_history SET %s WHERE task_name = ?%d",
		joinSets(sets), nameIdx,
	)
	if _, err := db.sqlDB.Exec(sqlText, args...); err != nil {
		return false
	}
	return true
}

func joinSets(sets []string) string {
	out := sets[0]
	for _, s := range sets[1:] {
		out += ", " + s
	}
	return out
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanBatchTaskRow(row rowScanner) (json.RawMessage, error) {
	var (
		id                           int64
		taskName, taskType, status   string
		total, completed, success    int64
		resultFileRaw, finishTimeRaw any
		createTimeRaw, updateTimeRaw any
	)
	if err := row.Scan(
		&id, &taskName, &taskType, &total, &completed, &success,
		&status, &resultFileRaw, &createTimeRaw, &updateTimeRaw, &finishTimeRaw,
	); err != nil {
		return nil, err
	}
	var resultFile *string
	if s, ok := nullableString(resultFileRaw); ok {
		resultFile = &s
	}
	var finishTime *string
	if s, ok := nullableString(finishTimeRaw); ok {
		finishTime = &s
	}
	return json.Marshal(batchTaskRow{
		ID:             id,
		TaskName:       taskName,
		TaskType:       taskType,
		TotalCount:     total,
		CompletedCount: completed,
		SuccessCount:   success,
		Status:         status,
		ResultFile:     resultFile,
		CreateTime:     valueString(createTimeRaw),
		UpdateTime:     valueString(updateTimeRaw),
		FinishTime:     finishTime,
	})
}

// ListBatchTasks returns batch task rows as JSON objects.
func (db *DB) ListBatchTasks(limit, offset int64, status string) ([]json.RawMessage, error) {
	sqlBase := "SELECT id, task_name, task_type, total_count, completed_count, success_count, status, result_file, create_time, update_time, finish_time FROM batch_task_history"
	var (
		rows *sql.Rows
		err  error
	)
	if status != "" {
		rows, err = db.sqlDB.Query(
			sqlBase+" WHERE status = ?1 ORDER BY create_time DESC LIMIT ?2 OFFSET ?3",
			status, limit, offset,
		)
	} else {
		rows, err = db.sqlDB.Query(
			sqlBase+" ORDER BY create_time DESC LIMIT ?1 OFFSET ?2",
			limit, offset,
		)
	}
	if err != nil {
		return []json.RawMessage{}, err
	}
	defer rows.Close()

	out := make([]json.RawMessage, 0)
	for rows.Next() {
		raw, err := scanBatchTaskRow(rows)
		if err != nil {
			return []json.RawMessage{}, err
		}
		out = append(out, raw)
	}
	if err := rows.Err(); err != nil {
		return []json.RawMessage{}, err
	}
	return out, nil
}

// GetBatchTask returns one batch task row by name.
func (db *DB) GetBatchTask(name string) (json.RawMessage, bool, error) {
	row := db.sqlDB.QueryRow(
		"SELECT id, task_name, task_type, total_count, completed_count, success_count, status, result_file, create_time, update_time, finish_time FROM batch_task_history WHERE task_name = ?1",
		name,
	)
	raw, err := scanBatchTaskRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return raw, true, nil
}

// BatchTaskCount returns the number of batch task rows.
func (db *DB) BatchTaskCount(status string) (int64, error) {
	var (
		count int64
		err   error
	)
	if status != "" {
		err = db.sqlDB.QueryRow("SELECT COUNT(*) FROM batch_task_history WHERE status = ?1", status).Scan(&count)
	} else {
		err = db.sqlDB.QueryRow("SELECT COUNT(*) FROM batch_task_history").Scan(&count)
	}
	if err != nil {
		return 0, err
	}
	return count, nil
}

// DeleteBatchTask deletes a batch task row and its result file.
func (db *DB) DeleteBatchTask(name string) (bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()

	var resultFileRaw any
	err := db.sqlDB.QueryRow(
		"SELECT result_file FROM batch_task_history WHERE task_name = ?1",
		name,
	).Scan(&resultFileRaw)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	resultFile, hasResultFile := nullableString(resultFileRaw)

	res, err := db.sqlDB.Exec("DELETE FROM batch_task_history WHERE task_name = ?1", name)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	if hasResultFile && resultFile != "" {
		if _, err := os.Stat(resultFile); err == nil {
			_ = os.Remove(resultFile)
		}
	}
	return true, nil
}
