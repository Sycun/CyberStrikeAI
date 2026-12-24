// Package archive coordinates ordinary conversation history changes. It does
// not read message contents or require access to projects or the ledger.
package archive

import (
	"errors"
	"fmt"
	"strings"
)

var ErrRunning = errors.New("对话正在运行任务")

// IDs validates the operation before the first write and retains input order.
func IDs(raw []string, archived, summarize bool) ([]string, error) {
	if summarize && !archived {
		return nil, errors.New("取消归档时不支持同时执行账本总结")
	}
	limit := 100
	if summarize {
		limit = 20
	}
	ids := make([]string, 0, min(len(raw), limit))
	seen := make(map[string]bool, cap(ids))
	for _, value := range raw {
		id := strings.TrimSpace(value)
		if id == "" || seen[id] {
			continue
		}
		if len(ids) == limit {
			return nil, fmt.Errorf("单次批量操作最多支持 %d 条对话", limit)
		}
		seen[id] = true
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, errors.New("请至少选择一条对话")
	}
	return ids, nil
}

// Changes passes the saved record back to the caller without importing the
// storage model. A restore is allowed even when the record is busy.
type Changes[T any] struct {
	Running func(string) bool
	Save    func(string, bool) (*T, error)
}

func (s Changes[T]) Set(id string, archived bool) (*T, error) {
	if archived && s.Running(id) {
		return nil, ErrRunning
	}
	return s.Save(id, archived)
}

type Failure struct {
	ID    string `json:"id"`
	Error string `json:"error"`
}

type Result struct {
	Succeeded []string  `json:"succeeded"`
	Failed    []Failure `json:"failed"`
}

// Batch checks access before inspecting status. A failed item never stops the
// remaining independent writes, and empty results serialize as arrays.
func (s Changes[T]) Batch(ids []string, archived bool, allowed func(string) bool) Result {
	result := Result{Succeeded: make([]string, 0, len(ids)), Failed: []Failure{}}
	for _, id := range ids {
		if !allowed(id) {
			result.Failed = append(result.Failed, Failure{ID: id, Error: "无权修改该对话"})
		} else if _, err := s.Set(id, archived); err != nil {
			result.Failed = append(result.Failed, Failure{ID: id, Error: err.Error()})
		} else {
			result.Succeeded = append(result.Succeeded, id)
		}
	}
	return result
}
