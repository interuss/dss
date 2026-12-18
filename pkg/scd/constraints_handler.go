package scd

import (
	"context"
	"errors"

	"github.com/interuss/dss/pkg/api"
	restapi "github.com/interuss/dss/pkg/api/scdv1"
	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/geo"
	dssmodels "github.com/interuss/dss/pkg/models"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/scd/operations"
	"github.com/interuss/dss/pkg/scd/repos"
	dssstore "github.com/interuss/dss/pkg/store"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
)

// DeleteConstraintReference deletes a single constraint ref for a given ID at
// the specified version.
func (a *Server) DeleteConstraintReference(ctx context.Context, req *restapi.DeleteConstraintReferenceRequest,
) restapi.DeleteConstraintReferenceResponseSet {

	// Retrieve Constraint ID
	id, err := dssmodels.IDFromString(string(req.Entityid))
	if err != nil {
		return restapi.DeleteConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Invalid ID format: `%s`", req.Entityid))}}
	}

	// Retrieve ID of client making call
	if req.Auth.ClientID == nil {
		return restapi.DeleteConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing manager"))}}
	}

	// Retrieve OVN
	if req.Ovn == "" {
		return restapi.DeleteConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Missing OVN for constraint to modify"))}}
	}

	payload := operations.NewDeleteConstraintPayload(id, dssmodels.Manager(*req.Auth.ClientID), scdmodels.OVN(req.Ovn))

	response, err := dssstore.TransactWithResult[repos.Repository, *restapi.ChangeConstraintReferenceResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not delete constraint")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.DeleteConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.BadRequest:
			return restapi.DeleteConstraintReferenceResponseSet{Response400: errResp}
		case dsserr.NotFound:
			return restapi.DeleteConstraintReferenceResponseSet{Response404: errResp}
		case dsserr.VersionMismatch:
			return restapi.DeleteConstraintReferenceResponseSet{Response409: errResp}
		default:
			return restapi.DeleteConstraintReferenceResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.DeleteConstraintReferenceResponseSet{Response200: response}
}

// GetConstraintReference returns a single constraint ref for the given ID.
func (a *Server) GetConstraintReference(ctx context.Context, req *restapi.GetConstraintReferenceRequest,
) restapi.GetConstraintReferenceResponseSet {

	id, err := dssmodels.IDFromString(string(req.Entityid))
	if err != nil {
		return restapi.GetConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Invalid ID format: `%s`", req.Entityid))}}
	}

	if req.Auth.ClientID == nil {
		return restapi.GetConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing manager"))}}
	}

	payload := operations.NewGetConstraintPayload(id, dssmodels.Manager(*req.Auth.ClientID))

	response, err := dssstore.TransactWithResult[repos.Repository, *restapi.GetConstraintReferenceResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not get constraint")
		if stacktrace.GetCode(err) == dsserr.NotFound {
			return restapi.GetConstraintReferenceResponseSet{Response404: &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}}
		}
		return restapi.GetConstraintReferenceResponseSet{Response500: &api.InternalServerErrorBody{
			ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
	}

	return restapi.GetConstraintReferenceResponseSet{Response200: response}
}

func (a *Server) CreateConstraintReference(ctx context.Context, req *restapi.CreateConstraintReferenceRequest,
) restapi.CreateConstraintReferenceResponseSet {

	if req.BodyParseError != nil {
		return restapi.CreateConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(req.BodyParseError, dsserr.BadRequest, "Malformed params"))}}
	}
	if req.Auth.ClientID == nil {
		return restapi.CreateConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing manager"))}}
	}

	payload, err := operations.NewCreateConstraintPayload(req.Entityid, dssmodels.Manager(*req.Auth.ClientID), req.Body, a.AllowHTTPBaseUrls, timestamp.MustFromContext(ctx))
	if err != nil {
		if errors.Is(err, geo.ErrAreaTooLarge) {
			return restapi.CreateConstraintReferenceResponseSet{Response413: &restapi.ErrorResponse{
				Message: dsserr.Handle(ctx, stacktrace.Propagate(err, "Requested area is too large"))}}
		}
		return restapi.CreateConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(err, dsserr.BadRequest, "Failed to validate Constraint upsert parameters"))}}
	}

	res, err := dssstore.TransactWithResult[repos.Repository, *restapi.ChangeConstraintReferenceResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not put constraint")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.CreateConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.VersionMismatch:
			return restapi.CreateConstraintReferenceResponseSet{Response409: errResp}
		case dsserr.BadRequest:
			return restapi.CreateConstraintReferenceResponseSet{Response400: errResp}
		default:
			return restapi.CreateConstraintReferenceResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.CreateConstraintReferenceResponseSet{Response201: res}
}

func (a *Server) UpdateConstraintReference(ctx context.Context, req *restapi.UpdateConstraintReferenceRequest,
) restapi.UpdateConstraintReferenceResponseSet {

	if req.BodyParseError != nil {
		return restapi.UpdateConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(req.BodyParseError, dsserr.BadRequest, "Malformed params"))}}
	}
	if req.Auth.ClientID == nil {
		return restapi.UpdateConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Missing manager"))}}
	}

	payload, err := operations.NewUpdateConstraintPayload(req.Entityid, req.Ovn, dssmodels.Manager(*req.Auth.ClientID), req.Body, a.AllowHTTPBaseUrls, timestamp.MustFromContext(ctx))
	if err != nil {
		if errors.Is(err, geo.ErrAreaTooLarge) {
			return restapi.UpdateConstraintReferenceResponseSet{Response413: &restapi.ErrorResponse{
				Message: dsserr.Handle(ctx, stacktrace.Propagate(err, "Requested area is too large"))}}
		}
		return restapi.UpdateConstraintReferenceResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(err, dsserr.BadRequest, "Failed to validate Constraint upsert parameters"))}}
	}

	res, err := dssstore.TransactWithResult[repos.Repository, *restapi.ChangeConstraintReferenceResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not put constraint")
		errResp := &restapi.ErrorResponse{Message: dsserr.Handle(ctx, err)}
		switch stacktrace.GetCode(err) {
		case dsserr.PermissionDenied:
			return restapi.UpdateConstraintReferenceResponseSet{Response403: &api.ClientErrorBody{Message: errResp.Message}}
		case dsserr.VersionMismatch:
			return restapi.UpdateConstraintReferenceResponseSet{Response409: errResp}
		case dsserr.BadRequest:
			return restapi.UpdateConstraintReferenceResponseSet{Response400: errResp}
		default:
			return restapi.UpdateConstraintReferenceResponseSet{Response500: &api.InternalServerErrorBody{
				ErrorMessage: *dsserr.Handle(ctx, stacktrace.Propagate(err, "Got an unexpected error"))}}
		}
	}

	return restapi.UpdateConstraintReferenceResponseSet{Response200: res}
}

// QueryConstraintReferences queries existing contraint refs in the given
// bounds.
func (a *Server) QueryConstraintReferences(ctx context.Context, req *restapi.QueryConstraintReferencesRequest,
) restapi.QueryConstraintReferencesResponseSet {

	if req.BodyParseError != nil {
		return restapi.QueryConstraintReferencesResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(req.BodyParseError, dsserr.BadRequest, "Malformed params"))}}
	}

	// Retrieve the area of interest parameter
	aoi := req.Body.AreaOfInterest
	if aoi == nil {
		return restapi.QueryConstraintReferencesResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Missing area_of_interest"))}}
	}

	// Parse area of interest to a cells-native volume
	cellsVol4, err := scdmodels.CellsVolume4DFromSCDRest(aoi)
	if err != nil {
		if errors.Is(err, geo.ErrAreaTooLarge) {
			return restapi.QueryConstraintReferencesResponseSet{Response413: &restapi.ErrorResponse{
				Message: dsserr.Handle(ctx, stacktrace.Propagate(err, "Requested area is too large"))}}
		}
		return restapi.QueryConstraintReferencesResponseSet{Response400: &restapi.ErrorResponse{
			Message: dsserr.Handle(ctx, stacktrace.PropagateWithCode(err, dsserr.BadRequest, "Failed to convert to internal geometry model"))}}
	}

	payload := operations.NewQueryConstraintsPayload(cellsVol4, dssmodels.Manager(*req.Auth.ClientID))

	response, err := dssstore.TransactWithResult[repos.Repository, *restapi.QueryConstraintReferencesResponse](ctx, a.Store, payload)
	if err != nil {
		err = stacktrace.Propagate(err, "Could not query constraints")
		if stacktrace.GetCode(err) == dsserr.TooManyResults {
			return restapi.QueryConstraintReferencesResponseSet{Response400: &restapi.ErrorResponse{
				Message: dsserr.Handle(ctx, err)}}
		}
		return restapi.QueryConstraintReferencesResponseSet{Response500: &api.InternalServerErrorBody{
			ErrorMessage: *dsserr.Handle(ctx, err)}}
	}

	return restapi.QueryConstraintReferencesResponseSet{Response200: response}
}
