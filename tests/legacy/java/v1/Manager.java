package htunnel;

import java.io.*;
import java.net.*;
import java.security.KeyPair;
import java.util.*;
import java.util.concurrent.*;
import java.util.concurrent.atomic.*;
import org.apache.sshd.common.util.net.SshdSocketAddress;
import org.apache.sshd.client.channel.ChannelDirectTcpip;
import org.apache.sshd.common.session.ConnectionService;
import static htunnel.Transport.*;

final class Manager implements AutoCloseable {
    final Profile profile;
    final KeyPair key;
    final ExecutorService io=Executors.newCachedThreadPool(r->{
        Thread t=new Thread(r,"htunnel-io"); t.setDaemon(true);return t;
    });
    final ConcurrentMap<String,Lane> lanes=new ConcurrentHashMap<>();
    final Map<Service,Closeable> bindings=new ConcurrentHashMap<>();
    final Set<Socket> active=ConcurrentHashMap.newKeySet();
    final Semaphore sockets=new Semaphore(64);
    final Semaphore datagrams=new Semaphore(32);
    volatile long rttMillis=-1;
    final CountDownLatch stopped=new CountDownLatch(1);
    final AtomicBoolean closing=new AtomicBoolean();
    volatile Set<Service> policy=Set.of();

    Manager(Profile p,KeyPair k){profile=p;key=k;}

    final class Lane implements AutoCloseable {
        final String name;
        volatile Transport current;
        volatile Manifest view;
        volatile boolean failed;
        long retryAt;
        int retries;
        volatile long lastUse=System.nanoTime();
        final AtomicInteger users=new AtomicInteger();
        Lane(String name){this.name=name;}

        synchronized Transport connect() throws Exception {
            if (closing.get() || failed || System.nanoTime()<retryAt) throw new IOException("Lane unavailable");
            if (current!=null && current.session.isOpen()) return current;
            close();
            Transport pending=null;
            try {
                pending=new Transport(profile,key,null);
                var fresh=pending.manifest(name);
                if (closing.get()) throw new IOException("Manager closed");
                view=fresh;
                current=pending;
                retries=0;
                System.out.println("CONNECTED "+name);
                return current;
            } catch (Exception e) {
                if (pending!=null) pending.close();
                if (e instanceof SecurityException || e instanceof IllegalArgumentException) {
                    failed=true;
                    System.err.println("AUTH_OR_POLICY_ERROR "+name);
                    stopped.countDown();
                } else {
                    int wait=Math.min(15,1<<Math.min(4,retries++));
                    retryAt=System.nanoTime()+TimeUnit.MILLISECONDS.toNanos(wait*900L+ThreadLocalRandom.current().nextInt(101));
                    System.err.println("RECONNECTING "+name);
                }
                throw e;
            }
        }
        Transport require(Service service) throws Exception {
            var t=connect();
            if (!policy.contains(service)) throw new IOException("No access");
            return t;
        }
        void monitor(){
            long next=0;
            while (!closing.get() && !failed) {
                try {
                    if (name.equals("bulk") && users.get()==0) {
                        if(current==null || System.nanoTime()-lastUse > TimeUnit.SECONDS.toNanos(60)){
                            close(); Thread.sleep(500); continue;
                        }
                    }
                    var t=connect();
                    if (System.nanoTime()>=next) {
                        long sent=System.nanoTime();
                        String revision=t.ping();
                        if(name.equals("game"))rttMillis=TimeUnit.NANOSECONDS.toMillis(System.nanoTime()-sent);
                        if (!revision.equals(view.revision())) view=t.manifest(name);
                        if (name.equals("game") && !policy.equals(Set.copyOf(view.services()))) reconcile(view);
                        next=System.nanoTime()+TimeUnit.SECONDS.toNanos(15);
                    }
                } catch (InterruptedException stop) { return; }
                catch (Exception e) { close(); }
                try{Thread.sleep(500);}catch(InterruptedException done){return;}
            }
        }
        @Override public synchronized void close(){
            Transport old=current; current=null;
            if (old!=null) old.close();
        }
    }

    void start() throws Exception {
        var game=lanes.computeIfAbsent("game",Lane::new);
        game.connect();
        reconcile(game.view);
        if (bindings.isEmpty()) throw new IOException("No local listeners");
        io.execute(game::monitor);
        System.out.println("READY");
    }
    void awaitStop() throws Exception {
        stopped.await();
        if (!closing.get()) throw new IOException("Authorization lost");
    }

    synchronized void reconcile(Manifest manifest) {
        if (closing.get()) return;
        policy=Set.copyOf(manifest.services());
        for (var previous:List.copyOf(bindings.keySet())){
            if(!policy.contains(previous)){
                try {bindings.remove(previous).close();}catch(IOException ignored){}
                System.out.println("UNBOUND "+previous.id());
            }
        }
        for(var service:manifest.services()){
            if (bindings.containsKey(service)) continue;
            var lane=lanes.computeIfAbsent(service.lane(),name->{
                var fresh=new Lane(name);
                io.execute(fresh::monitor);
                return fresh;
            });
            int port=service.portPolicy().equals("dynamic")?0:service.defaultLocalPort();
            try {
                try { bind(service,lane,port); }
                catch (BindException occupied) {
                    if (!service.portPolicy().equals("preferred")) throw occupied;
                    bind(service,lane,0);
                }
            } catch (IOException unavailable){
                System.err.println("BIND_FAILED "+service.id()+" "+port);
            }
        }
    }

    void bind(Service s,Lane lane,int port) throws IOException {
        var addr=new InetSocketAddress("127.0.0.1",port);
        if (s.protocol().equals("udp")){
            var udp=new DatagramSocket(addr);
            bindings.put(s,udp);
            io.execute(new UdpForwarder(this,udp,lane,s));
            port=udp.getLocalPort();
        } else {
            var listener=new ServerSocket();
            try {listener.setReuseAddress(false);listener.bind(addr,32);}
            catch(IOException e){listener.close();throw e;}
            bindings.put(s,listener);
            io.execute(()->accept(listener,lane,s));
            port=listener.getLocalPort();
        }
        System.out.println("BOUND "+s.id()+" "+s.protocol()+" 127.0.0.1:"+port);
    }

    private void accept(ServerSocket listener,Lane lane,Service s) {
        try {
            while(!closing.get()) {
                Socket socket=listener.accept();
                if (!sockets.tryAcquire()) {socket.close();continue;}
                active.add(socket); lane.users.incrementAndGet();
                io.execute(()->{
                    try(socket){
                        socket.setTcpNoDelay(true);
                        var t=lane.require(s);
                        var local=new SshdSocketAddress("127.0.0.1",socket.getPort());
                        var dest=new SshdSocketAddress(s.id()+".svc",1);
                        // MINA's direct channel records SSH EOF but its output pipe otherwise
                        // remains readable until both halves have closed. Complete just the
                        // pipe's writer, so queued bytes drain and the reverse leg can finish.
                        try(var ch=new ChannelDirectTcpip(local,dest){
                            @Override public void handleEof() throws IOException {
                                super.handleEof();
                                if (getOut()!=null) getOut().close();
                            }
                        }){
                            t.session.getService(ConnectionService.class).registerChannel(ch);
                            ch.open().verify(WAIT);
                            Future<?> sent=io.submit(()->{
                                try (var upstream=ch.getInvertedIn()){
                                    var input=socket.getInputStream();
                                    byte[] buf=new byte[32768];
                                    for(int n;(n=input.read(buf))>=0;){
                                        upstream.write(buf,0,n);
                                        upstream.flush();
                                    }
                                } catch(IOException e){ch.close(true);}
                            });
                            ch.getInvertedOut().transferTo(socket.getOutputStream());
                            socket.shutdownOutput();
                            sent.get(30,TimeUnit.SECONDS);
                        }
                    }catch(Exception unavailable){
                        System.err.println("TCP_CLOSED "+s.id());
                    }finally{active.remove(socket);sockets.release();lane.lastUse=System.nanoTime();lane.users.decrementAndGet();}
                });
            }
        } catch(IOException e) {
            if(!closing.get() && !listener.isClosed()) System.err.println("LISTENER_CLOSED "+s.id());
        }
    }

    @Override public void close(){
        if(!closing.compareAndSet(false,true))return;
        stopped.countDown();
        for (Closeable b:bindings.values()) try{b.close();}catch(IOException ignored){}
        for (var socket:active) try{socket.close();}catch(IOException ignored){}
        io.shutdownNow();
        for (var l:lanes.values()) l.close();
    }
}
