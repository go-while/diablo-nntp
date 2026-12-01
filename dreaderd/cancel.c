
/*
 * DREADERD/CANCEL.C
 *
 * 	Implement pre-cancel cache via shared memory segment.  The cache only
 *	applies to cancels that are received prior to the article being
 *	received.
 *
 * (c)Copyright 1998, Matthew Dillon, All Rights Reserved.  Refer to
 *    the COPYRIGHT file in the base directory of this distribution
 *    for specific rights granted.
 */

#include "defs.h"

Prototype void InitCancelCache(void);
Prototype int EnterCancelCache(const char *msgid);
Prototype int FindCancelCache(const char *msgid);

#define C_HSIZE		16384
#define C_HMASK		(C_HSIZE-1)

typedef struct {
    uint32 tag;		/* zero until an ID is published */
    char msgid[MAXMSGIDLEN + 1];
} CancelCacheEntry;

static CancelCacheEntry *CCacheAry;
static int CCacheLockFd = -1;

void
InitCancelCache(void)
{
#if USE_CANCEL_SHM
    char path[] = "/tmp/dreaderd.cancel.XXXXXX";
    int fd;
    int sid;
    void *base;

    /*
     * The unlinked file is only for per-slot POSIX record locks. The
     * master and forked workers keep the same descriptor, and a worker
     * that exits releases its locks. Control helpers do not inherit it
     * across exec.
     */
    fd = mkstemp(path);
    if (fd < 0) {
	logit(LOG_WARNING, "pre-cancel cache disabled: cannot create lock file: %s",
	    strerror(errno));
	return;
    }
    if (unlink(path) < 0 || fcntl(fd, F_SETFD, FD_CLOEXEC) < 0) {
	logit(LOG_WARNING, "pre-cancel cache disabled: cannot set up lock file: %s",
	    strerror(errno));
	close(fd);
	return;
    }

    sid = shmget(IPC_PRIVATE, C_HSIZE * sizeof(*CCacheAry), SHM_R|SHM_W);
    if (sid < 0) {
	logit(LOG_WARNING, "pre-cancel cache disabled: cannot allocate shared memory: %s",
	    strerror(errno));
	close(fd);
	return;
    }
    base = shmat(sid, NULL, 0);
    if (shmctl(sid, IPC_RMID, NULL) < 0) {
	logit(LOG_CRIT, "cannot mark pre-cancel shared memory for removal: %s",
	    strerror(errno));
	exit(1);
    }
    if (base == (void *)-1) {
	logit(LOG_CRIT, "cannot attach pre-cancel shared memory");
	exit(1);
    }
    CCacheAry = base;		/* a new SysV segment is zero-filled */
    CCacheLockFd = fd;
#endif
}

/*
 * Use the hash for placement and a fast miss. A hit always compares the
 * complete ID. Reserve zero as the unoccupied marker.
 */
static unsigned
CancelCacheSlot(const char *msgid, uint32 *tag)
{
    hash_t hv = msgidhash(msgid);

    *tag = (uint32)hv.h1 | 0x80000000U;
    return(((uint32)hv.h1 ^ (uint32)hv.h2) & C_HMASK);
}

static int
LockCancelCache(unsigned slot, int flags)
{
    if (rflock(CCacheLockFd, slot, 1, flags) < 0) {
	logit(LOG_WARNING, "cannot lock pre-cancel cache slot: %s", strerror(errno));
	return(-1);
    }
    return(0);
}

static void
UnlockCancelCache(unsigned slot)
{
    if (rflock(CCacheLockFd, slot, 1, XLOCK_UN) < 0) {
	logit(LOG_CRIT, "cannot unlock pre-cancel cache slot: %s", strerror(errno));
	_exit(1);		/* release this worker's locks */
    }
}

int
EnterCancelCache(const char *msgid)
{
    CancelCacheEntry *entry;
    uint32 tag;
    unsigned slot;
    size_t len;

    if (CCacheAry == NULL)
	return(-1);
    len = strlen(msgid);
    if (len > MAXMSGIDLEN)
	return(-1);

    slot = CancelCacheSlot(msgid, &tag);
    entry = &CCacheAry[slot];
    if (LockCancelCache(slot, XLOCK_EX) < 0)
	return(-1);

    /*
     * Clear the old marker before changing any ID bytes. If this worker
     * exits during a copy, the slot stays empty. The fence orders the
     * clear before the copy, and release publishes the completed ID.
     */
    CH_STORE_REL(&entry->tag, 0);
    __sync_synchronize();
    memcpy(entry->msgid, msgid, len + 1);
    CH_STORE_REL(&entry->tag, tag);
    UnlockCancelCache(slot);
    return(0);
}

int
FindCancelCache(const char *msgid)
{
    CancelCacheEntry *entry;
    uint32 tag;
    unsigned slot;
    int found;

    if (CCacheAry == NULL)
	return(-1);

    slot = CancelCacheSlot(msgid, &tag);
    entry = &CCacheAry[slot];
    if (CH_LOAD_ACQ(&entry->tag) != tag || LockCancelCache(slot, XLOCK_SH) < 0)
	return(-1);

    found = CH_LOAD_ACQ(&entry->tag) == tag && strcmp(entry->msgid, msgid) == 0;
    UnlockCancelCache(slot);
    return(found ? 0 : -1);
}
