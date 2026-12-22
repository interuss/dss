package scd

import (
	"fmt"
	"testing"

	"github.com/interuss/dss/pkg/api"
	restapi "github.com/interuss/dss/pkg/api/scdv1"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/stretchr/testify/require"
)

func TestTooManyResultsIsBadRequest(t *testing.T) {
	manager := "uss1"
	auth := api.AuthorizationResult{
		ClientID: &manager,
		Scopes:   []string{string(restapi.UtmStrategicCoordinationScope), string(restapi.UtmConstraintProcessingScope)},
	}

	t.Run("query_subscriptions", func(t *testing.T) {
		srv, ctx := newOIRTestServer(t)
		vol := oirTestVolume4D(timestamp.MustFromContext(ctx))
		cellsVolume, err := scdmodels.CellsVolume4DFromSCDRest(&vol)
		require.NoError(t, err)
		repo := srv.Store.(*oirTestStore).GetRepo()
		for i := range dssmodels.MaxResultLimit + 1 {
			_, err := repo.UpsertSubscription(ctx, &scdmodels.Subscription{
				ID:                          dssmodels.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", i)),
				Manager:                     dssmodels.Manager(manager),
				USSBaseURL:                  "https://uss.example.com",
				NotifyForOperationalIntents: true,
				CellsVolume4D:               cellsVolume,
			})
			require.NoError(t, err)
		}

		resp := srv.QuerySubscriptions(ctx, &restapi.QuerySubscriptionsRequest{
			Body: &restapi.QuerySubscriptionParameters{AreaOfInterest: &vol},
			Auth: auth,
		})
		require.NotNil(t, resp.Response400)
	})

	t.Run("query_constraints", func(t *testing.T) {
		srv, ctx := newOIRTestServer(t)
		vol := oirTestVolume4D(timestamp.MustFromContext(ctx))
		cellsVolume, err := scdmodels.CellsVolume4DFromSCDRest(&vol)
		require.NoError(t, err)
		repo := srv.Store.(*oirTestStore).GetRepo()
		for i := range dssmodels.MaxResultLimit + 1 {
			_, err := repo.UpsertConstraint(ctx, &scdmodels.Constraint{
				ID:            dssmodels.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", i)),
				Manager:       "uss2",
				USSBaseURL:    "https://uss.example.com",
				CellsVolume4D: cellsVolume,
			})
			require.NoError(t, err)
		}

		resp := srv.QueryConstraintReferences(ctx, &restapi.QueryConstraintReferencesRequest{
			Body: &restapi.QueryConstraintReferenceParameters{AreaOfInterest: &vol},
			Auth: auth,
		})
		require.NotNil(t, resp.Response400)
	})

	// Creating a subscription searches the constraints it covers.
	t.Run("create_subscription", func(t *testing.T) {
		srv, ctx := newOIRTestServer(t)
		vol := oirTestVolume4D(timestamp.MustFromContext(ctx))
		cellsVolume, err := scdmodels.CellsVolume4DFromSCDRest(&vol)
		require.NoError(t, err)
		repo := srv.Store.(*oirTestStore).GetRepo()
		for i := range dssmodels.MaxResultLimit + 1 {
			_, err := repo.UpsertConstraint(ctx, &scdmodels.Constraint{
				ID:            dssmodels.ID(fmt.Sprintf("00000000-0000-4000-8000-%012d", i)),
				Manager:       "uss2",
				USSBaseURL:    "https://uss.example.com",
				CellsVolume4D: cellsVolume,
			})
			require.NoError(t, err)
		}

		notifyForConstraints := true
		resp := srv.CreateSubscription(ctx, &restapi.CreateSubscriptionRequest{
			Subscriptionid: "11111111-0000-4000-8000-000000000000",
			Auth:           auth,
			Body: &restapi.PutSubscriptionParameters{
				Extents:              vol,
				UssBaseUrl:           "https://uss.example.com",
				NotifyForConstraints: &notifyForConstraints,
			},
		})
		require.NotNil(t, resp.Response400)
	})
}
