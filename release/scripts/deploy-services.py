#!/usr/bin/env python3

import re
import ssl
import sys
import threading
import time
import urllib.request

import common

HELM_CHART = common.REPO_ROOT / "deploy/services/helm-charts/dss"
HEALTH_POLL_INTERVAL = 5
STATUS_REFRESH_INTERVAL = 20
POD_ERROR_STATUS = re.compile(
    r"Error|Crash|Fail|OOM|Evicted|Unknown|ImagePull|InvalidImage"
)


def resolve_clusters(clusters):
    """Returns the workspaces and the kube contexts of the clusters, by name."""
    common.section("Resolve workspaces / contexts / hostnames")

    workspaces = {}
    contexts = {}
    for cluster in clusters:
        if not cluster.personal_dir.is_dir():
            common.die(f"missing {cluster.personal_dir} - run spawn-clusters.py first")
        if not cluster.hostname:
            common.die(f"app_hostname not found in {cluster.name}.tfvars")

        workspaces[cluster.name] = cluster.get_workspace()
        contexts[cluster.name] = cluster.get_context()

        common.info(
            f"{cluster.name:<32} ctx={contexts[cluster.name]} host={cluster.hostname}"
        )

    return workspaces, contexts


def update_helm_dependencies():
    common.section("helm dep update")

    log = common.LOG_DIR / "helm-dep-update.log"
    log.write_text("")
    common.run(["helm", "dep", "update"], cwd=HELM_CHART, log=log)

    common.ok("helm dep update")


def apply_states(clusters, workspaces, contexts):
    """Deploys the services with tanka on AWS and helm on Google, in parallel."""
    common.section("Apply states in parallel")
    common.info(f"logs: {common.LOG_DIR}")
    print()

    def apply(cluster_name, log):
        cluster = common.Cluster(cluster_name)
        workspace = workspaces[cluster_name]

        if cluster.cloud == "aws":
            tanka_workspace = common.TANKA_WORKSPACES_ROOT / workspace.name
            common.run(
                ["tk", "apply", "--auto-approve", "always", "."],
                cwd=tanka_workspace,
                log=log,
            )
        else:
            common.run(
                [
                    "helm",
                    "upgrade",
                    "--install",
                    f"--kube-context={contexts[cluster_name]}",
                    "-f",
                    workspace / "helm_values.yml",
                    common.HELM_RELEASE,
                    ".",
                ],
                cwd=HELM_CHART,
                log=log,
            )

    names = []
    for cluster in clusters:
        names.append(cluster.name)
        if cluster.cloud == "aws":
            common.start(f"{cluster.name:<32} started (tanka)")
        else:
            common.start(f"{cluster.name:<32} started (helm)")
    print()

    apply_start = time.time()
    succeeded = common.run_in_parallel(names, "apply", apply)

    if not succeeded:
        print()
        print(f"{common.RED}Apply failed - skipping health-wait{common.RESET}")
        sys.exit(1)

    common.info(f"total apply time: {common.elapsed_since(apply_start)}")


def wait_until_healthy(cluster, healthy):
    """Polls https://<hostname>/healthy until it returns ok, then adds the
    cluster name to healthy."""
    url = f"https://{cluster.hostname}/healthy"

    insecure_context = ssl.create_default_context()
    insecure_context.check_hostname = False
    insecure_context.verify_mode = ssl.CERT_NONE

    while True:
        try:
            with urllib.request.urlopen(
                url, timeout=5, context=insecure_context
            ) as response:
                body = response.read().rstrip(b"\n")
                if body == b"ok":
                    healthy.add(cluster.name)
                    return
        except OSError:
            pass
        time.sleep(HEALTH_POLL_INTERVAL)


def show_unhealthy_pods(cluster_name, context):
    print()
    print(
        f"  {common.BOLD}{common.CYAN}── {cluster_name}{common.RESET}"
        f"  {common.DIM}(ctx={context}){common.RESET}"
    )

    pods = common.capture(
        ["kubectl", f"--context={context}", "get", "pods", "-A", "--no-headers"],
        check=False,
    )

    unhealthy_count = 0
    for line in pods.splitlines():
        columns = line.split()
        ready = columns[2]
        status = columns[3]

        ready_containers, total_containers = ready.split("/")
        if status == "Completed":
            continue
        if status == "Running" and ready_containers == total_containers:
            continue

        if POD_ERROR_STATUS.search(status):
            print(f"    {common.RED}{line}{common.RESET}")
        else:
            print(f"    {common.YELLOW}{line}{common.RESET}")
        unhealthy_count += 1

    if unhealthy_count == 0:
        print(f"    {common.GREEN}(all pods ready){common.RESET}")


def wait_for_health(clusters, contexts):
    """Waits for /healthy on each cluster, showing unhealthy pods while waiting."""
    common.section("Wait for https://<DSS>/healthy")

    healthy = set()
    for cluster in clusters:
        thread = threading.Thread(
            target=wait_until_healthy,
            args=(cluster, healthy),
            daemon=True,
        )
        thread.start()

    health_start = time.time()
    while True:
        status = ""
        for cluster in clusters:
            if cluster.name in healthy:
                status += f"{common.GREEN}✓{common.RESET} {cluster.name}  "
            else:
                status += f"{common.YELLOW}⏳{common.RESET} {cluster.name}  "

        print()
        print(
            f"{common.BOLD}[{time.strftime('%H:%M:%S')}]"
            f" elapsed {common.elapsed_since(health_start)}{common.RESET}"
            f" - {status}"
        )

        if len(healthy) == len(clusters):
            break

        for cluster in clusters:
            if cluster.name not in healthy:
                show_unhealthy_pods(cluster.name, contexts[cluster.name])

        time.sleep(STATUS_REFRESH_INTERVAL)

    common.section(f"All {len(clusters)} clusters healthy")
    print(f"  total health-wait: {common.elapsed_since(health_start)}")


def main():
    common.clean_logs("*.apply.log")
    clusters = common.load_clusters()

    workspaces, contexts = resolve_clusters(clusters)
    update_helm_dependencies()
    apply_states(clusters, workspaces, contexts)
    wait_for_health(clusters, contexts)


if __name__ == "__main__":
    main()
