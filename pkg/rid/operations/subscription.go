package operations

import (
	"context"

	"github.com/golang/geo/s2"
	ridv2 "github.com/interuss/dss/pkg/api/ridv2"
	dsserr "github.com/interuss/dss/pkg/errors"
	dssmodels "github.com/interuss/dss/pkg/models"
	"github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/pb/ridpb"
	ridmodels "github.com/interuss/dss/pkg/rid/models"
	"github.com/interuss/dss/pkg/rid/repos"
	dssstore "github.com/interuss/dss/pkg/store"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
)

// Defined in requirement DSS0030.
const maxSubscriptionsPerArea = 10

type insertSubscriptionPayload struct {
	Subscription *ridmodels.Subscription
}

func (p *insertSubscriptionPayload) OperationID() string { return ridv2.CreateSubscriptionOperationID }

type updateSubscriptionPayload struct {
	Subscription *ridmodels.Subscription
}

func (p *updateSubscriptionPayload) OperationID() string { return ridv2.UpdateSubscriptionOperationID }

// SubscriptionResult bundles the affected Subscription with the relevant ISAs.
type SubscriptionResult struct {
	Subscription *ridmodels.Subscription
	ISAs         []*ridmodels.IdentificationServiceArea
}

// NewInsertSubscriptionPayload performs the request validation that can be done ahead of the
// transaction for a Subscription creation request.
func NewInsertSubscriptionPayload(id dssmodels.ID, owner dssmodels.Owner, url string, writer string, extents dssmodels.CellsVolume4D, allowHTTPBaseUrls bool) (dssstore.OperationRequest, error) {
	sub, err := newSubscription(id, owner, url, writer, nil, extents, allowHTTPBaseUrls)
	if err != nil {
		return nil, err
	}
	return &insertSubscriptionPayload{Subscription: sub}, nil
}

// NewUpdateSubscriptionPayload performs the request validation that can be done ahead of the
// transaction for a Subscription update request.
func NewUpdateSubscriptionPayload(id dssmodels.ID, owner dssmodels.Owner, url string, writer string, version *dssmodels.Version, extents dssmodels.CellsVolume4D, allowHTTPBaseUrls bool) (dssstore.OperationRequest, error) {
	sub, err := newSubscription(id, owner, url, writer, version, extents, allowHTTPBaseUrls)
	if err != nil {
		return nil, err
	}
	return &updateSubscriptionPayload{Subscription: sub}, nil
}

// newSubscription performs the request validation that can be done ahead of the transaction.
func newSubscription(id dssmodels.ID, owner dssmodels.Owner, url string, writer string, version *dssmodels.Version, extents dssmodels.CellsVolume4D, allowHTTPBaseUrls bool) (*ridmodels.Subscription, error) {
	if !allowHTTPBaseUrls {
		if err := ridmodels.ValidateURL(url); err != nil {
			return nil, stacktrace.PropagateWithCode(err, dsserr.BadRequest, "Failed to validate Subscription URL")
		}
	}
	return &ridmodels.Subscription{
		ID:            id,
		Owner:         owner,
		URL:           url,
		Writer:        writer,
		Version:       version,
		CellsVolume4D: extents,
	}, nil
}

type deleteSubscriptionPayload struct {
	ID      dssmodels.ID
	Owner   dssmodels.Owner
	Version *dssmodels.Version
}

func (p *deleteSubscriptionPayload) OperationID() string { return ridv2.DeleteSubscriptionOperationID }

// NewDeleteSubscriptionPayload performs the request validation that can be done ahead of the
// transaction for a Subscription deletion request.
func NewDeleteSubscriptionPayload(id dssmodels.ID, owner dssmodels.Owner, version *dssmodels.Version) dssstore.OperationRequest {
	return &deleteSubscriptionPayload{ID: id, Owner: owner, Version: version}
}

func init() {
	Registry[ridv2.DeleteSubscriptionOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeDeleteSubscription,
		DecodePayload: decodeDeleteSubscription,
		Execute:       executeDeleteSubscription,
	}
	Registry[ridv2.CreateSubscriptionOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeInsertSubscription,
		DecodePayload: decodeInsertSubscription,
		Execute:       executeCreateSubscription,
	}
	Registry[ridv2.UpdateSubscriptionOperationID] = dssstore.OperationHandler[repos.Repository]{
		EncodePayload: encodeUpdateSubscription,
		DecodePayload: decodeUpdateSubscription,
		Execute:       executeUpdateSubscription,
	}
}

func encodeDeleteSubscription(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*deleteSubscriptionPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, ridv2.DeleteSubscriptionOperationID)
	}
	id, err := payload.ID.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription ID")
	}
	return ProposalPayload(&ridpb.Payload{Payload: &ridpb.Payload_DeleteSubscriptionOperation{
		DeleteSubscriptionOperation: &ridpb.DeleteSubscriptionOperation{
			Id:      id,
			Owner:   payload.Owner.String(),
			Version: payload.Version.ToProto(),
		},
	}}), nil
}

func decodeDeleteSubscription(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetRidPayload().GetDeleteSubscriptionOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), ridv2.DeleteSubscriptionOperationID)
	}
	var id dssmodels.ID
	if err := id.FromProto(req.GetId()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription ID")
	}
	version := new(dssmodels.Version)
	if err := version.FromProto(req.GetVersion()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription version")
	}
	return &deleteSubscriptionPayload{ID: id, Owner: dssmodels.Owner(req.GetOwner()), Version: version}, nil
}

func encodeInsertSubscription(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*insertSubscriptionPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, ridv2.CreateSubscriptionOperationID)
	}
	sub, err := payload.Subscription.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription")
	}
	return ProposalPayload(&ridpb.Payload{Payload: &ridpb.Payload_CreateSubscriptionOperation{
		CreateSubscriptionOperation: &ridpb.CreateSubscriptionOperation{Subscription: sub},
	}}), nil
}

func decodeInsertSubscription(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetRidPayload().GetCreateSubscriptionOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), ridv2.CreateSubscriptionOperationID)
	}
	sub := new(ridmodels.Subscription)
	if err := sub.FromProto(req.GetSubscription()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription")
	}
	return &insertSubscriptionPayload{Subscription: sub}, nil
}

func encodeUpdateSubscription(request dssstore.OperationRequest) (*raftpb.Payload, error) {
	payload, ok := request.(*updateSubscriptionPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, ridv2.UpdateSubscriptionOperationID)
	}
	sub, err := payload.Subscription.ToProto()
	if err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription")
	}
	return ProposalPayload(&ridpb.Payload{Payload: &ridpb.Payload_UpdateSubscriptionOperation{
		UpdateSubscriptionOperation: &ridpb.UpdateSubscriptionOperation{
			Subscription: sub,
			Version:      payload.Subscription.Version.ToProto(),
		},
	}}), nil
}

func decodeUpdateSubscription(payload *raftpb.Payload) (dssstore.OperationRequest, error) {
	req := payload.GetRidPayload().GetUpdateSubscriptionOperation()
	if req == nil {
		return nil, stacktrace.NewError("unexpected payload %T for operation %q", payload.GetPayload(), ridv2.UpdateSubscriptionOperationID)
	}
	sub := new(ridmodels.Subscription)
	if err := sub.FromProto(req.GetSubscription()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription")
	}
	sub.Version = new(dssmodels.Version)
	if err := sub.Version.FromProto(req.GetVersion()); err != nil {
		return nil, stacktrace.Propagate(err, "invalid Subscription version")
	}
	return &updateSubscriptionPayload{Subscription: sub}, nil
}

func executeDeleteSubscription(ctx context.Context, repo repos.Repository, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(*deleteSubscriptionPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, ridv2.DeleteSubscriptionOperationID)
	}

	old, err := repo.GetSubscription(ctx, payload.ID)
	switch {
	case err != nil:
		return nil, stacktrace.Propagate(err, "Error getting Subscription from repo")
	case old == nil:
		return nil, stacktrace.NewErrorWithCode(dsserr.NotFound, "Subscription %s not found", payload.ID.String())
	case !payload.Version.Matches(old.Version):
		return nil, stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.VersionMismatch, "Subscription version %s is not current", payload.Version),
			"Subscription currently at version %s but client specified %s", old.Version, payload.Version)
	case old.Owner != payload.Owner:
		return nil, stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Subscription is owned by different client"),
			"Subscription owned by %s, but %s attempted to delete", old.Owner, payload.Owner)
	}

	ret, err := repo.DeleteSubscription(ctx, old)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error deleting Subscription from repo")
	}
	return ret, nil
}

func executeCreateSubscription(ctx context.Context, repo repos.Repository, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(*insertSubscriptionPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, ridv2.CreateSubscriptionOperationID)
	}
	sub := payload.Subscription

	// Validate and perhaps correct StartTime and EndTime.
	if err := sub.AdjustTimeRange(timestamp.MustFromContext(ctx), nil); err != nil {
		return nil, stacktrace.Propagate(err, "Error adjusting time range")
	}

	old, err := repo.GetSubscription(ctx, sub.ID)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error getting Subscription from repo")
	}
	if old != nil {
		return nil, stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "Subscription %s already exists", sub.ID.String())
	}

	if err := checkSubscriptionCount(ctx, repo, sub); err != nil {
		return nil, err
	}

	ret, err := repo.InsertSubscription(ctx, sub)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error inserting Subscription into repo")
	}

	now := timestamp.MustFromContext(ctx)
	isas, err := repo.SearchISAs(ctx, ret.Cells, &now, nil)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error searching ISAs")
	}

	return &SubscriptionResult{Subscription: ret, ISAs: isas}, nil
}

func executeUpdateSubscription(ctx context.Context, repo repos.Repository, request dssstore.OperationRequest) (any, error) {
	payload, ok := request.(*updateSubscriptionPayload)
	if !ok {
		return nil, stacktrace.NewError("unexpected request type %T for operation %q", request, ridv2.UpdateSubscriptionOperationID)
	}
	sub := payload.Subscription

	old, err := repo.GetSubscription(ctx, sub.ID)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error getting Subscription from repo")
	}

	// Validate and perhaps correct StartTime and EndTime.
	if err := sub.AdjustTimeRange(timestamp.MustFromContext(ctx), old); err != nil {
		return nil, stacktrace.Propagate(err, "Error adjusting time range")
	}

	switch {
	case old == nil:
		return nil, stacktrace.NewErrorWithCode(dsserr.NotFound, "Subscription %s not found", sub.ID.String())
	case !sub.Version.Matches(old.Version):
		return nil, stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.VersionMismatch, "Subscription version %s is not current", sub.Version),
			"Subscription currently at version %s but client specified %s", old.Version, sub.Version)
	case old.Owner != sub.Owner:
		return nil, stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.PermissionDenied, "Subscription is owned by different client"),
			"Subscription owned by %s, but %s attempted to modify", old.Owner, sub.Owner)
	}

	if err := checkSubscriptionCountOnUpdate(ctx, repo, old, sub); err != nil {
		return nil, err
	}

	ret, err := repo.UpdateSubscription(ctx, sub)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error updating Subscription in repo")
	}

	now := timestamp.MustFromContext(ctx)
	isas, err := repo.SearchISAs(ctx, ret.Cells, &now, nil)
	if err != nil {
		return nil, stacktrace.Propagate(err, "Error searching ISAs")
	}

	return &SubscriptionResult{Subscription: ret, ISAs: isas}, nil
}

// checkSubscriptionCountOnUpdate checks capacity only for cells newly occupied by an updated subscription.
func checkSubscriptionCountOnUpdate(ctx context.Context, repo repos.Repository, old, sub *ridmodels.Subscription) error {
	now := timestamp.MustFromContext(ctx)
	if sub.EndTime == nil || sub.EndTime.Before(now) {
		return nil
	}

	if old.EndTime == nil || old.EndTime.Before(now) {
		return checkSubscriptionCount(ctx, repo, sub)
	}

	oldCells := make(map[s2.CellID]struct{}, len(old.Cells))
	for _, cell := range old.Cells {
		oldCells[cell] = struct{}{}
	}

	addedCells := make(s2.CellUnion, 0, len(sub.Cells))
	for _, cell := range sub.Cells {
		if _, alreadyCounted := oldCells[cell]; !alreadyCounted {
			addedCells = append(addedCells, cell)
		}
	}
	if len(addedCells) == 0 {
		return nil
	}

	updated := *sub
	updated.Cells = addedCells
	return checkSubscriptionCount(ctx, repo, &updated)
}

// checkSubscriptionCount checks if the owner already has too many Subscriptions in the area covered by sub.
func checkSubscriptionCount(ctx context.Context, repo repos.Repository, sub *ridmodels.Subscription) error {
	count, err := repo.MaxSubscriptionCountInCellsByOwner(ctx, sub.Cells, sub.Owner)
	if err != nil {
		return stacktrace.Propagate(err, "Failed to fetch subscription count, rejecting request")
	}
	if count >= maxSubscriptionsPerArea {
		return stacktrace.Propagate(
			stacktrace.NewErrorWithCode(dsserr.Exhausted, "Too many existing subscriptions in this area already"),
			"%s had %d subscriptions in the area", sub.Owner, count)
	}
	return nil
}
