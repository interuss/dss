package consensus

import (
	"cmp"
	"time"
	"uuid"

	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"github.com/interuss/stacktrace"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// snapshot wraps the application snapshot with the membership state that the raft library does not track itself,
// so that a node catching up via a snapshot fully recovers it, including which IDs must never be reused.
type snapshot struct {
	// Members maps the ID of every member of the group to its membership properties.
	Members membership.Members
	// Removed maps the ID of every node permanently removed from the group to its membership properties when it was removed.
	Removed membership.Members
	// AppSnapshot holds the application snapshot.
	AppSnapshot *proposalpb.Snapshot
	// AppliedProposals maps the ID of the proposals applied within dedupWindow of NewestProposal to their timestamp.
	AppliedProposals map[string]time.Time
	NewestProposal   time.Time
	// DedupWindow is the deduplication window of the group.
	DedupWindow time.Duration
	// DedupFloor is the timestamp before which proposals are refused whatever DedupWindow.
	DedupFloor time.Time
}

// encodeSnapshot encodes the application snapshot with the given membership state, applied proposals and deduplication
// settings into snapshot data.
func encodeSnapshot(members, removed membership.Members, appliedProposals map[string]time.Time, dedupWindow time.Duration, dedupFloor time.Time, getAppSnapshot func() (*proposalpb.Snapshot, error)) ([]byte, error) {
	env, err := getAppSnapshot()
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to get application snapshot")
	}
	if env.GetAppSnapshot() == nil {
		return nil, stacktrace.NewError("missing application snapshot")
	}

	env.Members = members.ToProto()
	env.Removed = removed.ToProto()
	env.AppliedProposals = make([]*proposalpb.AppliedProposal, 0, len(appliedProposals))
	for id, ts := range appliedProposals {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, stacktrace.Propagate(err, "invalid applied proposal ID %q", id)
		}
		env.AppliedProposals = append(env.AppliedProposals, &proposalpb.AppliedProposal{Id: u[:], Timestamp: ts.UnixNano()})
	}
	env.DedupWindow = durationpb.New(dedupWindow)
	env.DedupFloor = timestamppb.New(dedupFloor)

	data, err := proto.Marshal(env)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to encode snapshot")
	}
	return data, nil
}

// decodeSnapshot decodes the snapshot data produced by encodeSnapshot.
func decodeSnapshot(data []byte) (snapshot, error) {
	var env proposalpb.Snapshot
	if err := proto.Unmarshal(data, &env); err != nil {
		return snapshot{}, stacktrace.Propagate(err, "failed to decode snapshot")
	}
	if env.GetAppSnapshot() == nil {
		return snapshot{}, stacktrace.NewError("missing application snapshot")
	}
	snap := snapshot{
		Members:     membership.MembersFromProto(env.GetMembers()),
		Removed:     membership.MembersFromProto(env.GetRemoved()),
		AppSnapshot: &env,
		DedupWindow: cmp.Or(env.GetDedupWindow().AsDuration(), defaultDedupWindow),
		DedupFloor:  env.GetDedupFloor().AsTime(),
	}
	snap.AppliedProposals = make(map[string]time.Time, len(env.GetAppliedProposals()))
	for _, p := range env.GetAppliedProposals() {
		if len(p.GetId()) != len(uuid.UUID{}) {
			return snapshot{}, stacktrace.NewError("invalid applied proposal ID length %d", len(p.GetId()))
		}
		ts := time.Unix(0, p.GetTimestamp()).UTC()
		snap.AppliedProposals[uuid.UUID(p.GetId()).String()] = ts
		if ts.After(snap.NewestProposal) {
			snap.NewestProposal = ts
		}
	}
	return snap, nil
}
