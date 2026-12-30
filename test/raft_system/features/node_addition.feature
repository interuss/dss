Feature: Addition of nodes

  Scenario: An added node catches up from the log
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients write 100 times
    Given 1 waiting node
    When node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And every node is healthy
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And node 4 did not receive any snapshot of the scd group
    And node 4 accepts writes
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: An added node catches up from a snapshot
    Given a waiting node with the flags "-raft_snapshot_interval_entries 100 -raft_snapshot_catchup_entries 10"
    And a waiting node with the flags "-raft_snapshot_interval_entries 100 -raft_snapshot_catchup_entries 10"
    And a waiting node with the flags "-raft_snapshot_interval_entries 100 -raft_snapshot_catchup_entries 10"
    And the leaders are watched
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When 16 clients start writing and reading
    Then the clients write 500 times
    Given 1 waiting node
    When node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And every node is healthy
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And node 4 received a snapshot of the scd group
    And node 4 accepts writes
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Adding a member again is rejected
    Given a cluster of 3 nodes
    Then every node is healthy
    When node 1 starts adding node 2 as an auto-promoted learner
    Then the addition of node 2 fails with "only a waiting node can be added"
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    And every node is healthy

  Scenario: Adding an unreachable node is rejected
    Given a cluster of 3 nodes
    And 1 waiting node
    When node 4 is stopped
    And node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 fails with "503 Service Unavailable"
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    And 3 nodes are healthy
    When node 4 is restarted
    Then node 4 is waiting in each Raft group

  Scenario: Adding a node using another cluster ID is rejected
    Given a cluster of 3 nodes
    And a waiting node with cluster ID 2
    When node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 fails with "does not run this Raft group in this cluster"
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    And 3 nodes are healthy
    And node 4 is waiting in each Raft group

  Scenario: Adding a node bootstrapped in another cluster is rejected
    Given a cluster of 3 nodes
    And 1 waiting node
    When node 4 starts bootstrapping the Raft groups
    Then the bootstrap of node 4 succeeds
    And every node is healthy
    When node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 fails with "only a waiting node can be added"
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    And node 4 sees 1 voter and 0 learners in each Raft group
    And every node is healthy

  Scenario: Adding a node at the URL of a member is rejected
    Given a cluster of 3 nodes
    Then every node is healthy
    When node 3 loses its data
    Then node 3 is waiting in each Raft group
    When node 1 starts adding node 3 as an auto-promoted learner
    Then the addition of node 3 fails with "is already used by member"
    And nodes 1 and 2 see 3 voters and 0 learners in each Raft group
    And 2 nodes are healthy
    And node 3 is waiting in each Raft group

  Scenario: A node is healthy once added to every Raft group
    Given a cluster of 3 nodes
    And 1 waiting node
    When node 1 starts adding node 4 as an auto-promoted learner to the scd group
    Then the addition of node 4 succeeds
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in the scd group
    And node 4 is not healthy
    When node 1 starts adding node 4 as an auto-promoted learner to the aux group
    Then the addition of node 4 succeeds
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in the aux group
    And node 4 is not healthy
    When node 1 starts adding node 4 as an auto-promoted learner to the rid group
    Then the addition of node 4 succeeds
    And every node is healthy
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group

  Scenario: Two nodes are added at the same time
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    Given 2 waiting nodes
    When node 1 starts adding node 4 as an auto-promoted learner
    And node 2 starts adding node 5 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And the addition of node 5 succeeds
    And every node is healthy
    And nodes 1, 2, 3, 4 and 5 see 5 voters and 0 learners in each Raft group
    And nodes 4 and 5 accept writes
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: A node is added while the leader is killed
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    And node 1 leads the aux group
    And node 1 leads the rid group
    And node 1 leads the scd group
    Given 1 waiting node
    When the leader of the scd group is killed
    And node 2 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And node 4 accepts writes
    When that node is restarted
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: A node is added while a follower is frozen
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    And node 1 leads the scd group
    Given 1 waiting node
    When a follower of the scd group is frozen
    And node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And node 4 accepts writes
    When that node is unfrozen
    Then every node is healthy
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: A node is added to a slow cluster
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    Given 1 waiting node
    When every node is slowed by 150 ms
    And node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And node 4 accepts writes
    When those nodes are no longer slowed
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: A node is added to a cluster losing messages
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    Given 1 waiting node
    When every node is losing 30% of its messages
    And node 1 adds node 4 as an auto-promoted learner until it is a member
    And those nodes are no longer losing messages
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And node 4 accepts writes
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario Outline: A node is added as <role>
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    Given 1 waiting node
    When node 1 starts adding node 4 as <role>
    Then the addition of node 4 succeeds
    And every node is healthy
    And node 4 accepts writes
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term
    And nodes 1, 2, 3 and 4 see <voters> voters and <learners> learners in each Raft group

    Examples:
      | role                     | voters | learners |
      | a learner                | 3      | 1        |
      | an auto-promoted learner | 4      | 0        |
      | a voter                  | 4      | 0        |

  Scenario: A node is promoted then demoted
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    Given 1 waiting node
    When node 1 starts adding node 4 as a learner
    Then the addition of node 4 succeeds
    And nodes 1, 2, 3 and 4 see 3 voters and 1 learner in each Raft group
    When node 4 is promoted
    Then nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    When node 4 is demoted
    Then nodes 1, 2, 3 and 4 see 3 voters and 1 learner in each Raft group
    And the demotion of node 2 fails with "would leave 2 voters, below the minimum of 3"
    And nodes 1, 2, 3 and 4 see 3 voters and 1 learner in each Raft group
    And every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: A stopped learner does not count in the quorum
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    Given 1 waiting node
    When node 1 starts adding node 4 as a learner
    Then the addition of node 4 succeeds
    And every node is healthy
    And nodes 1, 2, 3 and 4 see 3 voters and 1 learner in each Raft group
    When node 4 is stopped
    And a follower of the scd group is killed
    Then the running nodes accept writes
    When that node is restarted
    And node 4 is restarted
    Then every node is healthy
    And nodes 1, 2, 3 and 4 see 3 voters and 1 learner in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: A node of a new organization with its own CA is added
    Given 3 waiting nodes with a valid certificate from CA "A", trusting CA "A"
    And the leaders are watched
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When clients start writing and reading
    Then the clients can write
    When every node trusts CAs "A" and "B"
    And the nodes are restarted one at a time
    Then every node is healthy
    Given a waiting node with a valid certificate from CA "B", trusting CAs "A" and "B"
    When node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And every node is healthy
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in each Raft group
    And node 4 accepts writes
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term
