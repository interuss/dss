#!/usr/bin/env python3

import os
import re
import shutil
import zipfile

import common

USS_QUALIFIER_OUTPUT_DIR = common.RELEASE_DIR / "uss_qualifier_output"
BENCHMARKER_OUTPUT_DIR = common.RELEASE_DIR / "tests/benchmarker/output"
OUTPUT_DIR = common.RELEASE_DIR / "output"
STAGE_DIR = OUTPUT_DIR / ".stage"

# (output subdir, short name, display name)
DATASTORES = [
    ("cockroachdb", "crdb", "Cockroachdb"),
    ("yugabyte", "ybdb", "Yugabyte"),
    ("raft", "raft", "Raft"),
]

REDACTED_KEYS = [
    "aws_route53_zone_id",
    "google_project_name",
    "google_dns_managed_zone_name",
]

README_TEMPLATE = """\
# Validation of {version} with {display_name} datastore

## Infrastructure

The test were performed on a DSS Pool composed of two DSS instances deployed in two distinct cloud providers.
(AWS and Google Cloud) with production configuration (compute and storage).

For reference, the configuration of the deployment used are the ones below.

### AWS - terraform.tfvars

```hcl2
{aws_tfvars}```

### Google - terraform.tfvars

```hcl2
{google_tfvars}```

## Services

- The AWS instance was deployed using tanka
- The Google instance was deployed using helm


## Test driver

Prober, USS qualifier and benchmarker test runs have been performed from an AWS EC2 instance (m5.2xlarge, us-east-2) connected to public Internet outside of the Kubernetes clusters hosting the DSS instances.

Monitoring image: `{monitoring_version}`

"""


def read_release_version(tfvars):
    """Extracts "vX.Y.Z" from: image = "docker.io/interuss/dss:vX.Y.Z"."""
    match = re.search(
        r'^\s*image\s*=.*"[^"]*:([^"]+)"',
        tfvars.read_text(),
        re.MULTILINE,
    )
    if match is None:
        return ""
    return match.group(1)


def read_monitoring_version(report):
    """Extracts "vX.Y.Z" from: "codebase_version": "Interuss/monitoring/vX.Y.Z"."""
    if not report.is_file():
        return "unknown"

    match = re.search(r'"codebase_version"\s*:\s*"([^"]+)"', report.read_text())
    if match is None:
        return ""
    return match.group(1).split("/")[-1]


def redacted_tfvars(tfvars):
    """Returns the content of a .tfvars file without the irrelevant values."""
    if not tfvars.is_file():
        return ""

    content = tfvars.read_text()
    for key in REDACTED_KEYS:
        content = re.sub(rf'({key}\s*=\s*)"[^"]*"', r'\1"[REDACTED]"', content)
    return content


def tfvars_of(cluster_name):
    """Returns the personal tfvars if the cluster was spawned from this machine,
    the release tfvars otherwise."""
    personal_tfvars = common.PERSONAL_DIR / cluster_name / "terraform.tfvars"
    if personal_tfvars.is_file():
        return personal_tfvars

    release_tfvars = common.RELEASE_INFRA_DIR / f"{cluster_name}.tfvars"
    content = release_tfvars.read_text().replace("$IMAGE", os.environ.get("IMAGE", ""))

    staged_tfvars = STAGE_DIR / f"{cluster_name}.tfvars"
    staged_tfvars.write_text(content)
    return staged_tfvars


def resolve_release_version():
    image = os.environ.get("IMAGE")
    if image:
        return image.split(":")[-1]

    for tfvars in sorted(common.PERSONAL_DIR.glob("release-*-dss-*/terraform.tfvars")):
        version = read_release_version(tfvars)
        if version:
            return version

    common.die(
        "cannot determine release version (set $IMAGE or run spawn-clusters first)"
    )


def count_files(directory):
    count = 0
    for path in directory.rglob("*"):
        if path.is_file():
            count += 1
    return count


def write_readme(datastore_dir, version, display_name, tfvars, monitoring_version):
    readme = README_TEMPLATE.format(
        version=version,
        display_name=display_name,
        aws_tfvars=redacted_tfvars(tfvars["aws"]),
        google_tfvars=redacted_tfvars(tfvars["google"]),
        monitoring_version=monitoring_version,
    )
    (datastore_dir / "README.md").write_text(readme)
    print("  + README.md")


def write_prober_results(datastore_dir, tfvars, prober_logs, monitoring_version):
    prober_dir = datastore_dir / "prober"
    prober_dir.mkdir()

    filenames = {"aws": "dss1-aws.txt", "google": "dss2-google.txt"}
    for cloud, filename in filenames.items():
        endpoint = common.read_app_hostname(tfvars[cloud])
        if not endpoint:
            endpoint = "<unknown>"

        content = f"image: interuss/monitoring:{monitoring_version}\n"
        content += f"dss-endpoint: https://{endpoint}\n"
        if prober_logs[cloud].is_file():
            content += prober_logs[cloud].read_text()

        (prober_dir / filename).write_text(content)
        print(f"  + prober/{filename}")


def copy_qualifier_results(datastore_dir, qualifier_dir):
    if not qualifier_dir.is_dir():
        return

    destination = datastore_dir / "uss_qualifier"
    shutil.copytree(qualifier_dir, destination)
    print(f"  + uss_qualifier/  ({count_files(destination)} files)")


def copy_benchmark_charts(datastore_dir, short_name):
    benchmarker_dir = datastore_dir / "benchmarker"
    benchmarker_dir.mkdir()

    test_dirs = []
    for path in sorted(BENCHMARKER_OUTPUT_DIR.glob(f"*_{short_name}")):
        if path.is_dir():
            test_dirs.append(path)

    if not test_dirs:
        common.warn(f"missing: {BENCHMARKER_OUTPUT_DIR}/*_{short_name}")

    for test_dir in test_dirs:
        test_name = test_dir.name.removesuffix(f"_{short_name}")
        destination = benchmarker_dir / test_name
        destination.mkdir()

        for chart in test_dir.glob("*.png"):
            shutil.copy(chart, destination)

        print(f"  + benchmarker/{test_name}/  ({count_files(destination)} files)")


def build_datastore_dir(version, subdir, short_name, display_name):
    tfvars = {
        "aws": tfvars_of(f"release-aws-dss-{short_name}"),
        "google": tfvars_of(f"release-google-dss-{short_name}"),
    }
    prober_logs = {
        "aws": common.LOG_DIR / f"release-aws-dss-{short_name}.prober.log",
        "google": common.LOG_DIR / f"release-google-dss-{short_name}.prober.log",
    }
    benchmarker_log = common.LOG_DIR / f"{short_name}.benchmarker.log"
    qualifier_dir = USS_QUALIFIER_OUTPUT_DIR / short_name
    monitoring_version = read_monitoring_version(
        qualifier_dir / short_name / "report.json"
    )

    print(f"{common.BOLD}{common.CYAN}» {subdir}{common.RESET}  ({display_name})")

    expected_files = [
        tfvars["aws"],
        tfvars["google"],
        prober_logs["aws"],
        prober_logs["google"],
        benchmarker_log,
    ]
    for path in expected_files:
        if not path.exists():
            common.warn(f"missing: {path}")
    if not qualifier_dir.is_dir():
        common.warn(f"missing: {qualifier_dir}")

    datastore_dir = STAGE_DIR / version / subdir
    datastore_dir.mkdir()

    write_readme(datastore_dir, version, display_name, tfvars, monitoring_version)
    write_prober_results(datastore_dir, tfvars, prober_logs, monitoring_version)
    copy_qualifier_results(datastore_dir, qualifier_dir)
    copy_benchmark_charts(datastore_dir, short_name)


def zip_results(version):
    zip_path = OUTPUT_DIR / f"{version}.zip"
    zip_path.unlink(missing_ok=True)

    shutil.make_archive(
        OUTPUT_DIR / version,
        "zip",
        root_dir=STAGE_DIR,
        base_dir=version,
    )
    shutil.rmtree(STAGE_DIR)

    return zip_path


def print_zip_summary(zip_path):
    common.section("Done")

    size_in_mb = zip_path.stat().st_size / 1024 / 1024
    print(f"  {common.BOLD}{common.GREEN}{zip_path}{common.RESET}  ({size_in_mb:.1f}M)")
    print()

    with zipfile.ZipFile(zip_path) as archive:
        entries = archive.infolist()

    for entry in entries[-6:]:
        print(f"  {entry.file_size:>9}  {entry.filename}")

    total_size = 0
    for entry in entries:
        total_size += entry.file_size
    print(f"  {total_size:>9}  {len(entries)} files")


def main():
    version = resolve_release_version()
    print(f"release version: {version}")
    print()

    shutil.rmtree(STAGE_DIR, ignore_errors=True)
    (STAGE_DIR / version).mkdir(parents=True)

    for subdir, short_name, display_name in DATASTORES:
        build_datastore_dir(version, subdir, short_name, display_name)

    zip_path = zip_results(version)
    print_zip_summary(zip_path)


if __name__ == "__main__":
    main()
