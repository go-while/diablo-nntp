/* Identical boundaries to the scalar loop below. Stop the vector pass
 * before a suspect block. The scalar loop resumes after the last accepted
 * newline, including any unfinished line that crossed a vector boundary. */
#if defined(DIABLO_LINUX_SPAN) && defined(__x86_64__)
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
    unsigned long long prevCr = 0, near = 4;
    int pos, count = 0;

    for (pos = 0; pos <= bytes - 64; pos += 64) {
        __m256i a = _mm256_loadu_si256((const __m256i *)(p + pos));
        __m256i b = _mm256_loadu_si256((const __m256i *)(p + pos + 32));
        unsigned long long lf = (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(b, nl));
        unsigned long long r = (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(b, cr));
        lf = (lf << 32) | (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(a, nl));
        r = (r << 32) | (unsigned)_mm256_movemask_epi8(_mm256_cmpeq_epi8(a, cr));
        if (lf & (~((r << 1) | prevCr) | (lf << 3) | near))
            break;
        count += __builtin_popcountll(lf);
        prevCr = r >> 63;
        near = lf >> 61;
    }
    if (!count)
        return 0;
    *lines += count;
    while (pos > 0 && p[pos-1] != '\n')
        --pos;
    return pos;
}

__attribute__((target("avx2,popcnt")))
static int
FastLines(const char *p, int bytes, int *lines)
{
    const __m256i nl = _mm256_set1_epi8('\n');
    const __m256i cr = _mm256_set1_epi8('\r');
    unsigned prevCr = 0, near = 4; /* input begins just after a virtual LF */
    int pos, used = 0, count = 0;

    if (BenchLines64)
        return PairedLines(p, bytes, lines);

    for (pos = 0; pos <= bytes - 32; pos += 32) {
        __m256i v = _mm256_loadu_si256((const __m256i *)(p + pos));
        unsigned lf = _mm256_movemask_epi8(_mm256_cmpeq_epi8(v, nl));
        unsigned r = _mm256_movemask_epi8(_mm256_cmpeq_epi8(v, cr));
        /* Every LF must follow CR. A pair of LFs three bytes apart
         * might bracket a dot line, so defer it to the scalar parser. */
        if (lf & (~((r << 1) | prevCr) | (lf << 3) | near))
            break;
        if (lf) {
            count += __builtin_popcount(lf);
            used = pos + 32 - __builtin_clz(lf);
        }
        prevCr = r >> 31;
        near = lf >> 29;
    }
    *lines += count;
    return used;
}
#endif
