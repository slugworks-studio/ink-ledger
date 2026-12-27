# Privacy

Ink Ledger has no account, no advertising, no statistics and no server of its own.

**What it connects to.** Only the printers you add, and only at addresses of private
networks (such as 192.168.x.x, 10.x.x.x, 172.16 to 172.31, fd00::/8). Any other address is
refused, also when a name leads there. When you press the search button, it asks each of the
254 addresses of your NAS's own network once whether a printer is there. It never searches
by itself. Nothing is sent to the internet, and there are no third parties.

**What it asks.** Model, name, serial number or UUID, state, supply levels, trays, faults and page
counters. It never asks for print jobs, document names or users, and it never prints or
changes anything on a printer.

**What it stores.** In its own folder on the NAS, in readable JSON files:

| What | How long |
|---|---|
| address, name, model, serial number of each printer | until you remove the printer |
| the SNMP community name, if you typed one (not encrypted) | until you change it or remove the printer |
| one line a day with pages and levels | five years |
| cartridge changes, up to 600 for each printer; faults, up to 1,200 | then the oldest go |
| prices, spares and settings that you typed | until you change them |

Your language and the printer you looked at last are stored in your browser.

**Who can read it.** People who are signed in to TOS and may open the app, and
administrators of the NAS. A page counter by day can say something about how much a person
prints. If you share a printer with others, tell them that it is watched.

**Security.** Every request for data needs a TOS session and its token. The app runs
under an account of its own without extra rights. SNMP is not encrypted, and many printers use certificates they made
themselves, which the app accepts without checking. Somebody inside your network could
therefore read or fake the levels. The app sends no password to any printer.

**Your rights.** See: everything stored is on the page. Export: the two CSV buttons on
the Ledger page. Correct: names, prices, spares and changes noted by hand can be edited or
taken back. Delete: "Remove" deletes a printer with its whole ledger. Removing the app
deletes everything.

Questions: open an issue in the repository, https://github.com/slugworks-studio/ink-ledger.
