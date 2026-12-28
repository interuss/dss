# raftstore

`pkg/raftstore` contains the Raft based store implementation. It lets a service replicate its state across a cluster of DSS nodes using [etcd's `raft`](https://pkg.go.dev/go.etcd.io/raft/v3) library for consensus.

## Key assumptions

- **Single Raft group:** Each service (aux, rid, scd) is backed by exactly one Raft group (one [`Consensus`](consensus/consensus.go) instance). There is no sharding or partitioning of data across multiple groups for now.
- **Single listener:** The Raft groups of a DSS node share one `rafthttp` listener ([transport/listener.go](transport/listener.go)), on the port of the node's `--raft_peer_url`. Each group has its own cluster ID, derived from `--raft_cluster_id` and the group name, which is used to route the requests to the right group. The listener is started by the process before any group is created and lives as long as the process, whether or not groups are registered on it.
- **Persistent log:** The Raft log and snapshots are durable: each node writes its entries to a [write-ahead log (WAL)](https://pkg.go.dev/go.etcd.io/etcd/server/v3/storage/wal) and periodically persists snapshots to disk ([consensus/storage/storage.go](consensus/storage/storage.go)), so a node can restart and rejoin the cluster by replaying its own WAL. The log consists of a series of Raft proposals (see the data model section below), and snapshots are serialized representations of the in-memory store.
- **In-memory data projection:** The application state machine derived from the committed log (i.e. ISAs, subscriptions, operational intents, etc.) lives in-memory. It is not persisted but rather reconstructed by replaying the log / snapshot on startup.
- **Data model:** Each service (`rid`, `scd`, `aux_`) defines its own request/response structs. During replication, they are wrapped in a [`Proposal`](consensus/proposal/proposal.go), which carries metadata (an ID, the originating node, and a timestamp for determinism) with a protobuf `Payload` (see [`interfaces/raft`](../../interfaces/raft)). [`pkg/raftstore/store.go`](store.go) replicates the `Proposal` through Raft and, once committed, the service specific raftstore implementation interprets its `Payload` and applies the resulting change to its own in-memory store.

## Node authentication

Raft nodes authenticate each other with mutual TLS, configured by these three flags. They are shared by the aux, rid and scd Raft groups.

| Flag | Content |
|---|---|
| `--raft_tls_cert_file` | PEM certificate of this node |
| `--raft_tls_key_file` | PEM private key of that certificate |
| `--raft_tls_ca_file` | PEM bundle of the CA certificates whose node certificates are accepted |

- Each participant operates its own CA and issues one certificate per node. The bundle holds the CA of every participant of the pool, including the node's own.
- The same certificate is presented to peers and to nodes connecting to this one.
- A connecting peer is accepted when its certificate is signed by one of these CAs. The certificate is not matched against the peer's source IP, which differs from the addresses in the certificate behind NAT or a load balancer. Other connections are dropped during the TLS handshake, before any Raft message is read.
- `--raft_peer_url` must use `https`, so that the URLs at which the members reach each other do. A node with an `http` `--raft_peer_url`, or with only some of the three flags set, does not start.
- A node does not start if its certificate cannot be loaded or has expired, or if every CA of the bundle has expired. Each expired CA is logged as a warning.
- Restart the node after replacing its certificate or the CA bundle.
- For local development and tests only, you can use `--raft_insecure` to disable TLS.

### Logs and metrics

With `--log_level debug`, a node logs its certificate and every CA of the bundle when it starts, with their expiry. A warning is logged if any of the CAs in the bundle has already expired. Each connection rejected during the TLS handshake is logged as the warning `raft: tls handshake failure`, with the reason, the peer address, the error and, when the peer presented a certificate, its subject, issuer and expiry. A peer retries many times per second, so each reason is logged at most once every 5 seconds, with `duplicates_removed` set to the number of failures not logged since for this specific reason. The metric below counts every rejection.
| Reason              | Meaning                                                  |
| ------------------- | -------------------------------------------------------- |
| `not_tls`           | The peer does not use TLS                                |
| `remote_rejected`   | The peer does not trust the certificate of this node     |
| `unknown_authority` | The peer certificate is not signed by a CA of the bundle |
| `invalid_date`      | The peer certificate has expired or is not valid yet     |
| `bad_certificate`   | Any other invalid peer certificate                       |
| `other`             | Any other failure                                        |

With `--enable_metrics`, a node exports:

- `raft_peer_tls_handshake_failures_total{reason}`: the connections rejected during the TLS handshake, by the reasons above.
- `raft_trusted_ca_not_after_seconds{subject, serial}`: the expiry of each CA of the bundle in seconds since the Unix epoch. The serial number tells apart a renewed CA from the old one with the same subject. It is set when the node starts since the bundle is only read then.


## Terminology

Most of the concepts defined below come from the Raft consensus algorithm itself, described in ["In Search of an Understandable Consensus Algorithm" by D. Ongaro and J. Ousterhout](https://raft.github.io/raft.pdf). Please refer to the original paper for more details on how the Raft protocol works although the definitions in this documentation aim to be self-contained.

### Actors

- **Raft group:** A set of Raft nodes that replicate one Raft log via the Raft consensus protocol (one leader and its followers).
- **Raft Node:** One participant in a Raft group, identified by a unique `NodeID` generated on its first start. One [`Consensus`](consensus/consensus.go) instance wraps one Raft node.
- **DSS Node:** One running core-service. Each DSS Node runs 3 Raft nodes (aux, rid, scd).
- **Peer:** Another Raft node in the same Raft group, reachable over `rafthttp` at a configured URL. Peers exchange Raft messages (votes, log replication, heartbeats) with each other.
- **Client:** An entity sending requests to a DSS node (e.g. via the REST ASTM API).
- **Leader / follower / candidate:** The three roles a Raft node can have. The leader is the only node that accepts client proposals and replicates them to the rest of the group. A follower passively replicates the leader's log and, if it stops hearing from the leader within its election timeout, becomes a candidate and starts an election to become the new leader.

### Raft log

- **Term:** A monotonically increasing number that identifies a "leadership epoch". It is incremented on every election.
- **Log:** The ordered, append-only sequence of entries maintained by Raft. It is the source of truth from which the application state machine is derived. The Raft algorithm makes sure every node's log ends up identical.
- **Entry:** An item of the log with a given index and term. An entry can be a normal entry carrying a Proposal or a configuration change entry, which alters cluster membership instead of application state.
- **Proposal:** The data being replicated through a normal entry (see [`consensus/proposal/proposal.go`](consensus/proposal/proposal.go)).
- **Proposing:** The act of a node asking Raft to append a Proposal to the log (`node.Propose`). Proposing does not mean it's been accepted yet. It still has to be committed.
- **Committed entry:** An entry becomes committed once a quorum (majority) of nodes has durably persisted it. `node.Ready()` surfaces newly committed entries so the node can act on them.
- **Applied entry:** An entry transitions from being committed to applied once the node has executed its effects on its state (application or configuration state).

### Raft State

- **(Application) State Machine:** In this codebase, each service (`rid`, `scd`, `aux_`) runs its own state machine (one per Raft group):
  - **State:** The service's in-memory data projection (ISAs, subscriptions, operational intents etc.).
  - **Input:** The entries committed by that service's Raft group, each carrying one `Proposal`.
  - **Transition:** The service business logic that, given the current state and one committed entry, interprets its `Payload` and deterministically applies the operation to the state (e.g. deleting a subscription).

  Because the transition is deterministic, replaying the same sequence of entries from the same starting state always produces the same final state on every node in the group, so any non-deterministic value (a timestamp, a generated UUID) shall be decided once by the proposer and carried inside the `Proposal`.
- **Snapshot:** A serialized copy of the application state at a given point in time.
- **WAL (write-ahead log):** The on-disk files a node uses to persist its Raft log entries before they're considered durable.

## Membership

A Raft group is formed through the [admin API](../../interfaces/admin/admin.yaml) served by the core-service on the Unix socket at `--admin_socket`, using `dssctl raft`: one node bootstraps it, then the other nodes are added to it one at a time. Nodes are added to and removed from a running group with [`Consensus.AddNode` and `Consensus.RemoveNode`](consensus/consensus.go), which propose a configuration change through the Raft log and block until it is applied. Each Raft group is managed independently: a DSS node bootstraps, joins or leaves each of its groups separately, with one configuration change per group.

- **Identity:** A DSS node is identified by its `--raft_peer_url`, which must be unique within the cluster. On its first start, the node generates a random ID per group and records it in the metadata of the group's WAL. The node keeps this ID across restarts. IDs are random 64-bit numbers, so a collision within a group is unlikely. If it happens, adding a node whose ID is already used by a member or by a removed node is rejected (see Validation), and the node keeps waiting. Restarting it with an empty `--raft_datadir`, which holds no Raft state while it waits, generates a new ID.
- **Startup:** A node with Raft state restarts as a member. A node without Raft state waits (`GET /admin/v1/raft/groups/{group_name}/this_node` reports its state) to be added to a running group or to bootstrap a new one. A waiting or removed node rejects the requests to the group.
- **Bootstrapping:** `POST /admin/v1/raft/groups` on a waiting node creates a new group with this node and the waiting nodes at the listed URLs as its initial voters. Other nodes can then be added to it. Bootstrapping should only be done on one node. Attempting this action on multiple nodes will create independent Raft groups.
- **Joining:** A node is started, then added with `POST /admin/v1/raft/groups/{group_name}/members` sent to a member, with the URL of the node. The member reads the ID of the node from the node itself, on its Raft listener, and rejects a node that is unreachable, not waiting, or not running this group in this cluster. The node learns the configuration and the application state of the group from the leader.
- **Updating:** A member restarted with its data directory and a new `--raft_peer_url` updates its URL in the group by itself.
- **Replacing:** Replacing a node at the same URL is not supported yet. A node that lost its data directory starts with a new ID, and its old ID still uses its URL. With 4 voters or more, its old ID is removed, then the node is added. A group of 3 voters cannot go below the minimum: the node must be restarted with a different `--raft_peer_url` and added before its old ID is removed.
- **Validation:** A configuration change is validated when it is proposed, to fail fast, and again by every node when it is applied. The following changes are rejected:
  - adding a node that is already a member, with an invalid peer URL, or with the peer URL of another member.
  - removing a node that is not a member, or a voter if the group would be left with fewer than 3 voters.
  - adding or removing a node ID that was previously removed from the group.
  - updating the URL of a node that is not a member, to an invalid peer URL, to the peer URL of another member, or to a URL with another scheme than the other members.
- **Removal:** A node stops when it applies its own removal, and its state becomes `removed`.
- **Persistence:** The peer URLs of the members and of the removed nodes are replicated state: they are rebuilt from the configuration changes of the log and stored in snapshots alongside the application state.

## Eviction

Expired entities are deleted by cleanup jobs run by the leader of each Raft group which regularly issues a `DeleteExpiredRepoCall` repository request with per-store parameters (TTL and limit). The parameters are passed by the proposer to ensure deterministic behavior.

The eviction settings can be read, along with the last cleanup job, with `GET /admin/v1/raft/groups/{group_name}/eviction` and replaced with `PUT /admin/v1/raft/groups/{group_name}/eviction/config`, and a job can run on demand with `POST /admin/v1/raft/groups/{group_name}/eviction/runs`. The `dssctl raft evict` command can be used to interact with the API.
