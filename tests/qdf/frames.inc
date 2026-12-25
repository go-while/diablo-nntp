// Unix fixture protocol. Never wait for another command to flush a reply.
// Only inspect bytes already returned by the receive that carried the commit.
struct Frames {
    static constexpr size_t maxLine = 3 + 46 * limitQ;
    char data[4096];
    size_t pos=0, end=0;
    bool completeQuery() const {
        size_t n=end-pos;
        if(n<49 || data[pos]!='Q' || data[pos+1]!=' ')return false;
        auto lf=static_cast<const char*>(memchr(data+pos,'\n',min(n,maxLine)));
        if(!lf)return false;
        size_t len=lf-(data+pos)+1;
        return len>=49 && (len-3)%46==0 && !memchr(data+pos,0,len);
    }
    bool next(int fd,char *line,size_t &len) {
        while(true){
            auto lf=static_cast<char*>(memchr(data+pos,'\n',end-pos));
            if(lf){
                len=lf-(data+pos)+1;
                OK(len<=maxLine && !memchr(data+pos,0,len));
                memcpy(line,data+pos,len);line[len]=0;pos+=len;
                return true;
            }
            OK(end-pos<maxLine);
            if(pos){end-=pos;memmove(data,data+pos,end);pos=0;}
            ssize_t n=read(fd,data+end,sizeof(data)-end);
            if(n<0 && errno==EINTR)continue;
            OK(n>=0);
            if(!n){OK(!end);return false;}
            end+=size_t(n);
        }
    }
};
