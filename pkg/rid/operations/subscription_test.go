package operations

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	"github.com/google/uuid"
	dsserr "github.com/interuss/dss/pkg/errors"
	dssmodels "github.com/interuss/dss/pkg/models"
	ridmodels "github.com/interuss/dss/pkg/rid/models"
	"github.com/interuss/dss/pkg/rid/repos"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"
)

var (
	fakeClock = clockwork.NewFakeClock()
	startTime = fakeClock.Now().Add(-time.Minute)
	endTime   = fakeClock.Now().Add(time.Hour)
)

func newTestContext() context.Context {
	return timestamp.NewContext(context.Background(), fakeClock.Now())
}

func newSubscriptionForCell(owner dssmodels.Owner, cell s2.CellID, start, end time.Time) *ridmodels.Subscription {
	return &ridmodels.Subscription{
		ID:        dssmodels.ID(uuid.NewString()),
		Owner:     owner,
		URL:       "https://example.com/subscription",
		Cells:     s2.CellUnion{cell},
		StartTime: &start,
		EndTime:   &end,
	}
}

func insertSubscription(ctx context.Context, repo repos.Repository, s *ridmodels.Subscription) (*ridmodels.Subscription, error) {
	req, err := NewInsertSubscriptionPayload(s.ID, s.Owner, s.URL, "test-locality", dssmodels.CellsVolume4D{
		Cells:      s.Cells,
		StartTime:  s.StartTime,
		EndTime:    s.EndTime,
		AltitudeLo: s.AltitudeLo,
		AltitudeHi: s.AltitudeHi,
	}, true)
	if err != nil {
		return nil, err
	}
	ret, err := executeCreateSubscription(ctx, repo, timestamp.MustFromContext(ctx), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return nil, nil
	}
	return ret.(*SubscriptionResult).Subscription, nil
}

func updateSubscription(ctx context.Context, repo repos.Repository, s *ridmodels.Subscription) (*ridmodels.Subscription, error) {
	req, err := NewUpdateSubscriptionPayload(s.ID, s.Owner, s.URL, "test-locality", s.Version, dssmodels.CellsVolume4D{
		Cells:      s.Cells,
		StartTime:  s.StartTime,
		EndTime:    s.EndTime,
		AltitudeLo: s.AltitudeLo,
		AltitudeHi: s.AltitudeHi,
	}, true)
	if err != nil {
		return nil, err
	}
	ret, err := executeUpdateSubscription(ctx, repo, timestamp.MustFromContext(ctx), req)
	if err != nil {
		return nil, err
	}
	if ret == nil {
		return nil, nil
	}
	return ret.(*SubscriptionResult).Subscription, nil
}

// fakeSubscriptionRepo is a minimal in-memory repos.Repository backing the operations
// package's tests.
type fakeSubscriptionRepo struct {
	subs map[dssmodels.ID]*ridmodels.Subscription
	isas map[dssmodels.ID]*ridmodels.IdentificationServiceArea
}

func newFakeSubscriptionRepo() *fakeSubscriptionRepo {
	return &fakeSubscriptionRepo{
		subs: make(map[dssmodels.ID]*ridmodels.Subscription),
		isas: make(map[dssmodels.ID]*ridmodels.IdentificationServiceArea),
	}
}

func (r *fakeSubscriptionRepo) GetSubscription(_ context.Context, id dssmodels.ID) (*ridmodels.Subscription, error) {
	if sub, ok := r.subs[id]; ok {
		return sub, nil
	}
	return nil, nil
}

func (r *fakeSubscriptionRepo) DeleteSubscription(_ context.Context, s *ridmodels.Subscription) (*ridmodels.Subscription, error) {
	if sub, ok := r.subs[s.ID]; ok {
		delete(r.subs, s.ID)
		return sub, nil
	}
	return nil, nil
}

func (r *fakeSubscriptionRepo) InsertSubscription(_ context.Context, s *ridmodels.Subscription) (*ridmodels.Subscription, error) {
	storedCopy := *s
	storedCopy.Version = dssmodels.VersionFromTime(time.Now())
	r.subs[s.ID] = &storedCopy
	returnedCopy := storedCopy
	return &returnedCopy, nil
}

func (r *fakeSubscriptionRepo) UpdateSubscription(_ context.Context, s *ridmodels.Subscription) (*ridmodels.Subscription, error) {
	storedCopy := *s
	storedCopy.Version = dssmodels.VersionFromTime(time.Now())
	r.subs[s.ID] = &storedCopy
	returnedCopy := storedCopy
	return &returnedCopy, nil
}

func (r *fakeSubscriptionRepo) SearchSubscriptions(_ context.Context, cells s2.CellUnion) ([]*ridmodels.Subscription, error) {
	var subs []*ridmodels.Subscription
	for _, s := range r.subs {
		appended := false
		for _, c1 := range s.Cells {
			if slices.Contains(cells, c1) {
				subs = append(subs, s)
				appended = true
			}
			if appended {
				break
			}
		}
	}
	return subs, nil
}

func (r *fakeSubscriptionRepo) SearchSubscriptionsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) ([]*ridmodels.Subscription, error) {
	var subs []*ridmodels.Subscription
	res, err := r.SearchSubscriptions(ctx, cells)
	if err != nil {
		return nil, err
	}
	for _, s := range res {
		if s.Owner == owner {
			subs = append(subs, s)
		}
	}
	return subs, nil
}

func (r *fakeSubscriptionRepo) UpdateNotificationIdxsInCells(ctx context.Context, cells s2.CellUnion) ([]*ridmodels.Subscription, error) {
	subs, err := r.SearchSubscriptions(ctx, cells)
	if err != nil {
		return nil, err
	}
	for i := range subs {
		subs[i].NotificationIndex++
	}
	return subs, nil
}

func (r *fakeSubscriptionRepo) MaxSubscriptionCountInCellsByOwner(ctx context.Context, cells s2.CellUnion, owner dssmodels.Owner) (int, error) {
	now := timestamp.MustFromContext(ctx)
	maxValue := 0
	subs, err := r.SearchSubscriptionsByOwner(ctx, cells, owner)
	if err != nil {
		return 0, err
	}

	cellMap := make(map[s2.CellID]int)
	for _, s := range subs {
		if s.EndTime == nil || s.EndTime.Before(now) {
			continue
		}
		for _, cid := range s.Cells {
			cellMap[cid]++
			if cellMap[cid] > maxValue {
				maxValue = cellMap[cid]
			}
		}
	}
	return maxValue, nil
}

func (r *fakeSubscriptionRepo) ListExpiredSubscriptions(_ context.Context, _ time.Time) ([]dssmodels.ID, error) {
	return nil, nil
}

func (r *fakeSubscriptionRepo) DeleteExpiredSubscriptions(_ context.Context, _ time.Time, _ int) ([]dssmodels.ID, error) {
	return nil, nil
}

func (r *fakeSubscriptionRepo) CountSubscriptions(_ context.Context) (int64, error) {
	return int64(len(r.subs)), nil
}

func (r *fakeSubscriptionRepo) GetISA(_ context.Context, id dssmodels.ID, _ bool) (*ridmodels.IdentificationServiceArea, error) {
	if isa, ok := r.isas[id]; ok {
		return isa, nil
	}
	return nil, nil
}

func (r *fakeSubscriptionRepo) DeleteISA(_ context.Context, isa *ridmodels.IdentificationServiceArea) (*ridmodels.IdentificationServiceArea, error) {
	if stored, ok := r.isas[isa.ID]; ok {
		delete(r.isas, isa.ID)
		return stored, nil
	}
	return nil, nil
}

func (r *fakeSubscriptionRepo) InsertISA(_ context.Context, isa *ridmodels.IdentificationServiceArea) (*ridmodels.IdentificationServiceArea, error) {
	storedCopy := *isa
	storedCopy.Version = dssmodels.VersionFromTime(time.Now())
	r.isas[isa.ID] = &storedCopy
	returnedCopy := storedCopy
	return &returnedCopy, nil
}

func (r *fakeSubscriptionRepo) UpdateISA(_ context.Context, isa *ridmodels.IdentificationServiceArea) (*ridmodels.IdentificationServiceArea, error) {
	storedCopy := *isa
	storedCopy.Version = dssmodels.VersionFromTime(time.Now())
	r.isas[isa.ID] = &storedCopy
	returnedCopy := storedCopy
	return &returnedCopy, nil
}

func (r *fakeSubscriptionRepo) SearchISAs(_ context.Context, cells s2.CellUnion, _ *time.Time, _ *time.Time) ([]*ridmodels.IdentificationServiceArea, error) {
	var isas []*ridmodels.IdentificationServiceArea
	for _, isa := range r.isas {
		if isa.Cells.Intersects(cells) {
			isas = append(isas, isa)
		}
	}
	return isas, nil
}

func (r *fakeSubscriptionRepo) ListExpiredISAs(_ context.Context, _ time.Time) ([]dssmodels.ID, error) {
	panic("not implemented")
}

func (r *fakeSubscriptionRepo) DeleteExpiredISAs(_ context.Context, _ time.Time, _ int) ([]dssmodels.ID, error) {
	panic("not implemented")
}

func (r *fakeSubscriptionRepo) CountISAs(_ context.Context) (int64, error) {
	return int64(len(r.isas)), nil
}

func (r *fakeSubscriptionRepo) DeleteExpired(_ context.Context, _ dssmodels.EvictionParameters) (map[string]int, error) {
	panic("not implemented")
}

func (r *fakeSubscriptionRepo) GetEvictionState(_ context.Context) (dssmodels.EvictionState, error) {
	panic("not implemented")
}

func (r *fakeSubscriptionRepo) SetEvictionConfig(_ context.Context, _ dssmodels.EvictionConfig) (dssmodels.EvictionConfig, error) {
	panic("not implemented")
}

func (r *fakeSubscriptionRepo) SetEvictionDisabled(_ context.Context, _ bool) error {
	panic("not implemented")
}

func TestBadOwner(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()

	sub := &ridmodels.Subscription{
		ID:    dssmodels.ID(uuid.New().String()),
		Owner: "orig Owner",
		Cells: s2.CellUnion{s2.CellID(17106221850767130624)},
	}

	sub, err := insertSubscription(ctx, repo, sub)
	require.NoError(t, err)
	// Test changing owner fails
	sub.Owner = "new bad owner"
	_, err = updateSubscription(ctx, repo, sub)
	require.Equal(t, dsserr.PermissionDenied, stacktrace.GetCode(err))
}

func TestSubscriptionUpdateCells(t *testing.T) {
	ctx := newTestContext()
	owner := dssmodels.Owner("owner")
	repo := newFakeSubscriptionRepo()

	// ensure that when we do an update, nothing in the s2 library joins multiple
	// cells together at a lower level.

	// These 4 cells are fully encompassed by the parent cell, meaning the s2
	// library might try to Normalize (this is the name of the function) the Union
	// into a single cell. We don't support this currently, so let's make sure
	// this doesn't happen.
	sub, err := insertSubscription(ctx, repo, &ridmodels.Subscription{
		ID:        dssmodels.ID(uuid.New().String()),
		Owner:     owner,
		StartTime: &startTime,
		EndTime:   &endTime,
		Cells:     s2.CellUnion{17106221850767130624, 17106221885126868992, 17106221919486607360},
	})

	require.NoError(t, err)
	require.NotNil(t, sub)

	sub.Cells = s2.CellUnion{17106221953846345728}

	sub, err = updateSubscription(ctx, repo, sub)
	require.NoError(t, err)
	require.NotNil(t, sub)

	subs, err := repo.SearchSubscriptionsByOwner(ctx, sub.Cells, owner)
	require.NoError(t, err)
	require.NotNil(t, subs)
	require.Len(t, subs, 1)
}

func TestInsertSubscriptionsWithTimes(t *testing.T) {
	repo := newFakeSubscriptionRepo()

	for _, r := range []struct {
		name          string
		startTime     time.Time
		endTime       time.Time
		wantErr       stacktrace.ErrorCode
		wantStartTime time.Time
		wantEndTime   time.Time
	}{
		{
			name:          "start-time-defaults-to-now",
			endTime:       fakeClock.Now().Add(time.Hour),
			wantStartTime: fakeClock.Now(),
			wantEndTime:   fakeClock.Now().Add(time.Hour),
		},
		{
			name:          "end-time-defaults-to-24h",
			wantStartTime: fakeClock.Now(),
			wantEndTime:   fakeClock.Now().Add(24 * time.Hour),
		},
		{
			name:      "start-time-in-the-past",
			startTime: fakeClock.Now().Add(-6 * time.Minute),
			endTime:   fakeClock.Now().Add(time.Hour),
			wantErr:   dsserr.BadRequest,
		},
		{
			name:          "start-time-slightly-in-the-past",
			startTime:     fakeClock.Now().Add(-4 * time.Minute),
			endTime:       fakeClock.Now().Add(time.Hour),
			wantStartTime: fakeClock.Now().Add(-4 * time.Minute),
		},
		{
			name:      "end-time-before-start-time",
			startTime: fakeClock.Now().Add(20 * time.Minute),
			endTime:   fakeClock.Now().Add(10 * time.Minute),
			wantErr:   dsserr.BadRequest,
		},
	} {
		t.Run(r.name, func(t *testing.T) {
			ctx := newTestContext()
			id := dssmodels.ID(uuid.New().String())
			owner := dssmodels.Owner(uuid.New().String())

			s := &ridmodels.Subscription{
				ID:    id,
				Owner: owner,
				Cells: s2.CellUnion{s2.CellID(17106221850767130624)},
			}
			if !r.startTime.IsZero() {
				s.StartTime = &r.startTime
			}
			if !r.endTime.IsZero() {
				s.EndTime = &r.endTime
			}
			sub, err := insertSubscription(ctx, repo, s)

			if r.wantErr == stacktrace.ErrorCode(0) {
				require.NoError(t, err)
			} else {
				require.Equal(t, r.wantErr, stacktrace.GetCode(err))
			}

			if !r.wantStartTime.IsZero() {
				require.NotNil(t, sub.StartTime)
				require.Equal(t, r.wantStartTime.UTC().Truncate(time.Microsecond), (*sub.StartTime).UTC().Truncate(time.Microsecond))
			}
			if !r.wantEndTime.IsZero() {
				require.NotNil(t, sub.EndTime)
				require.Equal(t, r.wantEndTime.UTC().Truncate(time.Microsecond), (*sub.EndTime).UTC().Truncate(time.Microsecond))
			}
		})
	}
}

func TestUpdateSubscriptionsWithTimes(t *testing.T) {
	repo := newFakeSubscriptionRepo()

	for _, r := range []struct {
		name                string
		updateFromStartTime time.Time
		updateFromEndTime   time.Time
		startTime           time.Time
		endTime             time.Time
		wantErr             stacktrace.ErrorCode
		wantStartTime       time.Time
		wantEndTime         time.Time
	}{
		{
			name:                "updating-keeps-old-times",
			updateFromStartTime: fakeClock.Now().Add(-6 * time.Hour),
			updateFromEndTime:   fakeClock.Now().Add(6 * time.Hour),
			wantStartTime:       fakeClock.Now().Add(-6 * time.Hour),
			wantEndTime:         fakeClock.Now().Add(6 * time.Hour),
		},
		{
			name:                "changing-start-time-to-past",
			updateFromStartTime: fakeClock.Now().Add(-6 * time.Hour),
			updateFromEndTime:   fakeClock.Now().Add(6 * time.Hour),
			startTime:           fakeClock.Now().Add(-3 * time.Hour),
			wantErr:             dsserr.BadRequest,
		},
		{
			name:                "changing-start-time-to-future",
			updateFromStartTime: fakeClock.Now().Add(-6 * time.Hour),
			updateFromEndTime:   fakeClock.Now().Add(6 * time.Hour),
			startTime:           fakeClock.Now().Add(3 * time.Hour),
			wantStartTime:       fakeClock.Now().Add(3 * time.Hour),
			wantEndTime:         fakeClock.Now().Add(6 * time.Hour),
		},
		{
			name:                "changing-end-time-to-future",
			updateFromStartTime: fakeClock.Now().Add(-6 * time.Hour),
			updateFromEndTime:   fakeClock.Now().Add(6 * time.Hour),
			endTime:             fakeClock.Now().Add(3 * time.Hour),
			wantStartTime:       fakeClock.Now().Add(-6 * time.Hour),
			wantEndTime:         fakeClock.Now().Add(3 * time.Hour),
		},
		{
			name:                "changing-end-time-more-than-24h",
			updateFromStartTime: fakeClock.Now().Add(-6 * time.Hour),
			updateFromEndTime:   fakeClock.Now().Add(6 * time.Hour),
			endTime:             fakeClock.Now().Add(24 * time.Hour),
			wantErr:             dsserr.BadRequest,
		},
	} {
		t.Run(r.name, func(t *testing.T) {
			ctx := newTestContext()
			var (
				id    = dssmodels.ID(uuid.New().String())
				owner = dssmodels.Owner(uuid.New().String())
			)

			// Insert a pre-existing subscription to simulate updating from something.
			existing, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
				ID:        id,
				Owner:     owner,
				StartTime: &r.updateFromStartTime,
				EndTime:   &r.updateFromEndTime,
				Cells:     s2.CellUnion{s2.CellID(17106221850767130624)},
			})
			require.NoError(t, err)

			s := &ridmodels.Subscription{
				ID:      id,
				Owner:   owner,
				Version: existing.Version,
				Cells:   s2.CellUnion{s2.CellID(17106221850767130624)},
			}
			if !r.startTime.IsZero() {
				s.StartTime = &r.startTime
			}
			if !r.endTime.IsZero() {
				s.EndTime = &r.endTime
			}
			sub, err := updateSubscription(ctx, repo, s)

			if r.wantErr == stacktrace.ErrorCode(0) {
				require.NoError(t, err)
			} else {
				require.Equal(t, r.wantErr, stacktrace.GetCode(err))
			}

			if !r.wantStartTime.IsZero() {
				require.NotNil(t, sub.StartTime)
				require.Equal(t, r.wantStartTime.UTC().Truncate(time.Microsecond), (*sub.StartTime).UTC().Truncate(time.Microsecond))
			}
			if !r.wantEndTime.IsZero() {
				require.NotNil(t, sub.EndTime)
				require.Equal(t, r.wantEndTime.UTC().Truncate(time.Microsecond), (*sub.EndTime).UTC().Truncate(time.Microsecond))
			}
		})
	}
}

func TestUpdateSubscriptionAtAreaLimit(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("update-at-limit")
	cell := s2.CellID(12494535901059219456)

	var candidate *ridmodels.Subscription
	for i := range maxSubscriptionsPerArea {
		sub, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, cell, startTime, endTime))
		require.NoError(t, err)
		if i == 0 {
			candidate = sub
		}
	}
	require.NotNil(t, candidate)

	updated := *candidate
	updated.URL = "https://example.com/updated"
	result, err := updateSubscription(ctx, repo, &updated)
	require.NoError(t, err, "updating an existing subscription must not consume another slot")
	require.Equal(t, updated.URL, result.URL)

	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, s2.CellUnion{cell}, owner)
	require.NoError(t, err)
	require.Equal(t, maxSubscriptionsPerArea, count)
}

func TestUpdateSubscriptionIntoFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("move-into-full-cell")
	fullCell := s2.CellID(12494535901059219456)
	sourceCell := s2.CellID(12494535832339742720)

	for range maxSubscriptionsPerArea {
		_, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, fullCell, startTime, endTime))
		require.NoError(t, err)
	}
	source, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, sourceCell, startTime, endTime))
	require.NoError(t, err)

	updated := *source
	updated.Cells = s2.CellUnion{fullCell}
	_, err = updateSubscription(ctx, repo, &updated)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, source.ID)
	require.NoError(t, err)
	require.Equal(t, s2.CellUnion{sourceCell}, stored.Cells)
}

func TestUpdateSubscriptionExpandingIntoFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("expand-into-full-cell")
	cellA := s2.CellID(12494535832339742720)
	cellB := s2.CellID(12494535901059219456)

	var candidate *ridmodels.Subscription
	for i := range maxSubscriptionsPerArea {
		sub, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, cellA, startTime, endTime))
		require.NoError(t, err)
		if i == 0 {
			candidate = sub
		}
		_, err = insertSubscription(ctx, repo, newSubscriptionForCell(owner, cellB, startTime, endTime))
		require.NoError(t, err)
	}
	require.NotNil(t, candidate)

	updated := *candidate
	updated.Cells = s2.CellUnion{cellA, cellB}
	_, err := updateSubscription(ctx, repo, &updated)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, candidate.ID)
	require.NoError(t, err)
	require.Equal(t, s2.CellUnion{cellA}, stored.Cells)
}

func TestUpdateExpiredSubscriptionStillExpiredAtAreaLimit(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("expired-update-at-limit")
	cell := s2.CellID(12494535901059219456)
	now := fakeClock.Now()
	oldStart := now.Add(-4 * time.Minute)
	oldEnd := now.Add(-3 * time.Minute)

	expired, err := repo.InsertSubscription(ctx, newSubscriptionForCell(owner, cell, oldStart, oldEnd))
	require.NoError(t, err)
	for range maxSubscriptionsPerArea {
		_, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, cell, startTime, endTime))
		require.NoError(t, err)
	}

	newStart := now.Add(-2 * time.Minute)
	newEnd := now.Add(-time.Minute)
	updated := *expired
	updated.URL = "https://example.com/still-expired"
	updated.StartTime = &newStart
	updated.EndTime = &newEnd
	result, err := updateSubscription(ctx, repo, &updated)
	require.NoError(t, err, "an update that remains expired must not consume a live subscription slot")
	require.Equal(t, updated.URL, result.URL)

	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, s2.CellUnion{cell}, owner)
	require.NoError(t, err)
	require.Equal(t, maxSubscriptionsPerArea, count)
}

func TestUpdateExpiredSubscriptionRenewalIntoFullCell(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("expired-renewal-at-limit")
	cell := s2.CellID(12494535901059219456)
	now := fakeClock.Now()
	oldStart := now.Add(-4 * time.Minute)
	oldEnd := now.Add(-3 * time.Minute)

	expired, err := repo.InsertSubscription(ctx, newSubscriptionForCell(owner, cell, oldStart, oldEnd))
	require.NoError(t, err)
	for range maxSubscriptionsPerArea {
		_, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, cell, startTime, endTime))
		require.NoError(t, err)
	}

	newStart := now
	newEnd := now.Add(time.Hour)
	updated := *expired
	updated.URL = "https://example.com/renewed"
	updated.StartTime = &newStart
	updated.EndTime = &newEnd
	_, err = updateSubscription(ctx, repo, &updated)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, expired.ID)
	require.NoError(t, err)
	require.Equal(t, expired.URL, stored.URL)
}

func TestUpdateSubscriptionAtAreaLimitAtEndTimeBoundary(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("end-time-boundary")
	cell := s2.CellID(12494535901059219456)
	now := fakeClock.Now()
	start := now.Add(-time.Minute)
	end := now

	var candidate *ridmodels.Subscription
	for i := range maxSubscriptionsPerArea {
		sub, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, cell, start, end))
		require.NoError(t, err)
		if i == 0 {
			candidate = sub
		}
	}
	require.NotNil(t, candidate)

	updated := *candidate
	updated.URL = "https://example.com/updated-at-boundary"
	_, err := updateSubscription(ctx, repo, &updated)
	require.NoError(t, err, "an end time equal to now is still counted by the existing inclusive boundary")
}

func TestUpdateExpiredSubscriptionRenewalToEndTimeBoundary(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()
	owner := dssmodels.Owner("renewal-end-time-boundary")
	cell := s2.CellID(12494535901059219456)
	now := fakeClock.Now()
	oldStart := now.Add(-4 * time.Minute)
	oldEnd := now.Add(-3 * time.Minute)

	expired, err := repo.InsertSubscription(ctx, newSubscriptionForCell(owner, cell, oldStart, oldEnd))
	require.NoError(t, err)
	for range maxSubscriptionsPerArea {
		_, err := insertSubscription(ctx, repo, newSubscriptionForCell(owner, cell, startTime, endTime))
		require.NoError(t, err)
	}

	newStart := now.Add(-time.Minute)
	newEnd := now
	updated := *expired
	updated.StartTime = &newStart
	updated.EndTime = &newEnd
	_, err = updateSubscription(ctx, repo, &updated)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))
}

func TestInsertTooManySubscription(t *testing.T) {
	ctx := newTestContext()
	repo := newFakeSubscriptionRepo()

	// Helper function that makes a subscription with a random ID, fixed owner,
	// and provided cellIDs.
	makeSubscription := func(cellIDs []uint64) *ridmodels.Subscription {
		s := &ridmodels.Subscription{
			ID:        dssmodels.ID(uuid.New().String()),
			Owner:     dssmodels.Owner("bob"),
			StartTime: &startTime,
			EndTime:   &endTime,
		}

		s.Cells = make(s2.CellUnion, len(cellIDs))
		for i, id := range cellIDs {
			s.Cells[i] = s2.CellID(id)
		}
		return s
	}

	// We should be able to insert 10 subscriptions without error.
	for range 10 {
		ret, err := insertSubscription(ctx, repo, makeSubscription([]uint64{12494535901059219456, 12494535866699481088}))
		require.NoError(t, err)
		require.NotNil(t, &ret)
	}

	// Inserting the 11th subscription will fail.
	ret, err := insertSubscription(ctx, repo, makeSubscription([]uint64{12494535901059219456, 12494535866699481088}))
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))
	require.Nil(t, ret)

	// Inserting a subscription in a different cell will succeed.
	ret, err = insertSubscription(ctx, repo, makeSubscription([]uint64{12494535832339742720}))
	require.NoError(t, err)
	require.NotNil(t, &ret)

	// Inserting a subscription that overlaps fail.
	ret, err = insertSubscription(ctx, repo, makeSubscription([]uint64{12494535935418957824, 12494535866699481088}))
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))
	require.Nil(t, ret)
}
