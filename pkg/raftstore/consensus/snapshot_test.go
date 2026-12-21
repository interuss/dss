package consensus

import (
	"errors"
	"testing"
	"time"

	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	ridsnapshotpb "github.com/interuss/dss/pkg/pb/ridpb/snapshotpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/proto"
)

func ridAppSnapshot() *proposalpb.Snapshot {
	return &proposalpb.Snapshot{AppSnapshot: &proposalpb.Snapshot_RidSnapshot{RidSnapshot: &ridsnapshotpb.Snapshot{
		Isas: map[string]*ridsnapshotpb.ISA{"00000000-0000-4000-8000-000000000001": {Url: "https://uss.example.com/isa"}},
	}}}
}

func TestSnapshotRoundTrip(t *testing.T) {
	tests := []struct {
		name    string
		members membership.Members
		removed membership.Members
	}{
		{
			name:    "members and removed",
			members: membership.Members{1: {URL: "https://node1:9011"}, 2: {URL: "https://node2:9011"}},
			removed: membership.Members{3: {URL: "https://node3:9011"}},
		},
		{
			name:    "no removed",
			members: membership.Members{1: {URL: "https://node1:9011"}},
			removed: membership.Members{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := encodeSnapshot(tt.members, tt.removed, nil, Parameters{DedupWindow: defaultDedupWindow}, time.Time{}, func() (*proposalpb.Snapshot, error) { return ridAppSnapshot(), nil })
			require.NoError(t, err)
			got, err := decodeSnapshot(data)
			require.NoError(t, err)

			require.Equal(t, tt.members, got.Members)
			require.Equal(t, tt.removed, got.Removed)
			require.True(t, proto.Equal(ridAppSnapshot().GetRidSnapshot(), got.AppSnapshot.GetRidSnapshot()))
		})
	}
}

func TestSnapshotAppliedProposals(t *testing.T) {
	older := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	newest := older.Add(30 * time.Second)
	applied := map[string]time.Time{
		"00000000-0000-4000-8000-000000000001": older,
		"00000000-0000-4000-8000-000000000002": newest,
	}

	data, err := encodeSnapshot(membership.Members{1: {URL: "https://node1:9011"}}, membership.Members{}, applied, Parameters{DedupWindow: 10 * time.Minute}, older, func() (*proposalpb.Snapshot, error) { return ridAppSnapshot(), nil })
	require.NoError(t, err)
	got, err := decodeSnapshot(data)
	require.NoError(t, err)

	require.Equal(t, applied, got.AppliedProposals)
	require.Equal(t, newest, got.NewestProposal)
	require.Equal(t, Parameters{DedupWindow: 10 * time.Minute}, got.Parameters)
	require.Equal(t, older, got.DedupFloor)
}

func TestSnapshotDefaultParameters(t *testing.T) {
	data, err := proto.Marshal(ridAppSnapshot())
	require.NoError(t, err)
	got, err := decodeSnapshot(data)
	require.NoError(t, err)

	require.Equal(t, Parameters{DedupWindow: defaultDedupWindow}, got.Parameters)
}

func TestEncodeSnapshotErrors(t *testing.T) {
	members := membership.Members{1: {URL: "https://node1:9011"}}

	_, err := encodeSnapshot(members, membership.Members{}, nil, Parameters{DedupWindow: defaultDedupWindow}, time.Time{}, func() (*proposalpb.Snapshot, error) {
		return nil, errors.New("snapshot failed")
	})
	require.Error(t, err)

	_, err = encodeSnapshot(members, membership.Members{}, nil, Parameters{DedupWindow: defaultDedupWindow}, time.Time{}, func() (*proposalpb.Snapshot, error) {
		// No AppSnapshot
		return &proposalpb.Snapshot{}, nil
	})
	require.Error(t, err)

	_, err = encodeSnapshot(members, membership.Members{}, map[string]time.Time{"invalid": time.Now()}, Parameters{DedupWindow: defaultDedupWindow}, time.Time{}, func() (*proposalpb.Snapshot, error) { return ridAppSnapshot(), nil })
	require.Error(t, err)
}

func TestDecodeSnapshotErrors(t *testing.T) {
	_, err := decodeSnapshot([]byte("invalid data"))
	require.Error(t, err)

	data, err := proto.Marshal(&proposalpb.Snapshot{Members: map[uint64]*proposalpb.Member{1: {PeerUrl: "https://node1:9011"}}})
	require.NoError(t, err)
	_, err = decodeSnapshot(data)
	require.Error(t, err)

	env := ridAppSnapshot()
	env.AppliedProposals = []*proposalpb.AppliedProposal{{Id: []byte("too short"), Timestamp: 1}}
	data, err = proto.Marshal(env)
	require.NoError(t, err)
	_, err = decodeSnapshot(data)
	require.Error(t, err)
}
