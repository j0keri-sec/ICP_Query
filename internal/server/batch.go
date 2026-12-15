package server

// 批量任务的创建、进度、列表和删除。
// Rust: src/rust/src/routes/batch.rs
// 路径：/create/task /query/task，以及批量历史接口。
// 任务登记用 pkg/task，进度快照用 internal/state.BatchTask。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/j0keri-sec/ICP_Query/internal/state"
	"github.com/go-chi/chi/v5"
)

type createTaskBody struct {
	Task     string   `json:"task"`
	Data     []string `json:"data"`
	TaskType *string  `json:"type"`
	QueryNum *int     `json:"querynum"`
}

type upstreamResult struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Params  json.RawMessage `json:"params"`
}

func parseUpstream(raw json.RawMessage) upstreamResult {
	var parsed upstreamResult
	_ = json.Unmarshal(raw, &parsed)
	return parsed
}

func (s *server) createTask(w http.ResponseWriter, r *http.Request) {
	var body createTaskBody
	decoder := json.NewDecoder(r.Body)
	_ = decoder.Decode(&body)
	cfg := s.st.Config.Snapshot()
	taskType := "web"
	if body.TaskType != nil {
		taskType = *body.TaskType
	}
	queryNum := 20
	if body.QueryNum != nil {
		queryNum = *body.QueryNum
	}
	if !containsType(cfg.RiskAvoidance.AllowType, taskType) {
		writeJSON(w, http.StatusOK, map[string]any{"code": 405, "message": "不支持的查询类型"})
		return
	}
	if len(body.Data) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"code": 400, "message": "提交的查询列表为空"})
		return
	}
	domains := make([]string, 0, len(body.Data))
	for _, keyword := range body.Data {
		if hasProhibitedSuffix(keyword, cfg.RiskAvoidance.ProhibitSuffix) {
			continue
		}
		domains = append(domains, keyword)
	}
	if len(domains) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"code":    400,
			"message": "在剔除不允许查询的内容后，列表为空，取消任务",
		})
		return
	}
	if _, exists := s.st.Batch(body.Task); exists {
		writeJSON(w, http.StatusOK, map[string]any{"code": 409, "message": "任务已存在"})
		return
	}
	_, _ = s.st.DB.AddBatchTask(body.Task, taskType, int64(len(domains)))
	batch := &state.BatchTask{
		Name:     body.Task,
		Type:     taskType,
		Total:    len(domains),
		Keywords: []string{},
		Results:  []json.RawMessage{},
	}
	s.batchRuntimeFor(body.Task)
	s.st.PutBatch(body.Task, batch)
	name := body.Task
	if s.st.Tasks != nil {
		s.st.Tasks.Go(name, func(ctx context.Context) {
			s.runBatchTask(ctx, name, domains, queryNum, taskType)
		})
	} else {
		go s.runBatchTask(context.Background(), name, domains, queryNum, taskType)
	}
	if s.st.Logs != nil {
		s.st.Logs.Add(fmt.Sprintf(
			"创建批量查询任务：%s，类型：%s，数量：%d",
			body.Task, taskType, len(domains),
		), "INFO")
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "创建任务成功"})
}

func (s *server) queryTask(w http.ResponseWriter, r *http.Request) {
	taskName := r.URL.Query().Get("taskname")
	if taskName == "" {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "任务不存在"})
		return
	}
	task, ok := s.st.Batch(taskName)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "任务不存在"})
		return
	}
	keywords, results := s.snapshotBatch(task)
	writeJSON(w, http.StatusOK, map[string]any{
		"code":           200,
		"curpro":         task.Current.Load(),
		"numpro":         task.Total,
		"tasktype":       task.Type,
		"progress":       task.ProgressPct(),
		"query_keywords": keywords,
		"data":           results,
	})
}

func (s *server) snapshotBatch(task *state.BatchTask) ([]string, []json.RawMessage) {
	rt := s.batchRuntimeFor(task.Name)
	rt.mu.Lock()
	defer rt.mu.Unlock()
	keywords := append([]string{}, task.Keywords...)
	results := append([]json.RawMessage{}, task.Results...)
	return keywords, results
}

func (s *server) deleteTask(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Task string `json:"task"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	task, ok := s.st.Batch(body.Task)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "任务不存在，可能已经完成或删除"})
		return
	}
	task.Cancelled.Store(true)
	s.st.DeleteBatch(body.Task)
	s.dropBatchRuntime(body.Task)
	if s.st.Tasks != nil {
		s.st.Tasks.Cancel(body.Task)
	}
	if s.st.Logs != nil {
		s.st.Logs.Add(fmt.Sprintf("删除批量查询任务：%s", body.Task), "WARNING")
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200})
}

func (s *server) listBatchTasks(w http.ResponseWriter, r *http.Request) {
	values := r.URL.Query()
	limit := int64(20)
	if raw := values.Get("limit"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			limit = parsed
		}
	}
	offset := int64(0)
	if raw := values.Get("offset"); raw != "" {
		if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
			offset = parsed
		}
	}
	status := values.Get("status")
	rows, err := s.st.DB.ListBatchTasks(limit, offset, status)
	if err != nil || rows == nil {
		rows = []json.RawMessage{}
	}
	total, err := s.st.DB.BatchTaskCount(status)
	if err != nil {
		total = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": rows, "total": total})
}

func (s *server) batchTaskDetail(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "task_name")
	row, found, err := s.st.DB.GetBatchTask(name)
	if err != nil || !found {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "任务不存在"})
		return
	}
	var task map[string]any
	if err := json.Unmarshal(row, &task); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"code": 404, "message": "任务不存在"})
		return
	}
	if resultFile, ok := task["result_file"].(string); ok && resultFile != "" {
		if content, err := os.ReadFile(resultFile); err == nil {
			var resultData any
			if err := json.Unmarshal(content, &resultData); err == nil {
				task["result_data"] = resultData
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "data": task})
}

func (s *server) deleteBatchTask(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "task_name")
	deleted, err := s.st.DB.DeleteBatchTask(name)
	if err != nil || !deleted {
		writeJSON(w, http.StatusOK, map[string]any{"code": 500, "message": "删除失败"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"code": 200, "message": "删除成功"})
}

func (s *server) runBatchTask(ctx context.Context, name string, keywords []string, searnum int, apptype string) {
	task, ok := s.st.Batch(name)
	if !ok {
		return
	}
	rt := s.batchRuntimeFor(name)
	workers := searnum
	if workers < 1 {
		workers = 1
	}
	semaphore := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for _, keyword := range keywords {
		keyword := keyword
		wg.Add(1)
		semaphore <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-semaphore }()
			s.runBatchKeyword(ctx, task, rt, name, keyword, apptype)
		}()
	}
	wg.Wait()
	task.Completed.Store(true)

	resultsDir := "batch_results"
	_ = os.MkdirAll(resultsDir, 0o755)
	resultFile := filepath.Join(resultsDir, fmt.Sprintf("%s_%d.json", name, time.Now().Unix()))
	keywordsOut, results := s.snapshotBatch(task)
	resultData := map[string]any{
		"task_name":       name,
		"task_type":       apptype,
		"total_count":     len(keywords),
		"completed_count": task.Current.Load(),
		"query_keywords":  keywordsOut,
		"result":          results,
	}
	encoded, err := json.MarshalIndent(resultData, "", "  ")
	if err != nil {
		return
	}
	if err := os.WriteFile(resultFile, encoded, 0o644); err != nil {
		return
	}
	successCount := int64(0)
	for _, item := range results {
		var decoded any
		if json.Unmarshal(item, &decoded) != nil {
			continue
		}
		if array, ok := decoded.([]any); ok {
			if len(array) > 0 {
				successCount++
			}
			continue
		}
		if decoded != nil {
			successCount++
		}
	}
	completed := task.Current.Load()
	s.st.DB.UpdateBatchTask(name, &completed, &successCount, "completed", resultFile,
		time.Now().Format("2006-01-02 15:04:05"))
}

func (s *server) runBatchKeyword(ctx context.Context, task *state.BatchTask, rt *batchRuntime, name, keyword, apptype string) {
	if task.Cancelled.Load() {
		return
	}
	retry := s.st.Config.Snapshot().Captcha.RetryTimes
	if retry < 1 {
		retry = 1
	}
	var allResults []json.RawMessage
	last := upstreamResult{Code: 500}
	for attempt := uint32(0); attempt < retry; attempt++ {
		if task.Cancelled.Load() {
			return
		}
		proxy := s.resolveProxyForBatch(ctx)
		if isBlackType(apptype) {
			data := s.st.Querier.Query(ctx, apptype, keyword, nil, nil, proxy)
			last = parseUpstream(data)
			if last.Code == 200 {
				rt.mu.Lock()
				task.Current.Add(1)
				task.Keywords = append(task.Keywords, keyword)
				task.Results = append(task.Results, blackResult(last.Params, keyword))
				rt.mu.Unlock()
				return
			}
			if last.Message == "当前访问已被创宇盾拦截" && s.st.Logs != nil {
				s.st.Logs.Add(fmt.Sprintf(
					"当前访问已被创宇盾拦截，批量任务：%s，使用代理：%s", name, proxy,
				), "WARNING")
			}
			continue
		}
		pageNum := int64(1)
		const pageSize = 26
		pageRetry := uint32(0)
		for {
			if task.Cancelled.Load() {
				return
			}
			data := s.st.Querier.Query(ctx, apptype, keyword, pageNum, pageSize, proxy)
			last = parseUpstream(data)
			if last.Code != 200 {
				pageRetry++
				if pageRetry >= retry {
					break
				}
				continue
			}
			pageRetry = 0
			var page struct {
				List  []json.RawMessage `json:"list"`
				Total int64             `json:"total"`
			}
			_ = json.Unmarshal(last.Params, &page)
			if len(page.List) == 0 {
				break
			}
			allResults = append(allResults, page.List...)
			if int64(len(allResults)) >= page.Total || int64(len(page.List)) < pageSize {
				break
			}
			pageNum++
		}
		if len(allResults) > 0 || last.Code == 200 {
			rt.mu.Lock()
			task.Current.Add(1)
			task.Keywords = append(task.Keywords, keyword)
			if len(allResults) == 0 {
				task.Results = append(task.Results, placeholderResult(apptype, keyword))
			} else if encoded, err := json.Marshal(allResults); err == nil {
				task.Results = append(task.Results, encoded)
			}
			rt.mu.Unlock()
			return
		}
	}
	if last.Code != 200 && s.st.Logs != nil {
		s.st.Logs.Add(fmt.Sprintf("任务 %s 达到最大尝试次数，仍未成功完成", keyword), "WARNING")
	}
}

func blackResult(params json.RawMessage, keyword string) json.RawMessage {
	if len(params) == 0 {
		return placeholderResult("", keyword)
	}
	var decoded any
	if err := json.Unmarshal(params, &decoded); err != nil {
		return placeholderResult("", keyword)
	}
	if array, ok := decoded.([]any); ok && len(array) == 0 {
		return placeholderResult("", keyword)
	}
	return params
}

func placeholderResult(apptype, keyword string) json.RawMessage {
	var value map[string]any
	switch apptype {
	case "web":
		value = map[string]any{
			"contentTypeName":  nil,
			"domain":           keyword,
			"domainId":         nil,
			"leaderName":       nil,
			"limitAccess":      nil,
			"mainId":           nil,
			"mainLicence":      nil,
			"natureName":       nil,
			"serviceId":        nil,
			"serviceLicence":   nil,
			"unitName":         nil,
			"updateRecordTime": nil,
		}
	case "app", "mapp", "kapp":
		value = map[string]any{
			"cityId":           nil,
			"countyId":         nil,
			"dataId":           nil,
			"leaderName":       nil,
			"mainId":           nil,
			"mainLicence":      nil,
			"mainUnitAddress":  nil,
			"mainUnitCertNo":   nil,
			"mainUnitCertType": nil,
			"natureId":         nil,
			"natureName":       nil,
			"provinceId":       nil,
			"serviceId":        nil,
			"serviceLicence":   nil,
			"serviceName":      keyword,
			"serviceType":      nil,
			"unitName":         nil,
			"updateRecordTime": nil,
			"version":          nil,
		}
	default:
		value = map[string]any{"blacklistLevel": nil, "serviceName": keyword}
	}
	raw, _ := json.Marshal([]map[string]any{value})
	return raw
}
