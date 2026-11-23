package sqlstore

import (
	"context"
	"fmt"
	"strings"
	"time"

	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/geo"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	dsssql "github.com/interuss/dss/pkg/sql"
	"github.com/interuss/stacktrace"

	"github.com/interuss/dss/pkg/scd/repos"
)

const (
	nConstraintFields = 10
)

var (
	constraintFieldsWithIndices   [nConstraintFields]string
	constraintFieldsWithPrefix    string
	constraintFieldsWithoutPrefix string
)

// TODO Update database schema and fields below.
func init() {
	constraintFieldsWithIndices[0] = "id"
	constraintFieldsWithIndices[1] = "owner"
	constraintFieldsWithIndices[2] = "version"
	constraintFieldsWithIndices[3] = "url"
	constraintFieldsWithIndices[4] = "altitude_lower"
	constraintFieldsWithIndices[5] = "altitude_upper"
	constraintFieldsWithIndices[6] = "starts_at"
	constraintFieldsWithIndices[7] = "ends_at"
	constraintFieldsWithIndices[8] = "cells"
	constraintFieldsWithIndices[9] = "updated_at"

	constraintFieldsWithoutPrefix = strings.Join(
		constraintFieldsWithIndices[:], ",",
	)

	withPrefix := make([]string, nConstraintFields)
	for idx, field := range constraintFieldsWithIndices {
		withPrefix[idx] = "scd_constraints." + field
	}

	constraintFieldsWithPrefix = strings.Join(
		withPrefix[:], ",",
	)
}

// limitRows appends LIMIT MaxResultLimit+1 (plain SELECT only) and turns overflow into a BadRequest.
func (c *repo) fetchConstraints(ctx context.Context, q dsssql.Queryable, limitRows bool, query string, args ...any) ([]*scdmodels.Constraint, error) {
	if limitRows {
		query = fmt.Sprintf("%s LIMIT %d", query, dssmodels.MaxResultLimit+1)
	}

	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error in query: %s", query)
	}
	defer rows.Close()

	var payload []*scdmodels.Constraint
	var cids []int64
	for rows.Next() {
		var (
			c         = new(scdmodels.Constraint)
			volume    dssmodels.CellsVolume4D
			updatedAt time.Time
		)
		err := rows.Scan(
			&c.ID,
			&c.Manager,
			&c.Version,
			&c.USSBaseURL,
			&volume.AltitudeLo,
			&volume.AltitudeHi,
			&volume.StartTime,
			&volume.EndTime,
			&cids,
			&updatedAt,
		)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Error scanning Constraint row")
		}
		volume.Cells = geo.CellUnionFromInt64(cids)
		c.CellsVolume4D = volume
		c.OVN = scdmodels.NewOVNFromTime(updatedAt, c.ID.String())
		payload = append(payload, c)
	}
	if err := rows.Err(); err != nil {
		return nil, stacktrace.Propagate(err, "Error in rows query result")
	}

	if limitRows && len(payload) > dssmodels.MaxResultLimit {
		return nil, stacktrace.NewErrorWithCode(dsserr.BadRequest, "More than %d constraints match", dssmodels.MaxResultLimit)
	}

	return payload, nil
}

func (c *repo) fetchConstraint(ctx context.Context, q dsssql.Queryable, query string, args ...any) (*scdmodels.Constraint, error) {
	constraints, err := c.fetchConstraints(ctx, q, false, query, args...)
	if err != nil {
		return nil, err // No need to Propagate this error as this stack layer does not add useful information
	}
	if len(constraints) > 1 {
		return nil, stacktrace.NewError("Query returned %d Constraints when only 0 or 1 was expected", len(constraints))
	}
	if len(constraints) == 0 {
		return nil, repos.ErrNotFound
	}
	return constraints[0], nil
}

// Implements scd.repos.Constraint.GetConstraint
func (c *repo) GetConstraint(ctx context.Context, id dssmodels.ID) (*scdmodels.Constraint, error) {
	var (
		query = fmt.Sprintf(`
			SELECT
				%s
			FROM
				scd_constraints
			WHERE
				id = $1`, constraintFieldsWithoutPrefix)
	)
	uid, err := id.PgUUID()
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to convert id to PgUUID")
	}
	return c.fetchConstraint(ctx, c.q, query, uid)
}

// Implements scd.repos.Constraint.UpsertConstraint
func (c *repo) UpsertConstraint(ctx context.Context, s *scdmodels.Constraint) (*scdmodels.Constraint, error) {
	var (
		upsertQuery = fmt.Sprintf(`
		INSERT INTO
		  scd_constraints
		  (%s)
		VALUES
			($1, $2, $3, $4, $5, $6, $7, $8, $9, transaction_timestamp())
		ON CONFLICT (id) DO UPDATE
		SET owner = $2,
			version = $3,
			url = $4,
			altitude_lower = $5,
			altitude_upper = $6,
			starts_at = $7,
			ends_at = $8,
			cells = $9,
			updated_at = transaction_timestamp()
		RETURNING %s
		`,
			constraintFieldsWithoutPrefix,
			constraintFieldsWithPrefix,
		)
	)

	cids, err := dsssql.CellUnionToCellIdsWithValidation(s.Cells)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to convert array to jackc/pgtype")

	}

	id, err := s.ID.PgUUID()
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to convert id to PgUUID")
	}
	s, err = c.fetchConstraint(ctx, c.q, upsertQuery,
		id,
		s.Manager,
		s.Version,
		s.USSBaseURL,
		s.AltitudeLo,
		s.AltitudeHi,
		s.StartTime,
		s.EndTime,
		cids)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error fetching Constraint")
	}

	return s, nil
}

// Implements scd.repos.Constraint.DeleteConstraint
func (c *repo) DeleteConstraint(ctx context.Context, id dssmodels.ID) error {
	const (
		query = `
		DELETE FROM
			scd_constraints
		WHERE
			id = $1`
	)

	uid, err := id.PgUUID()
	if err != nil {
		return stacktrace.Propagate(err, "Failed to convert id to PgUUID")
	}
	res, err := c.q.Exec(ctx, query, uid)
	if err != nil {
		return stacktrace.Propagate(err, "Error in query: %s", query)
	}

	if res.RowsAffected() == 0 {
		return repos.ErrNotFound
	}

	return nil
}

// Implements scd.repos.Constraint.SearchConstraints
func (c *repo) SearchConstraints(ctx context.Context, cellsVolume dssmodels.CellsVolume4D) ([]*scdmodels.Constraint, error) {
	var (
		query = fmt.Sprintf(`
			SELECT
				%s
			FROM
				scd_constraints
			WHERE
			  cells && $1
			AND
				COALESCE(starts_at <= $3, true)
			AND
				COALESCE(ends_at >= $2, true)
			AND
				COALESCE(altitude_upper >= $4, true)
			AND
				COALESCE(altitude_lower <= $5, true)
			`, constraintFieldsWithoutPrefix)
	)

	if len(cellsVolume.Cells) == 0 {
		return []*scdmodels.Constraint{}, nil
	}

	constraints, err := c.fetchConstraints(
		ctx, c.q, true, query, dsssql.CellUnionToCellIds(cellsVolume.Cells), cellsVolume.StartTime, cellsVolume.EndTime, cellsVolume.AltitudeLo, cellsVolume.AltitudeHi)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error fetching Constraints")
	}

	return constraints, nil
}

func (c *repo) CountConstraints(ctx context.Context) (int64, error) {
	var count int64
	err := c.q.QueryRow(ctx, "SELECT COUNT(*) FROM scd_constraints").Scan(&count)
	return count, err
}
