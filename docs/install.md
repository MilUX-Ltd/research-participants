# Install, back up and upgrade

One program does everything. It keeps its data in one folder.

## Mac

Needs macOS 13 or later, on Apple silicon or Intel.

1. Download `Research-Participants-…-mac.zip` from [Releases](https://github.com/MilUX-Ltd/research-participants/releases) and unzip it.
2. Move **Research Participants** to Applications and open it.
3. macOS will say it cannot check the app, because it is not yet notarised. Open System Settings, then Privacy & Security, and choose **Open Anyway**.

The kit runs only while the app is open, and only this Mac can reach it. The data is in `~/Library/Application Support/Research Participants`; **Show Data Folder** in the app menu opens it. Turn on FileVault, because the key sits beside the data.

An assistant can connect only while the app is open.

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
| `PARTICIPANTS_TOKEN` | none | For `participants mcp` only: the assistant's token |

## Back up

```sh
participants backup /safe/place/participants-2027-01-31.db
```

This is safe while the kit is running. Under systemd, run it as root with `PARTICIPANTS_DATA=/var/lib/participants` set.

**The backup is useless without the key file, and the key is not in it.** Copy `participants.key` once and keep it somewhere else, such as a password manager. If you lose the key, nobody can recover the names.

Erasing someone does not reach into old backups. Delete backups on a schedule, and say so in your privacy notice.

To restore, put the backup in the data folder as `participants.db`, with the key beside it, and start the kit.

## Upgrade

Back up, replace the program or app, and start it. The database updates itself. An older version refuses to open a newer database.

## Forgotten password

Another administrator can set a new one in Settings, Team. Keep two administrators, because there is no other way back in.

## Check a download

Each release has a `SHA256SUMS` file and build provenance:

```sh
shasum -a 256 -c SHA256SUMS --ignore-missing
gh attestation verify FILE --repo MilUX-Ltd/research-participants
```
