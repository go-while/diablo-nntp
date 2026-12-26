/*
 * Read-only DOVS v1 snapshots made by util/doverstore.py.
 * Each reader process owns one connection. No statement is left active
 * while formatting output, or across a return to the event loop.
 */
#include "defs.h"
#include "overstore.h"

#ifdef SQLITE_READER_ENABLED
#include <sqlite3.h>

#define PAGE_ROWS 64
#define PAGE_BYTES (256 * 1024)

static sqlite3 *db;
static sqlite3_stmt *bounds, *lookup, *findId, *adjacent[2];
static char *pointHeader;
static sqlite3_stmt *numbers;
static dev_t device;
static ino_t inode;

static int
scalar(const char *sql, const char *want)
{
    sqlite3_stmt *s = NULL;
    const unsigned char *v;
    int ok = sqlite3_prepare_v2(db, sql, -1, &s, NULL) == SQLITE_OK &&
	sqlite3_step(s) == SQLITE_ROW && (v = sqlite3_column_text(s, 0)) != NULL &&
	strcmp((const char *)v, want) == 0 && sqlite3_step(s) == SQLITE_DONE;

    sqlite3_finalize(s);
    return ok;
}

static int
prepare(sqlite3_stmt **s, const char *sql)
{
    return sqlite3_prepare_v2(db, sql, -1, s, NULL) == SQLITE_OK;
}

/* LIST and NEWNEWS still walk dactive.kp. Reject a missing group or
 * different watermarks before offering service, including empty groups.
 * The converter's verify command checks the article data offline. */
static int
catalogMatches(void)
{
    FILE *f = fopen(PatDbExpand(ReaderDActivePat), "r");
    char *line = NULL;
    size_t cap = 0;
    ssize_t len;
    long long groups = 0;
    char expected[32];
    int ok = 0;

    if (!f)
	return 0;
    if (getline(&line, &cap, f) < 0 || strncmp(line, "$V00.00 ", 8))
	goto out;
    while ((len = getline(&line, &cap, f)) >= 0) {
	char group[MAXGNAME];
	const char *key;
	int size;
	artno_t low, high;

	if (line[0] != '+')
	    continue;
	if (len > INT_MAX || line[len - 1] != '\n')
	    goto out;
	key = KPDBGetField(line, len, NULL, &size, NULL);
	if (size <= 0 || (size_t)size >= sizeof(group) || memchr(key, 0, size))
	    goto out;
	memcpy(group, key, size);
	group[size] = 0;
	low = strtoll(KPDBGetField(line, len, "NB", NULL, "-1"), NULL, 10);
	high = strtoll(KPDBGetField(line, len, "NE", NULL, "-1"), NULL, 10);
	if (low < 0 || high < 0 || !OvSqliteBounds(group, &low, high))
	    goto out;
	++groups;
    }
    snprintf(expected, sizeof(expected), "%lld", groups);
    ok = feof(f) && !ferror(f) && scalar("SELECT count(*) FROM newsgroup", expected);
out:
    free(line);
    fclose(f);
    return ok;
}

static int
openStatements(void)
{
    return prepare(&bounds, DOpts.ReaderOverLive ?
	    "SELECT low FROM origin WHERE name=? AND low=? AND high=?" :
	    "SELECT first FROM newsgroup WHERE name=? AND low=? AND high=?") &&
	(!DOpts.ReaderOverLive ||
	 prepare(&numbers, "SELECT low,high,first,CASE "
	    "WHEN first=high AND high=9223372036854775807 THEN "
	    "NOT EXISTS (SELECT 1 FROM membership WHERE group_id=g.id AND number=g.high) "
	    "ELSE low>high OR first>high END FROM newsgroup g WHERE name=?")) &&
	prepare(&lookup,
	    "SELECT m.number,m.received,m.article_size,m.lines,"
	    "CASE WHEN m.received>=?4 THEN (SELECT header FROM article WHERE id=m.article_id) END,"
	    "g.iteration,g.high FROM newsgroup g CROSS JOIN membership m "
	    "WHERE g.name=?1 AND m.group_id=g.id AND m.number BETWEEN ?2 AND ?3 "
	    "ORDER BY m.number LIMIT 64") &&
	prepare(&adjacent[0], "SELECT number,received FROM membership WHERE group_id="
	    "(SELECT id FROM newsgroup WHERE name=?) AND number BETWEEN ? AND ? "
	    "ORDER BY number DESC LIMIT 256") &&
	prepare(&adjacent[1], "SELECT number,received FROM membership WHERE group_id="
	    "(SELECT id FROM newsgroup WHERE name=?) AND number BETWEEN ? AND ? "
	    "ORDER BY number LIMIT 256") &&
	prepare(&findId,
	    "SELECT m.number FROM newsgroup g CROSS JOIN article a INDEXED BY article_by_message_id "
	    "CROSS JOIN membership m INDEXED BY membership_by_article "
	    "WHERE g.name=? AND a.message_id=? AND m.article_id=a.id AND m.group_id=g.id "
	    "AND m.number>=g.first AND (?3<=0 OR g.high-m.number<?3) AND m.received>=?4 "
	    "ORDER BY m.number DESC LIMIT 1");
}

int
OvSqliteOpen(int checkOnly)
{
    const char *path = DOpts.ReaderOverDb;
    const char *suffix[] = { "-wal", "-shm", "-journal", NULL };
    int i, ok = 0;
    struct stat st;
    const char *why = "absolute path required";

    if (!path || *path != '/')
	goto out;
    if (stat(path, &st)) {
	why = strerror(errno);
	goto out;
    }
    if (!S_ISREG(st.st_mode)) {
	why = "expected a regular file";
	goto out;
    }
    /* A worker retry must still open the file validated by the parent. */
    if (DOpts.ReaderOverLive && !checkOnly &&
	(st.st_dev != device || st.st_ino != inode)) {
	why = "live database replaced since startup";
	goto out;
    }
    device = st.st_dev;
    inode = st.st_ino;
    for (i = 0; !DOpts.ReaderOverLive && suffix[i]; ++i) {
	char side[PATH_MAX];
	int n = snprintf(side, sizeof(side), "%s%s", path, suffix[i]);

	if (n < 0 || (size_t)n >= sizeof(side) ||
	    lstat(side, &st) == 0 || errno != ENOENT) {
	    why = "cannot establish absence of SQLite sidecars";
	    goto out;
	}
    }
    if (sqlite3_open_v2(path, &db, SQLITE_OPEN_READONLY | SQLITE_OPEN_PRIVATECACHE,
		       NULL) != SQLITE_OK) {
	int error = db ? sqlite3_system_errno(db) : 0;

	why = error ? strerror(error) : sqlite3_errmsg(db);
	goto out;
    }
    /* Concurrent first opens after a writer exit can contend for WAL
     * recovery. Wait only at startup, never in the request loop. */
    if (DOpts.ReaderOverLive && sqlite3_busy_timeout(db, 1000) != SQLITE_OK) {
	why = sqlite3_errmsg(db);
	goto out;
    }
    if (!scalar("SELECT application_id=0x444f5653 FROM pragma_application_id", "1") ||
	!scalar("PRAGMA user_version", DOpts.ReaderOverLive ? "2" : "1") ||
	!scalar("PRAGMA journal_mode", DOpts.ReaderOverLive ? "wal" : "delete") ||
	!scalar("SELECT id=1 AND as_of>=0 FROM snapshot", "1") ||
	!openStatements()) {
	why = sqlite3_errcode(db) == SQLITE_OK ?
	        (DOpts.ReaderOverLive ? "expected a DOVS v2 live database" :
	     "expected a complete DOVS v1 SQLite snapshot") : sqlite3_errmsg(db);
	goto out;
    }
    if (DOpts.ReaderOverLive && (stat(path, &st) || st.st_dev != device || st.st_ino != inode)) {
	why = "live database changed during open";
	goto out;
    }
    if (checkOnly && !catalogMatches()) {
	why = "active groups or bounds differ from snapshot";
	goto out;
    }
    if (DOpts.ReaderOverLive && sqlite3_busy_timeout(db, 0) != SQLITE_OK) {
	why = sqlite3_errmsg(db);
	goto out;
    }
    ok = 1;
out:
    if (!ok) {
	char reason[512];

	snprintf(reason, sizeof(reason), "%s", why);
	logit(LOG_CRIT, "readeroverdb %s: %s", path ? path : "(unset)", reason);
	if (checkOnly)
	    fprintf(stderr, "readeroverdb: %s\n", reason);
    }
    if (!ok || checkOnly) {
	sqlite3_finalize(adjacent[0]);
	sqlite3_finalize(adjacent[1]);
	adjacent[0] = adjacent[1] = NULL;
	sqlite3_finalize(numbers);
	numbers = NULL;
	sqlite3_finalize(bounds);
	sqlite3_finalize(lookup);
	sqlite3_finalize(findId);
	bounds = lookup = findId = NULL;
	sqlite3_close(db);
	db = NULL;
    }
    return ok;
}

/* Bind text keys as bytes, exactly as stored by the converter. */
static int
key(sqlite3_stmt *s, int slot, const char *text)
{
    return sqlite3_bind_blob(s, slot, text, strlen(text), SQLITE_STATIC) == SQLITE_OK;
}

static void
finish(sqlite3_stmt *s)
{
    if (sqlite3_reset(s) != SQLITE_OK)
	logit(LOG_ERR, "readeroverdb: %s", sqlite3_errmsg(db));
    sqlite3_clear_bindings(s);
}

/* Fetch the exact target and its identity in a single snapshot. The writer
 * checks that identity again before applying the authorization decision. */
int
OvSqliteCancelTarget(const char *group, const char *target, artno_t *number,
		     char *digest, OverStorePoint *p)
{
    sqlite3_stmt *s = NULL;
    int result = -1;
    const char *hex, *data;
    artno_t low, high;

    if (!OvSqliteNumbers(group, &low, &high, NULL))
	return sqlite3_errcode(db) == SQLITE_OK ? 0 : -1;
    if (prepare(&s, "SELECT m.number,hex(a.digest),a.header FROM newsgroup g "
	    "CROSS JOIN article a INDEXED BY article_by_message_id "
	    "CROSS JOIN membership m INDEXED BY membership_by_article "
	    "WHERE g.name=? AND a.message_id=? AND m.article_id=a.id AND m.group_id=g.id "
	    "ORDER BY m.number DESC LIMIT 1") && key(s, 1, group) && key(s, 2, target)) {
	switch (sqlite3_step(s)) {
	case SQLITE_DONE:
	    result = 1;
	    break;
	case SQLITE_ROW:
	    *number = sqlite3_column_int64(s, 0);
	    hex = (const char *)sqlite3_column_text(s, 1);
	    data = sqlite3_column_blob(s, 2);
	    p->headerLen = sqlite3_column_bytes(s, 2);
	    if (hex && strlen(hex) == 64 && data && p->headerLen > 0 &&
		p->headerLen <= OVER_HMAPSIZE / 2) {
		free(pointHeader);
		pointHeader = malloc(p->headerLen + 1);
		if (pointHeader) {
		    memcpy(digest, hex, 65);
		    memcpy(pointHeader, data, p->headerLen);
		    pointHeader[p->headerLen] = 0;
		    p->header = pointHeader;
		    result = 2;
		}
	    }
	    break;
	}
    }
    sqlite3_finalize(s);
    return result;
}

int
OvSqliteBounds(const char *group, artno_t *low, artno_t high)
{
    int found = key(bounds, 1, group) &&
	sqlite3_bind_int64(bounds, 2, *low) == SQLITE_OK &&
	sqlite3_bind_int64(bounds, 3, high) == SQLITE_OK &&
	sqlite3_step(bounds) == SQLITE_ROW;

    if (found)
	*low = sqlite3_column_int64(bounds, 0);
    finish(bounds);
    return found;
}

/* In live mode dactive.kp owns policy only. Read both watermarks from
 * one committed SQLite row, including on an established NNTP connection.
 * A group selection also needs the first visible number and empty state.
 * At LLONG_MAX there is no high + 1 to distinguish an empty group from
 * one last article. Resolve that tie in the same statement. */
int
OvSqliteNumbers(const char *group, artno_t *low, artno_t *high, int *empty)
{
    int found = key(numbers, 1, group) && sqlite3_step(numbers) == SQLITE_ROW;

    if (found) {
	*low = sqlite3_column_int64(numbers, empty ? 2 : 0);
	if (empty)
	    *empty = sqlite3_column_int(numbers, 3);
	*high = sqlite3_column_int64(numbers, 1);
    }
    finish(numbers);
    return found;
}

void
OvSqliteIdentity(uint64_t *dev, uint64_t *ino)
{
    *dev = device;
    *ino = inode;
}

/* Rows already hidden at conversion stay absent. Apply the reader's
 * current age limit to the surviving rows as the snapshot ages. */
static sqlite3_int64
cutoff(const char *group, const TimeRestrict *tr)
{
    OverExpire oe;
    int seconds;
    sqlite3_int64 since = tr ? tr->tr_Time : LLONG_MIN;

    GetOverExpire(group, &oe);
    seconds = oe.oe_LimitDays * 86400.0;
    if (seconds > 0 && since < CurTime.tv_sec - seconds)
	since = CurTime.tv_sec - seconds;
    return since;
}

/* Find a candidate by number in either direction. Count hidden rows
 * against the pass budget. A negative result asks the caller to yield. */
int
OvSqliteSeek(const char *group, artno_t *cursor, artno_t limit, int forward)
{
    sqlite3_stmt *s = adjacent[forward];
    sqlite3_int64 since = cutoff(group, NULL);
    int result = 0;
    int count = 0;

    if (key(s, 1, group) &&
	sqlite3_bind_int64(s, 2, forward ? *cursor : limit) == SQLITE_OK &&
	sqlite3_bind_int64(s, 3, forward ? limit : *cursor) == SQLITE_OK) {
	while (sqlite3_step(s) == SQLITE_ROW) {
	    *cursor = sqlite3_column_int64(s, 0);
	    if (sqlite3_column_int64(s, 1) >= since) {
		result = 1;
		break;
	    }
	    if (*cursor == limit)
		break;
	    *cursor += forward ? 1 : -1;
	    if (++count == 256) {
		result = -1;
		break;
	    }
	}
    }
    finish(s);
    return result;
}

artno_t
OvSqliteFind(const char *group, const char *msgid, artno_t maxScan)
{
    artno_t number = -1;

    /* The converter indexed the last Message-ID as a complete BLOB.
     * maxScan counts numbers (holes included), not matching rows. */
    if (group && msgid && key(findId, 1, group) && key(findId, 2, msgid) &&
	sqlite3_bind_int64(findId, 3, maxScan) == SQLITE_OK &&
	sqlite3_bind_int64(findId, 4, cutoff(group, NULL)) == SQLITE_OK &&
	sqlite3_step(findId) == SQLITE_ROW)
	number = sqlite3_column_int64(findId, 0);
    finish(findId);
    return number;
}

typedef struct {
    artno_t number;
    OverStorePoint point;
} Row;

/* Copy a bounded page, always allowing one whole header. The caller
 * resumes after the last row it actually emitted, never by OFFSET. */
static int
readPage(const char *group, artno_t first, artno_t last, const TimeRestrict *tr,
	 Row *rows, int limit)
{
    int count = 0, bytes = 0, rc = SQLITE_DONE;

    if (!group || !key(lookup, 1, group) ||
	sqlite3_bind_int64(lookup, 2, first) != SQLITE_OK ||
	sqlite3_bind_int64(lookup, 3, last) != SQLITE_OK ||
	sqlite3_bind_int64(lookup, 4, cutoff(group, tr)) != SQLITE_OK) {
	finish(lookup);
	return -1;
    }
    while (count < limit && bytes < PAGE_BYTES &&
	   (rc = sqlite3_step(lookup)) == SQLITE_ROW) {
	OverStorePoint *p = &rows[count].point;
	const void *data = sqlite3_column_blob(lookup, 4);
	int len = sqlite3_column_bytes(lookup, 4);
	char *copy;

	rows[count].number = sqlite3_column_int64(lookup, 0);
	if (sqlite3_column_type(lookup, 4) == SQLITE_NULL) {
	    p->header = NULL;
	    ++count;
	    continue;
	}
	if (!data || len <= 0 || len > OVER_HMAPSIZE / 2 ||
	    !(copy = malloc((size_t)len + 1))) {
	    logit(LOG_ERR, "readeroverdb: cannot copy header in %s", group);
	    rc = SQLITE_ERROR;
	    break;
	}
	memcpy(copy, data, len);
	copy[len] = 0;
	p->header = copy;
	p->headerLen = len;
	p->timeRcvd = sqlite3_column_int(lookup, 1);
	p->articleSize = sqlite3_column_int(lookup, 2);
	p->lines = sqlite3_column_int(lookup, 3);
	p->groupIteration = sqlite3_column_int(lookup, 5);
	p->groupEnd = sqlite3_column_int64(lookup, 6);
	bytes += len;
	++count;
    }
    finish(lookup);
    if (rc != SQLITE_ROW && rc != SQLITE_DONE) {
	while (count)
	    free((void *)rows[--count].point.header);
	return -1;
    }
    return count;
}

int
OvSqlitePoint(const char *group, artno_t number, OverStorePoint *point)
{
    Row row;

    if (readPage(group, number, number, NULL, &row, 1) != 1 || !row.point.header)
	return 0;
    free(pointHeader);
    *point = row.point;
    pointHeader = (char *)point->header;
    return 1;
}

int
OvSqliteRange(OverStoreRange *range)
{
    Row rows[PAGE_ROWS];

    while (!range->done && range->next <= range->last) {
	int i, count;
	int paused = 0;

	count = readPage(range->group, range->next, range->last,
			 range->timeRestrict, rows, PAGE_ROWS);
	if (count < 0)
	    return 0;
	if (!count) {
	    range->next = range->last;
	    break;
	}
	for (i = 0; i < count; ++i) {
	    OverStorePoint *p = &rows[i].point;

	    if (!paused)
		range->next = rows[i].number;	/* skip any preceding hole */
	    if (!paused && !range->canContinue(range->context))
		paused = 1;
	    if (!paused) {
		if (p->header)
		    range->emit(range->context, rows[i].number, p->header,
				p->headerLen, p->articleSize, p->lines);
		if (rows[i].number == range->last)
		    range->done = 1;
		else
		    range->next = rows[i].number + 1;
	    }
	    free((void *)p->header);
	}
	if (paused || range->done)
	    return 1;
    }
    range->done = 1;
    return 1;
}
#endif
