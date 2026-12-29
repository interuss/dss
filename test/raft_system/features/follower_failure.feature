Feature: Failures of followers

  Scenario Outline: The cluster works when a follower out of <size> nodes is <failure>
    Given a cluster of <size> nodes
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is <failure>
    Then the Raft groups led by the other nodes keep their leader and term for 15 seconds
    And the other nodes accept writes
    When that node is <recovery>
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

    Examples:
      | size | failure | recovery  |
      | 3    | killed  | restarted |
      | 3    | stopped | restarted |
      | 3    | frozen  | unfrozen  |
      | 5    | killed  | restarted |
      | 5    | stopped | restarted |
      | 5    | frozen  | unfrozen  |

  Scenario Outline: The cluster works when 2 followers out of 5 nodes are <failure>
    Given a cluster of 5 nodes
    When clients start writing and reading
    Then the clients can write
    When 2 followers of the scd group are <failure>
    Then the Raft groups led by the other nodes keep their leader and term for 15 seconds
    And the other nodes accept writes
    When those nodes are <recovery>
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

    Examples:
      | failure          | recovery         |
      | killed           | restarted        |
      | frozen           | unfrozen         |
      | slowed by 500 ms | no longer slowed |

  Scenario: The leader reports the lag of a follower
    Given a cluster of 3 nodes
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is killed
    Then the leader of the scd group reports a lag for that node
    When that node is restarted
    Then every node is healthy
    When the clients stop
    Then the leader of the scd group reports no lag for that node
    And every acknowledged write is on every node
    And every node has the same data
    And no read was stale
