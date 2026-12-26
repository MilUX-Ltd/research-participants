# Releasing

A person starts a release: open **Actions**, **Release**, **Run workflow**, on `main`. It takes the version from the top of `CHANGELOG.md`, builds and tests the Mac app, builds for Windows and Linux, signs the update for Macs, and publishes.

A version that is already published is refused.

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
