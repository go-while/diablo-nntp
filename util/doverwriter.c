/*
 * DOVS v3. One local owner, one transaction per ready set. The only
 * positive feed reply is sent after the enclosing FULL commit.
 */
#ifndef _GNU_SOURCE
#define _GNU_SOURCE
#endif
#include <sys/types.h>
#include <sys/stat.h>
#include <sys/socket.h>
#include <sys/file.h>
#include <sys/un.h>
#include <errno.h>
#include <fcntl.h>
#include <limits.h>
#include <poll.h>
#include <signal.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <strings.h>
#include <time.h>
#include <unistd.h>
#ifdef __sun
#include <ucred.h>
#endif
#include <openssl/sha.h>
#include <sqlite3.h>

#define MAX_BODY (1024 * 1024)
#define MAX_HEADER (512 * 1024)
#define MAX_GROUPS 4096
#define CLIENTS 64
#define VECTOR 64
#define COMMIT 1024		/* articles in one transaction */
#define COMMIT_BYTES (16 * MAX_BODY)
#define PREFIX 24
#define CHECKPOINT 16384	/* pages in the WAL, 64 MiB */
#define WAL_LIMIT (256 * MAX_BODY)
#define RETIRE 256		/* articles in one step without a feed */
#ifndef RUN
#define RUN 12			/* 2^12 articles have their keys in a new run */
#endif
#define HASH 47			/* bits of a Message-ID's hash, six bytes in a row */

typedef sqlite3_int64 Number;
typedef unsigned char Byte;
typedef struct {
    const void *data;
    Number value;       /* blob length if data != NULL */
} Value;
typedef struct {
    Byte *body;
    size_t len;
    int feed;		/* offers with the same number stay in order, 0: alone */
    char result;
} Offer;

static sqlite3 *db;
static int lockfd = -1;
static struct stat identity;
static volatile sig_atomic_t stopping;

/*
 * article has one row for each Message-ID. An empty request refuses any
 * offer of it. An empty header has no article: a cancel, or its target.
 *
 * lookup finds an article by the hash of its Message-ID. New keys go into a
 * run of 4096 articles, some 30 pages. Sixteen full runs become one of the
 * next level, in the order of their hashes, up to runs of 2^24 articles. The
 * keys of old articles go a whole run at a time. So the work for an article
 * does not grow with the store. A look-up asks each run, the newest first: a
 * run's id is its last article >> RUN, times 4, plus 3 less its level. The
 * keys below merged have come from the level before.
 */
static const char schema[] =
    "PRAGMA application_id=1146050131; PRAGMA user_version=3;"
    "CREATE TABLE snapshot(id INTEGER PRIMARY KEY CHECK(id=1),as_of INTEGER NOT NULL);"
    "CREATE TABLE newsgroup(id INTEGER PRIMARY KEY,name BLOB NOT NULL UNIQUE,"
    "low INTEGER NOT NULL,high INTEGER NOT NULL,first INTEGER NOT NULL,iteration INTEGER NOT NULL);"
    "CREATE TABLE origin(name BLOB PRIMARY KEY,low INTEGER NOT NULL,"
    "high INTEGER NOT NULL) WITHOUT ROWID;"
    "CREATE TABLE article(id INTEGER PRIMARY KEY,message_id BLOB,received INTEGER NOT NULL,"
    "request BLOB NOT NULL,digest BLOB NOT NULL,header BLOB NOT NULL);"
    "CREATE TABLE membership(group_id INTEGER NOT NULL REFERENCES newsgroup(id),"
    "number INTEGER NOT NULL CHECK(number>=1),article_id INTEGER NOT NULL REFERENCES article(id),"
    "received INTEGER NOT NULL,article_size INTEGER NOT NULL,lines INTEGER NOT NULL,"
    "PRIMARY KEY(group_id,number)) WITHOUT ROWID;"
    "CREATE TABLE run(id INTEGER PRIMARY KEY,merged INTEGER);"
    "CREATE TABLE lookup(run INTEGER NOT NULL,hash INTEGER NOT NULL,article INTEGER NOT NULL,"
    "PRIMARY KEY(run,hash,article)) WITHOUT ROWID;";

static int
execSQL(const char *text)
{
    if (sqlite3_exec(db, text, NULL, NULL, NULL) == SQLITE_OK)
	return 1;
    fprintf(stderr, "doverwriter: %s\n", sqlite3_errmsg(db));
    return 0;
}

static int
scalar(sqlite3 *conn, const char *sql, const char *expected)
{
    sqlite3_stmt *s = NULL;
    int ok = sqlite3_prepare_v2(conn, sql, -1, &s, NULL) == SQLITE_OK;
    if (ok) {
	int rc = sqlite3_step(s);
	if (expected == NULL)
	    ok = rc == SQLITE_DONE;
	else
	    ok = rc == SQLITE_ROW && sqlite3_column_text(s, 0) &&
		!strcmp((const char *)sqlite3_column_text(s, 0), expected) &&
		sqlite3_step(s) == SQLITE_DONE;
    }
    sqlite3_finalize(s);
    return ok;
}

static int
formatOK(sqlite3 *conn, const char *version)
{
    return scalar(conn, "PRAGMA application_id", "1146050131" /* DOVS */) &&
	scalar(conn, "PRAGMA user_version", version) &&
	scalar(conn, "SELECT id FROM snapshot", "1");
}

static int
clearPath(const char *path, int source)
{
    const char *suffix[] = { "", "-journal", "-wal", "-shm" };
    char file[PATH_MAX];
    struct stat st;
    for (int i = source; i < 4; ++i) {
	if (snprintf(file, sizeof(file), "%s%s", path, suffix[i]) >= (int)sizeof(file) ||
	    lstat(file, &st) == 0 || errno != ENOENT)
	    return 0;
    }
    return 1;
}

static uint64_t
unpack(const Byte *p, int n)
{
    uint64_t v = 0;
    while (n--)
	v = (v << 8) | *p++;
    return v;
}

/* As in dreaderd/ovsqlite.c. A look-up compares the whole Message-ID too. */
static Number
hashOf(const void *id, size_t len)
{
    Byte sum[SHA256_DIGEST_LENGTH];
    SHA256(id, len, sum);
    return (Number)(unpack(sum, 8) >> (64-HASH));
}

static void
hashSQL(sqlite3_context *ctx, int n, sqlite3_value **v)
{
    (void)n;
    sqlite3_result_int64(ctx, hashOf(sqlite3_value_blob(v[0]), sqlite3_value_bytes(v[0])));
}

static int
initialize(const char *source, const char *path, const char *dir)
{
    sqlite3 *src = NULL;
    char tmp[PATH_MAX], *attach = NULL;
    int fd, ok = 0;
    if (!clearPath(source, 1) || !clearPath(path, 0) ||
	snprintf(tmp, sizeof(tmp), "%s/.dovs-XXXXXX", dir) >= (int)sizeof(tmp) ||
	(fd = mkstemp(tmp)) < 0)
	return 0;
    close(fd);
    if (sqlite3_open_v2(source, &src, SQLITE_OPEN_READONLY, NULL) != SQLITE_OK ||
	!formatOK(src, "1") || !scalar(src, "PRAGMA journal_mode", "delete") ||
	sqlite3_open_v2(tmp, &db, SQLITE_OPEN_READWRITE, NULL) != SQLITE_OK ||
	sqlite3_create_function(db, "hash", 1, SQLITE_UTF8 | SQLITE_DETERMINISTIC,
	    NULL, hashSQL, NULL, NULL) != SQLITE_OK ||
	!(attach = sqlite3_mprintf("ATTACH %Q AS old", source)) || !execSQL(attach) ||
	!execSQL("PRAGMA page_size=4096; PRAGMA synchronous=FULL; BEGIN") || !execSQL(schema) ||
	/* The converted articles get the numbers below zero, so that the
	 * new ones start with a run of their own. */
	!execSQL("INSERT INTO snapshot SELECT id,as_of FROM old.snapshot;"
	    "INSERT INTO newsgroup SELECT id,name,low,high,first,iteration FROM old.newsgroup;"
	    "INSERT INTO origin SELECT name,low,high FROM newsgroup;"
	    "INSERT INTO article SELECT id-n-1,message_id,coalesce((SELECT max(received) "
	    "FROM old.membership WHERE article_id=a.id),0),x'',digest,header "
	    "FROM (SELECT max(id) AS n FROM old.article) CROSS JOIN old.article a;"
	    "INSERT INTO membership SELECT group_id,number,article_id-n-1,received,article_size,lines "
	    "FROM (SELECT max(id) AS n FROM old.article) CROSS JOIN old.membership;"
	    "CREATE INDEX membership_by_article ON membership(article_id,group_id,number);"
	    "CREATE INDEX article_time ON article(received);"
	    "INSERT INTO lookup SELECT -1,hash(message_id),id FROM article "
	    "WHERE message_id IS NOT NULL ORDER BY 2;"
	    "INSERT INTO run SELECT -1,0 WHERE EXISTS (SELECT 1 FROM lookup);"
	    "COMMIT; DETACH old") ||
	!scalar(db, "PRAGMA integrity_check", "ok") ||
	!scalar(db, "PRAGMA foreign_key_check", NULL) ||
	!scalar(db, "PRAGMA journal_mode=WAL", "wal"))
	goto out;
    ok = 1;
out:
    sqlite3_free(attach);
    sqlite3_close(src);
    if (sqlite3_close(db) != SQLITE_OK)
	ok = 0;
    db = NULL;
    if (ok)
	ok = clearPath(path, 0) && link(tmp, path) == 0;
    if (unlink(tmp) < 0)
	ok = 0;
    if (ok) {
	fd = open(dir, O_RDONLY | O_DIRECTORY);
	ok = fd >= 0 && fsync(fd) == 0;
	if (fd >= 0)
	    close(fd);
    }
    return ok;
}

static int loadState(void);

/* A checkpoint sets the size of the database each time, mostly to what it
 * is. ZFS locks the whole file for that and waits until nobody reads it. */
static int
setSize(int fd, off_t size)
{
    struct stat st;
    return !fstat(fd, &st) && st.st_size == size ? 0 : ftruncate(fd, size);
}

static int
owner(const char *path)
{
    char lock[PATH_MAX];
    sqlite3_vfs *vfs = sqlite3_vfs_find(NULL);
    if (vfs && vfs->iVersion >= 3)
	vfs->xSetSystemCall(vfs, "ftruncate", (sqlite3_syscall_ptr)setSize);
    if (lstat(path, &identity) || !S_ISREG(identity.st_mode) ||
	identity.st_nlink != 1 || identity.st_uid != geteuid() ||
	snprintf(lock, sizeof(lock), "%s.lock", path) >= (int)sizeof(lock))
	return 0;
    lockfd = open(lock, O_RDWR | O_CREAT | O_NOFOLLOW, 0600);
    return lockfd >= 0 && !flock(lockfd, LOCK_EX | LOCK_NB) &&
	sqlite3_open_v2(path, &db, SQLITE_OPEN_READWRITE, NULL) == SQLITE_OK &&
	sqlite3_busy_timeout(db, 1000) == SQLITE_OK && formatOK(db, "3") &&
	scalar(db, "PRAGMA journal_mode", "wal") &&
	/* Savepoint scratch need not hit the filesystem. Keep the durable
	 * WAL on disk. The larger a checkpoint is, the more articles share
	 * the pages it writes. Stay below WAL_LIMIT. */
	execSQL("PRAGMA foreign_keys=ON; PRAGMA synchronous=FULL;"
	    "PRAGMA temp_store=MEMORY; PRAGMA journal_size_limit=268435456;"
	    /* room for the runs of the first level and the ends of the groups */
	    "PRAGMA cache_size=-131072;"
	    "CREATE TEMP TABLE gone(id INTEGER PRIMARY KEY);"
	    "CREATE TEMP TABLE touched(id INTEGER PRIMARY KEY);"
	    "BEGIN IMMEDIATE; COMMIT") &&
	sqlite3_wal_autocheckpoint(db, CHECKPOINT) == SQLITE_OK &&
	scalar(db, "PRAGMA foreign_keys", "1") && scalar(db, "PRAGMA synchronous", "2") &&
	loadState();
}

/* Fixed SQL only. The next statement releases the preceding row. Any
 * SQLite error poisons this transaction, including automatic rollback. */
static struct {
    const char *sql;
    sqlite3_stmt *stmt;
} cache[64];
static sqlite3_stmt *row;
static int failed;

#define INT(v) ((Value){NULL, (v)})
#define BLOB(p,n) ((Value){(p), (n)})
#define TEXT(p) BLOB(p, strlen(p))
#define SQL(q,...) stepSQL(q, (Value[]){{NULL,0}, __VA_ARGS__}, \
    sizeof((Value[]){{NULL,0}, __VA_ARGS__}) / sizeof(Value) - 1)

static void
resetRow(void)
{
    if (row) {
	sqlite3_reset(row);
	sqlite3_clear_bindings(row);
	row = NULL;
    }
}

static int
stepSQL(const char *sql, const Value *args, int count)
{
    int rc = SQLITE_ERROR;
    resetRow();
    if (failed)
	return 0;
    for (size_t i = 0; i < sizeof(cache)/sizeof(cache[0]); ++i) {
	if (!cache[i].sql) {
	    if (sqlite3_prepare_v2(db, sql, -1, &cache[i].stmt, NULL) != SQLITE_OK)
		break;
	    cache[i].sql = sql;
	}
	if (cache[i].sql == sql) {
	    row = cache[i].stmt;
	    break;
	}
    }
    if (!row || sqlite3_bind_parameter_count(row) != count)
	goto error;
    for (int i = 1; i <= count; ++i) {
	Value v = args[i];
	rc = v.data ? sqlite3_bind_blob(row, i, v.data, (int)v.value, SQLITE_TRANSIENT)
		    : sqlite3_bind_int64(row, i, v.value);
	if (rc != SQLITE_OK)
	    goto error;
    }
    rc = sqlite3_step(row);
    if (rc == SQLITE_ROW)
	return 1;
    if (rc == SQLITE_DONE) {
	resetRow();
	return 0;
    }
error:
    fprintf(stderr, "overview transaction failed: %s\n", sqlite3_errmsg(db));
    failed = 1;
    resetRow();
    return 0;
}

static void
shutdownDB(void)
{
    resetRow();
    for (size_t i = 0; i < sizeof(cache)/sizeof(cache[0]); ++i)
	sqlite3_finalize(cache[i].stmt);
    sqlite3_close(db);
    if (lockfd >= 0)
	close(lockfd);
}

static Number
col(int index)
{
    return sqlite3_column_int64(row, index);
}

static int
equalColumn(const void *p, size_t n)
{
    const void *data = sqlite3_column_blob(row, 0);
    if (!data && sqlite3_errcode(db) == SQLITE_NOMEM)
	failed = 1;
    return data && sqlite3_column_bytes(row, 0) == (int)n && !memcmp(p, data, n);
}

/* The marks of the groups in touched. */
static void
refresh(void)
{
    SQL("UPDATE newsgroup SET low=coalesce((SELECT min(number) FROM membership "
	"WHERE group_id=newsgroup.id),high+(high<9223372036854775807)) "
	"WHERE id IN (SELECT id FROM touched)");
    SQL("UPDATE newsgroup SET first=max(first,low) WHERE id IN (SELECT id FROM touched)");
    SQL("DELETE FROM touched");
}

static Number newest;		/* the last article */
static Number openRun;		/* its row is there in this transaction */
static Number convertedUntil;

/* The Message-IDs of the newest 15 to 16 million articles, four bits for
 * each in the part of 2^20 it is in. A new article is not there but for a
 * few in a thousand, so it needs no look into the runs of that part. */
#define PARTS 16
#define PART(article) ((article) >> (RUN+8))
static Byte seen[PARTS][1 << 22];
static Number seenPart;		/* the newest */

static int
seenBits(Number part, Number hash, int set)
{
    Byte *bits = seen[part & (PARTS-1)];
    int found = 1;
    for (int i = 0; i < 4; ++i) {
	Number bit = (hash + i*(hash >> 25 | 1)) & 0x1ffffff;
	found &= bits[bit >> 3] >> (bit & 7);
	if (set)
	    bits[bit >> 3] |= 1 << (bit & 7);
    }
    return found;
}

/* The row of a Message-ID, if the article is one of the newest: an offer
 * comes again when its answer was lost, or from another feeder. For two
 * days that can also be one of the last articles before a conversion. */
static int
known(const char *id, Number now)
{
    Number hash = hashOf(id, strlen(id));
    for (Number part = seenPart; part >= 0 && part > seenPart-PARTS; --part)
	if (seenBits(part, hash, 0) &&
	    SQL("SELECT request,a.id FROM run CROSS JOIN lookup l ON l.run=run.id AND l.hash=?1 "
		"CROSS JOIN article a ON a.id=l.article WHERE run.id BETWEEN ?2 AND ?3 "
		"AND a.message_id=?4 ORDER BY run.id DESC LIMIT 1",
		INT(hash), INT(part*256*4), INT(((part|15)*256+255)*4+3), TEXT(id)))
	    return 1;
    return now < convertedUntil &&
	SQL("SELECT request,a.id FROM lookup l CROSS JOIN article a ON a.id=l.article "
	    "WHERE l.run=-1 AND l.hash=? AND a.message_id=?", INT(hash), TEXT(id));
}

static Number
addArticle(const char *id, Number now, Value offer, Value digest, Value header)
{
    Number hash = hashOf(id, strlen(id)), run;
    SQL("INSERT INTO article VALUES (?,?,?,?,?,?)",
	INT(++newest), TEXT(id), INT(now), offer, digest, header);
    run = (newest >> RUN)*4+3;
    if (run != openRun)
	SQL("INSERT OR IGNORE INTO run VALUES (?,0)", INT(run));
    openRun = run;
    /* An old key is there when the same article had the same number before. */
    SQL("INSERT OR IGNORE INTO lookup VALUES (?,?,?)", INT(run), INT(hash), INT(newest));
    if (PART(newest) > seenPart) {	/* never back after a rollback */
	seenPart = PART(newest);
	memset(seen[seenPart & (PARTS-1)], 0, sizeof(seen[0]));
    }
    seenBits(PART(newest), hash, 1);
    return newest;
}

/* Sixteen full runs of a level become one of the next. At each 512th article
 * twice as many keys go on as are new, so in time for the next sixteen. */
static void
mergeRuns(Number before)
{
    for (int level = 0; level < 3; ++level) {
	int shift = 4*(level+1), tag = 3-level;
	Number keys = ((newest >> 9)-(before >> 9)) * 1024;
	while (keys && SQL("SELECT id>>2 FROM run WHERE id>=0 AND id&3=? ORDER BY id LIMIT 1", INT(tag))) {
	    Number first = col(0) >> shift << shift, last = first + (1 << shift) - 1;
	    Number to = last*4+tag-1, from = 0, until;
	    /* Not all full yet, or still something to come from the level before. */
	    if (last >= (newest+1) >> RUN ||
		SQL("SELECT 1 FROM run WHERE id BETWEEN ? AND ? AND id&3>?",
		    INT(first*4), INT(last*4+3), INT(tag)))
		break;
	    if (SQL("SELECT merged FROM run WHERE id=?", INT(to)))
		from = col(0);
	    else
		SQL("INSERT INTO run VALUES (?,0)", INT(to));
	    until = from + (keys << (HASH-RUN-shift));
	    SQL("INSERT INTO lookup SELECT ?1,hash,article FROM lookup WHERE run IN (SELECT id "
		"FROM run WHERE id BETWEEN ?2 AND ?3 AND id&3=?4) AND hash>=?5 AND hash<?6 ORDER BY hash",
		INT(to), INT(first*4), INT(last*4+3), INT(tag), INT(from), INT(until));
	    SQL("DELETE FROM lookup WHERE run IN (SELECT id FROM run WHERE id BETWEEN ? AND ? "
		"AND id&3=?) AND hash>=? AND hash<?",
		INT(first*4), INT(last*4+3), INT(tag), INT(from), INT(until));
	    keys = 0;
	    if (until >> HASH) {
		SQL("DELETE FROM run WHERE id BETWEEN ? AND ? AND id&3=?",
		    INT(first*4), INT(last*4+3), INT(tag));
		keys = (until-((Number)1 << HASH)) >> (HASH-RUN-shift);
		until = 0;
	    }
	    SQL("UPDATE run SET merged=? WHERE id=?", INT(until), INT(to));
	}
    }
}

static void
removeMembership(Number group, Number number, Number article)
{
    SQL("DELETE FROM membership WHERE group_id=? AND number=?", INT(group), INT(number));
    SQL("UPDATE article SET request=x'',header=CASE WHEN EXISTS (SELECT 1 FROM membership "
	"WHERE article_id=?1) THEN header ELSE x'' END WHERE id=?1", INT(article));
    SQL("INSERT OR IGNORE INTO touched VALUES (?)", INT(group));
    refresh();
}

static int
finishTransaction(void)
{
    resetRow();
    if (!failed && execSQL("COMMIT"))
	return 1;
    if (!sqlite3_get_autocommit(db) && !execSQL("ROLLBACK"))
	stopping = 1;
    return 0;
}

/* Up to limit articles whose time is over go, one statement for each table,
 * and the keys of a run that has no article any more. */
static int
retire(Number cutoff, int limit, int *more)
{
    int n;
    SQL("INSERT INTO gone SELECT id FROM article INDEXED BY article_time "
	"WHERE received<? ORDER BY received LIMIT ?", INT(cutoff), INT(limit));
    n = failed ? 0 : sqlite3_changes(db);
    if (n) {
	SQL("INSERT OR IGNORE INTO touched SELECT group_id FROM membership "
	    "WHERE article_id IN (SELECT id FROM gone)");
	SQL("DELETE FROM membership WHERE article_id IN (SELECT id FROM gone)");
	SQL("DELETE FROM article WHERE id IN (SELECT id FROM gone)");
	SQL("DELETE FROM gone");
	refresh();
    }
    *more = n == limit;
    /* Each run by its own numbers: one article from a clock that was ahead
     * stays long. A run has 16^level times 2^RUN, the converted one all < 0. */
    if (SQL("SELECT id FROM run WHERE NOT EXISTS (SELECT 1 FROM article a WHERE "
	    "a.id<((run.id>>2)+1)<<?1 AND a.id>=CASE run.id WHEN -1 THEN -9223372036854775807 "
	    "ELSE ((run.id>>2)+1-(1<<(4*(3-(run.id&3)))))<<?1 END) LIMIT 1", INT(RUN))) {
	Number run = col(0);
	*more = 1;
	if (SQL("SELECT hash,article FROM lookup WHERE run=? ORDER BY hash,article LIMIT 1 OFFSET ?",
		INT(run), INT(4*limit-1))) {
	    Number hash = col(0), art = col(1);
	    SQL("DELETE FROM lookup WHERE run=?1 AND (hash,article)<=(?2,?3)",
		INT(run), INT(hash), INT(art));
	} else {
	    SQL("DELETE FROM lookup WHERE run=?", INT(run));
	    if (!failed && !sqlite3_changes(db))
		SQL("DELETE FROM run WHERE id=?", INT(run));
	}
    }
    return n;
}

static int
expireBatch(Number cutoff, int limit, int *more)
{
    failed = !execSQL("BEGIN IMMEDIATE");
    int n = retire(cutoff, limit, more);
    return finishTransaction() ? n : -1;
}

static int
loadState(void)
{
    failed = 0;
    /* The newest articles can be gone before older ones, when the clock was
     * ahead. Never use the numbers of a merged run or of a later one again. */
    if (SQL("SELECT max(n,coalesce((SELECT max((((id>>2)+1)<<?1)-1) FROM run "
	    "WHERE id&3<3 OR id>>2>n>>?1),-1)) FROM "
	    "(SELECT coalesce(max(id),-1) AS n FROM article)", INT(RUN)))
	newest = col(0);
    if (SQL("SELECT as_of FROM snapshot WHERE EXISTS (SELECT 1 FROM run WHERE id=-1)"))
	convertedUntil = col(0)+2*86400;
    seenPart = PART(newest+1);
    Number first = seenPart < PARTS ? 0 : seenPart-PARTS+1;
    int more = SQL("SELECT l.hash,l.article FROM run CROSS JOIN lookup l ON l.run=run.id "
	"WHERE run.id>=? AND l.article>=?", INT(first*256*4), INT(first << (RUN+8)));
    while (more) {
	seenBits(PART(col(1)), col(0), 1);
	int rc = sqlite3_step(row);
	more = rc == SQLITE_ROW;
	failed |= !more && rc != SQLITE_DONE;
    }
    resetRow();
    return !failed;
}

typedef struct {
    char *name;
    Number number, group;
} Position;

typedef struct {
    char *name, *target, *digest;
    Number number;
} Cancel;

typedef struct {
    char *id, *host;
    Byte *header;
    size_t length;
    Number size, lines;
    int groups, cancels;
    Byte fingerprint[SHA256_DIGEST_LENGTH];
    Position positions[MAX_GROUPS];
    Cancel controls[MAX_GROUPS];
} Request;

/* Reused by the single writer. A request never outlives its frame. */
static Request request;

static int
decimal(const char *s, Number min, Number max, Number *result)
{
    char *end;
    if (*s == '-' && min == -1 && !strcmp(s, "-1")) {
	*result = -1;
	return 1;
    }
    if (*s < '0' || *s > '9' || strlen(s) > 20)
	return 0;
    errno = 0;
    *result = strtoll(s, &end, 10);
    return !errno && !*end && *result >= min && *result <= max;
}

/* As in doverstore.py the last Message-ID supplies the index key. */
static int
matches(const Byte *header, size_t len, const char *id)
{
    const Byte *last = NULL, *end = header + len, *p;
    size_t n = strlen(id);
    if (n < 2 || id[0] != '<' || strcspn(id+1, "<> \t\r\n") != n-2 || id[n-1] != '>')
	return 0;
    for (p = header; p < end; ) {
	const Byte *nl = memchr(p, '\n', end-p);
	if (*p == '\n' || (*p == '\r' && (p+1 == end || p[1] == '\n')))
	    break;
	if (end-p >= 11 && !strncasecmp((const char *)p, "Message-ID:", 11))
	    last = p+11;
	if (!nl)
	    break;
	p = nl+1;
    }
    if (!last)
	return 0;
    while (last < end && strchr(" \t\r\n", *last)) {
	if (*last == '\n' && (last+1 == end || (last[1] != ' ' && last[1] != '\t')))
	    return 0;
	++last;
    }
    return (size_t)(end-last) >= n && !memcmp(last, id, n) &&
	(last+n == end || strchr(" \t\r\n", last[n]));
}

static char *
split(char *part)
{
    char *next = strchr(part, ' ');
    if (!next || next == part || !next[1])
	return NULL;
    *next = 0;
    return next+1;
}

static int
groupOrder(const void *a, const void *b)
{
    return strcmp(*(char *const *)a, *(char *const *)b);
}

static int
parse(Request *r, Offer *offer, Byte *scratch)
{
    char *p = (char *)offer->body, *end = p + offer->len;
    char *names[MAX_GROUPS];
    Byte *digest = scratch;
    int i = 0;
    r->groups = r->cancels = 0;
    while (p < end && *p) {
	char *nul = memchr(p, 0, end-p);
	if (!nul)
	    return 0;
	/* Hash exactly the original fixed fields, group fields and header.
	 * Cancel authorization can change after an ambiguous commit. */
	if (i < 5 || *p == 'G') {
	    memcpy(digest, p, nul-p+1);
	    digest += nul-p+1;
	}
	switch (i++) {
	case 0:
	    if (strcmp(p, "F"))
		return 0;
	    break;
	case 1:
	    if (!decimal(p, 1, INT_MAX-1, &r->size))
		return 0;
	    break;
	case 2:
	    if (!decimal(p, -1, INT_MAX, &r->lines))
		return 0;
	    break;
	case 3:
	    r->id = p;
	    break;
	case 4:
	    if (*p != '+' && strcmp(p, "="))
		return 0;
	    r->host = p;
	    break;
	default:
	    if (*p == 'G') {
		if (r->groups == MAX_GROUPS)
		    return 0;
		Position *pos = &r->positions[r->groups];
		pos->name = split(p+1);
		if (!pos->name || !decimal(p+1, 0, INT64_MAX, &pos->number))
		    return 0;
		names[r->groups++] = pos->name;
	    } else {
		if (r->cancels == MAX_GROUPS)
		    return 0;
		Cancel *c = &r->controls[r->cancels++];
		*c = (Cancel){0};
		if (*p == 'C') {
		    if (!(c->name = split(p+1)) || !(c->digest = split(c->name)) ||
			!(c->target = split(c->digest)) || strlen(c->digest) != 64 ||
			!decimal(p+1, 1, INT64_MAX, &c->number))
			return 0;
		} else if (*p == 'N') {
		    c->name = p+1;
		    if (!(c->target = split(c->name)))
			return 0;
		} else if (*p == 'P' && p[1]) {
		    c->target = p+1;
		} else {
		    return 0;
		}
	    }
	}
	p = nul+1;
    }
    if (i < 5 || p == end || ++p == end || end-p > MAX_HEADER || memchr(p, 0, end-p))
	return 0;
    r->header = (Byte *)p;
    r->length = end-p;
    if (!matches(r->header, r->length, r->id))
	return 0;
    qsort(names, r->groups, sizeof(*names), groupOrder);
    for (i = 1; i < r->groups; ++i)
	if (!strcmp(names[i-1], names[i]))
	    return 0;
    memcpy(digest, p, r->length);
    if (!SHA256(scratch, digest-scratch+r->length, r->fingerprint))
	failed = 1;
    return !failed;
}

static char
cancel(const Cancel *c, Number now)
{
    if (!c->name) {
	if (!known(c->target, now))
	    addArticle(c->target, now, BLOB("", 0), BLOB("", 0), BLOB("", 0));
    } else if (!c->number) {
	/* The reader found nothing: has it come in since? */
	if (known(c->target, now) &&
	    SQL("SELECT 1 FROM newsgroup g CROSS JOIN membership m INDEXED BY membership_by_article "
		"WHERE g.name=? AND m.article_id=? AND m.group_id=g.id", TEXT(c->name), INT(col(1))))
	    return 'T';
    } else if (SQL("SELECT hex(a.digest),m.group_id,a.id FROM membership m "
	    "JOIN newsgroup g ON m.group_id=g.id JOIN article a ON a.id=m.article_id "
	    "WHERE g.name=? AND m.number=? AND a.message_id=?",
	    TEXT(c->name), INT(c->number), TEXT(c->target))) {
	Number group = col(1), article = col(2);
	if (!equalColumn(c->digest, 64))
	    return 'T';
	removeMembership(group, c->number, article);
    }
    return failed ? 'T' : 'O';
}

static char
apply(Offer *offer, Number now)
{
    Request *r = &request;
    static Byte scratch[MAX_BODY];
    Byte digest[SHA256_DIGEST_LENGTH];
    if (!parse(r, offer, scratch))
	return 'R';
    if (known(r->id, now))
	return equalColumn(r->fingerprint, sizeof(r->fingerprint)) ? 'O' : 'R';

    size_t used = r->length;
    memcpy(scratch, r->header, used);
    if (r->groups && *r->host != '=') {
	size_t n = strlen(r->host+1);
	if (used + 6 + n + 2 > MAX_HEADER)
	    return 'R';
	memcpy(scratch+used, "Xref: ", 6);
	memcpy(scratch+used+6, r->host+1, n);
	used += 6+n;
    }
    for (int i = 0; i < r->groups; ++i) {
	Position *p = &r->positions[i];
	if (!SQL("SELECT id,low,high,first FROM newsgroup WHERE name=?", TEXT(p->name)))
	    return 'T';
	p->group = col(0);
	Number low = col(1), high = col(2), first = col(3);
	if (!p->number) {
	    if (high == INT64_MAX)
		return 'R';
	    p->number = high+1;
	} else if (SQL("SELECT 1 FROM membership WHERE group_id=? AND number=?",
		INT(p->group), INT(p->number)))
	    return 'R';
	if (!high || low > high)
	    low = first = p->number;
	if (*r->host != '=') {
	    int n = snprintf((char *)scratch+used, MAX_HEADER-used, " %s:%lld",
		p->name, (long long)p->number);
	    if (n < 0 || (size_t)n+2 > MAX_HEADER-used)
		return 'R';
	    used += n;
	}
	SQL("UPDATE newsgroup SET low=min(?1,?2),high=max(high,?2),first=min(?3,?2) "
	    "WHERE id=?4", INT(low), INT(p->number), INT(first), INT(p->group));
    }
    if (r->groups) {
	if (*r->host != '=') {
	    memcpy(scratch+used, "\r\n", 2);
	    used += 2;
	}
	if (!SHA256(scratch, used, digest))
	    return 'T';
    }
    if (r->groups || r->cancels) {
	int stored = r->groups > 0;
	Number article = addArticle(r->id, now, BLOB(r->fingerprint, sizeof(r->fingerprint)),
	    BLOB(digest, stored ? sizeof(digest) : 0), BLOB(scratch, stored ? used : 0));
	for (int i = 0; i < r->groups; ++i) {
	    Position *p = &r->positions[i];
	    SQL("INSERT INTO membership VALUES (?,?,?,?,?,?)",
		INT(p->group), INT(p->number), INT(article), INT(now), INT(r->size), INT(r->lines));
	}
    }
    for (int i = 0; i < r->cancels; ++i)
	if (cancel(&r->controls[i], now) != 'O')
	    return 'T';
    return failed ? 'T' : 'O';
}

/* One transaction for all offers that are ready. Up to twice as many old
 * articles go with them, so a backlog gets smaller while a feed runs.
 * Returns the number of these, or -1. */
static int
commitBatch(Offer **offers, int count, Number now, Number cutoff)
{
    int stopped = 0, gone = 0, more;
    Number before = newest;
    failed = !execSQL("BEGIN IMMEDIATE");
    openRun = -1;
    for (int i = 0; i < count && !failed; ++i) {
	Number last = newest;
	/* On a single feed a temporary failure ends the session. Leave
	 * its suffix unprocessed so a retry cannot reverse number order. */
	if (stopped && offers[i]->feed == stopped)
	    continue;
	SQL("SAVEPOINT offer");
	offers[i]->result = failed ? 'T' : apply(offers[i], now);
	if (offers[i]->result != 'O') {
	    SQL("ROLLBACK TO offer");
	    newest = last;
	    openRun = -1;
	}
	SQL("RELEASE offer");
	if (offers[i]->result == 'T')
	    stopped = offers[i]->feed;
    }
    mergeRuns(before);
    if (cutoff)
	gone = retire(cutoff, 2*count, &more);
    if (finishTransaction())
	return gone;
    newest = before;
    for (int i = 0; i < count; ++i)
	offers[i]->result = 'T';
    return -1;
}

/* From half the limit on, try to start the WAL again. That waits for the
 * readers' statements of the moment. Only at the limit the feeds wait. */
static int
walBlocked(Number limit, int *stalled)
{
    int rc;
    char wal[PATH_MAX];
    struct stat st;
    if (stalled)
	*stalled = 0;
    snprintf(wal, sizeof(wal), "%s-wal", sqlite3_db_filename(db, "main"));
    if (stat(wal, &st) || st.st_size < limit/2)
	return 0;
    sqlite3_busy_timeout(db, st.st_size >= limit ? 500 : 100);
    rc = sqlite3_wal_checkpoint_v2(db, "main", SQLITE_CHECKPOINT_TRUNCATE, NULL, NULL);
    sqlite3_busy_timeout(db, 1000);
    if (rc != SQLITE_OK && stalled)
	*stalled = 1;
    return rc != SQLITE_OK && st.st_size >= limit;
}

static Number
millis(void)
{
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts))
	exit(1);
    return (Number)ts.tv_sec * 1000 + ts.tv_nsec/1000000;
}

typedef struct {
    Byte prefix[PREFIX];
    size_t have;
    Number deadline;
    Offer offer;
    int vector, count;
    Offer items[VECTOR];
} Client;

static Client clients[CLIENTS];
static struct pollfd pollset[CLIENTS+1];

static void
respond(int i, const char *results, int n)
{
    int fd = pollset[i].fd;
    /* A short or lost reply is unconfirmed. Never block another peer. */
    if (n)
	(void)send(fd, results, n, 0);
    close(fd);
    pollset[i].fd = -1;
    free(clients[i].offer.body);
    clients[i] = (Client){0};
}

static void
reply(int i, char result)
{
    respond(i, &result, result != 0);
}

/* DOW3 has the DOW2 identity and byte limit. Inside are consecutive
 * length-prefixed DOW2 bodies. Validate the entire envelope before SQL. */
static int
splitVector(Client *c)
{
    Byte *p = c->offer.body;
    size_t left = c->offer.len;
    while (left) {
	if (c->count == VECTOR || left < 4)
	    return 0;
	size_t len = unpack(p, 4);
	if (!len || len > left-4)
	    return 0;
	c->items[c->count++] = (Offer){ .body = p+4, .len = len };
	p += len+4;
	left -= len+4;
    }
    return c->count >= 2;
}

static int
receive(int i, int blocked)
{
    Client *c = &clients[i];
    Offer *o = &c->offer;
    Byte *p = o->body ? o->body : c->prefix;
    size_t need = (o->body ? o->len : PREFIX)-c->have;
    ssize_t n = recv(pollset[i].fd, p+c->have, need, 0);
    if (n <= 0) {
	if (!n || (errno != EAGAIN && errno != EWOULDBLOCK && errno != EINTR))
	    reply(i, 0);
	return 0;
    }
    c->have += n;
    if ((size_t)n < need)
	return 0;
    if (o->body) {
	if (c->vector && !splitVector(c)) {
	    reply(i, 'T');
	    return 0;
	}
	if (!c->vector) {
	    c->items[0] = *o;
	    c->count = 1;
	}
	return 1;
    }
    o->len = unpack(p+20, 4);
    c->vector = memcmp(p, "DOW3", 4) == 0;
    if ((c->vector ? !o->len : memcmp(p, "DOW2", 4)) ||
	unpack(p+4, 8) != (uint64_t)identity.st_dev ||
	unpack(p+12, 8) != (uint64_t)identity.st_ino || o->len > MAX_BODY || blocked) {
	reply(i, 'T');
	return 0;
    }
    if (!o->len) {
	reply(i, 'O');
	return 0;
    }
    if (!(o->body = malloc(o->len))) {
	reply(i, 'T');
	return 0;
    }
    c->have = 0;
    return receive(i, blocked);
}

static int
nonblock(int fd)
{
    return fcntl(fd, F_SETFD, FD_CLOEXEC) == 0 &&
	fcntl(fd, F_SETFL, O_NONBLOCK) == 0;
}

static int
sameUser(int fd)
{
#if defined(__linux__)
    struct ucred cred;
    socklen_t len = sizeof(cred);
    return getsockopt(fd, SOL_SOCKET, SO_PEERCRED, &cred, &len) == 0 &&
	len == sizeof(cred) && cred.uid == geteuid();
#elif defined(__sun)
    ucred_t *cred = NULL;
    if (getpeerucred(fd, &cred) != 0)
	return 0;
    int ok = ucred_geteuid(cred) == geteuid();
    ucred_free(cred);
    return ok;
#elif defined(__FreeBSD__) || defined(__NetBSD__) || defined(__OpenBSD__) || defined(__DragonFly__) || defined(__APPLE__)
    uid_t uid;
    gid_t gid;
    return getpeereid(fd, &uid, &gid) == 0 && uid == geteuid();
#else
    /* No verified peer credentials on this platform. */
    return 0;
#endif
}

static int
admit(int listener)
{
    for (int i = 0; i < CLIENTS; ++i) {
	if (pollset[i].fd >= 0)
	    continue;
	int fd = accept(listener, NULL, NULL);
	if (fd < 0)
	    return errno == EAGAIN || errno == EWOULDBLOCK || errno == EINTR ||
		errno == ECONNABORTED;
	if (!nonblock(fd) || !sameUser(fd)) {
	    close(fd);
	    continue;
	}
	pollset[i] = (struct pollfd){fd, POLLIN, 0};
	clients[i].deadline = millis()+4000;
    }
    return 1;
}

static struct {
    long long offers, batches, accepted, refused, retries, expired;
} stats;

static void
report(void)
{
    printf("DOVS {'offers': %lld, 'batches': %lld, 'accepted': %lld, "
	"'refused': %lld, 'retries': %lld, 'expired': %lld}\n",
	stats.offers, stats.batches, stats.accepted, stats.refused, stats.retries, stats.expired);
    fflush(stdout);
}

static void
flush(const int *slots, int n, int blocked, Number retention)
{
    static Offer *batch[COMMIT];
    int total = 0, gone = 0;
    Number start = millis(), now = time(NULL);
    for (int i = 0; i < n; ++i) {
	Client *c = &clients[slots[i]];
	for (int j = 0; j < c->count; ++j) {
	    c->items[j].feed = c->vector ? i+1 : 0;
	    c->items[j].result = 'T';
	    batch[total++] = &c->items[j];
	}
    }
    if (!blocked)
	gone = commitBatch(batch, total, now, retention ? now-retention : 0);
    if (gone > 0)
	stats.expired += gone;
    ++stats.batches;
    stats.offers += total;
    for (int i = 0; i < n; ++i) {
	Client *c = &clients[slots[i]];
	char results[VECTOR];
	for (int j = 0; j < c->count; ++j) {
	    char result = results[j] = c->items[j].result;
	    stats.accepted += result == 'O';
	    stats.refused += result == 'R';
	    stats.retries += result == 'T';
	}
	respond(slots[i], results, c->count);
    }
    if (millis()-start >= 1000)
	fprintf(stderr, "slow overview commit %d offers, %lld ms\n", total, (long long)(millis()-start));
}

static int
run(int listener, Number retention)
{
    int blocked = 0, several = 0, slots[CLIENTS];
    Number nextWal = 0, walWait = 1000, nextExpiry = 0, nextReport = millis()+60000, go = 0;
    for (int i = 0; i < CLIENTS; ++i)
	pollset[i].fd = -1;
    puts("READY DOVS 3 WAL FULL");
    fflush(stdout);
    while (!stopping) {
	Number now = millis();
	if (now >= nextWal) {
	    int stalled, pressure = walBlocked(WAL_LIMIT, &stalled);
	    if (pressure != blocked)
		fprintf(stderr, "DOVS WAL %s\n", pressure ? "paused" : "resumed");
	    blocked = pressure;
	    walWait = stalled && !blocked ? (walWait < 8000 ? walWait*2 : 10000) : 1000;
	    now = millis();
	    nextWal = now+walWait;
	}
	int timeout = 250, full = 1;
	if (retention && !blocked && nextExpiry-now < timeout)
	    timeout = nextExpiry > now ? (int)(nextExpiry-now) : 0;
	for (int i = 0; i < CLIENTS; ++i) {
	    if (pollset[i].fd >= 0 && clients[i].deadline <= now)
		reply(i, 'T');
	    if (clients[i].count && go-now < timeout)
		timeout = go > now ? (int)(go-now) : 0;
	    if (pollset[i].fd < 0)
		full = 0;
	    else if (clients[i].deadline-now < timeout)
		timeout = (int)(clients[i].deadline-now);
	}
	pollset[CLIENTS] = (struct pollfd){full ? -1 : listener, POLLIN, 0};
	if (poll(pollset, CLIENTS+1, timeout) < 0) {
	    if (errno == EINTR)
		continue;
	    return 0;
	}
	if (pollset[CLIENTS].revents && !admit(listener))
	    return 0;
	int old = 0, ready = 0, count = 0, total = 0;
	size_t bytes = 0;
	for (int i = 0; i < CLIENTS; ++i) {
	    old += clients[i].count > 0;
	    if (pollset[i].revents && !clients[i].count && receive(i, blocked))
		pollset[i].events = 0;
	    ready += clients[i].count > 0;
	}
	/* With several feeds a commit waits a moment for the others: one for
	 * all is cheaper than two that take turns. */
	now = millis();
	if (!old)
	    go = now + (several ? 2 : 0);
	if (ready && now < go)
	    continue;
	for (int i = 0; ready && i < CLIENTS; ++i) {
	    if (!clients[i].count)
		continue;
	    size_t len = clients[i].offer.len;
	    if (count && (total+clients[i].count > COMMIT || bytes+len > COMMIT_BYTES)) {
		flush(slots, count, blocked, retention);
		count = total = 0;
		bytes = 0;
	    }
	    slots[count++] = i;
	    total += clients[i].count;
	    bytes += len;
	}
	if (count) {
	    flush(slots, count, blocked, retention);
	    several = ready > 1 || poll(pollset, CLIENTS+1, 0) > 0;
	}
	now = millis();
	if (!count && retention && !blocked && now >= nextExpiry) {
	    int more;
	    int n = expireBatch((Number)time(NULL)-retention, RETIRE, &more);
	    if (n < 0)
		return 0;
	    stats.expired += n;
	    /* A backlog takes a quarter of the time, the rest is the feed's. */
	    nextExpiry = more ? millis()+3*(millis()-now) : now+30000;
	}
	if (now >= nextReport) {
	    report();
	    nextReport = now+60000;
	}
    }
    return 1;
}

static void
stop(int sig)
{
    (void)sig;
    stopping = 1;
}

static int
serve(const char *path, Number days)
{
    struct sockaddr_un addr = {0};
    struct stat st;
    int fd, ok = 0;
    addr.sun_family = AF_UNIX;
    if (snprintf(addr.sun_path, sizeof(addr.sun_path), "%s.sock", path) >= (int)sizeof(addr.sun_path)
	|| !owner(path))
	return 0;
    if (lstat(addr.sun_path, &st) == 0 && (!S_ISSOCK(st.st_mode) || unlink(addr.sun_path)))
	return 0;
    signal(SIGPIPE, SIG_IGN);
    signal(SIGINT, stop);
    signal(SIGTERM, stop);
    if ((fd = socket(AF_UNIX, SOCK_STREAM, 0)) < 0)
	return 0;
    if (nonblock(fd) && bind(fd, (struct sockaddr *)&addr, sizeof(addr)) == 0) {
	if (!chmod(addr.sun_path, 0600) && !listen(fd, CLIENTS)) {
	    ok = run(fd, days*86400);
	    for (int i = 0; i < CLIENTS; ++i)
		if (pollset[i].fd >= 0)
		    reply(i, 0);
	    report();
	}
	unlink(addr.sun_path);
    }
    close(fd);
    return ok;
}

#ifndef WRITER_TEST
int
main(int argc, char **argv)
{
    char dir[PATH_MAX];
    struct stat st;
    const char *path;
    Number days = 0;
    int init = argc == 4 && !strcmp(argv[1], "init");
    umask(077);
    if (!init && !((argc == 4 || argc == 5) && !strcmp(argv[1], "serve") &&
	((argc == 4 && !strcmp(argv[3], "--keep-all")) ||
	 (argc == 5 && !strcmp(argv[3], "--retention-days") && decimal(argv[4], 1, 36500, &days))))) {
	fprintf(stderr, "usage: doverwriter init SNAPSHOT ABS_DB\n"
	    "       doverwriter serve ABS_DB (--retention-days DAYS | --keep-all)\n");
	return 1;
    }
    path = argv[init ? 3 : 2];
    if (*path != '/' || strlen(path) >= sizeof(dir))
	return 1;
    memcpy(dir, path, strlen(path)+1);
    *strrchr(dir, '/') = 0;
    if (stat(dir, &st) || !S_ISDIR(st.st_mode) || st.st_uid != geteuid() || (st.st_mode & 077)) {
	fprintf(stderr, "doverwriter: use a private directory owned by the writer\n");
	return 1;
    }
    int ok = init ? initialize(argv[2], path, dir) : serve(path, days);
    if (!ok)
	fprintf(stderr, "doverwriter: %s failed for %s (%s)\n", argv[1], path,
	    db ? sqlite3_errmsg(db) : strerror(errno));
    shutdownDB();
    return ok ? 0 : 1;
}
#endif
