package consensus

import (
	"time"
	"uuid"

	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/stacktrace"
	"google.golang.org/protobuf/proto"
)

const dedupWindow = 6 * time.Minute

// dedupPruneInterval is how much newestProposal must advance between two prunings of the applied proposals.
const dedupPruneInterval = time.Second

// snapshot wraps the application snapshot with the membership state that the raft library does not track itself,
// so that a node catching up via a snapshot fully recovers it, including which IDs must never be reused.
type snapshot struct {
	// Members maps the ID of every member of the group to its membership properties.
	Members memberMap
	// Removed maps the ID of every node permanently removed from the group to its membership properties when it was removed.
	Removed memberMap
	// AppSnapshot holds the application snapshot.
	AppSnapshot *proposalpb.Snapshot
	// AppliedProposals maps the ID of the proposals applied within dedupWindow of NewestProposal to their timestamp.
	AppliedProposals map[string]time.Time
	NewestProposal   time.Time
}

// encodeSnapshot encodes the application snapshot with the given membership state and applied proposals into snapshot data.
func encodeSnapshot(members, removed memberMap, appliedProposals map[string]time.Time, getAppSnapshot func() (*proposalpb.Snapshot, error)) ([]byte, error) {
	env, err := getAppSnapshot()
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to get application snapshot")
	}
	if env.GetAppSnapshot() == nil {
		return nil, stacktrace.NewError("missing application snapshot")
	}

	env.Members = members.toProto()
	env.Removed = removed.toProto()
	env.AppliedProposals = make([]*proposalpb.AppliedProposal, 0, len(appliedProposals))
	for id, ts := range appliedProposals {
		u, err := uuid.Parse(id)
		if err != nil {
			return nil, stacktrace.Propagate(err, "invalid applied proposal ID %q", id)
		}
		env.AppliedProposals = append(env.AppliedProposals, &proposalpb.AppliedProposal{Id: u[:], Timestamp: ts.UnixNano()})
	}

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
	snap := snapshot{AppSnapshot: &env}
	snap.Members.fromProto(env.GetMembers())
	snap.Removed.fromProto(env.GetRemoved())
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
