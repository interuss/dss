package consensus

import (
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"github.com/interuss/stacktrace"
	"google.golang.org/protobuf/proto"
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
}

// encodeSnapshot encodes the application snapshot with the given membership state into snapshot data.
func encodeSnapshot(members, removed membership.Members, getAppSnapshot func() (*proposalpb.Snapshot, error)) ([]byte, error) {
	env, err := getAppSnapshot()
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to get application snapshot")
	}
	if env.GetAppSnapshot() == nil {
		return nil, stacktrace.NewError("missing application snapshot")
	}

	env.Members = members.ToProto()
	env.Removed = removed.ToProto()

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
	return snapshot{
		Members:     membership.MembersFromProto(env.GetMembers()),
		Removed:     membership.MembersFromProto(env.GetRemoved()),
		AppSnapshot: &env,
	}, nil
}
