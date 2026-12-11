package sqlstore

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	"github.com/google/uuid"
	dsserr "github.com/interuss/dss/pkg/errors"
	dssmodels "github.com/interuss/dss/pkg/models"
	ridmodels "github.com/interuss/dss/pkg/rid/models"
	"github.com/interuss/dss/pkg/rid/operations"
	"github.com/interuss/dss/pkg/rid/repos"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
	"github.com/jonboulle/clockwork"
	"github.com/stretchr/testify/require"
)

var (
	// Ensure the struct conforms to the interface
	_                 repos.Subscription = &repo{}
	subscriptionsPool                    = []struct {
		name  string
		input *ridmodels.Subscription
	}{
		{
			name: "a subscription with startTime and endTime",
			input: &ridmodels.Subscription{
				ID:                dssmodels.ID(uuid.New().String()),
				Owner:             "myself",
				URL:               "https://no/place/like/home",
				NotificationIndex: 42,
				Writer:            writer,
				StartTime:         &startTime,
				EndTime:           &endTime,
				Cells: s2.CellUnion{
					s2.CellID(overflow),
					12494535935418957824,
				},
			},
		},
		{
			name: "a subscription without startTime and with endTime",
			input: &ridmodels.Subscription{
				ID:                dssmodels.ID(uuid.New().String()),
				Owner:             "myself",
				URL:               "https://no/place/like/home",
				NotificationIndex: 42,
				EndTime:           &endTime,
				Cells: s2.CellUnion{
					12494535935418957824,
				},
			},
		},
		{
			name: "a subscription without startTime and with endTime",
			input: &ridmodels.Subscription{
				ID:                dssmodels.ID(uuid.New().String()),
				Owner:             "me",
				URL:               "https://no/place/like/home",
				NotificationIndex: 42,
				StartTime:         &startTime,
				EndTime:           &endTime,
				Cells: s2.CellUnion{
					12494535935418957824,
				},
			},
		},
	}
)

func TestStoreGetSubscription(t *testing.T) {
	var (
		ctx                  = context.Background()
		store, tearDownStore = setUpStore(ctx, t)
	)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	for _, r := range subscriptionsPool {
		t.Run(r.name, func(t *testing.T) {
			sub1, err := repo.InsertSubscription(ctx, r.input)
			require.NoError(t, err)
			require.NotNil(t, sub1)

			sub2, err := repo.GetSubscription(ctx, sub1.ID)
			require.NoError(t, err)
			require.NotNil(t, sub2)

			require.Equal(t, *sub1, *sub2)
		})
	}
}

func TestStoreInsertSubscription(t *testing.T) {
	var (
		ctx                  = context.Background()
		store, tearDownStore = setUpStore(ctx, t)
	)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	for _, r := range subscriptionsPool {
		t.Run(r.name, func(t *testing.T) {
			sub1, err := repo.InsertSubscription(ctx, r.input)
			require.NoError(t, err)
			require.NotNil(t, sub1)

			// Test changes without the version differing.
			r2 := *sub1
			r2.URL = "new url"
			sub2, err := repo.UpdateSubscription(ctx, &r2)
			require.NoError(t, err)
			require.NotNil(t, sub2)
			require.Equal(t, "new url", sub2.URL)

			// Test it doesn't work when Version is nil.
			r3 := *sub2
			r3.URL = "new url 2"
			r3.Version = nil
			sub3, err := repo.UpdateSubscription(ctx, &r3)
			require.NoError(t, err)
			require.Nil(t, sub3)

			// Bad version doesn't work.
			r4 := *sub2
			r4.URL = "new url 3"
			r4.Version = dssmodels.VersionFromTime(time.Now())
			sub4, err := repo.UpdateSubscription(ctx, &r4)
			require.NoError(t, err)
			require.Nil(t, sub4)

			sub5, err := repo.GetSubscription(ctx, sub1.ID)
			require.NoError(t, err)
			require.NotNil(t, sub5)

			require.Equal(t, *sub2, *sub5)
		})
	}
}

func TestStoreDeleteSubscription(t *testing.T) {
	var (
		ctx                  = context.Background()
		store, tearDownStore = setUpStore(ctx, t)
	)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	for _, r := range subscriptionsPool {
		t.Run(r.name, func(t *testing.T) {
			sub1, err := repo.InsertSubscription(ctx, r.input)
			require.NoError(t, err)
			require.NotNil(t, sub1)

			// Ensure mismatched versions returns nothing
			sub1BadVersion := *sub1
			sub1BadVersion.Version, err = dssmodels.VersionFromString("a3cg3tcuhk00")
			require.NoError(t, err)
			sub2, err := repo.DeleteSubscription(ctx, &sub1BadVersion)
			require.NoError(t, err)
			require.Nil(t, sub2)

			sub4, err := repo.DeleteSubscription(ctx, sub1)
			require.NoError(t, err)
			require.NotNil(t, sub4)

			require.Equal(t, *sub1, *sub4)
		})
	}
}

func TestStoreSearchSubscription(t *testing.T) {
	var (
		ctx                  = context.Background()
		store, tearDownStore = setUpStore(ctx, t)
	)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	var (
		// pick an L13 value that overflows.
		overflow = uint64(17106221850767130624)

		cells = s2.CellUnion{
			s2.CellID(12494535935418957824),
			s2.CellID(12494535866699481088),
			s2.CellID(12494535901059219456),
			s2.CellID(12494535866699481088),
			s2.CellID(overflow),
		}
		owners = []dssmodels.Owner{
			"me",
			"my",
			"self",
		}
	)

	for i, r := range subscriptionsPool {
		subscription := *r.input
		subscription.Owner = owners[i]
		subscription.Cells = cells[:i+1]
		sub1, err := repo.InsertSubscription(ctx, &subscription)
		require.NoError(t, err)
		require.NotNil(t, sub1)
	}
	// Test normal search
	found, err := repo.SearchSubscriptions(ctx, cells)
	require.NoError(t, err)
	require.Len(t, found, 3)
	for _, owner := range owners {
		found, err := repo.SearchSubscriptionsByOwner(ctx, cells, owner)
		require.NoError(t, err)
		require.NotNil(t, found)
		// We insert one subscription per owner. Hence, no matter how many cells are touched by the subscription,
		// the result should always be 1.
		require.Len(t, found, 1)
	}
}

func TestStoreExpiredSubscription(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	endTime := fakeClock.Now().Add(24 * time.Hour)
	sub := &ridmodels.Subscription{
		ID:      dssmodels.ID(uuid.New().String()),
		Owner:   dssmodels.Owner("original owner"),
		Cells:   s2.CellUnion{s2.CellID(12494535866699481088)},
		EndTime: &endTime,
	}
	_, err = repo.InsertSubscription(ctx, sub)
	require.NoError(t, err)

	// The subscription's endTime is 24 hours from now.
	fakeClock.Advance(23 * time.Hour)

	// We should still be able to find the subscription by searching and by ID.
	subs, err := repo.SearchSubscriptionsByOwner(ctx, sub.Cells, "original owner")
	require.NoError(t, err)
	require.Len(t, subs, 1)

	ret, err := repo.GetSubscription(ctx, sub.ID)
	require.NoError(t, err)
	require.NotNil(t, &ret)

	// But now the subscription has expired.
	fakeClock.Advance(2 * time.Hour)

	subs, err = repo.SearchSubscriptionsByOwner(ctx, sub.Cells, "original owner")
	require.NoError(t, err)
	require.Empty(t, subs)

	ret, err = repo.GetSubscription(ctx, sub.ID)
	require.NotNil(t, ret)
	require.NoError(t, err)
}

func TestStoreSubscriptionWithNoGeoData(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	endTime := fakeClock.Now().Add(24 * time.Hour)
	sub := &ridmodels.Subscription{
		ID:      dssmodels.ID(uuid.New().String()),
		Owner:   dssmodels.Owner("original owner"),
		EndTime: &endTime,
	}
	_, err = repo.InsertSubscription(ctx, sub)
	require.Error(t, err)
}

func TestMaxSubscriptionCountInCellsByOwner(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	for _, s := range subscriptionsPool {
		_, err := repo.InsertSubscription(ctx, s.input)
		require.NoError(t, err)
	}

	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, s2.CellUnion{12494535935418957824}, "myself")
	require.NoError(t, err)
	require.Equal(t, 2, count)
}

func assertStoreUpdateAtLimit(t *testing.T, endAtNow, shiftTimeRange bool) {
	t.Helper()
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	now := fakeClock.Now()
	if endAtNow {
		alignedNow := now.Truncate(time.Microsecond).Add(time.Microsecond)
		fakeClock.Advance(alignedNow.Sub(now))
		now = alignedNow
	}
	ctx = timestamp.NewContext(ctx, now)
	start := now.Add(-time.Minute)
	end := now.Add(time.Hour)
	if endAtNow {
		end = now
	}
	owner := dssmodels.Owner("sql-update-at-limit")
	cells := s2.CellUnion{s2.CellID(12494535901059219456)}

	insert := func(url string) *ridmodels.Subscription {
		request, err := operations.NewInsertSubscriptionPayload(
			dssmodels.ID(uuid.NewString()), owner, url, "test-locality",
			dssmodels.CellsVolume4D{Cells: cells, StartTime: &start, EndTime: &end}, true,
		)
		require.NoError(t, err)
		result, err := store.Transact(ctx, request)
		require.NoError(t, err)
		return result.(*operations.SubscriptionResult).Subscription
	}

	var first *ridmodels.Subscription
	for i := range 10 {
		sub := insert("https://example.com/old")
		if i == 0 {
			first = sub
		}
	}
	require.NotNil(t, first)

	updatedStart := start
	updatedEnd := end
	if shiftTimeRange {
		updatedStart = now.Add(5 * time.Minute)
		updatedEnd = now.Add(2 * time.Hour)
	}
	request, err := operations.NewUpdateSubscriptionPayload(
		first.ID, owner, "https://example.com/new", "test-locality", first.Version,
		dssmodels.CellsVolume4D{Cells: cells, StartTime: &updatedStart, EndTime: &updatedEnd}, true,
	)
	require.NoError(t, err)
	_, err = store.Transact(ctx, request)
	require.NoError(t, err, "updating an existing subscription must not consume another slot")

	repo, err := store.Interact(ctx)
	require.NoError(t, err)
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
	require.NoError(t, err)
	require.Equal(t, 10, count)
}

func TestStoreUpdateSubscriptionAtAreaLimit(t *testing.T) {
	assertStoreUpdateAtLimit(t, false, false)
}

func TestStoreUpdateSubscriptionTimeRangeAtAreaLimit(t *testing.T) {
	assertStoreUpdateAtLimit(t, false, true)
}

func TestStoreUpdateSubscriptionAtAreaLimitAtEndTimeBoundary(t *testing.T) {
	assertStoreUpdateAtLimit(t, true, false)
}

func TestStoreUpdateExpiredSubscriptionStillExpiredAtAreaLimit(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	now := fakeClock.Now()
	ctx = timestamp.NewContext(ctx, now)
	owner := dssmodels.Owner("sql-expired-update-at-limit")
	cells := s2.CellUnion{s2.CellID(12494535901059219456)}
	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	oldStart := now.Add(-4 * time.Minute)
	oldEnd := now.Add(-3 * time.Minute)
	expired, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
		ID: dssmodels.ID(uuid.NewString()), Owner: owner, URL: "https://example.com/expired",
		Writer: "test-locality", Cells: cells, StartTime: &oldStart, EndTime: &oldEnd,
	})
	require.NoError(t, err)

	liveStart := now.Add(-time.Minute)
	liveEnd := now.Add(time.Hour)
	for range 10 {
		request, err := operations.NewInsertSubscriptionPayload(
			dssmodels.ID(uuid.NewString()), owner, "https://example.com/live", "test-locality",
			dssmodels.CellsVolume4D{Cells: cells, StartTime: &liveStart, EndTime: &liveEnd}, true,
		)
		require.NoError(t, err)
		_, err = store.Transact(ctx, request)
		require.NoError(t, err)
	}

	newStart := now.Add(-2 * time.Minute)
	newEnd := now.Add(-time.Minute)
	request, err := operations.NewUpdateSubscriptionPayload(
		expired.ID, owner, "https://example.com/still-expired", "test-locality", expired.Version,
		dssmodels.CellsVolume4D{Cells: cells, StartTime: &newStart, EndTime: &newEnd}, true,
	)
	require.NoError(t, err)
	_, err = store.Transact(ctx, request)
	require.NoError(t, err, "an update that remains expired must not consume a live subscription slot")

	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
	require.NoError(t, err)
	require.Equal(t, 10, count)
}

func TestStoreUpdateExpiredSubscriptionRenewalIntoFullCell(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	now := fakeClock.Now()
	ctx = timestamp.NewContext(ctx, now)
	owner := dssmodels.Owner("sql-expired-renewal-at-limit")
	cells := s2.CellUnion{s2.CellID(12494535901059219456)}
	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	oldStart := now.Add(-4 * time.Minute)
	oldEnd := now.Add(-3 * time.Minute)
	expired, err := repo.InsertSubscription(ctx, &ridmodels.Subscription{
		ID: dssmodels.ID(uuid.NewString()), Owner: owner, URL: "https://example.com/expired",
		Writer: "test-locality", Cells: cells, StartTime: &oldStart, EndTime: &oldEnd,
	})
	require.NoError(t, err)

	liveStart := now.Add(-time.Minute)
	liveEnd := now.Add(time.Hour)
	for range 10 {
		request, err := operations.NewInsertSubscriptionPayload(
			dssmodels.ID(uuid.NewString()), owner, "https://example.com/live", "test-locality",
			dssmodels.CellsVolume4D{Cells: cells, StartTime: &liveStart, EndTime: &liveEnd}, true,
		)
		require.NoError(t, err)
		_, err = store.Transact(ctx, request)
		require.NoError(t, err)
	}

	newStart := now
	newEnd := now.Add(time.Hour)
	request, err := operations.NewUpdateSubscriptionPayload(
		expired.ID, owner, "https://example.com/renewed", "test-locality", expired.Version,
		dssmodels.CellsVolume4D{Cells: cells, StartTime: &newStart, EndTime: &newEnd}, true,
	)
	require.NoError(t, err)
	_, err = store.Transact(ctx, request)
	require.Equal(t, dsserr.Exhausted, stacktrace.GetCode(err))

	stored, err := repo.GetSubscription(ctx, expired.ID)
	require.NoError(t, err)
	require.Equal(t, expired.URL, stored.URL)
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, cells, owner)
	require.NoError(t, err)
	require.Equal(t, 10, count)
}

func TestStoreConcurrentSubscriptionUpdatesDoNotExceedAreaLimit(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	now := fakeClock.Now()
	ctx = timestamp.NewContext(ctx, now)
	start := now.Add(-time.Minute)
	end := now.Add(time.Hour)
	owner := dssmodels.Owner("concurrent-update-at-limit")
	targetCell := s2.CellID(12494535901059219456)
	sourceCells := []s2.CellID{
		s2.CellID(12494535832339742720),
		s2.CellID(12494535866699481088),
	}
	targetCells := s2.CellUnion{targetCell}

	insert := func(cell s2.CellID) *ridmodels.Subscription {
		request, err := operations.NewInsertSubscriptionPayload(
			dssmodels.ID(uuid.NewString()), owner, "https://example.com/old", "test-locality",
			dssmodels.CellsVolume4D{Cells: s2.CellUnion{cell}, StartTime: &start, EndTime: &end}, true,
		)
		require.NoError(t, err)
		result, err := store.Transact(ctx, request)
		require.NoError(t, err)
		return result.(*operations.SubscriptionResult).Subscription
	}

	for range 9 {
		insert(targetCell)
	}
	sourceA := insert(sourceCells[0])
	sourceB := insert(sourceCells[1])

	update := func(sub *ridmodels.Subscription, url string) error {
		request, err := operations.NewUpdateSubscriptionPayload(
			sub.ID, owner, url, "test-locality", sub.Version,
			dssmodels.CellsVolume4D{Cells: targetCells, StartTime: &start, EndTime: &end}, true,
		)
		if err != nil {
			return err
		}
		_, err = store.Transact(ctx, request)
		return err
	}

	startUpdates := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for _, sub := range []*ridmodels.Subscription{sourceA, sourceB} {
		wg.Add(1)
		go func(sub *ridmodels.Subscription) {
			defer wg.Done()
			<-startUpdates
			results <- update(sub, "https://example.com/updated")
		}(sub)
	}
	close(startUpdates)
	wg.Wait()
	close(results)

	succeeded := 0
	rejected := 0
	for err := range results {
		if err == nil {
			succeeded++
			continue
		}
		if stacktrace.GetCode(err) == dsserr.Exhausted {
			rejected++
			continue
		}
		t.Fatalf("unexpected concurrent update error: %v", err)
	}
	require.Equal(t, 1, succeeded)
	require.Equal(t, 1, rejected)

	repo, err := store.Interact(ctx)
	require.NoError(t, err)
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, targetCells, owner)
	require.NoError(t, err)
	require.Equal(t, 10, count)
}

func TestListExpiredSubscriptions(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	fakeClock := clockwork.NewFakeClockAt(time.Now())

	// Insert Subscription with endtime 1 day from now
	subscripiton1 := *subscriptionsPool[0].input
	startTime := fakeClock.Now()
	subscripiton1.StartTime = &startTime
	endTime := fakeClock.Now().Add(24 * time.Hour)
	subscripiton1.EndTime = &endTime
	subOut1, err := repo.InsertSubscription(ctx, &subscripiton1)
	require.NoError(t, err)
	require.NotNil(t, subOut1)

	// Insert Subscription with endtime to 30 minutes ago
	subscripiton2 := *subscriptionsPool[0].input
	startTime = fakeClock.Now().Add(-1 * time.Hour)
	subscripiton2.StartTime = &startTime
	endTime = fakeClock.Now().Add(-30 * time.Minute)
	subscripiton2.EndTime = &endTime
	subscripiton2.ID = dssmodels.ID(uuid.New().String())
	subOut2, err := repo.InsertSubscription(ctx, &subscripiton2)
	require.NoError(t, err)
	require.NotNil(t, subOut2)

	subscriptions, err := repo.ListExpiredSubscriptions(ctx, fakeClock.Now().Add(-30*time.Minute))
	require.NoError(t, err)
	require.Len(t, subscriptions, 1)
}

func TestListExpiredSubscriptionsWithEmptyWriter(t *testing.T) {
	ctx := context.Background()
	store, tearDownStore := setUpStore(ctx, t)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	fakeClock := clockwork.NewFakeClockAt(time.Now())

	// Insert Subscription with endtime 1 day from now
	subscripiton1 := *subscriptionsPool[0].input
	startTime := fakeClock.Now()
	subscripiton1.StartTime = &startTime
	endTime := fakeClock.Now().Add(24 * time.Hour)
	subscripiton1.EndTime = &endTime
	subscripiton1.Writer = ""
	subOut1, err := repo.InsertSubscription(ctx, &subscripiton1)
	require.NoError(t, err)
	require.NotNil(t, subOut1)

	// Insert Subscription with endtime to 30 minutes ago
	subscripiton2 := *subscriptionsPool[0].input
	startTime = fakeClock.Now().Add(-1 * time.Hour)
	subscripiton2.StartTime = &startTime
	endTime = fakeClock.Now().Add(-30 * time.Minute)
	subscripiton2.EndTime = &endTime
	subscripiton2.ID = dssmodels.ID(uuid.New().String())
	subscripiton2.Writer = ""
	subOut2, err := repo.InsertSubscription(ctx, &subscripiton2)
	require.NoError(t, err)
	require.NotNil(t, subOut2)

	subscriptions, err := repo.ListExpiredSubscriptions(ctx, fakeClock.Now().Add(-30*time.Minute))
	require.NoError(t, err)
	require.Len(t, subscriptions, 1)
}

func TestStoreCountSubscription(t *testing.T) {
	var (
		ctx                  = context.Background()
		store, tearDownStore = setUpStore(ctx, t)
	)
	defer tearDownStore()

	repo, err := store.Interact(ctx)
	require.NoError(t, err)

	for _, r := range subscriptionsPool {
		t.Run(r.name, func(t *testing.T) {
			sub1, err := repo.InsertSubscription(ctx, r.input)
			require.NoError(t, err)
			require.NotNil(t, sub1)

			//Count should be one
			count, err := repo.CountSubscriptions(ctx)
			require.NoError(t, err)
			require.Equal(t, int64(1), count)

			sub4, err := repo.DeleteSubscription(ctx, sub1)
			require.NoError(t, err)
			require.NotNil(t, sub4)

			//Count should be zero
			count, err = repo.CountSubscriptions(ctx)
			require.NoError(t, err)
			require.Equal(t, int64(0), count)
		})
	}
}
