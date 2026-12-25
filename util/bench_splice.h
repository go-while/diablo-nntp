/*
 * Linux loopback relay experiment. The feeder has a single reader per
 * socket and at most one article awaiting a downstream acknowledgement.
 * Keep the ordinary parsed bytes for all validators and for partial sends.
 */
static int BenchSplice;

/* One contiguous validated range, split over at most six pipe pairs.
 * Only the first pair survives a successful send. */
#define PIPE_PARTS 6
#define PIPE_CHUNK (800 * 1024)
static struct {
    int fd[2], used;
} Parts[PIPE_PARTS];
static int OpenParts, SpanOffset, SpanLength, SpanDisabled;
static unsigned long long SpanCount, SpanSent, SpanFallback, MultiCount;

static void
SpanRelease(int keep)
{
    while (OpenParts > keep) {
        --OpenParts;
        close(Parts[OpenParts].fd[0]);
        close(Parts[OpenParts].fd[1]);
    }
    if (OpenParts)
        Parts[0].used = 0;
    SpanLength = 0;
}

static void
SpanClose(void)
{
    SpanRelease(0);
}

static void
SpanReport(void)
{
    const char *dir = getenv("DIABLO_BENCH_SPAN_DIR");
    char path[PATH_MAX], tmp[PATH_MAX];
    FILE *f;
    int n;

    if (!dir || !SpanCount)
	return;
    n = snprintf(path, sizeof(path), "%s/dspan.%ld", dir, (long)getpid());
    if (n <= 0 || (size_t)n >= sizeof(path))
	return;
    n = snprintf(tmp, sizeof(tmp), "%s/.dspan.%ld.tmp", dir, (long)getpid());
    if (n <= 0 || (size_t)n >= sizeof(tmp))
	return;
    if ((f = fopen(tmp, "w")) == NULL)
	return;
    fprintf(f, "SPAN %llu %llu %llu\n", SpanCount, SpanSent, SpanFallback);
    fprintf(f, "MULTI %llu\n", MultiCount);
    if (fclose(f) == 0)
	(void)rename(tmp, path);
}

static int
SpanOpen(int i)
{
    int *fd;

    if (i < OpenParts)
        return(1);
    if (SpanDisabled || i >= PIPE_PARTS || i != OpenParts)
        return(0);
    fd = Parts[i].fd;
    if (pipe2(fd, O_NONBLOCK | O_CLOEXEC) == 0) {
        if (fcntl(fd[1], F_SETPIPE_SZ, 1024 * 1024) >= 1024 * 1024) {
            Parts[i].used = 0;
            ++OpenParts;
            return(1);
        }
        close(fd[0]);
        close(fd[1]);
    }
    /* A failed overflow allocation leaves earlier data usable. */
    if (!i)
        SpanDisabled = 1;
    return(0);
}

/*
 * Include a complete final dot line only if visible at the scanned
 * boundary. Replay that line through bgets for normal validation.
 * Never consume a partial line or any part of the next command.
 * 'tail' belongs to the input buffer and is not in the pipe.
 */
static int
SpanReceive(Buffer *bi, Buffer *article, int room, int tail, int *lines)
{
    char *dst = article->bu_Data + article->bu_End;
    int offset = bsize(article) + tail;
    int count = 0, span, want, final;
    int i = OpenParts ? OpenParts - 1 : 0;
    int space = PIPE_CHUNK - (OpenParts ? Parts[i].used : 0);
    ssize_t n;

    if (SpanLength && offset != SpanOffset + SpanLength)
	return(0);
    room -= tail;
    if (space < 16384) {
        ++i;
        space = PIPE_CHUNK;
    }
    if (room > space)
        room = space;
    if (room > 384 * 1024)
        room = 384 * 1024;
    if (room < 16384 || i >= PIPE_PARTS || SpanDisabled)
	return(0);
    memcpy(dst, bi->bu_Data + bi->bu_Beg, tail);
    do {
	n = recv(bi->bu_Fd, dst + tail, room, MSG_PEEK);
    } while (n < 0 && errno == EINTR);
    if (n < 16384)
	return(0);
    span = WireBodySpan(dst, tail + n, &count);
    want = span - tail;
    if (want < 16384 || !SpanOpen(i))
	return(0);

    final = n - want >= 3 && !memcmp(dst + span, ".\r\n", 3);
    if (final)
	want += 3;

    do {
	n = splice(bi->bu_Fd, NULL, Parts[i].fd[1], NULL, want,
		    SPLICE_F_NONBLOCK);
    } while (n < 0 && errno == EINTR);
    if (n <= 0)
	return(0);	/* nothing consumed: use ordinary read */
    if (!SpanLength)
	SpanOffset = offset;
    SpanLength += n;
    Parts[i].used += n;
    /*
     * A full pipe can leave us mid-line. Finish this scanned range
     * only, using the input buffer as scratch. Leave this suffix to
     * the buffered sender. All subsequent input remains on the socket.
     */
    while (n < want) {
	int chunk = want - n;
	ssize_t got;

	if (chunk > bi->bu_DataMax)
	    chunk = bi->bu_DataMax;
	do {
	    got = read(bi->bu_Fd, bi->bu_Data, chunk);
	} while (got < 0 && errno == EINTR);
	if (got <= 0 || memcmp(bi->bu_Data, dst + tail + n, got))
	    return(-1);
	n += got;
    }
    *lines += count;
    bi->bu_Beg = bi->bu_End = bi->bu_NLScan = 0;
    if (final) {
	memcpy(bi->bu_Data, dst + span, 3);
	bi->bu_End = 3;
    }
    article->bu_End += span;
    return(span);
}

/* Header, command and any copied prefix have already been written. */
static int
SpanSend(int fd, Buffer *article)
{
    int sent = 0;
    int offset;
    int body = bsize(article) - SpanOffset - 3;
    int i;
    if (body < 0)
        return(-1);
    for (i = 0; i < OpenParts; ++i) {
        int left = Parts[i].used;
        int flags = sent + left == body + 3 ? 0 : SPLICE_F_MORE;
        while (left) {
            ssize_t n = splice(Parts[i].fd[0], NULL, fd, NULL, left, flags);
            if (n < 0 && errno == EINTR)
                continue;
            if (n <= 0)
                goto suffix;
            sent += n;
            left -= n;
        }
    }
suffix:
    if (sent > Parts[0].used)
        ++MultiCount;
    offset = SpanOffset + sent;
    if (sent != SpanLength) {
	++SpanFallback;
	SpanClose();
    } else {
	SpanRelease(1);
    }
    if (offset < bsize(article) &&
	WriteAll(fd, bstart(article) + offset, bsize(article) - offset))
	return(-1);
    if (sent) {
	SpanSent += sent < body ? sent : body;
	if (++SpanCount == 1 || SpanCount % 10000 == 0)
	    SpanReport();
    }
    return(0);
}

/* Identical boundaries to the scalar loop in WireBodySpan. Stop the vector pass
 * before a suspect block. The scalar loop resumes after the last accepted
 * newline, including any unfinished line that crossed a vector boundary. */
#if defined(DIABLO_LINUX_SPAN) && defined(__x86_64__) && defined(__GNUC__)
#define BENCH_VECTOR_LINES 1
#include <immintrin.h>
/* Assemble two 32-byte masks so the checks and line count run once
 * per cache line. Carry across the entire word, including bit 63.
 * Locate only the last accepted LF once, outside the forward pass. */
__attribute__((target("avx2,popcnt")))
static int
PairedLines(const char *p, int bytes, int *lines)
{
    const __m256i nl = _mm256_set1_epi8('\n');
    const __m256i cr = _mm256_set1_epi8('\r');
    const __m256i dot = _mm256_set1_epi8('.');
    unsigned long long prevCr = 0, atStart = 1;
    int pos, count = 0;

    for (pos = 0; pos <= bytes - 64; pos += 64) {
        __m256i a = _mm256_loadu_si256((const __m256i *)(p + pos));
        __m256i b = _mm256_loadu_si256((const __m256i *)(p + pos + 32));
        unsigned long long lf = (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(b, nl));
        unsigned long long r = (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(b, cr));
        lf = (lf << 32) | (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(a, nl));
        r = (r << 32) | (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(a, cr));
        unsigned long long dots = (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(b, dot));
        dots = (dots << 32) | (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(a, dot));
        /* A leading dot needs a second dot, including across blocks.
         * Leave an unresolved dot in byte 63 to the scalar parser. */
        if ((lf & ~((r << 1) | prevCr)) ||
            (dots & ((lf << 1) | atStart) & ~(dots >> 1)))
            break;
        count += __builtin_popcountll(lf);
        prevCr = r >> 63;
        atStart = lf >> 63;
    }
    if (!count)
        return 0;
    *lines += count;
    while (pos > 0 && p[pos-1] != '\n')
        --pos;
    return pos;
}
#endif
