#!/usr/bin/env python3

import atexit
import os
import shutil
import sys
import time

import common

VERSIONS = ["v0.22.0", "v0.23.0", "v0.24.0", "v0.25.0"]

MONITORING_IMAGE = "interuss/monitoring:v0.40.0"

###############################################################################

DSS_REGISTRY = "docker.io/interuss/dss"
OAUTH_IMAGE = "interuss-local/dummy-oauth"
CRDB_IMAGE = "cockroachdb/cockroach:v24.1.3"

NETWORK = "dss-compat"
COMPAT_DIR = common.RELEASE_DIR / "compat"
COMPOSE = ["docker", "compose", "-f", COMPAT_DIR / "docker-compose.yaml"]
OAUTH_URL = "http://oauth:8085/token"

QUALIFIER_OUTPUT_DIR = common.RELEASE_DIR / "uss_qualifier_output/compat"

PASS = "PASS"
FAIL = "FAIL"
INFRA = "INFRA"

TERMINAL_SYMBOLS = {
    PASS: f"{common.GREEN}✓{common.RESET}",
    FAIL: f"{common.RED}✗{common.RESET}",
    INFRA: f"{common.RED}⨯{common.RESET}",
}

MARKDOWN_EMOJIS = {
    PASS: "✅",
    FAIL: "❌",
    INFRA: "❌",
}


def tear_down_stack():
    common.run_quietly([*COMPOSE, "down", "-v", "--remove-orphans"])


def wait_until_healthy(service):
    """Waits up to 3 minutes for a compose service to be healthy."""
    container_id = common.capture([*COMPOSE, "ps", "-q", service], check=False)
    if not container_id:
        return False

    state_format = (
        "{{.State.Status}}:{{if .State.Health}}{{.State.Health.Status}}{{end}}"
    )

    for attempt in range(90):
        state = common.capture(
            ["docker", "inspect", "-f", state_format, container_id],
            check=False,
        )
        if not state:
            state = "gone:"

        status = state.split(":")[0]
        if state == "running:healthy":
            return True
        if state == "running:unhealthy":
            return False
        if status in ("exited", "dead", "gone"):
            return False

        time.sleep(2)

    return False


def start_stack(version_a, version_b, log):
    """Starts a datastore migrated by version_b, shared by two core-service
    instances running version_a and version_b. Returns True if it is healthy."""
    os.environ["DSS_IMAGE_A"] = f"{DSS_REGISTRY}:{version_a}"
    os.environ["DSS_IMAGE_B"] = f"{DSS_REGISTRY}:{version_b}"

    tear_down_stack()

    if not common.run([*COMPOSE, "up", "-d"], log=log, check=False):
        return False
    if not wait_until_healthy("oauth"):
        return False
    if not wait_until_healthy("core-service-a"):
        return False
    if not wait_until_healthy("core-service-b"):
        return False

    return True


def run_prober(service, log):
    log.write_text("")

    return common.docker_run(
        image=MONITORING_IMAGE,
        command=[
            "pytest",
            ".",
            "-rsx",
            f"--dss-endpoint=http://{service}:8082",
            f"--rid-auth=DummyOAuth({OAUTH_URL},sub=fake_uss)",
            f"--rid-v2-auth=DummyOAuth({OAUTH_URL},sub=fake_uss)",
            f"--scd-auth1=DummyOAuth({OAUTH_URL},sub=fake_uss)",
            f"--scd-auth2=DummyOAuth({OAUTH_URL},sub=fake_uss2)",
            "--scd-api-version=1.0.0",
        ],
        name="dss-compat-prober",
        network=NETWORK,
        workdir="/app/monitoring/prober",
        log=log,
    )


def run_qualifier(output_dir, log):
    shutil.rmtree(output_dir, ignore_errors=True)
    output_dir.mkdir(parents=True)
    log.write_text("")

    return common.docker_run(
        image=MONITORING_IMAGE,
        command=["python", "main.py", "--config", "compat_config"],
        name="dss-compat-qualifier",
        network=NETWORK,
        workdir="/app/monitoring/uss_qualifier",
        run_as_current_user=True,
        env={
            "AUTH_SPEC": f"DummyOAuth({OAUTH_URL},uss_qualifier)",
            "AUTH_SPEC_2": f"DummyOAuth({OAUTH_URL},uss_qualifier_2)",
        },
        volumes={
            COMPAT_DIR / "qualifier_config.yaml": (
                "/app/monitoring/uss_qualifier/compat_config.yaml:ro"
            ),
            output_dir: "/app/monitoring/uss_qualifier/output",
        },
        log=log,
    )


def ok_or_fail(passed):
    if passed:
        return "ok"
    return "fail"


def test_upgrade(version_a, version_b):
    """Returns (verdict, detail) of upgrading a pool from version_a to version_b."""
    name = f"{version_a}_{version_b}"
    compose_log = common.LOG_DIR / f"{name}.compose.log"
    prober_a_log = common.LOG_DIR / f"{name}.prober-a.log"
    prober_b_log = common.LOG_DIR / f"{name}.prober-b.log"
    qualifier_log = common.LOG_DIR / f"{name}.qualifier.log"

    compose_log.write_text("")

    if not start_stack(version_a, version_b, compose_log):
        common.run([*COMPOSE, "logs"], log=compose_log, check=False)
        return INFRA, "stack did not come up"

    prober_a_passed = run_prober("core-service-a", prober_a_log)
    prober_b_passed = run_prober("core-service-b", prober_b_log)
    qualifier_passed = run_qualifier(QUALIFIER_OUTPUT_DIR / name, qualifier_log)

    detail = (
        f"prober-a={ok_or_fail(prober_a_passed)}"
        f" prober-b={ok_or_fail(prober_b_passed)}"
        f" qualifier={ok_or_fail(qualifier_passed)}"
    )

    if prober_a_passed and prober_b_passed and qualifier_passed:
        return PASS, detail
    return FAIL, detail


def ensure_oauth_image():
    common.section("Build dummy-oauth image (if missing)")

    if common.run_quietly(["docker", "image", "inspect", OAUTH_IMAGE]):
        common.ok(f"{OAUTH_IMAGE} already present")
        return

    log = common.LOG_DIR / "dummy-oauth-build.log"
    log.write_text("")
    common.run(
        [
            "docker",
            "build",
            "-f",
            "cmds/dummy-oauth/Dockerfile",
            "-t",
            OAUTH_IMAGE,
            ".",
        ],
        cwd=common.REPO_ROOT,
        log=log,
    )
    common.ok(f"built {OAUTH_IMAGE}")


def pull_images():
    common.section("Pull images")

    for version in VERSIONS:
        common.run(
            ["docker", "pull", "-q", f"{DSS_REGISTRY}:{version}"], log=os.devnull
        )
        common.info(f"{DSS_REGISTRY}:{version}")

    common.run(["docker", "pull", "-q", MONITORING_IMAGE], log=os.devnull)
    common.run(["docker", "pull", "-q", CRDB_IMAGE], log=os.devnull)


def upgrade_paths():
    """Returns the (version A, version B) pairs to test, B being newer than A."""
    paths = []
    for index_a, version_a in enumerate(VERSIONS):
        for version_b in VERSIONS[index_a + 1 :]:
            paths.append((version_a, version_b))
    return paths


def test_all_upgrades():
    """Returns {(version A, version B): verdict} for every upgrade path."""
    verdicts = {}
    paths = upgrade_paths()

    try:
        for number, (version_a, version_b) in enumerate(paths, start=1):
            common.section(
                f"[{number}/{len(paths)}] migrations {version_b}"
                f"  ·  A={version_a}  B={version_b}"
            )

            upgrade_start = time.time()
            verdict, detail = test_upgrade(version_a, version_b)
            verdicts[(version_a, version_b)] = verdict

            print(
                f"  {TERMINAL_SYMBOLS[verdict]}  {verdict}"
                f"  {common.DIM}({detail}){common.RESET}"
            )
            common.info(f"took {common.elapsed_since(upgrade_start)}")

    except KeyboardInterrupt:
        common.run_quietly(
            ["docker", "rm", "-f", "dss-compat-prober", "dss-compat-qualifier"]
        )
        sys.exit(130)

    return verdicts


def is_older(version_b, version_a):
    return VERSIONS.index(version_b) < VERSIONS.index(version_a)


def print_terminal_matrix(verdicts):
    common.section("Matrix (rows = A; columns = B, migrations applied by B)")

    header = "  " + " " * 14
    for version_b in VERSIONS:
        header += f"{version_b:<13}"
    print(header)

    for version_a in VERSIONS:
        row = f"  {version_a:<14}"
        for version_b in VERSIONS:
            if is_older(version_b, version_a):
                row += f"{common.DIM}·{common.RESET}"
            elif version_a == version_b:
                row += TERMINAL_SYMBOLS[PASS]
            elif (version_a, version_b) in verdicts:
                row += TERMINAL_SYMBOLS[verdicts[(version_a, version_b)]]
            else:
                row += " "
            row += " " * 12
        print(row)

    print()
    print(
        f"  {TERMINAL_SYMBOLS[PASS]} pass"
        f"   {TERMINAL_SYMBOLS[FAIL]} fail"
        f"   {TERMINAL_SYMBOLS[INFRA]} stack did not start"
    )


def release_link(version):
    url = f"https://github.com/interuss/dss/releases/tag/interuss%2Fdss%2F{version}"
    return f"[{version}]({url})"


def print_markdown_matrix(verdicts):
    common.section("Markdown")
    print()

    print(
        "The following matrix shows what is possible when a user wants to upgrade"
        " a pool on version A (rows) to"
    )
    print("version B (columns).")
    print(
        "The table always assumes a migration to the latest schema of the target"
        ' version B prior to DSS version upgrade per "Rolling upgrade procedure"'
        " below.  Where this cannot be accomplished (e.g., DSS version X cannot"
        " function with the latest schema of DSS version X+1), the transition"
        " will be indicated as incompatible."
    )

    header = "| A \\ B "
    separator = "|---"
    for version_b in VERSIONS:
        header += f"| {release_link(version_b)} "
        separator += "|---"
    print(header + "|")
    print(separator + "|")

    for version_a in VERSIONS:
        row = f"| **{release_link(version_a)}** "
        for version_b in VERSIONS:
            if is_older(version_b, version_a):
                cell = "⚪"
            elif version_a == version_b:
                cell = "✅"
            elif (version_a, version_b) in verdicts:
                cell = MARKDOWN_EMOJIS[verdicts[(version_a, version_b)]]
            else:
                cell = "⚪"
            row += f"| {cell} "
        print(row + "|")

    print(
        "✅ compatible · ⚠️ degraded, see explanation below · ❌ incompatible"
        " · ⚪ not evaluated"
    )


def main():
    common.LOG_DIR.mkdir(parents=True, exist_ok=True)
    QUALIFIER_OUTPUT_DIR.mkdir(parents=True, exist_ok=True)
    atexit.register(tear_down_stack)

    ensure_oauth_image()
    pull_images()

    matrix_start = time.time()
    verdicts = test_all_upgrades()
    tear_down_stack()

    print_terminal_matrix(verdicts)
    print(
        f"  {common.DIM}total: {common.elapsed_since(matrix_start)}"
        f"   logs: {common.LOG_DIR}"
        f"   reports: {QUALIFIER_OUTPUT_DIR}{common.RESET}"
    )

    print_markdown_matrix(verdicts)


if __name__ == "__main__":
    main()
