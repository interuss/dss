package memstore

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/memstore"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
	"github.com/stretchr/testify/require"
)

var (
	manager = dssmodels.Manager("unittest")

	constraintId        = dssmodels.ID("00000185-e36d-40be-8d38-beca6ca31000")
	subscriptionId      = dssmodels.ID("00000185-e36d-40be-8d38-beca6ca31001")
	operationalIntentId = dssmodels.ID("00000185-e36d-40be-8d38-beca6ca31002")

	cells = s2.CellUnion{
		s2.CellID(int64(8768904281496485888)),
		s2.CellID(int64(8768904178417270784)),
	}

	startTime = time.Date(2024, time.August, 14, 15, 48, 36, 0, time.UTC)
	endTime   = startTime.Add(time.Hour)
	writeTime = time.Date(2024, time.August, 1, 0, 0, 0, 0, time.UTC)

	altLow, altHigh float32 = 84, 169
)

// setUpStore returns a fresh in-memory repo.
func setUpStore(t *testing.T) *repo {
	t.Helper()
	return newRepo()
}

// writeCtx returns a context carrying a deterministic write timestamp so that
// updated_at is controlled in tests.
func writeCtx() context.Context {
	return timestamp.NewContext(context.Background(), writeTime)
}

func sampleConstraint() *scdmodels.Constraint {
	return &scdmodels.Constraint{
		ID:            constraintId,
		Manager:       manager,
		Version:       1,
		USSBaseURL:    "https://dummy.uss",
		CellsVolume4D: cellsVolume4D(cells, &startTime, &endTime, &altLow, &altHigh),
	}
}

func sampleSubscription() *scdmodels.Subscription {
	return &scdmodels.Subscription{
		ID:                          subscriptionId,
		Manager:                     manager,
		NotificationIndex:           1,
		USSBaseURL:                  "https://dummy.uss",
		NotifyForOperationalIntents: true,
		NotifyForConstraints:        true,
		CellsVolume4D:               cellsVolume4D(cells, &startTime, &endTime, nil, nil),
	}
}

func sampleOperationalIntent() *scdmodels.OperationalIntent {
	sid := subscriptionId
	return &scdmodels.OperationalIntent{
		ID:             operationalIntentId,
		Manager:        manager,
		Version:        1,
		State:          scdmodels.OperationalIntentStateAccepted,
		USSBaseURL:     "https://dummy.uss",
		SubscriptionID: &sid,
		CellsVolume4D:  cellsVolume4D(cells, &startTime, &endTime, &altLow, &altHigh),
	}
}

func sampleAvailability() *scdmodels.UssAvailabilityStatus {
	return &scdmodels.UssAvailabilityStatus{
		Uss:          manager,
		Availability: scdmodels.UssAvailabilityStateNormal,
	}
}

// cellsVolume4D builds a SpatialTemporalcellsVolume covering the provided cells.
func cellsVolume4D(cu s2.CellUnion, start, end *time.Time, altLo, altHi *float32) dssmodels.CellsVolume4D {
	return dssmodels.CellsVolume4D{
		Cells:      cu,
		StartTime:  start,
		EndTime:    end,
		AltitudeLo: altLo,
		AltitudeHi: altHi,
	}
}

func TestCheckpointRestoreRoundTrip(t *testing.T) {
	ctx := writeCtx()
	r := setUpStore(t)

	_, err := r.UpsertConstraint(ctx, sampleConstraint())
	require.NoError(t, err)
	_, err = r.UpsertSubscription(ctx, sampleSubscription())
	require.NoError(t, err)
	_, err = r.UpsertOperationalIntent(ctx, sampleOperationalIntent())
	require.NoError(t, err)
	_, err = r.UpsertUssAvailability(ctx, sampleAvailability())
	require.NoError(t, err)

	r.Checkpoint()

	// Mutate after the checkpoint.
	require.NoError(t, r.DeleteConstraint(ctx, constraintId))
	require.NoError(t, r.DeleteOperationalIntent(ctx, operationalIntentId))
	require.NoError(t, r.DeleteSubscription(ctx, subscriptionId))

	// Restore brings everything back.
	r.Restore()

	con, err := r.GetConstraint(ctx, constraintId)
	require.NoError(t, err)
	require.NotNil(t, con)
	sub, err := r.GetSubscription(ctx, subscriptionId)
	require.NoError(t, err)
	require.NotNil(t, sub)
	oi, err := r.GetOperationalIntent(ctx, operationalIntentId)
	require.NoError(t, err)
	require.NotNil(t, oi)
}

func TestDeleteExpired(t *testing.T) {
	threshold := writeTime
	newStore := func() map[dssmodels.ID]*subscriptionRecord {
		return map[dssmodels.ID]*subscriptionRecord{
			"c":      {ID: "c", EndTime: threshold.Add(-time.Hour)},
			"a":      {ID: "a", EndTime: threshold.Add(-time.Minute)},
			"b":      {ID: "b", EndTime: threshold},
			"active": {ID: "active", EndTime: threshold.Add(time.Nanosecond)},
		}
	}

	testCases := []struct {
		name      string
		limit     int
		deleted   []dssmodels.ID
		remaining []dssmodels.ID
	}{{
		name:      "unlimited",
		limit:     0,
		deleted:   []dssmodels.ID{"a", "b", "c"},
		remaining: []dssmodels.ID{"active"},
	}, {
		name:      "limit keeps the smallest IDs",
		limit:     2,
		deleted:   []dssmodels.ID{"a", "b"},
		remaining: []dssmodels.ID{"active", "c"},
	}, {
		name:      "limit above the number of expired records",
		limit:     10,
		deleted:   []dssmodels.ID{"a", "b", "c"},
		remaining: []dssmodels.ID{"active"},
	}}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			store := memstore.NewTable(newStore())
			require.Equal(t, testCase.deleted, deleteExpired(store, threshold, testCase.limit))
			require.ElementsMatch(t, testCase.remaining, slices.Collect(store.Keys()))
		})
	}
}

func TestListExpired(t *testing.T) {
	threshold := writeTime
	store := map[dssmodels.ID]*subscriptionRecord{
		"c":      {ID: "c", EndTime: threshold.Add(-time.Hour)},
		"a":      {ID: "a", EndTime: threshold.Add(-time.Minute)},
		"b":      {ID: "b", EndTime: threshold},
		"active": {ID: "active", EndTime: threshold.Add(time.Nanosecond)},
	}
	require.Equal(t, []dssmodels.ID{"a", "b", "c"}, listExpired(memstore.NewTable(store), threshold))
	require.Len(t, store, 4, "listing must not delete")
}

func TestCheckpointIsolatesNotificationIndex(t *testing.T) {
	ctx := writeCtx()
	r := setUpStore(t)

	sub, err := r.UpsertSubscription(ctx, sampleSubscription())
	require.NoError(t, err)

	r.Checkpoint()

	// In-place notification-index bump must not leak into the checkpoint.
	bumped, err := r.IncrementNotificationIndicesForOperationalIntents(ctx, cellsVolume4D(cells, nil, nil, nil, nil))
	require.NoError(t, err)
	require.Len(t, bumped, 1)
	require.Equal(t, sub.NotificationIndex+1, bumped[0].NotificationIndex)

	r.Restore()
	restored, err := r.GetSubscription(ctx, subscriptionId)
	require.NoError(t, err)
	require.Equal(t, sub.NotificationIndex, restored.NotificationIndex)
}

func limitID(i int) dssmodels.ID {
	return dssmodels.ID(fmt.Sprintf("00000185-e36d-40be-8d38-%012d", i))
}

func TestSearchMoreThanMaxResultLimit(t *testing.T) {
	ctx := writeCtx()
	r := setUpStore(t)
	for i := range dssmodels.MaxResultLimit + 1 {
		oi := sampleOperationalIntent()
		oi.ID = limitID(i)
		_, err := r.UpsertOperationalIntent(ctx, oi)
		require.NoError(t, err)

		c := sampleConstraint()
		c.ID = limitID(i)
		_, err = r.UpsertConstraint(ctx, c)
		require.NoError(t, err)

		s := sampleSubscription()
		s.ID = limitID(i)
		_, err = r.UpsertSubscription(ctx, s)
		require.NoError(t, err)
	}
	volume := cellsVolume4D(cells, nil, nil, nil, nil)

	_, err := r.SearchOperationalIntents(ctx, volume)
	require.Equal(t, dsserr.BadRequest, stacktrace.GetCode(err))

	_, err = r.SearchConstraints(ctx, volume)
	require.Equal(t, dsserr.BadRequest, stacktrace.GetCode(err))

	_, err = r.SearchSubscriptions(ctx, volume, manager)
	require.Equal(t, dsserr.BadRequest, stacktrace.GetCode(err))
}
