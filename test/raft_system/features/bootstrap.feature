Feature: Bootstrap

  Scenario: A node is bootstrapped alone
    Given 1 waiting node
    When node 1 starts bootstrapping the Raft groups
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 1 voter in each Raft group

  Scenario: Several nodes are bootstrapped at once
    Given 3 waiting nodes
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 3 voters in each Raft group

  Scenario: A node bootstrapped one Raft group at a time is healthy after the last one
    Given 1 waiting node
    When node 1 starts bootstrapping the aux group
    Then the bootstrap of node 1 succeeds
    And node 1 is not healthy
    When node 1 starts bootstrapping the rid group
    Then the bootstrap of node 1 succeeds
    And node 1 is not healthy
    When node 1 starts bootstrapping the scd group
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 1 voter in each Raft group

  Scenario: Bootstrapping with an unreachable node is rejected, then succeeds once it is back
    Given 3 waiting nodes
    When node 3 is stopped
    And node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 fails with "503 Service Unavailable"
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group
    When node 3 is restarted
    And node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 3 voters in each Raft group

  Scenario: A node restarted before the bootstrap can still bootstrap
    Given 3 waiting nodes
    When node 1 is restarted
    Then node 1 has its initial IDs
    And node 1 is waiting in each Raft group
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 3 voters in each Raft group

  Scenario: Bootstrapping with a member of another cluster is rejected
    Given 3 waiting nodes
    When node 3 starts bootstrapping the Raft groups
    Then the bootstrap of node 3 succeeds
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 fails with "only a waiting node can be an initial member"
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group

  Scenario: Bootstrapping with a node using another cluster ID is rejected
    Given 2 waiting nodes
    And a waiting node with cluster ID 2
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 fails with "does not run this Raft group in this cluster"
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group
    And node 3 is waiting in each Raft group

  Scenario Outline: Clusters with <IDs> do not share their data
    Given 1 waiting node
    And a waiting node with cluster ID <ID of node 2>
    When node 1 starts bootstrapping the Raft groups
    And node 2 starts bootstrapping the Raft groups
    Then the bootstrap of node 1 succeeds
    And the bootstrap of node 2 succeeds
    And every node is healthy
    When a client creates a subscription on node 1
    Then the subscription is on node 1
    And the subscription is not on node 2

    Examples:
      | IDs           | ID of node 2 |
      | the same ID   | 1            |
      | different IDs | 2            |

  Scenario: Bootstrapping with a node at another URL than its own is rejected
    Given 2 waiting nodes
    When node 1 starts bootstrapping the Raft groups with the IP address of node 2
    Then the bootstrap of node 1 fails with "describes itself as being at"
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group

  Scenario: A member cannot bootstrap again
    Given a cluster of 3 nodes
    When node 1 starts bootstrapping the Raft groups
    Then the bootstrap of node 1 fails with "only a waiting node can bootstrap a Raft group"
    And every node is healthy
    And every node sees the same 3 voters in each Raft group

  @known_bug
  #https://github.com/interuss/dss/issues/2365
  Scenario: Two concurrent bootstraps form a single cluster
    Given 3 waiting nodes
    When node 1 starts bootstrapping the Raft groups with node 3
    And node 2 starts bootstrapping the Raft groups with node 3
    Then 1 bootstrap succeeds
    And 2 nodes are healthy
    And every healthy node sees the same 2 voters in each Raft group
    And 1 node is waiting in each Raft group

  Scenario: A bootstrap without quorum completes once the quorum is back
    Given 3 waiting nodes
    When node 2 cannot reach node 1
    And node 3 cannot reach node 1
    And node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 fails with "context deadline exceeded"
    And node 1 is a member in each Raft group
    And node 1 is not healthy
    When node 1 starts bootstrapping the Raft groups
    Then the bootstrap of node 1 fails with "only a waiting node can bootstrap a Raft group"
    When node 2 can reach node 1 again
    And node 3 can reach node 1 again
    Then every node is healthy
    And every node sees the same 3 voters in each Raft group
