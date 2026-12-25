/* One outstanding wanted CHECK per streaming lane. Benchmark build only. */
#include <sys/un.h>
static int ohfd = -1;
static int ohPending;
static unsigned long long ohCoupled;
static char ohid[47], ohticket[32];

static int
ohExchange(char op, const char *arg, char *reply, size_t cap)
{
    char line[420];
    int paired = op == 'Q' && ohPending;
    int n = paired ? snprintf(line, sizeof(line), "C %s\nQ %s\n", ohticket, arg)
                   : snprintf(line, sizeof(line), "%c %s\n", op, arg);
    size_t i;
    if (n <= 0 || (size_t)n >= sizeof(line))
        return -1;
    if (ohfd < 0) {
        struct sockaddr_un a;
        const char *path = getenv("HIST_SOCKET");
        struct timeval tv = { 15, 0 };
        if (!path || *path != '/' || strlen(path) >= sizeof(a.sun_path))
            return -1;
        memset(&a, 0, sizeof(a));
        a.sun_family = AF_UNIX;
        strcpy(a.sun_path, path);
        ohfd = socket(AF_UNIX, SOCK_STREAM, 0);
        if (ohfd < 0 ||
            setsockopt(ohfd, SOL_SOCKET, SO_RCVTIMEO, &tv, sizeof(tv)) ||
            setsockopt(ohfd, SOL_SOCKET, SO_SNDTIMEO, &tv, sizeof(tv)) ||
            connect(ohfd, (struct sockaddr *)&a, sizeof(a)))
            return -1;
    }
    for (i = 0; i < (size_t)n;) {
        ssize_t sent = write(ohfd, line + i, n - i);
        if (sent < 0 && errno == EINTR) continue;
        if (sent <= 0) return -1;
        i += sent;
    }
    for (i = 0; i + 1 < cap;) {
        ssize_t got = read(ohfd, reply + i, cap - 1 - i);
        if (got < 0 && errno == EINTR) continue;
        if (got <= 0 || memchr(reply + i, 0, got))
            return -1;
        i += got;
        if (paired && i >= 3 && memcmp(reply, "OK\n", 3))
            return -1;
        if (paired && i <= 3)
            continue; /* the two service responses may arrive separately */
        if (reply[i-1] == '\n') {
            size_t prefix = paired ? 3 : 0;
            if (memchr(reply+prefix, '\n', i-1-prefix))
                return -1;
            reply[i-1] = 0;
            if (prefix)
                memmove(reply, reply+prefix, i-prefix);
            return 0;
        }
    }
    return -1;
}

static int
ohResult(const char *id, const char *reply)
{
    if (!strcmp(reply, "D")) return 438;
    if (!strcmp(reply, "P")) return 431;
    if (ohid[0] || strncmp(reply, "W ", 2) || !reply[2] ||
        strlen(reply+2) >= sizeof(ohticket) ||
        strspn(reply+2, "0123456789") != strlen(reply+2))
        return 0;
    strcpy(ohid, id);
    strcpy(ohticket, reply+2);
    return 238;
}

static int
ohReserve(const char *id, int take)
{
    char reply[40];
    if (take && ohid[0] && !strcmp(ohid, id))
        return 238;
    if (strlen(id) != 46 || ohExchange('R', id, reply, sizeof(reply)))
        return 0;
    return ohResult(id, reply);
}

/* Delay only across a complete next CHECK already in the input buffer.
 * Leave consumption and all checks to the ordinary command loop. */
#define OH_MAX 8
static char ohChecks[OH_MAX][47];
static int ohCount;

static int
ohBuffered(Buffer *bi)
{
    const unsigned char *p;
    int i;
    if (bi->bu_End - bi->bu_Beg < 54)
        return 0;
    p = (const unsigned char *)bi->bu_Data + bi->bu_Beg;
    if (memcmp(p, "CHECK <", 7) || memcmp(p + 51, ">\r\n", 3))
        return 0;
    for (i = 7; i < 51; ++i)
        if (p[i] <= 32 || p[i] >= 127)
            return 0;
    return 1;
}

/* Probe only immediately available plain input after downstream delivery.
 * Any bytes consumed are still processed by bgets and the normal CHECK path.
 * A short or noncanonical line forces the ordinary immediate commit. */
static int
ohCanJoin(Buffer *bi, const char *id)
{
    const char *option = getenv("OH_JOIN");
    const char *p;
    int room, i;
    ssize_t n;

    if (!option || strcmp(option, "1") || bi->bu_CBuf || ohPending ||
        ohCount || !ohid[0] || strcmp(ohid,id))
        return 0;
    if (bi->bu_Beg == bi->bu_End) {
        bi->bu_Beg = bi->bu_End = bi->bu_NLScan = 0;
        room = bi->bu_DataMax < 54 * OH_MAX ? bi->bu_DataMax : 54 * OH_MAX;
        if (room < 54) return 0;
        n = recv(bi->bu_Fd, bi->bu_Data, room, MSG_DONTWAIT);
        if (n <= 0) return 0;
        bi->bu_End = n;
    }
    if (!ohBuffered(bi)) return 0;
    p = bi->bu_Data + bi->bu_Beg;
    if (memcmp(p+39, "@peer.domain>\r\n", 15)) return 0;
    for (i=7; i<39; ++i)
        if (!((p[i]>='0' && p[i]<='9') || (p[i]>='a' && p[i]<='f')))
            return 0;
    return 1;
}

static int ohFinish(const char *, char);

static int
ohFlush(FILE *fo)
{
    char pack[OH_MAX * 46 + 1], reply[OH_MAX * 32], *part = reply;
    int codes[OH_MAX], i;
    char ack[sizeof(ohid)] = {0};
    if (ohPending)
        memcpy(ack, ohid, sizeof(ack));
    if (!ohCount) {
        if (!ohPending) return 0;
        if (ohFinish(ack, 'C')) return -1;
        ohPending = 0;
        return xfprintf(fo, "239 %s\r\n", ack) < 0 ? -1 : 0;
    }
    for (i = 0; i < ohCount; ++i)
        memcpy(pack + 46 * i, ohChecks[i], 46);
    pack[46 * ohCount] = 0;
    if (ohExchange('Q', pack, reply, sizeof(reply))) return -1;
    if (ohPending) {
        /* Only the ordered OK followed by the Q reply clears this claim. */
        ohPending = 0;
        ohid[0] = 0;
        ++ohCoupled;
    }
    for (i = 0; i < ohCount; ++i) {
        char *end = strchr(part, ',');
        if ((end != NULL) != (i + 1 < ohCount)) return -1;
        if (end) *end++ = 0;
        codes[i] = ohResult(ohChecks[i], part);
        if (!codes[i]) return -1;
        part = end;
    }
    if (ack[0] && xfprintf(fo, "239 %s\r\n", ack) < 0)
        return -1;
    for (i = 0; i < ohCount; ++i)
        if (xfprintf(fo, "%d %s\r\n", codes[i], ohChecks[i]) < 0)
            return -1;
    ohCount = 0;
    return 0; /* caller flushes the ordinary stdio stream */
}

static int
ohFinish(const char *id, char op)
{
    char reply[16];
    if (!ohid[0] || strcmp(ohid,id) || ohExchange(op, ohticket, reply, sizeof(reply)) ||
        strcmp(reply,"OK"))
        return -1;
    ohid[0] = 0;
    return 0;
}
