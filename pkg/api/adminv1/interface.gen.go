// This file is auto-generated; do not change as any changes will be overwritten
package adminv1

import (
	"context"
	"github.com/interuss/dss/pkg/api"
)

var (
	GetThisRaftNodeSecurity           = []api.AuthorizationOption{}
	CreateRaftGroupSecurity           = []api.AuthorizationOption{}
	GetRaftGroupSecurity              = []api.AuthorizationOption{}
	CreateRaftGroupMemberSecurity     = []api.AuthorizationOption{}
	DeleteRaftGroupMemberSecurity     = []api.AuthorizationOption{}
	PutRaftGroupMemberLearnerSecurity = []api.AuthorizationOption{}
	GetRaftGroupParametersSecurity    = []api.AuthorizationOption{}
	PutRaftGroupParametersSecurity    = []api.AuthorizationOption{}
	GetEvictionStateSecurity          = []api.AuthorizationOption{}
	PutEvictionConfigSecurity         = []api.AuthorizationOption{}
	PutEvictionDisabledSecurity       = []api.AuthorizationOption{}
	CreateEvictionRunSecurity         = []api.AuthorizationOption{}
)

type GetThisRaftNodeRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const GetThisRaftNodeOperationID = "adminv1.GetThisRaftNode"

func (request *GetThisRaftNodeRequest) OperationID() string { return GetThisRaftNodeOperationID }

type GetThisRaftNodeResponseSet struct {
	// This DSS node is successfully described.
	Response200 *RaftNode

	// This DSS node has no Raft group with this name, e.g. `scd` when it runs without `--enable_scd`.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type CreateRaftGroupRequest struct {
	// The data contained in the body of this request, if it parsed correctly
	Body *CreateRaftGroupParameters

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const CreateRaftGroupOperationID = "adminv1.CreateRaftGroup"

func (request *CreateRaftGroupRequest) OperationID() string { return CreateRaftGroupOperationID }

type CreateRaftGroupResponseSet struct {
	// The Raft group was created. It is returned with its initial members.
	Response200 *RaftGroup

	// The request was not properly formed.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name, e.g. `scd` when it runs without `--enable_scd`.
	Response404 *ErrorResponse

	// This DSS node or a listed node cannot be an initial member of a new Raft group with this name.
	Response409 *ErrorResponse

	// A listed node cannot be reached at its URL.
	Response503 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type GetRaftGroupRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const GetRaftGroupOperationID = "adminv1.GetRaftGroup"

func (request *GetRaftGroupRequest) OperationID() string { return GetRaftGroupOperationID }

type GetRaftGroupResponseSet struct {
	// Raft group information was retrieved successfully.
	Response200 *RaftGroup

	// This DSS node has no Raft group with this name, e.g., `scd` when running without `--enable_scd`, or while still waiting to create or join one.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type CreateRaftGroupMemberRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The data contained in the body of this request, if it parsed correctly
	Body *CreateRaftGroupMemberParameters

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const CreateRaftGroupMemberOperationID = "adminv1.CreateRaftGroupMember"

func (request *CreateRaftGroupMemberRequest) OperationID() string {
	return CreateRaftGroupMemberOperationID
}

type CreateRaftGroupMemberResponseSet struct {
	// The node was added. It is returned as a member of the Raft group.
	Response200 *RaftNode

	// The request was not properly formed, `auto_promote` is set without `learner`, or adding the node would lead to an invalid membership.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name, e.g. `scd` when it runs without `--enable_scd`.
	Response404 *ErrorResponse

	// The node at this URL is not waiting or does not run this Raft group in this cluster, or the URL is already used by another member of the group.
	Response409 *ErrorResponse

	// The DSS node serving this request is not a member of the Raft group.
	Response412 *ErrorResponse

	// The node cannot be reached at this URL.
	Response503 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type DeleteRaftGroupMemberRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// ID of the node in the Raft group.
	NodeId string

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const DeleteRaftGroupMemberOperationID = "adminv1.DeleteRaftGroupMember"

func (request *DeleteRaftGroupMemberRequest) OperationID() string {
	return DeleteRaftGroupMemberOperationID
}

type DeleteRaftGroupMemberResponseSet struct {
	// The node was removed.
	Response204 *api.EmptyResponseBody

	// The node ID is invalid, or removing the node would lead to an invalid membership.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name, e.g. `scd` when it runs without `--enable_scd`.
	Response404 *ErrorResponse

	// The DSS node serving this request is not a member of the Raft group.
	Response412 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type PutRaftGroupMemberLearnerRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// ID of the node in the Raft group.
	NodeId string

	// The data contained in the body of this request, if it parsed correctly
	Body *RaftNodeLearner

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const PutRaftGroupMemberLearnerOperationID = "adminv1.PutRaftGroupMemberLearner"

func (request *PutRaftGroupMemberLearnerRequest) OperationID() string {
	return PutRaftGroupMemberLearnerOperationID
}

type PutRaftGroupMemberLearnerResponseSet struct {
	// The node has the requested role, whether it was promoted, demoted or already had it.
	Response204 *api.EmptyResponseBody

	// The request was not properly formed, the node ID is invalid, or the change would lead to an invalid membership, e.g. the node is not a member.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name, e.g. `scd` when it runs without `--enable_scd`.
	Response404 *ErrorResponse

	// The DSS node serving this request is not a member of the Raft group.
	Response412 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type GetRaftGroupParametersRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const GetRaftGroupParametersOperationID = "adminv1.GetRaftGroupParameters"

func (request *GetRaftGroupParametersRequest) OperationID() string {
	return GetRaftGroupParametersOperationID
}

type GetRaftGroupParametersResponseSet struct {
	// The parameters were retrieved successfully.
	Response200 *RaftGroupParameters

	// This DSS node has no Raft group with this name, e.g., `scd` when running without `--enable_scd`, or while still waiting to create or join one.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type PutRaftGroupParametersRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The data contained in the body of this request, if it parsed correctly
	Body *RaftGroupParameters

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const PutRaftGroupParametersOperationID = "adminv1.PutRaftGroupParameters"

func (request *PutRaftGroupParametersRequest) OperationID() string {
	return PutRaftGroupParametersOperationID
}

type PutRaftGroupParametersResponseSet struct {
	// The parameters were replaced.
	Response204 *api.EmptyResponseBody

	// The request was not properly formed, e.g. an invalid or non-positive duration.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name, e.g. `scd` when it runs without `--enable_scd`.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type GetEvictionStateRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const GetEvictionStateOperationID = "adminv1.GetEvictionState"

func (request *GetEvictionStateRequest) OperationID() string { return GetEvictionStateOperationID }

type GetEvictionStateResponseSet struct {
	// The eviction state was retrieved successfully.
	Response200 *EvictionState

	// This DSS node has no Raft group with this name or the group does not support eviction.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type PutEvictionConfigRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The data contained in the body of this request, if it parsed correctly
	Body *EvictionConfig

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const PutEvictionConfigOperationID = "adminv1.PutEvictionConfig"

func (request *PutEvictionConfigRequest) OperationID() string { return PutEvictionConfigOperationID }

type PutEvictionConfigResponseSet struct {
	// The eviction settings were replaced. They are returned as stored.
	Response200 *EvictionConfig

	// The request was not properly formed, e.g. an invalid duration, a non-positive interval or TTL or a negative limit.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name or the group does not support eviction.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type PutEvictionDisabledRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The data contained in the body of this request, if it parsed correctly
	Body *EvictionDisabled

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const PutEvictionDisabledOperationID = "adminv1.PutEvictionDisabled"

func (request *PutEvictionDisabledRequest) OperationID() string {
	return PutEvictionDisabledOperationID
}

type PutEvictionDisabledResponseSet struct {
	// The scheduled cleanup jobs were disabled or enabled.
	Response204 *api.EmptyResponseBody

	// The request was not properly formed.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name or the group does not support eviction.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type CreateEvictionRunRequest struct {
	// Name of the Raft group.
	GroupName RaftGroupName

	// The data contained in the body of this request, if it parsed correctly
	Body *EvictionRunParameters

	// The error encountered when attempting to parse the body of this request
	BodyParseError error

	// The result of attempting to authorize this request
	Auth api.AuthorizationResult
}

const CreateEvictionRunOperationID = "adminv1.CreateEvictionRun"

func (request *CreateEvictionRunRequest) OperationID() string { return CreateEvictionRunOperationID }

type CreateEvictionRunResponseSet struct {
	// The cleanup job was run.
	Response200 *EvictionRunResult

	// The request was not properly formed, e.g. an invalid duration, a non-positive TTL or a negative limit.
	Response400 *ErrorResponse

	// This DSS node has no Raft group with this name or the group does not support eviction.
	Response404 *ErrorResponse

	// Auto-generated internal server error response
	Response500 *api.InternalServerErrorBody
}

type Implementation interface {
	// Describe this DSS node in a Raft group
	// ---
	// Representation of this node within the specified group. It is available for every group that the node runs, including while the node waits to create or join it.
	GetThisRaftNode(ctx context.Context, req *GetThisRaftNodeRequest) GetThisRaftNodeResponseSet

	// Create a new Raft group with this DSS node and the listed nodes as its initial members
	// ---
	// This DSS node and the listed nodes must be waiting, i.e. not members of a group with this name yet. Other nodes can then be added to the group one at a time. The request returns once the new group has a leader, which requires a quorum of the initial members to be reachable.
	CreateRaftGroup(ctx context.Context, req *CreateRaftGroupRequest) CreateRaftGroupResponseSet

	// Retrieve the specified Raft group, as known by this DSS node
	GetRaftGroup(ctx context.Context, req *GetRaftGroupRequest) GetRaftGroupResponseSet

	// Add a node to a Raft group, as a voter or a learner
	// ---
	// The request must be sent to a member of the group, and the node to add is another DSS node, which must be running and waiting: this member reads the ID of the node from the node itself, then adds it. A node started with an empty data directory waits to be added. The request returns once the change is adopted by the group.
	CreateRaftGroupMember(ctx context.Context, req *CreateRaftGroupMemberRequest) CreateRaftGroupMemberResponseSet

	// Remove a node from a Raft group
	// ---
	// The ID of the removed node is retired permanently: it can never be added again to the group. A voter cannot be removed if the group would be left with fewer than 3 voters. The request returns once the change is adopted by the group.
	DeleteRaftGroupMember(ctx context.Context, req *DeleteRaftGroupMemberRequest) DeleteRaftGroupMemberResponseSet

	// Promote a learner to voter, or demote a voter to learner
	// ---
	// A voter cannot be demoted if the group would be left with fewer than 3 voters. The request returns once the change is adopted by the group, or right away if the node already has the requested role.
	PutRaftGroupMemberLearner(ctx context.Context, req *PutRaftGroupMemberLearnerRequest) PutRaftGroupMemberLearnerResponseSet

	// Retrieve the parameters of a Raft group, as known by this DSS node
	GetRaftGroupParameters(ctx context.Context, req *GetRaftGroupParametersRequest) GetRaftGroupParametersResponseSet

	// Replace the parameters of a Raft group
	// ---
	// The parameters replace the previous ones as a whole and are shared by all the nodes of the group. The request returns once the change is adopted by the group.
	PutRaftGroupParameters(ctx context.Context, req *PutRaftGroupParametersRequest) PutRaftGroupParametersResponseSet

	// Retrieve the eviction settings of a Raft group and the last run of its cleanup jobs
	GetEvictionState(ctx context.Context, req *GetEvictionStateRequest) GetEvictionStateResponseSet

	// Replace the eviction settings of a Raft group
	// ---
	// The settings replace the previous ones as a whole. The request returns once the change is adopted by the group.
	PutEvictionConfig(ctx context.Context, req *PutEvictionConfigRequest) PutEvictionConfigResponseSet

	// Disable or enable the scheduled cleanup jobs of a Raft group
	// ---
	// The eviction settings are kept. The request returns once the change is adopted by the group.
	PutEvictionDisabled(ctx context.Context, req *PutEvictionDisabledRequest) PutEvictionDisabledResponseSet

	// Run a cleanup job on a Raft group
	// ---
	// The job deletes the expired entities of every entity type of the group, according to the parameters given or to the eviction settings.
	CreateEvictionRun(ctx context.Context, req *CreateEvictionRunRequest) CreateEvictionRunResponseSet
}
