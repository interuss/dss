package membership

import (
	"fmt"
	"testing"

	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/stacktrace"
	"github.com/stretchr/testify/require"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
)

func TestValidateConfChange(t *testing.T) {
	voters := []uint64{1, 2, 3, 4}
	removed := Members{5: {URL: "http://node5:9011"}}
	add := func(id uint64) *raftpb.ConfChangeSingle {
		return &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeAddNode.Enum(), NodeId: new(id)}
	}
	addLearner := func(id uint64) *raftpb.ConfChangeSingle {
		return &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeAddLearnerNode.Enum(), NodeId: new(id)}
	}
	remove := func(id uint64) *raftpb.ConfChangeSingle {
		return &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeRemoveNode.Enum(), NodeId: new(id)}
	}

	node6 := "http://node6:9011"

	tests := []struct {
		name        string
		change      *raftpb.ConfChangeSingle
		url         string
		autoPromote bool
		replaces    uint64
		voters      []uint64
		learners    []uint64
		wantErr     bool
		wantCode    stacktrace.ErrorCode
	}{
		{name: "add new node", change: add(6), url: node6, voters: voters},
		{name: "add invalid ID", change: add(raft.None), url: node6, voters: voters, wantErr: true},
		{name: "add removed ID", change: add(5), url: "http://node5:9011", voters: voters, wantErr: true},
		{name: "add existing member", change: add(2), url: "http://node2:9011", voters: voters, wantErr: true},
		{name: "add node whose ID collides with a member", change: add(2), url: node6, voters: voters, wantErr: true},
		{name: "add node whose ID collides with a removed node", change: add(5), url: node6, voters: voters, wantErr: true},
		{name: "add without URL", change: add(6), voters: voters, wantErr: true},
		{name: "add with URL without port", change: add(6), url: "http://node6", voters: voters, wantErr: true},
		{name: "add with the URL of a member", change: add(6), url: "http://node2:9011", voters: voters, wantErr: true, wantCode: dsserr.AlreadyExists},
		{name: "add with another scheme than the members", change: add(6), url: "https://node6:9011", voters: voters, wantErr: true},
		{name: "add with the URL of a removed node", change: add(6), url: "http://node5:9011", voters: voters},
		{name: "remove member", change: remove(4), voters: voters},
		{name: "remove removed ID", change: remove(5), voters: voters, wantErr: true},
		{name: "remove non member", change: remove(6), voters: voters, wantErr: true},
		{name: "remove below minimum voters", change: remove(3), voters: []uint64{1, 2, 3}, wantErr: true},
		{name: "remove voter below minimum voters with learners", change: remove(3), voters: []uint64{1, 2, 3}, learners: []uint64{6}, wantErr: true},
		{name: "remove learner", change: remove(6), voters: []uint64{1, 2, 3}, learners: []uint64{6}},
		{name: "add learner", change: addLearner(6), url: node6, voters: voters},
		{name: "promote learner", change: add(6), voters: voters, learners: []uint64{6}},
		{name: "promote voter", change: add(2), voters: voters},
		{name: "promote non member", change: add(6), voters: voters, wantErr: true},
		{name: "demote voter", change: addLearner(4), voters: voters},
		{name: "demote learner", change: addLearner(6), voters: voters, learners: []uint64{6}},
		{name: "demote non member", change: addLearner(6), voters: voters, wantErr: true},
		{name: "demote below minimum voters", change: addLearner(3), voters: []uint64{1, 2, 3}, learners: []uint64{6}, wantErr: true},
		{name: "add learner with auto promote", change: addLearner(6), url: node6, autoPromote: true, voters: voters},
		{name: "add voter with auto promote", change: add(6), url: node6, autoPromote: true, voters: voters, wantErr: true},
		{name: "add replacing the member at the URL", change: add(6), url: "http://node2:9011", replaces: 2, voters: []uint64{1, 2, 3}},
		{name: "add learner replacing the member at the URL", change: addLearner(6), url: "http://node2:9011", autoPromote: true, replaces: 2, voters: []uint64{1, 2, 3}},
		{name: "add replacing a member at another URL", change: add(6), url: node6, replaces: 2, voters: voters, wantErr: true},
		{name: "add replacing a non member", change: add(6), url: node6, replaces: 7, voters: voters, wantErr: true},
		{name: "add replacing a removed node", change: add(6), url: "http://node5:9011", replaces: 5, voters: voters, wantErr: true},
		{name: "promote replacing a member", change: add(6), replaces: 2, voters: voters, learners: []uint64{6}, wantErr: true},
		{name: "remove replacing a member", change: remove(4), replaces: 2, voters: voters, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			members := Members{}
			for _, id := range tt.voters {
				members[id] = Member{URL: fmt.Sprintf("http://node%d:9011", id)}
			}
			for _, id := range tt.learners {
				members[id] = Member{URL: fmt.Sprintf("http://node%d:9011", id), Learner: true}
			}
			m := &Membership{members: members, removed: removed}
			err := m.ValidateConfChange(tt.change, tt.url, tt.autoPromote, tt.replaces)
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			wantCode := dsserr.BadRequest
			if tt.wantCode != 0 {
				wantCode = tt.wantCode
			}
			require.Equal(t, wantCode, stacktrace.GetCode(err))
		})
	}
}
