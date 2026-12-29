Feature: Mutual TLS between nodes

  Scenario: Nodes with a CA each form a cluster
    Given a waiting node with a valid certificate from CA "A", trusting CAs "A", "B" and "C"
    And a waiting node with a valid certificate from CA "B", trusting CAs "A", "B" and "C"
    And a waiting node with a valid certificate from CA "C", trusting CAs "A", "B" and "C"
    When clients start writing and reading
    And node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 3 voters in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

  Scenario Outline: A node is rejected with <reason>
    Given a waiting node with a valid certificate from CA "A", trusting CA "A"
    And a waiting node with <certificate> certificate from CA "<ca>", trusting <trusted>
    When node 2 starts bootstrapping the Raft groups with node 1
    Then the bootstrap of node 2 fails with "503 Service Unavailable"
    And node 1 counts "<reason>" handshake failures
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group

    Examples:
      | certificate     | ca | trusted         | reason            |
      | a valid         | B  | CAs "A" and "B" | unknown_authority |
      | a not yet valid | A  | CA "A"          | invalid_date      |
      | a server-only   | A  | CA "A"          | bad_certificate   |
      | a valid         | A  | CA "B"          | remote_rejected   |

  Scenario Outline: A connection <connection> is rejected
    Given 2 waiting nodes with a valid certificate from CA "A", trusting CA "A"
    When node 2 connects to node 1 <connection>
    Then node 1 counts "<reason>" handshake failures

    Examples:
      | connection            | reason  |
      | without TLS           | not_tls |
      | without a certificate | other   |
      | with TLS 1.2          | other   |

  Scenario: A node with a certificate for another address is rejected
    Given a waiting node with a valid certificate from CA "A", trusting CA "A"
    And a waiting node with a misaddressed certificate from CA "A", trusting CA "A"
    When node 1 starts bootstrapping the Raft groups with node 2
    Then the bootstrap of node 1 fails with "certificate is valid for another-host, not raft-system-2"
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group

  @known_bug
  # https://github.com/interuss/dss/issues/2367
  Scenario: Nodes with and without TLS cannot form a cluster
    Given 2 waiting nodes with a valid certificate from CA "A", trusting CA "A"
    And 1 waiting node
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 fails with "nodes with and without --raft_insecure cannot be in the same group"
    And node 1 is waiting in each Raft group
    And node 2 is waiting in each Raft group
    And node 3 is waiting in each Raft group

  Scenario Outline: A node does not start: <error>
    Given an expired CA "expired"
    When a node starts with <certificate> certificate from CA "<ca>", trusting CA "<ca>", and the flags "<flags>"
    Then node 1 exits with "<error>"

    Examples:
      | certificate | ca      | flags                                    | error                                           |
      | an expired  | A       |                                          | expired on                                      |
      | a valid     | expired |                                          | has no CA that has not expired                  |
      | a valid     | A       | -raft_tls_cert_file /missing.crt         | failed to load the certificate of this node     |
      | a valid     | A       | -raft_tls_key_file /test-certs/auth2.key | private key type does not match public key type |
      | a valid     | A       | -raft_tls_cert_file=                     | are required unless --raft_insecure is set      |
      | a valid     | A       | -raft_tls_ca_file /missing.crt           | failed to load the CAs                          |
      | a valid     | A       | -raft_peer_url http://raft-system-1:9000 | scheme must be https                            |
      | a valid     | A       | -raft_insecure                           | --raft_insecure cannot be used with             |

  Scenario: An expired CA among the trusted ones is ignored
    Given an expired CA "expired"
    And 3 waiting nodes with a valid certificate from CA "A", trusting CAs "expired" and "A"
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    And every node sees the same 3 voters in each Raft group

  Scenario: The expiry of the trusted CAs is reported
    Given an expired CA "expired"
    And a waiting node with a valid certificate from CA "A", trusting CAs "expired" and "A"
    Then node 1 reports the expiry of CA "expired"
    And node 1 reports the expiry of CA "A"

  Scenario: The CA is rotated without stopping the cluster
    Given 3 waiting nodes with a valid certificate from CA "old", trusting CA "old"
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When clients start writing and reading
    Then the clients can write
    When every node trusts CAs "old" and "new"
    And the nodes are restarted one at a time
    Then every node is healthy
    When every node gets a valid certificate from CA "new"
    And the nodes are restarted one at a time
    Then every node is healthy
    When every node trusts CA "new"
    And the nodes are restarted one at a time
    Then every node is healthy
    And every node sees the same 3 voters in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

  Scenario: The certificate of a node is renewed
    Given 3 waiting nodes with a valid certificate from CA "A", trusting CA "A"
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When clients start writing and reading
    Then the clients can write
    When node 2 gets a valid certificate from CA "A"
    And node 2 is restarted
    Then every node is healthy
    And every node sees the same 3 voters in each Raft group
    And the clients can write
    When the clients stop
    Then every acknowledged write is on every node
    And every node has the same data
    And no read was stale

  Scenario: The certificate of a node expires while it is running
    Given 2 waiting nodes with a valid certificate from CA "A", trusting CA "A"
    And a waiting node with a short-lived certificate from CA "A", trusting CA "A"
    When node 1 starts bootstrapping the Raft groups with nodes 2 and 3
    Then the bootstrap of node 1 succeeds
    And every node is healthy
    When the certificate of node 3 expires
    And node 1 is restarted
    And node 2 is restarted
    Then node 1 counts "invalid_date" handshake failures
    And node 2 counts "invalid_date" handshake failures
    And 2 nodes are healthy
    And node 3 is not healthy
    When node 3 gets a valid certificate from CA "A"
    And node 3 is restarted
    Then every node is healthy
