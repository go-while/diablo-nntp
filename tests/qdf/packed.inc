// Standalone measurement fixture. No Diablo or Pugleaf production code.
// A unique 64-bit token denotes an exact ID in this synthetic namespace only.
#include <algorithm>
#include <array>
#include <atomic>
#include <barrier>
#include <chrono>
#include <cmath>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <mutex>
#include <numeric>
#include <string>
#include <thread>
#include <unordered_set>
#include <vector>
#include <fcntl.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/stat.h>
#include <sys/statvfs.h>
#include <unistd.h>
#include <sqlite3.h>
using namespace std;
using U=uint64_t;
using I=uint32_t;
using Byte=unsigned char;
namespace fs=std::filesystem;
constexpr int SH=16;
constexpr U M=(1ULL<<60)-1;
constexpr int B=65536;
int days,workers;
U countIDs,per,rem;
U entries(int s,int j){return per+((U(j)*SH+s)<rem);}
string mode;
int bits;
int prefix=0;
const char *device="vda";
constexpr size_t RESERVE=1200000000;
bool sq,pack,flat,rawID,codec;
double now(){return chrono::duration<double>(chrono::steady_clock::now().time_since_epoch()).count();}
#define OK(c) do{if(!(c)){fprintf(stderr,"FAIL line=%d %s errno=%s\n",__LINE__,#c,strerror(errno));exit(2);}}while(0)
U mix(U x){
 x=(x^(x>>30))*0xbf58476d1ce4e5b9ULL;
 x=(x^(x>>27))*0x94d049bb133111ebULL;
 return x^(x>>31);
}
// A bijection on 60 bits per shard, avoiding accidental duplicates in the oracle.
U token(int s,U i){
 U x=(i+0x9e3779b97f4a7c15ULL*(s+1))&M;
 x=((x^(x>>28))*0xbf58476d1ce4e5b9ULL)&M;
 x=((x^(x>>27))*0x94d049bb133111ebULL)&M;
 return x^(x>>29);
}
U freeBytes(){struct statvfs v; OK(statvfs(".",&v)==0);return U(v.f_bavail)*v.f_frsize;}
U allocated(){
 U n=0;for(auto&p:fs::directory_iterator(".")){struct stat v;OK(stat(p.path().c_str(),&v)==0);if(S_ISREG(v.st_mode))n+=v.st_blocks*512ULL;}
 return n;
}
U fileSize(){U n=0;for(auto &p:fs::directory_iterator("."))if(p.is_regular_file())n+=p.file_size();return n;}
U metric(const char *file,string key){ifstream f(file);string x;while(f>>x){if(x==key){U n;f>>n;return n;}getline(f,x);}return 0;}
pair<U,U> disk(){
 ifstream f("/proc/diskstats");string l;
 while(getline(f,l)){
 char name[64];unsigned long r,w;
 if(sscanf(l.c_str(),"%*d %*d %63s %*u %*u %lu %*u %*u %*u %lu",name,&r,&w)==3&&!strcmp(name,device))return {r*512UL,w*512UL};
 }
 return {0,0};
}
struct Snap{
 pair<U,U> io=disk();
 U used=metric("/proc/meminfo","MemTotal:")-metric("/proc/meminfo","MemFree:");
 U cache=metric("/proc/meminfo","Cached:");
 double t=now();
 U rd=metric("/proc/self/io","read_bytes:"),wr=metric("/proc/self/io","write_bytes:");
 rusage ru{};
 Snap(){getrusage(RUSAGE_SELF,&ru);}
 static double sec(timeval a){return a.tv_sec+a.tv_usec/1e6;}
 void report(Snap &a){
 printf(" allocated_B=%lu",allocated());
 printf(" guest_read_B=%lu guest_write_B=%lu guest_nonfree_kib=%lu pagecache_kib=%lu",io.first-a.io.first,io.second-a.io.second,used,cache);
 printf(" elapsed=%.6f user=%.3f sys=%.3f rss_kib=%lu hwm_kib=%ld majflt=%ld read_B=%lu write_B=%lu files_B=%lu free_B=%lu available_kib=%lu",
 t-a.t,sec(ru.ru_utime)-sec(a.ru.ru_utime),sec(ru.ru_stime)-sec(a.ru.ru_stime),
 metric("/proc/self/status","VmRSS:"),ru.ru_maxrss,ru.ru_majflt-a.ru.ru_majflt,rd-a.rd,wr-a.wr,fileSize(),freeBytes(),metric("/proc/meminfo","MemAvailable:"));
 }
};
void writeAll(int fd,const void *v,size_t n){auto p=(const Byte*)v;while(n){ssize_t t=write(fd,p,n);OK(t>0);p+=t;n-=t;}}
void sqlok(sqlite3 *d,int rc){if(rc!=SQLITE_OK){fprintf(stderr,"sqlite rc=%d %s\n",rc,sqlite3_errmsg(d));exit(3);}}
void cmd(sqlite3*d,const char*q){sqlok(d,sqlite3_exec(d,q,nullptr,nullptr,nullptr));}
sqlite3_stmt* prep(sqlite3*d,const char*q){sqlite3_stmt*p=nullptr;sqlok(d,sqlite3_prepare_v2(d,q,-1,&p,nullptr));return p;}
sqlite3* dbopen(string path,bool create){
 sqlite3*d=nullptr;
 int flags=create?SQLITE_OPEN_READWRITE|SQLITE_OPEN_CREATE:SQLITE_OPEN_READONLY;
 sqlok(d,sqlite3_open_v2(path.c_str(),&d,flags|SQLITE_OPEN_NOMUTEX,nullptr));
 cmd(d,"PRAGMA cache_size=-512;PRAGMA mmap_size=268435456");
 if(create)cmd(d,"PRAGMA page_size=16384;PRAGMA journal_mode=WAL;PRAGMA synchronous=FULL;CREATE TABLE ids(k INTEGER PRIMARY KEY);");
 return d;
}
atomic<U> maxBuildWal{0},maxActiveWal{0};
void walBytes(const string& path,atomic<U>& dest){
 struct stat st;OK(!stat((path+"-wal").c_str(),&st));
 U size=st.st_size,old=dest.load();
 while(old<size&&!dest.compare_exchange_weak(old,size)){}
 OK(freeBytes()>RESERVE);
}
struct Bloom{
 vector<U> words;
 int k=0;
 void init(U n){if(bits){words.resize((n*bits+511)/512*8);k=max(1,int(round(bits*.69314718)));}}
 // Each filter probe group stays in one 64-byte block (alignment is allocator-dependent).
 template<bool put> bool test(U x){
 if(!k)return true;
 U hash=mix(x);U start=((hash>>32)%(words.size()/8))*8;
 I pos=I(hash),step=(I(hash>>12)|1);
 for(int j=0;j<k;j++,pos+=step){U &w=words[start+((pos>>6)&7)];U flag=1ULL<<(pos&63);
 if constexpr(put)w|=flag;else if(!(w&flag))return false;}
 return true;
 }
};
using Name=array<char,46>;
Name nameOf(int,U);
struct Segment{
 string path;
 const Byte *base=nullptr;
 U bytes=0;
 sqlite3*d=nullptr;sqlite3_stmt*find=nullptr;
 Bloom f;
 U validate(int s, const vector<U>&expected){
 // Parse sealed data independently of the lookup algorithm.
 if(sq){
 auto st=prep(d,"SELECT k FROM ids ORDER BY k");U seen=0;int result;
 while((result=sqlite3_step(st))==SQLITE_ROW){OK(seen<expected.size());OK(U(sqlite3_column_int64(st,0))==expected[seen++]);}
 OK(result==SQLITE_DONE);OK(!sqlite3_finalize(st));return seen;
 }
 const I*o=(const I*)base;
 I bins=prefix?(1U<<prefix):B;U dir=(bins+1)*4;
 OK(o[0]==0&&bytes>=dir);
 U n=0;
 for(I j=0;j<bins;j++){
 OK(o[j+1]>=o[j]);
 if(prefix){
 U width=o[j+1]-o[j];OK(width>=32&&dir+o[j+1]<=bytes);
 I extra=20-prefix,m=(width-32)*8/(33+extra);OK(width==32+(U(m)*(33+extra)+7)/8);
 auto b=base+dir+o[j];I rank=0,hi=0;
 for(I k=0;k<m+256;k++){
 I bit=k+m*extra;
 if(!(b[m*4+bit/8]&(1U<<(bit%8)))){hi++;continue;}
 OK(hi<256&&rank<m&&n<expected.size());
 I low;memcpy(&low,b+rank*4,4);
 U value=(U(j)<<(60-prefix))|(U(hi)<<(32+extra))|low;
 if(extra)value|=U((b[m*4+rank/2]>>((rank%2)*4))&15)<<32;
 OK(value==expected[n++]);rank++;
 }
 OK(rank==m&&hi==256);
 }else{
 U width=rawID?46:codec?16:pack?6:8;
 OK(dir+width*o[j+1]<=bytes);
 for(U k=o[j];k<o[j+1];k++){
 OK(k==n&&n<expected.size());U x=expected[n++];OK(x>>44==j);
 const Byte*p=base+dir+k*width;
 if(rawID)OK(!memcmp(p,nameOf(s,x).data(),46));
 else if(codec){U pair[2];memcpy(pair,p,16);OK(pair[0]==((U(s)<<60)|x)&&pair[1]==mix(pair[0]));}
 else{U v=0;memcpy(&v,p,width);if(pack)v|=U(j)<<44;OK(x==v);}
 }
 }
 }
 OK(bytes==dir+(prefix?U(o[bins]):U(o[bins])*(rawID?46:codec?16:pack?6:8)));return n;
 }
 void compact(int s,U first,U n,const string&p){
 // Per-shard keys are 60 bits. P-bit coarse directory + 8 sorted unary high
 // bits + extra nibble(s) and 32 raw low bits. No entropy discarded.
 path=p;f.init(n);
 const I bins=1U<<prefix;
 int extra=20-prefix;
 vector<I> offsets(bins+1);
 for(U i=0;i<n;i++){
 U x=token(s,first+i);offsets[(x>>(60-prefix))+1]++;f.test<true>(x);
 }
 partial_sum(offsets.begin(),offsets.end(),offsets.begin());
 vector<I> pos=offsets;
 vector<U> out(n);
 for(U i=0;i<n;i++){U x=token(s,first+i);out[pos[x>>(60-prefix)]++]=x;}
 int fd=open(p.c_str(),O_RDWR|O_CREAT|O_EXCL,0600);OK(fd>=0);
 U total=0;
 for(I j=0;j<bins;j++){
 I m=offsets[j+1]-offsets[j];
 pos[j]=total;
 total+=32+(U(m)*(33+extra)+7)/8;
 }
 OK(total<UINT32_MAX);pos[bins]=total;
 OK(!posix_fallocate(fd,0,total+pos.size()*4));
 writeAll(fd,pos.data(),pos.size()*4);
 vector<Byte> block;
 for(I j=0;j<bins;j++){
 I l=offsets[j],r=offsets[j+1],m=r-l;
 // Only the 8 high bits need ordering. Other bits ride along with each key.
 sort(out.begin()+l,out.begin()+r);
 size_t start=block.size();block.resize(start+pos[j+1]-pos[j]);
 Byte *buf=block.data()+start;
 for(I t=0;t<m;t++){
 U x=out[l+t];
 memcpy(buf+t*4,&x,4);
 if(extra==4)buf[4*m+t/2]|=((x>>32)&15)<<((t%2)*4);
 I index=m*extra+t+((x>>(32+extra))&255);
 buf[4*m+index/8]|=1U<<(index%8);
 }
 if(block.size()>1048576||j+1==bins){writeAll(fd,block.data(),block.size());block.clear();}
 }
 OK(fdatasync(fd)==0);bytes=fs::file_size(p);
 base=(const Byte*)mmap(nullptr,bytes,PROT_READ,MAP_SHARED,fd,0);OK(base!=MAP_FAILED);
 OK(madvise((void*)base,bytes,MADV_RANDOM)==0);
 close(fd);OK(validate(s,out)==n);
 }
 bool compactHas(U x){
 const I *o=(const I*)base;
 I j=x>>(60-prefix),m=(U(o[j+1]-o[j]-32)*8)/(33+20-prefix);
 const Byte*buf=base+((1UL<<prefix)+1)*4+o[j];
 I extra=20-prefix;
 for(I t=0;t<m;t++){
 I low;memcpy(&low,buf+4*t,4);if(low!=I(x))continue;
 if(extra&&((buf[4*m+t/2]>>((t%2)*4))&15)!=((x>>32)&15))continue;
 I rank=0;
 for(I bit=0;bit<m+256;bit++){
 I offset=m*extra+bit;
 if(buf[4*m+offset/8]&(1U<<(offset%8))){
 if(rank==t){if(bit-t==((x>>(32+extra))&255))return true;break;}
 rank++;}
 }
 }
 return false;
 }
 void create(int s,U first,U n,const string &p){
 if(prefix){compact(s,first,n,p);return;}
 path=p;vector<U> keys(n);f.init(n);
 for(U i=0;i<n;i++){keys[i]=token(s,first+i);f.test<true>(keys[i]);}
 // Counting partition on 16 prefix bits. In-file directory also supports exact compact suffixes.
 vector<I> offsets(B+1);
 for(U x:keys)offsets[(x>>44)+1]++;
 partial_sum(offsets.begin(),offsets.end(),offsets.begin());
 vector<I> cursor=offsets;
 vector<U> out(n);
 for(U x:keys)out[cursor[x>>44]++]=x;
 vector<U>().swap(keys);
 if(sq||flat)for(int j=0;j<B;j++)sort(out.begin()+offsets[j],out.begin()+offsets[j+1]);
 OK(!fs::exists(p));
 if(sq){
 auto db=dbopen(p,true);cmd(db,"BEGIN");
 auto st=prep(db,"INSERT INTO ids VALUES(?)");
 for(U x:out){OK(sqlite3_bind_int64(st,1,x)==SQLITE_OK);OK(sqlite3_step(st)==SQLITE_DONE);OK(sqlite3_reset(st)==SQLITE_OK);}
 sqlite3_finalize(st);cmd(db,"COMMIT");walBytes(p,maxBuildWal);cmd(db,"PRAGMA wal_checkpoint(TRUNCATE);PRAGMA journal_mode=DELETE");
 OK(sqlite3_close(db)==SQLITE_OK);bytes=fs::file_size(p);
 d=dbopen(p,false);find=prep(d,"SELECT 1 FROM ids WHERE k=?");
 }else{
 int fd=open(p.c_str(),O_RDWR|O_CREAT|O_EXCL,0600);OK(fd>=0);
 OK(!posix_fallocate(fd,0,offsets.size()*4+n*(rawID?46:codec?16:pack?6:8)));
 writeAll(fd,offsets.data(),offsets.size()*4);
 if(codec){
 // Reversible 32-hex-digit label + one shared domain. Store both halves explicitly.
 vector<array<U,2>> tmp(n);
 for(U j=0;j<n;j++){U k=(U(s)<<60)|out[j];tmp[j]={k,mix(k)};}
 writeAll(fd,tmp.data(),tmp.size()*16);
 }else if(rawID){
 vector<Name> tmp(n);
 for(U j=0;j<n;j++)tmp[j]=nameOf(s,out[j]);
 writeAll(fd,tmp.data(),tmp.size()*sizeof(Name));
 }else if(pack){
 vector<Byte> tmp(n*6);
 for(U j=0;j<n;j++){U v=out[j]&((1ULL<<44)-1);memcpy(tmp.data()+j*6,&v,6);}
 writeAll(fd,tmp.data(),tmp.size());
 }else writeAll(fd,out.data(),n*8);
 OK(!fdatasync(fd));bytes=fs::file_size(p);
 base=(const Byte*)mmap(nullptr,bytes,PROT_READ,MAP_SHARED,fd,0);OK(base!=MAP_FAILED);close(fd);
 }
 OK(validate(s,out)==n);
 }
 bool has(U x,const Name&z){
 if(prefix)return compactHas(x);
 if(sq){OK(sqlite3_bind_int64(find,1,x)==SQLITE_OK);int rc=sqlite3_step(find);OK(rc==SQLITE_ROW||rc==SQLITE_DONE);OK(sqlite3_reset(find)==SQLITE_OK);return rc==SQLITE_ROW;}
 auto o=(const I*)base;I j=x>>44,l=o[j],r=o[j+1];const Byte*data=base+4*(B+1);
 if(codec){for(;l<r;l++){U a;memcpy(&a,data+16ULL*l,8);if((a&M)==x){
 U y;memcpy(&y,data+16ULL*l+8,8);
 if(y==mix(a)&&nameOf(a>>60,x)==z)return true;
 }}}
 else if(rawID){for(;l<r;l++)if(memcmp(data+46ULL*l,z.data(),46)==0)return true;}
 else if(pack){U v=x&((1ULL<<44)-1);for(;l<r;l++){U a=0;memcpy(&a,data+6ULL*l,6);if(a==v)return true;}}
 else if(flat){while(l<r){I m=(l+r)/2;U a;memcpy(&a,data+8ULL*m,8);if(x==a)return true;if(x<a)r=m;else l=m+1;}}
 else for(;l<r;l++){U a;memcpy(&a,data+8ULL*l,8);if(x==a)return true;}
 return false;
 }
 void retire(){
 if(sq){OK(!sqlite3_finalize(find));OK(!sqlite3_close(d));d=nullptr;find=nullptr;}
 else {OK(!munmap((void*)base,bytes));base=nullptr;}
 OK(unlink(path.c_str())==0);vector<U>().swap(f.words);
 }
};


Name nameOf(int s,U x){
 static const char hex[]="0123456789abcdef";
 Name z{};z[0]='<';U key=(U(s)<<60)|x; U r=mix(key);
 for(int j=0;j<16;j++){z[16-j]=hex[key&15];key>>=4;z[32-j]=hex[r&15];r>>=4;}
 memcpy(&z[33],"@peer.domain>",13);return z;
}
struct Record{U x;Name id;} __attribute__((packed));
static_assert(sizeof(Record)==54);
struct Active{
 int fd=-1;sqlite3*d=nullptr;sqlite3_stmt*st=nullptr;
 vector<Record> buf;U rows=0;string file;
 void start(int s){
 file="active"+to_string(s);
 if(sq){sqlok(d,sqlite3_open_v2(file.c_str(),&d,SQLITE_OPEN_READWRITE|SQLITE_OPEN_CREATE|SQLITE_OPEN_NOMUTEX,nullptr));
 cmd(d,"PRAGMA page_size=4096;PRAGMA journal_mode=WAL;PRAGMA synchronous=FULL;PRAGMA cache_size=-2048;CREATE TABLE ids(k INTEGER PRIMARY KEY,id BLOB NOT NULL);BEGIN;");
 st=prep(d,"INSERT INTO ids VALUES(?,?)");
 }else{fd=open(file.c_str(),O_RDWR|O_CREAT|O_EXCL,0600);OK(fd>=0);buf.reserve(4096);}
 }
 void flush(){
 if(sq){cmd(d,"COMMIT;BEGIN;");walBytes(file,maxActiveWal);}
 else if(!buf.empty()){writeAll(fd,buf.data(),buf.size()*sizeof(Record));buf.clear();OK(fdatasync(fd)==0);OK(freeBytes()>RESERVE);}
 }
 void add(U x,const Name&z){
 if(sq){OK(!sqlite3_bind_int64(st,1,x));OK(!sqlite3_bind_blob(st,2,z.data(),z.size(),SQLITE_TRANSIENT));OK(sqlite3_step(st)==SQLITE_DONE);OK(!sqlite3_reset(st));}
 else buf.push_back({x,z});
 if(++rows%4096==0)flush();
 }
 void drain(){flush();if(sq)cmd(d,"COMMIT;PRAGMA wal_checkpoint(TRUNCATE);BEGIN");}
 template<typename F> void check(int s,F contains){
 U seen=0;
 auto verify=[&](U x,const char*p){OK(contains(x)&&!memcmp(p,nameOf(s,x).data(),46));seen++;};
 if(sq){
 OK(!sqlite3_finalize(st));cmd(d,"COMMIT;PRAGMA wal_checkpoint(TRUNCATE);PRAGMA journal_mode=DELETE");OK(!sqlite3_close(d));d=dbopen(file,false);
 auto q=prep(d,"SELECT k,id FROM ids");int r;while((r=sqlite3_step(q))==SQLITE_ROW){
 OK(sqlite3_column_bytes(q,1)==46);verify(sqlite3_column_int64(q,0),(const char*)sqlite3_column_blob(q,1));}
 OK(r==SQLITE_DONE);sqlite3_finalize(q);OK(!sqlite3_close(d));
 }else{
 close(fd);fd=open(file.c_str(),O_RDONLY);OK(fd>=0);
 size_t n=fs::file_size(file);OK(n==rows*sizeof(Record));
 if(n){auto a=(const Record*)mmap(nullptr,n,PROT_READ,MAP_SHARED,fd,0);OK(a!=MAP_FAILED);
 for(U i=0;i<rows;i++)verify(a[i].x,a[i].id.data());
 munmap((void*)a,n);}close(fd);
 }
 OK(seen==rows);// Retain active files until runner cleanup.
 }
};
struct Counters{U calls=0,hot=0,checks=0,probes=0,miss=0,adds=0;};
// Exact open addressing for the active generation only. Zero is free,
// x+1 fits in 61 bits. A consumed entry in the private verification
// copy stays occupied, so it cannot hide a colliding key.
class LiveKeys {
    static constexpr U consumed=U(1)<<63;
    vector<U> cells;
    size_t entries=0;
    size_t locate(U x) const {
        OK(x<=M && !cells.empty());
        const size_t mask=cells.size()-1;
        size_t i=mix(x)&mask;
        while(cells[i] && (cells[i]&~consumed)!=x+1)
            i=(i+1)&mask;
        return i;
    }
public:
    size_t size() const { return entries; }
    bool empty() const { return !entries; }
    void clear(){ cells.clear(); entries=0; }
    void reserve(size_t n) {
        size_t cap=16;
        while(cap-cap/4<n)cap*=2;
        if(cap<=cells.size())return;
        vector<U> old(cap);
        old.swap(cells);
        for(U v:old)if(v){
            OK(!(v&consumed));
            cells[locate(v-1)]=v;
        }
    }
    bool count(U x) const {return entries && cells[locate(x)]==x+1;}
    bool insert(U x){
        if(entries>=cells.size()-cells.size()/4)reserve(entries+1);
        auto &v=cells[locate(x)];
        if(v)return false;
        v=x+1; ++entries;return true;
    }
    // Erasure is exclusively for the frozen check copy. Never insert into it.
    size_t erase(U x){
        if(!entries || x>M)return 0;
        auto &v=cells[locate(x)];
        if(v!=x+1)return 0;
        v|=consumed; --entries;return 1;
    }
};
struct Shard{
 mutex mu;vector<Segment> segs;vector<U> first;
 unordered_set<U> recent;
 LiveKeys added;
 Active log;Counters c;
};
Shard sh[SH];
U hotN;
// Test collision in the candidate directory without relying on equality of short tags.

string segname(int s,int j){return "day"+to_string(j)+"-"+to_string(s);}
template<typename Fn>void parallel(int threads,int n,Fn fn){
 vector<thread> v;atomic<int> next{0};
 for(int t=0;t<threads;t++)v.emplace_back([&]{for(;;){int i=next.fetch_add(1);if(i>=n)break;fn(i);}});
 for(auto &w:v)w.join();
}
void prefill(){
 Snap a;
 for(int s=0;s<SH;s++){auto &p=sh[s];p.segs.resize(days);p.first.resize(days);p.recent.reserve(hotN);
 for(U i=0;i<hotN;i++)p.recent.insert(token(s,i));}
 for(int j=0;j<days;j++){
 parallel(min(workers,j>=8?3:4),SH,[&](int s){
 auto &p=sh[s];p.first[j]=(per+!!rem)*j;p.segs[j].create(s,p.first[j],entries(s,j),segname(s,j));
 for(U i=0;i<per;i+=max<U>(1,per/64)){U x=token(s,p.first[j]+i);OK(p.segs[j].f.test<false>(x)&&p.segs[j].has(x,nameOf(s,x)));}
 });
 OK(freeBytes()>1200000000);
 printf("BUILT day=%d seconds=%.3f size=%lu\n",j,now()-a.t,fileSize());
 }
 for(int s=0;s<SH;s++){
 auto &g=sh[s].segs[0];U a=token(s,0),b=a^1;
 OK(g.has(a,nameOf(s,a)));
 // Change the key within the same bucket, compare against an independent exact reference.
 bool expected=false;for(U i=0;i<entries(s,0);i++)if(token(s,i)==b){expected=true;break;}
 OK(g.has(b,nameOf(s,b))==expected);
 if(rawID||codec){Name z=nameOf(s,a);z[27]^=1;OK(!g.has(a,z));}
 }
 printf("COLLISION bucket_controls=16 full_name_controls=%d errors=0\n",(rawID||codec)?16:0);
 printf("BUILD_WAL max_one_B=%lu\n",maxBuildWal.load());
 Snap b;printf("SEALED_VERIFIED rows=%lu remainder=%lu\n",countIDs,rem);printf("PREFILL mode=%s ids=%lu generations=%d bits=%d",mode.c_str(),countIDs,days,bits);b.report(a);puts("");
}
void startActive(){for(int s=0;s<SH;s++){auto&p=sh[s];lock_guard lock(p.mu);p.added.clear();p.log=Active();p.log.start(s);p.c={};}}
void drain(){parallel(workers,SH,[](int s){sh[s].log.drain();});}
void verify(){
    array<U,SH> rows{};
    // Each index is claimed once. Keep the live set intact and give
    // each worker its own exact copy to erase from during readback.
    parallel(workers,SH,[&](int s){
        auto &p=sh[s];
        lock_guard lock(p.mu);
        OK(p.added.size()==p.log.rows);
        auto remaining=p.added;
        p.log.check(s,[&](U x){return remaining.erase(x)==1;});
        OK(remaining.empty());
        rows[s]=p.log.rows;
    });
    // parallel joins every worker before reducing or publishing success.
    U n=accumulate(rows.begin(),rows.end(),U{0});
    printf("READBACK records=%lu bad=0\n",n);
}
