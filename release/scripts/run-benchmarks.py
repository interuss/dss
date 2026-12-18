#!/usr/bin/env python3

import atexit
import os
import sys
import time

import common

BENCHMARKER_DIR = common.RELEASE_DIR / "tests/benchmarker"

MONITORING_IMAGE = os.environ.get("MONITORING_IMAGE") or "interuss/monitoring:latest"
DUMMY_OAUTH_IMAGE = os.environ.get("DUMMY_OAUTH_IMAGE") or "interuss/dummy-oauth"

TEST_NETWORK = "dss-release-benchmarker-net"
OAUTH_CONTAINER = "dss-release-benchmarker-oauth"
OAUTH_PORT = 8085
OAUTH_URL = f"http://{OAUTH_CONTAINER}:{OAUTH_PORT}/token"


def find_configs_by_pool():
    """Returns {pool: [config names]} from the <test>_<pool>.jsonnet files."""
    configs_by_pool = {}

    for path in sorted(BENCHMARKER_DIR.glob("*_*.jsonnet")):
        config = path.stem
        pool = config.split("_")[-1]

        if pool not in configs_by_pool:
            configs_by_pool[pool] = []
        configs_by_pool[pool].append(config)

    if not configs_by_pool:
        common.die(f"no *_<pool>.jsonnet configs in {BENCHMARKER_DIR}")

    return configs_by_pool


def run_benchmark(config, log):
    with open(log, "a") as log_file:
        now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
        print(f"===== {config} ({now})", file=log_file)

    common.docker_run(
        image=MONITORING_IMAGE,
        command=[
            "uv",
            "run",
            "benchmark.py",
            "--config",
            f"file:///benchmarker/{config}.jsonnet",
            "--output-dir",
            f"/benchmarker/output/{config}",
        ],
        name=f"dss-release-bench-{config}",
        network=TEST_NETWORK,
        workdir="/app/monitoring/benchmarker",
        run_as_current_user=True,
        env={
            "PYTHONUNBUFFERED": "1",
            "AUTH_SPEC": f"DummyOAuth({OAUTH_URL},benchmarker)",
        },
        volumes={BENCHMARKER_DIR: "/benchmarker"},
        log=log,
        check=True,
    )


def run_benchmarks(configs_by_pool):
    """Benchmarks the pools in parallel, and the configs of a pool one after the
    other. A pool stops at its first failed config."""
    pools = sorted(configs_by_pool)
    common.section(f"Benchmarks - {len(pools)} pool(s) in parallel: {' '.join(pools)}")

    for pool in pools:
        common.start(f"{pool:<8} {' '.join(configs_by_pool[pool])}")
    print()

    def benchmark_pool(pool, log):
        for config in configs_by_pool[pool]:
            run_benchmark(config, log)

    benchmarks_start = time.time()
    succeeded = common.run_in_parallel(pools, "benchmarker", benchmark_pool)
    common.info(f"total: {common.elapsed_since(benchmarks_start)}")

    return succeeded


def print_summary(succeeded):
    common.section("Summary")
    print(f"  outputs : {BENCHMARKER_DIR}/output/<config>/")
    print(f"  logs    : {common.LOG_DIR}/<pool>.benchmarker.log")
    print()

    if succeeded:
        common.success("ALL DONE")
    else:
        common.failure("FAILED")
        sys.exit(1)


def main():
    common.section("Install Docker (if missing)")
    common.ensure_docker()
    atexit.register(
        common.stop_test_containers,
        container_prefix=r"dss-release-bench-",
        oauth_container=OAUTH_CONTAINER,
        network=TEST_NETWORK,
    )

    common.section("Start test network + dummy-oauth")
    common.start_dummy_oauth(
        image=DUMMY_OAUTH_IMAGE,
        container=OAUTH_CONTAINER,
        network=TEST_NETWORK,
        port=OAUTH_PORT,
        volumes={common.REPO_ROOT / "build/test-certs": "/var/test-certs:ro"},
    )

    configs_by_pool = find_configs_by_pool()
    succeeded = run_benchmarks(configs_by_pool)
    print_summary(succeeded)


if __name__ == "__main__":
    main()
