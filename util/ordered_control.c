/* Guest-only controls for the same client functions compiled into diablo. */
#define _GNU_SOURCE
#include <sys/socket.h>
#include <sys/time.h>
#include <unistd.h>
#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <assert.h>
#include <string.h>
typedef struct {
    char *bu_Data;
    int bu_Fd, bu_DataMax, bu_Beg, bu_End, bu_NLScan;
    void *bu_CBuf;
} Buffer;
static size_t limit;
static ssize_t fragment(int fd, void *b, size_t n) {
    return read(fd,b,n>limit ? limit:n);
}
#define read fragment
#define xfprintf fprintf
#include "oh.inc"
#undef read
static const char old[]="<0123456789abcdef0123456789abcdef@peer.domain>";
static const char next[]="<bacd456789abcdef0123456789abcdef@peer.domain>";

static void attempt(size_t chunk,const char *reply,int ok) {
    int pair[2];
    char wire[256], got[256], want[256];
    char *out=NULL;
    size_t bytes=0;
    FILE *f=open_memstream(&out,&bytes);
    assert(f && !socketpair(AF_UNIX,SOCK_STREAM,0,pair));
    limit=chunk;
    ohfd=pair[0];
    strcpy(ohid,old);
    strcpy(ohticket,"125");
    ohPending=1; ohCount=2;
    strcpy(ohChecks[0],old);
    strcpy(ohChecks[1],next);
    assert(write(pair[1],reply,strlen(reply))==(ssize_t)strlen(reply));
    assert(!shutdown(pair[1],SHUT_WR));
    int r=ohFlush(f);
    assert(!fclose(f));
    int n=snprintf(wire,sizeof(wire),"C 125\nQ %s%s\n",old,next);
    assert(recv(pair[1],got,n,MSG_WAITALL)==n && !memcmp(got,wire,n));
    if (ok) {
        snprintf(want,sizeof(want),"239 %s\r\n438 %s\r\n238 %s\r\n",old,old,next);
        assert(!r && !ohPending && !ohCount && !strcmp(out,want));
        assert(!strcmp(ohid,next) && !strcmp(ohticket,"126"));
    } else assert(r<0 && !bytes);
    free(out);
    close(pair[0]);close(pair[1]);
}
int main(void) {
    char buf[500],cmd[64];
    int pair[2];
    assert(!socketpair(AF_UNIX,SOCK_STREAM,0,pair));
    Buffer b={buf,pair[0],sizeof(buf),0,0,0,NULL};
    strcpy(ohid,old);
    assert(snprintf(cmd,sizeof cmd,"CHECK %s\r\n",next)==54);
    assert(!setenv("OH_JOIN","1",1));
    assert(!ohCanJoin(&b,old));
    assert(write(pair[1],cmd,53)==53);
    assert(!ohCanJoin(&b,old) && b.bu_End==53 && !memcmp(buf,cmd,53));
    b.bu_Beg=53;
    assert(write(pair[1],cmd,54)==54);
    assert(ohCanJoin(&b,old) && b.bu_End==54 && !memcmp(buf,cmd,54));
    assert(!ohCanJoin(&b,next));
    buf[9]='X';
    assert(!ohCanJoin(&b,old));
    buf[9]=cmd[9];
    assert(!setenv("OH_JOIN","0",1) && !ohCanJoin(&b,old));
    close(pair[0]);close(pair[1]);
    for(int k=1;k<=32;k++)attempt(k,"OK\nD,W 126\n",1);
    assert(ohCoupled==32);
    attempt(16,"",0);
    attempt(1,"O",0);
    attempt(2,"OK\n",0);
    attempt(8,"NO\nD,W 126\n",0);
    attempt(1,"OK\nD,W 126",0);
    attempt(32,"OK\nD\n",0);
    attempt(32,"OK\nD,D,D\n",0);
    puts("ORDER PASS empty partial invalid 32_splits 7_rejections");
}
