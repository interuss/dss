package operations

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/golang/geo/s2"
	"github.com/google/uuid"
	"github.com/interuss/dss/pkg/api"
	restapi "github.com/interuss/dss/pkg/api/scdv1"
	"github.com/interuss/dss/pkg/auth"
	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/geo"
	dssmodels "github.com/interuss/dss/pkg/models"
	"github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/pb/scdpb"
	scdmodels "github.com/interuss/dss/pkg/scd/models"
	"github.com/interuss/dss/pkg/scd/repos"
	dssstore "github.com/interuss/dss/pkg/store"
	"github.com/interuss/stacktrace"
)

func init() {
	Registry[restapi.GetOperationalIntentReferenceOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeGetOIR,
		DecodePayload: decodeGetOIR,
		Execute:       executeGetOperationalIntentReference,
		IsReadOnly:    true,
	}
	Registry[restapi.QueryOperationalIntentReferencesOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeQueryOIRs,
		DecodePayload: decodeQueryOIRs,
		Execute:       executeQueryOperationalIntentReferences,
		IsReadOnly:    true,
	}
	Registry[restapi.DeleteOperationalIntentReferenceOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeDeleteOIR,
		DecodePayload: decodeDeleteOIR,
		Execute:       executeDeleteOperationalIntentReference,
	}
	Registry[restapi.CreateOperationalIntentReferenceOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeCreateOIR,
		DecodePayload: decodeCreateOIR,
		Execute:       executePutOperationalIntentReference,
	}
	Registry[restapi.UpdateOperationalIntentReferenceOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeUpdateOIR,
		DecodePayload: decodeUpdateOIR,
		Execute:       executePutOperationalIntentReference,
	}
}

// SubscriptionIsImplicitAndOnlyAttachedToOIR will check if:
// - the subscription is defined and is implicit
// - the subscription is attached to the specified operational intent
// - the subscription is not attached to any other operational intent
//
// This is to be used in contexts where an implicit subscription may need to be cleaned up: if true is returned,
// the subscription can be safely removed after the operational intent is deleted or attached to another subscription.
//
// NOTE: this should eventually be pushed down the datastore as part of the queries being executed in the callers of this method.
//
//	See https://github.com/interuss/dss/issues/1059 for more details
func SubscriptionIsImplicitAndOnlyAttachedToOIR(ctx context.Context, r repos.Repository, oirID dssmodels.ID, subscription *scdmodels.Subscription) (bool, error) {
	if subscription == nil {
		return false, nil
	}
	if !subscription.ImplicitSubscription {
		return false, nil
	}
	// Get the Subscription's dependent OperationalIntents
	dependentOps, err := r.GetDependentOperationalIntents(ctx, subscription.ID)
	if err != nil {
		return false, stacktrace.Propagate(err, "Could not find dependent OperationalIntents")
	}
	if len(dependentOps) == 0 {
		return false, stacktrace.NewError("An implicit Subscription had no dependent OperationalIntents")
	} else if len(dependentOps) == 1 && dependentOps[0] == oirID {
		return true, nil
	}
	return false, nil
}

type deleteOIRPayload struct {
	ID      dssmodels.ID
	Manager dssmodels.Manager
	OVN     scdmodels.OVN
}

func (p *deleteOIRPayload) OperationID() string {
	return restapi.DeleteOperationalIntentReferenceOperationID
}

// NewDeleteOIRPayload builds the payload for an Operational Intent Reference deletion request.
func NewDeleteOIRPayload(id dssmodels.ID, manager dssmodels.Manager, ovn scdmodels.OVN) dssstore.OperationRequest {
	return &deleteOIRPayload{ID: id, Manager: manager, OVN: ovn}
}

func encodeDeleteOIR(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*deleteOIRPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.DeleteOperationalIntentReferenceOperationID)
	}
	id, err := payload.ID.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent ID")
	}
	return ProposalPayload(&scdpb.Payload{Payload: &scdpb.Payload_DeleteOperationalIntentReferenceOperation{
		DeleteOperationalIntentReferenceOperation: &scdpb.DeleteOperationalIntentReferenceOperation{
			Id:      id,
			Manager: payload.Manager.String(),
			Ovn:     payload.OVN.ToProto(),
		},
	}}), nil
}

func decodeDeleteOIR(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetScdPayload().GetDeleteOperationalIntentReferenceOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), restapi.DeleteOperationalIntentReferenceOperationID)
	}
	decoded := &deleteOIRPayload{Manager: dssmodels.Manager(req.GetManager())}
	if err := decoded.ID.FromProto(req.GetId()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent ID")
	}
	if err := decoded.OVN.FromProto(req.GetOvn()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent OVN")
	}
	return decoded, nil
}

// executeDeleteOperationalIntentReference deletes a single operational intent ref for a given ID
// at the specified version.
func executeDeleteOperationalIntentReference(ctx context.Context, repo repos.Repository, _ time.Time, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(*deleteOIRPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.DeleteOperationalIntentReferenceOperationID)
	}
	id := payload.ID

	// Get OperationalIntent to delete
	old, err := repo.GetOperationalIntent(ctx, id)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to get OperationIntent from repo")
	}
	if old == nil {
		return nil, stacktrace.NewErrorWithCode(dsserr.NotFound, "OperationalIntent %s not found", id)
	}

	// Validate deletion request
	if old.Manager != payload.Manager {
		return nil, stacktrace.NewErrorWithCode(dsserr.PermissionDenied,
			"OperationalIntent owned by %s, but %s attempted to delete", old.Manager, payload.Manager)
	}

	if old.OVN != payload.OVN {
		return nil, stacktrace.NewErrorWithCode(dsserr.VersionMismatch,
			"Current version is %s but client specified version %s", old.OVN, payload.OVN)
	}

	if old.UssAvailability == scdmodels.UssAvailabilityStateDown {
		return nil, stacktrace.NewErrorWithCode(dsserr.PreconditionFailed,
			"USS %s may not delete OperationalIntent %s while marked as Down in the DSS", payload.Manager, id)
	}

	// Lock subscriptions based on the cell and subscriptions we're going to use
	// to reduce the number of retries under concurrent load.
	// See issue #1002 for details.
	var subscriptionIds = make([]dssmodels.ID, 0)

	if old.SubscriptionID != nil {
		subscriptionIds = append(subscriptionIds, *old.SubscriptionID)
	}

	err = repo.LockSubscriptionsOnCells(ctx, old.Cells, subscriptionIds, old.StartTime, old.EndTime)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to acquire lock")
	}

	// Get the Subscription supporting the OperationalIntent, if one is defined
	var previousSubscription *scdmodels.Subscription
	if old.SubscriptionID != nil {
		previousSubscription, err = repo.GetSubscription(ctx, *old.SubscriptionID)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Unable to get OperationalIntent's Subscription from repo")
		}
		if previousSubscription == nil {
			return nil, stacktrace.NewError("OperationalIntent's Subscription missing from repo")
		}
	}

	removeImplicitSubscription, err := SubscriptionIsImplicitAndOnlyAttachedToOIR(ctx, repo, id, previousSubscription)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Could not determine if Subscription can be removed")
	}

	// Gather the subscriptions that need to be notified
	subsToNotify, err := repo.IncrementNotificationIndicesForOperationalIntents(ctx, old.CellsVolume4D)
	if err != nil {
		return nil, stacktrace.Propagate(err, "could not obtain relevant subscriptions")
	}

	// Delete OperationalIntent from repo
	if err := repo.DeleteOperationalIntent(ctx, id); err != nil {
		return nil, stacktrace.Propagate(err, "Unable to delete OperationalIntent from repo")
	}

	// removeImplicitSubscription is only true if the OIR had a subscription defined
	if removeImplicitSubscription {
		// Automatically remove a now-unused implicit Subscription
		err = repo.DeleteSubscription(ctx, previousSubscription.ID)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Unable to delete associated implicit Subscription")
		}
	}

	// Return response to client
	return &restapi.ChangeOperationalIntentReferenceResponse{
		OperationalIntentReference: *old.ToRest(),
		Subscribers:                makeSubscribersToNotify(subsToNotify),
	}, nil
}

type getOIRPayload struct {
	ID      dssmodels.ID
	Manager dssmodels.Manager
}

func (p *getOIRPayload) OperationID() string {
	return restapi.GetOperationalIntentReferenceOperationID
}

// NewGetOIRPayload builds the payload for an Operational Intent Reference retrieval request.
func NewGetOIRPayload(id dssmodels.ID, manager dssmodels.Manager) dssstore.OperationRequest {
	return &getOIRPayload{ID: id, Manager: manager}
}

func encodeGetOIR(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*getOIRPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.GetOperationalIntentReferenceOperationID)
	}
	id, err := payload.ID.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent ID")
	}
	return ProposalPayload(&scdpb.Payload{Payload: &scdpb.Payload_GetOperationalIntentReferenceOperation{
		GetOperationalIntentReferenceOperation: &scdpb.GetOperationalIntentReferenceOperation{Id: id, Manager: payload.Manager.String()},
	}}), nil
}

func decodeGetOIR(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetScdPayload().GetGetOperationalIntentReferenceOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), restapi.GetOperationalIntentReferenceOperationID)
	}
	decoded := &getOIRPayload{Manager: dssmodels.Manager(req.GetManager())}
	if err := decoded.ID.FromProto(req.GetId()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent ID")
	}
	return decoded, nil
}

func executeGetOperationalIntentReference(ctx context.Context, repo repos.Repository, _ time.Time, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(*getOIRPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.GetOperationalIntentReferenceOperationID)
	}
	id := payload.ID

	op, err := repo.GetOperationalIntent(ctx, id)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to get OperationalIntent from repo")
	}
	if op == nil {
		return nil, stacktrace.NewErrorWithCode(dsserr.NotFound, "OperationalIntent %s not found", id)
	}

	if op.Manager != payload.Manager {
		op.OVN = scdmodels.NoOvnPhrase
	}

	return &restapi.GetOperationalIntentReferenceResponse{
		OperationalIntentReference: *op.ToRest(),
	}, nil
}

type queryOIRsPayload struct {
	AreaOfInterest dssmodels.CellsVolume4D
	Manager        dssmodels.Manager
}

func (p *queryOIRsPayload) OperationID() string {
	return restapi.QueryOperationalIntentReferencesOperationID
}

// NewQueryOIRsPayload builds the payload for an Operational Intent References query.
func NewQueryOIRsPayload(areaOfInterest dssmodels.CellsVolume4D, manager dssmodels.Manager) dssstore.OperationRequest {
	return &queryOIRsPayload{AreaOfInterest: areaOfInterest, Manager: manager}
}

func encodeQueryOIRs(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*queryOIRsPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.QueryOperationalIntentReferencesOperationID)
	}
	return ProposalPayload(&scdpb.Payload{Payload: &scdpb.Payload_QueryOperationalIntentReferencesOperation{
		QueryOperationalIntentReferencesOperation: &scdpb.QueryOperationalIntentReferencesOperation{
			AreaOfInterest: payload.AreaOfInterest.ToProto(),
			Manager:        payload.Manager.String(),
		},
	}}), nil
}

func decodeQueryOIRs(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetScdPayload().GetQueryOperationalIntentReferencesOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), restapi.QueryOperationalIntentReferencesOperationID)
	}
	if req.GetAreaOfInterest() == nil {
		return nil, stacktrace.NewError("missing area of interest")
	}
	decoded := &queryOIRsPayload{Manager: dssmodels.Manager(req.GetManager())}
	decoded.AreaOfInterest.FromProto(req.GetAreaOfInterest())
	return decoded, nil
}

func executeQueryOperationalIntentReferences(ctx context.Context, repo repos.Repository, _ time.Time, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(*queryOIRsPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.QueryOperationalIntentReferencesOperationID)
	}

	// Perform search query on Store
	ops, err := repo.SearchOperationalIntents(ctx, payload.AreaOfInterest)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to query for OperationalIntents in repo")
	}

	// Create response for client
	response := &restapi.QueryOperationalIntentReferenceResponse{
		OperationalIntentReferences: make([]restapi.OperationalIntentReference, 0, len(ops)),
	}
	for _, op := range ops {
		p := op.ToRest()
		if op.Manager != payload.Manager {
			noOvnPhrase := restapi.EntityOVN(scdmodels.NoOvnPhrase)
			p.Ovn = &noOvnPhrase
		}
		response.OperationalIntentReferences = append(response.OperationalIntentReferences, *p)
	}

	return response, nil
}

// checkUpsertPermissionsAndReturnManager verifies that the client has the necessary permissions to upsert an Operational Intent with the requested state
// and constraint notifications.
func checkUpsertPermissionsAndReturnManager(authorizedManager *api.AuthorizationResult, requestedState scdmodels.OperationalIntentState, notifyForConstraints bool) (dssmodels.Manager, error) {
	if authorizedManager.ClientID == nil {
		return "", stacktrace.NewError("Missing manager")
	}
	hasCMSARole := auth.HasScope(authorizedManager.Scopes, restapi.UtmConformanceMonitoringSaScope)
	if requestedState.RequiresCMSA() && !hasCMSARole {
		return "", stacktrace.NewError("Missing `%s` Conformance Monitoring for Situational Awareness scope to transition to CMSA state: %s (see SCD0100)", restapi.UtmConformanceMonitoringSaScope, requestedState)
	}
	if notifyForConstraints && !auth.HasScope(authorizedManager.Scopes, restapi.UtmConstraintProcessingScope) {
		return "", stacktrace.NewError("Missing `%s` scope to request constraint notifications", restapi.UtmConstraintProcessingScope)
	}
	return dssmodels.Manager(*authorizedManager.ClientID), nil
}

// validateUpsertRequestAgainstPreviousOIR checks that the client requesting an OIR upsert has the necessary permissions and that the request is valid.
// On success, the version of the OIR is returned:
//   - upon initial creation (if no previous OIR exists), it is 0
//   - otherwise, it is the version of the previous OIR
func validateUpsertRequestAgainstPreviousOIR(
	requestingManager dssmodels.Manager,
	providedOVN scdmodels.OVN,
	previousOIR *scdmodels.OperationalIntent,
) error {

	if previousOIR != nil {
		if previousOIR.Manager != requestingManager {
			return stacktrace.NewErrorWithCode(dsserr.PermissionDenied,
				"OperationalIntent owned by %s, but %s attempted to modify", previousOIR.Manager, requestingManager)
		}
		if previousOIR.OVN != providedOVN {
			return stacktrace.NewErrorWithCode(dsserr.VersionMismatch,
				"Current version is %s but client specified version %s", previousOIR.OVN, providedOVN)
		}

		return nil
	}

	if providedOVN != "" {
		return stacktrace.NewErrorWithCode(dsserr.NotFound, "OperationalIntent does not exist and therefore is not version %s", providedOVN)
	}

	return nil
}

type validOIRParams struct {
	ID                   dssmodels.ID
	OVN                  scdmodels.OVN
	NewOVN               scdmodels.OVN
	State                scdmodels.OperationalIntentState
	Volume               dssmodels.CellsVolume4D
	SubscriptionID       dssmodels.ID
	USSBaseURL           string
	ImplicitSubscription struct {
		ID             dssmodels.ID
		BaseURL        string
		ForConstraints bool
	}
	Key map[scdmodels.OVN]bool
}

func (vp *validOIRParams) toProto() (*scdpb.OperationalIntentParams, error) {
	if vp == nil {
		return nil, stacktrace.NewError("missing OperationalIntent parameters")
	}
	id, err := vp.ID.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent ID")
	}
	state, err := vp.State.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent state %s", vp.ID)
	}
	pb := &scdpb.OperationalIntentParams{
		Id:         id,
		NewOvn:     vp.NewOVN.ToProto(),
		State:      state,
		Volume:     vp.Volume.ToProto(),
		UssBaseUrl: vp.USSBaseURL,
		Key:        scdmodels.OVNsToProto(slices.Collect(maps.Keys(vp.Key))),
	}
	if !vp.SubscriptionID.Empty() {
		if pb.SubscriptionId, err = vp.SubscriptionID.ToProto(); err != nil {
			return nil, stacktrace.Propagate(err, "invalid Subscription ID of OperationalIntent %s", vp.ID)
		}
	}
	if !vp.ImplicitSubscription.ID.Empty() {
		implicitID, err := vp.ImplicitSubscription.ID.ToProto()
		if err != nil {
			return nil, stacktrace.Propagate(err, "invalid implicit Subscription ID of OperationalIntent %s", vp.ID)
		}
		pb.ImplicitSubscription = &scdpb.OperationalIntentParams_ImplicitSubscription{
			Id:             implicitID,
			BaseUrl:        vp.ImplicitSubscription.BaseURL,
			ForConstraints: vp.ImplicitSubscription.ForConstraints,
		}
	}
	return pb, nil
}

func (vp *validOIRParams) fromProto(pb *scdpb.OperationalIntentParams) error {
	if pb == nil {
		return stacktrace.NewError("missing OperationalIntent parameters")
	}
	decoded := validOIRParams{USSBaseURL: pb.GetUssBaseUrl(), Key: map[scdmodels.OVN]bool{}}
	if err := decoded.ID.FromProto(pb.GetId()); err != nil {
		return stacktrace.Propagate(err, "invalid OperationalIntent ID")
	}
	if pb.GetVolume() == nil {
		return stacktrace.NewError("missing volume of OperationalIntent %s", decoded.ID)
	}
	decoded.Volume.FromProto(pb.GetVolume())
	if err := decoded.NewOVN.FromProto(pb.GetNewOvn()); err != nil {
		return err
	}
	if err := decoded.State.FromProto(pb.GetState()); err != nil {
		return err
	}
	if pb.GetSubscriptionId() != nil {
		if err := decoded.SubscriptionID.FromProto(pb.GetSubscriptionId()); err != nil {
			return stacktrace.Propagate(err, "invalid Subscription ID of OperationalIntent %s", decoded.ID)
		}
	}
	if implicit := pb.GetImplicitSubscription(); implicit != nil {
		if err := decoded.ImplicitSubscription.ID.FromProto(implicit.GetId()); err != nil {
			return stacktrace.Propagate(err, "invalid implicit Subscription ID of OperationalIntent %s", decoded.ID)
		}
		decoded.ImplicitSubscription.BaseURL = implicit.GetBaseUrl()
		decoded.ImplicitSubscription.ForConstraints = implicit.GetForConstraints()
	}
	key, err := scdmodels.OVNsFromProto(pb.GetKey())
	if err != nil {
		return err
	}
	for _, ovn := range key {
		decoded.Key[ovn] = true
	}

	*vp = decoded
	return nil
}

func (vp *validOIRParams) toOIR(manager dssmodels.Manager, attachedSub *scdmodels.Subscription, version scdmodels.VersionNumber, pastOVNs []scdmodels.OVN) *scdmodels.OperationalIntent {
	// For OIR's in the accepted state, we may not have a attachedSub available,
	// in such cases the attachedSub ID on scdmodels.OperationalIntent will be nil
	// and will be replaced with the 'NullV4UUID' when sent over to a client.
	var subID *dssmodels.ID
	if attachedSub != nil {
		// Note: do _not_ use vp.SubscriptionID here, as it may be empty
		subID = &attachedSub.ID
	}
	return &scdmodels.OperationalIntent{
		ID:       vp.ID,
		Manager:  manager,
		Version:  version,
		OVN:      vp.NewOVN, // non-empty only if the USS has requested an OVN
		PastOVNs: pastOVNs,

		CellsVolume4D:  vp.Volume,
		USSBaseURL:     vp.USSBaseURL,
		SubscriptionID: subID,
		State:          vp.State,
	}
}

// newImplicitSubscription builds a brand new implicit subscription based on the provided parameters.
func (v *validOIRParams) newImplicitSubscription(manager dssmodels.Manager) *scdmodels.Subscription {
	return &scdmodels.Subscription{
		ID:                          v.ImplicitSubscription.ID,
		Manager:                     manager,
		CellsVolume4D:               v.Volume,
		USSBaseURL:                  v.ImplicitSubscription.BaseURL,
		NotifyForOperationalIntents: true,
		NotifyForConstraints:        v.ImplicitSubscription.ForConstraints,
		ImplicitSubscription:        true,
	}
}

// oiMaxVertices is OiMaxVertices in ASTM F3548-21.
const oiMaxVertices = 10000

// validateAndReturnOIRUpsertParams checks that the parameters for an Operational Intent Reference upsert are valid.
// Note that this does NOT check for anything related to access controls: any error returned should be labeled
// as a dsserr.BadRequest.
func validateAndReturnOIRUpsertParams(
	now time.Time,
	entityid restapi.EntityID,
	ovn restapi.EntityOVN,
	params *restapi.PutOperationalIntentReferenceParameters,
	allowHTTPBaseUrls bool,
) (*validOIRParams, error) {

	valid := &validOIRParams{}
	var err error

	valid.ID, err = dssmodels.IDFromString(string(entityid))
	if err != nil {
		return nil, stacktrace.NewError("Invalid ID format: `%s`", entityid)
	}

	valid.USSBaseURL = string(params.UssBaseUrl)

	if params.SubscriptionId != nil {
		valid.SubscriptionID, err = dssmodels.IDFromOptionalString(string(*params.SubscriptionId))
		if err != nil {
			return nil, stacktrace.NewError("Invalid ID format for Subscription ID: `%s`", *params.SubscriptionId)
		}
	}

	if params.NewSubscription != nil {
		// The spec states that NewSubscription.UssBaseUrl is required and an empty value
		// makes no sense, so we will fail if an implicit subscription is requested but the base url is empty
		if params.NewSubscription.UssBaseUrl == "" {
			return nil, stacktrace.NewError("Missing required USS base url for new subscription (in parameters for implicit subscription)")
		}
		// If an implicit subscription is requested, the Subscription ID cannot be present.
		if params.SubscriptionId != nil {
			return nil, stacktrace.NewError("Cannot provide both a Subscription ID and request an implicit subscription")
		}
		valid.ImplicitSubscription.ID = dssmodels.ID(uuid.New().String())
		valid.ImplicitSubscription.BaseURL = string(params.NewSubscription.UssBaseUrl)
		// notify for constraints defaults to false if not specified
		if params.NewSubscription.NotifyForConstraints != nil {
			valid.ImplicitSubscription.ForConstraints = *params.NewSubscription.NotifyForConstraints
		}
	}

	if !allowHTTPBaseUrls {
		err = scdmodels.ValidateUSSBaseURL(string(params.UssBaseUrl))
		if err != nil {
			return nil, stacktrace.Propagate(err, "Failed to validate base URL")
		}

		if params.NewSubscription != nil {
			err := scdmodels.ValidateUSSBaseURL(valid.ImplicitSubscription.BaseURL)
			if err != nil {
				return nil, stacktrace.Propagate(err, "Failed to validate USS base URL for subscription (in parameters for implicit subscription)")
			}
		}
	}

	valid.State = scdmodels.OperationalIntentState(params.State)
	if !valid.State.IsValidInDSS() {
		return nil, stacktrace.NewError("Invalid OperationalIntent state: %s", params.State)
	}

	nbVertices := 0
	for _, extent := range params.Extents {
		if extent.Volume.OutlinePolygon != nil {
			nbVertices += len(extent.Volume.OutlinePolygon.Vertices)
		}
		if extent.Volume.OutlineCircle != nil {
			nbVertices++
		}
	}
	if nbVertices > oiMaxVertices {
		return nil, stacktrace.NewError("Too many vertices across extents (%d > %d)", nbVertices, oiMaxVertices)
	}

	// Start and end times, as well as lower and upper altitudes, are required for each volume
	// The end time may not be in the past.
	valid.Volume, err = scdmodels.UnionCellsVolume4DFromSCDRest(
		params.Extents,
		scdmodels.WithRequireCellsTimeBounds(),
		scdmodels.WithRequireCellsAltitudeBounds(),
		scdmodels.WithRequireCellsEndTimeAfter(now),
	)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Invalid extents")
	}

	valid.OVN = scdmodels.OVN(ovn)

	if params.RequestedOvnSuffix != nil {
		valid.NewOVN, err = scdmodels.NewOVNFromUUIDv7Suffix(now, valid.ID, string(*params.RequestedOvnSuffix))
		if err != nil {
			return nil, stacktrace.Propagate(err, "Invalid requested OVN suffix")
		}
	}

	// Check if a subscription is required for this request:
	// OIRs in an accepted state do not need a subscription.
	if valid.State.RequiresSubscription() &&
		valid.SubscriptionID.Empty() &&
		(params.NewSubscription == nil ||
			params.NewSubscription.UssBaseUrl == "") {
		return nil, stacktrace.NewError("Provided Operational Intent Reference state `%s` requires either a subscription ID or information to create an implicit subscription", valid.State)
	}

	// Construct a hash set of OVNs as the key
	valid.Key = map[scdmodels.OVN]bool{}
	if params.Key != nil && valid.State.RequiresKey() {
		for _, ovn := range *params.Key {
			valid.Key[scdmodels.OVN(ovn)] = true
		}
	}

	return valid, nil
}

type createOIRPayload struct {
	Manager dssmodels.Manager
	Params  *validOIRParams
}

func (p *createOIRPayload) OperationID() string {
	return restapi.CreateOperationalIntentReferenceOperationID
}

func (p *createOIRPayload) manager() dssmodels.Manager { return p.Manager }
func (p *createOIRPayload) params() *validOIRParams    { return p.Params }

type updateOIRPayload struct {
	Manager dssmodels.Manager
	Params  *validOIRParams
}

func (p *updateOIRPayload) OperationID() string {
	return restapi.UpdateOperationalIntentReferenceOperationID
}

func (p *updateOIRPayload) manager() dssmodels.Manager { return p.Manager }
func (p *updateOIRPayload) params() *validOIRParams    { return p.Params }

func encodeCreateOIR(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*createOIRPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.CreateOperationalIntentReferenceOperationID)
	}
	params, err := payload.Params.toProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to encode OperationalIntent parameters for operation %q", restapi.CreateOperationalIntentReferenceOperationID)
	}
	return ProposalPayload(&scdpb.Payload{Payload: &scdpb.Payload_CreateOperationalIntentReferenceOperation{
		CreateOperationalIntentReferenceOperation: &scdpb.CreateOperationalIntentReferenceOperation{
			Manager: payload.Manager.String(),
			Params:  params,
		},
	}}), nil
}

func decodeCreateOIR(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetScdPayload().GetCreateOperationalIntentReferenceOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), restapi.CreateOperationalIntentReferenceOperationID)
	}
	decoded := &createOIRPayload{Manager: dssmodels.Manager(req.GetManager()), Params: new(validOIRParams)}
	if err := decoded.Params.fromProto(req.GetParams()); err != nil {
		return nil, stacktrace.Propagate(err, "Failed to decode OperationalIntent parameters for operation %q", restapi.CreateOperationalIntentReferenceOperationID)
	}
	return decoded, nil
}

func encodeUpdateOIR(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*updateOIRPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.UpdateOperationalIntentReferenceOperationID)
	}
	params, err := payload.Params.toProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to encode OperationalIntent parameters for operation %q", restapi.UpdateOperationalIntentReferenceOperationID)
	}
	return ProposalPayload(&scdpb.Payload{Payload: &scdpb.Payload_UpdateOperationalIntentReferenceOperation{
		UpdateOperationalIntentReferenceOperation: &scdpb.UpdateOperationalIntentReferenceOperation{
			Manager: payload.Manager.String(),
			Ovn:     payload.Params.OVN.ToProto(),
			Params:  params,
		},
	}}), nil
}

func decodeUpdateOIR(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetScdPayload().GetUpdateOperationalIntentReferenceOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), restapi.UpdateOperationalIntentReferenceOperationID)
	}
	decoded := &updateOIRPayload{Manager: dssmodels.Manager(req.GetManager()), Params: new(validOIRParams)}
	if err := decoded.Params.fromProto(req.GetParams()); err != nil {
		return nil, stacktrace.Propagate(err, "Failed to decode OperationalIntent parameters for operation %q", restapi.UpdateOperationalIntentReferenceOperationID)
	}
	if err := decoded.Params.OVN.FromProto(req.GetOvn()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid OperationalIntent OVN for operation %q", restapi.UpdateOperationalIntentReferenceOperationID)
	}
	return decoded, nil
}

// oirPayload is implemented by createOIRPayload and updateOIRPayload
type oirPayload interface {
	dssstore.OperationRequest
	manager() dssmodels.Manager
	params() *validOIRParams
}

// NewCreateOIRPayload performs the request validation that can be done ahead of the transaction
// for an Operational Intent Reference creation request.
func NewCreateOIRPayload(entityid restapi.EntityID, params *restapi.PutOperationalIntentReferenceParameters, auth *api.AuthorizationResult, allowHTTPBaseUrls bool, now time.Time) (dssstore.OperationRequest, error) {
	manager, validParams, err := newOIRUpsert(entityid, "", params, auth, allowHTTPBaseUrls, now)
	if err != nil {
		return nil, err
	}
	return &createOIRPayload{Manager: manager, Params: validParams}, nil
}

// NewUpdateOIRPayload performs the request validation that can be done ahead of the transaction
// for an Operational Intent Reference update request.
func NewUpdateOIRPayload(entityid restapi.EntityID, ovn restapi.EntityOVN, params *restapi.PutOperationalIntentReferenceParameters, auth *api.AuthorizationResult, allowHTTPBaseUrls bool, now time.Time) (dssstore.OperationRequest, error) {
	manager, validParams, err := newOIRUpsert(entityid, ovn, params, auth, allowHTTPBaseUrls, now)
	if err != nil {
		return nil, err
	}
	return &updateOIRPayload{Manager: manager, Params: validParams}, nil
}

// newOIRUpsert performs the request validation that can be done ahead of the transaction.
func newOIRUpsert(entityid restapi.EntityID, ovn restapi.EntityOVN, params *restapi.PutOperationalIntentReferenceParameters, auth *api.AuthorizationResult, allowHTTPBaseUrls bool, now time.Time) (dssmodels.Manager, *validOIRParams, error) {
	validParams, err := validateAndReturnOIRUpsertParams(now, entityid, ovn, params, allowHTTPBaseUrls)
	if err != nil {
		return "", nil, stacktrace.PropagateWithCode(err, dsserr.BadRequest, "Failed to validate Operational Intent Reference upsert parameters")
	}

	manager, err := checkUpsertPermissionsAndReturnManager(auth, validParams.State, validParams.ImplicitSubscription.ForConstraints)
	if err != nil {
		return "", nil, stacktrace.PropagateWithCode(err, dsserr.PermissionDenied, "Caller is not allowed to upsert with the requested parameters")
	}

	return manager, validParams, nil
}

// validateKeyAndProvideConflictResponse ensures that the provided key contains all the necessary OVNs relevant for the area covered by the OperationalIntent.
// - If all required keys are provided, (nil, nil) will be returned.
// - If keys are missing, the conflict response will be returned (conflict, nil).
// - In case of any other error, (nil, error) will be returned.
func validateKeyAndProvideConflictResponse(
	ctx context.Context,
	r repos.Repository,
	requestingManager dssmodels.Manager,
	params *validOIRParams,
	attachedSubscription *scdmodels.Subscription,
) (*restapi.AirspaceConflictResponse, error) {

	// Identify OperationalIntents missing from the key
	var missingOps []*scdmodels.OperationalIntent
	relevantOps, err := r.SearchOperationalIntents(ctx, params.Volume)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to SearchOperations")
	}
	for _, relevantOp := range relevantOps {
		_, ok := params.Key[relevantOp.OVN]
		// Note: The OIR being mutated does not need to be specified in the key:
		if !ok && relevantOp.RequiresKey() && relevantOp.ID != params.ID {
			missingOps = append(missingOps, relevantOp)
		}
	}

	// Identify Constraints missing from the key
	var missingConstraints []*scdmodels.Constraint
	if attachedSubscription != nil && attachedSubscription.NotifyForConstraints {
		constraints, err := r.SearchConstraints(ctx, params.Volume)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Unable to SearchConstraints")
		}
		for _, relevantConstraint := range constraints {
			if _, ok := params.Key[relevantConstraint.OVN]; !ok {
				missingConstraints = append(missingConstraints, relevantConstraint)
			}
		}
	}

	// If the client is missing some OVNs, provide the pointers to the
	// information they need
	if len(missingOps) > 0 || len(missingConstraints) > 0 {
		msg := "Current OVNs not provided for one or more OperationalIntents or Constraints"
		responseConflict := &restapi.AirspaceConflictResponse{Message: &msg}

		if len(missingOps) > 0 {
			responseConflict.MissingOperationalIntents = new([]restapi.OperationalIntentReference)
			for _, missingOp := range missingOps {
				p := missingOp.ToRest()
				// We scrub the OVNs of entities not owned by the requesting manager to make sure
				// they have really contacted the managing USS
				if missingOp.Manager != requestingManager {
					noOvnPhrase := restapi.EntityOVN(scdmodels.NoOvnPhrase)
					p.Ovn = &noOvnPhrase
				}
				*responseConflict.MissingOperationalIntents = append(*responseConflict.MissingOperationalIntents, *p)
			}
		}

		if len(missingConstraints) > 0 {
			responseConflict.MissingConstraints = new([]restapi.ConstraintReference)
			for _, missingConstraint := range missingConstraints {
				c := missingConstraint.ToRest()
				// We scrub the OVNs of entities not owned by the requesting manager to make sure
				// they have really contacted the managing USS
				if missingConstraint.Manager != requestingManager {
					noOvnPhrase := restapi.EntityOVN(scdmodels.NoOvnPhrase)
					c.Ovn = &noOvnPhrase
				}
				*responseConflict.MissingConstraints = append(*responseConflict.MissingConstraints, *c)
			}
		}

		return responseConflict, nil
	}

	return nil, nil
}

// ensureSubscriptionCoversOIR ensures that the subscription covers the requested geo-temporal extent, extending it if both possible and required,
// or failing otherwise.
// After this method returns successfully, the subscription will cover the requested geo-temporal extent.
// If the subscription was modified, true will be returned, otherwise false will be returned.
// A call to UpdateSubscription is required to persist the changes to the subscription.
func ensureSubscriptionCoversOIR(sub *scdmodels.Subscription, params *validOIRParams) (bool, error) {
	updateSub := false
	if sub.StartTime != nil && sub.StartTime.After(*params.Volume.StartTime) {
		if sub.ImplicitSubscription {
			sub.StartTime = params.Volume.StartTime
			updateSub = true
		} else {
			return false, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Subscription does not begin until after the OperationalIntent starts")
		}
	}
	if sub.EndTime != nil && sub.EndTime.Before(*params.Volume.EndTime) {
		if sub.ImplicitSubscription {
			sub.EndTime = params.Volume.EndTime
			updateSub = true
		} else {
			return false, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Subscription ends before the OperationalIntent ends")
		}
	}
	if !sub.Cells.Contains(params.Volume.Cells) {
		if sub.ImplicitSubscription {
			sub.Cells = s2.CellUnionFromUnion(sub.Cells, params.Volume.Cells)
			geo.Levelify(&sub.Cells)
			updateSub = true
		} else {
			return false, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Subscription does not cover entire spatial area of the OperationalIntent")
		}
	}

	return updateSub, nil
}

// resolveSubscription determines the subscription that will end up being attached to the OIR.
// it does not persist any changes to the store.
// It returns:
// - the subscription to attach (can be nil)
// - whether that subscription was created or modified
// - whether the previous subscription is implicit, being replaced, and should be removed
func resolveSubscription(
	ctx context.Context,
	repo repos.Repository,
	previousSub *scdmodels.Subscription,
	manager dssmodels.Manager,
	validParams *validOIRParams,
) (attachedSub *scdmodels.Subscription, upsertAttachedSub bool, removePreviousImplicitSubscription bool, err error) {
	// Determine if the previous subscription is being replaced and if it will need to be cleaned up
	previousSubIsBeingReplaced := previousSub != nil && validParams.SubscriptionID != previousSub.ID
	if previousSubIsBeingReplaced {
		removePreviousImplicitSubscription, err = SubscriptionIsImplicitAndOnlyAttachedToOIR(ctx, repo, validParams.ID, previousSub)
		if err != nil {
			return nil, false, false, stacktrace.Propagate(err, "Could not determine if previous Subscription can be removed")
		}
	}

	// attachedSub is the subscription that will end up being attached to the OIR
	// it defaults to the previous subscription (which may be nil), and may be updated if required by the parameters
	attachedSub = previousSub
	if validParams.SubscriptionID.Empty() {
		// No subscription ID was provided:
		// check if an implicit subscription should be created, otherwise do nothing
		if !validParams.ImplicitSubscription.ID.Empty() {
			// Parameters for a new implicit subscription have been passed: we will create
			// a new implicit subscription even if another subscription was attached to this OIR before,
			// regardless of whether it was an implicit subscription or not.
			attachedSub = validParams.newImplicitSubscription(manager)
			upsertAttachedSub = true
		} else {
			// If no subscription ID is provided and no implicit subscription is requested,
			// the OIR should have no attached subscription
			attachedSub = nil
		}
	} else {
		// Attempt to rely on the specified subscription
		// If it is different from the previous subscription, we need to fetch it from the store
		// in order to ensure it correctly covers the OIR.
		// We do the check below in order to avoid re-fetching the subscription if it has not changed
		if attachedSub == nil || previousSubIsBeingReplaced {
			attachedSub, err = repo.GetSubscription(ctx, validParams.SubscriptionID)
			if err != nil {
				return nil, false, false, stacktrace.Propagate(err, "Unable to get requested Subscription from store")
			}
			if attachedSub == nil {
				return nil, false, false, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Specified Subscription %s does not exist", validParams.SubscriptionID)
			}
		}

		// We need to confirm that it is owned by the calling manager
		if attachedSub.Manager != manager {
			return nil, false, false, stacktrace.Propagate(
				// We do a bit of wrapping gymnastics because the root error message will be sent in the response,
				// and we don't want to include the effective manager in there.
				stacktrace.NewErrorWithCode(
					dsserr.PermissionDenied, "Specificed Subscription is owned by different client"),
				// The propagation message will end in the logs and help with debugging.
				"Subscription %s owned by %s, but %s attempted to use it for an OperationalIntent",
				validParams.SubscriptionID,
				attachedSub.Manager,
				manager,
			)
		}

		// We need to ensure the subscription covers the OIR's geo-temporal extent
		upsertAttachedSub, err = ensureSubscriptionCoversOIR(attachedSub, validParams)
		if err != nil {
			return nil, false, false, stacktrace.Propagate(err, "Failed to ensure subscription covers OIR")
		}
	}

	return attachedSub, upsertAttachedSub, removePreviousImplicitSubscription, nil
}

// PutOperationalIntentReferenceResult is the result of an Operational Intent Reference put operation.
// Exactly one of Response or Conflict is set: Conflict is set when the upsert failed because of missing OVNs,
// and Response is set on success.
type PutOperationalIntentReferenceResult struct {
	Response *restapi.ChangeOperationalIntentReferenceResponse
	Conflict *restapi.AirspaceConflictResponse
}

// executePutOperationalIntentReference inserts or updates an Operational Intent.
// If the ovn argument is empty (""), it will attempt to create a new Operational Intent.
func executePutOperationalIntentReference(ctx context.Context, repo repos.Repository, _ time.Time, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(oirPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, restapi.CreateOperationalIntentReferenceOperationID)
	}
	validParams := payload.params()
	manager := payload.manager()

	// Get existing OperationalIntent, if any
	old, err := repo.GetOperationalIntent(ctx, validParams.ID)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Could not get OperationalIntent from repo")
	}

	// Lock subscriptions based on the cell and subscriptions we're going to use
	// to reduce the number of retries under concurrent load.
	// See issue #1002 for details.
	var subscriptionIds = make([]dssmodels.ID, 0)

	if old != nil && old.SubscriptionID != nil {
		subscriptionIds = append(subscriptionIds, *old.SubscriptionID)
	}

	if !validParams.SubscriptionID.Empty() {
		subscriptionIds = append(subscriptionIds, validParams.SubscriptionID)
	}

	err = repo.LockSubscriptionsOnCells(ctx, validParams.Volume.Cells, subscriptionIds, validParams.Volume.StartTime, validParams.Volume.EndTime)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Unable to acquire lock")
	}

	// Validate the request against the previous OIR
	if err := validateUpsertRequestAgainstPreviousOIR(manager, validParams.OVN, old); err != nil {
		return nil, stacktrace.PropagateWithCode(err, stacktrace.GetCode(err), "Request validation failed")
	}

	var (
		version         = scdmodels.VersionNumber(1)
		pastOVNs        = make([]scdmodels.OVN, 0)
		previousSub     *scdmodels.Subscription
		ussAvailability = scdmodels.UssAvailabilityStateUnknown
	)
	if old != nil {
		ussAvailability = old.UssAvailability
		version = old.Version + 1
		pastOVNs = append(old.PastOVNs, validParams.OVN)
		if slices.Contains(pastOVNs, validParams.NewOVN) {
			return nil, stacktrace.NewErrorWithCode(dsserr.BadRequest, "Requested OVN %s was already used by OperationalIntent %s", validParams.NewOVN, validParams.ID)
		}

		// Fetch the previous OIR's subscription if it exists
		if old.SubscriptionID != nil {
			previousSub, err = repo.GetSubscription(ctx, *old.SubscriptionID)
			if err != nil {
				return nil, stacktrace.Propagate(err, "Unable to get OperationalIntent's Subscription from repo")
			}
		}
	} else {
		ussa, err := repo.GetUssAvailability(ctx, manager)
		if err != nil && !errors.Is(err, repos.ErrNotFound) {
			return nil, stacktrace.Propagate(err, "Could not get USS availability from repo")
		}
		if ussa != nil {
			ussAvailability = ussa.Availability
		}
	}

	if ussAvailability == scdmodels.UssAvailabilityStateDown &&
		(validParams.State == scdmodels.OperationalIntentStateAccepted ||
			validParams.State == scdmodels.OperationalIntentStateActivated) {
		return nil, stacktrace.NewErrorWithCode(dsserr.PreconditionFailed,
			"USS %s may not transition OperationalIntent %s to %s while marked as Down in the DSS", manager, validParams.ID, validParams.State)
	}

	attachedSub, upsertAttachedSub, removePreviousImplicitSubscription, err := resolveSubscription(ctx, repo, previousSub, manager, validParams)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to resolve Subscription")
	}

	if validParams.State.RequiresKey() {
		responseConflict, err := validateKeyAndProvideConflictResponse(ctx, repo, manager, validParams, attachedSub)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Failed to validate key")
		}
		if responseConflict != nil {
			return &PutOperationalIntentReferenceResult{Conflict: responseConflict}, nil
		}
	}

	// Upsert the attached subscription after making sure that no conflicts exist
	if upsertAttachedSub {
		attachedSub, err = repo.UpsertSubscription(ctx, attachedSub)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Failed to upsert Subscription attached to OperationalIntent")
		}
	}

	// Construct the new OperationalIntent
	op := validParams.toOIR(manager, attachedSub, version, pastOVNs)

	// Upsert the OperationalIntent
	op, err = repo.UpsertOperationalIntent(ctx, op)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to upsert OperationalIntent in repo")
	}

	// Check if the previously attached subscription should be removed
	if removePreviousImplicitSubscription {
		err = repo.DeleteSubscription(ctx, previousSub.ID)
		if err != nil {
			return nil, stacktrace.Propagate(err, "Unable to delete previous implicit Subscription")
		}
	}

	var notifyCellsVol4D dssmodels.CellsVolume4D
	if old == nil {
		notifyCellsVol4D = validParams.Volume
	} else {
		notifyCellsVol4D = dssmodels.UnionCellsVolumes4D(validParams.Volume, old.CellsVolume4D)
	}

	// Notify relevant Subscriptions
	subsToNotify, err := repo.IncrementNotificationIndicesForOperationalIntents(ctx, notifyCellsVol4D)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Failed to notify relevant Subscriptions")
	}

	// Return response to client
	return &PutOperationalIntentReferenceResult{
		Response: &restapi.ChangeOperationalIntentReferenceResponse{
			OperationalIntentReference: *op.ToRest(),
			Subscribers:                makeSubscribersToNotify(subsToNotify),
		},
	}, nil
}
