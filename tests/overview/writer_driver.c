/* Test-only entry points to the exact transaction and maintenance code.
 * The installed executable has no fault injection commands. */
#define WRITER_TEST
static int runBits = 12;	/* RUN_BITS=0: a new run for each article */
#define RUN runBits
#include "../../util/doverwriter.c"

static int releases, deny;

static int
gate(void *arg, int op, const char *name, const char *detail,
     const char *database, const char *trigger)
{
    (void)database;
    (void)trigger;
    if (op == SQLITE_SAVEPOINT && !strcmp(name, "RELEASE") && !strcmp(detail, "offer"))
	++releases;
    if (op == SQLITE_TRANSACTION && !strcmp(name, "COMMIT")) {
	if (!strcmp(arg, "crash"))
	    kill(getpid(), SIGKILL);
	if (deny)
	    return SQLITE_DENY;
    }
    return SQLITE_OK;
}

/* parse() writes into the body, so each try has a copy. */
static void
try(Offer *offers, int count, Number now, Number cutoff)
{
    static Offer copy[COMMIT], *batch[COMMIT];
    for (int i = 0; i < count; ++i) {
	copy[i] = offers[i];
	copy[i].body = memcpy(malloc(copy[i].len), offers[i].body, copy[i].len);
	batch[i] = &copy[i];
    }
    commitBatch(batch, count, now, cutoff);
    for (int i = 0; i < count; ++i) {
	offers[i].result = copy[i].result;
	free(copy[i].body);
    }
}

int
main(int argc, char **argv)
{
    static Offer offers[COMMIT];
    int count = 0, more;
    Byte prefix[4];
    (void)serve;
    (void)initialize;
    if (getenv("RUN_BITS"))
	runBits = atoi(getenv("RUN_BITS"));
    if (argc != 5 || !owner(argv[1]))
	return 1;
    const char *mode = argv[2];
    Number now = strtoll(argv[3], NULL, 10);
    if (!strcmp(mode, "policy")) {
	if (!scalar(db, "PRAGMA synchronous", "2") ||
	    !scalar(db, "PRAGMA journal_mode", "wal") ||
	    !scalar(db, "PRAGMA wal_autocheckpoint",
	        scalar(db, "PRAGMA page_size", "4096") ? "8192" : "1000"))
	    return 1;
    } else if (!strcmp(mode, "expire")) {
	int n = expireBatch(now, atoi(argv[4]), &more);
	if (n < 0)
	    return 1;
	printf("%d %d\n", n, more);
    } else if (!strcmp(mode, "blocked")) {
	printf("%d\n", walBlocked(now));
    } else if (!strcmp(mode, "cancel-steps")) {
	/* Measure the actual N lookup, without depending on wall clock time:
	 * the article is here, but not in this group. */
	Cancel missing = { .name = "b", .target = "<0@test.invalid>" };
	int steps = 0;
	for (int i = 0; i < 64 && cache[i].stmt; ++i)
	    sqlite3_stmt_status(cache[i].stmt, SQLITE_STMTSTATUS_VM_STEP, 1);
	if (cancel(&missing, now) != 'O')
	    return 1;
	for (int i = 0; i < 64 && cache[i].stmt; ++i)
	    steps += sqlite3_stmt_status(cache[i].stmt, SQLITE_STMTSTATUS_VM_STEP, 0);
	printf("%d\n", steps);
    } else {
	if (!strcmp(mode, "full")) {
	    if (!SQL("PRAGMA page_count"))
		return 1;
	    long long cap = col(0)+4;
	    resetRow();
	    char query[80], expected[40];
	    snprintf(query, sizeof(query), "PRAGMA max_page_count=%lld", cap);
	    snprintf(expected, sizeof(expected), "%lld", cap);
	    if (!scalar(db, query, expected))
		return 1;
	}
	if (!strcmp(mode, "crash") && !execSQL("PRAGMA cache_size=8"))
	    return 1;
	while (fread(prefix, 1, 4, stdin) == 4) {
	    size_t n = unpack(prefix, 4);
	    if (n > MAX_BODY || !n || count >= COMMIT)
		return 1;
	    Offer *o = &offers[count++];
	    o->len = n;
	    if (!(o->body = malloc(n)) || fread(o->body, 1, n, stdin) != n)
		return 1;
	}
	if (!count || sqlite3_set_authorizer(db, gate, argv[2]) != SQLITE_OK)
	    return 1;
	if (!strcmp(mode, "again")) {	/* the second half fails once, then all come again */
	    try(offers, count/2, now, 0);
	    deny = 1;
	    try(offers+count/2, count-count/2, now, 0);
	    deny = 0;
	    try(offers+count/2, count-count/2, now, 0);
	}
	deny = !strcmp(mode, "deny");
	/* with a cutoff the old articles go in the same transaction */
	try(offers, count, now, atoll(argv[4]));
	if (!sqlite3_get_autocommit(db) || (!strcmp(mode, "full") && releases != 1))
	    return 1;
	for (int i = 0; i < count; ++i) {
	    putchar(offers[i].result);
	    free(offers[i].body);
	}
    }
    shutdownDB();
    return 0;
}
