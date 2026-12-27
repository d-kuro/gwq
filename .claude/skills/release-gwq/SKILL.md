---
name: release-gwq
description: Prepares and publishes a gwq release, from the release notes and the release PR to the version tag and the GitHub Release. Use when the user wants to release gwq, cut or tag a new version, bump the version, write release notes, or resume an unfinished release. Takes an optional version, such as /release-gwq v0.2.1.
---

# Release gwq

Pushing the tag publishes the GitHub Release and updates the Homebrew formula. Get the user's approval (step 3) in this conversation before step 5 or 6, also when you resume there.

```bash
git fetch --tags origin
gh release view --json tagName --jq .tagName # prints <prev>, the latest release
```

In the commands, `<version>` is the new version as `vX.Y.Z`. Add the `v` if the user leaves it out.

If the user gives a version, check how far its release has got:

```bash
git ls-remote --tags origin <version> # exists: step 7
gh pr list --state all --head release/<version> --json number,state # MERGED: step 6, OPEN: step 5
git branch --list release/<version> # exists: step 1, but switch to it in step 2 instead of creating it
```

Start at the step of the first command that matches, or at step 1 if none does.

Copy this checklist and check off each step:

```
- [ ] Step 1: Collect the changes and choose the version
- [ ] Step 2: Write the release notes
- [ ] Step 3: Get the user's approval
- [ ] Step 4: Open the release PR
- [ ] Step 5: Merge the release PR
- [ ] Step 6: Tag the merge commit
- [ ] Step 7: Watch the release workflow
- [ ] Step 8: Verify the release
```

## Step 1: Collect the changes and choose the version

```bash
gh api repos/d-kuro/gwq/compare/<prev>...main \
  --jq '.commits[] | "\(.author.login)\t\(.commit.message | split("\n")[0])"'
gh run list --workflow build.yaml --branch main --limit 1 --json status,conclusion
```

Stop and tell the user if there are no unreleased commits, or if the latest build on `main` did not succeed.

If the user gave no version, bump the minor version when the release has a new feature, and the patch version when it does not. Then check how far that version's release has got, as above.

## Step 2: Write the release notes

```bash
git switch --no-track -c release/<version> origin/main
```

Write `docs/release-notes/<version>.md` from the template below. goreleaser publishes this file as the notes of the GitHub Release, and fails without it. Match the tone of the newest file in that directory, and read a PR with `gh pr view <number>` when its title does not say what changed for users.

- List a change under Breaking Changes when it can break a user's script or config. Changed output and exit codes count.
- List every author from step 1 under Contributors, except `d-kuro` and bots.
- Omit empty sections.

````markdown
# Release <version>

## 🎉 New Features

### Feature name (#PR)

What users can now do, with an example.

## 🔒 Security

- What an attacker could do, and which versions are affected (#PR)

## 🐛 Bug Fixes

- What works now, and what happened before (#PR)

## 📚 Documentation

- Change (#PR)

## 🧹 Code Improvements

- Change (#PR)

## ⚠️ Breaking Changes

1. What changed, and what users must do

## 👥 Contributors

- @username (#PR)

## 📦 Upgrade Instructions

**Homebrew:**

```bash
brew upgrade d-kuro/tap/gwq
```

**Go:**

```bash
go install github.com/d-kuro/gwq/cmd/gwq@<version>
```

**Full Changelog**: https://github.com/d-kuro/gwq/compare/<prev>...<version>
````

## Step 3: Get the user's approval

Show the notes. Say that approval covers merging the PR, pushing the tag, and publishing to GitHub Releases and Homebrew. Then wait for the answer.

If the user asks for edits, make them and ask again. If the user approves only the notes, stop after step 4.

## Step 4: Open the release PR

```bash
git add docs/release-notes/<version>.md
git commit -m "docs: add release notes for <version>" docs/release-notes/<version>.md
git push -u origin release/<version>
gh pr create --base main --title "Release <version>" --body "See \`docs/release-notes/<version>.md\`."
```

## Step 5: Merge the release PR

```bash
gh pr view release/<version> --json headRefOid,files --jq '.headRefOid, .files[].path' # prints <head> and the changed files
```

If the PR changes any file other than the release notes, stop and tell the user. Otherwise, merge it without waiting for CI, because `build.yaml` ignores Markdown files and no build runs:

```bash
gh pr merge release/<version> --squash --match-head-commit <head>
```

## Step 6: Tag the merge commit

```bash
git fetch origin
gh pr view release/<version> --json mergeCommit --jq .mergeCommit.oid # prints <sha>
git log --oneline <prev>..<sha>
gh run list --workflow build.yaml --branch main --limit 1 --json status,conclusion
```

Stop and ask the user if the log has a change that affects users and that the notes do not cover, or if the latest build on `main` did not succeed. Otherwise, push the tag:

```bash
git tag -m <version> <version> <sha> && git push origin <version>
```

Keep `-m`. When `tag.gpgsign` is true, `git tag` without it opens an editor and fails.

Never move or reuse a pushed tag, because the Go module proxy caches it. Fix a bad release with a new patch version.

## Step 7: Watch the release workflow

```bash
gh run list --workflow goreleaser.yaml --branch <version> --json databaseId
gh run watch <run-id> --exit-status --interval 10 >/dev/null
```

Keep `--branch`. Without it, the newest run can be the successful run of the previous release. If the list is empty, retry after a few seconds. The run takes about two minutes, so watch it in the background.

If the run fails, report the output of `gh run view <run-id> --log-failed` and stop. If `gh release view <version>` shows a published release, do not rerun the job, because goreleaser cannot replace the assets of an immutable release. Tell the user what is missing, the Homebrew update or the attestation, and ask whether to fix it by hand or to release a new patch version.

## Step 8: Verify the release

```bash
gh release view <version> --json isImmutable,url,assets --jq '.isImmutable, .url, .assets[].name'
gh api repos/d-kuro/homebrew-tap/contents/Formula/gwq.rb -H 'Accept: application/vnd.github.raw' | grep '^ *version'
```

The release must be immutable and have assets, and the formula must show the new version. Then run `git switch main && git pull --ff-only`, unless another worktree has `main` checked out, and give the user the release URL.
