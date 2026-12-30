Feature: Loss of connectivity

  Scenario: An isolated follower comes back without a new election
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is isolated
    Then the Raft groups led by the other nodes keep their leader and term for 15 seconds
    And the other nodes accept writes
    And that node refuses requests
    When that node is reconnected
    Then every node is healthy
    And the Raft groups led by the other nodes keep their leader and term for 5 seconds
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario Outline: Another node takes over when <failure>
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When <failure>
    Then another node leads each Raft group within 10 seconds
    And the other nodes accept writes
    And that node leads no Raft group
    And that node refuses requests
    When <recovery>
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | failure                                                     | recovery                 |
      | the leader of the scd group is isolated                     | that node is reconnected |
      | the connections of the leader of the scd group are rejected | the network is restored  |

  Scenario: No node works without a quorum
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When 2 followers of the scd group are isolated
    Then nodes 1, 2 and 3 refuse requests
    When those nodes are reconnected
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term
