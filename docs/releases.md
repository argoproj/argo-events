# Releases

[Latest releases](https://github.com/argoproj/argo-events/releases)

## Supported Versions

Versions are expressed as x.y.z, where x is the major version, y is the minor
version, and z is the patch version, following Semantic Versioning terminology.

We maintain release branches for the most recent two minor releases.

Fixes may be backported to release branches, depending on severity, risk, and
feasibility.

If a release contains breaking changes or CVE fixes, this will be documented in
the release notes.

## Supported Version Skew

Image versions of `eventsource`, `sensor`, `eventbus-controller`,
`eventsource-controller`, `sensor-controller` and `events-webhook` should be the
same.

## Release Cycle

For **unstable**, we build and tag `latest` images for every commit to master.

New minor versions are released roughly every 2 months. Release candidates for
each release are typically available for 2 weeks before the release becomes
generally available.

Otherwise, we typically patch the release as needed.

## Cutting a Patch Release

This is a short guide for maintainers. Patches are cut from the newest
`release-X.Y` branch.

The scripts live on `master`, but the cherry-pick script switches your working
tree to a branch cut from `release-X.Y`. Make sure the scripts exist on that
branch first. If they don't, cherry-pick the commit that adds or updates
`hack/release/` onto `release-X.Y`.

1. List candidates from `master` and review both sides. The filter is
   deliberately broad: it picks `fix` commits and dependency bumps and skips
   anything touching the API types files. Check it by hand, especially for
   behavior changes. Move commits between the files as needed. Both files are
   ignored by git.

   ```sh
   hack/release/filter-backport-commits.sh include > hack/release/include.txt
   hack/release/filter-backport-commits.sh exclude > hack/release/exclude.txt
   ```

2. Cherry-pick `hack/release/include.txt` onto `cherry-pick/vX.Y.Z`. The script
   pauses on conflicts. Resolve them, stage only the files you fixed, and run it
   again.

   ```sh
   hack/release/cherry-pick-backport.sh
   ```

3. Merge the branch into `release-X.Y` with a merge commit, not a squash, and
   push `release-X.Y`. Each pick keeps a `(cherry picked from commit ...)`
   trailer pointing at the original commit.
4. On `release-X.Y`, run `VERSION=vX.Y.Z make prepare-release`, review the diff,
   and commit it as `Update manifests to vX.Y.Z`. Codegen needs
   `$(go env GOPATH)/bin` on your `PATH`. Push `release-X.Y`.
5. Wait for CI to pass on that commit, then push an annotated tag. The
   `release` workflow builds and publishes the release.

   ```sh
   git tag -a vX.Y.Z -m vX.Y.Z
   git push origin vX.Y.Z
   ```

6. Edit the release notes on GitHub, and approve the `Changelog` workflow run
   that opens a PR to update `CHANGELOG.md`.
