# Releasing the DSS

This document is the release process for InterUSS committers to follow. Release notes are on the [releases page](https://github.com/interuss/dss/releases).

## Versions

Releases are git tags `interuss/dss/vX.Y.Z[-W]`, following [semantic versioning](https://semver.org).

- **Release candidates** (`vX.Y.Z-rcN`) are for early adopters and should be considered experimental because no validation is required.
- **Stable versions** (`vX.Y.Z`) are usually a promoted release candidate. Before a stable version is published, it must be complete [the release candidate validation procedure](./release/README.md) with acceptable results.

The [validation artifacts](#validation-artifacts) are attached to the release. A discussion page with extended validation information may also be created.

To choose the version, start from the anticipated version in [NEXT_RELEASE_NOTES.md](NEXT_RELEASE_NOTES.md).

## Publish a release candidate

1. Check that [CI](https://github.com/interuss/dss/actions/workflows/ci.yml) is green on `master`.
2. Go to [Releases → Draft a new release](https://github.com/interuss/dss/releases/new):
   - **Tag:** `interuss/dss/vX.Y.Z-rcN` on `master`. **Title:** `vX.Y.Z-rcN`.
   - Click **Generate release notes**, then paste the pending content of NEXT_RELEASE_NOTES.md at the top.
   - Select release label: `Pre-release`
   - Click **Publish release**. This pushes the tag.
3. Wait for [dss-publish.yml](.github/workflows/dss-publish.yml) to build, sign and push `docker.io/interuss/dss:vX.Y.Z-rcN`.
4. Validate the release candidate:
   1. Follow [release/README.md](release/README.md) with `IMAGE=docker.io/interuss/dss:vX.Y.Z-rcN`.
   2. Edit the release: add a **Validation** section that gives the monitoring version used and summarizes the results, then attach the artifacts.
   3. If problems or shortcomings preventing release are found, validation on this candidate can stop.  Once these are resolved, begin the process again with the next release candidate.

## Promote to stable

After a release candidate has been sufficiently validated by both the required validation process and any additional validation that may be appropriate, promote the validated release candidate to a full release.

1. Create and push a new tag of the form `interuss/dss/vX.Y.Z` to the repo at the same commit as the `interuss/dss/vX.Y.Z-rcN` release candidate that was successfully validated.
2. Wait for [dss-publish.yml](.github/workflows/dss-publish.yml) to build, sign and push `docker.io/interuss/dss:vX.Y.Z`. This also updates the `latest` image tag.
3. Go to [Releases → Draft a new release](https://github.com/interuss/dss/releases/new):
4. Populate **Tag** with the existing `interuss/dss/vX.Y.Z` tag you just created and **Title** with `vX.Y.Z`.
5. Copy the full content of the release notes for the release candidate.  Add any additional validation information that was performed on the release candidate since its release notes were last edited.  Edit if necessary to ensure information is easily readable by users seeking to understand whether any changes affect their use cases.
6. Select "Latest".
7. Check "Create a discussion for this release" if there is additional information about this release that is not in the release notes (extended validation, for instance).
8. Click "Publish release"

## After a release

Open a PR for NEXT_RELEASE_NOTES.md that removes the published notes and sets the anticipated next version to the next patch (for example `v0.24.0` → `v0.25.0`).

## Releasing from a fork

1. Point your remote origin to your fork. Tags become `[owner]/dss/vX.Y.Z`.
2. In [dss-publish.yml](.github/workflows/dss-publish.yml), change the tag trigger and the job's `if:` condition to match your fork.
3. [Enable GitHub Actions](https://docs.github.com/en/repositories/managing-your-repositorys-settings-and-features/enabling-features-for-your-repository/managing-github-actions-settings-for-a-repository#configuring-required-approval-for-workflows-from-public-forks) in your fork.
4. Set the secrets `DOCKER_USERNAME`, `DOCKER_PASSWORD` and `DOCKER_URL`.

Alternatively, build with [build/build.sh](build/build.sh) and push the `interuss-local/dss` image to your own registry.

## Build versions

[`scripts/git/version.sh`](scripts/git/version.sh) derives the version from the latest tag. It appends `-<commit hash>` if there are commits after the tag, and `-dirty` if there are uncommitted changes. Only release versions that have neither suffix.
