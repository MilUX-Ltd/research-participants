# Team Link

A demonstration. It lets a small team share one Research Participants kit, without a server and without changing the kit.

**Use invented people only.** Nobody independent has tested its security, and it is not part of a release.

One person, the lead, keeps the kit and its data on their computer. Colleagues open Team Link on theirs and see the same kit, with their own accounts. The lead's computer must be on, with the kit and Team Link both open.

## Try it on two computers

You need the kit on the lead's computer only.

**The lead**

1. Open Research Participants and sign in.
2. In Settings, Data and AI controls, set **Second sign-in step** to **Always**. Team Link refuses every sign-in until you do.
3. In Settings, Team, add an account for your colleague.
4. Open Team Link. It opens in your browser. Choose **Share your kit**, then how colleagues connect.
5. Make a join code and send it.

**The colleague**

1. Open Team Link, choose **Join a team** and paste the code.
2. Read the six-digit number to the lead, who lets you in if it matches.
3. Choose **Open the kit** and sign in. You need an authenticator app.

On Windows, unzip and open `Team-Link.exe`. Windows may warn that it does not know the app: choose **More info**, then **Run anyway**. On a Mac, open `Team Link`, which runs in a Terminal window. If macOS stops it, open System Settings, then Privacy & Security, and choose **Open Anyway**. The app is not signed or notarised.

## The two ways to connect

| | Office network | Shared network drive |
| --- | --- | --- |
| How | Colleagues connect to the lead's computer, on TCP port 8322 | Locked files pass through a folder everyone can write to |
| Needs | The lead's firewall to allow it | A drive on a file server. OneDrive and Google Drive are too slow |

## How it keeps others out

- **Office network.** TLS 1.3. The lead's computer proves itself with a certificate named in the join code. Each colleague's computer has a certificate of its own, and any other gets nothing, not even the sign-in page.
- **Shared drive.** Each computer has its own key, agreed with X25519. Requests and answers are sealed with AES-256-GCM. A copied, changed or repeated file is ignored. The keys do not change, so someone who kept the files and later took a computer's key could read them.
- **Join codes** work once, for an hour, and only ask to join. The lead compares a number before letting a computer in.
- **The kit's own rules** decide what each person sees. Its audit log records people, not computers.
- **Closed to colleagues:** set-up, password links, single sign-on and assistants.

## Known limits

- The kit thinks everyone is on the lead's computer. Team Link makes up for that by refusing any sign-in that did not need a second step.
- The kit counts sign-in attempts for the whole team together, 30 a minute.
- Links for participants do not work. Go through the screener and consent form with each person.
- The drive route slows down with distance. With 30 milliseconds there and back to each computer, a page took about a second.
- Whoever can change files on the shared drive can stop the drive route working. They cannot read or alter what passes.
- Keys and the list of computers are in a file in your own user settings folder, called `Team Link`. Someone with your computer account can read it.

## What has been tested

A trial plays the lead and a colleague on two virtual computers: joining, adding 21 people, the lead's app closing and opening again, and removing the colleague's computer. It passes:

- between two Linux networks with a firewall between them, also with delays and lost packets
- on Windows, with its firewall on: blocked at first, then working once the rule on the page is added
- through a real network share that goes away for five seconds and comes back, on Linux and Windows

**Not tested:** a company's own firewall rules or security software, a home VPN, the Windows firewall prompt, a Mac using a network drive, and real people following these steps. The Windows trial's virtual network has no Domain or Private setting, so that part of the firewall rule was widened for the test.

## Build and test

It uses only Go's standard library. The look comes from the kit's own style sheet.

```sh
go build .
KIT=/path/to/participants go test -count=1 .
```

The two-computer trial is in `trial/`.

Set `DRIVE` to a folder on a network share to test through it. Settings for running two copies on one computer: `TEAMLINK_DATA`, `TEAMLINK_PORT`, `TEAMLINK_PAGES_PORT`, `TEAMLINK_OFFICE_PORT` and `TEAMLINK_KIT`.
