package query

import "time"

const MaxExport = 5000

type Stats struct {
	Total    int64
	Failures int64
	Recent7d int64
}

type Counter interface {
	Count(Filter) (int64, error)
}

// Summary keeps the original semantics. The failure count replaces result,
// and the recent count replaces since while retaining any upper bound.
func Summary(r Counter, access Access, f Filter, now time.Time) (Stats, error) {
	f, err := access.restrict(f)
	if err != nil {
		return Stats{}, err
	}
	total, err := r.Count(f)
	if err != nil {
		return Stats{}, err
	}
	failed := f
	failed.Result = "failure"
	failures, err := r.Count(failed)
	if err != nil {
		return Stats{}, err
	}
	since := now.AddDate(0, 0, -7)
	f.Since = &since
	recent, err := r.Count(f)
	if err != nil {
		return Stats{}, err
	}
	return Stats{Total: total, Failures: failures, Recent7d: recent}, nil
}

type Exporter interface {
	Export(Filter) ([]*Log, error)
}

func Export(r Exporter, access Access, f Filter) ([]*Log, error) {
	f, err := access.restrict(f)
	if err != nil {
		return nil, err
	}
	f.Limit, f.Offset = MaxExport, 0
	return r.Export(f)
}
