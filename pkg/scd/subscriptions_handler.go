package scd

import (
	"context"
	"errors"

	"github.com/interuss/dss/pkg/api"
	restapi "github.com/interuss/dss/pkg/api/scdv1"
	dssauth "github.com/interuss/dss/pkg/auth"
	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/geo"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/scd/operations"
	"github.com/interuss/dss/pkg/scd/repos"
	dssstore "github.com/interuss/dss/pkg/store"
	"github.com/interuss/stacktrace"
)

func validateRequestedSubscriptionScopes(authResult api.AuthorizationResult, params *restapi.PutSubscriptionParameters) error {
	if params.NotifyForOperationalIntents != nil && *params.NotifyForOperationalIntents &&
		!dssauth.HasScope(authResult.Scopes, restapi.UtmStrategicCoordinationScope) {
		return stacktrace.NewErrorWithCode(
			dsserr.PermissionDenied,
			"Scope %s is required to request operational intent notifications",
			restapi.UtmStrategicCoordinationScope,
		)
	}
	if params.NotifyForConstraints != nil && *params.NotifyForConstraints &&
		!dssauth.HasScope(authResult.Scopes, restapi.UtmConstraintProcessingScope) {
		return stacktrace.NewErrorWithCode(
			dsserr.PermissionDenied,
			"Scope %s is required to request constraint notifications",
			restapi.UtmConstraintProcessingScope,
		)
	}
	return nil
}

func (a *Server) CreateSubscription(ctx context.Context, req *restapi.CreateSubscriptionRequest,
) restapi.CreateSubscriptionResponseSet {

	if req.BodyParseError != nil {
		return restapi.CreateSubscriptionResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(req.BodyParseError, dsserr.BadRequest, "Malformed params"))}}
	}
	if req.Auth.ClientID == nil {
		return restapi.CreateSubscriptionResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing owner"))}}
	}
	if err := validateRequestedSubscriptionScopes(req.Auth, req.Body); err != nil {
		return restapi.CreateSubscriptionResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, err)}}
	}
	payload, err := operations.NewCreateSubscriptionPayload(req.Subscriptionid, dssmodels.Manager(*req.Auth.ClientID), req.Body, a.AllowHTTPBaseUrls)
	if err != nil {
		return restapi.CreateSubscriptionResponseSet{Response400: &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}}
	}

	res, err := dssstore.TransactWithResult[repos.Repository, *restapi.PutSubscriptionResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not put subscription")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		if errors.Is(err, dssmodels.ErrTooManyResults) {
			return restapi.CreateSubscriptionResponseSet{Response400: errResp}
		}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.CreateSubscriptionResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.AlreadyExists, dsserr.VersionMismatch:
			return restapi.CreateSubscriptionResponseSet{Response409: errResp}
		case dsserr.BadRequest, dsserr.NotFound:
			return restapi.CreateSubscriptionResponseSet{Response400: errResp}
		default:
			return restapi.CreateSubscriptionResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.CreateSubscriptionResponseSet{Response200: res}
}

func (a *Server) UpdateSubscription(ctx context.Context, req *restapi.UpdateSubscriptionRequest,
) restapi.UpdateSubscriptionResponseSet {

	if req.BodyParseError != nil {
		return restapi.UpdateSubscriptionResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(req.BodyParseError, dsserr.BadRequest, "Malformed params"))}}
	}
	if req.Auth.ClientID == nil {
		return restapi.UpdateSubscriptionResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing owner"))}}
	}
	if err := validateRequestedSubscriptionScopes(req.Auth, req.Body); err != nil {
		return restapi.UpdateSubscriptionResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, err)}}
	}
	payload, err := operations.NewUpdateSubscriptionPayload(req.Subscriptionid, dssmodels.Manager(*req.Auth.ClientID), req.Version, req.Body, a.AllowHTTPBaseUrls)
	if err != nil {
		return restapi.UpdateSubscriptionResponseSet{Response400: &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}}
	}

	res, err := dssstore.TransactWithResult[repos.Repository, *restapi.PutSubscriptionResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not put subscription")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		if errors.Is(err, dssmodels.ErrTooManyResults) {
			return restapi.UpdateSubscriptionResponseSet{Response400: errResp}
		}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.UpdateSubscriptionResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.AlreadyExists, dsserr.VersionMismatch:
			return restapi.UpdateSubscriptionResponseSet{Response409: errResp}
		case dsserr.BadRequest, dsserr.NotFound:
			return restapi.UpdateSubscriptionResponseSet{Response400: errResp}
		default:
			return restapi.UpdateSubscriptionResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.UpdateSubscriptionResponseSet{Response200: res}
}

// GetSubscription returns a single subscription for the given ID.
func (a *Server) GetSubscription(ctx context.Context, req *restapi.GetSubscriptionRequest,
) restapi.GetSubscriptionResponseSet {

	// Retrieve Subscription ID
	id, err := dssmodels.IDFromString(string(req.Subscriptionid))
	if err != nil {
		return restapi.GetSubscriptionResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Invalid ID format: `%s`", req.Subscriptionid))}}
	}

	// Retrieve ID of client making call
	if req.Auth.ClientID == nil {
		return restapi.GetSubscriptionResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing owner"))}}
	}

	payload := operations.NewGetSubscriptionPayload(id, dssmodels.Manager(*req.Auth.ClientID))

	response, err := dssstore.TransactWithResult[repos.Repository, *restapi.GetSubscriptionResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not get subscription")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.GetSubscriptionResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.BadRequest:
			return restapi.GetSubscriptionResponseSet{Response400: errResp}
		case dsserr.NotFound:
			return restapi.GetSubscriptionResponseSet{Response404: errResp}
		default:
			return restapi.GetSubscriptionResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.GetSubscriptionResponseSet{Response200: response}
}

// QuerySubscriptions queries existing subscriptions in the given bounds.
func (a *Server) QuerySubscriptions(ctx context.Context, req *restapi.QuerySubscriptionsRequest,
) restapi.QuerySubscriptionsResponseSet {

	if req.BodyParseError != nil {
		return restapi.QuerySubscriptionsResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(req.BodyParseError, dsserr.BadRequest, "Malformed params"))}}
	}

	// Retrieve the area of interest parameter
	aoi := req.Body.AreaOfInterest
	if aoi == nil {
		return restapi.QuerySubscriptionsResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Missing area_of_interest"))}}
	}

	// Parse area of interest to a cells-native volume
	cellsVolume, err := scdmodels.CellsVolume4DFromSCDRest(aoi)
	if err != nil {
		if errors.Is(err, geo.ErrAreaTooLarge) {
			return restapi.QuerySubscriptionsResponseSet{Response413: &restapi.ErrorResponse{
				Message: dsserr.Handle(ctx, stacktrace.Propagate(err, "Requested area is too large"))}}
		}
		return restapi.QuerySubscriptionsResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(err, dsserr.BadRequest, "Failed to convert to internal geometry model"))}}
	}

	// Retrieve ID of client making call
	if req.Auth.ClientID == nil {
		return restapi.QuerySubscriptionsResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing owner"))}}
	}

	payload := operations.NewQuerySubscriptionsPayload(cellsVolume, dssmodels.Manager(*req.Auth.ClientID))

	response, err := dssstore.TransactWithResult[repos.Repository, *restapi.QuerySubscriptionsResponse](ctx, a.Store, payload)
	if err != nil {

		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		if errors.Is(err, dssmodels.ErrTooManyResults) {
			return restapi.QuerySubscriptionsResponseSet{Response400: errResp}
		}
		switch stacktrace.GetCode(err) {
		case dsserr.BadRequest:
			return restapi.QuerySubscriptionsResponseSet{Response400: errResp}
		case dsserr.PermissionDenied:
			return restapi.QuerySubscriptionsResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.AreaTooLarge:
			return restapi.QuerySubscriptionsResponseSet{Response413: errResp}
		default:
			return restapi.QuerySubscriptionsResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}

		}
	}

	return restapi.QuerySubscriptionsResponseSet{Response200: response}
}

// DeleteSubscription deletes a single subscription for a given ID.
func (a *Server) DeleteSubscription(ctx context.Context, req *restapi.DeleteSubscriptionRequest,
) restapi.DeleteSubscriptionResponseSet {

	// Retrieve Subscription ID
	id, err := dssmodels.IDFromString(string(req.Subscriptionid))
	if err != nil {
		return restapi.DeleteSubscriptionResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Invalid ID format"))}}
	}

	// Retrieve Subscription Version
	version := scdmodels.OVN(req.Version)
	if version == "" {
		return restapi.DeleteSubscriptionResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Missing version"))}}
	}

	// Retrieve ID of client making call
	if req.Auth.ClientID == nil {
		return restapi.DeleteSubscriptionResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing owner"))}}
	}

	payload := operations.NewDeleteSubscriptionPayload(id, dssmodels.Manager(*req.Auth.ClientID), version)

	response, err := dssstore.TransactWithResult[repos.Repository, *restapi.DeleteSubscriptionResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not delete subscription")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.DeleteSubscriptionResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.BadRequest:
			return restapi.DeleteSubscriptionResponseSet{Response400: errResp}
		case dsserr.NotFound:
			return restapi.DeleteSubscriptionResponseSet{Response404: errResp}
		case dsserr.VersionMismatch:
			return restapi.DeleteSubscriptionResponseSet{Response409: errResp}
		default:
			return restapi.DeleteSubscriptionResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.DeleteSubscriptionResponseSet{Response200: response}
}
