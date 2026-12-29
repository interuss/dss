Feature: Failures of leaders

  Scenario Outline: Another node takes over when a leader out of <size> nodes is <failure>
    Given a cluster of <size> nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is <failure>
    Then another node leads each Raft group within 10 seconds
    And the other nodes accept writes
    When that node is <recovery>
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | size | failure | recovery  |
      | 3    | killed  | restarted |
      | 3    | stopped | restarted |
      | 3    | frozen  | unfrozen  |
      | 5    | killed  | restarted |
      | 5    | stopped | restarted |
      | 5    | frozen  | unfrozen  |

  Scenario Outline: Another node takes over when a leader and a follower out of 5 nodes are <failure>
    Given a cluster of 5 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader and a follower of the scd group are <failure>
    Then another node leads each Raft group within 10 seconds
    And the other nodes accept writes
    When those nodes are <recovery>
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | failure | recovery  |
      | killed  | restarted |
      | frozen  | unfrozen  |

  Scenario: No write fails when a leader is stopped
    Given a cluster of 3 nodes
    And the leaders are watched
    Then every node is healthy
    When clients start writing and reading on the followers of the scd group
    Then the clients can write
    When the leader of the scd group is stopped
    Then another node leads each Raft group within 10 seconds
    And the clients can write
    When the clients stop
    Then no write failed
    When that node is restarted
    Then every node is healthy
    And every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Another node takes over each time a leader is killed
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: No write is lost when a leader is killed under a heavy load
    Given a cluster of 3 nodes
    And the leaders are watched
    When 16 clients start writing and reading
    Then the clients can write
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    And the other nodes accept writes
    When that node is restarted
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Another node takes over when a leader is killed while a follower catches up
    Given a cluster of 3 nodes
    And the leaders are watched
    When 16 clients start writing and reading
    Then the clients can write
    When a follower of the scd group is stopped
    Then the clients write 500 times
    When that node is starting
    And the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    And the other nodes accept writes
    When that node is restarted
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: The cluster recovers when a leader is killed while a follower is frozen
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is frozen
    And the leader of the scd group is killed
    Then the running nodes refuse requests
    When the frozen nodes are unfrozen
    Then the running nodes accept writes
    When that node is restarted
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: The failure of a leader does not affect the groups led by another node
    Given 3 waiting nodes
    And the leaders are watched
    When node 1 starts bootstrapping the aux group with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    When node 1 starts bootstrapping the rid group with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    When node 2 starts bootstrapping the scd group with nodes 1 and 3
    Then the bootstrap of node 2 succeeds
    And every node is healthy
    And node 1 leads the aux group
    And node 1 leads the rid group
    And node 2 leads the scd group
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    And the Raft groups led by the other nodes keep their leader and term for 15 seconds
    When that node is restarted
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Writes are answered during an election
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is killed
    Then the running nodes answer a write within 15 seconds
    When that node is restarted
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Another node takes over when a leader is demoted
    Given a cluster of 4 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is demoted
    Then another node leads each Raft group within 10 seconds
    And the other nodes accept writes
    And every node sees the same 3 voters in each Raft group
    And every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

  Scenario: Another node takes over when the nodes have different Raft settings
    Given a waiting node with the flags "-raft_tick_interval 50ms -raft_election_tick 20 -raft_snapshot_interval_entries 100"
    And a waiting node with the flags "-raft_tick_interval 200ms -raft_election_tick 5 -raft_snapshot_interval_entries 500"
    And a waiting node with the flags "-raft_heartbeat_tick 2 -raft_election_tick 15 -raft_snapshot_catchup_entries 10"
    And the leaders are watched
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When 16 clients start writing and reading
    Then the clients write 200 times
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    And the clients write 200 times
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    And the clients write 200 times
    When the leader of the scd group is killed
    Then another node leads each Raft group within 10 seconds
    When that node is restarted
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term
