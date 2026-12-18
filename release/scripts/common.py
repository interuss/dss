import os
import re
import shutil
import signal
import subprocess
import sys
import threading
import time
import urllib.request
from dataclasses import dataclass
from pathlib import Path

SCRIPT_DIR = Path(__file__).resolve().parent
RELEASE_DIR = SCRIPT_DIR.parent
REPO_ROOT = RELEASE_DIR.parent
PERSONAL_DIR = REPO_ROOT / "deploy/infrastructure/personal"
RELEASE_INFRA_DIR = RELEASE_DIR / "infrastructure"
LOG_DIR = RELEASE_DIR / "logs"

HELM_RELEASE = "dss"
TANKA_WORKSPACES_ROOT = REPO_ROOT / "deploy/services/tanka/workspace"

sys.stdout.reconfigure(line_buffering=True)
signal.signal(signal.SIGTERM, lambda signum, frame: sys.exit(143))

if sys.stdout.isatty():
    BOLD = "\033[1m"
    DIM = "\033[2m"
    RESET = "\033[0m"
    RED = "\033[31m"
    GREEN = "\033[32m"
    YELLOW = "\033[33m"
    BLUE = "\033[34m"
    CYAN = "\033[36m"
else:
    BOLD = ""
    DIM = ""
    RESET = ""
    RED = ""
    GREEN = ""
    YELLOW = ""
    BLUE = ""
    CYAN = ""


# ---------------------------------------------------------------------------
# Output
# ---------------------------------------------------------------------------


def section(title):
    print()
    print(f"{BOLD}{CYAN}» {title}{RESET}")
    print(f"{DIM}{'─' * 60}{RESET}")


def ok(message):
    print(f"  {GREEN}✓{RESET}  {message}")


def fail(message):
    print(f"  {RED}✗{RESET}  {message}")


def info(message):
    print(f"  {DIM}•{RESET}  {message}")


def start(message):
    print(f"  {BLUE}▶{RESET}  {message}")


def warn(message):
    print(f"  {YELLOW}!{RESET}  {message}")


def success(message):
    print(f"  {BOLD}{GREEN}{message}{RESET}")


def failure(message):
    print(f"  {BOLD}{RED}{message}{RESET}")


def die(message):
    print(f"{RED}ERROR{RESET} {message}", file=sys.stderr)
    sys.exit(1)


def confirm(question):
    answer = input(f"{BOLD}{question} [y/N]:{RESET} ")
    return answer.lower() in ("y", "yes")


def format_duration(seconds):
    seconds = int(seconds)
    minutes = seconds // 60
    seconds = seconds % 60
    return f"{minutes}m{seconds:02d}s"


def elapsed_since(start_time):
    return format_duration(time.time() - start_time)


# ---------------------------------------------------------------------------
# Commands
# ---------------------------------------------------------------------------


def run(command, log=None, cwd=None, input=None, check=True):
    """Runs a command and returns True if it succeeded.

    When a log file is given, the command output is appended to it.
    When check is True, a failure raises CalledProcessError.
    """
    if log is None:
        result = subprocess.run(command, cwd=cwd, input=input, text=True)
    else:
        with open(log, "a") as log_file:
            result = subprocess.run(
                command,
                cwd=cwd,
                input=input,
                text=True,
                stdout=log_file,
                stderr=subprocess.STDOUT,
            )

    if check and result.returncode != 0:
        raise subprocess.CalledProcessError(result.returncode, command)

    return result.returncode == 0


def run_quietly(command):
    """Runs a command, discards its output and returns True if it succeeded."""
    return run(command, log=os.devnull, check=False)


def capture(command, cwd=None, check=True):
    """Runs a command and returns its stripped standard output.

    When check is False, errors are ignored and stderr is discarded.
    """
    if check:
        stderr = None
    else:
        stderr = subprocess.DEVNULL

    result = subprocess.run(
        command,
        cwd=cwd,
        text=True,
        stdout=subprocess.PIPE,
        stderr=stderr,
        check=check,
    )
    return result.stdout.strip()


def run_in_parallel(names, log_suffix, job):
    """Calls job(name, log) for each name, each in its own thread.

    The log of each job is LOG_DIR/<name>.<log_suffix>.log. A job fails when it
    raises an exception. Prints the result of each job as soon as it ends, and
    the jobs still running every 30 seconds.

    Returns True if all jobs succeeded.
    """
    logs = {}
    for name in names:
        logs[name] = LOG_DIR / f"{name}.{log_suffix}.log"

    succeeded = {}
    durations = {}

    def run_job(name):
        job_start = time.time()
        logs[name].write_text("")
        try:
            job(name, logs[name])
            succeeded[name] = True
        except Exception as error:
            with open(logs[name], "a") as log_file:
                print(f"\n{error}", file=log_file)
            succeeded[name] = False
        durations[name] = elapsed_since(job_start)

    threads = {}
    for name in names:
        threads[name] = threading.Thread(target=run_job, args=(name,), daemon=True)
        threads[name].start()

    batch_start = time.time()
    last_heartbeat = time.time()
    finished = []

    while len(finished) < len(names):
        time.sleep(1)

        for name in names:
            if name in finished or threads[name].is_alive():
                continue
            finished.append(name)
            if succeeded[name]:
                ok(f"{name:<32} done   in {durations[name]}")
            else:
                fail(f"{name:<32} FAILED in {durations[name]}  → {logs[name]}")

        all_finished = len(finished) == len(names)
        if not all_finished and time.time() - last_heartbeat >= 30:
            running = []
            for name in names:
                if name not in finished:
                    running.append(name)
            print(
                f"  {YELLOW}⏳{RESET}  {DIM}{time.strftime('%H:%M:%S')}{RESET}"
                f"  elapsed {elapsed_since(batch_start)}"
                f" - still running: {' '.join(running)}"
            )
            last_heartbeat = time.time()

    return all(succeeded.values())


def clean_logs(pattern):
    for log in LOG_DIR.glob(pattern):
        log.unlink()


# ---------------------------------------------------------------------------
# Clusters
# ---------------------------------------------------------------------------


def read_app_hostname(tfvars):
    """Returns the app_hostname of a .tfvars file, or "" if not found."""
    tfvars = Path(tfvars)
    if not tfvars.is_file():
        return ""

    match = re.search(
        r'^\s*app_hostname\s*=\s*"([^"]+)"',
        tfvars.read_text(),
        re.MULTILINE,
    )
    if match is None:
        return ""
    return match.group(1)


@dataclass
class Cluster:
    """A release cluster, named release-{cloud}-dss-{datastore}."""

    name: str

    @property
    def cloud(self):
        if "aws" in self.name:
            return "aws"
        if "google" in self.name:
            return "google"
        return None

    @property
    def datastore(self):
        return self.name.split("-")[-1]

    @property
    def release_tfvars(self):
        return RELEASE_INFRA_DIR / f"{self.name}.tfvars"

    @property
    def hostname(self):
        return read_app_hostname(self.release_tfvars)

    @property
    def personal_dir(self):
        return PERSONAL_DIR / self.name

    def terraform_output(self, key, check=True):
        command = [
            "terraform",
            f"-chdir={self.personal_dir}",
            "output",
            "-raw",
            key,
        ]
        return capture(command, check=check)

    def get_workspace(self, check=True):
        workspace = self.terraform_output("workspace_location", check=check)
        if not workspace:
            return None
        return Path(workspace)

    def get_context(self, check=True):
        return self.terraform_output("cluster_context", check=check)

    def get_tanka_workspace(self, check=True):
        workspace = self.get_workspace(check=check)
        if workspace is None:
            return None
        return TANKA_WORKSPACES_ROOT / workspace.name


def load_clusters():
    """Returns the clusters defined by release/infrastructure/*.tfvars."""
    clusters = []
    for tfvars in sorted(RELEASE_INFRA_DIR.glob("*.tfvars")):
        clusters.append(Cluster(tfvars.stem))

    if not clusters:
        die(f"no *.tfvars found in {RELEASE_INFRA_DIR}")

    return clusters


# ---------------------------------------------------------------------------
# Docker
# ---------------------------------------------------------------------------


def docker_run(
    image,
    command,
    name,
    network,
    workdir,
    log,
    run_as_current_user=False,
    env=None,
    volumes=None,
    check=False,
):
    """Runs a command in a temporary container and returns True if it succeeded."""
    docker_command = [
        "docker",
        "run",
        "--rm",
        "--name",
        name,
        "--network",
        network,
        "-w",
        workdir,
    ]

    if run_as_current_user:
        docker_command += ["-u", f"{os.getuid()}:{os.getgid()}"]

    if env is not None:
        for key, value in env.items():
            docker_command += ["-e", f"{key}={value}"]

    if volumes is not None:
        for host_path, container_path in volumes.items():
            docker_command += ["-v", f"{host_path}:{container_path}"]

    docker_command.append(image)
    docker_command += command

    return run(docker_command, log=log, check=check)


def start_dummy_oauth(image, container, network, port, volumes=None):
    """Starts a dummy OAuth server in a test network and waits until it answers."""
    run_quietly(["docker", "rm", "-f", container])
    run_quietly(["docker", "network", "create", network])
    ok(f"network {network}")

    docker_command = [
        "docker",
        "run",
        "-d",
        "--name",
        container,
        "--network",
        network,
        "-p",
        f"{port}:{port}",
    ]

    if volumes is not None:
        for host_path, container_path in volumes.items():
            docker_command += ["-v", f"{host_path}:{container_path}"]

    docker_command += [image, "-private_key_file", "/var/test-certs/auth2.key"]
    run(docker_command, log=os.devnull)

    token_url = f"http://localhost:{port}/token?intended_audience=-&scope=-"
    for attempt in range(30):
        try:
            with urllib.request.urlopen(token_url, timeout=5):
                ok(f"dummy-oauth listening on :{port}")
                return
        except OSError:
            time.sleep(1)

    die(f"dummy-oauth not reachable on :{port} after 30s")


def stop_test_containers(container_prefix, oauth_container, network):
    """Stops the test containers, the dummy OAuth server and the test network."""
    running = capture(["docker", "ps", "--format", "{{.Names}}"], check=False)

    to_stop = []
    for container in running.split():
        if re.match(container_prefix, container):
            to_stop.append(container)

    if to_stop:
        run_quietly(["docker", "stop", *to_stop])

    run_quietly(["docker", "stop", oauth_container])
    run_quietly(["docker", "rm", oauth_container])
    run_quietly(["docker", "network", "rm", network])


def ensure_docker():
    """Installs Docker from download.docker.com on Debian if missing."""
    if shutil.which("docker"):
        ok("docker already present")
        return

    info("installing from download.docker.com ...")
    log = LOG_DIR / "docker-install.log"
    log.write_text("")

    os_release = Path("/etc/os-release").read_text()
    codename = re.search(r'^VERSION_CODENAME="?([^"\n]*)', os_release, re.MULTILINE)
    architecture = capture(["dpkg", "--print-architecture"])
    keyring = Path("/etc/apt/keyrings/docker.asc")

    run(["apt-get", "update"], log=log)
    run(["apt-get", "install", "-y", "ca-certificates", "curl"], log=log)
    run(["install", "-m", "0755", "-d", keyring.parent], log=log)
    run(
        [
            "curl",
            "-fsSL",
            "https://download.docker.com/linux/debian/gpg",
            "-o",
            keyring,
        ],
        log=log,
    )
    keyring.chmod(0o644)

    sources = Path("/etc/apt/sources.list.d/docker.sources")
    sources.write_text(
        "Types: deb\n"
        "URIs: https://download.docker.com/linux/debian\n"
        f"Suites: {codename.group(1)}\n"
        "Components: stable\n"
        f"Architectures: {architecture}\n"
        f"Signed-By: {keyring}\n"
    )

    run(["apt-get", "update"], log=log)
    run(
        [
            "apt-get",
            "install",
            "-y",
            "docker-ce",
            "docker-ce-cli",
            "containerd.io",
            "docker-buildx-plugin",
            "docker-compose-plugin",
        ],
        log=log,
    )
    ok("docker installed")
