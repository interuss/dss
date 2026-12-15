"""Checks the user journeys of docs/journeys.yml.

A value name is either a Terraform variable or output (described in TFVARS.gen.md)
or a value declared in docs/values.yml, which must not repeat a Terraform name.

For each page listed in a journey:
- front matter has `kind` and `applies_to`, whose values are journey names of
  docs/journeys.yml or options from APPLIES_TO_OPTIONS;
- every name in its `inputs` / `outputs` boxes is a known value name;
- each tab set using a standard label lists every option of its group, in order.
For each journey: every input of a page is an output of an earlier page.
Pages not listed in any journey are not checked.

Problems are logged as warnings, so `mkdocs build --strict` (make check-docs) fails.
"""

import glob
import logging
import os
import re

import yaml

log = logging.getLogger("mkdocs.hooks.journeys")

KINDS = {"procedure", "background", "reference"}
# Besides the journey names of docs/journeys.yml.
APPLIES_TO_OPTIONS = {
    "all",
    "cockroachdb",
    "yugabytedb",
    "raftstore",
    "helm",
    "tanka",
    "aws",
    "google-cloud",
    "existing-cluster",
    "minikube",
}
TAB_GROUPS = [
    ["CockroachDB", "YugabyteDB", "Raftstore"],
    ["Helm", "Tanka"],
    ["AWS", "Google Cloud", "Existing cluster", "Minikube"],
]
TERRAFORM_MODULES = "deploy/infrastructure/modules/terraform-*-dss"

_FRONT_MATTER = re.compile(r"\A---\n(.*?)\n---\n", re.S)
_BOX = re.compile(r"^[!?]{3}\+? (inputs|outputs)\b.*\n((?:[ \t]*\n| {4}.*\n)*)", re.M)
_NAME = re.compile(r"^ {4}[-*] `([a-z0-9_]+)`", re.M)
_TAB = re.compile(r"^(\s*)=== \"(.+)\"")
_TERRAFORM_NAME = re.compile(r'^(?:variable|output) "([a-z0-9_]+)"', re.M)


def _load_yaml(path):
    if not os.path.exists(path):
        return {}
    with open(path, encoding="utf-8") as f:
        return yaml.safe_load(f) or {}


def _terraform_names(repo):
    """Variables and outputs of every Terraform module."""
    names = set()
    for module in glob.glob(os.path.join(repo, TERRAFORM_MODULES)):
        for file in ("variables.gen.tf", "output.tf"):
            path = os.path.join(module, file)
            if os.path.exists(path):
                with open(path, encoding="utf-8") as f:
                    names |= set(_TERRAFORM_NAME.findall(f.read()))
    return names


def _tab_sets(text):
    """Yields the labels of each top-level tab set, in order."""
    labels, indent = [], None
    for line in text.splitlines():
        m = _TAB.match(line)
        if m and indent in (None, len(m.group(1))):
            labels.append(m.group(2))
            indent = len(m.group(1))
        elif (
            line.strip()
            and indent is not None
            and len(line) - len(line.lstrip()) <= indent
        ):
            yield labels
            labels, indent = [], None
    if labels:
        yield labels


def _check_page(page, text, known, applies_to_allowed):
    """Returns the (inputs, outputs) of a page, logging its problems."""
    m = _FRONT_MATTER.match(text)
    meta = (yaml.safe_load(m.group(1)) if m else None) or {}
    if meta.get("kind") not in KINDS:
        log.warning(
            f"{page}: front matter needs `kind:` set to one of {sorted(KINDS)}."
        )
    applies_to = meta.get("applies_to") or []
    if not applies_to or set(applies_to) - applies_to_allowed:
        log.warning(
            f"{page}: front matter needs `applies_to:` with values from {sorted(applies_to_allowed)}."
        )

    boxes = {"inputs": set(), "outputs": set()}
    for kind, body in _BOX.findall(text):
        boxes[kind] |= set(_NAME.findall(body))
    for name in sorted((boxes["inputs"] | boxes["outputs"]) - known):
        log.warning(
            f"{page}: `{name}` is neither a Terraform variable or output nor declared in "
            "docs/values.yml: fix the name, or declare it in docs/values.yml."
        )

    for labels in _tab_sets(text):
        for group in TAB_GROUPS:
            if set(labels) & set(group) and labels != group:
                log.warning(
                    f"{page}: tabs {labels} should be exactly {group}, in this order."
                )
    return boxes["inputs"], boxes["outputs"]


def on_pre_build(config, **kwargs):
    docs = config["docs_dir"]
    journeys = _load_yaml(os.path.join(docs, "journeys.yml")).get("journeys") or {}
    values = _load_yaml(os.path.join(docs, "values.yml")).get("values") or {}

    terraform = _terraform_names(os.path.dirname(config["config_file_path"]))
    for name in sorted(values.keys() & terraform):
        log.warning(
            f"docs/values.yml: `{name}` is a Terraform name, described in TFVARS.gen.md: "
            "remove it from docs/values.yml."
        )
    known = terraform | values.keys()
    applies_to_allowed = APPLIES_TO_OPTIONS | journeys.keys()

    pages = {}
    for page in sorted({p for steps in journeys.values() for p in steps or []}):
        path = os.path.join(docs, page)
        if not os.path.exists(path):
            log.warning(f"docs/journeys.yml lists {page}, which does not exist.")
            continue
        with open(path, encoding="utf-8") as f:
            pages[page] = _check_page(page, f.read(), known, applies_to_allowed)

    for role, steps in journeys.items():
        available = set()
        for page in steps or []:
            inputs, outputs = pages.get(page, (set(), set()))
            for name in sorted(inputs - available):
                log.warning(
                    f"{page} needs `{name}`, which no earlier page in '{role}' produces: "
                    f"add a step before it, or list `{name}` in the outputs of an earlier page."
                )
            available |= outputs
