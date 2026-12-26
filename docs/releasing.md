# Releasing

**Merging a new version into `main` publishes it.** Nobody presses a button. People can download it straight away, and Mac apps with updates turned on will offer it. So say so before you merge one.

The version is the one at the top of `CHANGELOG.md`. After each merge, the **Release** workflow:

1. runs every check: the tests, known vulnerabilities, the container, the Mac app and the Windows download
2. looks at whether that version is already published, and stops there, without failing, if it is
3. builds for Mac, Windows and Linux, signs the update for Macs, and publishes.

If a check fails, nothing is published. A merge that does not add a version to the changelog publishes nothing.

To try again after a failure, open **Actions**, **Release**, **Run workflow**, on `main`. Start a new run rather than re-running the old one.

## The key that signs updates

The Mac app installs an update only if the project's private key has signed it. The public half is in `internal/update/update.go`. The private half is a secret in the `release` environment on GitHub, and in the owner's password manager. **It never goes in the repository, an issue, a log or a chat.**

Anyone who holds the private key, and can publish a release, can put a program on every Mac that has updates turned on.

### Make it, once

1. In Terminal on a Mac, run this. It makes the key, copies the private half to the clipboard and prints the public half.

   ```sh
   d=$(mktemp -d) && ssh-keygen -q -t ed25519 -N "" -C "research-participants updates" -f "$d/key" && pbcopy < "$d/key" && cat "$d/key.pub" && rm -P "$d/key"
   ```

2. Paste the private half into your password manager, as a secure note.
3. On GitHub, open the repository's **Settings**, then **Environments**, and make one called `release`. Under **Deployment branches and tags**, choose **Selected branches and tags** and add `main`.
4. In the same place, add an environment secret called `UPDATE_SIGNING_KEY` and paste the private half as its value, every line of it.
5. Copy something else, so that the key is no longer on the clipboard.
6. Put the line that Terminal printed, starting `ssh-ed25519`, in `publicKey` in `internal/update/update.go`. That half is meant to be public.

A release stops before publishing if the secret is missing or does not match the public half.

### If the key is lost or stolen

Make a new one the same way and publish a release with the new public half. Copies that trust the old key cannot update themselves to it, so people must download that version by hand. If it was stolen, delete the secret first and tell people through a security advisory.
