/* Use the reader API on a disposable copy for the offline verifier test. */
#include <dreaderd/defs.h>
#include <dreaderd/overstore.h>

void loadExpireCtl(FILE *file);
int SetHashMethod(const char *option, int *method);

static void
emitPoint(artno_t number, const OverStorePoint *point)
{
    printf("R\t%lld\t%d\t%d\t%d\t%d\n", number, point->timeRcvd,
	   point->articleSize, point->lines, point->headerLen);
    if (fwrite(point->header, 1, point->headerLen, stdout) != (size_t)point->headerLen)
	exit(1);
}

int
main(int argc, char **argv)
{
    FILE *expire;
    int length;

    if (argc != 7 || SetGroupHashMethod(argv[4], &DOpts.ReaderGroupHashMethod) != 0 ||
	SetHashMethod(argv[5], &DOpts.HashMethod) != 0)
	return(1);
    MyGroupHome = argv[2];
    CurTime.tv_sec = strtoll(argv[6], NULL, 10);
    KDBActive = KPDBOpen(argv[1], O_RDWR);
    expire = fopen(argv[3], "r");
    if (KDBActive == NULL || expire == NULL)
	return(1);
    loadExpireCtl(expire);
    fclose(expire);

    for (int offset = KPDBScanFirst(KDBActive, 0, &length); offset;
	 offset = KPDBScanNext(KDBActive, offset, 0, &length)) {
	const char *record = KPDBReadRecordAt(KDBActive, offset, 0, NULL);
	int nameLen;
	const char *name = KPDBGetField(record, length, NULL, &nameLen, NULL);
	char group[MAXGNAME];
	artno_t low = strtoll(KPDBGetField(record, length, "NB", NULL, "1"), NULL, 10);
	artno_t high = strtoll(KPDBGetField(record, length, "NE", NULL, "0"), NULL, 10);
	int iter = atoi(KPDBGetField(record, length, "ITER", NULL, "0"));
	int maxArts = DEFMAXARTSINGROUP;
	artno_t first = low > high ? high : low;
	OverInfo *info;

	if (nameLen <= 0 || (size_t)nameLen >= sizeof(group))
	    return(1);
	memcpy(group, name, nameLen);
	group[nameLen] = '\0';
	if ((info = GetOverInfo(group)) != NULL) {
	    iter = info->ov_Iter;
	    maxArts = info->ov_Head->oh_MaxArts;
	    PutOverInfo(info);
	}
	if (first < high - maxArts)
	    first = high - maxArts;
	if (!high)
	    first = 1;
	printf("G\t%s\t%lld\t%lld\t%lld\t%d\n", group, low, high, first, iter);
	for (artno_t number = low > 0 ? low : 1; number <= high; ++number) {
	    OverStorePoint point;
	    if (OverStoreReadPoint(group, number, &point))
		emitPoint(number, &point);
	    if (number == high)
		break;
	}
	puts("E");
    }
    FlushOverCache();
    KPDBClose(KDBActive);
    puts("Z");
    return(fflush(stdout) != 0);
}
