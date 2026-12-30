Feature: Removal of nodes

  Scenario: A follower is removed
    Given a cluster of 4 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is removed
    Then that node is removed from each Raft group
    And the other nodes see 3 voters and 0 learners in each Raft group
    And the Raft groups led by the other nodes keep their leader and term for 15 seconds
    And the other nodes accept writes
    And that node refuses requests
    When that node is destroyed
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Another node takes over when a leader is removed
    Given 4 waiting nodes
    And the leaders are watched
    When node 4 starts bootstrapping the Raft groups with nodes 1, 2 and 3
    Then the bootstrap of node 4 succeeds
    And every node is healthy
    And node 4 leads the aux group
    And node 4 leads the rid group
    And node 4 leads the scd group
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is removed
    Then another node leads each Raft group within 10 seconds
    And that node is removed from each Raft group
    And the other nodes see 3 voters and 0 learners in each Raft group
    And the other nodes accept writes
    And that node refuses requests
    When that node is destroyed
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  @known_bug
  #https://github.com/interuss/dss/issues/2384
  Scenario: A dead node is removed
    Given a cluster of 4 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is killed
    And that node is removed
    Then the other nodes see 3 voters and 0 learners in each Raft group
    And the other nodes accept writes
    When that node is restarted
    Then that node is removed from each Raft group
    And that node refuses requests
    When that node is destroyed
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Removing a node is rejected with 3 voters
    Given a cluster of 3 nodes
    Then every node is healthy
    And the removal of node 3 by node 1 fails with "would leave 2 voters, below the minimum of 3"
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    And every node is healthy

  Scenario: A node is removed from a single Raft group by its ID
    Given a cluster of 4 nodes
    Then every node is healthy
    When node 1 removes node 4 from the scd group by its ID
    Then nodes 1, 2 and 3 see 3 voters and 0 learners in the scd group
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in the aux group
    And nodes 1, 2, 3 and 4 see 4 voters and 0 learners in the rid group
    And 3 nodes are healthy
    And node 4 is not healthy
    And node 4 refuses requests

  Scenario: A removed node comes back with new IDs
    Given a cluster of 4 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When node 1 removes node 4
    Then node 4 is removed from each Raft group
    And node 4 refuses requests
    When node 4 is restarted
    Then node 4 is waiting in each Raft group
    And node 4 has new IDs
    And node 4 refuses requests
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

  Scenario: A dead node is replaced
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    And node 1 leads the scd group
    When a follower of the scd group is killed
    Given 1 waiting node
    When node 1 starts adding node 4 as an auto-promoted learner
    Then the addition of node 4 succeeds
    And the other nodes see 4 voters and 0 learners in each Raft group
    When that node is removed
    Then the other nodes see 3 voters and 0 learners in each Raft group
    And the other nodes accept writes
    When that node is destroyed
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: An organization leaves the cluster and its CA is removed
    Given 3 waiting nodes with a valid certificate from CA "A", trusting CAs "A" and "B"
    And a waiting node with a valid certificate from CA "B", trusting CAs "A" and "B"
    And the leaders are watched
    When node 1 starts bootstrapping the Raft groups with nodes 2, 3 and 4
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When clients start writing and reading
    Then the clients can write
    When node 1 removes node 4
    Then node 4 is removed from each Raft group
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    When node 4 is destroyed
    And every node trusts CA "A"
    And the nodes are restarted one at a time
    Then every node is healthy
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    And the clients can write
    Given a waiting node with a valid certificate from CA "B", trusting CAs "A" and "B"
    When node 1 starts adding node 5 as an auto-promoted learner
    Then the addition of node 5 fails with "503 Service Unavailable"
    And nodes 1, 2 and 3 see 3 voters and 0 learners in each Raft group
    When node 5 is destroyed
    And the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term
