/*
 * DOVS v2. One local owner, one transaction per ready set. The only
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
#define BATCH 16
#define VECTOR 64
#define BATCH_BYTES (2 * MAX_BODY)
#define PREFIX 24
#define RETIRE 256

typedef sqlite3_int64 Number;
typedef unsigned char Byte;
typedef struct {
    const void *data;
    Number value;       /* blob length if data != NULL */
} Value;
typedef struct {
    Byte *body;
    size_t len;
    char result;
} Offer;

static sqlite3 *db;
static int lockfd = -1;
static struct stat identity;
static volatile sig_atomic_t stopping;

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

static int
initialize(const char *source, const char *path, const char *dir)
{
    sqlite3 *src = NULL;
    sqlite3_backup *copy;
    char tmp[PATH_MAX];
    int fd, ok = 0;
    if (!clearPath(source, 1) || !clearPath(path, 0) ||
	snprintf(tmp, sizeof(tmp), "%s/.dovs-XXXXXX", dir) >= (int)sizeof(tmp) ||
	(fd = mkstemp(tmp)) < 0)
	return 0;
    close(fd);
    if (sqlite3_open_v2(source, &src, SQLITE_OPEN_READONLY, NULL) != SQLITE_OK ||
	!formatOK(src, "1") || !scalar(src, "PRAGMA journal_mode", "delete") ||
	sqlite3_open_v2(tmp, &db, SQLITE_OPEN_READWRITE, NULL) != SQLITE_OK ||
	!(copy = sqlite3_backup_init(db, "main", src, "main")))
	goto out;
    int rc = sqlite3_backup_step(copy, -1);
    if (sqlite3_backup_finish(copy) != SQLITE_OK || rc != SQLITE_DONE ||
	!scalar(db, "PRAGMA integrity_check", "ok") ||
	!scalar(db, "PRAGMA foreign_key_check", NULL) ||
	!execSQL("PRAGMA synchronous=FULL; BEGIN IMMEDIATE;"
	    "CREATE TABLE origin(name BLOB PRIMARY KEY,low INTEGER NOT NULL,"
	    "high INTEGER NOT NULL) WITHOUT ROWID;"
	    "INSERT INTO origin SELECT name,low,high FROM newsgroup;"
	    "CREATE TABLE receipt(message_id BLOB PRIMARY KEY,request BLOB NOT NULL,"
	    "received INTEGER NOT NULL) WITHOUT ROWID;"
	    "CREATE INDEX receipt_time ON receipt(received);"
	    "CREATE TABLE suppressed(message_id BLOB PRIMARY KEY,"
	    "received INTEGER NOT NULL) WITHOUT ROWID;"
	    "CREATE INDEX suppressed_time ON suppressed(received);"
	    "CREATE INDEX membership_time ON membership(received);"
	    "PRAGMA user_version=2; COMMIT") ||
	!scalar(db, "PRAGMA journal_mode=WAL", "wal"))
	goto out;
    ok = 1;
out:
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

static int
owner(const char *path)
{
    char lock[PATH_MAX];
    if (lstat(path, &identity) || !S_ISREG(identity.st_mode) ||
	identity.st_nlink != 1 || identity.st_uid != geteuid() ||
	snprintf(lock, sizeof(lock), "%s.lock", path) >= (int)sizeof(lock))
	return 0;
    lockfd = open(lock, O_RDWR | O_CREAT | O_NOFOLLOW, 0600);
    return lockfd >= 0 && !flock(lockfd, LOCK_EX | LOCK_NB) &&
	sqlite3_open_v2(path, &db, SQLITE_OPEN_READWRITE, NULL) == SQLITE_OK &&
	sqlite3_busy_timeout(db, 1000) == SQLITE_OK && formatOK(db, "2") &&
	scalar(db, "PRAGMA journal_mode", "wal") &&
	/* Savepoint scratch need not hit the filesystem. Keep the durable
	 * WAL on disk. Amortize checkpoint writes across more vectors on
	 * 4 KiB databases while staying below the 64 MiB pressure check. */
	execSQL("PRAGMA foreign_keys=ON; PRAGMA synchronous=FULL;"
	    "PRAGMA temp_store=MEMORY; PRAGMA journal_size_limit=67108864;"
	    "BEGIN IMMEDIATE; COMMIT") &&
	sqlite3_wal_autocheckpoint(db, scalar(db, "PRAGMA page_size", "4096") ?
	    8192 : 1000) == SQLITE_OK &&
	scalar(db, "PRAGMA foreign_keys", "1") && scalar(db, "PRAGMA synchronous", "2");
}

/* Fixed SQL only. The next statement releases the preceding row. Any
 * SQLite error poisons this transaction, including automatic rollback. */
static struct {
    const char *sql;
    sqlite3_stmt *stmt;
} cache[40];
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

static void
refresh(Number group)
{
    SQL("UPDATE newsgroup SET low=coalesce((SELECT min(number) FROM membership "
	"WHERE group_id=?1),high+(high<9223372036854775807)) WHERE id=?1", INT(group));
    SQL("UPDATE newsgroup SET first=max(first,low) WHERE id=?", INT(group));
}

static void
removeMembership(Number group, Number number, Number article)
{
    SQL("DELETE FROM membership WHERE group_id=? AND number=?", INT(group), INT(number));
    SQL("UPDATE receipt SET request=x'' WHERE message_id="
	"(SELECT message_id FROM article WHERE id=?)", INT(article));
    SQL("DELETE FROM article WHERE id=?1 AND NOT EXISTS "
	"(SELECT 1 FROM membership WHERE article_id=?1)", INT(article));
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

static int
expireBatch(Number cutoff, int limit, int *more)
{
    struct { Number group, number, article; } rows[RETIRE];
    sqlite3_stmt *s = NULL;
    int n = 0, rc = SQLITE_ERROR;
    failed = 0;
    if (limit < 1 || limit > RETIRE || !execSQL("BEGIN IMMEDIATE"))
	return -1;
    if (sqlite3_prepare_v2(db, "SELECT group_id,number,article_id FROM membership "
	"INDEXED BY membership_time WHERE received<? ORDER BY received LIMIT ?",
	-1, &s, NULL) == SQLITE_OK &&
	sqlite3_bind_int64(s, 1, cutoff) == SQLITE_OK &&
	sqlite3_bind_int(s, 2, limit) == SQLITE_OK) {
	while ((rc = sqlite3_step(s)) == SQLITE_ROW && n < limit) {
	    rows[n].group = sqlite3_column_int64(s, 0);
	    rows[n].number = sqlite3_column_int64(s, 1);
	    rows[n++].article = sqlite3_column_int64(s, 2);
	}
    }
    sqlite3_finalize(s);
    failed = rc != SQLITE_DONE;
    for (int i = 0; i < n; ++i)
	removeMembership(rows[i].group, rows[i].number, rows[i].article);
    for (int i = 0; i < n; ++i) {
	int j = 0;
	while (j < i && rows[j].group != rows[i].group)
	    ++j;
	if (j == i)
	    refresh(rows[i].group);
    }
    *more = n == limit;
    SQL("DELETE FROM receipt WHERE message_id IN (SELECT message_id FROM receipt "
	"WHERE received<? ORDER BY received LIMIT ?)", INT(cutoff), INT(limit));
    *more |= sqlite3_changes(db) == limit;
    SQL("DELETE FROM suppressed WHERE message_id IN (SELECT message_id FROM suppressed "
	"WHERE received<? ORDER BY received LIMIT ?)", INT(cutoff), INT(limit));
    *more |= sqlite3_changes(db) == limit;
    return finishTransaction() ? n : -1;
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
	SQL("INSERT OR IGNORE INTO suppressed VALUES (?,?)", TEXT(c->target), INT(now));
    } else if (!c->number) {
	if (SQL("SELECT 1 FROM newsgroup g CROSS JOIN article a INDEXED BY article_by_message_id "
		"CROSS JOIN membership m INDEXED BY membership_by_article "
		"WHERE g.name=? AND a.message_id=? AND m.article_id=a.id AND m.group_id=g.id",
		TEXT(c->name), TEXT(c->target)))
	    return 'T';
    } else if (SQL("SELECT hex(a.digest),m.group_id,a.id FROM membership m "
	    "JOIN newsgroup g ON m.group_id=g.id JOIN article a ON a.id=m.article_id "
	    "WHERE g.name=? AND m.number=? AND a.message_id=?",
	    TEXT(c->name), INT(c->number), TEXT(c->target))) {
	Number group = col(1), article = col(2);
	if (!equalColumn(c->digest, 64))
	    return 'T';
	removeMembership(group, c->number, article);
	refresh(group);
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
    if (SQL("SELECT request FROM receipt WHERE message_id=?", TEXT(r->id)))
	return equalColumn(r->fingerprint, sizeof(r->fingerprint)) ? 'O' : 'R';
    if (SQL("SELECT 1 FROM suppressed WHERE message_id=?", TEXT(r->id)) ||
	SQL("SELECT 1 FROM article WHERE message_id=?", TEXT(r->id)))
	return 'R';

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
	SQL("INSERT INTO article (digest,message_id,header) VALUES (?,?,?)",
	    BLOB(digest, sizeof(digest)), TEXT(r->id), BLOB(scratch, used));
	Number article = sqlite3_last_insert_rowid(db);
	for (int i = 0; i < r->groups; ++i) {
	    Position *p = &r->positions[i];
	    SQL("INSERT INTO membership VALUES (?,?,?,?,?,?)",
		INT(p->group), INT(p->number), INT(article), INT(now), INT(r->size), INT(r->lines));
	}
    }
    for (int i = 0; i < r->cancels; ++i)
	if (cancel(&r->controls[i], now) != 'O')
	    return 'T';
    if (r->groups || r->cancels)
	SQL("INSERT INTO receipt VALUES (?,?,?)", TEXT(r->id),
	    BLOB(r->fingerprint, sizeof(r->fingerprint)), INT(now));
    return failed ? 'T' : 'O';
}

static void
commitBatch(Offer **offers, int count, Number now, int ordered)
{
    failed = !execSQL("BEGIN IMMEDIATE");
    for (int i = 0; i < count && !failed; ++i) {
	if (!execSQL("SAVEPOINT offer")) {
	    failed = 1;
	    break;
	}
	offers[i]->result = apply(offers[i], now);
	resetRow();
	if (!failed && offers[i]->result != 'O' && !execSQL("ROLLBACK TO offer"))
	    failed = 1;
	if (!failed && !execSQL("RELEASE offer"))
	    failed = 1;
	/* On a single feed a temporary failure ends the session. Leave
	 * its suffix unprocessed so a retry cannot reverse number order. */
	if (ordered && offers[i]->result == 'T')
	    break;
    }
    if (!finishTransaction())
	for (int i = 0; i < count; ++i)
	    offers[i]->result = 'T';
}

static int
walBlocked(Number limit)
{
    int pages, copied, rc;
    failed = 0;
    if (!SQL("PRAGMA page_size"))
	return 1;
    Number size = col(0);
    resetRow();
    rc = sqlite3_wal_checkpoint_v2(db, "main", SQLITE_CHECKPOINT_PASSIVE, &pages, &copied);
    if (rc != SQLITE_OK || pages < 0)
	return 1;
    if (pages*size < limit)
	return 0;
    if (copied < pages)
	return 1;
    sqlite3_busy_timeout(db, 0);
    rc = sqlite3_wal_checkpoint_v2(db, "main", SQLITE_CHECKPOINT_TRUNCATE, NULL, NULL);
    sqlite3_busy_timeout(db, 1000);
    return rc != SQLITE_OK;
}

static Number
millis(void)
{
    struct timespec ts;
    if (clock_gettime(CLOCK_MONOTONIC, &ts))
	exit(1);
    return (Number)ts.tv_sec * 1000 + ts.tv_nsec/1000000;
}

static uint64_t
unpack(const Byte *p, int n)
{
    uint64_t v = 0;
    while (n--)
	v = (v << 8) | *p++;
    return v;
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
flush(int *slots, int n, int blocked)
{
    Offer *batch[VECTOR];
    char results[VECTOR];
    Client *first = &clients[slots[0]];
    int total = first->vector ? first->count : n;
    Number start = millis();
    /* A transaction is either one ordered vector or independent singles. */
    for (int i = 0; i < total; ++i) {
	batch[i] = first->vector ? &first->items[i] : &clients[slots[i]].offer;
	batch[i]->result = 'T';
    }
    if (!blocked)
	commitBatch(batch, total, time(NULL), first->vector);
    ++stats.batches;
    stats.offers += total;
    for (int i = 0; i < total; ++i) {
	char result = results[i] = batch[i]->result;
	stats.accepted += result == 'O';
	stats.refused += result == 'R';
	stats.retries += result == 'T';
    }
    if (first->vector)
	respond(slots[0], results, total);
    else
	for (int i = 0; i < n; ++i)
	    reply(slots[i], results[i]);
    if (millis()-start >= 1000)
	fprintf(stderr, "slow overview commit %d offers, %lld ms\n", total, (long long)(millis()-start));
}

static int
run(int listener, Number retention)
{
    int blocked = 0, slots[BATCH];
    Number nextWal = 0, nextExpiry = 0, nextReport = millis()+60000;
    for (int i = 0; i < CLIENTS; ++i)
	pollset[i].fd = -1;
    puts("READY DOVS 2 WAL FULL");
    fflush(stdout);
    while (!stopping) {
	Number now = millis();
	if (now >= nextWal) {
	    int pressure = walBlocked(64*1024*1024);
	    if (pressure != blocked)
		fprintf(stderr, "DOVS WAL %s\n", pressure ? "paused" : "resumed");
	    blocked = pressure;
	    nextWal = now+1000;
	}
	int timeout = 250, full = 1;
	for (int i = 0; i < CLIENTS; ++i) {
	    if (pollset[i].fd >= 0 && clients[i].deadline <= now)
		reply(i, 'T');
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
	int count = 0;
	size_t bytes = 0;
	for (int i = 0; i < CLIENTS; ++i) {
	    if (!pollset[i].revents || !receive(i, blocked))
		continue;
	    size_t len = clients[i].offer.len;
	    if (count && (count == BATCH || len+bytes > BATCH_BYTES ||
		clients[i].vector || clients[slots[0]].vector)) {
		flush(slots, count, blocked);
		count = 0;
		bytes = 0;
	    }
	    slots[count++] = i;
	    bytes += len;
	}
	if (count)
	    flush(slots, count, blocked);
	now = millis();
	if (retention && !blocked && now >= nextExpiry) {
	    int more;
	    int n = expireBatch((Number)time(NULL)-retention, RETIRE, &more);
	    if (n < 0)
		return 0;
	    stats.expired += n;
	    nextExpiry = now + (more ? 0 : 30000);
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
