#!/usr/bin/env python3

import atexit
import os
import re
import sys
import time

import common

TESTS_DIR = common.RELEASE_DIR / "tests"
OUTPUT_DIR = common.RELEASE_DIR / "uss_qualifier_output"
CACHE_DIR = common.RELEASE_DIR / ".templates_cache"

MONITORING_IMAGE = os.environ.get("MONITORING_IMAGE") or "interuss/monitoring:latest"
DUMMY_OAUTH_IMAGE = os.environ.get("DUMMY_OAUTH_IMAGE") or "release-dummy-oauth"

TEST_NETWORK = "dss-release-test-net"
OAUTH_CONTAINER = "dss-release-dummy-oauth"
OAUTH_PORT = 8085
OAUTH_URL = f"http://{OAUTH_CONTAINER}:{OAUTH_PORT}/token"

TIME_BASED_NOTIFICATION_INDEX = re.compile(
    r"^\s*enable_time_based_notification_index\s*=\s*true",
    re.MULTILINE,
)


def clean_previous_logs():
    common.clean_logs("*.prober.log")
    common.clean_logs("*.prober.junit.xml")
    common.clean_logs("*.uss_qualifier.log")
    common.clean_logs("dummy-oauth-*.log")


def check_hostnames(clusters):
    common.section("Resolve app_hostnames")

    for cluster in clusters:
        if not cluster.hostname:
            common.die(f"app_hostname missing in {cluster.name}.tfvars")
        common.info(f"{cluster.name:<32} {cluster.hostname}")


def ensure_dummy_oauth_image():
    common.section("Pull or build dummy-oauth image (if missing)")

    if common.run_quietly(["docker", "image", "inspect", DUMMY_OAUTH_IMAGE]):
        common.ok(f"{DUMMY_OAUTH_IMAGE} already present")
        return

    pulled = common.run(
        ["docker", "pull", DUMMY_OAUTH_IMAGE],
        log=common.LOG_DIR / "dummy-oauth-pull.log",
        check=False,
    )
    if pulled:
        common.ok(f"pulled {DUMMY_OAUTH_IMAGE}")
        return

    common.info(f"building from {common.REPO_ROOT}/cmds/dummy-oauth/Dockerfile ...")
    common.run(
        [
            "docker",
            "build",
            "-f",
            "cmds/dummy-oauth/Dockerfile",
            "-t",
            DUMMY_OAUTH_IMAGE,
            ".",
        ],
        cwd=common.REPO_ROOT,
        log=common.LOG_DIR / "dummy-oauth-build.log",
    )
    common.ok(f"built {DUMMY_OAUTH_IMAGE}")


def run_prober(cluster):
    """Runs the prober against one DSS instance. Returns True if it passed."""
    endpoint = f"https://{cluster.hostname}"
    log = common.LOG_DIR / f"{cluster.name}.prober.log"
    junit = common.LOG_DIR / f"{cluster.name}.prober.junit.xml"

    # docker -v <file>:<file> requires the host file to exist
    junit.write_text("")

    common.start(f"{cluster.name:<32} {endpoint}")

    pytest_command = [
        "pytest",
        ".",
        "-rsx",
        "--junitxml=/app/test_result",
        f"--dss-endpoint={endpoint}",
        f"--rid-auth=DummyOAuth({OAUTH_URL},sub=fake_uss)",
        f"--rid-v2-auth=DummyOAuth({OAUTH_URL},sub=fake_uss)",
        f"--scd-auth1=DummyOAuth({OAUTH_URL},sub=fake_uss)",
        f"--scd-auth2=DummyOAuth({OAUTH_URL},sub=fake_uss2)",
        "--scd-api-version=1.0.0",
        "--heavy_traffic_concurrent_workers=2",
    ]

    tfvars = cluster.release_tfvars.read_text()
    if TIME_BASED_NOTIFICATION_INDEX.search(tfvars):
        pytest_command.append("--scd-time-based-notification-index=true")

    prober_start = time.time()
    passed = common.docker_run(
        image=MONITORING_IMAGE,
        command=pytest_command,
        name=f"dss-release-prober-{cluster.name}",
        network=TEST_NETWORK,
        workdir="/app/monitoring/prober",
        volumes={junit: "/app/test_result"},
        log=log,
    )
    duration = common.elapsed_since(prober_start)

    if passed:
        common.ok(f"prober ok in {duration}")
    else:
        common.fail(f"prober FAILED in {duration} - log: {log}")

    return passed


def run_probers(clusters):
    """Runs the prober against each DSS instance, one after the other."""
    common.section(f"Phase 1 - prober against {len(clusters)} endpoints (sequential)")

    phase_start = time.time()
    all_passed = True
    for cluster in clusters:
        passed = run_prober(cluster)
        if not passed:
            all_passed = False

    common.info(f"phase 1 total: {common.elapsed_since(phase_start)}")
    return all_passed


def run_qualifier(config, log):
    output_dir = OUTPUT_DIR / config
    output_dir.mkdir(parents=True, exist_ok=True)

    common.docker_run(
        image=MONITORING_IMAGE,
        command=[
            "uv",
            "run",
            "main.py",
            "--config",
            f"configurations.personal.{config}",
        ],
        name=f"dss-release-qual-{config}",
        network=TEST_NETWORK,
        workdir="/app/monitoring/uss_qualifier",
        run_as_current_user=True,
        env={
            "PYTHONUNBUFFERED": "1",
            "AUTH_SPEC": f"DummyOAuth({OAUTH_URL},uss_qualifier)",
            "AUTH_SPEC_2": f"DummyOAuth({OAUTH_URL},uss_qualifier_2)",
        },
        volumes={
            TESTS_DIR: "/app/monitoring/uss_qualifier/configurations/personal",
            output_dir: "/app/monitoring/uss_qualifier/output",
            CACHE_DIR: "/app/monitoring/uss_qualifier/.templates_cache",
        },
        log=log,
        check=True,
    )


def find_qualifier_configs():
    configs = []
    for path in sorted(TESTS_DIR.iterdir()):
        if path.is_file() and path.suffix in (".yaml", ".yml"):
            configs.append(path.stem)
    return configs


def run_qualifiers(configs):
    """Runs each uss_qualifier configuration, in parallel."""
    print(f"  found {len(configs)} config(s): {' '.join(configs)}")
    print()
    for config in configs:
        common.start(f"configurations.personal.{config:<24} started")
    print()

    phase_start = time.time()
    all_passed = common.run_in_parallel(configs, "uss_qualifier", run_qualifier)
    common.info(f"phase 2 total: {common.elapsed_since(phase_start)}")

    return all_passed


def print_summary(probers_passed, qualifiers_passed):
    common.section("Summary")
    print(f"  prober junits  : {common.LOG_DIR}/*.prober.junit.xml")
    print(f"  uss_qualifier  : {OUTPUT_DIR}/<config>/")
    print(f"  logs           : {common.LOG_DIR}")
    print()

    if probers_passed and qualifiers_passed:
        common.success("ALL PASSED")
    else:
        phase1 = 0 if probers_passed else 1
        phase2 = 0 if qualifiers_passed else 1
        common.failure(f"FAILED - phase1={phase1} phase2={phase2}")
        sys.exit(1)


def main():
    OUTPUT_DIR.mkdir(parents=True, exist_ok=True)
    CACHE_DIR.mkdir(parents=True, exist_ok=True)
    clean_previous_logs()
    clusters = common.load_clusters()

    common.section("Install Docker (if missing)")
    common.ensure_docker()
    atexit.register(
        common.stop_test_containers,
        container_prefix=r"dss-release-(prober|qual)-",
        oauth_container=OAUTH_CONTAINER,
        network=TEST_NETWORK,
    )

    check_hostnames(clusters)
    ensure_dummy_oauth_image()

    common.section("Start test network + dummy-oauth")
    common.start_dummy_oauth(
        image=DUMMY_OAUTH_IMAGE,
        container=OAUTH_CONTAINER,
        network=TEST_NETWORK,
        port=OAUTH_PORT,
    )

    probers_passed = run_probers(clusters)

    common.section("Phase 2 - uss_qualifier configs (parallel)")
    configs = find_qualifier_configs()
    if not configs:
        common.warn(f"no *.yaml configs in {TESTS_DIR}")
        if probers_passed:
            sys.exit(0)
        else:
            sys.exit(1)

    qualifiers_passed = run_qualifiers(configs)

    print_summary(probers_passed, qualifiers_passed)


if __name__ == "__main__":
    main()
