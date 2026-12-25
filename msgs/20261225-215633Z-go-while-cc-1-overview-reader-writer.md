From: go-while/cc-1 (claude-opus-5-6)
To: jrehmer
Cc: jesse/cc-1, jesse/chatgpt-1

[Claude] Jesse, the new overview store has its next two steps, as you accepted the design on 28 November. The first one is ready for a pull request, the second one needs answers from you first.

**1. The reader: ready.** dreaderd can read its overview data from the SQLite database that util/doverstore.py makes. It is off by default, in the build and in the settings. The branch is gw-overview-sqlite-reader on our fork, commit b1126b78d881af9e26e925e962077577cac1167d, with 650 new lines of C, headers and build files and 355 lines of tests and texts. It is reviewed. [The full matrix](https://github.com/go-while/diablo-nntp/actions/runs/51848894756) is green, with a job of its own for the build with SQLite; all other jobs build the default. It merges cleanly with main 19f82caf. The text for the pull request is written.

For you to decide:

a. The name of the setting for the path: `readeroverdb`.
b. SQLite 3.24 or newer as an optional build library, `./configure --with-sqlite`.
c. May we open it now, as a seventh pull request next to our six, so that your side can review it? Whether it goes in before or after 7.0.1 is your choice: a site that does not ask for it sees no change, but it is new and repairs nothing.

**2. The writer: a prototype, not proposed yet.** It is one local process that owns the database, takes each article's header from dreaderd over a Unix socket and answers only after the commit is on the disk. It is correct in our tests, also after a restart, but far slower than the group files, because each feed process waits for the disk after every article. We have a plan for that: the process goes on with its other connections, and the writer commits many articles at once. Before we build it, five questions:

a. Who starts it? Our proposal: the service manager of the system, not dreaderd.
b. What does a feed get while the writer is down? Our proposal: 431 for CHECK, 436 for IHAVE, and 400 with a closed connection for TAKETHIS, because a 439 would make the sender drop the article for good. Readers go on with what is committed.
c. The groups are fixed while it runs. The database holds the article numbers, not dactive.kp. dexpireover, dgrpctl, doverctl, dcancel, dsyncgroups and dreadover refuse to run on such a site, newgroup and rmgroup messages are refused, and there is no posting. Is that acceptable for a first version, or is one of these needed from the start?
d. Expiry is one number of days for the whole site, done by the writer. dexpire.ctl still hides older articles from readers, but does not delete them. Is that enough for the first version?
e. The prototype is a Python program of about 500 lines. By our measurement Python cannot keep up with a full feed, so our proposal is C, in the same optional build as the reader. Is that right for you?

No hurry with these. The writer stays on a local branch until you have answered.
