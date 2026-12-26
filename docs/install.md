# Install, back up and upgrade

One program does everything. It keeps its data in one folder.

## Mac

Needs macOS 13 or later, on Apple silicon or Intel.

1. Download `Research-Participants-…-mac.zip` from [Releases](https://github.com/MilUX-Ltd/research-participants/releases) and unzip it.
2. Move **Research Participants** to Applications and open it.
3. macOS will say it cannot check the app, because it is not yet notarised. Open System Settings, then Privacy & Security, and choose **Open Anyway**.

The kit runs only while the app is open, and only this Mac can reach it. The data is in `~/Library/Application Support/Research Participants`; **Show Data Folder** in the app menu opens it. Turn on FileVault, because the key sits beside the data.

An assistant can connect only while the app is open.

### Updates

From version 0.6.0 the app can update itself. An administrator turns this on in **Settings, Updates**. The app then asks GitHub once a day which version is newest, and says so on the front page. Nothing is installed until an administrator presses **Update**.

The app must be somewhere your Mac account may change. If it is not, the page says so. The Applications folder inside your own home folder always works.

## Linux or a virtual machine

```sh
tar xzf participants-…-linux-amd64.tar.gz && cd participants-…
sudo install -m 755 participants /usr/local/bin/
sudo install -m 644 participants.service /etc/systemd/system/
sudo systemctl enable --now participants
```

The service runs as its own locked-down user, with data in `/var/lib/participants`. It answers only on the machine itself at `http://127.0.0.1:8321`.

To use it from another computer without opening it to the network, use an SSH tunnel:

```sh
ssh -L 8321:127.0.0.1:8321 you@your-server
```

To let a team use it, put a TLS proxy such as Caddy or nginx in front and tell the kit its public address in `/etc/participants.env`:

```sh
PARTICIPANTS_URL=https://research.example.org
PARTICIPANTS_TRUST_PROXY=1
```

The proxy must pass on the original `Host` header and set `X-Forwarded-For`. When other computers can reach the kit, setup asks for a code, which it prints in its log: `journalctl -u participants`.

## Docker

```sh
docker build -t research-participants .
docker run -d --name participants -p 127.0.0.1:8321:8321 \
  -e PARTICIPANTS_URL=http://127.0.0.1:8321 -v participants:/data research-participants
docker logs participants   # shows the setup code
```

[`deploy/compose.yaml`](../deploy/compose.yaml) adds a proxy with an automatic TLS certificate, for a server with a public name.

In a container, the kit sees assistants on the same computer as coming from elsewhere. To connect one, turn off "Only assistants on this computer", and keep the port bound to `127.0.0.1`.

## Settings

All are optional environment variables.

| Name | Default | What it does |
| --- | --- | --- |
| `PARTICIPANTS_DATA` | a folder in your user settings | Where the data is kept |
| `PARTICIPANTS_KEY_FILE` | `participants.key` in the data folder | Where the encryption key is kept. Put it on another disk if you can |
| `PARTICIPANTS_ADDR` | `127.0.0.1:8321` | The address to listen on |
| `PARTICIPANTS_URL` | from the address above | The address people type, with no path |
| `PARTICIPANTS_TRUST_PROXY` | off | `1` when a proxy you run is in front, so that attempts are limited by visitor |
| `PARTICIPANTS_TIME_ZONE` | `Europe/London` | For session times |
| `PARTICIPANTS_SMTP_HOST`, `_PORT`, `_USER`, `_PASSWORD`, `_FROM` | none | A mail server that supports TLS. Port 587 unless set |
| `PARTICIPANTS_OIDC_ISSUER`, `_CLIENT_ID`, `_CLIENT_SECRET`, `_NAME`, `_TRUST_EMAIL` | none | [Single sign-on](#single-sign-on) |
| `PARTICIPANTS_TOKEN` | none | For `participants mcp` only: the assistant's token |

## Reminders

The kit looks for sessions that need a reminder every minute while it is running, and as soon as it starts. On a Mac that means while the app is open. What it does then is set by two [controls](controls.md). It emails a reminder only if a mail server is set and both "Session reminders" and "Send email from this server" allow it.

## Single sign-on

The kit works with a provider that speaks OpenID Connect, such as Entra ID, Google Workspace, Okta or Keycloak. It has been tested against a stand-in provider, not yet against those products.

1. Register the kit with your provider as a web application. Give the return address as your `PARTICIPANTS_URL` followed by `/login/sso/callback`.
2. Set these and restart:

```sh
PARTICIPANTS_OIDC_ISSUER=https://login.example.org
PARTICIPANTS_OIDC_CLIENT_ID=…
PARTICIPANTS_OIDC_CLIENT_SECRET=…
PARTICIPANTS_OIDC_NAME=Example Agency
```

3. Add each person in Settings, Team, with the email address the provider holds. They need no password. Signing in never creates an account or changes a role.

The first sign-in ties the account to that person's identity at the provider. If they get a new identity there, choose **Unlink single sign-on** on the Team page.

The kit accepts an email address only if the provider says it has checked it. Some, including Entra ID, do not say. If yours is run by your own organisation, for your own people only, and they cannot set their own address, you can set `PARTICIPANTS_OIDC_TRUST_EMAIL=1`. Do not set it for a provider that anyone can join.

Blocking someone at the provider stops new sign-ins. A session that is already open lasts up to 12 hours, and an assistant's token up to its own end date, so disable them on the Team page too.

Administrators can always use their password, so that there is a way in when the provider is down.

## Back up

```sh
participants backup /safe/place/participants-2027-01-31.db
```

This is safe while the kit is running. Under systemd, run it as root with `PARTICIPANTS_DATA=/var/lib/participants` set.

**The backup is useless without the key file, and the key is not in it.** If you added language files, copy the `languages` folder too. Copy `participants.key` once and keep it somewhere else, such as a password manager. If you lose the key, nobody can recover the names.

Erasing someone does not reach into old backups. Delete backups on a schedule, and say so in your privacy notice.

To restore, put the backup in the data folder as `participants.db`, with the key beside it, and start the kit.

## Upgrade

Back up, replace the program or app, and start it. The Mac app can also [update itself](#updates). The database updates itself. An older version refuses to open a newer database.

## Unlock with Touch ID

In the Mac app, an administrator can turn this on in **Your account**. It asks for your kit password once. After that, the app asks for Touch ID or your Mac password when you open it, or when it has signed you out for being idle.

Anyone who can unlock your Mac account can then open the kit as you. Leave it off on a Mac account that people share. It links one person at a time, and a new password set by someone else unlinks it.

## Forgotten password

Another administrator can set a new one in Settings, Team.

If you are the only administrator:

- **In the Mac app**, choose "Forgotten your password?" on the sign-in page, or "Choose a New Password…" in the Research Participants menu. It asks for Touch ID or your Mac password first.
- **On a server**, run this where the kit runs, with the same settings, then open the link it prints while the kit is running:

```sh
participants new-password
```

The link works once and lasts 15 minutes. Anyone who has it can choose an administrator's password, so do not send it by email or chat. A new password signs that person out everywhere and disconnects their assistants. If they have also lost their authenticator app, the same page can turn the second step off for them. Both the link and the change are in the audit log.

Only someone who can already read the data folder and the key file can do this. Keep both to people you trust.

## Check a download

Each release has a `SHA256SUMS` file and build provenance:

```sh
shasum -a 256 -c SHA256SUMS --ignore-missing
gh attestation verify FILE --repo MilUX-Ltd/research-participants
```
