package memstore

import (
	"cmp"
	"context"
	"slices"

	dsserr "github.com/interuss/dss/pkg/errors"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/scd/repos"
	dsssql "github.com/interuss/dss/pkg/sql"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
)

func (rec *constraintRecord) toModel() *scdmodels.Constraint {
	return &scdmodels.Constraint{
		ID:            rec.ID,
		Manager:       rec.Manager,
		Version:       rec.Version,
		OVN:           scdmodels.NewOVNFromTime(rec.UpdatedAt, rec.ID.String()),
		USSBaseURL:    rec.USSBaseURL,
		CellsVolume4D: rec.Volume.Clone(),
	}
}

func (r *repo) SearchConstraints(_ context.Context, cellsVolume dssmodels.CellsVolume4D) ([]*scdmodels.Constraint, error) {
	want := cellSet(cellsVolume.Cells)
	if len(want) == 0 {
		return []*scdmodels.Constraint{}, nil
	}

	var matched []*constraintRecord
	for _, rec := range r.state.Constraints.All() {
		if !overlaps(rec.Volume.Cells, want) {
			continue
		}
		if !overlapsTime(*rec.Volume.StartTime, *rec.Volume.EndTime, cellsVolume) {
			continue
		}
		// COALESCE(altitude_upper >= $4, true) with $4 = cellsVolume.AltitudeLo
		if cellsVolume.AltitudeLo != nil && rec.Volume.AltitudeHi != nil && *rec.Volume.AltitudeHi < *cellsVolume.AltitudeLo {
			continue
		}
		// COALESCE(altitude_lower <= $5, true) with $5 = cellsVolume.AltitudeHi
		if cellsVolume.AltitudeHi != nil && rec.Volume.AltitudeLo != nil && *rec.Volume.AltitudeLo > *cellsVolume.AltitudeHi {
			continue
		}
		matched = append(matched, rec)
	}
	if len(matched) > dssmodels.MaxResultLimit {
		return nil, stacktrace.NewErrorWithCode(dsserr.BadRequest, "More than %d constraints match", dssmodels.MaxResultLimit)
	}
	slices.SortFunc(matched, func(a, b *constraintRecord) int { return cmp.Compare(a.ID, b.ID) })

	var out []*scdmodels.Constraint
	for _, rec := range matched {
		out = append(out, rec.toModel())
	}
	return out, nil
}

func (r *repo) GetConstraint(_ context.Context, id dssmodels.ID) (*scdmodels.Constraint, error) {
	rec, ok := r.state.Constraints.Get(id)
	if !ok {
		return nil, repos.ErrNotFound
	}
	return rec.toModel(), nil
}

func (r *repo) UpsertConstraint(ctx context.Context, s *scdmodels.Constraint) (*scdmodels.Constraint, error) {
	if _, err := dsssql.CellUnionToCellIdsWithValidation(s.Cells); err != nil {
		return nil, stacktrace.Propagate(err, "Failed to convert array to jackc/pgtype")
	}
	if err := requireExtentTimes(s.StartTime, s.EndTime); err != nil {
		return nil, err
	}

	now := timestamp.MustFromContext(ctx)

	rec := &constraintRecord{
		ID:         s.ID,
		Manager:    s.Manager,
		Version:    s.Version,
		USSBaseURL: s.USSBaseURL,
		Volume:     s.Clone(),
		UpdatedAt:  now,
	}
	r.state.Constraints.Set(s.ID, rec)
	return rec.toModel(), nil
}

func (r *repo) DeleteConstraint(_ context.Context, id dssmodels.ID) error {
	if _, ok := r.state.Constraints.Get(id); !ok {
		return repos.ErrNotFound
	}
	r.state.Constraints.Delete(id)
	return nil
}

func (r *repo) CountConstraints(_ context.Context) (int64, error) {
	return int64(r.state.Constraints.Len()), nil
}
