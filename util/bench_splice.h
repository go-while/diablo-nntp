/*
 * Linux loopback relay experiment. The feeder has a single reader per
 * socket and at most one article awaiting a downstream acknowledgement.
 * Keep the ordinary parsed bytes for all validators and for partial sends.
 */
static int BenchSplice;
static int SpanPipe[2] = { -1, -1 };
static int SpanOffset, SpanLength, SpanDisabled;
static unsigned long long SpanCount, SpanSent, SpanFallback;

static void
SpanClose(void)
{
    if (SpanPipe[0] >= 0) {
	close(SpanPipe[0]);
	close(SpanPipe[1]);
	SpanPipe[0] = SpanPipe[1] = -1;
    }
    SpanLength = 0;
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
    if (fclose(f) == 0)
	(void)rename(tmp, path);
}

static int
SpanOpen(void)
{
    if (SpanDisabled)
	return(0);
    if (SpanPipe[0] >= 0)
	return(1);
    if (pipe2(SpanPipe, O_NONBLOCK | O_CLOEXEC) < 0 ||
	    fcntl(SpanPipe[1], F_SETPIPE_SZ, 1024 * 1024) < 1024 * 1024) {
	SpanClose();
	SpanDisabled = 1;
	return(0);
    }
    return(1);
}

/*
 * Hold only a contiguous run of scanned, complete CRLF lines. Never
 * consume the terminator, a partial line or the next command here.
 * 'tail' belongs to the input buffer and is not in the pipe.
 */
static int
SpanReceive(Buffer *bi, Buffer *article, int room, int tail, int *lines)
{
    char *dst = article->bu_Data + article->bu_End;
    int offset = bsize(article) + tail;
    int count = 0, span, want;
    ssize_t n;

    if (SpanLength && offset != SpanOffset + SpanLength)
	return(0);
    room -= tail;
    if (room > 800 * 1024 - SpanLength)
	room = 800 * 1024 - SpanLength;
    if (room > 384 * 1024)
	room = 384 * 1024;
    if (room < 16384 || !SpanOpen())
	return(0);
    memcpy(dst, bi->bu_Data + bi->bu_Beg, tail);
    do {
	n = recv(bi->bu_Fd, dst + tail, room, MSG_PEEK);
    } while (n < 0 && errno == EINTR);
    if (n < 16384)
	return(0);
    span = WireBodySpan(dst, tail + n, &count);
    want = span - tail;
    if (want < 16384)
	return(0);

    do {
	n = splice(bi->bu_Fd, NULL, SpanPipe[1], NULL, want,
		    SPLICE_F_NONBLOCK);
    } while (n < 0 && errno == EINTR);
    if (n <= 0)
	return(0);	/* nothing consumed: use ordinary read */
    if (!SpanLength)
	SpanOffset = offset;
    SpanLength += n;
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
    article->bu_End += span;
    return(span);
}

/* Header, command and any copied prefix have already been written. */
static int
SpanSend(int fd, Buffer *article)
{
    int sent = 0;
    int offset;
    while (sent < SpanLength) {
	ssize_t n = splice(SpanPipe[0], NULL, fd, NULL,
			SpanLength - sent, SPLICE_F_MORE);
	if (n < 0 && errno == EINTR)
	    continue;
	if (n <= 0)
	    break;
	sent += n;
    }
    offset = SpanOffset + sent;
    if (sent != SpanLength) {
	++SpanFallback;
	SpanClose();
    } else {
	SpanLength = 0;
    }
    if (WriteAll(fd, bstart(article) + offset, bsize(article) - offset))
	return(-1);
    if (sent) {
	SpanSent += sent;
	if (++SpanCount == 1 || SpanCount % 10000 == 0)
	    SpanReport();
    }
    return(0);
}
