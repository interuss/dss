#!/usr/bin/env python3

import shutil
import sys
import time

import common


def find_targets(clusters):
    """Returns the clusters that have a personal config, i.e. that were spawned."""
    common.section("Destroy clusters in parallel")
    common.info(f"logs: {common.LOG_DIR}")
    print()

    targets = []
    for cluster in clusters:
        if cluster.personal_dir.is_dir():
            targets.append(cluster)
        else:
            print(
                f"  {common.DIM}·{common.RESET}  {cluster.name:<32}"
                " skipped (no personal config)"
            )

    return targets


def confirm_destruction(targets):
    print()
    print(f"{common.BOLD}{common.RED}About to destroy:{common.RESET}")
    for cluster in targets:
        print(f"  {common.RED}-{common.RESET}  {cluster.name}")
    print()

    if not common.confirm("Proceed?"):
        print(f"{common.YELLOW}Aborted.{common.RESET}")
        sys.exit(0)

    for seconds_left in range(5, 0, -1):
        print(
            f"\r  {common.YELLOW}⏳ Destroying in {seconds_left}..."
            f" (Ctrl-C to cancel){common.RESET}   ",
            end="",
            flush=True,
        )
        time.sleep(1)
    print("\r" + " " * 60)


def uninstall_services(cluster, context, log):
    if cluster.cloud == "aws":
        tanka_workspace = cluster.get_tanka_workspace(check=False)

        if tanka_workspace is None or not tanka_workspace.is_dir():
            common.warn("no tanka workspace - skipping tk delete")
            return

        succeeded = common.run(
            ["tk", "delete", "--auto-approve", "always", "."],
            cwd=tanka_workspace,
            log=log,
            check=False,
        )
        if succeeded:
            common.ok("tk delete")
        else:
            common.warn(f"tk delete failed (continuing) - see {log}")

    elif cluster.cloud == "google":
        if not context:
            common.warn("no context - skipping helm uninstall")
            return

        succeeded = common.run(
            ["helm", "uninstall", common.HELM_RELEASE, f"--kube-context={context}"],
            log=log,
            check=False,
        )
        if succeeded:
            common.ok(f"helm uninstall {common.HELM_RELEASE}")
        else:
            common.warn(f"helm uninstall failed (continuing) - see {log}")


def delete_persistent_volumes(context, log):
    if not context:
        common.warn("no context - skipping PVC delete")
        return

    succeeded = common.run(
        [
            "kubectl",
            f"--context={context}",
            "--request-timeout=120s",
            "delete",
            "pvc",
            "--all",
            "-A",
            "--wait=true",
        ],
        log=log,
        check=False,
    )
    if succeeded:
        common.ok("deleted all PVCs")
    else:
        common.warn(f"delete PVCs failed (continuing) - see {log}")


def clean_up_clusters(targets):
    """Uninstalls the services and deletes the PVCs, ignoring failures."""
    common.section("Uninstall services + delete PVCs")

    for cluster in targets:
        print()
        print(f"  {common.BOLD}{common.CYAN}── {cluster.name}{common.RESET}")

        log = common.LOG_DIR / f"{cluster.name}.uninstall.log"
        log.write_text("")
        context = cluster.get_context(check=False)

        uninstall_services(cluster, context, log)
        delete_persistent_volumes(context, log)


def destroy(cluster_name, log):
    personal_dir = common.PERSONAL_DIR / cluster_name

    common.run(
        ["terraform", "destroy", "-auto-approve", "-input=false"],
        cwd=personal_dir,
        log=log,
    )
    shutil.rmtree(personal_dir)


def destroy_clusters(targets):
    common.section("Terraform destroy")

    names = []
    for cluster in targets:
        names.append(cluster.name)
        common.start(f"{cluster.name:<32} destroying")
    print()
    common.info("Waiting (heartbeat every 30s)...")
    print()

    destroy_start = time.time()
    succeeded = common.run_in_parallel(names, "destroy", destroy)
    duration = common.elapsed_since(destroy_start)

    common.section("Summary")
    if succeeded:
        common.success(f"All {len(targets)} clusters destroyed in {duration}")
    else:
        common.failure(f"Some destroys failed - total time {duration}")
        sys.exit(1)


def main():
    common.clean_logs("*.destroy.log")
    clusters = common.load_clusters()

    targets = find_targets(clusters)
    if not targets:
        print()
        print(f"{common.YELLOW}Nothing to destroy.{common.RESET}")
        sys.exit(0)

    confirm_destruction(targets)
    clean_up_clusters(targets)
    destroy_clusters(targets)


if __name__ == "__main__":
    main()
