#include "packed.inc"
#include <sys/socket.h>
#include <sys/un.h>
#include <charconv>
#include <unordered_map>
#include <csignal>

// Fixture only. Validate the complete name before using its reversible packed key.
constexpr U agedBase=1ULL<<42;
struct Owner {
    unordered_set<U> pending;
    vector<Segment> aged;
    int firstLive=0;
    Bloom edges; // Negative shortcut only. Confirm all hits in still-live segments.
} owners[SH];
struct Claim { int s; U x; };
atomic<U> serial{}, wins{}, dupes{}, busy{}, inflight{}, aborted{};
atomic<bool> timed{}, done{};
constexpr size_t limitQ=8;
#include "frames.inc"
bool coalesce;
atomic<U> pairedWrites{};
atomic<U> widths[limitQ+1]{};
U total, slice, rounds, population, period, startNs, retired, minLive, completed;
bool smoke;
U stamp() {return chrono::duration_cast<chrono::nanoseconds>(chrono::steady_clock::now().time_since_epoch()).count();}
U keyOf(const Name& z) {
    U key;
    auto r=from_chars(z.data()+1,z.data()+17,key,16);
    OK(r.ec==errc() && r.ptr==z.data()+17 && nameOf(key>>60,key&M)==z);
    return key;
}
bool contains(int s,U x,const Name&z) {
    auto &p=sh[s];auto &o=owners[s];
    if(p.added.count(x)||p.recent.count(x))return true;
    for(auto &g:p.segs)if(g.f.test<false>(x)&&g.has(x,z))return true;
    if(!o.edges.test<false>(x))return false;
    for(size_t j=o.firstLive;j<o.aged.size();j++) {
        auto &g=o.aged[j];if(g.f.test<false>(x)&&g.has(x,z))return true;
    }
    return false;
}
struct Session {
    unordered_map<U,Claim> tickets;
    string reserve(const Name&z) {
        U key=keyOf(z),x=key&M; int s=key>>60;
        auto &p=sh[s];auto &q=owners[s].pending;
        lock_guard lock(p.mu);
        if(q.count(x)){busy++;return "P";}
        if(contains(s,x,z)){dupes++;return "D";}
        OK(tickets.size()<64 && q.insert(x).second);
        U n=++serial;
        tickets.emplace(n,Claim{s,x});inflight++;
        return "W "+to_string(n);
    }
    void finish(U n,bool commit) {
        auto it=tickets.find(n);OK(it!=tickets.end());
        auto [s,x]=it->second;
        auto &p=sh[s];lock_guard lock(p.mu);
        OK(owners[s].pending.erase(x)==1);
        if(commit){
            OK(p.added.insert(x));
            if(timed)p.log.add(x,nameOf(s,x));
            wins++;
        }else aborted++;
        tickets.erase(it); inflight--;
    }
};
void expire(U k){
    // Both leading lanes reached the 95% point. Other lanes continue to run.
    U need=(k+1)*slice;
    U deadline=stamp()+60000000000ULL;
    while(wins.load()<need){OK(stamp()<deadline);usleep(1000);}
    U before=wins.load(),removed=0;
    for(int s=0;s<SH;s++){
        auto &p=sh[s];auto &o=owners[s];auto &g=o.aged.at(k);
        U x=token(s,agedBase+k*slice/SH);
        {
            lock_guard lock(p.mu);
            OK(U(o.firstLive)==k && contains(s,x,nameOf(s,x)));
            o.firstLive++;
            OK(!contains(s,x,nameOf(s,x)));
        }
        // All prior readers held the same lock. No later reader visits g.
        removed+=g.bytes;g.retire();OK(!fs::exists(g.path));
    }
    retired+=slice; minLive=min(minLive,population+before-retired);
    printf("EXPIRE round=%lu elapsed_ns=%lu retired=%lu unlinked_B=%lu wins_before=%lu wins_after=%lu live_floor=%lu free_B=%lu\n",
           k+1,stamp()-startNs,slice,removed,before,wins.load(),minLive,freeBytes());
}
string stages[2];
U phase;
void checkpoint() noexcept {
    OK(stages[0]==stages[1]);
    if(phase==0) {OK(stages[0]=="K");}
    else if(phase==1){
        OK(stages[0]=="J" && busy==1 && inflight==1 && wins==0 && dupes==0);
        puts("RACE reserved=1 pending=1");
    }else if(phase==2){
        OK(stages[0]=="S" && wins==800 && inflight==0 && busy==1 && aborted==0 && dupes==0);
        startActive(); wins=0;busy=0;timed=true;startNs=stamp();
        printf("START ns=%lu\n",startNs);
        // Both drivers are still at the start barrier. Charge the allocation
        // to the common clock. This is a capacity hint, never a shard limit.
        U hint=(2*total*rounds+SH-1)/SH;
        for(auto &p:sh){
            lock_guard lock(p.mu);
            p.added.reserve(hint);
        }
        printf("ACTIVE_RESERVE per_shard=%lu elapsed_ns=%lu\n",hint,stamp()-startNs);
    }else{
        U k=(phase-3)/2;
        OK(k<rounds);
        if(phase%2){OK(stages[0]=="E");expire(k);}
        else{
            U n=2*total*(k+1);
            OK(stages[0]=="B" && wins==n && dupes==4*n && !inflight && !busy && !aborted);
            // Both controllers arrive only after final source and sink replies.
            // No pacing. Only this monotonic clock decides when to stop.
            U elapsed=stamp()-startNs;
            completed=k+1;
            bool stop=elapsed>=period && (!smoke || completed>=3);
            printf("WINDOW round=%lu elapsed_ns=%lu offers=%lu wins=%lu dupes=%lu\n",completed,elapsed,5*n,n,4*n);
            OK(retired==slice*completed && minLive>=population);
            OK(stop || completed<rounds);
            if(stop){
                for(int s=0;s<SH;s++){lock_guard lock(sh[s].mu);OK(owners[s].pending.empty());}
                U calls=0, items=0;
                for(size_t w=1;w<=limitQ;w++){
                    U count=widths[w].load();
                    calls+=count;items+=count*w;
                }
                OK(items==5*n);
                printf("BURST calls=%lu items=%lu single=%lu multi=%lu widths=",calls,items,widths[1].load(),calls-widths[1].load());
                for(size_t w=1;w<=limitQ;w++)printf("%s%lu",w==1?"":",",widths[w].load());
                puts("");
                printf("RESPONSES coalesce=%d paired=%lu\n",int(coalesce),pairedWrites.load());
                drain();U synced=stamp();verify();U end=stamp();
                OK(end-startNs>=period);
                printf("HISTORY_OK initial=%lu offers=%lu commits=%lu dupes=%lu pending=0 aborted=0 retired=%lu live=%lu start_ns=%lu synced_ns=%lu end_ns=%lu elapsed_ns=%lu\n",
                       population,5*n,n,4*n,retired,population+n-retired,startNs,synced,end,end-startNs);
                done=true;
            }
        }
    }
    phase++;
}
barrier rendezvous(2,checkpoint);
atomic<bool> joined[2];
void client(int fd) {
    Session st;
    Frames frames;size_t len=0;bool oweCommit=false;
    int ctl=-1;
    char line[2+46*limitQ+2];
    while(frames.next(fd,line,len)){
        OK(len>=3 && line[len-1]=='\n' && line[1]==' ' && !done);
        line[len-1]=0;
        string out="OK";
        if(line[0]=='Q'){
            // Each full name gets the ordinary owner-serialized operation.
            // Repeated names are deliberately submitted again in wire order.
            OK(ctl<0 && len>=49 && (len-3)%46==0);
            size_t width=(len-3)/46;
            OK(width<=limitQ);
            if(timed)widths[width].fetch_add(1,memory_order_relaxed);
            if(oweCommit){
                out="OK\n";
                if(timed)pairedWrites.fetch_add(1,memory_order_relaxed);
                oweCommit=false;
            }else out.clear();
            for(size_t i=0;i<width;i++){
                Name z;memcpy(z.data(),line+2+46*i,46);
                if(i)out+=',';
                out+=st.reserve(z);
            }
        }else if(line[0]=='R'){
            OK(ctl<0 && len==49);
            Name z;memcpy(z.data(),line+2,46);out=st.reserve(z);
        }else if(line[0]=='C'||line[0]=='A'){
            U n;auto r=from_chars(line+2,line+len-1,n);
            OK(ctl<0 && r.ec==errc() && r.ptr==line+len-1);
            st.finish(n,line[0]=='C');
            if(coalesce && line[0]=='C' && frames.completeQuery()){
                oweCommit=true;
                continue;
            }
        }else{
            OK(len==4 && (line[2]=='0'||line[2]=='1'));
            int side=line[2]-'0';
            if(ctl<0){OK(line[0]=='K'&&!joined[side].exchange(true));ctl=side;}
            OK(ctl==side);
            stages[side]=string(1,line[0]);rendezvous.arrive_and_wait();
            if(line[0]=='B')
                out=string(done ? "STOP " : "NEXT ")+to_string(completed);
        }
        out+='\n';writeAll(fd,out.data(),out.size());
    }
    OK(!oweCommit && st.tickets.empty() && done);OK(close(fd)==0);
}
int main(int argc,char **argv){
    setbuf(stdout,nullptr);signal(SIGPIPE,SIG_IGN);
    OK(argc==2 && getenv("CONNS"));
    string option=getenv("OH_COALESCE")?getenv("OH_COALESCE"):"0";
    OK(option=="0"||option=="1");
    coalesce=option=="1";
    const string kind=argv[1];
    smoke=kind=="capsmoke";
    bool screen=kind=="screen";
    OK(smoke || screen || kind=="capacity");
    int streams=atoi(getenv("CONNS")); OK((streams>=4 && streams<=24) || streams==150 || streams==200);
    population=smoke?1408000:screen?140800000:14000000000ULL;
    total=smoke?10000:100000;
    rounds=smoke?8:screen?32:160; // finite expiry budget, never an early success
    period=smoke?4000000000ULL:screen?60000000000ULL:600000000000ULL;
    slice=total*9/5; minLive=population;
    OK(slice%SH==0 && rounds*slice<population);
    mode="packed";pack=true;bits=6;days=11;workers=4;
    countIDs=population-rounds*slice;per=countIDs/(SH*days);rem=countIDs%(SH*days);
    hotN=min<U>(109672,per/2);
    prefill();
    parallel(workers,SH,[](int s){
        auto &o=owners[s];o.aged.resize(rounds);
        o.edges.init(rounds*slice/SH);
        for(U j=0;j<rounds*slice/SH;j++)
            o.edges.test<true>(token(s,agedBase+j));
        for(U j=0;j<rounds;j++)o.aged[j].create(s,agedBase+j*slice/SH,slice/SH,
                                              "edge"+to_string(j)+"-"+to_string(s));
    });
    sockaddr_un a{};a.sun_family=AF_UNIX;
    auto path=getenv("HIST_SOCKET");OK(path&&path[0]=='/'&&strlen(path)<sizeof(a.sun_path));
    strcpy(a.sun_path,path);
    int listener=socket(AF_UNIX,SOCK_STREAM,0);
    OK(listener>=0 && !bind(listener,(sockaddr*)&a,sizeof a)&&!listen(listener,512));
    printf("READY live=%lu base=%lu aged=%lu hot_per_owner=%lu files_B=%lu\n",population,countIDs,rounds*slice,hotN,fileSize());
    vector<thread> threads;
    for(int i=0;i<2*(streams+1);i++){int fd=accept(listener,nullptr,nullptr);OK(fd>=0);threads.emplace_back(client,fd);}
    for(auto &t:threads)t.join();
    OK(done && phase==3+completed*2 && !close(listener)&&!unlink(path));
}
