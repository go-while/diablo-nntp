/* Read a closed native overview snapshot for doverstore.py. */
#include <dreaderd/defs.h>

/* The parser is shared with LoadExpireCtl(); we supply a snapshot file. */
void loadExpireCtl(FILE *file);
int SetHashMethod(const char *option, int *method);

typedef struct {
    int fd;
    artno_t base;
#ifdef USE_ZLIB
    unsigned char *inflated;
    size_t size;
#endif
} DataFile;

static void
sourceError(const char *path, const char *what)
{
    fprintf(stderr, "%s: %s\n", path, what);
    exit(1);
}

static int
openFile(int directory, const char *path, struct stat *st)
{
    int fd = openat(directory, path, O_RDONLY | O_NONBLOCK);

    if (fd < 0) {
	if (errno == ENOENT)
	    return(-1);
	sourceError(path, strerror(errno));
    }
    if (fstat(fd, st) < 0)
	sourceError(path, strerror(errno));
    if (!S_ISREG(st->st_mode))
	sourceError(path, "expected a regular file");
    return(fd);
}

static artno_t
parseNumber(const char *field, size_t len, const char *name)
{
    char buf[32];
    char *end;
    artno_t number;

    if (len == 0 || len >= sizeof(buf))
	sourceError(name, "invalid number");
    memcpy(buf, field, len);
    buf[len] = '\0';
    errno = 0;
    number = strtoll(buf, &end, 10);
    if (errno || end != buf + len || number < 0)
	sourceError(name, "invalid number");
    return(number);
}

static artno_t
activeNumber(const char *record, int length, const char *field, const char *fallback)
{
    int size;
    const char *value = KPDBGetField(record, length, field, &size, fallback);

    return(parseNumber(value, size, field));
}

static void
closeData(DataFile *data)
{
#ifdef USE_ZLIB
    free(data->inflated);
    data->inflated = NULL;
    data->size = 0;
#endif
    if (data->fd >= 0) {
	close(data->fd);
	data->fd = -1;
    }
}

#ifdef USE_ZLIB
static void
inflateData(DataFile *data, int fd, off_t length, const char *path)
{
    unsigned char header[3];
    unsigned char trailer[4];
    unsigned char extra;
    gzFile gz;
    int valid;

    if (length < 18 || pread(fd, header, sizeof(header), 0) != sizeof(header) ||
	header[0] != 0x1f || header[1] != 0x8b || header[2] != Z_DEFLATED ||
	pread(fd, trailer, sizeof(trailer), length - sizeof(trailer)) != sizeof(trailer))
	sourceError(path, "invalid gzip overview data");
    data->size = (uint32_t)trailer[0] | (uint32_t)trailer[1] << 8 |
		 (uint32_t)trailer[2] << 16 | (uint32_t)trailer[3] << 24;
    if (data->size < 256 || data->size > 64 * 1024 * 1024)
	sourceError(path, "gzip overview data outside native size limits");
    data->inflated = malloc(data->size);
    if (data->inflated == NULL)
	sourceError(path, "out of memory");
    gz = gzdopen(fd, "rb");
    if (gz == NULL)
	sourceError(path, "unable to open gzip overview data");
    valid = gzread(gz, data->inflated, data->size) == (int)data->size &&
	    gzread(gz, &extra, 1) == 0;
    if (gzclose(gz) != Z_OK || !valid)
	sourceError(path, "corrupt gzip overview data");
}
#endif

static void
openData(DataFile *data, int directory, const char *group, int iteration,
	 artno_t base, GroupHashType *layout)
{
    const char *name = GFName(group, GRPFTYPE_DATA, base, 1, iteration, layout);
    struct stat st;
    char path[PATH_MAX + 3];
    int fd;

    closeData(data);
    data->base = base;
    data->fd = openFile(directory, name, &st);
    if (data->fd >= 0)
	return;
    snprintf(path, sizeof(path), "%s.gz", name);
    fd = openFile(directory, path, &st);
    if (fd < 0)
	return;
#ifdef USE_ZLIB
    inflateData(data, fd, st.st_size, path);
#else
    close(fd);
    sourceError(path, "build with zlib to read compressed overview data");
#endif
}

static ssize_t
readData(DataFile *data, void *buf, size_t length, off_t offset)
{
    size_t total = 0;

#ifdef USE_ZLIB
    if (data->inflated != NULL) {
	if ((uintmax_t)offset >= data->size)
	    return(0);
	if (length > data->size - offset)
	    length = data->size - offset;
	memcpy(buf, data->inflated + offset, length);
	return(length);
    }
#endif
    while (total < length) {
	ssize_t n = pread(data->fd, (char *)buf + total, length - total, offset + total);

	if (n == 0)
	    break;
	if (n < 0) {
	    if (errno == EINTR)
		continue;
	    return(-1);
	}
	total += n;
    }
    return(total);
}

/* Use the guard-byte and metadata rules of the default GetOverRecord path. */
static void
exportRow(DataFile *data, const char *group, artno_t number, const OverArt *row,
	  unsigned char *buf)
{
    int prefix = row->oa_SeekPos != 0;
    size_t size = row->oa_Bytes + 1 + prefix;
    unsigned char *header = buf + prefix;
    ssize_t got = readData(data, buf, size, (off_t)row->oa_SeekPos - prefix);

    if (got < 0)
	sourceError(group, "unable to read overview data");
    if ((size_t)got != size || *header == 0 || (prefix && buf[0] != 0) ||
	header[row->oa_Bytes] != 0)
	return;
    printf("R\t%lld\t%d\t%d\t%lld\t%d\n", number, row->oa_TimeRcvd,
	   row->oa_ArtSize, (long long)row->oa_Lines - 1, row->oa_Bytes);
    if (fwrite(header, 1, row->oa_Bytes, stdout) != (size_t)row->oa_Bytes)
	sourceError("stdout", "unable to write overview data");
}

static void
exportGroup(int directory, GroupHashType *layout, const char *group,
	    artno_t low, artno_t high, int iter, artno_t asOf, unsigned char *buf)
{
    struct stat st;
    int limit;
    int maxArts = DEFMAXARTSINGROUP;
    int entries = OD_HARTS;
    artno_t first = low > high ? high : low;
    const char *map = NULL;
    size_t slots = 0;
    OverExpire expire;
    OverHead head;
    DataFile data = {.fd = -1, .base = -1};

    GetOverExpire(group, &expire);
    double seconds = expire.oe_LimitDays * 86400;
    if (!(seconds >= INT_MIN && seconds <= INT_MAX))
	sourceError(group, "invalid overview age limit");
    limit = (int)seconds;

    for (;;) {
	const char *path = GFName(group, GRPFTYPE_OVER, 0, 1, iter, layout);
	int fd = openFile(directory, path, &st);
	if (fd < 0)
	    break;
	if (st.st_size < (off_t)sizeof(head) ||
	    (uintmax_t)st.st_size > SIZE_MAX ||
	    pread(fd, &head, sizeof(head), 0) != sizeof(head))
	    sourceError(group, "incomplete native overview index");
	if (head.oh_ByteOrder != OH_BYTEORDER || head.oh_Version < 0 ||
	    head.oh_Version > OH_VERSION || head.oh_HeadSize < 16 ||
	    head.oh_HeadSize > st.st_size || head.oh_MaxArts < 0)
	    sourceError(group, "unsupported native overview header");
	if (head.oh_Version > 1 && strncmp(group, head.oh_Gname, sizeof(head.oh_Gname)) != 0) {
	    close(fd);
	    if (iter == INT_MAX || layout->gh_type == HASHGRP_HIER)
		sourceError(group, "overview group name mismatch");
	    ++iter;
	    continue;
	}
	slots = (st.st_size - head.oh_HeadSize) / sizeof(OverArt);
	if (!slots)
	    sourceError(group, "native overview index has no slots");
	map = mmap(NULL, st.st_size, PROT_READ, MAP_PRIVATE, fd, 0);
	close(fd);
	if (map == MAP_FAILED)
	    sourceError(group, "unable to map native overview index");
	maxArts = head.oh_MaxArts;
	if (head.oh_Version >= 3 && head.oh_DataEntries > 0 &&
	    (head.oh_DataEntries & (head.oh_DataEntries - 1)) == 0)
	    entries = head.oh_DataEntries;
	break;
    }
    if (first < high - maxArts)
	first = high - maxArts;
    if (high == 0)
	first = 1;
    printf("G\t%s\t%lld\t%lld\t%lld\t%d\n", group, low, high, first, iter);

    if (map != NULL) {
	for (uint64_t n = low > 0 ? low : 1; n <= (uint64_t)high; ++n) {
	    artno_t number = n;
	    artno_t base;
	    OverArt row;

	    memcpy(&row, map + head.oh_HeadSize + (n % slots) * sizeof(row), sizeof(row));
	    if (!OA_ARTNOEQ(number, row.oa_ArtNo) || row.oa_Bytes <= 0 ||
		row.oa_Bytes > OVER_HMAPSIZE / 2 || row.oa_SeekPos < 0 ||
		(limit > 0 && (int)((uint64_t)asOf - (uint64_t)row.oa_TimeRcvd) > limit))
		continue;
	    base = number & ~((artno_t)entries - 1);
	    if (data.base != base)
		openData(&data, directory, group, iter, base, layout);
	    if (data.fd >= 0
#ifdef USE_ZLIB
		|| data.inflated != NULL
#endif
	    )
		exportRow(&data, group, number, &row, buf);
	}
	closeData(&data);
	munmap((void *)map, st.st_size);
    }
    puts("E");
}

int
main(int argc, char **argv)
{
    GroupHashType layout = {0};
    char *record = NULL;
    size_t capacity = 0;
    ssize_t length;
    int root, fd;
    struct stat st;
    FILE *active, *expire;
    unsigned char *buf;
    artno_t asOf;

    if (argc != 7 || SetGroupHashMethod(argv[4], &layout) != 0 ||
	SetHashMethod(argv[5], &DOpts.HashMethod) != 0) {
	fprintf(stderr, "usage: %s ACTIVE GROUP_ROOT EXPIRE_CTL LAYOUT HASH AS_OF\n", argv[0]);
	return(1);
    }
    asOf = parseNumber(argv[6], strlen(argv[6]), "as-of time");
    fd = openFile(AT_FDCWD, argv[1], &st);
    if (fd < 0 || (active = fdopen(fd, "r")) == NULL)
	sourceError(argv[1], "unable to open native active file");
    if (getline(&record, &capacity, active) < 0 || strncmp(record, "$V00.00 ", 8) != 0)
	sourceError(argv[1], "invalid native active header");
    root = open(argv[2], O_RDONLY | O_DIRECTORY);
    if (root < 0)
	sourceError(argv[2], strerror(errno));
    fd = openFile(AT_FDCWD, argv[3], &st);
    if (fd < 0 || (expire = fdopen(fd, "r")) == NULL)
	sourceError(argv[3], "unable to open native expiry rules");
    loadExpireCtl(expire);
    if (ferror(expire))
	sourceError(argv[3], "unable to read native expiry rules");
    fclose(expire);
    buf = malloc(OVER_HMAPSIZE / 2 + 2);
    if (buf == NULL)
	sourceError(argv[2], "out of memory");

    while ((length = getline(&record, &capacity, active)) >= 0) {
	char group[MAXGNAME];
	int size;
	const char *name;
	artno_t iteration;

	if (record[0] != '+')
	    continue;
	if (length > INT_MAX || record[length - 1] != '\n')
	    sourceError(argv[1], "incomplete native active record");
	name = KPDBGetField(record, length, NULL, &size, NULL);
	if ((size_t)size >= sizeof(group) || memchr(name, 0, size) != NULL)
	    sourceError(argv[1], "invalid group name");
	memcpy(group, name, size);
	group[size] = '\0';
	if (ValidGroupName(group) < 0)
	    sourceError(group, "invalid group name");
	iteration = activeNumber(record, length, "ITER", "0");
	if (iteration > INT_MAX)
	    sourceError(group, "invalid overview iteration");
	exportGroup(root, &layout, group, activeNumber(record, length, "NB", "1"),
		    activeNumber(record, length, "NE", "0"), iteration, asOf, buf);
    }
    if (ferror(active))
	sourceError(argv[1], "unable to read native active file");
    puts("Z");
    if (fflush(stdout) != 0)
	sourceError("stdout", "unable to finish overview export");
    free(buf);
    free(record);
    fclose(active);
    close(root);
    return(0);
}
