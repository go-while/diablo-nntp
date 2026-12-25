#include <algorithm>
#include <cassert>
#include <cstdio>
#include <cerrno>
#include <cstring>
#include <string>
#include <unistd.h>
#include <sys/socket.h>
using namespace std;
constexpr size_t limitQ=8;
#define OK assert
#include "frames.inc"
int main(){
    for(size_t n=1;n<=8;n++){
        string q="Q "+string(46*n,'a')+"\n";
        string a="C 12\n";
        for(size_t k=0;k<=q.size();++k){
            int f[2]; assert(!socketpair(AF_UNIX,SOCK_STREAM,0,f));
            Frames b;
            string initial=a+q.substr(0,k);
            memcpy(b.data,initial.data(),initial.size());b.end=initial.size();
            size_t len=0;char line[Frames::maxLine+1];
            assert(b.next(f[0],line,len)&&string(line,len)==a);
            assert(b.completeQuery()==(k==q.size()));
            string rest=q.substr(k)+a;
            assert(write(f[1],rest.data(),rest.size())==ssize_t(rest.size()));
            close(f[1]);
            assert(b.next(f[0],line,len)&&string(line,len)==q);
            assert(!b.completeQuery());
            assert(b.next(f[0],line,len)&&string(line,len)==a);
            assert(!b.next(f[0],line,len));close(f[0]);
        }
    }
    puts("FRAMES_OK widths=1..8 every_split");
}
