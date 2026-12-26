# Install, back up and upgrade

One program does everything. It keeps its data in one folder.

- [Choose where to run it](#choose-where-to-run-it)
- Install: [Mac](#mac), [Windows](#windows), [Linux computer](#linux-computer), [private server](#private-server), [server with a web address](#server-with-a-web-address), [Docker](#docker)
- [First sign-in](#first-sign-in)
- Look after it: [back up](#back-up), [restore](#restore), [move](#move-to-another-computer), [upgrade](#upgrade), [forgotten password](#forgotten-password)
- Set it up further: [settings](#settings), [email](#email), [single sign-on](#single-sign-on), [Touch ID](#unlock-with-touch-id)

Once it is running, read the [user guide](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/guide.md).

## Choose where to run it

| | Mac app | Windows computer | Linux computer | Private server | Server with a web address |
| --- | --- | --- | --- | --- | --- |
| **Good for** | One researcher | One researcher | One researcher | A small team that can use SSH | A team, with participants online |
| **Who can open it** | Only you, on that Mac | Only you, on that computer | Only you, on that computer | People with a login on the server | Anyone can reach the sign-in page |
| **Links for participants** | No | No | No | No | Yes |
| **Always on** | While the app is open | While its window is open | While the program runs | Yes | Yes |
| **You need** | macOS 13 or later | Windows 10 or 11 | A terminal | A Linux server and SSH | A Linux server, a web address and a TLS certificate |
| **Who looks after it** | You | You | You | Someone who runs Linux servers | Someone who runs public web servers |

**Links for participants** are the web pages where people answer a screener, give consent, book a session or join a panel. On the first four options, only a computer that can open the kit can open them. Go through the screener and consent form with each person instead.

**A cloud server puts personal data with your cloud provider.** Check that you are allowed to, and choose the region it is kept in.

**Nobody independent has tested the kit's security yet.** Satisfy yourself, and your security lead, before you put it on a public address. [Issue 17](https://github.com/MilUX-Ltd/research-participants/issues/17) tracks that test. For government and MOD work, read [where to run it](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/government.md#where-to-run-it) first.

You can start on one computer and [move to a server later](#move-to-another-computer).

## Mac

Needs macOS 13 or later, on Apple silicon or Intel.

1. Download `Research-Participants-…-mac.zip` from the [latest release](https://github.com/MilUX-Ltd/research-participants/releases/latest) and unzip it.
2. Move **Research Participants** to Applications and open it. If your Mac account may not change Applications, use the Applications folder inside your own home folder.
3. macOS will say it cannot check the app, because it is not yet notarised. Open System Settings, then Privacy & Security, and choose **Open Anyway**. You do this once.
4. Go on to [first sign-in](#first-sign-in).

The kit runs only while the app is open, and only this Mac can reach it. The data is in `~/Library/Application Support/Research Participants`; **Show Data Folder** in the app menu opens it. Turn on FileVault, because the key sits beside the data.

An assistant can connect only while the app is open.

### Updates

From version 0.6.0 the app can update itself. An administrator turns this on in **Settings, Updates**. The app then asks GitHub once a day which version is newest, and says so on the front page. Nothing is installed until an administrator presses **Update**.

The app must be somewhere your Mac account may change. If it is not, the page says so. The Applications folder inside your own home folder always works.

## Windows

For one person, on a computer with Windows 10 or 11. You need version 0.8.0 or later.

1. Download `Research-Participants-…-windows.zip` from the [latest release](https://github.com/MilUX-Ltd/research-participants/releases/latest).
2. Right-click it, choose **Extract All**, and put the folder where you want to keep the program.
3. Open **Research Participants**. Windows may say that it protected your PC, because the program is not signed yet. Choose **More info**, then **Run anyway**.
4. The kit opens in your browser. Go on to [first sign-in](#first-sign-in).

A small window shows that the kit is running. Keep it open while you work; you can minimise it. Closing it stops the kit. If you close the browser by mistake, choose **Open in your browser** in that window.

Nothing is installed, and you do not need to be an administrator. Only this computer can reach the kit.

The data is in `%LOCALAPPDATA%\Research Participants`; **Show the data folder** opens it. Only your Windows account, the system and the computer's administrators can read it. Turn on BitLocker or device encryption, because the key sits beside the data. Do not move the data into OneDrive, Google Drive or a shared folder: a copy taken while the kit is running can be damaged, and the key would travel with it.

An assistant can connect only while the kit is running.

### If your organisation manages the computer

It may stop programs that it has not approved, and there may be no **Run anyway**. Do not try to get round that. Give your IT team this page, the [published hash](#check-a-download) of the download and the [threat model](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/security/threat-model.md). The program runs from its own folder, listens only on `127.0.0.1:8321`, and makes no outside connection unless an administrator of the kit sets one up. If they still say no, ask them for a [private server](#private-server).

### Commands on Windows

The folder also holds `participants.exe`, for the commands in this guide. Open the folder in File Explorer, type `cmd` in the address bar and press Enter. Then type a command, such as `participants version`.

## Linux computer

For one person, on the computer in front of them.

1. Download the file for your processor from the [latest release](https://github.com/MilUX-Ltd/research-participants/releases/latest): `linux-amd64` for most computers, `linux-arm64` for ARM.
2. Unpack it and start the kit:

```sh
tar xzf participants-*-linux-*.tar.gz
cd participants-*/
./participants
```

3. Open http://127.0.0.1:8321 and go on to [first sign-in](#first-sign-in).

The kit runs until you press Ctrl and C. The data is in `~/.config/Research Participants`. Turn on full disk encryption, because the key sits beside the data.

To keep it running all the time, install it as a service, as below. The service keeps its data in a different place, so do that before you add anyone.

## Private server

For a machine in your office or a virtual machine in the cloud, with nothing open to the internet but SSH.

### Install the service

On the server, download the file for its processor from the [latest release](https://github.com/MilUX-Ltd/research-participants/releases/latest), then:

```sh
tar xzf participants-*-linux-*.tar.gz
cd participants-*/
sudo install -m 755 participants /usr/local/bin/
sudo install -m 644 participants.service /etc/systemd/system/
sudo systemctl enable --now participants
```

The service runs as its own locked-down user, with data in `/var/lib/participants`. It starts again when the server does. It answers only on the machine itself, at `http://127.0.0.1:8321`.

### Open it from your own computer

Each person runs this on their own computer, and leaves it running:

```sh
ssh -L 8321:127.0.0.1:8321 you@your-server
```

Then they open http://127.0.0.1:8321 in their browser.

Two things to do straight away:

- **Create the first account yourself.** Until someone does, anyone with a login on the server can.
- **Turn on the second sign-in step.** The kit cannot tell that people are coming through a tunnel, so it does not ask for one. In Settings, Data and AI controls, set "Second sign-in step" to **Always**.

## Server with a web address

For a team, and for participants to use the kit online. You need a server that the internet can reach on ports 80 and 443, and a web address, such as `research.example.org`, that points to it.

If you use Docker, [the compose file](#docker-with-a-web-address) does steps 2 and 3 for you.

1. [Install the service](#install-the-service) on the server.
2. Tell the kit its public address. Put this in `/etc/participants.env`, then run `sudo systemctl restart participants`:

```sh
PARTICIPANTS_URL=https://research.example.org
PARTICIPANTS_TRUST_PROXY=1
```

3. Put a TLS proxy in front. With [Caddy](https://caddyserver.com/docs/install), this is the whole of `/etc/caddy/Caddyfile`, and it gets the certificate for you. Run `sudo systemctl reload caddy` after changing it.

```
research.example.org {
	reverse_proxy 127.0.0.1:8321
}
```

4. Find the setup code in the log with `sudo journalctl -u participants`. Open your address and go on to [first sign-in](#first-sign-in).

Any other proxy works if it passes on the original `Host` header and sets `X-Forwarded-For`. Never open port 8321 itself to a network: it has no encryption.

At this point the web address works, but participants' pages stay off until you allow them. A study started as Standard or Permissive has them on. For panels, turn on "Public web forms" in Settings, Data and AI controls.

## Docker

There is no ready-made image yet, so you build one from the source. This runs the kit for one computer:

```sh
git clone https://github.com/MilUX-Ltd/research-participants.git
cd research-participants
docker build -t research-participants .
docker run -d --name participants --restart unless-stopped \
  -p 127.0.0.1:8321:8321 \
  -e PARTICIPANTS_URL=http://127.0.0.1:8321 \
  -v participants:/data research-participants
docker logs participants   # shows the setup code
```

Then open http://127.0.0.1:8321 and go on to [first sign-in](#first-sign-in). The data is in the Docker volume called `participants`. Deleting the container keeps it. Deleting the volume loses it.

This builds the newest code, which can be ahead of the latest release. To build a release, run `git checkout v0.6.0`, with the version you want, before `docker build`.

In a container, the kit sees assistants on the same computer as coming from elsewhere. To connect one, turn off "Only assistants on this computer", and keep the port bound to `127.0.0.1`.

### Docker with a web address

[`deploy/compose.yaml`](https://github.com/MilUX-Ltd/research-participants/blob/main/deploy/compose.yaml) runs the kit behind Caddy, which gets and renews the certificate. Point your web address at the server first, then:

```sh
cd deploy
export PARTICIPANTS_HOST=research.example.org
docker compose up -d
docker compose logs kit   # shows the setup code
```

## First sign-in

1. Open the kit's address. In the Mac app and on Windows, the page is already there.
2. If it asks for a **setup code**, copy it from the log. It asks only when other computers might reach the kit. The code changes each time the kit starts, so use the last one in the log.
3. Enter your name, email address and a password of at least 12 characters. This is the first administrator account. The kit does not send anything to the address.
4. **Copy the key file somewhere safe**, such as a password manager. The front page shows where it is. See [back up](#back-up) for why.
5. If other people will use the kit, add them in Settings, Team. Make one of them an administrator too, so that you can help each other back in.

Next, read the [user guide](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/guide.md).

## Settings

All are optional environment variables. With the service, put them in `/etc/participants.env`, one on each line, and restart it. With Docker, add each with `-e`. The Mac app has no place to set them. On Windows, search the Start menu for "environment variables" and choose the one for your account, then open the kit again.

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

## Email

The kit sends email only if you give it a mail server, and only where the "Send email from this server" [control](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/controls.md) allows it. Without one, it writes each message for you to copy into your own email.

```sh
PARTICIPANTS_SMTP_HOST=mail.example.org
PARTICIPANTS_SMTP_USER=research@example.org
PARTICIPANTS_SMTP_PASSWORD=…
PARTICIPANTS_SMTP_FROM=research@example.org
```

## Reminders

The kit looks for sessions that need a reminder every minute while it is running, and as soon as it starts. On a Mac or Windows computer that means while the kit is open. What it does then is set by two [controls](https://github.com/MilUX-Ltd/research-participants/blob/main/docs/controls.md). It emails a reminder only if a mail server is set and both "Session reminders" and "Send email from this server" allow it.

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

You need two things: a backup of the database, taken often, and a copy of the key file, taken once.

**A backup is useless without the key file, and the key is not in it.** Copy `participants.key` once and keep it somewhere else, such as a password manager. If you lose the key, nobody can recover the names. If someone gets both, they can read everything, so keep them apart.

A backup is safe to take while the kit is running.

**Mac:**

```sh
"/Applications/Research Participants.app/Contents/MacOS/participants" backup ~/Desktop/participants-2027-01-31.db
```

**Windows**, from [the kit's folder](#commands-on-windows): `participants backup "%USERPROFILE%\Documents\participants-2027-01-31.db"`

**Linux computer**, from the folder you unpacked: `./participants backup /safe/place/participants-2027-01-31.db`

**Service:**

```sh
sudo env PARTICIPANTS_DATA=/var/lib/participants /usr/local/bin/participants backup /safe/place/participants-2027-01-31.db
```

**Docker:**

```sh
docker exec participants /participants backup /data/backup.db
docker cp participants:/data/backup.db ./participants-2027-01-31.db
docker cp participants:/data/participants.key ./participants.key   # once, then store it apart
```

With the compose file, run the same from `deploy`, with `docker compose exec kit` in place of `docker exec participants`, and `docker compose cp kit:` in place of `docker cp participants:`.

If you added language files, copy the `languages` folder too.

Erasing someone does not reach into old backups. Delete backups on a schedule, and say so in your privacy notice. With Docker, that includes the copy in `/data`.

## Restore

1. Stop the kit.
2. In the data folder, move away `participants.db`, and `participants.db-wal` and `participants.db-shm` if they are there.
3. Put the backup in the data folder as `participants.db`, with `participants.key` beside it.
4. Start the kit.

With the service, the files must belong to the service's own user, so do this between steps 3 and 4:

```sh
sudo sh -c 'chown --reference=/var/lib/participants/ /var/lib/participants/participants.*'
```

With Docker, do it all like this, with `backup.db` and `participants.key` in the folder you are in. It replaces what is in the volume:

```sh
docker stop participants
docker run --rm -v participants:/data -v "$PWD":/from alpine sh -c \
  'rm -f /data/participants.db* && cp /from/backup.db /data/participants.db && cp /from/participants.key /data/ && chown -R 65532:65532 /data'
docker start participants
```

With the compose file, run `docker compose stop kit` first and `docker compose start kit` after, and use the volume `deploy_data` in place of `participants`.

## Move to another computer

You can start on your own computer and move to a server when your team grows.

1. [Back up](#back-up) the old kit, and find its `participants.key`.
2. Install the same version, or a newer one, on the new computer and start it once. Do not create an account.
3. [Restore](#restore) the backup and the key there.
4. Sign in with the account you already have. Check that you can see people's names.
5. Stop using the old kit, and delete its data once you are sure.

The two do not stay in step, so use only one. Anyone with a link to the old address needs a new message with the new one.

## Upgrade

Back up first. The database updates itself when the new version starts. An older version refuses to open a newer database.

- **Mac:** let the app [update itself](#updates), or replace the app with the new one.
- **Windows:** close the kit's window, unzip the new version and open that. You can then delete the old folder. Your data is not in it.
- **Linux computer:** stop the kit, unpack the new version and start that.
- **Service:** unpack the new version, then run `sudo install -m 755 participants /usr/local/bin/` and `sudo systemctl restart participants`.
- **Docker:** run `git pull` and `docker build` again, then `docker rm -f participants` and the same `docker run` command as before. The data stays in the volume.
- **Docker with a web address:** run `git pull`, then `docker compose up -d --build` in `deploy`.

## Unlock with Touch ID

From version 0.7.0, an administrator can turn this on in the Mac app, in **Your account**. It asks for your kit password once. After that, the app asks for Touch ID or your Mac password when you open it, or when it has signed you out for being idle.

Anyone who can unlock your Mac account can then open the kit as you. Leave it off on a Mac account that people share. It links one person at a time, and a new password set by someone else unlinks it.

## Forgotten password

Another administrator can set a new one in Settings, Team.

If you are the only administrator:

- **In the Mac app**, choose "Forgotten your password?" on the sign-in page, or "Choose a New Password…" in the Research Participants menu. It asks for Touch ID or your Mac password first.
- **On Windows**, run `participants new-password` from [the kit's folder](#commands-on-windows), then open the link it prints while the kit is running.
- **Anywhere else**, run the line that fits where the kit runs, then open the link it prints while the kit is running:

```sh
./participants new-password   # Linux computer
sudo env PARTICIPANTS_DATA=/var/lib/participants /usr/local/bin/participants new-password   # service
docker exec participants /participants new-password   # Docker
```

If the kit has a web address, add `PARTICIPANTS_URL=https://research.example.org` after `env`, so that the link is right. Docker already knows it.

The link works once and lasts 15 minutes. Anyone who has it can choose an administrator's password, so do not send it by email or chat. A new password signs that person out everywhere and disconnects their assistants. If they have also lost their authenticator app, the same page can turn the second step off for them. Both the link and the change are in the audit log.

Only someone who can already read the data folder and the key file can do this. Keep both to people you trust.

## Check a download

Each release has a `SHA256SUMS` file and build provenance:

```sh
shasum -a 256 -c SHA256SUMS --ignore-missing
gh attestation verify FILE --repo MilUX-Ltd/research-participants
```

On Windows, run `certutil -hashfile FILE SHA256` and compare the answer with the line in `SHA256SUMS`.
