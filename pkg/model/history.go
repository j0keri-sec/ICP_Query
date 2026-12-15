package model

import "encoding/json"

// HistoryRow is one search_history row as returned by list endpoints.
type HistoryRow struct {
	ID            int64  `json:"id"`
	SearchType    string `json:"search_type"`
	SearchKeyword string `json:"search_keyword"`
	ResultCount   int64  `json:"result_count"`
	SearchTime    string `json:"search_time"`
}

// HistoryDetail adds the stored raw result_data JSON to a history row.
type HistoryDetail struct {
	HistoryRow
	ResultData json.RawMessage `json:"result_data"`
}

// BatchTaskRow is one batch_task_history row as returned by list and detail endpoints.
type BatchTaskRow struct {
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
