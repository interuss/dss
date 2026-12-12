package operations

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	restapi "github.com/interuss/dss/pkg/api/scdv1"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	scdmemstore "github.com/interuss/dss/pkg/scd/store/memstore"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

func TestQuerySubscriptionsIgnoresExpiredForResultLimit(t *testing.T) {
	var (
		manager = dssmodels.Manager("uss1")
		cells   = s2.CellUnion{s2.CellIDFromToken("89c25")}
		now     = time.Date(2026, time.October, 1, 12, 0, 0, 0, time.UTC)
		ctx     = timestamp.NewContext(context.Background(), now)
	)
	ms, err := scdmemstore.Init(ctx, zap.NewNop())
	require.NoError(t, err)
	ms.Restore()
	repo := ms.GetRepo()

	upsert := func(id string, start, end time.Time) {
		_, err := repo.UpsertSubscription(ctx, &scdmodels.Subscription{
			ID:                          dssmodels.ID(id),
			Manager:                     manager,
			USSBaseURL:                  "https://uss.example.com",
			NotifyForOperationalIntents: true,
			Cells:                       cells,
			StartTime:                   &start,
			EndTime:                     &end,
		})
		require.NoError(t, err)
	}
	for i := range dssmodels.MaxResultLimit + 1 {
		upsert(fmt.Sprintf("00000000-0000-4000-8000-%012d", i), now.Add(-2*time.Hour), now.Add(-time.Hour))
	}
	live := "11111111-0000-4000-8000-000000000000"
	upsert(live, now.Add(-2*time.Hour), now.Add(time.Hour))
	endingNow := "22222222-0000-4000-8000-000000000000"
	upsert(endingNow, now.Add(-2*time.Hour), now)

	// An area of interest starting before the expired subscriptions end, or
	// with no start, would match them if the query were not bounded by now.
	past, end := now.Add(-3*time.Hour), now.Add(2*time.Hour)
	for name, start := range map[string]*time.Time{"past start": &past, "no start": nil} {
		t.Run(name, func(t *testing.T) {
			result, err := executeQuerySubscriptions(ctx, repo, now, &querySubscriptionsPayload{
				AreaOfInterest: dssmodels.CellsVolume4D{Cells: cells, StartTime: start, EndTime: &end},
				Manager:        manager,
			})
			require.NoError(t, err)

			var ids []restapi.SubscriptionID
			for _, sub := range result.(*restapi.QuerySubscriptionsResponse).Subscriptions {
				ids = append(ids, sub.Id)
			}
			require.ElementsMatch(t, []restapi.SubscriptionID{restapi.SubscriptionID(live), restapi.SubscriptionID(endingNow)}, ids)
		})
	}
}
