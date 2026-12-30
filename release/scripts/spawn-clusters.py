#!/usr/bin/env python3

import os
import re
import shutil
import sys
import time

import common

MODULES_DIR = common.REPO_ROOT / "deploy/infrastructure/modules"
MODULE_FILES = ["main.tf", "output.tf", "variables.gen.tf"]

# Variables substituted in the release tfvars, with an example value.
REQUIRED_VARIABLES = {
    "IMAGE": "docker.io/interuss/dss:v0.25.0",
    "ZONE_ID": "0AWSZONEID0",
    "GOOGLE_PROJECT_NAME": "interuss",
    "ZONE_NAME": "zonename",
}


def check_required_variables():
    for variable, example in REQUIRED_VARIABLES.items():
        if not os.environ.get(variable):
            common.die(
                f"{variable} env var is required (e.g. export {variable}={example})"
            )


def substitute_variables(text):
    """Replaces $VAR and ${VAR} by their value, for the required variables only."""
    for variable in REQUIRED_VARIABLES:
        value = os.environ[variable]
        text = text.replace("${" + variable + "}", value)
        text = re.sub(rf"\${variable}\b", lambda match: value, text)
    return text


def find_existing_configs(clusters):
    common.section("Check existing personal configs")

    existing = []
    for cluster in clusters:
        if cluster.personal_dir.is_dir():
            common.warn(f"exists  {cluster.personal_dir}")
            existing.append(cluster)
        else:
            common.info(f"ok      {cluster.personal_dir} (absent)")

    return existing


def copy_config(cluster):
    """Copies the terraform module and the release tfvars into personal/."""
    if cluster.cloud is None:
        common.die(f"cannot infer cloud for {cluster.name}")

    module = f"terraform-{cluster.cloud}-dss"
    module_dir = MODULES_DIR / module

    if not module_dir.is_dir():
        common.die(f"missing module {module_dir}")
    if not cluster.release_tfvars.is_file():
        common.die(f"missing release tfvars {cluster.release_tfvars}")

    cluster.personal_dir.mkdir(parents=True, exist_ok=True)

    for module_file in MODULE_FILES:
        source = module_dir / module_file
        if not source.is_file():
            common.die(f"{module_file} missing in {module_dir}")
        shutil.copy(source, cluster.personal_dir)

    tfvars = substitute_variables(cluster.release_tfvars.read_text())
    (cluster.personal_dir / "terraform.tfvars").write_text(tfvars)

    print(
        f"  {common.GREEN}+{common.RESET}  {common.BOLD}{cluster.name}{common.RESET}"
        f"  ← module:{module} + {cluster.name}.tfvars"
    )


def spawn(cluster_name, log):
    personal_dir = common.PERSONAL_DIR / cluster_name

    common.run(
        ["terraform", "init", "-input=false"],
        cwd=personal_dir,
        log=log,
    )
    common.run(
        ["terraform", "apply", "-auto-approve", "-input=false"],
        cwd=personal_dir,
        log=log,
    )


def main():
    check_required_variables()
    common.clean_logs("*.spawn.log")
    clusters = common.load_clusters()

    existing = find_existing_configs(clusters)

    overwrite = True
    if existing:
        print()
        if not common.confirm("Existing configs found. Proceed?"):
            print(f"{common.YELLOW}Aborted.{common.RESET}")
            sys.exit(0)
        overwrite = common.confirm("Overwrite module + tfvars in existing configs?")

    common.section("Copy configs into personal/")
    for cluster in clusters:
        if cluster in existing and not overwrite:
            common.info(f"{common.BOLD}{cluster.name}{common.RESET}  kept as-is")
        else:
            copy_config(cluster)

    common.section(f"Spawn {len(clusters)} clusters in parallel")
    common.info(f"logs: {common.LOG_DIR}")
    print()

    names = []
    for cluster in clusters:
        names.append(cluster.name)
        common.start(f"{cluster.name:<32} started")
    print()
    common.info("Waiting (heartbeat every 30s)...")
    print()

    spawn_start = time.time()
    succeeded = common.run_in_parallel(names, "spawn", spawn)

    duration = common.elapsed_since(spawn_start)

    common.section("Summary")
    if succeeded:
        common.success(f"All {len(clusters)} clusters up in {duration}")
    else:
        common.failure(f"Some clusters failed - total time {duration}")
        sys.exit(1)


if __name__ == "__main__":
    main()
