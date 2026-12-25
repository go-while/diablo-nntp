#include <string.h>
#include <stdio.h>
#define DIABLO_LINUX_SPAN 1
static int BenchSplice, BenchLines64;
#include "fast_lines.h"
/*
 * After a CRLF, count complete wire body lines. Leave a bare LF,
 * partial line or terminator to the normal loop.
 */
static int
WireBodySpan(const char *start, int bytes, int *lines)
{
    const char *p = start;
    const char *end = start + bytes;

#if defined(DIABLO_LINUX_SPAN) && defined(__x86_64__)
    if (BenchSplice && bytes >= 256 && __builtin_cpu_supports("avx2") &&
        __builtin_cpu_supports("popcnt"))
        p += FastLines(start, bytes, lines);
#endif
    while (p < end) {
	const char *nl = memchr(p, '\n', end - p);

	if (nl == NULL || nl == p || nl[-1] != '\r' ||
		(nl - p == 2 && *p == '.'))
	    break;
	++*lines;
	p = nl + 1;
    }
    return(p - start);
}

static unsigned x=42;
static unsigned r(void){x^=x<<13;x^=x>>17;return x^=x<<5;}
int main(void){
    if (!__builtin_cpu_supports("avx2") || !__builtin_cpu_supports("popcnt"))return 77;
    char data[4128];
    for(int trial=0;trial<100000;trial++){
        int n=(trial%4065)+32;
        char *p=data+(trial%32);
        memset(p,'a',n);
        for(int i=trial%174;i+1<n;i+=2+r()%235){p[i]='\r';p[i+1]='\n';}
        int j=r()%(n-8);
        switch (trial%6){
        case 0:memcpy(p+j,"\r\n.\r\nxxx",8);break;
        case 1:p[j]='\n';break;
        case 2:memcpy(p+j,"\r\n..\r\n",6);break;
        case 3:memcpy(p+j,"\r\n\r\n\r\n",6);break;
        case 4:memcpy(p,".\r\n",3);break;
        }
        int a=5,b=5,c=5;
        BenchSplice=0;int left=WireBodySpan(p,n,&a);
        BenchSplice=1;BenchLines64=0;int right=WireBodySpan(p,n,&b);
        BenchLines64=1;int paired=WireBodySpan(p,n,&c);
        if(left!=right||a!=b||left!=paired||a!=c){printf("scan mismatch %d %d %d %d %d\n",trial,left,right,a,b);return 1;}
    }
    /* All offsets, including LF, CR and dot at a chunk boundary. */
    for(int j=0;j<512;j++)for(int k=0;k<256;k++){
        memset(data,'a',1024);
        for(int i=14;i<1023;i+=17)memcpy(data+i,"\r\n",2);
        memcpy(data+j,"\r\n.\r\n",5);
        data[j+2]=(char)k;
        int a=5,b=5;
        BenchSplice=0;int left=WireBodySpan(data,1024,&a);
        BenchSplice=1;BenchLines64=1;int right=WireBodySpan(data,1024,&b);
        if(left!=right||a!=b)return 2;
    }
    puts("SCAN_OK randomized=100000 offsets=131072");return 0;
}
