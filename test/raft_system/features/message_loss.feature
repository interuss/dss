Feature: Lost and delayed messages

  Scenario Outline: The cluster recovers when the network <disturbance>
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the network <disturbance> for 20 seconds
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | disturbance               |
      | loses 10% of the messages |
      | loses 30% of the messages |
      | loses 50% of the messages |
      | reorders messages         |
      | duplicates messages       |
      | corrupts messages         |

  Scenario Outline: The leaders are kept when <node> out of <size> nodes is <disturbance>
    Given a cluster of <size> nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When <node> of the scd group is <disturbance>
    Then the Raft groups keep their leader and term for 15 seconds
    And the running nodes accept writes
    When that node is <recovery>
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | size | node       | disturbance                | recovery                  |
      | 3    | the leader | slowed by 200 ms           | no longer slowed          |
      | 3    | a follower | slowed by 200 ms           | no longer slowed          |
      | 3    | a follower | slowed by 3000 ms          | no longer slowed          |
      | 3    | a follower | losing 30% of its messages | no longer losing messages |
      | 5    | the leader | slowed by 200 ms           | no longer slowed          |
      | 5    | a follower | slowed by 200 ms           | no longer slowed          |
      | 5    | a follower | slowed by 3000 ms          | no longer slowed          |
      | 5    | a follower | losing 30% of its messages | no longer losing messages |

  Scenario Outline: Another node takes over when a leader out of <size> nodes is very slow
    Given a cluster of <size> nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is slowed by 3000 ms
    Then another node leads each Raft group within 10 seconds
    And the running nodes accept writes
    When that node is no longer slowed
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | size |
      | 3    |
      | 5    |

  Scenario Outline: The cluster works when a leader out of <size> nodes is losing messages
    Given a cluster of <size> nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is losing 30% of its messages
    Then the clients write 200 times
    And the running nodes accept writes
    When that node is no longer losing messages
    Then every node is healthy
    And every node sees the same leader in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | size |
      | 3    |
      | 5    |

  Scenario Outline: The reads of a follower slowed by <delay> ms are not stale
    Given a cluster of 3 nodes
    And the leaders are watched
    When clients start writing and reading
    Then the clients can write
    When a follower of the scd group is slowed by <delay> ms
    Then that node reads 20 writes right after the leader of the scd group acknowledged them
    When that node is no longer slowed
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
    And no Raft group had two leaders in the same term

    Examples:
      | delay |
      | 200   |
      | 1000  |
      | 3000  |
