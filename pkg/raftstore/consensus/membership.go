package consensus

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

// Membership describes a Raft group.
type Membership struct {
	// ClusterID identifies the group within the cluster. It is identical on all the members of the group.
	ClusterID uint64
	// LeaderID is the ID in Nodes of the leader of the group, 0 if it is unknown.
	LeaderID uint64
	// Nodes maps the ID of every node that is or was a member of the group to the node.
	// A node's state tells whether it is a member or was removed.
	// Removed IDs can never be reused.
	Nodes map[uint64]node.Info
}

// member describes a member of the group.
type member struct {
	URL     string
	Learner bool
}

// memberMap maps the ID of members of the group to their membership properties.
type memberMap map[uint64]member

func (m memberMap) toProto() map[uint64]*proposalpb.Member {
	result := make(map[uint64]*proposalpb.Member, len(m))
	for id, mem := range m {
		result[id] = &proposalpb.Member{PeerUrl: mem.URL, Learner: mem.Learner}
	}
	return result
}

func (m *memberMap) fromProto(pb map[uint64]*proposalpb.Member) {
	result := make(memberMap, len(pb))
	for id, mem := range pb {
		result[id] = member{URL: mem.GetPeerUrl(), Learner: mem.GetLearner()}
	}
	*m = result
}

// minVoters is the minimum number of voters a Raft group must keep.
// Below it, the group can no longer tolerate the loss of a single node without losing its quorum.
const minVoters = 3

type membership struct {
	sync.RWMutex

	// nodeID is the ID of this node, which is never added as a peer of the transport.
	nodeID uint64
	// transport is kept in sync with the members of the group.
	transport *transport.Transport

	// members maps the ID of every member of the group to its description.
	members memberMap
	// removed maps the ID of every node removed from the group to its description when it was removed.
	// Removed IDs can never be reused.
	removed memberMap
}

func (m *membership) isIDRemoved(id uint64) bool {
	m.RLock()
	defer m.RUnlock()
	_, ok := m.removed[id]
	return ok
}

func (m *membership) member(id uint64) (member, bool) {
	m.RLock()
	defer m.RUnlock()
	mem, ok := m.members[id]
	return mem, ok
}

func (m *membership) nodes() map[uint64]node.Info {
	m.RLock()
	defer m.RUnlock()

	nodes := make(map[uint64]node.Info, len(m.members)+len(m.removed))
	for id, mem := range m.members {
		nodes[id] = node.Info{ID: id, URL: mem.URL, State: node.Member, Learner: mem.Learner}
	}
	for id, mem := range m.removed {
		nodes[id] = node.Info{ID: id, URL: mem.URL, State: node.Removed}
	}
	return nodes
}

func (m *membership) clone() (members, removed memberMap) {
	m.RLock()
	defer m.RUnlock()
	return maps.Clone(m.members), maps.Clone(m.removed)
}

// addNode records nodeID as a member described by mem and adds it as a peer of the transport.
func (m *membership) addNode(nodeID uint64, mem member) {
	m.Lock()
	m.members[nodeID] = mem
	m.Unlock()

	if nodeID != m.nodeID {
		m.transport.AddPeer(nodeID, mem.URL)
	}
}

// setLearner sets whether member nodeID is a learner or a voter.
func (m *membership) setLearner(nodeID uint64, learner bool) {
	m.Lock()
	defer m.Unlock()
	mem := m.members[nodeID]
	mem.Learner = learner
	m.members[nodeID] = mem
}

// removeNode moves nodeID from the members to the removed nodes, which retires its ID, and removes it from the peers
// of the transport.
func (m *membership) removeNode(nodeID uint64) {
	m.Lock()
	m.removed[nodeID] = m.members[nodeID]
	delete(m.members, nodeID)
	m.Unlock()

	if nodeID != m.nodeID {
		m.transport.RemovePeer(nodeID)
	}
}

// restore replaces the members and the removed nodes and updates the transport peers accordingly.
func (m *membership) restore(members map[uint64]member, removed map[uint64]member) error {
	for id := range removed {
		if _, ok := members[id]; ok {
			return stacktrace.NewError("removed ID %d is still present in the members map", id)
		}
	}
	if members == nil {
		members = map[uint64]member{}
	}
	if removed == nil {
		removed = map[uint64]member{}
	}

	m.Lock()
	m.members = members
	m.removed = removed
	m.Unlock()

	// It is safe to do this outside the lock because the transport methods as well as addNode and removeNode
	// are only called by the consumer goroutine. So all transport updates happen one at a time. The lock only protects
	// the readers on other goroutine (isIDRemoved, validateConfChange etc.) who never call the transport methods.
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

// validateConfChange checks that applying change keeps the membership valid.
// A change adding an existing member promotes or demotes it, as in raft. A change adding a new ID adds it, at nodeURL.
// NB: This method must remain deterministic as it is called by every node when the change is applied.
// It uses members and not the ConfState, which can be more recent than the members after restoring
// a snapshot received from the leader (see updateSnapshotConfState).
// A rejected change is reported as a dsserr.BadRequest error, or a dsserr.AlreadyExists error if the URL of the node
// is already used by a member.
func (m *membership) validateConfChange(change *raftpb.ConfChangeSingle, nodeURL string) error {
	m.RLock()
	defer m.RUnlock()

	if change.GetNodeId() == raft.None {
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node ID %d is invalid", change.GetNodeId())
	}

	if _, ok := m.removed[change.GetNodeId()]; ok {
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node ID %d was removed from the group and cannot be reused", change.GetNodeId())
	}

	voters := 0
	for _, peer := range m.members {
		if !peer.Learner {
			voters++
		}
	}

	existing, isMember := m.members[change.GetNodeId()]
	switch change.GetType() {
	case raftpb.ConfChangeAddNode, raftpb.ConfChangeAddLearnerNode:
		learner := change.GetType() == raftpb.ConfChangeAddLearnerNode
		if isMember && nodeURL != existing.URL && nodeURL != "" {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "the ID %d of the node at %q is already used by member %q: restart the node with an empty data directory to generate a new ID", change.GetNodeId(), nodeURL, existing.URL)
		}
		if isMember && nodeURL != "" {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node %d is already a member of the group", change.GetNodeId())
		}
		if isMember && learner && !existing.Learner && voters-1 < minVoters {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "demoting node %d would leave %d voters, below the minimum of %d", change.GetNodeId(), voters-1, minVoters)
		}
		if isMember {
			// A promotion or demotion, which is a no-op if the member already has the role.
			return nil
		}
		return validateAddition(m.members, change.GetNodeId(), nodeURL)

	case raftpb.ConfChangeRemoveNode:
		if !isMember {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node %d is not a member of the group", change.GetNodeId())
		}
		if !existing.Learner && voters-1 < minVoters {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "removing node %d would leave %d voters, below the minimum of %d", change.GetNodeId(), voters-1, minVoters)
		}

	default:
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "unsupported config change type %s", change.GetType())
	}

	return nil
}

// validateAddition checks a change adding the new node nodeID at nodeURL to members.
func validateAddition(members memberMap, nodeID uint64, nodeURL string) error {
	if nodeURL == "" {
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "node %d is not a member of the group", nodeID)
	}
	urls, err := types.NewURLs([]string{nodeURL})
	if err != nil {
		return stacktrace.NewErrorWithCode(dsserr.BadRequest, "invalid URL %q for node %d: %v", nodeURL, nodeID, err)
	}
	for id, other := range members {
		if other.URL == nodeURL {
			return stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "the URL %q of node %d is already used by member %d", nodeURL, nodeID, id)
		}
		if otherURL, err := url.Parse(other.URL); err != nil || otherURL.Scheme != urls[0].Scheme {
			return stacktrace.NewErrorWithCode(dsserr.BadRequest, "the URL %q of node %d does not use the scheme of member %d at %q: nodes with and without --raft_insecure cannot be in the same group", nodeURL, nodeID, id, other.URL)
		}
	}
	return nil
}
