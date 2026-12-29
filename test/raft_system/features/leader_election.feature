Feature: Leader election

  Scenario: A new cluster elects a single leader
    Given a cluster of 3 nodes
    Then every node is healthy
    And every node sees the same leader in each Raft group
