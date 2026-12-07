package membership

import (
	"maps"
	"net/url"
	"sync"

	dsserr "github.com/interuss/dss/pkg/errors"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/stacktrace"
	"go.etcd.io/etcd/client/pkg/v3/types"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
)

// Member describes a member of the group.
// It is passed as the context of the config changes adding a node.
type Member struct {
	URL string
}

// Members maps the ID of members of the group to their membership properties.
type Members map[uint64]Member

func (m Members) ToProto() map[uint64]*proposalpb.Member {
	result := make(map[uint64]*proposalpb.Member, len(m))
	for id, mem := range m {
		result[id] = &proposalpb.Member{PeerUrl: mem.URL}
	}
	return result
}

func MembersFromProto(pb map[uint64]*proposalpb.Member) Members {
	result := make(Members, len(pb))
	for id, mem := range pb {
		result[id] = Member{URL: mem.GetPeerUrl()}
	}
	return result
}

// minVoters is the minimum number of voters a Raft group must keep.
// Below it, the group can no longer tolerate the loss of a single node without losing its quorum.
const minVoters = 3

// Membership tracks the members of the group and the nodes removed from it. It is safe for concurrent use.
type Membership struct {
	mu sync.RWMutex

	// nodeID is the ID of this node, which is never added as a peer of the transport.
	nodeID uint64
	// transport is kept in sync with the members of the group.
	transport *transport.Transport

	// members maps the ID of every member of the group to its description.
	members Members
	// removed maps the ID of every node removed from the group to its description when it was removed.
	// Removed IDs can never be reused.
	removed Members
}

// New returns an empty membership of the group of node nodeID, which keeps the peers of t in sync with the members.
func New(nodeID uint64, t *transport.Transport) *Membership {
	return &Membership{
		nodeID:    nodeID,
		transport: t,
		members:   Members{},
		removed:   Members{},
	}
}

func (m *Membership) IsMember(id uint64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.members[id]
	return ok
}

func (m *Membership) IsIDRemoved(id uint64) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.removed[id]
	return ok
}

func (m *Membership) Nodes() map[uint64]node.Info {
	m.mu.RLock()
	defer m.mu.RUnlock()

	nodes := make(map[uint64]node.Info, len(m.members)+len(m.removed))
	for id, mem := range m.members {
		nodes[id] = node.Info{ID: id, URL: mem.URL, State: node.Member}
	}
	for id, mem := range m.removed {
		nodes[id] = node.Info{ID: id, URL: mem.URL, State: node.Removed}
	}
	return nodes
}

func (m *Membership) Clone() (members, removed Members) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return maps.Clone(m.members), maps.Clone(m.removed)
}

// AddNode records nodeID as a member described by mem and adds it as a peer of the transport.
func (m *Membership) AddNode(nodeID uint64, mem Member) {
	m.mu.Lock()
	m.members[nodeID] = mem
	m.mu.Unlock()

	if nodeID != m.nodeID {
		m.transport.AddPeer(nodeID, mem.URL)
	}
}

// RemoveNode moves nodeID from the members to the removed nodes, which retires its ID, and removes it from the peers
// of the transport.
func (m *Membership) RemoveNode(nodeID uint64) {
	m.mu.Lock()
	m.removed[nodeID] = m.members[nodeID]
	delete(m.members, nodeID)
	m.mu.Unlock()

	if nodeID != m.nodeID {
		m.transport.RemovePeer(nodeID)
	}
}

// Restore replaces the members and the removed nodes and updates the transport peers accordingly.
func (m *Membership) Restore(members Members, removed Members) error {
	for id := range removed {
		if _, ok := members[id]; ok {
			return stacktrace.NewError("removed ID %d is still present in the members map", id)
		}
	}
	if members == nil {
		members = Members{}
	}
	if removed == nil {
		removed = Members{}
	}

	m.mu.Lock()
	m.members = members
	m.removed = removed
	m.mu.Unlock()

	// It is safe to do this outside the lock because the transport methods as well as AddNode and RemoveNode
	// are only called by the consumer goroutine. So all transport updates happen one at a time. The lock only protects
	// the readers on other goroutine (IsIDRemoved, ValidateConfChange etc.) who never call the transport methods.
	for id := range removed {
		m.transport.RemovePeer(id)
	}
	for id, mem := range members {
		if id != m.nodeID && mem.URL != "" {
			m.transport.AddPeer(id, mem.URL)
		}
	}
	return nil
}

// ValidateConfChange checks that applying change keeps the membership valid.
// When adding a node, mem describes it.
// NB: This method must remain deterministic as it is called by every node when the change is applied.
// It uses members and not the ConfState, which can be more recent than the members after restoring
// a snapshot received from the leader (see updateSnapshotConfState).
// A rejected change is reported as a dsserr.BadRequest error, or a dsserr.AlreadyExists error if the URL of the node
// is already used by a member.
func (m *Membership) ValidateConfChange(change *raftpb.ConfChangeSingle, mem Member) error {
	m.mu.RLock()
	defer m.mu.RUnlock()

	if change.GetNodeId() == raft.None {
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node ID %d is invalid", change.GetNodeId())
	}

	if _, ok := m.removed[change.GetNodeId()]; ok {
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node ID %d was removed from the group and cannot be reused", change.GetNodeId())
	}

	existing, isMember := m.members[change.GetNodeId()]
	switch change.GetType() {
	case raftpb.ConfChangeAddNode:
		if isMember && existing.URL != mem.URL {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "the ID %d of the node at %q is already used by member %q: restart the node with an empty data directory to generate a new ID", change.GetNodeId(), mem.URL, existing.URL)
		}
		if isMember {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node %d is already a member of the group", change.GetNodeId())
		}
		urls, err := types.NewURLs([]string{mem.URL})
		if err != nil {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "invalid URL %q for node %d: %v", mem.URL, change.GetNodeId(), err)
		}
		for id, other := range m.members {
			if other.URL == mem.URL {
				return stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "the URL %q of node %d is already used by member %d", mem.URL, change.GetNodeId(), id)
			}
			if otherURL, err := url.Parse(other.URL); err != nil || otherURL.Scheme != urls[0].Scheme {
				return stacktrace.NewErrorWithCode(dsserr.BadRequest, "the URL %q of node %d does not use the scheme of member %d at %q: nodes with and without --raft_insecure cannot be in the same group", mem.URL, change.GetNodeId(), id, other.URL)
			}
		}

	case raftpb.ConfChangeRemoveNode:
		if !isMember {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node %d is not a member of the group", change.GetNodeId())
		}
		if len(m.members)-1 < minVoters {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "removing node %d would leave %d voters, below the minimum of %d", change.GetNodeId(), len(m.members)-1, minVoters)
		}

	default:
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "unsupported config change type %s", change.GetType())
	}

	return nil
}
