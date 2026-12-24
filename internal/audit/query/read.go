package query

import (
	"errors"
	"strings"
)

const (
	DefaultPageSize = 20
	MaxPageSize     = 100
)

var (
	ErrForbidden = errors.New("无权访问该资源")
	ErrNotFound  = errors.New("审计记录不存在")
)

type Access struct {
	All      bool
	Username string
}

func (a Access) restrict(f Filter) (Filter, error) {
	if !a.All {
		if strings.TrimSpace(a.Username) == "" {
			return Filter{}, ErrForbidden
		}
		f.Actor = a.Username
	}
	return f, nil
}

type Reader interface {
	List(Filter) ([]*Log, error)
	Counter
	Get(string) (*Log, error)
}

type Page struct {
	Logs     []*Log `json:"logs"`
	Total    int64  `json:"total"`
	Page     int    `json:"page"`
	PageSize int    `json:"page_size"`
}

func List(r Reader, access Access, f Filter, page, size int) (Page, error) {
	f, err := access.restrict(f)
	if err != nil {
		return Page{}, err
	}
	page = max(1, page)
	if size < 1 {
		size = DefaultPageSize
	}
	size = min(size, MaxPageSize)
	f.Limit = size
	f.Offset = (page - 1) * size
	logs, err := r.List(f)
	if err != nil {
		return Page{}, err
	}
	n, err := r.Count(f)
	if err != nil {
		return Page{}, err
	}
	return Page{Logs: logs, Total: n, Page: page, PageSize: size}, nil
}

func Detail(r Reader, access Access, id string) (*Log, error) {
	if _, err := access.restrict(Filter{}); err != nil {
		return nil, err
	}
	row, err := r.Get(id)
	if err != nil || row == nil {
		return nil, ErrNotFound
	}
	if !access.All && row.Actor != access.Username {
		return nil, ErrForbidden
	}
	return row, nil
}
