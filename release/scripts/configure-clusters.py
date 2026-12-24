#!/usr/bin/env python3

import subprocess
import sys

import common

CRDB_CERT_DIRS = [
    "ca_certs_dir",
    "node_certs_dir",
    "client_certs_dir",
    "prometheus_certs_dir",
]


def resolve_workspaces(clusters):
    """Returns the terraform workspace of each cluster, by cluster name."""
    common.section("Resolving workspaces")

    workspaces = {}
    for cluster in clusters:
        if not cluster.personal_dir.is_dir():
            common.die(
                f"missing personal config {cluster.personal_dir}"
                " - run spawn-clusters.py first"
            )
        workspaces[cluster.name] = cluster.get_workspace()
        common.info(f"{cluster.name:<32} → {workspaces[cluster.name]}")

    return workspaces


def get_credentials(clusters, workspaces):
    common.section("Getting credentials")

    for cluster in clusters:
        log = common.LOG_DIR / f"{cluster.name}.creds.log"
        log.write_text("")

        succeeded = common.run(
            ["./get-credentials.sh"],
            cwd=workspaces[cluster.name],
            log=log,
            check=False,
        )
        if succeeded:
            common.ok(cluster.name)
        else:
            common.fail(f"{cluster.name:<32} see {log}")
            sys.exit(1)


def group_by_datastore(clusters):
    """Returns {datastore: {cloud: cluster name}}."""
    pools = {}
    for cluster in clusters:
        if cluster.cloud is None:
            common.warn(f"{cluster.name}: unknown cloud, skipping")
            continue
        if cluster.datastore not in pools:
            pools[cluster.datastore] = {}
        pools[cluster.datastore][cluster.cloud] = cluster.name
    return pools


def certs_log(cluster):
    return common.LOG_DIR / f"{cluster}.certs.log"


def run_in_workspace(command, cluster, workspaces, check=True):
    common.run(
        command,
        cwd=workspaces[cluster],
        log=certs_log(cluster),
        check=check,
    )


def trust(cluster, other_cluster, workspaces):
    """Adds the CA of other_cluster to the pool CAs of cluster."""
    other_ca = subprocess.run(
        ["./dss-certs.sh", "get-ca"],
        cwd=workspaces[other_cluster],
        stdout=subprocess.PIPE,
        text=True,
        check=True,
    ).stdout

    common.run(
        ["./dss-certs.sh", "add-pool-ca"],
        cwd=workspaces[cluster],
        log=certs_log(cluster),
        input=other_ca,
    )
    common.ok(f"{cluster} trusts {other_cluster}")


def configure_dss_certs(aws_cluster, google_cluster, workspaces, raft):
    """Yugabyte and Raft: certificates are managed by dss-certs.sh."""
    for cluster in (aws_cluster, google_cluster):
        certs_log(cluster).write_text("")

        run_in_workspace(["./dss-certs.sh", "init"], cluster, workspaces, check=False)
        if raft:
            run_in_workspace(
                ["./dss-certs.sh", "generate-raft-nodes"], cluster, workspaces
            )
        common.ok(f"init {cluster}")

    trust(aws_cluster, google_cluster, workspaces)
    trust(google_cluster, aws_cluster, workspaces)

    for cluster in (aws_cluster, google_cluster):
        run_in_workspace(["./dss-certs.sh", "apply"], cluster, workspaces)
        common.ok(f"apply {cluster}")


def configure_crdb_certs(aws_cluster, google_cluster, workspaces):
    """CockroachDB: certificates are managed by make-certs.sh."""
    aws_workspace = workspaces[aws_cluster]
    google_workspace = workspaces[google_cluster]
    aws_ca_file = aws_workspace / "ca_certs_dir/ca.crt"
    google_ca_file = google_workspace / "ca_certs_dir/ca.crt"

    certs_log(aws_cluster).write_text("")
    certs_log(google_cluster).write_text("")

    run_in_workspace(["./make-certs.sh"], aws_cluster, workspaces)
    common.ok(f"make-certs {aws_cluster}")
    run_in_workspace(["./make-certs.sh", aws_ca_file], google_cluster, workspaces)
    common.ok(f"make-certs {google_cluster}")

    # Snapshot fresh per-cluster CAs before cross-cat, else we'd append into
    # the source.
    aws_ca = aws_ca_file.read_text()
    google_ca = google_ca_file.read_text()

    # apply-certs.sh creates k8s secrets from these dirs, so patch ca.crt in
    # all of them so the cockroachdb.{ca.crt,node,client.root,...} secrets
    # carry both CAs.
    for cert_dir in CRDB_CERT_DIRS:
        with open(aws_workspace / cert_dir / "ca.crt", "a") as ca_file:
            ca_file.write(google_ca)
        with open(google_workspace / cert_dir / "ca.crt", "a") as ca_file:
            ca_file.write(aws_ca)

    common.ok(f"appended foreign CA into {' '.join(CRDB_CERT_DIRS)} on both sides")

    for cluster in (aws_cluster, google_cluster):
        run_in_workspace(["./apply-certs.sh"], cluster, workspaces)
        common.ok(f"apply-certs {cluster}")


def configure_certs(datastore, pool, workspaces):
    aws_cluster = pool.get("aws")
    google_cluster = pool.get("google")

    if aws_cluster is None or google_cluster is None:
        common.section(f"{datastore} certs")
        common.info(
            f"skipping (incomplete pair: aws={aws_cluster or '—'},"
            f" google={google_cluster or '—'})"
        )
        return

    if datastore == "ybdb":
        common.section(f"Yugabyte certs ({aws_cluster} ↔ {google_cluster})")
        configure_dss_certs(aws_cluster, google_cluster, workspaces, raft=False)

    elif datastore == "raft":
        common.section(f"Raft certs ({aws_cluster} ↔ {google_cluster})")
        configure_dss_certs(aws_cluster, google_cluster, workspaces, raft=True)

    elif datastore == "crdb":
        common.section(f"CockroachDB certs ({aws_cluster} ↔ {google_cluster})")
        configure_crdb_certs(aws_cluster, google_cluster, workspaces)

    else:
        common.section(f"{datastore} certs")
        common.warn("unknown datastore type - no cert ritual defined")


def main():
    clusters = common.load_clusters()

    workspaces = resolve_workspaces(clusters)
    get_credentials(clusters, workspaces)

    pools = group_by_datastore(clusters)
    for datastore in sorted(pools):
        configure_certs(datastore, pools[datastore], workspaces)

    common.section(f"All {len(clusters)} clusters prepared")
    common.info("kubeconfig + certs ready.")


if __name__ == "__main__":
    main()
