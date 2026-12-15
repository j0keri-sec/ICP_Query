package database_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/j0keri-sec/ICP_Query/pkg/database"
)

func openTestDB(t *testing.T) *database.DB {
	t.Helper()
	db, err := database.Open(filepath.Join(t.TempDir(), "icp_history.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	return db
}

func decodeJSON(t *testing.T, raw json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal %s: %v", string(raw), err)
	}
	return out
}

func TestHistoryRoundTrip(t *testing.T) {
	db := openTestDB(t)

	payload := json.RawMessage(`{"items":[{"domain":"example.com"}],"total":1}`)
	id, err := db.AddHistory("web", "example.com", 1, payload)
	if err != nil {
		t.Fatalf("AddHistory: %v", err)
	}
	if id <= 0 {
		t.Fatalf("AddHistory id = %d, want > 0", id)
	}

	count, err := db.HistoryCount("")
	if err != nil {
		t.Fatalf("HistoryCount: %v", err)
	}
	if count != 1 {
		t.Fatalf("HistoryCount(\"\") = %d, want 1", count)
	}

	rows, err := db.GetHistory(10, 0, "")
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("GetHistory len = %d, want 1", len(rows))
	}
	row := decodeJSON(t, rows[0])
	if row["search_keyword"] != "example.com" {
		t.Errorf("search_keyword = %v, want example.com", row["search_keyword"])
	}
	if row["search_type"] != "web" {
		t.Errorf("search_type = %v, want web", row["search_type"])
	}
	if row["result_count"] != float64(1) {
		t.Errorf("result_count = %v, want 1", row["result_count"])
	}
	if row["id"] != float64(id) {
		t.Errorf("id = %v, want %d", row["id"], id)
	}
	if s, ok := row["search_time"].(string); !ok || s == "" {
		t.Errorf("search_time = %v, want non-empty string", row["search_time"])
	}

	detail, ok, err := db.GetHistoryDetail(id)
	if err != nil {
		t.Fatalf("GetHistoryDetail: %v", err)
	}
	if !ok {
		t.Fatal("GetHistoryDetail ok = false, want true")
	}
	detailObj := decodeJSON(t, detail)
	var wantPayload any
	if err := json.Unmarshal(payload, &wantPayload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if !reflect.DeepEqual(detailObj["result_data"], wantPayload) {
		t.Errorf("result_data = %#v, want %#v", detailObj["result_data"], wantPayload)
	}
	if detailObj["search_keyword"] != "example.com" {
		t.Errorf("detail search_keyword = %v, want example.com", detailObj["search_keyword"])
	}

	if _, ok, err := db.GetHistoryDetail(999999); err != nil {
		t.Fatalf("GetHistoryDetail missing: %v", err)
	} else if ok {
		t.Error("GetHistoryDetail missing ok = true, want false")
	}

	if _, err := db.AddHistory("app", "app.example.com", 2, json.RawMessage(`{"items":[]}`)); err != nil {
		t.Fatalf("AddHistory app: %v", err)
	}

	webRows, err := db.GetHistory(10, 0, "web")
	if err != nil {
		t.Fatalf("GetHistory web: %v", err)
	}
	if len(webRows) != 1 {
		t.Fatalf("GetHistory(web) len = %d, want 1", len(webRows))
	}
	if got := decodeJSON(t, webRows[0])["search_keyword"]; got != "example.com" {
		t.Errorf("GetHistory(web) keyword = %v, want example.com", got)
	}

	appRows, err := db.GetHistory(10, 0, "app")
	if err != nil {
		t.Fatalf("GetHistory app: %v", err)
	}
	if len(appRows) != 1 {
		t.Fatalf("GetHistory(app) len = %d, want 1", len(appRows))
	}
	if got := decodeJSON(t, appRows[0])["search_keyword"]; got != "app.example.com" {
		t.Errorf("GetHistory(app) keyword = %v, want app.example.com", got)
	}

	webCount, err := db.HistoryCount("web")
	if err != nil {
		t.Fatalf("HistoryCount web: %v", err)
	}
	if webCount != 1 {
		t.Errorf("HistoryCount(web) = %d, want 1", webCount)
	}
}

func TestDeleteAndClear(t *testing.T) {
	db := openTestDB(t)

	webID, err := db.AddHistory("web", "web.example.com", 1, json.RawMessage(`{"ok":true}`))
	if err != nil {
		t.Fatalf("AddHistory web: %v", err)
	}
	if _, err := db.AddHistory("web", "web2.example.com", 1, json.RawMessage(`{"ok":true}`)); err != nil {
		t.Fatalf("AddHistory web2: %v", err)
	}
	if _, err := db.AddHistory("app", "app.example.com", 1, json.RawMessage(`{"ok":true}`)); err != nil {
		t.Fatalf("AddHistory app: %v", err)
	}

	deleted, err := db.DeleteHistory(999999)
	if err != nil {
		t.Fatalf("DeleteHistory missing: %v", err)
	}
	if deleted {
		t.Error("DeleteHistory missing = true, want false")
	}

	deleted, err = db.DeleteHistory(webID)
	if err != nil {
		t.Fatalf("DeleteHistory existing: %v", err)
	}
	if !deleted {
		t.Error("DeleteHistory existing = false, want true")
	}
	if _, ok, err := db.GetHistoryDetail(webID); err != nil {
		t.Fatalf("GetHistoryDetail after delete: %v", err)
	} else if ok {
		t.Error("GetHistoryDetail after delete ok = true, want false")
	}

	if err := db.ClearHistory("web"); err != nil {
		t.Fatalf("ClearHistory web: %v", err)
	}
	webCount, err := db.HistoryCount("web")
	if err != nil {
		t.Fatalf("HistoryCount web: %v", err)
	}
	if webCount != 0 {
		t.Errorf("HistoryCount(web) = %d, want 0", webCount)
	}
	appCount, err := db.HistoryCount("app")
	if err != nil {
		t.Fatalf("HistoryCount app: %v", err)
	}
	if appCount != 1 {
		t.Errorf("HistoryCount(app) = %d, want 1", appCount)
	}
}

func TestBatchTask(t *testing.T) {
	db := openTestDB(t)

	id, err := db.AddBatchTask("task-a", "web", 10)
	if err != nil {
		t.Fatalf("AddBatchTask: %v", err)
	}
	if id <= 0 {
		t.Fatalf("AddBatchTask id = %d, want > 0", id)
	}
	if _, err := db.AddBatchTask("task-a", "app", 5); err == nil {
		t.Fatal("AddBatchTask duplicate err = nil, want error")
	}

	completed := int64(2)
	success := int64(1)
	if ok := db.UpdateBatchTask("task-a", &completed, &success, "running", "", ""); !ok {
		t.Fatal("UpdateBatchTask initial = false, want true")
	}

	resultFile := filepath.Join(t.TempDir(), "result.json")
	if err := os.WriteFile(resultFile, []byte(`{"done":true}`), 0o644); err != nil {
		t.Fatalf("write result file: %v", err)
	}

	if ok := db.UpdateBatchTask("task-a", nil, nil, "done", resultFile, "2026-12-15 10:00:00"); !ok {
		t.Fatal("UpdateBatchTask done = false, want true")
	}

	detail, ok, err := db.GetBatchTask("task-a")
	if err != nil {
		t.Fatalf("GetBatchTask: %v", err)
	}
	if !ok {
		t.Fatal("GetBatchTask ok = false, want true")
	}
	obj := decodeJSON(t, detail)
	if obj["status"] != "done" {
		t.Errorf("status = %v, want done", obj["status"])
	}
	if obj["completed_count"] != float64(2) {
		t.Errorf("completed_count = %v, want 2", obj["completed_count"])
	}
	if obj["success_count"] != float64(1) {
		t.Errorf("success_count = %v, want 1", obj["success_count"])
	}
	if obj["result_file"] != resultFile {
		t.Errorf("result_file = %v, want %s", obj["result_file"], resultFile)
	}
	if obj["finish_time"] != "2026-12-15 10:00:00" {
		t.Errorf("finish_time = %v, want 2026-12-15 10:00:00", obj["finish_time"])
	}

	doneRows, err := db.ListBatchTasks(10, 0, "done")
	if err != nil {
		t.Fatalf("ListBatchTasks done: %v", err)
	}
	if len(doneRows) != 1 {
		t.Fatalf("ListBatchTasks(done) len = %d, want 1", len(doneRows))
	}
	if got := decodeJSON(t, doneRows[0])["task_name"]; got != "task-a" {
		t.Errorf("ListBatchTasks(done) task_name = %v, want task-a", got)
	}

	runningRows, err := db.ListBatchTasks(10, 0, "running")
	if err != nil {
		t.Fatalf("ListBatchTasks running: %v", err)
	}
	if len(runningRows) != 0 {
		t.Errorf("ListBatchTasks(running) len = %d, want 0", len(runningRows))
	}

	doneCount, err := db.BatchTaskCount("done")
	if err != nil {
		t.Fatalf("BatchTaskCount done: %v", err)
	}
	if doneCount != 1 {
		t.Errorf("BatchTaskCount(done) = %d, want 1", doneCount)
	}

	deleted, err := db.DeleteBatchTask("task-a")
	if err != nil {
		t.Fatalf("DeleteBatchTask: %v", err)
	}
	if !deleted {
		t.Error("DeleteBatchTask = false, want true")
	}
	if _, err := os.Stat(resultFile); !os.IsNotExist(err) {
		t.Errorf("result file still exists or stat error: %v", err)
	}
	if _, ok, err := db.GetBatchTask("task-a"); err != nil {
		t.Fatalf("GetBatchTask after delete: %v", err)
	} else if ok {
		t.Error("GetBatchTask after delete ok = true, want false")
	}
	totalCount, err := db.BatchTaskCount("")
	if err != nil {
		t.Fatalf("BatchTaskCount total: %v", err)
	}
	if totalCount != 0 {
		t.Errorf("BatchTaskCount(\"\") = %d, want 0", totalCount)
	}
}

func TestTimestampsUseLocalClock(t *testing.T) {
	db := openTestDB(t)

	if _, err := db.AddHistory("web", "clock.example.com", 1, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("AddHistory: %v", err)
	}
	if _, err := db.AddBatchTask("clock-task", "web", 1); err != nil {
		t.Fatalf("AddBatchTask: %v", err)
	}
	finishTime := time.Now().Format("2006-01-02 15:04:05")
	if ok := db.UpdateBatchTask("clock-task", nil, nil, "done", "", finishTime); !ok {
		t.Fatal("UpdateBatchTask = false, want true")
	}

	checkLocal := func(field, raw string) {
		t.Helper()
		parsed, err := time.ParseInLocation("2006-01-02 15:04:05", raw, time.Local)
		if err != nil {
			t.Fatalf("%s %q: %v", field, raw, err)
		}
		if delta := parsed.Sub(time.Now()); delta < -30*time.Second || delta > 30*time.Second {
			t.Errorf("%s = %q is %.0fs away from local now; want local time", field, raw, delta.Seconds())
		}
	}

	rows, err := db.GetHistory(10, 0, "")
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("GetHistory len = %d, want 1", len(rows))
	}
	history := decodeJSON(t, rows[0])
	searchTime, _ := history["search_time"].(string)
	checkLocal("search_time", searchTime)

	detail, ok, err := db.GetBatchTask("clock-task")
	if err != nil {
		t.Fatalf("GetBatchTask: %v", err)
	}
	if !ok {
		t.Fatal("GetBatchTask ok = false, want true")
	}
	task := decodeJSON(t, detail)
	createTime, _ := task["create_time"].(string)
	updateTime, _ := task["update_time"].(string)
	gotFinish, _ := task["finish_time"].(string)
	checkLocal("create_time", createTime)
	checkLocal("update_time", updateTime)
	checkLocal("finish_time", gotFinish)
}
