package memstore

import (
	"context"
	"slices"
	"time"

	"github.com/golang/geo/s2"
	"github.com/interuss/dss/pkg/memstore"
	"github.com/interuss/dss/pkg/memstore/utils"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/scd/repos"
	"github.com/interuss/stacktrace"
	"go.uber.org/zap"
)

// repo is a full implementation of scd.repos.Repository for memory-based storage.
type repo struct {
	state      state
	checkpoint state
	eviction   *memstore.Eviction
}

// state is the serializable in-memory state.
type state struct {
	// Constraints holds the stored constraints keyed by ID.
	Constraints *memstore.Table[dssmodels.ID, *constraintRecord]
	// Subscriptions holds the stored subscriptions keyed by ID.
	Subscriptions *memstore.Table[dssmodels.ID, *subscriptionRecord]
	// OperationalIntents holds the stored operational intents keyed by ID.
	OperationalIntents *memstore.Table[dssmodels.ID, *operationalIntentRecord]
	// Availabilities holds the stored USS availabilities keyed by USS Manager.
	Availabilities *memstore.Table[dssmodels.Manager, *availabilityRecord]
	// EvictionConfig holds the eviction settings, nil until they are first set.
	EvictionConfig *dssmodels.EvictionConfig
	// LastEviction is the proposal timestamp of the last successful cleanup job, zero if none ran.
	LastEviction time.Time
	// EvictionDisabled holds whether the scheduled cleanup jobs are disabled.
	EvictionDisabled bool
}

// clone returns a copy of s with independent tables, whose records are shared.
func (s state) clone() state {
	return state{
		Constraints:        s.Constraints.Clone(),
		Subscriptions:      s.Subscriptions.Clone(),
		OperationalIntents: s.OperationalIntents.Clone(),
		Availabilities:     s.Availabilities.Clone(),
		EvictionConfig:     utils.ClonePtr(s.EvictionConfig),
		LastEviction:       s.LastEviction,
		EvictionDisabled:   s.EvictionDisabled,
	}
}

// constraintRecord is the in-memory representation of a Constraint. The
// model's OVN is never persisted: it is derived from UpdatedAt on read
type constraintRecord struct {
	ID         dssmodels.ID
	Manager    dssmodels.Manager
	Version    scdmodels.VersionNumber
	USSBaseURL string
	Volume     dssmodels.CellsVolume4D
	UpdatedAt  time.Time
}

// subscriptionRecord is the in-memory representation of a Subscription.
// The sqlstore stores the version column but always writes 0 and discards it on
// read (the model Version is derived from UpdatedAt), so it is not kept here.
type subscriptionRecord struct {
	ID                          dssmodels.ID
	Manager                     dssmodels.Manager
	NotificationIndex           int
	USSBaseURL                  string
	NotifyForOperationalIntents bool
	NotifyForConstraints        bool
	ImplicitSubscription        bool
	StartTime                   time.Time
	EndTime                     time.Time
	Cells                       s2.CellUnion
	UpdatedAt                   time.Time
}

// operationalIntentRecord is the in-memory representation of an
// OperationalIntent. USSRequestedOVN is empty when the OVN is DSS-generated.
type operationalIntentRecord struct {
	ID              dssmodels.ID
	Manager         dssmodels.Manager
	Version         scdmodels.VersionNumber
	State           scdmodels.OperationalIntentState
	USSBaseURL      string
	SubscriptionID  *dssmodels.ID
	USSRequestedOVN string
	PastOVNs        []scdmodels.OVN
	UpdatedAt       time.Time
	CellsVolume4D   dssmodels.CellsVolume4D
}

// availabilityRecord is the in-memory representation of a
// UssAvailabilityStatus. The model's Version is derived from UpdatedAt on read.
type availabilityRecord struct {
	Uss          dssmodels.Manager
	Availability scdmodels.UssAvailabilityState
	UpdatedAt    time.Time
}

func newRepo() *repo {
	r := &repo{}
	r.eviction = newEviction(r)
	r.resetState()
	return r
}

func (r *repo) resetState() {
	r.state = state{
		Constraints:        memstore.NewTable(map[dssmodels.ID]*constraintRecord{}),
		Subscriptions:      memstore.NewTable(map[dssmodels.ID]*subscriptionRecord{}),
		OperationalIntents: memstore.NewTable(map[dssmodels.ID]*operationalIntentRecord{}),
		Availabilities:     memstore.NewTable(map[dssmodels.Manager]*availabilityRecord{}),
	}
	r.Checkpoint()
}

func Init(ctx context.Context, logger *zap.Logger) (*memstore.Store[repos.Repository], error) {
	return memstore.Init(ctx, logger, "scd", newRepo())
}

func (r *repo) GetRepo() repos.Repository { return r }

// cellSet builds a lookup set from a cell union.
func cellSet(cells s2.CellUnion) map[s2.CellID]struct{} {
	set := make(map[s2.CellID]struct{}, len(cells))
	for _, c := range cells {
		set[c] = struct{}{}
	}
	return set
}

// overlaps reports whether any cell is present in set (equivalent to the SQL
// "cells && $x" array-overlap operator).
func overlaps(cells s2.CellUnion, set map[s2.CellID]struct{}) bool {
	for _, c := range cells {
		if _, ok := set[c]; ok {
			return true
		}
	}
	return false
}

// overlapsTime reports whether the [start, end] interval of a record intersects the one of cellsVolume
// (equivalent to the SQL "COALESCE(starts_at <= $end, true) AND COALESCE(ends_at >= $start, true)").
func overlapsTime(start, end time.Time, cellsVolume dssmodels.CellsVolume4D) bool {
	if cellsVolume.EndTime != nil && start.After(*cellsVolume.EndTime) {
		return false
	}
	if cellsVolume.StartTime != nil && end.Before(*cellsVolume.StartTime) {
		return false
	}
	return true
}

func requireExtentTimes(start, end *time.Time) error {
	if start == nil {
		return stacktrace.NewError("Start time must be provided")
	}
	if end == nil {
		return stacktrace.NewError("End time must be provided")
	}
	return nil
}

type expiringRecord interface {
	endTime() time.Time
}

func (rec *subscriptionRecord) endTime() time.Time { return rec.EndTime }

func (rec *operationalIntentRecord) endTime() time.Time { return *rec.CellsVolume4D.EndTime }

// listExpired returns the sorted IDs of the records whose end time is at or before threshold.
func listExpired[R expiringRecord](store *memstore.Table[dssmodels.ID, R], threshold time.Time) []dssmodels.ID {
	var out []dssmodels.ID
	for id, rec := range store.All() {
		// ends_at <= threshold
		if !rec.endTime().After(threshold) {
			out = append(out, id)
		}
	}
	slices.Sort(out)
	return out
}

// deleteExpired deletes up to limit records whose end time is at or before threshold and returns their IDs.
// The limit applies to the IDs sorted by listExpired to ensure deterministic behavior.
// A limit of 0 means unlimited.
func deleteExpired[R expiringRecord](store *memstore.Table[dssmodels.ID, R], threshold time.Time, limit int) []dssmodels.ID {
	ids := listExpired(store, threshold)
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	for _, id := range ids {
		store.Delete(id)
	}
	return ids
}

func (rec *subscriptionRecord) clone() *subscriptionRecord {
	cp := *rec
	cp.Cells = slices.Clone(rec.Cells)
	return &cp
}

// Checkpoint ask the repo to store a quick, internal checkpoint with its current state.
// There is at most one check point, any existing checkpoint is overwritten
func (r *repo) Checkpoint() {
	r.state.Constraints.Checkpoint()
	r.state.Subscriptions.Checkpoint()
	r.state.OperationalIntents.Checkpoint()
	r.state.Availabilities.Checkpoint()
	r.checkpoint = r.state
}

// Restore replaces the current state with the latest checkpoint. May be called multiple time
// to restore the same checkpoint.
func (r *repo) Restore() {
	r.state = r.checkpoint
	r.state.Constraints.Restore()
	r.state.Subscriptions.Restore()
	r.state.OperationalIntents.Restore()
	r.state.Availabilities.Restore()
}
