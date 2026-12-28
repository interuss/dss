Feature: Network partitions

  Scenario: Only the majority works when the network is split in two
    Given a cluster of 5 nodes
    When clients start writing and reading
    Then the clients can write
    When the network is split between nodes 1, 2 and 3, and nodes 4 and 5
    Then nodes 1, 2 and 3 accept writes
    And nodes 4 and 5 refuse requests
    When the network is restored
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

  Scenario: No node works when the network is split without a majority
    Given a cluster of 5 nodes
    When clients start writing and reading
    Then the clients can write
    When the network is split between nodes 1 and 2, nodes 3 and 4, and node 5
    Then nodes 1, 2, 3, 4 and 5 refuse requests
    When the network is restored
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

  Scenario Outline: The other nodes work when <partition>
    Given a cluster of 3 nodes
    When clients start writing and reading
    Then the clients can write
    When <partition>
    Then the term of the scd group increases by 3 at most in 20 seconds
    And the other nodes accept writes
    When the network is restored
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

    Examples:
      | partition                                                                   |
      | the leader and a follower of the scd group can no longer send to each other |
      | the leader of the scd group can no longer send to a follower                |
      | a follower of the scd group can no longer send to the leader                |

  Scenario: The cluster recovers when its leader is isolated repeatedly
    Given a cluster of 3 nodes
    When clients start writing and reading
    Then the clients can write
    When the leader of the scd group is isolated 10 times for 2 seconds
    Then every node is healthy
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale
