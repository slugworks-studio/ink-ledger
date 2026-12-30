# Ink Ledger

An app for TerraMaster NAS (TOS 7) that watches the network printers of a home or a small
office and names the day on which the ink, the toner, the drum or the waste box will be used
up. A NAS is always on, so it can see every day what a printer uses, and warn before the last page
turns pale.

![The levels of a printer, with dates on the glass](docs/levels.png)

## What it does

- Draws every supply as a measuring glass. The height of the ink is the true level, and the
  marks on the glass are dates: where today's use will have the level on that day.
- Names the day a supply runs out as a range that holds in about eight of ten cases, or
  says that it is too early to tell.
- Makes a shopping list by date, with the days your shop needs taken off and the
  spares in your cupboard counted.
- Works out what a printed page costs from the prices you type and from what the printer
  really used. It compares products and says which one is worth buying next, and when a large
  one would last so long that the ink dries.
- Notices new cartridges by itself and writes down how much was left in the old ones.
- Helps with printers that say only "some left" (many Brother models): it counts pages since the
  last change against the pages on the box, and later against what a cartridge really gave.
- Keeps faults with their length: jams, open doors, missing paper.
- Shows pages by month as ink blots, and gives everything as CSV.
- Speaks English, German, French, Spanish, Japanese, Korean, Simplified Chinese and Traditional
  Chinese.

![Pages, costs, changes and faults](docs/ledger.png)

## Begin

Open the app and type the address of the printer. It is on the printer's display under
Network or Wi-Fi, for example `192.168.1.20`. Or press the search button. The first levels
appear at once, the first date after 14 days. Without a printer you can look at two
made-up ones, clearly marked, which are never stored.

An address may also be written as `ipp://192.168.1.20:631/ipp/print`, `ipps://...` or
`snmp://192.168.1.20`, if the usual ports do not fit or only one way should be used.

## How it works

The app asks each printer every 15 minutes (5 minutes to 4 hours, your choice) in two ways and uses
what it gets:

- **IPP** Get-Printer-Attributes on port 631, plain or encrypted (RFC 8010, RFC 8011, PWG 5100.13
  `printer-supply`, `printer-input-tray`, CUPS `marker-*`).
- **SNMP** v1 or v2c on port 161, GetNext only (RFC 3805 Printer MIB, RFC 2790).

Both readers are written for this app and use the Go standard library only. Supplies are always
taken from the same way, because the two may count differently.

A jump in a level is believed only when a second reading confirms it, since printers show 0 or 100
for a moment while they start. The special levels of the Printer MIB are kept apart: -3 is "some
left", -1 and -2 are "not known", never zero. A waste box counts the room left; one that counts the
other way is noticed and turned around.

The range comes from 300 made-up futures drawn from your own weeks, up to 120 days back. The first
draw makes up a past that could just as well have happened, so the range is wide when little is
known. `TestRangeIsHonest` plays 1,600 offices and homes whose future is known; the true day fell
inside the range in 76 to 84 of 100.

## Permissions

| Permission | Why |
|---|---|
| Network, outgoing to private addresses, TCP 631 and UDP 161 (or the port you type) | to read the printers |
| Writing in its folders `data` and `run` | the ledger and the socket for the TOS desktop |
| The unit file is copied to `/etc/systemd/system/` | the app folder is on a data volume that TOS mounts late. A link into it is missing when systemd looks for its units, and the app would stay off after every restart |
| Four lines of the unit run as root at start and stop (`ExecStartPre=+`, `ExecStopPost=+`) | they create the two folders, hand them to the app's account, and set or remove the link in `/var/api`, which belongs to root |

The service itself runs as the account `ink-ledger` with no capability, a read-only system
and at most 256 MB of memory. It listens on no network port.

## Files made at run time

| Path | Owner | Limit | Goes away |
|---|---|---|---|
| `/usr/local/ink-ledger/data/settings.json` | ink-ledger | under 1 KB | removing the app |
| `/usr/local/ink-ledger/data/printer-<id>.json`, one for each of up to 24 printers | ink-ledger | about 0.4 MB after five years; 5 years of days, 600 changes, 1,200 faults, 48 supplies, oldest go first | "Remove" in the page, or removing the app |
| `/usr/local/ink-ledger/data/*.damaged` | ink-ledger | one for each file that could not be read | removing the app |
| `/usr/local/ink-ledger/run/app.sock` | ink-ledger | socket | at stop or removal |
| `/var/api/ink-ledger.sock` | root | link | at stop |
| `/usr/local/ink-ledger/webui/` | root | the page, unpacked at installation | removing the app |
| `/etc/systemd/system/ink-ledger.service` | root | 2 KB | removing the app |

The ledger is written when something happens (a change, a fault, your input), otherwise every six
hours, so that disks can sleep. Messages go to the system journal: `journalctl -u ink-ledger`.

## Good to know

- Made for TOS 7 on x86_64 and ARM. The automated tests run on Ubuntu 22.04 with systemd.
- Printer models differ in what they report. If a level looks wrong on yours, please open an issue with the model name.
- It knows what the printer says. Some printers say "empty" while there is ink, and many inkjets use ink for
  cleaning that no page counter shows; the date follows the level, so cleaning is included.
- "About eight of ten" was measured with made-up printing. A sudden thesis is not foreseen.
- Notices appear inside the page only. There are no e-mails or push messages.
- USB printers and SNMP v3 are not supported.
- If two printers have swapped addresses the app stops writing and asks. A printer that names no serial
  number or UUID cannot be recognised this way, nor can a second printer of the very same model.
- The length of a fault is as exact as the interval of asking; while a fault lasts, it asks every 3 minutes.

## Build and test

Needs Go 1.25 or later, Python 3 and `dpkg-deb` on Linux. Nothing is downloaded.

    go test -race ./...
    go test -run xxx -fuzz FuzzSNMP -fuzztime 20s .     # also FuzzIPP, FuzzPairs
    tools/real.sh page.pdf      # against ippeveprinter, ipptool, snmpsim and snmpd
    python3 build.py --draft    # both packages with placeholder names
    tools/tnas-image.sh; tools/tnas.sh dist/ink-ledger_x86_64.deb

`tools/real.sh` prints a page through Ubuntu's `ippeveprinter`, whose print command reports new levels and a jam,
and follows them; reads published printer output from snmpsim with v1 and v2c; and reads Ubuntu's own `snmpd`, once
as a computer that is no printer and once with a supply table.

The folder `tos/`, the build and the packaging are a small kit that our apps share. Everything else belongs to this app.

## Licence

MIT, see [LICENSE](LICENSE). Font and Go licences are in [CREDITS.md](CREDITS.md). Privacy: [PRIVACY.md](PRIVACY.md).
